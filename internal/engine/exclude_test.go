package engine

import (
	"os"
	"testing"
)

func TestWriteExcludes(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	if err := WriteExcludes(); err != nil {
		t.Fatalf("WriteExcludes: %v", err)
	}
	data, err := os.ReadFile(ExcludePath())
	if err != nil {
		t.Fatalf("read excludes: %v", err)
	}
	got := string(data)
	want := "dl2.discordapp.net\n"
	if got != want {
		t.Errorf("excludes=%q, want %q", got, want)
	}
}
