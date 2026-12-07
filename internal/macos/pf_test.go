package macos

import (
	"strings"
	"testing"
)

// legacyPFConf is the pf.conf an old version patched.
const legacyPFConf = "scrub-anchor \"com.apple/*\"\nnat-anchor \"com.apple/*\"\nrdr-anchor \"com.apple/*\"\n" +
	"rdr-anchor \"spoofdpi-tr\"\n" +
	"dummynet-anchor \"com.apple/*\"\nanchor \"com.apple/*\"\nload anchor \"com.apple\" from \"/etc/pf.anchors/com.apple\"\n" +
	"anchor \"spoofdpi-tr\"\nload anchor \"spoofdpi-tr\" from \"/etc/pf.anchors/spoofdpi-tr\"\n"

func TestPFConfWithoutAnchorRemoves(t *testing.T) {
	restored := PFConfWithoutAnchor(legacyPFConf)
	if strings.Contains(restored, `"spoofdpi-tr"`) {
		t.Errorf("anchor lines were not removed:\n%s", restored)
	}
	for _, keep := range []string{`rdr-anchor "com.apple/*"`, `anchor "com.apple/*"`, `load anchor "com.apple"`} {
		if !strings.Contains(restored, keep) {
			t.Errorf("Apple line should be kept: %q\n%s", keep, restored)
		}
	}
}

func TestHasLegacyAnchor(t *testing.T) {
	if !HasLegacyAnchor(legacyPFConf) {
		t.Error("legacy anchor lines should be detected")
	}
	if HasLegacyAnchor(PFConfWithoutAnchor(legacyPFConf)) {
		t.Error("a clean pf.conf should have no legacy anchor")
	}
	// The com.apple/spoofdpi-tr sub-anchor must not count as legacy (exact
	// name match).
	if HasLegacyAnchor(`anchor "com.apple/spoofdpi-tr"` + "\n") {
		t.Error("com.apple/spoofdpi-tr must not count as a legacy anchor")
	}
}
