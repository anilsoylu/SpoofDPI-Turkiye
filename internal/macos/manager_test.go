package macos

import "testing"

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
