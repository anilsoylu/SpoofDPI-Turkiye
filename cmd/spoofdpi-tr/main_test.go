package main

import (
	"errors"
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

func TestUninstall(t *testing.T) {
	adminOK := func(adminCalls, dirCalls *int) (func(string, string) error, func() error) {
		return func(string, string) error { *adminCalls++; return nil },
			func() error { *dirCalls++; return nil }
	}

	// Unreadable pf.conf still runs the admin cleanup and removes the user dir.
	var admin, dir int
	run, rm := adminOK(&admin, &dir)
	if err := uninstall(nil, errors.New("read failed"), run, rm); err != nil {
		t.Errorf("unreadable pf.conf: unexpected error %v", err)
	}
	if admin != 1 || dir != 1 {
		t.Errorf("unreadable pf.conf: admin=%d dir=%d, want 1 and 1", admin, dir)
	}

	// A failed admin run (cancelled dialog) keeps the user dir and returns an error.
	admin, dir = 0, 0
	_, rm = adminOK(&admin, &dir)
	failing := func(string, string) error { admin++; return errors.New("cancelled") }
	if err := uninstall([]byte("x"), nil, failing, rm); err == nil {
		t.Error("admin failure: want an error")
	}
	if dir != 0 {
		t.Errorf("admin failure: user dir removed %d times, want 0", dir)
	}
}
