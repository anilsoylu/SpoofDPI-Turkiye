package engine

import (
	"os"
	"path/filepath"
	"testing"
)

// TestBuildFromSourceInvalidRepo checks that a failed clone returns an error
// and leaves the binary alone (no network needed).
func TestBuildFromSourceInvalidRepo(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	if err := BuildFromSource("file:///var/missing/nonexistent-repo"); err == nil {
		t.Fatal("BuildFromSource should fail for an invalid repo")
	}
	if _, err := os.Stat(filepath.Join(tmp, ".spoofdpi-tr", "bin", "tpws")); !os.IsNotExist(err) {
		t.Error("a failed build must not write the binary")
	}
}
