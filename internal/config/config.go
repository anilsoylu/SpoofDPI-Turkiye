package config

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// Config is the persistent user configuration, stored in ~/.spoofdpi-tr/config.json.
type Config struct {
	// Port is the local port tpws listens on; PF redirects 443 traffic to it.
	Port int `json:"port"`
	// Domains go into the tpws hostlist; plain domains cover their subdomains.
	Domains []string `json:"domains"`
	// Mode is ModeApp (protection only while the menu bar app runs) or
	// ModeAlways (also starts at boot). Empty means ModeApp; see RunMode.
	Mode string `json:"mode,omitempty"`
	// Wanted is the user's intent: `on` stores true, `off` false. The app
	// restores protection at launch when it is true. nil means never saved.
	Wanted *bool `json:"wanted,omitempty"`
}

// Run modes.
const (
	ModeApp    = "app"
	ModeAlways = "always"
)

// ValidateMode checks that m is a known mode.
func ValidateMode(m string) error {
	if m != ModeApp && m != ModeAlways {
		return fmt.Errorf("mod %q geçersiz; %s ya da %s olmalı", m, ModeApp, ModeAlways)
	}
	return nil
}

// RunMode returns the effective mode; anything but exactly "always" is ModeApp.
func (c *Config) RunMode() string {
	if c.Mode == ModeAlways {
		return ModeAlways
	}
	return ModeApp
}

// Default returns the first-run configuration. Domains start empty; blocklist
// categories fill them.
func Default() *Config {
	return &Config{
		// 988 avoids common developer ports (8080, 8081, 19000 for Expo/Metro).
		Port:    988,
		Domains: []string{},
	}
}

// NormalizeDomains trims, lowercases, strips "*." and "." prefixes, drops
// empty entries and duplicates, and sorts.
//
// Security: only valid domains (see ValidDomain) are kept. Invalid or
// injection-looking input (`evil.com;rm`, `$(...)`, whitespace, newlines) is
// dropped silently, so unchecked user text never reaches the root helper, PF or
// the line-based hostlist file.
func NormalizeDomains(in []string) []string {
	valid, _ := SplitDomains(in)
	return valid
}

// SplitDomains normalizes like NormalizeDomains and also returns the trimmed
// original entries that were dropped as invalid. Empty entries and duplicates
// are skipped silently and are not reported as rejected.
func SplitDomains(in []string) (valid, rejected []string) {
	seen, seenRejected := map[string]bool{}, map[string]bool{}
	for _, raw := range in {
		trimmed := strings.TrimSpace(raw)
		d := strings.ToLower(trimmed)
		d = strings.TrimPrefix(d, "*.")
		d = strings.TrimPrefix(d, ".")
		if trimmed == "" || seen[d] || seenRejected[trimmed] {
			continue
		}
		if d == "" || !ValidDomain(d) {
			seenRejected[trimmed] = true
			rejected = append(rejected, trimmed)
			continue
		}
		seen[d] = true
		valid = append(valid, d)
	}
	sort.Strings(valid)
	return valid, rejected
}

// ValidDomain reports whether a normalized domain is a safe, syntactically
// valid host name: only [a-z0-9.-], at least one dot, no leading or trailing
// dot or hyphen, no empty label, labels of 1-63 characters, 253 in total. This
// rejects shell metacharacters and other injection payloads.
func ValidDomain(d string) bool {
	if len(d) == 0 || len(d) > 253 {
		return false
	}
	if !strings.Contains(d, ".") {
		return false
	}
	if d[0] == '.' || d[0] == '-' || d[len(d)-1] == '.' || d[len(d)-1] == '-' {
		return false
	}
	labelLen := 0
	prevDot := false
	for i := 0; i < len(d); i++ {
		c := d[i]
		switch {
		case c == '.':
			if prevDot || labelLen == 0 {
				return false // empty label
			}
			prevDot = true
			labelLen = 0
			continue
		case c >= 'a' && c <= 'z':
		case c >= '0' && c <= '9':
		case c == '-':
			// No hyphen at the start or end of a label.
			if labelLen == 0 || (i+1 < len(d) && d[i+1] == '.') {
				return false
			}
		default:
			return false // disallowed character
		}
		prevDot = false
		labelLen++
		if labelLen > 63 {
			return false
		}
	}
	return true
}

// Dir returns the configuration directory, ~/.spoofdpi-tr.
func Dir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".spoofdpi-tr"), nil
}

// Path returns the config.json path.
func Path() (string, error) {
	dir, err := Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, "config.json"), nil
}

// Load reads config.json; a missing file yields Default, not an error.
func Load() (*Config, error) {
	p, err := Path()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(p)
	if os.IsNotExist(err) {
		return Default(), nil
	}
	if err != nil {
		return nil, err
	}
	var c Config
	if err := json.Unmarshal(data, &c); err != nil {
		return nil, err
	}
	return &c, nil
}

// ValidatePort checks that p is a valid TCP port.
func ValidatePort(p int) error {
	if p < 1 || p > 65535 {
		return fmt.Errorf("port 1-65535 aralığında olmalı, verilen: %d", p)
	}
	return nil
}

// Save writes the configuration, creating the directory (0700) if needed.
func (c *Config) Save() error {
	dir, err := Dir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	p, err := Path()
	if err != nil {
		return err
	}
	// A nil slice would marshal as null, which the menu bar app cannot decode.
	if c.Domains == nil {
		c.Domains = []string{}
	}
	data, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(p, data, 0o600)
}
