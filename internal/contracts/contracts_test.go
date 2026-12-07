package contracts

import (
	"bytes"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"text/template"

	"github.com/anilsoylu/SpoofDPI-Turkiye/internal/blocklist"
	"github.com/anilsoylu/SpoofDPI-Turkiye/internal/engine"
	"github.com/anilsoylu/SpoofDPI-Turkiye/internal/macos"
)

const swiftDir = "menubar/Sources/SpoofDPITurkiye"

// read returns a repo file by its slash-separated path from the repo root.
func read(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("..", "..", filepath.FromSlash(rel)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// shellVars parses top-level NAME="value" lines (optionally followed by a
// "# comment") of a shell script.
func shellVars(script string) map[string]string {
	re := regexp.MustCompile(`(?m)^([A-Z_]+)="([^"]*)"\s*(?:#.*)?$`)
	vars := map[string]string{}
	for _, m := range re.FindAllStringSubmatch(script, -1) {
		vars[m[1]] = m[2]
	}
	return vars
}

func TestZapretRepoMatchesInstallScript(t *testing.T) {
	got, ok := shellVars(read(t, "install.sh"))["ZAPRET_REPO"]
	if !ok {
		t.Fatal("install.sh: ZAPRET_REPO not found")
	}
	if got != engine.ZapretRepo {
		t.Errorf("install.sh ZAPRET_REPO = %q, internal/engine/update.go ZapretRepo = %q", got, engine.ZapretRepo)
	}
}

func TestUninstallScriptPathsMatchMacos(t *testing.T) {
	vars := shellVars(read(t, "uninstall.sh"))
	want := map[string]string{
		"HELPER_PATH":     macos.HelperPath,
		"SUDOERS_PATH":    macos.SudoersPath,
		"ANCHOR_PATH":     macos.AnchorPath,
		"PF_ANCHOR":       macos.PFAnchor,
		"RESOLVER_DIR":    macos.ResolverDir,
		"RESOLVER_MARKER": macos.ResolverMarker,
		"LAUNCHD_PATH":    macos.LaunchDaemonPath,
		"LAUNCHD_ID":      macos.LaunchDaemonID,
		"BOOT_PATH":       macos.BootDaemonPath,
		"PF_CONF":         macos.PFConfPath,
		"WATCH_PID":       macos.WatchPidPath,
	}
	for name, w := range want {
		got, ok := vars[name]
		if !ok {
			t.Errorf("uninstall.sh: %s not found (internal/macos value %q)", name, w)
			continue
		}
		if got != w {
			t.Errorf("uninstall.sh %s = %q, internal/macos = %q", name, got, w)
		}
	}
}

func TestReleaseAssetNameMatchesInstallScript(t *testing.T) {
	install := read(t, "install.sh")
	binName := shellVars(install)["BIN_NAME"]
	if binName == "" {
		t.Fatal("install.sh: BIN_NAME not found")
	}
	wantAsset := `ASSET="${BIN_NAME}_${TAG#v}_darwin_${ARCH}.tar.gz"`
	if !strings.Contains(install, wantAsset) {
		t.Fatalf("install.sh: asset line %s not found", wantAsset)
	}

	gr := read(t, ".goreleaser.yaml")
	if !strings.Contains(gr, "project_name: "+binName+"\n") {
		t.Errorf(".goreleaser.yaml project_name is not %q (install.sh BIN_NAME)", binName)
	}
	if !strings.Contains(gr, "wrap_in_directory: false") {
		t.Error(`.goreleaser.yaml lacks "wrap_in_directory: false"; install.sh extracts "$tmp/${BIN_NAME}" from the archive root`)
	}

	var tmplText string
	for _, m := range regexp.MustCompile(`(?m)^\s*name_template:\s*'(.*)'\s*$`).FindAllStringSubmatch(gr, -1) {
		if strings.Contains(m[1], ".ProjectName") {
			tmplText = m[1]
		}
	}
	if tmplText == "" {
		t.Fatal(".goreleaser.yaml: archive name_template containing .ProjectName not found")
	}
	tmpl, err := template.New("asset").Parse(tmplText)
	if err != nil {
		t.Fatal(err)
	}
	// goreleaser arch -> the ARCH value install.sh derives from uname -m.
	for goArch, shArch := range map[string]string{"arm64": "arm64", "amd64": "x86_64"} {
		var buf bytes.Buffer
		data := map[string]string{"ProjectName": binName, "Version": "1.2.3", "Os": "darwin", "Arch": goArch}
		if err := tmpl.Execute(&buf, data); err != nil {
			t.Fatal(err)
		}
		got := buf.String() + ".tar.gz"
		want := binName + "_1.2.3_darwin_" + shArch + ".tar.gz"
		if got != want {
			t.Errorf(".goreleaser.yaml renders %q for %s, install.sh downloads %q", got, goArch, want)
		}
	}
}

var (
	swiftString = regexp.MustCompile(`"((?:[^"\\]|\\.)*)"`)
	// swiftToken matches a string literal or a line comment, whichever starts first.
	swiftToken = regexp.MustCompile(`"(?:[^"\\]|\\.)*"|//[^\n]*`)
	// swiftComparison matches a string literal compared with == or !=.
	swiftComparison = regexp.MustCompile(`[=!]=\s*"(?:[^"\\]|\\.)*"`)
)

// stripSwiftComments removes line comments, leaving string literals intact.
func stripSwiftComments(src string) string {
	return swiftToken.ReplaceAllStringFunc(src, func(m string) string {
		if strings.HasPrefix(m, "//") {
			return ""
		}
		return m
	})
}

func swiftFiles(t *testing.T) map[string]string {
	t.Helper()
	files := map[string]string{}
	entries, err := os.ReadDir(filepath.Join("..", "..", filepath.FromSlash(swiftDir)))
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasSuffix(e.Name(), ".swift") {
			files[e.Name()] = stripSwiftComments(read(t, swiftDir+"/"+e.Name()))
		}
	}
	return files
}

func TestMenubarDiscordProfileMatchesBlocklist(t *testing.T) {
	src := read(t, swiftDir+"/MenuBarPanel.swift")
	m := regexp.MustCompile(`(?s)discordDomains\s*=\s*\[(.*?)\]`).FindStringSubmatch(src)
	if m == nil {
		t.Fatal("MenuBarPanel.swift: discordDomains array not found")
	}
	var got []string
	for _, s := range swiftString.FindAllStringSubmatch(m[1], -1) {
		got = append(got, s[1])
	}
	for _, c := range blocklist.Categories() {
		if c.Title != "Discord" {
			continue
		}
		if strings.Join(got, ",") != strings.Join(c.Domains, ",") {
			t.Errorf("MenuBarPanel.swift discordDomains = %v, internal/blocklist Discord Domains = %v", got, c.Domains)
		}
		return
	}
	t.Fatal(`internal/blocklist: no category titled "Discord"`)
}

func TestMenubarReadsCLIProtectionLine(t *testing.T) {
	src := read(t, swiftDir+"/AppState.swift")
	m := regexp.MustCompile(`protectionOnLine\s*=\s*"([^"]*)"`).FindStringSubmatch(src)
	if m == nil {
		t.Fatal("AppState.swift: protectionOnLine not found")
	}
	if want := macos.ProtectionLine(true); m[1] != want {
		t.Errorf("AppState.swift protectionOnLine = %q, macos.ProtectionLine(true) = %q", m[1], want)
	}
}

func TestMenubarLocalizationKeys(t *testing.T) {
	files := swiftFiles(t)
	loc, ok := files["Localization.swift"]
	if !ok {
		t.Fatal("Localization.swift not found")
	}
	defined := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)"([^"\\]+)":\s*\[`).FindAllStringSubmatch(loc, -1) {
		defined[m[1]] = true
	}
	if len(defined) == 0 {
		t.Fatal("Localization.swift: no keys found")
	}

	// A t( call: collect every string literal up to the matching paren,
	// except ones compared with ==/!= (conditions, not keys).
	call := regexp.MustCompile(`(?:^|[^A-Za-z0-9_])t\(`)
	used := map[string]bool{}
	var all strings.Builder // every other source file, for the unused-key check
	for name, src := range files {
		if name == "Localization.swift" {
			continue
		}
		all.WriteString(src)
		for _, loc := range call.FindAllStringIndex(src, -1) {
			depth := 1
			i := loc[1]
			for ; i < len(src) && depth > 0; i++ {
				switch src[i] {
				case '(':
					depth++
				case ')':
					depth--
				}
			}
			args := swiftComparison.ReplaceAllString(src[loc[1]:i], "")
			for _, s := range swiftString.FindAllStringSubmatch(args, -1) {
				used[s[1]] = true
			}
		}
	}

	var undefined, unused []string
	for k := range used {
		if !defined[k] {
			undefined = append(undefined, k)
		}
	}
	for k := range defined {
		if !strings.Contains(all.String(), `"`+k+`"`) {
			unused = append(unused, k)
		}
	}
	if len(undefined) > 0 {
		t.Errorf("keys used in Swift t(...) calls but not defined in Localization.swift: %v", undefined)
	}
	if len(unused) > 0 {
		t.Errorf("keys defined in Localization.swift but never used in other .swift files: %v", unused)
	}
}
