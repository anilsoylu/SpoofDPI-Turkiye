package main

import "testing"

func TestParsePid(t *testing.T) {
	for _, s := range []string{"", "abc", "12abc", "0", "-5", "1.5", " 7"} {
		if _, err := parsePid(s); err == nil {
			t.Errorf("parsePid(%q) hata vermeli", s)
		}
	}
	if pid, err := parsePid("4242"); err != nil || pid != 4242 {
		t.Errorf("parsePid(4242)=%d,%v", pid, err)
	}
}
