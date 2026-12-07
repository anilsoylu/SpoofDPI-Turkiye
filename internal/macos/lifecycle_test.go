package macos

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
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
// file per active fault. launchctl and pfctl also append each call, with the
// listener and rules state at that moment, to $FAKE/calls.
const (
	fakeCallLog = `l=0; r=0; [ -f "$FAKE/listener" ] && l=1; [ -f "$FAKE/anchor-rules" ] && r=1
echo "${0##*/} $* [listener=$l rules=$r]" >> "$FAKE/calls"
`
	fakeLaunchctl = `#!/bin/bash
` + fakeCallLog + `case "$1" in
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
` + fakeCallLog + `if [ "$1" = "-a" ]; then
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

// calls returns the mutating launchctl and pfctl calls in order. Reads
// (launchctl print, pfctl -s) are dropped and the temp dir is shown as $DIR.
// Each entry keeps the "[listener=N rules=N]" state the fake saw at that call.
func (f *fakeSystem) calls() []string {
	f.t.Helper()
	raw, _ := os.ReadFile(filepath.Join(f.dir, "calls"))
	var out []string
	for _, l := range strings.Split(strings.TrimSpace(string(raw)), "\n") {
		if l == "" || strings.HasPrefix(l, "launchctl print ") || strings.Contains(l, " -s ") {
			continue
		}
		out = append(out, strings.ReplaceAll(l, f.dir, "$DIR"))
	}
	return out
}

// callState splits a logged call into the call and its "[listener=N rules=N]"
// state suffix.
func callState(line string) (call, state string) {
	i := strings.LastIndex(line, " [")
	return line[:i], line[i+1:]
}

// callKinds is the call sequence without the state suffix; launchctl calls
// keep only their verb.
func callKinds(calls []string) []string {
	var out []string
	for _, l := range calls {
		call, _ := callState(l)
		if strings.HasPrefix(call, "launchctl ") {
			call = strings.Join(strings.Fields(call)[:2], " ")
		}
		out = append(out, call)
	}
	return out
}

const (
	anchorFlush = "pfctl -a com.apple/spoofdpi-tr -F all"
	anchorLoad  = "pfctl -a com.apple/spoofdpi-tr -f -"
)

// TestHelperStartOrder pins the order of the system calls `start` makes: the
// old redirect is flushed first, the daemon comes up and listens, and the 443
// redirect loads last. It also checks the invariant behind that order at every
// call: the daemon is never touched while the redirect is loaded, and the
// redirect never loads while the daemon is not listening (443 would hit a dead
// port and break all HTTPS).
func TestHelperStartOrder(t *testing.T) {
	t.Parallel()
	fs := newFakeSystem(t, "discord.com\n")
	if out, code := fs.run("start", "988"); code != 0 {
		t.Fatalf("start: exit %d\n%s", code, out)
	}
	want := []string{anchorFlush, "launchctl enable", "launchctl bootstrap", "pfctl -f $DIR/pf.conf", "pfctl -e", anchorLoad}
	if got := callKinds(fs.calls()); !slices.Equal(got, want) {
		t.Fatalf("first start calls:\n got %q\nwant %q", got, want)
	}
	// A second start restarts the running service.
	if out, code := fs.run("start", "988"); code != 0 {
		t.Fatalf("restart: exit %d\n%s", code, out)
	}
	calls := fs.calls()
	restart := callKinds(calls[len(want):])
	if len(restart) == 0 || restart[0] != anchorFlush || restart[len(restart)-1] != anchorLoad {
		t.Errorf("restart must flush the old redirect first and load the new one last: %q", restart)
	}
	if !slices.Contains(restart, "launchctl bootout") {
		t.Errorf("restart must boot the old daemon out: %q", restart)
	}
	for _, l := range calls {
		call, state := callState(l)
		switch {
		case strings.HasPrefix(call, "launchctl ") && !strings.Contains(state, "rules=0"):
			t.Errorf("daemon touched while the redirect is loaded: %s", l)
		case strings.HasSuffix(call, " -f -") && !strings.Contains(state, "listener=1"):
			t.Errorf("redirect loaded while tpws is not listening: %s", l)
		}
	}
}

// TestHelperStartRollbackNeverLoadsRedirect checks the failure paths of
// `start`: a daemon that never listens must not get the redirect, and a main
// ruleset without the com.apple anchor reference rolls back by flushing the
// anchor and booting the daemon out again.
func TestHelperStartRollbackNeverLoadsRedirect(t *testing.T) {
	t.Parallel()
	t.Run("daemon never listens", func(t *testing.T) {
		t.Parallel()
		fs := newFakeSystem(t, "discord.com\n")
		fs.setFault(faultNoListen)
		if out, code := fs.run("start", "988"); code != 1 {
			t.Fatalf("exit %d, want 1\n%s", code, out)
		}
		if slices.Contains(callKinds(fs.calls()), anchorLoad) {
			t.Errorf("the redirect must never load without a listening daemon: %q", fs.calls())
		}
	})
	t.Run("no com.apple anchor reference", func(t *testing.T) {
		t.Parallel()
		fs := newFakeSystem(t, "discord.com\n")
		fs.setFault(faultNoRdrRef)
		if out, code := fs.run("start", "988"); code != 1 {
			t.Fatalf("exit %d, want 1\n%s", code, out)
		}
		kinds := callKinds(fs.calls())
		load := slices.Index(kinds, anchorLoad)
		if load < 0 {
			t.Fatalf("the redirect should have loaded before the check: %q", kinds)
		}
		rollback := kinds[load+1:]
		if len(rollback) != 2 || rollback[0] != anchorFlush || rollback[1] != "launchctl bootout" {
			t.Errorf("rollback after the load should flush the anchor then boot the daemon out, got %q", rollback)
		}
	})
}

// TestHelperRejectsBadPortBeforeTouchingAnything checks that `start` validates
// the port at the privilege boundary (the sudoers rule is 'helper *', so any
// argument can arrive): exit 2, no pf or launchd call, no plist, no resolvers.
func TestHelperRejectsBadPortBeforeTouchingAnything(t *testing.T) {
	t.Parallel()
	for _, port := range []string{"", "abc", "0", "65536", "70000", "-5", "1;rm", "98 8"} {
		fs := newFakeSystem(t, "discord.com\n")
		args := []string{"start"}
		if port != "" {
			args = append(args, port)
		}
		if out, code := fs.run(args...); code != 2 {
			t.Errorf("start %q: exit %d, want 2\n%s", port, code, out)
		}
		if calls := fs.calls(); len(calls) != 0 {
			t.Errorf("start %q made system calls: %q", port, calls)
		}
		if got := fs.state(); got != (protectionState{}) {
			t.Errorf("start %q changed state: %+v", port, got)
		}
	}
}

// plistArguments returns the <string> values of the plist's ProgramArguments array.
func plistArguments(t *testing.T, plist string) []string {
	t.Helper()
	m := regexp.MustCompile(`(?s)<key>ProgramArguments</key>\s*<array>(.*?)</array>`).FindStringSubmatch(plist)
	if m == nil {
		t.Fatalf("no ProgramArguments in plist:\n%s", plist)
	}
	var args []string
	for _, s := range regexp.MustCompile(`<string>(.*?)</string>`).FindAllStringSubmatch(m[1], -1) {
		args = append(args, s[1])
	}
	return args
}

// TestHelperStartWritesDaemonPlist checks the plist `start` writes, the only
// producer of it: tpws runs with the current port, bound to loopback only, with
// the embedded hostlist and exclude paths, and launchd keeps it alive. A second
// start with another port rewrites it.
func TestHelperStartWritesDaemonPlist(t *testing.T) {
	t.Parallel()
	fs := newFakeSystem(t, "discord.com\n")
	read := func() string {
		raw, err := os.ReadFile(fs.plist)
		if err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	if out, code := fs.run("start", "988"); code != 0 {
		t.Fatalf("start: exit %d\n%s", code, out)
	}
	plist := read()
	want := []string{
		"/nonexistent/tpws",
		"--user=root",
		"--port=988",
		"--bind-addr=127.0.0.1",
		"--hostlist=" + filepath.Join(fs.dir, "hostlist.txt"),
		"--hostlist-exclude=" + filepath.Join(fs.dir, "excludes.txt"),
		"--split-pos=2",
		"--oob=tls",
	}
	if got := plistArguments(t, plist); !slices.Equal(got, want) {
		t.Errorf("tpws arguments:\n got %q\nwant %q", got, want)
	}
	for _, key := range []string{"RunAtLoad", "KeepAlive"} {
		if !regexp.MustCompile(`<key>` + key + `</key>\s*<true/>`).MatchString(plist) {
			t.Errorf("%s should be true:\n%s", key, plist)
		}
	}
	if out, code := fs.run("start", "1234"); code != 0 {
		t.Fatalf("second start: exit %d\n%s", code, out)
	}
	if got := plistArguments(t, read()); !slices.Contains(got, "--port=1234") || slices.Contains(got, "--port=988") {
		t.Errorf("a new start must rewrite the plist with the new port: %q", got)
	}
}

// TestHelperLoadsRedirectRules checks the rules `start` feeds to the anchor:
// 443 goes to the local port, private ranges are skipped through one negated
// table (a negated list in the address would expand into OR'ed rules that
// match everything), and root's own traffic is let out so tpws does not loop
// back into itself.
func TestHelperLoadsRedirectRules(t *testing.T) {
	t.Parallel()
	fs := newFakeSystem(t, "discord.com\n")
	if out, code := fs.run("start", "1234"); code != 0 {
		t.Fatalf("start: exit %d\n%s", code, out)
	}
	raw, err := os.ReadFile(filepath.Join(fs.dir, "anchor-rules"))
	if err != nil {
		t.Fatal(err)
	}
	rules := string(raw)
	for _, want := range []string{
		"table <spoofdpi-tr-skip> const {",
		"rdr on lo0 inet proto tcp from any to ! <spoofdpi-tr-skip> port 443 -> 127.0.0.1 port 1234",
		"pass out route-to (lo0 127.0.0.1) inet proto tcp from any to ! <spoofdpi-tr-skip> port 443 user { >root }",
	} {
		if !strings.Contains(rules, want) {
			t.Errorf("anchor rules should contain %q:\n%s", want, rules)
		}
	}
	for _, skip := range []string{"127.0.0.0/8", "10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16"} {
		if !strings.Contains(rules, skip) {
			t.Errorf("the skip table should contain %q:\n%s", skip, rules)
		}
	}
	if strings.Contains(rules, "{ !") {
		t.Errorf("the address must not negate a list:\n%s", rules)
	}
}

// TestHelperStatusReportsWatcher checks that status prints "watch: aktif"
// while a watcher guards a live process and "watch: yok" before and after.
func TestHelperStatusReportsWatcher(t *testing.T) {
	t.Parallel()
	fs := newFakeSystem(t, "discord.com\n")
	realSleep, err := exec.LookPath("sleep")
	if err != nil {
		t.Skip("no sleep")
	}
	// The watcher polls with sleep; give it a real one so it does not spin.
	if err := os.WriteFile(filepath.Join(fs.dir, "bin", "sleep"), []byte("#!/bin/bash\nexec "+realSleep+" 0.1\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	target := startDummy(t, "30")
	watchLine := func() string {
		out, code := fs.run("status")
		if code != 0 {
			t.Fatalf("status: exit %d\n%s", code, out)
		}
		for _, l := range strings.Split(out, "\n") {
			if strings.HasPrefix(l, "watch:") {
				return l
			}
		}
		t.Fatalf("status has no watch line:\n%s", out)
		return ""
	}
	if got := watchLine(); got != "watch: yok" {
		t.Errorf("before watch: %q", got)
	}
	if out, code := fs.run("watch", strconv.Itoa(target.Process.Pid)); code != 0 {
		t.Fatalf("watch: exit %d\n%s", code, out)
	}
	t.Cleanup(func() { fs.run("unwatch") })
	if got := watchLine(); got != "watch: aktif" {
		t.Errorf("while watching: %q", got)
	}
	if out, code := fs.run("unwatch"); code != 0 {
		t.Fatalf("unwatch: exit %d\n%s", code, out)
	}
	if got := watchLine(); got != "watch: yok" {
		t.Errorf("after unwatch: %q", got)
	}
}
