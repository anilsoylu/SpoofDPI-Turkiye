package engine

import (
	"os"
	"strings"
	"testing"
)

func TestHostlistPathAbsolute(t *testing.T) {
	p := HostlistPath()
	if !strings.HasSuffix(p, "hostlist.txt") {
		t.Errorf("HostlistPath should end with hostlist.txt: %q", p)
	}
}

func TestWriteHostlist(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	if err := WriteHostlist([]string{"Discord.GG", "*.discord.com", "discord.gg"}); err != nil {
		t.Fatalf("WriteHostlist: %v", err)
	}
	data, err := os.ReadFile(HostlistPath())
	if err != nil {
		t.Fatalf("read hostlist: %v", err)
	}
	got := string(data)
	// Normalized: lowercase, "*." stripped, deduplicated, sorted, one per line.
	want := "discord.com\ndiscord.gg\n"
	if got != want {
		t.Errorf("hostlist=%q, want %q", got, want)
	}
}
