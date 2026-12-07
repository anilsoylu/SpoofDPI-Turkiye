package macos

import (
	"strings"
	"testing"
)

func TestRefreshHelperScript(t *testing.T) {
	s := refreshHelperScript("# clean\n")
	for _, want := range []string{
		"cat > \"" + HelperPath + "\"",
		"chown root:wheel \"" + HelperPath + "\"",
		"chmod 755 \"" + HelperPath + "\"",
		"SPOOFDPI_TR_EOF",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("yenileme betiği %q içermeli", want)
		}
	}
	// Yenileme SADECE helper dosyasına dokunur; sudoers/pf.conf/plist yazmamalı.
	for _, dont := range []string{SudoersPath, PFConfPath, LaunchDaemonPath} {
		if strings.Contains(s, "cat > \""+dont+"\"") {
			t.Errorf("yenileme betiği %q dosyasına YAZMAMALI", dont)
		}
	}
}
