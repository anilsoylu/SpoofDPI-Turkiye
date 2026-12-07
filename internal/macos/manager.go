package macos

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/anilsoylu/SpoofDPI-Turkiye/internal/engine"
)

// CurrentUser returns the login user name used in the sudoers rule.
func CurrentUser() (string, error) {
	u, err := user.Current()
	if err != nil {
		return "", err
	}
	return u.Username, nil
}

// Status lines the helper prints when each part of the protection is in place.
const (
	StatusTpwsRunning  = "tpws: calisiyor"
	StatusAnchorLoaded = "pf-anchor: dolu"
	StatusDNSSet       = "dns: dolu"
)

// ProtectionLine is the verdict line `spoofdpi-tr status` prints; the menu bar
// app reads it back verbatim.
func ProtectionLine(on bool) string {
	if on {
		return "Koruma : acik"
	}
	return "Koruma : kapali"
}

// IsRunning asks the helper whether tpws is running; any error reads as false.
func IsRunning() bool {
	out, err := exec.Command("sudo", "-n", HelperPath, "status").Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), StatusTpwsRunning)
}

// ProtectionOn reports from the helper status output whether protection is
// really on: tpws running, the PF anchor loaded and, when domainCount > 0, the
// split-DNS files in place. With no domains there is nothing to resolve, so
// "dns: bos" must not read as off.
func ProtectionOn(statusOut string, domainCount int) bool {
	wants := []string{StatusTpwsRunning, StatusAnchorLoaded}
	if domainCount > 0 {
		wants = append(wants, StatusDNSSet)
	}
	for _, want := range wants {
		if !strings.Contains(statusOut, want) {
			return false
		}
	}
	return true
}

// On writes the hostlist and excludes files, then runs `helper start`. The
// helper always restarts tpws, so it re-reads the fresh hostlist.
func On(tpwsPort int, domains []string) error {
	if err := engine.WriteHostlist(domains); err != nil {
		return fmt.Errorf("hostlist yazılamadı: %w", err)
	}
	if err := engine.WriteExcludes(); err != nil {
		return fmt.Errorf("excludes yazılamadı: %w", err)
	}
	return runHelper("start", strconv.Itoa(tpwsPort))
}

// Off stops the service through the helper.
func Off() error {
	return runHelper("stop")
}

// Autostart writes the boot job that starts protection on port (mode=always).
func Autostart(port int) error {
	return runHelper("autostart", strconv.Itoa(port))
}

// AutostartOff rewrites the boot job as a stop-at-boot job (mode=app).
func AutostartOff() error {
	return runHelper("autostart", "off")
}

// Watch starts a watcher that stops protection when pid dies.
func Watch(pid int) error {
	return runHelper("watch", strconv.Itoa(pid))
}

// Unwatch stops the watcher.
func Unwatch() error {
	return runHelper("unwatch")
}

func runHelper(args ...string) error {
	cmd := exec.Command("sudo", append([]string{"-n", HelperPath}, args...)...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// Status returns the helper's raw status text.
func Status() (string, error) {
	out, err := exec.Command("sudo", "-n", HelperPath, "status").CombinedOutput()
	return string(out), err
}

// InstallScript returns the root bash script run in one admin dialog: it
// writes the helper (root:wheel 0755), writes the sudoers rule (0440, checked
// with visudo -cf) and cleans up a legacy pf.conf patch.
//
// It does not write the LaunchDaemon plist: the helper's write_plist is the
// only producer, and `helper start <port>` writes it with the current port.
func InstallScript(pfConf string, tpwsBin string, sudoUser string) string {
	helper := HelperScript(tpwsBin, engine.HostlistPath(), engine.ExcludePath())
	sudoers := SudoersRule(sudoUser)

	var b strings.Builder
	b.WriteString("set -e\n")
	b.WriteString("mkdir -p /usr/local/libexec\n")

	writeHeredoc(&b, HelperPath, helper)
	fmt.Fprintf(&b, "chown root:wheel %q\n", HelperPath)
	fmt.Fprintf(&b, "chmod 755 %q\n", HelperPath)

	// Validate a temporary file before moving it into place.
	tmpSudoers := SudoersPath + ".tmp"
	writeHeredoc(&b, tmpSudoers, sudoers)
	fmt.Fprintf(&b, "chmod 440 %q\n", tmpSudoers)
	fmt.Fprintf(&b, "visudo -cf %q\n", tmpSudoers)
	fmt.Fprintf(&b, "mv %q %q\n", tmpSudoers, SudoersPath)

	b.WriteString(legacyPFCleanupScript(pfConf))

	// The helper writes the plist into this directory.
	fmt.Fprintf(&b, "mkdir -p %q\n", filepath.Dir(LaunchDaemonPath))

	return b.String()
}

// UninstallScript returns the root script for one admin dialog. The helper's
// `stop` empties the anchor and removes the resolver files; a legacy pf.conf
// patch is cleaned up too.
func UninstallScript(pfConf string) string {
	var b strings.Builder
	// Keep going after a failure; the pfctl result is checked explicitly.
	b.WriteString("set +e\n")

	// Best-effort stop.
	fmt.Fprintf(&b, "%q unwatch 2>/dev/null\n", HelperPath)
	fmt.Fprintf(&b, "%q stop 2>/dev/null\n", HelperPath)

	b.WriteString(legacyPFCleanupScript(pfConf))

	// Remove the plists, helper and sudoers rule regardless of the pf result.
	for _, p := range []string{LaunchDaemonPath, BootDaemonPath, HelperPath, SudoersPath} {
		fmt.Fprintf(&b, "rm -f %q\n", p)
	}
	// Launchd logs and the watcher pid file.
	b.WriteString("rm -f /var/log/spoofdpi-tr-*.log\n")
	fmt.Fprintf(&b, "rm -f %q\n", WatchPidPath)
	return b.String()
}

// legacyPFCleanupScript returns the script part that removes the anchor lines
// an old version added to pf.conf, plus its anchor file (empty when pf.conf has
// none). It is safe under both `set -e` and `set +e`.
//
// Boot safety: deleting the anchor file while pf.conf still has a
// `load anchor ... from <AnchorPath>` line makes `pfctl -f /etc/pf.conf` fail
// at boot and breaks the network. So the order is strict:
//
//  1. write pf.conf without the anchor lines;
//  2. run pfctl -f /etc/pf.conf and check that it succeeds;
//  3. only then delete the anchor file, otherwise keep it and report the error.
func legacyPFCleanupScript(pfConf string) string {
	if !HasLegacyAnchor(pfConf) {
		return ""
	}
	var b strings.Builder
	writeHeredoc(&b, PFConfPath, PFConfWithoutAnchor(pfConf))
	fmt.Fprintf(&b, "if pfctl -f %q; then\n", PFConfPath)
	fmt.Fprintf(&b, "  rm -f %q\n", AnchorPath)
	// Also flush the rules the old anchor still has loaded.
	fmt.Fprintf(&b, "  pfctl -a %q -F all 2>/dev/null || true\n", AnchorName)
	b.WriteString("else\n")
	fmt.Fprintf(&b, "  echo \"HATA: pfctl -f %s basarisiz — anchor dosyasi (%s) KORUNDU; pf.conf butunlugu icin manuel kontrol gerekli.\" >&2\n", PFConfPath, AnchorPath)
	b.WriteString("fi\n")
	return b.String()
}

// writeHeredoc writes content to path through a quoted heredoc, so $ and
// backticks in it are not expanded.
func writeHeredoc(b *strings.Builder, path, content string) {
	const delim = "SPOOFDPI_TR_EOF"
	fmt.Fprintf(b, "cat > %q <<'%s'\n", path, delim)
	b.WriteString(content)
	if !strings.HasSuffix(content, "\n") {
		b.WriteString("\n")
	}
	fmt.Fprintf(b, "%s\n", delim)
}

// RunAdmin runs bashScript through one macOS admin dialog (osascript). The
// script goes to a temp file that runs as `bash <file>`, which avoids quoting
// problems.
func RunAdmin(bashScript, prompt string) error {
	tmp, err := os.CreateTemp("", "spoofdpi-tr-*.sh")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(bashScript); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	inner := fmt.Sprintf("/bin/bash %s", shellQuote(tmp.Name()))
	osa := fmt.Sprintf("do shell script %s with prompt %s with administrator privileges",
		appleScriptQuote(inner), appleScriptQuote(prompt))

	cmd := exec.Command("osascript", "-e", osa)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// shellQuote single-quotes s for a POSIX shell.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// appleScriptQuote returns s as an AppleScript string literal.
func appleScriptQuote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}
