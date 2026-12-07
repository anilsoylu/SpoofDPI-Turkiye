package main

import "testing"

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
