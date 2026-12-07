package macos

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// testHelper returns the helper script rendered with fixed paths.
func testHelper() string {
	return HelperScript("/Users/x/.spoofdpi-tr/bin/tpws", "/Users/x/.spoofdpi-tr/hostlist.txt", "/Users/x/.spoofdpi-tr/excludes.txt")
}

// bashFunc extracts the function that starts at "<name>() {" and ends at the
// first "}" at the start of a line.
func bashFunc(t *testing.T, script, name string) string {
	t.Helper()
	m := regexp.MustCompile(`(?s)\n(` + regexp.QuoteMeta(name) + `\(\) \{\n.*?\n\})\n`).FindStringSubmatch(script)
	if m == nil {
		t.Fatalf("function %s not found in helper", name)
	}
	return m[1]
}

func runBash(t *testing.T, script string) string {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not found")
	}
	out, err := exec.Command(bash, "-c", script).CombinedOutput()
	if err != nil {
		t.Fatalf("bash: %v\n%s", err, out)
	}
	return string(out)
}

// TestHelperBashSyntax checks that the generated helper passes bash -n.
func TestHelperBashSyntax(t *testing.T) {
	t.Parallel()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not found")
	}
	f := filepath.Join(t.TempDir(), "helper.sh")
	if err := os.WriteFile(f, []byte(testHelper()), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(bash, "-n", f).CombinedOutput(); err != nil {
		t.Fatalf("bash -n: %v\n%s", err, out)
	}
}

// TestHelperValidDomain runs valid_domain in real bash: the hostlist is
// user-writable and root reads it, so lines are filtered before becoming file
// names.
func TestHelperValidDomain(t *testing.T) {
	t.Parallel()
	fn := bashFunc(t, testHelper(), "valid_domain")
	label63 := strings.Repeat("a", 63)
	// 3 x (63 + dot) = 192; the last label plus ".c" brings it to 254 / 253.
	longName254 := strings.Repeat(label63+".", 3) + strings.Repeat("b", 60) + ".c"
	longName253 := strings.Repeat(label63+".", 3) + strings.Repeat("b", 59) + ".c"
	if len(longName254) != 254 || len(longName253) != 253 {
		t.Fatalf("bad test data: %d %d", len(longName254), len(longName253))
	}
	cases := []struct{ in, want string }{
		{"discord.com", "discord.com"},
		{"DISCORD.COM", "discord.com"},
		{"cdn.discordapp.com", "cdn.discordapp.com"},
		{"a-b.co", "a-b.co"},
		{"../../etc/x", ""},
		{"a/b", ""},
		{"a/b.com", ""},
		{"foo", ""},
		{"-x.com", ""},
		{"x-.com", ""},
		{"x..com", ""},
		{".com", ""},
		{"x.com.", ""},
		{"..", ""},
		{"a b.com", ""},
		{"", ""},
		{"x.com\nevil.com", ""},
		// Labels up to 63 characters, whole name up to 253.
		{label63 + ".com", label63 + ".com"},
		{label63 + "a.com", ""},
		{longName253, longName253},
		{longName254, ""},
	}
	for _, c := range cases {
		if got := runBashArg(t, fn, c.in); got != c.want {
			t.Errorf("valid_domain(%q)=%q, want %q", c.in, got, c.want)
		}
	}
}

// runBashArg calls valid_domain with one argument; a rejected name returns "".
func runBashArg(t *testing.T, fn, arg string) string {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not found")
	}
	cmd := exec.Command(bash, "-c", fn+"\nvalid_domain \"$1\" || true", "bash", arg)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("bash: %v", err)
	}
	return string(out)
}

// TestHelperSyncResolvers runs the resolver sync in a temp dir: valid domains
// get marked files, hostile lines are skipped, the user's unmarked file is
// neither overwritten nor deleted, and our file for a removed domain is deleted.
func TestHelperSyncResolvers(t *testing.T) {
	t.Parallel()
	h := testHelper()
	dir := t.TempDir()
	rdir := filepath.Join(dir, "resolver")
	if err := os.MkdirAll(rdir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(path, content string) {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(rdir, "mine.com"), "nameserver 9.9.9.9\n")
	write(filepath.Join(rdir, "old.com"), ResolverMarker+"\nnameserver 1.1.1.1\n")
	hostlist := filepath.Join(dir, "hostlist.txt")
	write(hostlist, "discord.com\nDISCORD.COM\n../../evil\na/b\nfoo\n-x.com\nx..com\nmine.com\n  spaced.org  \n")

	script := "set -euo pipefail\n" +
		"RESOLVER_DIR=" + shellQuote(rdir) + "\nRESOLVER_MARKER=" + shellQuote(ResolverMarker) + "\nHOSTLIST=" + shellQuote(hostlist) + "\n" +
		bashFunc(t, h, "valid_domain") + "\n" + bashFunc(t, h, "is_managed") + "\n" +
		bashFunc(t, h, "remove_resolvers") + "\n" + bashFunc(t, h, "sync_resolvers") + "\n" +
		bashFunc(t, h, "has_listed_resolver") + "\n" +
		"flush_dns() { :; }\nsync_resolvers\nls \"$RESOLVER_DIR\"\nhas_listed_resolver && echo HAS\n" +
		// stop path: remove_resolvers " " deletes only the marked files.
		"echo --\nremove_resolvers \" \"\nls \"$RESOLVER_DIR\"\n(has_listed_resolver && echo USER)\n"
	parts := strings.SplitN(strings.Join(strings.Fields(runBash(t, script)), ","), ",--,", 2)
	if len(parts) != 2 || parts[0] != "discord.com,mine.com,spaced.org,HAS" || parts[1] != "mine.com,USER" {
		t.Fatalf("unexpected resolver output: %q", parts)
	}
	if mine, _ := os.ReadFile(filepath.Join(rdir, "mine.com")); string(mine) != "nameserver 9.9.9.9\n" {
		t.Errorf("the user's resolver file changed: %q", mine)
	}
}

// TestHelperDNSStatusCountsUserFile checks that the status "dns:" line counts
// a user-owned (unmarked) resolver file for a listed domain, and ignores a file
// for an unlisted one.
func TestHelperDNSStatusCountsUserFile(t *testing.T) {
	t.Parallel()
	h := testHelper()
	dir := t.TempDir()
	rdir := filepath.Join(dir, "resolver")
	if err := os.MkdirAll(rdir, 0o755); err != nil {
		t.Fatal(err)
	}
	hostlist := filepath.Join(dir, "hostlist.txt")
	if err := os.WriteFile(hostlist, []byte("mine.com\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(file string) string {
		if file != "" {
			if err := os.WriteFile(filepath.Join(rdir, file), []byte("nameserver 9.9.9.9\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return strings.TrimSpace(runBash(t, "RESOLVER_DIR="+shellQuote(rdir)+"\nHOSTLIST="+shellQuote(hostlist)+"\n"+
			bashFunc(t, h, "valid_domain")+"\n"+bashFunc(t, h, "has_listed_resolver")+"\n"+
			"if has_listed_resolver; then echo dolu; else echo bos; fi\n"))
	}
	if got := run("other.com"); got != "bos" {
		t.Errorf("a file for an unlisted domain must not count: %q", got)
	}
	if got := run("mine.com"); got != "dolu" {
		t.Errorf("the user's file for a listed domain must count: %q", got)
	}
}

// TestHelperStartOrder checks that the 443 redirect loads last: with the
// redirect up and no daemon listening, all HTTPS breaks.
func TestHelperStartOrder(t *testing.T) {
	t.Parallel()
	s := testHelper()
	from, to := strings.Index(s, "  start)"), strings.Index(s, "  stop)")
	if from < 0 || to < from {
		t.Fatalf("start branch not found: from=%d to=%d", from, to)
	}
	start := s[from:to]
	prev := -1
	for _, step := range []string{`pfctl -a "$PF_ANCHOR" -F all`, `write_plist "$port"`, "sync_resolvers", `daemon_start "$port"`, `verify_listen "$port"`, `pfctl -f "$PF_CONF"`, "pfctl -e", `load_anchor "$port"`, "pfctl -s nat"} {
		i := strings.Index(start, step)
		if i < 0 || i < prev {
			t.Fatalf("start order broken: %q (idx %d, previous %d)", step, i, prev)
		}
		prev = i
	}
	tail := start[prev:]
	for _, want := range []string{`pfctl -a "$PF_ANCHOR" -F all`, "daemon_stop", `remove_resolvers " "`, `rm -f "$PLIST"`, "exit 1"} {
		if !strings.Contains(tail, want) {
			t.Errorf("start must roll back without the com.apple reference: %q missing", want)
		}
	}
}

func TestHelperScriptCommands(t *testing.T) {
	t.Parallel()
	s := HelperScript("/Users/x/.spoofdpi-tr/bin/tpws", "/Users/x/.spoofdpi-tr/hostlist.txt", "/Users/x/.spoofdpi-tr/excludes.txt")
	for _, want := range []string{"start)", "stop)", "status)", "pfctl", "launchctl"} {
		if !strings.Contains(s, want) {
			t.Errorf("HelperScript should contain %q", want)
		}
	}
	if !strings.HasPrefix(s, "#!/bin/bash") {
		t.Error("HelperScript should start with a shebang")
	}
	// The helper writes the plist itself with the current port, using the
	// embedded tpws and hostlist paths.
	for _, want := range []string{
		"write_plist",
		"/Users/x/.spoofdpi-tr/bin/tpws",
		"/Users/x/.spoofdpi-tr/hostlist.txt",
		"--split-pos=2",
		"--oob=tls",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("HelperScript plist generation should contain %q", want)
		}
	}
	// It must verify that tpws really listens on the port.
	if !strings.Contains(s, "verify_listen") || !strings.Contains(s, "LISTEN") {
		t.Error("HelperScript should verify that tpws listens")
	}
}

// TestHelperScriptValidatesPort checks that the helper validates the port at
// the privilege boundary: the sudoers rule is 'helper *', so a user can pass
// any argument.
func TestHelperScriptValidatesPort(t *testing.T) {
	t.Parallel()
	s := HelperScript("/Users/x/.spoofdpi-tr/bin/tpws", "/Users/x/.spoofdpi-tr/hostlist.txt", "/Users/x/.spoofdpi-tr/excludes.txt")
	// Non-digit rejection (case pattern) and the range check.
	for _, want := range []string{"*[!0-9]*", "65535", "-lt 1"} {
		if !strings.Contains(s, want) {
			t.Errorf("HelperScript port validation should contain %q", want)
		}
	}
	if !strings.Contains(s, "set -euo pipefail") {
		t.Error("HelperScript should contain 'set -euo pipefail'")
	}
}

// TestHelperPlistSingleSource checks that the helper's write_plist is the only
// plist producer and emits the right keys and arguments; the Go side writes no
// plist.
func TestHelperPlistSingleSource(t *testing.T) {
	t.Parallel()
	s := HelperScript("/Users/x/.spoofdpi-tr/bin/tpws", "/Users/x/.spoofdpi-tr/hostlist.txt", "/Users/x/.spoofdpi-tr/excludes.txt")
	for _, want := range []string{
		"write_plist",
		"<key>Label</key>",
		"<key>RunAtLoad</key>",
		"<key>KeepAlive</key>\n\t<true/>",
		"<key>ThrottleInterval</key>",
		"<key>ProcessType</key>",
		"<string>Adaptive</string>",
		"<key>StandardOutPath</key>",
		"<key>StandardErrorPath</key>",
		"--user=root",
		"--bind-addr=127.0.0.1",
		"--hostlist=${HOSTLIST}",
		"--hostlist-exclude=${EXCLUDES}",
		"--split-pos=2",
		"--oob=tls",
		"--port=${port}",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("helper write_plist should contain %q", want)
		}
	}
}

// TestHelperStopStaysOffAcrossBoot checks that stop stays off across a reboot:
// launchd loads every plist in /Library/LaunchDaemons at boot, so stop deletes
// the plist, flushes the anchor and removes the resolver files.
func TestHelperStopStaysOffAcrossBoot(t *testing.T) {
	t.Parallel()
	s := HelperScript("/Users/x/.spoofdpi-tr/bin/tpws", "/Users/x/.spoofdpi-tr/hostlist.txt", "/Users/x/.spoofdpi-tr/excludes.txt")
	from, to := strings.Index(s, "  stop)"), strings.Index(s, "  status)")
	if from < 0 || to < from {
		t.Fatalf("stop branch not found: from=%d to=%d", from, to)
	}
	if !strings.Contains(s[from:to], "do_stop") {
		t.Error("stop branch should call do_stop")
	}
	doStop := bashFunc(t, s, "do_stop")
	for _, want := range []string{`rm -f "$PLIST"`, `pfctl -a "$PF_ANCHOR" -F all`, `remove_resolvers " "`} {
		if !strings.Contains(doStop, want) {
			t.Errorf("do_stop should contain %q", want)
		}
	}
}

// TestHelperNewAnchorAndRules checks that the rules load from stdin into the
// com.apple sub-anchor with a single negated table, and that the old patterns
// are gone.
func TestHelperNewAnchorAndRules(t *testing.T) {
	t.Parallel()
	s := testHelper()
	for _, want := range []string{
		`PF_ANCHOR="com.apple/spoofdpi-tr"`,
		`pfctl -a "$PF_ANCHOR" -f -`,
		"table <spoofdpi-tr-skip> const { 127.0.0.0/8 10.0.0.0/8 172.16.0.0/12 192.168.0.0/16 169.254.0.0/16 100.64.0.0/10 }",
		"rdr on lo0 inet proto tcp from any to ! <spoofdpi-tr-skip> port 443 -> 127.0.0.1 port ${port}",
		"pass out route-to (lo0 127.0.0.1) inet proto tcp from any to ! <spoofdpi-tr-skip> port 443 user { >root }",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("helper should contain %q", want)
		}
	}
	// No list negation in the address (pfctl expands it into OR'ed rules) and
	// no legacy anchor file.
	for _, dont := range []string{"{ !127.0.0.0/8", "/etc/pf.anchors", "ANCHOR_PATH", "write_anchor"} {
		if strings.Contains(s, dont) {
			t.Errorf("helper should not contain %q", dont)
		}
	}
}

// TestHelperResolverSafety checks at text level that resolver writes validate
// the domain and respect the marker; behavior tests run in bash separately.
func TestHelperResolverSafety(t *testing.T) {
	t.Parallel()
	s := testHelper()
	for _, want := range []string{
		`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`,
		`RESOLVER_MARKER="# managed by spoofdpi-tr"`,
		"nameserver 1.1.1.1",
		"nameserver 1.0.0.1",
		"dscacheutil -flushcache",
		"killall -HUP mDNSResponder",
		`echo "dns: dolu"`,
		`echo "dns: bos"`,
		`grep -qF "rdr-anchor \"com.apple/*\""`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("helper should contain %q", want)
		}
	}
	// The marker check comes before every write and every delete.
	sync := bashFunc(t, s, "sync_resolvers")
	if iw, ic := strings.Index(sync, `> "$f"`), strings.Index(sync, `is_managed "$f" || continue`); ic < 0 || iw < ic {
		t.Error("sync_resolvers should check is_managed before writing")
	}
	rm := bashFunc(t, s, "remove_resolvers")
	if iw, ic := strings.Index(rm, `rm -f`), strings.Index(rm, `is_managed "$f" || continue`); ic < 0 || iw < ic {
		t.Error("remove_resolvers should check is_managed before deleting")
	}
	// An unvalidated hostlist line must never reach a file path.
	if !strings.Contains(sync, `d="$(valid_domain "$line")" || continue`) {
		t.Error("sync_resolvers should filter with valid_domain")
	}
}

// TestInstallScriptNoPFConfPatch checks that install writes no anchor line to
// pf.conf and only cleans up a legacy patch.
func TestInstallScriptNoPFConfPatch(t *testing.T) {
	t.Parallel()
	clean := InstallScript("rdr-anchor \"com.apple/*\"\n", "/x/tpws", "anil")
	// The helper heredoc has its own pfctl calls; look only for a pf.conf write or reload.
	if strings.Contains(clean, `cat > "`+PFConfPath+`"`) || strings.Contains(clean, "if pfctl -f") {
		t.Errorf("install must not touch a clean pf.conf:\n%s", clean)
	}
	for _, l := range []string{`rdr-anchor "spoofdpi-tr"`, `load anchor "spoofdpi-tr"`, "/etc/pf.anchors/spoofdpi-tr\" <<"} {
		if strings.Contains(clean, l) {
			t.Errorf("install must not write the legacy anchor line: %q", l)
		}
	}
	legacy := InstallScript(legacyPFConf, "/x/tpws", "anil")
	assertSafeCleanupOrder(t, legacy)
}

// TestUpgradeAndUninstallLegacyCleanup checks that upgrade-helper and uninstall
// clean up the legacy patch in the same safe order.
func TestUpgradeAndUninstallLegacyCleanup(t *testing.T) {
	t.Parallel()
	assertSafeCleanupOrder(t, refreshHelperScript(legacyPFConf))
	assertSafeCleanupOrder(t, UninstallScript(legacyPFConf))
	if strings.Contains(refreshHelperScript("# clean\n"), "if pfctl -f") {
		t.Error("upgrade must not run pfctl without a legacy patch")
	}
	// Uninstall calls helper stop first (anchor and resolver cleanup).
	u := UninstallScript("# clean\n")
	if !strings.Contains(u, HelperPath+`" stop`) {
		t.Errorf("uninstall should call helper stop:\n%s", u)
	}
}

// assertSafeCleanupOrder checks boot safety: pf.conf is rewritten first, the
// pfctl -f result is tested, and the old anchor file is deleted only when
// pfctl succeeded; the error is not swallowed (no || true).
func assertSafeCleanupOrder(t *testing.T, s string) {
	t.Helper()
	pfIdx := strings.Index(s, "if pfctl -f")
	rmIdx := strings.Index(s, `rm -f "`+AnchorPath+`"`)
	writeIdx := strings.Index(s, `cat > "`+PFConfPath+`"`)
	if pfIdx < 0 || rmIdx < 0 || writeIdx < 0 {
		t.Fatalf("missing expected lines: if pfctl=%d rm=%d write=%d\n%s", pfIdx, rmIdx, writeIdx, s)
	}
	if !(writeIdx < pfIdx && pfIdx < rmIdx) {
		t.Errorf("order should be pf.conf write < if pfctl -f < anchor rm (%d,%d,%d)", writeIdx, pfIdx, rmIdx)
	}
	if strings.Contains(s, `pfctl -f "`+PFConfPath+`" 2>/dev/null || true`) || strings.Contains(s, `pfctl -f "`+PFConfPath+`" || true`) {
		t.Error("the pfctl -f error must not be swallowed with '|| true'")
	}
	if !strings.Contains(s, "HATA: pfctl -f") {
		t.Error("pfctl -f failure should print an error message")
	}
}

func TestSudoersRule(t *testing.T) {
	t.Parallel()
	r := SudoersRule("anil")
	want := "anil ALL=(root) NOPASSWD: /usr/local/libexec/spoofdpi-tr-helper *\n"
	if r != want {
		t.Errorf("SudoersRule=%q, want %q", r, want)
	}
}

// TestHelperAutostartCommand checks the autostart branch and the usage line.
func TestHelperAutostartCommand(t *testing.T) {
	t.Parallel()
	s := testHelper()
	for _, want := range []string{"autostart)", "start|stop|status|autostart"} {
		if !strings.Contains(s, want) {
			t.Errorf("helper should contain %q", want)
		}
	}
}

// TestHelperCheckPort runs the check_port that start and autostart share in
// real bash. The sudoers rule is 'helper *', so the argument is validated at
// the privilege boundary.
func TestHelperCheckPort(t *testing.T) {
	t.Parallel()
	fn := bashFunc(t, testHelper(), "check_port")
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not found")
	}
	for arg, wantOK := range map[string]bool{
		"988": true, "1": true, "65535": true,
		"abc": false, "0": false, "70000": false, "1;rm": false, "": false, "-5": false,
	} {
		err := exec.Command(bash, "-c", fn+"\ncheck_port \"$1\"", "x", arg).Run()
		if (err == nil) != wantOK {
			t.Errorf("check_port(%q): ok=%v, want %v", arg, err == nil, wantOK)
		}
	}
}

// helperAutostart runs the helper's autostart branch in real bash, with
// BOOT_PLIST in a temp file and launchctl/chown stubbed out.
func helperAutostart(t *testing.T, plist string, args ...string) (string, error) {
	t.Helper()
	return helperRun(t, plist, "", "", args...)
}

// helperRun runs the helper in real bash. BOOT_PLIST and, when given,
// WATCH_PIDFILE point to temp paths; with a marker, do_stop is replaced by a
// stub that creates that file, so no real pfctl or launchctl runs.
func helperRun(t *testing.T, plist, pidfile, marker string, args ...string) (string, error) {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash not found")
	}
	dir := t.TempDir()
	for _, stub := range []string{"launchctl", "chown"} {
		if err := os.WriteFile(filepath.Join(dir, stub), []byte("#!/bin/bash\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	h := strings.Replace(testHelper(), `BOOT_PLIST="`+BootDaemonPath+`"`, `BOOT_PLIST="`+plist+`"`, 1)
	if pidfile != "" {
		h = strings.Replace(h, `WATCH_PIDFILE="`+WatchPidPath+`"`, `WATCH_PIDFILE="`+pidfile+`"`, 1)
	}
	if marker != "" {
		h = strings.Replace(h, "\ncmd=\"${1:-}\"", "\ndo_stop() { : > '"+marker+"'; }\ncmd=\"${1:-}\"", 1)
	}
	f := filepath.Join(dir, "helper.sh")
	if err := os.WriteFile(f, []byte(h), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bash, append([]string{f}, args...)...)
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "WATCH_INTERVAL=0.1")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// TestHelperAutostartPlist checks that autostart <port> writes the boot plist,
// off rewrites it as a stop job, and an invalid argument writes nothing.
func TestHelperAutostartPlist(t *testing.T) {
	t.Parallel()
	plist := filepath.Join(t.TempDir(), "boot.plist")
	if out, err := helperAutostart(t, plist, "autostart", "1234"); err != nil {
		t.Fatalf("autostart 1234: %v\n%s", err, out)
	}
	data, err := os.ReadFile(plist)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"<string>" + BootDaemonID + "</string>",
		"<string>" + HelperPath + "</string>",
		"<string>start</string>",
		"<string>1234</string>",
		"<key>RunAtLoad</key>",
		"/var/log/spoofdpi-tr-boot.out.log",
		"/var/log/spoofdpi-tr-boot.err.log",
	} {
		if !strings.Contains(string(data), want) {
			t.Errorf("boot plist should contain %q:\n%s", want, data)
		}
	}
	if strings.Contains(string(data), "KeepAlive") {
		t.Error("boot plist should not contain KeepAlive")
	}
	if out, err := helperAutostart(t, plist, "autostart", "off"); err != nil {
		t.Fatalf("autostart off: %v\n%s", err, out)
	}
	data, err = os.ReadFile(plist)
	if err != nil {
		t.Fatalf("autostart off should rewrite the plist as stop, not delete it: %v", err)
	}
	if !strings.Contains(string(data), "<string>stop</string>") ||
		strings.Contains(string(data), "<string>start</string>") ||
		strings.Contains(string(data), "<string>1234</string>") {
		t.Errorf("autostart off plist should be [helper, stop]:\n%s", data)
	}
	os.Remove(plist)
	for _, bad := range [][]string{{"autostart"}, {"autostart", "abc"}, {"autostart", "0"}, {"autostart", "70000"}, {"autostart", "1;rm"}} {
		if _, err := helperAutostart(t, plist, bad...); err == nil {
			t.Errorf("%v should be rejected", bad)
		}
		if _, err := os.Stat(plist); err == nil {
			t.Errorf("%v should not write a plist", bad)
			os.Remove(plist)
		}
	}
}

// TestUninstallRemovesBootPlist checks that uninstall also removes the boot plist.
func TestUninstallRemovesBootPlist(t *testing.T) {
	t.Parallel()
	u := UninstallScript("")
	if !strings.Contains(u, "rm -f \""+BootDaemonPath+"\"") {
		t.Error("UninstallScript should remove the boot plist")
	}
	if !strings.Contains(u, "unwatch") {
		t.Error("UninstallScript should stop the watcher")
	}
	if !strings.Contains(u, "rm -f /var/log/spoofdpi-tr-*.log") {
		t.Error("UninstallScript should remove the logs")
	}
	if !strings.Contains(u, "rm -f \""+WatchPidPath+"\"") {
		t.Error("UninstallScript should remove the watcher pid file")
	}
}

// startDummy starts a sleeping process and reaps it with Wait (a zombie still
// shows lstart in ps).
func startDummy(t *testing.T, secs string) *exec.Cmd {
	t.Helper()
	c := exec.Command("sleep", secs)
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	go c.Wait()
	t.Cleanup(func() { _ = c.Process.Kill() })
	return c
}

func waitFor(d time.Duration, cond func() bool) bool {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if cond() {
			return true
		}
	}
	return cond()
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// TestHelperWatchRunsStopWhenTargetDies checks in real bash that the watcher
// runs do_stop when the target dies, not while it lives, and then removes the
// pid file.
func TestHelperWatchRunsStopWhenTargetDies(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	pidfile, marker, plist := filepath.Join(dir, "w.pid"), filepath.Join(dir, "stopped"), filepath.Join(dir, "boot.plist")

	long := startDummy(t, "30")
	out, err := helperRun(t, plist, pidfile, marker, "watch", strconv.Itoa(long.Process.Pid))
	if err != nil {
		t.Fatalf("watch: %v\n%s", err, out)
	}
	if !exists(pidfile) {
		t.Fatal("watch should write the pid file")
	}
	if waitFor(500*time.Millisecond, func() bool { return exists(marker) }) {
		t.Fatal("do_stop must not run while the target lives")
	}
	_ = long.Process.Kill()
	if !waitFor(5*time.Second, func() bool { return exists(marker) }) {
		t.Fatal("do_stop should run when the target dies")
	}
	if !waitFor(2*time.Second, func() bool { return !exists(pidfile) }) {
		t.Error("the watcher should remove the pid file")
	}
}

// TestHelperUnwatch checks that unwatch kills the watcher (stop no longer runs
// when the target dies later) and removes the pid file.
func TestHelperUnwatch(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	pidfile, marker, plist := filepath.Join(dir, "w.pid"), filepath.Join(dir, "stopped"), filepath.Join(dir, "boot.plist")
	target := startDummy(t, "30")
	if out, err := helperRun(t, plist, pidfile, marker, "watch", strconv.Itoa(target.Process.Pid)); err != nil {
		t.Fatalf("watch: %v\n%s", err, out)
	}
	raw, err := os.ReadFile(pidfile)
	if err != nil {
		t.Fatal(err)
	}
	wpid, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
	if out, err := helperRun(t, plist, pidfile, marker, "unwatch"); err != nil {
		t.Fatalf("unwatch: %v\n%s", err, out)
	}
	if exists(pidfile) {
		t.Error("unwatch should remove the pid file")
	}
	if !waitFor(2*time.Second, func() bool { return syscall.Kill(wpid, 0) != nil }) {
		t.Error("unwatch should kill the watcher")
	}
	_ = target.Process.Kill()
	if waitFor(500*time.Millisecond, func() bool { return exists(marker) }) {
		t.Error("do_stop must not run after unwatch")
	}
}

// TestHelperWatchRejectsBadPid checks that watch validates the pid at the privilege boundary.
func TestHelperWatchRejectsBadPid(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	pidfile, plist := filepath.Join(dir, "w.pid"), filepath.Join(dir, "boot.plist")
	for _, bad := range []string{"abc", "0", "1;rm", "123456789", "-1", ""} {
		out, err := helperRun(t, plist, pidfile, "", "watch", bad)
		ee, ok := err.(*exec.ExitError)
		if !ok || ee.ExitCode() != 2 {
			t.Errorf("watch %q should exit 2: %v\n%s", bad, err, out)
		}
	}
	// A well-formed pid that does not exist: exit 1, no pid file.
	if _, err := helperRun(t, plist, pidfile, "", "watch", "99999999"); err == nil {
		t.Error("a nonexistent pid should exit 1")
	}
	if exists(pidfile) {
		t.Error("a failed watch must not write the pid file")
	}
}

// TestHelperStatusWatchLine checks that status prints a watch line.
func TestHelperStatusWatchLine(t *testing.T) {
	t.Parallel()
	for _, want := range []string{"watch: aktif", "watch: yok", "watcher_pid"} {
		if !strings.Contains(testHelper(), want) {
			t.Errorf("helper should contain %q", want)
		}
	}
}
