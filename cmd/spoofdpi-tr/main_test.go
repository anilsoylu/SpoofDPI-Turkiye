package main

import (
	"reflect"
	"testing"
)

func TestParsePid(t *testing.T) {
	for _, s := range []string{"", "abc", "12abc", "0", "-5", "1.5", " 7"} {
		if _, err := parsePid(s); err == nil {
			t.Errorf("parsePid(%q) should fail", s)
		}
	}
	if pid, err := parsePid("4242"); err != nil || pid != 4242 {
		t.Errorf("parsePid(4242)=%d,%v", pid, err)
	}
}

func TestParsePort(t *testing.T) {
	for _, s := range []string{"", "988abc", "+80", "-1", "0", "65536", " 80", "8 0", "1.5"} {
		if _, err := parsePort(s); err == nil {
			t.Errorf("parsePort(%q) should fail", s)
		}
	}
	for s, want := range map[string]int{"988": 988, "1": 1, "65535": 65535} {
		if got, err := parsePort(s); err != nil || got != want {
			t.Errorf("parsePort(%q)=%d,%v want %d", s, got, err, want)
		}
	}
}

func TestMergeDomains(t *testing.T) {
	base := []string{"discord.com"}

	got, rejected, err := mergeDomains(base, []string{"b.com", "foo"})
	if err != nil || !reflect.DeepEqual(got, []string{"b.com", "discord.com"}) || !reflect.DeepEqual(rejected, []string{"foo"}) {
		t.Errorf("partial: got %v, %v, %v", got, rejected, err)
	}

	// Every argument invalid: error, so the caller never saves.
	if _, rejected, err := mergeDomains(base, []string{"foo", "bar"}); err == nil || len(rejected) != 2 {
		t.Errorf("all invalid: want error and 2 rejected, got %v, %v", rejected, err)
	}

	// set with no arguments clears the list.
	if got, _, err := mergeDomains(nil, nil); err != nil || len(got) != 0 {
		t.Errorf("no args: got %v, %v", got, err)
	}
}
