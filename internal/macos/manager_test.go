package macos

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestProtectionOnNeedsAllThreeHalves(t *testing.T) {
	const all = "tpws: calisiyor\npf-anchor: dolu\ndns: dolu\n"
	if !ProtectionOn(all, 3) {
		t.Error("protection should be on when all three parts are up")
	}
	for _, bad := range []string{
		"tpws: durdu\npf-anchor: dolu\ndns: dolu\n",
		"tpws: calisiyor\npf-anchor: bos\ndns: dolu\n",
		"tpws: calisiyor\npf-anchor: dolu\ndns: bos\n",
		"tpws: calisiyor\npf-anchor: dolu\n", // old helper: no dns line
		"",
	} {
		if ProtectionOn(bad, 3) {
			t.Errorf("protection should not be on: %q", bad)
		}
	}
}

// Row h of TestHelperLifecycle: with no domains configured the redirect is up
// but there is nothing to resolve, so the helper prints "dns: bos". That must
// not read as protection off, or the menu bar switch could never turn it off.
func TestProtectionOnWithoutDomains(t *testing.T) {
	const noDNS = "tpws: calisiyor\npf-anchor: dolu\nwatch: yok\ndns: bos\n"
	if !ProtectionOn(noDNS, 0) {
		t.Error("zero domains: tpws and anchor up must count as protection on")
	}
	if ProtectionOn(noDNS, 3) {
		t.Error("three domains and no dns line must not count as protection on")
	}
}

// adminSandbox runs the root scripts the app hands to the admin dialog
// (install, upgrade, uninstall) in bash against a temp root: every system path
// in the script is rewritten into the sandbox, and pfctl, visudo, chown and the
// helper itself are stubs that log their calls to the "calls" file.
type adminSandbox struct {
	t    *testing.T
	root string
	path *strings.Replacer
}

func newAdminSandbox(t *testing.T) *adminSandbox {
	t.Helper()
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("no bash")
	}
	root := t.TempDir()
	s := &adminSandbox{t: t, root: root, path: strings.NewReplacer(
		"/usr/local/libexec", filepath.Join(root, "libexec"),
		"/etc", filepath.Join(root, "etc"),
		"/Library/LaunchDaemons", filepath.Join(root, "daemons"),
		"/var/run", filepath.Join(root, "run"),
		"/var/log", filepath.Join(root, "log"),
	)}
	for _, d := range []string{"etc/sudoers.d", "etc/pf.anchors", "run", "log", "bin", "libexec"} {
		if err := os.MkdirAll(filepath.Join(root, d), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	// pfctl reports, at the moment of each call, how many legacy anchor lines
	// pf.conf still has and whether the old anchor file still exists.
	s.stub("pfctl", `echo "pfctl $* anchorlines=$(grep -c '"spoofdpi-tr"' "`+s.path.Replace(PFConfPath)+`" 2>/dev/null)`+
		` anchorfile=$([ -e "`+s.path.Replace(AnchorPath)+`" ] && echo 1 || echo 0)" >> "$LOG"
exit ${PFCTL_EXIT:-0}`)
	s.stub("visudo", `echo "visudo $*" >> "$LOG"; exit ${VISUDO_EXIT:-0}`)
	s.stub("chown", "exit 0")
	return s
}

func (s *adminSandbox) stub(name, body string) {
	s.t.Helper()
	s.write(filepath.Join("bin", name), "#!/bin/bash\n"+body+"\n", 0o755)
}

// write puts content at a path relative to the sandbox root.
func (s *adminSandbox) write(rel, content string, mode os.FileMode) {
	s.t.Helper()
	p := filepath.Join(s.root, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		s.t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		s.t.Fatal(err)
	}
}

// real maps a system path to its place in the sandbox.
func (s *adminSandbox) real(p string) string { return s.path.Replace(p) }

func (s *adminSandbox) read(p string) string {
	raw, err := os.ReadFile(s.real(p))
	if err != nil {
		s.t.Fatal(err)
	}
	return string(raw)
}

// run executes the script with the given extra environment and returns its
// combined output and exit code.
func (s *adminSandbox) run(script string, env ...string) (string, int) {
	s.t.Helper()
	file := filepath.Join(s.root, "script.sh")
	if err := os.WriteFile(file, []byte(s.path.Replace(script)), 0o644); err != nil {
		s.t.Fatal(err)
	}
	cmd := exec.Command("bash", file)
	cmd.Env = append(os.Environ(), "LOG="+filepath.Join(s.root, "calls"), "PATH="+filepath.Join(s.root, "bin")+":"+os.Getenv("PATH"))
	cmd.Env = append(cmd.Env, env...)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return string(out), 0
	}
	ee, ok := err.(*exec.ExitError)
	if !ok {
		s.t.Fatal(err)
	}
	return string(out), ee.ExitCode()
}

func (s *adminSandbox) callLines() []string {
	raw, _ := os.ReadFile(filepath.Join(s.root, "calls"))
	var out []string
	for _, l := range strings.Split(string(raw), "\n") {
		if l != "" {
			out = append(out, l)
		}
	}
	return out
}

// adminScripts are the three scripts that clean up a legacy pf.conf patch.
func adminScripts(pfConf string) map[string]string {
	return map[string]string{
		"install":   InstallScript(pfConf, "/x/tpws", "anil"),
		"upgrade":   refreshHelperScript(pfConf),
		"uninstall": UninstallScript(pfConf),
	}
}

// TestLegacyPFCleanupIsBootSafe checks the cleanup of a legacy pf.conf patch in
// install, upgrade and uninstall. Deleting the old anchor file while pf.conf
// still loads it makes `pfctl -f /etc/pf.conf` fail at boot and breaks the
// network, so: pf.conf is rewritten before pfctl runs, the anchor file still
// exists while pfctl runs, and it is deleted only when pfctl succeeded; a pfctl
// failure is reported, not swallowed.
func TestLegacyPFCleanupIsBootSafe(t *testing.T) {
	t.Parallel()
	for name := range adminScripts(legacyPFConf) {
		for _, pfctlExit := range []string{"0", "1"} {
			t.Run(name+" pfctl exit "+pfctlExit, func(t *testing.T) {
				t.Parallel()
				s := newAdminSandbox(t)
				s.write("etc/pf.conf", legacyPFConf, 0o644)
				s.write("etc/pf.anchors/"+AnchorName, "rdr pass ...\n", 0o644)
				s.write("libexec/spoofdpi-tr-helper", "#!/bin/bash\nexit 0\n", 0o755)
				out, code := s.run(adminScripts(legacyPFConf)[name], "PFCTL_EXIT="+pfctlExit)
				if code != 0 {
					t.Fatalf("script exit %d\n%s", code, out)
				}
				var reload string
				for _, l := range s.callLines() {
					if strings.HasPrefix(l, "pfctl -f ") {
						reload = l
					}
				}
				if reload == "" {
					t.Fatalf("pfctl -f never ran: %q", s.callLines())
				}
				if !strings.Contains(reload, "anchorlines=0") || !strings.Contains(reload, "anchorfile=1") {
					t.Errorf("pfctl must run on the cleaned pf.conf while the anchor file still exists: %s", reload)
				}
				conf := s.read(PFConfPath)
				if strings.Contains(conf, `"`+AnchorName+`"`) || !strings.Contains(conf, `rdr-anchor "com.apple/*"`) {
					t.Errorf("pf.conf should lose only the legacy anchor lines:\n%s", conf)
				}
				_, err := os.Stat(s.real(AnchorPath))
				kept := err == nil
				if kept != (pfctlExit == "1") {
					t.Errorf("anchor file kept=%v with pfctl exit %s", kept, pfctlExit)
				}
				if pfctlExit == "1" && !strings.Contains(out, "pfctl -f") {
					t.Errorf("a pfctl failure should be reported:\n%s", out)
				}
			})
		}
	}
}

// TestCleanPFConfIsNotTouched checks that with no legacy patch, install,
// upgrade and uninstall leave pf.conf alone and never run pfctl.
func TestCleanPFConfIsNotTouched(t *testing.T) {
	t.Parallel()
	const clean = "scrub-anchor \"com.apple/*\"\nrdr-anchor \"com.apple/*\"\n"
	for name, script := range adminScripts(clean) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newAdminSandbox(t)
			s.write("etc/pf.conf", clean, 0o644)
			s.write("libexec/spoofdpi-tr-helper", "#!/bin/bash\nexit 0\n", 0o755)
			if out, code := s.run(script); code != 0 {
				t.Fatalf("script exit %d\n%s", code, out)
			}
			if got := s.read(PFConfPath); got != clean {
				t.Errorf("pf.conf changed:\n%s", got)
			}
			for _, l := range s.callLines() {
				if strings.HasPrefix(l, "pfctl") {
					t.Errorf("pfctl must not run without a legacy patch: %s", l)
				}
			}
		})
	}
}

// TestRefreshHelperOnlyWritesHelper checks that the helper refresh installs the
// current helper (root-owned executable, mode 0755) and touches nothing else:
// no sudoers rule and no LaunchDaemon plist.
func TestRefreshHelperOnlyWritesHelper(t *testing.T) {
	t.Parallel()
	s := newAdminSandbox(t)
	if out, code := s.run(refreshHelperScript("")); code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	if got, want := s.read(HelperPath), s.path.Replace(ExpectedHelper()); got != want {
		t.Error("the refreshed helper should equal the expected helper")
	}
	if info, err := os.Stat(s.real(HelperPath)); err != nil || info.Mode().Perm() != 0o755 {
		t.Errorf("helper mode: %v %v", info, err)
	}
	for _, p := range []string{SudoersPath, LaunchDaemonPath, BootDaemonPath} {
		if exists(s.real(p)) {
			t.Errorf("refresh must not write %s", p)
		}
	}
}

// TestInstallScriptWritesHelperAndSudoers checks that install writes the helper
// and a sudoers rule that visudo validated first, and that an invalid rule is
// never moved into place.
func TestInstallScriptWritesHelperAndSudoers(t *testing.T) {
	t.Parallel()
	script := InstallScript("", "/x/tpws", "anil")
	t.Run("valid", func(t *testing.T) {
		t.Parallel()
		s := newAdminSandbox(t)
		if out, code := s.run(script); code != 0 {
			t.Fatalf("exit %d\n%s", code, out)
		}
		if got, want := s.read(SudoersPath), s.path.Replace(SudoersRule("anil")); got != want {
			t.Errorf("sudoers rule %q, want %q", got, want)
		}
		if info, err := os.Stat(s.real(SudoersPath)); err != nil || info.Mode().Perm() != 0o440 {
			t.Errorf("sudoers mode: %v %v", info, err)
		}
		if !strings.Contains(s.read(HelperPath), "#!/bin/bash") {
			t.Error("the helper should be installed")
		}
		if info, err := os.Stat(s.real(filepath.Dir(LaunchDaemonPath))); err != nil || !info.IsDir() {
			t.Errorf("the LaunchDaemons dir should exist for the helper's plist: %v", err)
		}
		if exists(s.real(LaunchDaemonPath)) {
			t.Error("install must not write the daemon plist; the helper does")
		}
	})
	t.Run("visudo rejects the rule", func(t *testing.T) {
		t.Parallel()
		s := newAdminSandbox(t)
		if _, code := s.run(script, "VISUDO_EXIT=1"); code == 0 {
			t.Error("install should fail when visudo rejects the rule")
		}
		if exists(s.real(SudoersPath)) {
			t.Error("an invalid sudoers rule must not be moved into place")
		}
	})
}

// TestUninstallRemovesEverything checks that uninstall stops the watcher and
// the protection through the helper first, then removes the plists, the helper,
// the sudoers rule, our logs and the watcher pid file, and nothing else.
func TestUninstallRemovesEverything(t *testing.T) {
	t.Parallel()
	s := newAdminSandbox(t)
	s.write("libexec/spoofdpi-tr-helper", "#!/bin/bash\necho \"helper $*\" >> \"$LOG\"\n", 0o755)
	ours := []string{LaunchDaemonPath, BootDaemonPath, SudoersPath, WatchPidPath, "/var/log/spoofdpi-tr-tpws.out.log", "/var/log/spoofdpi-tr-boot.err.log"}
	for _, p := range ours {
		s.write(strings.TrimPrefix(s.real(p), s.root+"/"), "x\n", 0o644)
	}
	s.write("log/other.log", "x\n", 0o644)
	if out, code := s.run(UninstallScript("")); code != 0 {
		t.Fatalf("exit %d\n%s", code, out)
	}
	if got, want := s.callLines(), []string{"helper unwatch", "helper stop"}; !slices.Equal(got, want) {
		t.Errorf("helper calls %q, want %q", got, want)
	}
	for _, p := range append(ours, HelperPath) {
		if exists(s.real(p)) {
			t.Errorf("uninstall should remove %s", p)
		}
	}
	if !exists(filepath.Join(s.root, "log/other.log")) {
		t.Error("uninstall must not remove logs that are not ours")
	}
}
