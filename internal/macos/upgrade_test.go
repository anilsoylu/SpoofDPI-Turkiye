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
			t.Errorf("refresh script should contain %q", want)
		}
	}
	// The refresh touches only the helper, never sudoers, pf.conf or the plist.
	for _, dont := range []string{SudoersPath, PFConfPath, LaunchDaemonPath} {
		if strings.Contains(s, "cat > \""+dont+"\"") {
			t.Errorf("refresh script must not write %q", dont)
		}
	}
}
