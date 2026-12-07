package contracts

import (
	"bytes"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"text/template"

	"github.com/anilsoylu/SpoofDPI-Turkiye/internal/blocklist"
	"github.com/anilsoylu/SpoofDPI-Turkiye/internal/config"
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

const turkishLetters = "çğıöşÇĞİÖŞÜ"

// commentOf returns the comment part of line, ignoring comment markers inside
// quoted strings. A comment starts at open(line, i); quotes lists the string
// delimiters, and a backslash escapes only inside double quotes.
func commentOf(line, quotes string, open func(line string, i int) bool) string {
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case open(line, i):
			return line[i:]
		case strings.IndexByte(quotes, c) >= 0:
			for i++; i < len(line) && line[i] != c; i++ {
				if c == '"' && line[i] == '\\' {
					i++
				}
			}
		}
	}
	return ""
}

// TestCommentsAreEnglish keeps comments in English. It cannot catch Turkish
// written without its special letters (for example "gecersiz"). The Go check
// is exact; the Swift and shell checks are line-based and bounded.
func TestCommentsAreEnglish(t *testing.T) {
	root := filepath.Join("..", "..")
	var found []string
	flag := func(file string, line int) {
		found = append(found, filepath.ToSlash(file)+":"+strconv.Itoa(line))
	}
	report := func(t *testing.T) {
		t.Helper()
		if len(found) > 0 {
			t.Errorf("%d comments with Turkish letters:\n%s", len(found), strings.Join(found, "\n"))
		}
	}
	scan := func(t *testing.T, files []string, comment func(line string) string) {
		t.Helper()
		for _, f := range files {
			for n, line := range strings.Split(read(t, f), "\n") {
				if strings.ContainsAny(comment(line), turkishLetters) {
					flag(f, n+1)
				}
			}
		}
	}
	glob := func(t *testing.T, patterns ...string) []string {
		t.Helper()
		var files []string
		for _, p := range patterns {
			m, err := filepath.Glob(filepath.Join(root, filepath.FromSlash(p)))
			if err != nil {
				t.Fatal(err)
			}
			for _, f := range m {
				rel, _ := filepath.Rel(root, f)
				files = append(files, filepath.ToSlash(rel))
			}
		}
		return files
	}

	t.Run("go", func(t *testing.T) {
		fset := token.NewFileSet()
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, path)
			rel = filepath.ToSlash(rel)
			if d.IsDir() && (d.Name() == ".git" || rel == "menubar/.build") {
				return filepath.SkipDir
			}
			if d.IsDir() || !strings.HasSuffix(path, ".go") {
				return nil
			}
			f, err := parser.ParseFile(fset, path, nil, parser.ParseComments)
			if err != nil {
				return err
			}
			for _, g := range f.Comments {
				for _, c := range g.List {
					if strings.ContainsAny(c.Text, turkishLetters) {
						flag(rel, fset.Position(c.Pos()).Line)
					}
				}
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
		report(t)
	})

	t.Run("swift", func(t *testing.T) {
		found = nil
		scan(t, glob(t, "menubar/Sources/*/*.swift"), func(line string) string {
			return commentOf(line, `"`, func(l string, i int) bool { return strings.HasPrefix(l[i:], "//") })
		})
		report(t)
	})

	t.Run("shell", func(t *testing.T) {
		found = nil
		files := glob(t, "install.sh", "uninstall.sh", "menubar/build-app.sh", ".githooks/*",
			".goreleaser.yaml", ".github/workflows/*.yml")
		scan(t, files, func(line string) string {
			if strings.HasPrefix(line, "#!") {
				return ""
			}
			return commentOf(line, `"'`, func(l string, i int) bool {
				return l[i] == '#' && (i == 0 || l[i-1] == ' ' || l[i-1] == '\t')
			})
		})
		report(t)
	})
}

// TestMenubarCLICallsExist checks that every verb and flag the Swift app passes
// to the CLI is handled by cmd/spoofdpi-tr/main.go (package main, so read as text).
func TestMenubarCLICallsExist(t *testing.T) {
	mainGo := read(t, "cmd/spoofdpi-tr/main.go")

	verbs := map[string]bool{}
	for _, m := range regexp.MustCompile(`(?m)^\tcase ([^:\n]+):`).FindAllStringSubmatch(mainGo, -1) {
		for _, s := range regexp.MustCompile(`"([^"]*)"`).FindAllStringSubmatch(m[1], -1) {
			verbs[s[1]] = true
		}
	}
	flags := map[string]bool{}
	for _, m := range regexp.MustCompile(`hasFlag\(([^)]*)\)`).FindAllStringSubmatch(mainGo, -1) {
		for _, s := range regexp.MustCompile(`"([^"]*)"`).FindAllStringSubmatch(m[1], -1) {
			flags[s[1]] = true
		}
	}

	// Every array literal on a line that calls run(...), so both branches of
	// run(keepIntent ? ["off", "--keep-intent"] : ["off"]) are checked.
	var arrays [][]string
	for _, line := range regexp.MustCompile(`(?m)^.*\brun\(.*$`).FindAllString(read(t, swiftDir+"/CLI.swift"), -1) {
		arrays = append(arrays, regexp.MustCompile(`\[([^\]]*)\]`).FindAllStringSubmatch(line, -1)...)
	}
	calls := 0
	for _, m := range arrays {
		var lits []string
		for _, s := range regexp.MustCompile(`"([^"\\]*)"`).FindAllStringSubmatch(m[1], -1) {
			lits = append(lits, s[1])
		}
		if len(lits) == 0 {
			continue
		}
		calls++
		if !verbs[lits[0]] {
			t.Errorf("Swift passes verb %q, but main.go has no case for it", lits[0])
		}
		for _, l := range lits[1:] {
			if strings.HasPrefix(l, "-") && !flags[l] {
				t.Errorf("Swift passes flag %q to %q, but main.go never checks it with hasFlag", l, lits[0])
			}
		}
	}
	if calls == 0 {
		t.Fatal("found no run([...]) calls in CLI.swift: pattern out of date")
	}
}

// swiftConfigField is one property of the Swift ConfigJSON struct.
type swiftConfigField struct {
	typ      string
	optional bool
}

func TestMenubarConfigMatchesGoConfig(t *testing.T) {
	swift := read(t, swiftDir+"/AppState.swift")
	body := regexp.MustCompile(`(?s)struct ConfigJSON[^{]*\{(.*?)\n\}`).FindStringSubmatch(swift)
	if body == nil {
		t.Fatal("struct ConfigJSON not found in AppState.swift")
	}
	fields := map[string]swiftConfigField{}
	for _, m := range regexp.MustCompile(`(?m)^\s*var (\w+):\s*([\w\[\]]+)(\?)?`).FindAllStringSubmatch(body[1], -1) {
		fields[m[1]] = swiftConfigField{typ: m[2], optional: m[3] == "?"}
	}
	if len(fields) == 0 {
		t.Fatal("no fields parsed from ConfigJSON")
	}

	goFields := map[string]reflect.StructField{}
	omit := map[string]bool{}
	rt := reflect.TypeOf(config.Config{})
	for i := 0; i < rt.NumField(); i++ {
		f := rt.Field(i)
		name, opts, _ := strings.Cut(f.Tag.Get("json"), ",")
		goFields[name] = f
		omit[name] = strings.Contains(opts, "omitempty")
	}

	for name, sf := range fields {
		gf, ok := goFields[name]
		if !ok {
			t.Errorf("Swift ConfigJSON field %q has no matching json tag in config.Config", name)
			continue
		}
		switch gf.Type.Kind() {
		case reflect.Pointer, reflect.Slice, reflect.Map:
			if !sf.optional {
				t.Errorf("Swift field %q must be optional: Go %s can be null in config.json", name, gf.Type)
			}
		default:
			if omit[name] && !sf.optional {
				t.Errorf("Swift field %q must be optional: Go tag has omitempty, so the key can be absent", name)
			}
		}
	}
}

func TestMenubarDefaultPortMatchesGo(t *testing.T) {
	swift := read(t, swiftDir+"/AppState.swift")
	want := config.Default().Port
	for _, re := range []string{
		`@Published var port: Int = (\d+)`,
		`(?m)^\s*port = (\d+)\s*$`,
	} {
		m := regexp.MustCompile(re).FindStringSubmatch(swift)
		if m == nil {
			t.Errorf("pattern %q not found in AppState.swift", re)
			continue
		}
		if got, _ := strconv.Atoi(m[1]); got != want {
			t.Errorf("AppState.swift default port %d (from %q) != config.Default().Port %d", got, re, want)
		}
	}
}

func TestMenubarHelperPathMatchesGo(t *testing.T) {
	m := regexp.MustCompile(`static let helperPath = "([^"]*)"`).FindStringSubmatch(read(t, swiftDir+"/AppState.swift"))
	if m == nil {
		t.Fatal("AppState.swift: helperPath not found")
	}
	if m[1] != macos.HelperPath {
		t.Errorf("AppState.swift helperPath = %q, internal/macos HelperPath = %q", m[1], macos.HelperPath)
	}
}
