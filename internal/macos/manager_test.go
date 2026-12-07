package macos

import "testing"

func TestProtectionOnNeedsAllThreeHalves(t *testing.T) {
	const all = "tpws: calisiyor\npf-anchor: dolu\ndns: dolu\n"
	if !ProtectionOn(all) {
		t.Error("üç yarı da tamamsa koruma açık sayılmalı")
	}
	for _, bad := range []string{
		"tpws: durdu\npf-anchor: dolu\ndns: dolu\n",
		"tpws: calisiyor\npf-anchor: bos\ndns: dolu\n",
		"tpws: calisiyor\npf-anchor: dolu\ndns: bos\n",
		"tpws: calisiyor\npf-anchor: dolu\n", // eski helper: dns satırı yok
		"",
	} {
		if ProtectionOn(bad) {
			t.Errorf("koruma açık sayılmamalı: %q", bad)
		}
	}
}
