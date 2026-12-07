// Package macos generates the PF rules, the root helper script and the admin
// install/uninstall scripts, and wraps the helper calls. The real pfctl calls
// live in the helper script.
package macos

import "strings"

// PFAnchor is a sub-anchor of Apple's own anchor: the stock /etc/pf.conf
// already references "com.apple/*", so pf.conf stays untouched.
const PFAnchor = "com.apple/spoofdpi-tr"

// AppleRdrAnchorRef is the line in `pfctl -s nat` showing the main ruleset
// evaluates com.apple sub-anchors.
const AppleRdrAnchorRef = `rdr-anchor "com.apple/*"`

// ResolverDir holds the split-DNS files. Only files whose first line is
// ResolverMarker are ours; others are never touched.
const (
	ResolverDir    = "/etc/resolver"
	ResolverMarker = "# managed by spoofdpi-tr"
)

// AnchorName and AnchorPath exist only to clean up leftovers: old versions
// patched pf.conf and wrote /etc/pf.anchors/spoofdpi-tr.
const AnchorName = "spoofdpi-tr"

// Paths shared by the helper script and the manager.
const (
	AnchorPath       = "/etc/pf.anchors/" + AnchorName // legacy
	PFConfPath       = "/etc/pf.conf"
	HelperPath       = "/usr/local/libexec/spoofdpi-tr-helper"
	SudoersPath      = "/etc/sudoers.d/spoofdpi-tr"
	LaunchDaemonPath = "/Library/LaunchDaemons/com.spoofdpi-tr.plist"
	LaunchDaemonID   = "com.spoofdpi-tr"
	// Boot job for mode=always, written and removed by `helper autostart`.
	BootDaemonPath = "/Library/LaunchDaemons/com.spoofdpi-tr.boot.plist"
	BootDaemonID   = "com.spoofdpi-tr.boot"
	// Pid file of the watcher process.
	WatchPidPath = "/var/run/spoofdpi-tr-watch.pid"
)

// HasLegacyAnchor reports whether pfConf still holds an anchor line from an old version.
func HasLegacyAnchor(pfConf string) bool {
	return PFConfWithoutAnchor(pfConf) != pfConf
}

// PFConfWithoutAnchor drops every line that references our legacy anchor.
func PFConfWithoutAnchor(patched string) string {
	src := strings.Split(patched, "\n")
	var kept []string
	for _, l := range src {
		t := strings.TrimSpace(l)
		if isAnchorLine(t) {
			continue
		}
		kept = append(kept, l)
	}
	return strings.Join(kept, "\n")
}

// isAnchorLine matches the rdr-anchor, anchor and load anchor variants.
func isAnchorLine(t string) bool {
	q := `"` + AnchorName + `"`
	if !strings.Contains(t, q) {
		return false
	}
	return strings.HasPrefix(t, "rdr-anchor ") ||
		strings.HasPrefix(t, "anchor ") ||
		strings.HasPrefix(t, "load anchor ")
}
