package macos

import (
	"fmt"
	"os"
	"strings"

	"github.com/anilsoylu/SpoofDPI-Turkiye/internal/engine"
)

// ExpectedHelper returns the helper text that should be on disk.
func ExpectedHelper() string {
	return HelperScript(engine.BinPath(), engine.HostlistPath(), engine.ExcludePath())
}

// HelperStale compares the installed helper byte for byte with ExpectedHelper.
// The file is world-readable, so no privileges are needed. A missing or
// unreadable file returns (true, err).
func HelperStale() (bool, error) {
	data, err := os.ReadFile(HelperPath)
	if err != nil {
		return true, err
	}
	return string(data) != ExpectedHelper(), nil
}

// refreshHelperScript rewrites the helper and, in the same admin dialog, cleans
// up a legacy pf.conf patch. sudoers and the plist are left alone.
func refreshHelperScript(pfConf string) string {
	var b strings.Builder
	writeHeredoc(&b, HelperPath, ExpectedHelper())
	fmt.Fprintf(&b, "chown root:wheel %q\n", HelperPath)
	fmt.Fprintf(&b, "chmod 755 %q\n", HelperPath)
	b.WriteString(legacyPFCleanupScript(pfConf))
	return b.String()
}

// RefreshHelper replaces the helper with a single admin dialog. Only the
// upgrade-helper command calls it.
func RefreshHelper(pfConf string) error {
	return RunAdmin(refreshHelperScript(pfConf), "SpoofDPI helper güncelleme izni (tek seferlik)")
}
