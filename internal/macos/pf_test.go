package macos

import (
	"strings"
	"testing"
)

// legacyPFConf, eski sürümün yamaladığı pf.conf'u temsil eder.
const legacyPFConf = "scrub-anchor \"com.apple/*\"\nnat-anchor \"com.apple/*\"\nrdr-anchor \"com.apple/*\"\n" +
	"rdr-anchor \"spoofdpi-tr\"\n" +
	"dummynet-anchor \"com.apple/*\"\nanchor \"com.apple/*\"\nload anchor \"com.apple\" from \"/etc/pf.anchors/com.apple\"\n" +
	"anchor \"spoofdpi-tr\"\nload anchor \"spoofdpi-tr\" from \"/etc/pf.anchors/spoofdpi-tr\"\n"

func TestPFConfWithoutAnchorRemoves(t *testing.T) {
	restored := PFConfWithoutAnchor(legacyPFConf)
	if strings.Contains(restored, `"spoofdpi-tr"`) {
		t.Errorf("anchor satırları silinmedi:\n%s", restored)
	}
	for _, keep := range []string{`rdr-anchor "com.apple/*"`, `anchor "com.apple/*"`, `load anchor "com.apple"`} {
		if !strings.Contains(restored, keep) {
			t.Errorf("Apple satırı korunmalı: %q\n%s", keep, restored)
		}
	}
}

func TestHasLegacyAnchor(t *testing.T) {
	if !HasLegacyAnchor(legacyPFConf) {
		t.Error("eski anchor satırları algılanmalı")
	}
	if HasLegacyAnchor(PFConfWithoutAnchor(legacyPFConf)) {
		t.Error("temiz pf.conf'ta eski anchor algılanmamalı")
	}
	// com.apple/spoofdpi-tr alt anchor'ı pf.conf'ta geçmez ama geçse bile eski
	// satır sayılmamalı (tam ad eşleşmesi).
	if HasLegacyAnchor(`anchor "com.apple/spoofdpi-tr"` + "\n") {
		t.Error("com.apple/spoofdpi-tr eski anchor sayılmamalı")
	}
}
