package macos

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// Fake pids stay far above any real pid so the helper's `kill` can never hit a
// live process.
const fakeTpwsPid = "4999999"

// Fault names a step can switch on in the fake system.
const (
	faultNoListen   = "no-listen"     // the daemon is loaded but never listens
	faultAnchorFail = "anchor-fail"   // loading the anchor rules fails
	faultNoRdrRef   = "no-rdr-anchor" // the main ruleset lacks rdr-anchor "com.apple/*"
	faultPfDisabled = "pf-disabled"   // pf is switched off behind our back
	fakeStubSleep   = "#!/bin/bash\n" // sleep: no-op, keeps polling loops instant
	fakeStubOK      = "#!/bin/bash\nexit 0\n"
)

// Stateful fake of the system tools the helper drives. State lives as files in
// $FAKE: loaded (daemon loaded), listener (tpws pid), anchor-rules, and one
// file per active fault.
const (
	fakeLaunchctl = `#!/bin/bash
case "$1" in
  print)
    [ -f "$FAKE/loaded" ] || exit 113
    echo "	pid = ` + fakeTpwsPid + `"
    ;;
  bootstrap)
    touch "$FAKE/loaded"
    [ -f "$FAKE/no-listen" ] || echo ` + fakeTpwsPid + ` > "$FAKE/listener"
    ;;
  bootout|unload)
    rm -f "$FAKE/loaded" "$FAKE/listener"
    ;;
esac
exit 0
`
	fakeLsof = `#!/bin/bash
[ -f "$FAKE/listener" ] || exit 1
case " $* " in
  *" -t "*) cat "$FAKE/listener" ;;
  *) echo "tpws    ` + fakeTpwsPid + ` root    5u  IPv4  TCP 127.0.0.1:988 (LISTEN)" ;;
esac
`
	fakePfctl = `#!/bin/bash
if [ "$1" = "-a" ]; then
  shift 2
  case "$*" in
    "-f -")
      if [ -f "$FAKE/anchor-fail" ]; then cat >/dev/null; exit 1; fi
      cat > "$FAKE/anchor-rules" ;;
    "-F all") rm -f "$FAKE/anchor-rules" ;;
    "-s nat") cat "$FAKE/anchor-rules" 2>/dev/null || true ;;
  esac
  exit 0
fi
case "$*" in
  "-s nat") [ -f "$FAKE/no-rdr-anchor" ] || echo 'rdr-anchor "com.apple/*" all' ;;
  "-s info") [ -f "$FAKE/pf-disabled" ] || echo "Status: Enabled" ;;
  "-e") rm -f "$FAKE/pf-disabled" ;;
esac
exit 0
`
)

// protectionState is what the table pins after each row.
type protectionState struct {
	Listener  bool   // tpws is listening
	Rules     bool   // anchor rules are loaded
	Resolvers string // managed resolver files, comma-joined
	Plist     bool   // the LaunchDaemon plist exists
	Boot      string // boot plist job: "", "start <port>" or "stop"
}

// statusWords are the status output halves as the helper reports them.
type statusWords struct{ Tpws, PF, DNS bool }

type lifecycleStep struct {
	args  []string // helper arguments; empty when the step only switches a fault on
	exit  int      // expected helper exit code
	fault string   // fault to switch on before the step
}

// TestHelperLifecycle documents the protection state machine. State axes: the
// daemon (loaded, listening), the pf anchor rules, the pf global switch and
// main-ruleset reference, managed resolver files, the daemon plist and the boot
// plist. Each row replays a command sequence against a fake system in real bash,
// then pins the end state and the status words. After every row the invariant
// "rules loaded implies tpws listening" must hold: 443 is never redirected to a
// dead port.
func TestHelperLifecycle(t *testing.T) {
	t.Parallel()
	const hosts = "discord.com\ncdn.discordapp.com\n"
	const twoResolvers = "cdn.discordapp.com,discord.com"
	start := lifecycleStep{args: []string{"start", "988"}}
	stop := lifecycleStep{args: []string{"stop"}}
	fully := protectionState{Listener: true, Rules: true, Resolvers: twoResolvers, Plist: true}
	off := protectionState{}
	allOn := statusWords{true, true, true}
	allOff := statusWords{}

	rows := []struct {
		name     string
		hostlist string
		steps    []lifecycleStep
		want     protectionState
		words    statusWords
		domains  int
		wantOn   bool
	}{
		{"a off, start: fully on", hosts, []lifecycleStep{start}, fully, allOn, 2, true},
		{"b1 on, stop: everything off", hosts, []lifecycleStep{start, stop}, off, allOff, 2, false},
		{"b2 off, stop again: no-op", hosts, []lifecycleStep{stop}, off, allOff, 2, false},
		{"c main ruleset lacks com.apple anchor: full rollback", hosts,
			[]lifecycleStep{{args: start.args, exit: 1, fault: faultNoRdrRef}}, off, allOff, 2, false},
		{"d daemon never listens: rules never loaded", hosts,
			[]lifecycleStep{{args: start.args, exit: 1, fault: faultNoListen}},
			protectionState{Resolvers: twoResolvers, Plist: true}, statusWords{DNS: true}, 2, false},
		{"e anchor load fails: known partial state", hosts,
			[]lifecycleStep{{args: start.args, exit: 1, fault: faultAnchorFail}},
			protectionState{Listener: true, Resolvers: twoResolvers, Plist: true}, statusWords{Tpws: true, DNS: true}, 2, false},
		{"f on, pf disabled externally: status flags pf", hosts,
			[]lifecycleStep{start, {fault: faultPfDisabled}}, fully, statusWords{Tpws: true, DNS: true}, 2, false},
		{"g1 autostart port writes a start job", hosts,
			[]lifecycleStep{{args: []string{"autostart", "988"}}}, protectionState{Boot: "start 988"}, allOff, 2, false},
		{"g2 autostart off writes a stop job", hosts,
			[]lifecycleStep{{args: []string{"autostart", "988"}}, {args: []string{"autostart", "off"}}},
			protectionState{Boot: "stop"}, allOff, 2, false},
		{"h hostlist without a valid domain: redirect up, no resolvers", "\n",
			[]lifecycleStep{start}, protectionState{Listener: true, Rules: true, Plist: true},
			statusWords{Tpws: true, PF: true}, 0, true},
	}
	for _, r := range rows {
		t.Run(r.name, func(t *testing.T) {
			t.Parallel()
			fs := newFakeSystem(t, r.hostlist)
			for _, s := range r.steps {
				if s.fault != "" {
					fs.setFault(s.fault)
				}
				if len(s.args) == 0 {
					continue
				}
				if out, code := fs.run(s.args...); code != s.exit {
					t.Fatalf("%v: exit %d, want %d\n%s", s.args, code, s.exit, out)
				}
			}
			got := fs.state()
			if got != r.want {
				t.Errorf("end state %+v, want %+v", got, r.want)
			}
			if got.Rules && !got.Listener {
				t.Error("invariant broken: rules loaded while tpws is not listening")
			}
			status, code := fs.run("status")
			if code != 0 {
				t.Fatalf("status exit %d\n%s", code, status)
			}
			words := statusWords{
				strings.Contains(status, StatusTpwsRunning),
				strings.Contains(status, StatusAnchorLoaded),
				strings.Contains(status, StatusDNSSet),
			}
			if words != r.words {
				t.Errorf("status words %+v, want %+v\n%s", words, r.words, status)
			}
			if on := ProtectionOn(status, r.domains); on != r.wantOn {
				t.Errorf("ProtectionOn=%v, want %v\n%s", on, r.wantOn, status)
			}
		})
	}
}

// fakeSystem is a per-test temp dir holding the fake tools, redirected helper
// paths and the state files the tools keep.
type fakeSystem struct {
	t       *testing.T
	dir     string
	helper  string
	rdir    string
	plist   string
	bootRaw string
}

func newFakeSystem(t *testing.T, hostlist string) *fakeSystem {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}
	dir := t.TempDir()
	fs := &fakeSystem{
		t: t, dir: dir,
		rdir:    filepath.Join(dir, "resolver"),
		plist:   filepath.Join(dir, "daemon.plist"),
		bootRaw: filepath.Join(dir, "boot.plist"),
	}
	bin := filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"launchctl": fakeLaunchctl, "lsof": fakeLsof, "pfctl": fakePfctl,
		"dscacheutil": fakeStubOK, "killall": fakeStubOK, "chown": fakeStubOK, "sleep": fakeStubSleep,
	} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte(body), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	hostFile, excludes := filepath.Join(dir, "hostlist.txt"), filepath.Join(dir, "excludes.txt")
	for p, c := range map[string]string{hostFile: hostlist, excludes: ""} {
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	h := HelperScript("/nonexistent/tpws", hostFile, excludes)
	for name, repl := range map[string][2]string{
		"PF_CONF":       {PFConfPath, filepath.Join(dir, "pf.conf")},
		"PLIST":         {LaunchDaemonPath, fs.plist},
		"RESOLVER_DIR":  {ResolverDir, fs.rdir},
		"BOOT_PLIST":    {BootDaemonPath, fs.bootRaw},
		"WATCH_PIDFILE": {WatchPidPath, filepath.Join(dir, "watch.pid")},
	} {
		old, repl := "\n"+name+`="`+repl[0]+`"`+"\n", "\n"+name+`="`+repl[1]+`"`+"\n"
		if !strings.Contains(h, old) {
			t.Fatalf("helper assignment %s not found", name)
		}
		h = strings.Replace(h, old, repl, 1)
	}
	fs.helper = filepath.Join(dir, "helper.sh")
	if err := os.WriteFile(fs.helper, []byte(h), 0o755); err != nil {
		t.Fatal(err)
	}
	return fs
}

func (f *fakeSystem) setFault(name string) {
	f.t.Helper()
	if err := os.WriteFile(filepath.Join(f.dir, name), nil, 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func (f *fakeSystem) has(name string) bool { return exists(filepath.Join(f.dir, name)) }

// run executes the helper and returns its combined output and exit code.
func (f *fakeSystem) run(args ...string) (string, int) {
	f.t.Helper()
	cmd := exec.Command("bash", append([]string{f.helper}, args...)...)
	cmd.Env = append(os.Environ(), "FAKE="+f.dir, "PATH="+filepath.Join(f.dir, "bin")+":"+os.Getenv("PATH"))
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), 0
	}
	ee, ok := err.(*exec.ExitError)
	if !ok {
		f.t.Fatal(err)
	}
	return string(out), ee.ExitCode()
}

var bootJob = regexp.MustCompile(`<string>(start|stop)</string>(?:\s*<string>(\d+)</string>)?`)

func (f *fakeSystem) state() protectionState {
	f.t.Helper()
	s := protectionState{Listener: f.has("listener"), Rules: f.has("anchor-rules"), Plist: exists(f.plist)}
	entries, _ := os.ReadDir(f.rdir)
	var names []string
	for _, e := range entries {
		b, _ := os.ReadFile(filepath.Join(f.rdir, e.Name()))
		if strings.HasPrefix(string(b), ResolverMarker+"\n") {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	s.Resolvers = strings.Join(names, ",")
	if raw, err := os.ReadFile(f.bootRaw); err == nil {
		m := bootJob.FindStringSubmatch(string(raw))
		if m == nil {
			f.t.Fatalf("boot plist has no job:\n%s", raw)
		}
		s.Boot = strings.TrimSpace(fmt.Sprint(m[1], " ", m[2]))
	}
	return s
}
