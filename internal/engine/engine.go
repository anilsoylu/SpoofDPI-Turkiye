// Package engine locates the tpws binary and writes the hostlist and exclude
// files it reads. Root operations live in the helper script.
package engine

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/anilsoylu/SpoofDPI-Turkiye/internal/config"
)

// dataPath returns a path under config.Dir (~/.spoofdpi-tr), falling back to a
// relative .spoofdpi-tr when the home directory cannot be resolved.
func dataPath(parts ...string) string {
	dir, err := config.Dir()
	if err != nil {
		dir = ".spoofdpi-tr"
	}
	return filepath.Join(append([]string{dir}, parts...)...)
}

// BinPath returns the tpws binary path, ~/.spoofdpi-tr/bin/tpws.
func BinPath() string {
	return dataPath("bin", "tpws")
}

// IsInstalled reports whether the tpws binary exists.
func IsInstalled() bool {
	info, err := os.Stat(BinPath())
	if err != nil {
		return false
	}
	return !info.IsDir()
}

// HostlistPath returns the absolute hostlist path, ~/.spoofdpi-tr/hostlist.txt.
func HostlistPath() string {
	return dataPath("hostlist.txt")
}

// WriteHostlist writes the normalized domains, one per line, to HostlistPath.
// tpws applies subdomains automatically, so plain domains are enough.
func WriteHostlist(domains []string) error {
	path := HostlistPath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	norm := config.NormalizeDomains(domains)
	var sb strings.Builder
	for _, d := range norm {
		sb.WriteString(d)
		sb.WriteString("\n")
	}
	return os.WriteFile(path, []byte(sb.String()), 0o644)
}
