package config

import (
	"os"
	"reflect"
	"strings"
	"testing"
)

func TestSaveLoadRoundTrip(t *testing.T) {
	// Point HOME at a temp dir so the real user config is never touched.
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)

	want := Default()
	want.Port = 988
	want.Domains = []string{"discord.com", "discord.gg"}
	if err := want.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}

	got, err := Load()
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if got.Port != 988 {
		t.Errorf("want port 988, got %d", got.Port)
	}
	if len(got.Domains) != 2 {
		t.Errorf("want 2 domains, got %d", len(got.Domains))
	}
}

func TestLoadMissingReturnsDefault(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	c, err := Load()
	if err != nil {
		t.Fatalf("missing config should not fail: %v", err)
	}
	if c.Port != 988 {
		t.Errorf("missing config should return Default(), got port %d", c.Port)
	}
}

func TestNormalizeDomains(t *testing.T) {
	in := []string{
		"  Discord.com ",
		"*.discord.gg",
		".discordapp.com",
		"discord.com", // duplicate
		"",
		"  ",
		"DISCORD.GG", // same result as *.discord.gg
	}
	got := NormalizeDomains(in)
	want := []string{"discord.com", "discord.gg", "discordapp.com"}
	if len(got) != len(want) {
		t.Fatalf("normalize: want %d items, got %d: %v", len(want), len(got), got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("normalize[%d]=%q, want %q (all: %v)", i, got[i], want[i], got)
		}
	}
}

func TestValidDomain(t *testing.T) {
	valid := []string{
		"discord.com",
		"a.b.c.example.co.uk",
		"xn--nxasmq6b.example.com", // punycode
		"my-host.example.org",
		"1.2.3.4.sslip.io",
	}
	for _, d := range valid {
		if !ValidDomain(d) {
			t.Errorf("ValidDomain(%q)=false, want true", d)
		}
	}

	invalid := []string{
		"",                  // empty
		"nodot",             // no dot
		".leading.com",      // leading dot
		"trailing.com.",     // trailing dot
		"-lead.com",         // leading hyphen
		"trail-.com",        // trailing hyphen in label
		"a..b.com",          // consecutive dots
		"evil.com;rm -rf /", // shell metacharacter
		"$(reboot).com",     // command substitution
		"a`whoami`.com",     // backtick
		"a b.com",           // space
		"a\n.com",           // newline
		"under_score.com",   // underscore
		"UPPER.com",         // uppercase (rejected before normalization)
		"a|b.com",           // pipe
		"a/b.com",           // slash
	}
	for _, d := range invalid {
		if ValidDomain(d) {
			t.Errorf("ValidDomain(%q)=true, want false", d)
		}
	}
}

func TestNormalizeDomainsRejectsInjection(t *testing.T) {
	in := []string{
		"discord.com",
		"evil.com;rm -rf /",
		"$(reboot).com",
		"a b.com",
		"good.example.org",
		"a`id`.com",
		"nodot",
	}
	got := NormalizeDomains(in)
	want := map[string]bool{"discord.com": true, "good.example.org": true}
	if len(got) != len(want) {
		t.Fatalf("normalize should drop injection input, got %v", got)
	}
	for _, d := range got {
		if !want[d] {
			t.Errorf("unexpected domain passed: %q", d)
		}
	}
}

func TestValidatePort(t *testing.T) {
	// Invalid ports must fail.
	for _, p := range []int{0, -1, 65536, -1000} {
		if err := ValidatePort(p); err == nil {
			t.Errorf("ValidatePort(%d) should fail", p)
		}
	}
	// Valid ports must pass.
	for _, p := range []int{1, 80, 443, 8080, 65535} {
		if err := ValidatePort(p); err != nil {
			t.Errorf("ValidatePort(%d) should pass, got %v", p, err)
		}
	}
}

func TestModeRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	c := Default()
	c.Mode = ModeAlways
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	got, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.RunMode() != ModeAlways {
		t.Errorf("want always, got %q", got.RunMode())
	}
}

func TestValidateMode(t *testing.T) {
	for _, ok := range []string{ModeApp, ModeAlways} {
		if err := ValidateMode(ok); err != nil {
			t.Errorf("%q should be valid: %v", ok, err)
		}
	}
	for _, bad := range []string{"", "boot", "ALWAYS", "app;rm"} {
		if err := ValidateMode(bad); err == nil {
			t.Errorf("%q should be rejected", bad)
		}
	}
}

func TestRunModeUnknownIsApp(t *testing.T) {
	for _, m := range []string{"", "Always", "ALWAYS", "boot", "app"} {
		if got := (&Config{Mode: m}).RunMode(); got != ModeApp {
			t.Errorf("Mode=%q: want app, got %q", m, got)
		}
	}
	if got := (&Config{Mode: "always"}).RunMode(); got != ModeAlways {
		t.Errorf("want always, got %q", got)
	}
}

func TestWantedRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.Wanted != nil {
		t.Fatalf("unsaved intent should be nil, got %v", *c.Wanted)
	}
	for _, v := range []bool{true, false} {
		c.Wanted = &v
		if err := c.Save(); err != nil {
			t.Fatal(err)
		}
		got, err := Load()
		if err != nil {
			t.Fatal(err)
		}
		if got.Wanted == nil || *got.Wanted != v {
			t.Errorf("want wanted=%v, got %v", v, got.Wanted)
		}
	}
}

func TestSaveWritesEmptyDomainsNotNull(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	c := Default()
	c.Domains = nil
	if err := c.Save(); err != nil {
		t.Fatalf("Save: %v", err)
	}
	p, err := Path()
	if err != nil {
		t.Fatalf("Path: %v", err)
	}
	raw, err := os.ReadFile(p)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if strings.Contains(string(raw), `"domains": null`) || !strings.Contains(string(raw), `"domains": []`) {
		t.Errorf(`want "domains": [] in saved file, got:\n%s`, raw)
	}
}

func TestSplitDomains(t *testing.T) {
	valid, rejected := SplitDomains([]string{
		" Discord.com ", "*.discord.gg", "discord.com", "", "  ",
		"foo", " evil.com;rm ", "a b.com", "foo", "*.",
	})
	if want := []string{"discord.com", "discord.gg"}; !reflect.DeepEqual(valid, want) {
		t.Errorf("valid: want %v, got %v", want, valid)
	}
	if want := []string{"foo", "evil.com;rm", "a b.com", "*."}; !reflect.DeepEqual(rejected, want) {
		t.Errorf("rejected: want %v, got %v", want, rejected)
	}
}
