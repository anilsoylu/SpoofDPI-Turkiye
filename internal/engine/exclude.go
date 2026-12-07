package engine

import (
	"os"
	"path/filepath"
	"strings"
)

// DesyncExcludes are hosts relayed plainly, without desync (tpws
// --hostlist-exclude). They are not blocked by DPI but cannot handle the
// split+oob desync:
//
//	dl2.discordapp.net: the Discord desktop update CDN. It never answers a
//	desynced ClientHello (handshake hangs until the 15s timeout), while a plain
//	relay or direct connection returns 200 in about 0.2s.
//
// An exclude only matters when its parent domain is in the hostlist; the
// default Discord list no longer has discordapp.net, but users may add it.
// Keep the list narrow: a blocked host must never get this exemption.
var DesyncExcludes = []string{
	"dl2.discordapp.net",
}

// ExcludePath returns the absolute exclude file path, ~/.spoofdpi-tr/excludes.txt.
func ExcludePath() string {
	return dataPath("excludes.txt")
}

// WriteExcludes writes DesyncExcludes, one host per line, to ExcludePath.
func WriteExcludes() error {
	path := ExcludePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return os.WriteFile(path, []byte(strings.Join(DesyncExcludes, "\n")+"\n"), 0o644)
}
