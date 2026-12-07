package macos

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// testHelper, sabit yollarla üretilmiş helper metnini döndürür.
func testHelper() string {
	return HelperScript("/Users/x/.spoofdpi-tr/bin/tpws", "/Users/x/.spoofdpi-tr/hostlist.txt", "/Users/x/.spoofdpi-tr/excludes.txt")
}

// bashFunc, helper metninden "<name>() {" ile başlayıp ilk satır başındaki "}"
// ile biten fonksiyon gövdesini çıkarır.
func bashFunc(t *testing.T, script, name string) string {
	t.Helper()
	m := regexp.MustCompile(`(?s)\n(` + regexp.QuoteMeta(name) + `\(\) \{\n.*?\n\})\n`).FindStringSubmatch(script)
	if m == nil {
		t.Fatalf("helper'da %s fonksiyonu bulunamadı", name)
	}
	return m[1]
}

func runBash(t *testing.T, script string) string {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash yok")
	}
	out, err := exec.Command(bash, "-c", script).CombinedOutput()
	if err != nil {
		t.Fatalf("bash hata: %v\n%s", err, out)
	}
	return string(out)
}

// TestHelperBashSyntax, üretilen helper'ın bash -n'den geçtiğini doğrular.
func TestHelperBashSyntax(t *testing.T) {
	t.Parallel()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash yok")
	}
	f := filepath.Join(t.TempDir(), "helper.sh")
	if err := os.WriteFile(f, []byte(testHelper()), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command(bash, "-n", f).CombinedOutput(); err != nil {
		t.Fatalf("bash -n: %v\n%s", err, out)
	}
}

// TestHelperValidDomain, hostlist (kullanıcı yazılabilir, root okur) satırlarının
// dosya adı olarak kullanılmadan önce süzüldüğünü gerçek bash'te sınar.
func TestHelperValidDomain(t *testing.T) {
	t.Parallel()
	fn := bashFunc(t, testHelper(), "valid_domain")
	label63 := strings.Repeat("a", 63)
	// 3 x (63 + nokta) = 192; son etiket + ".c" ile 254 / 253 karaktere tamamla.
	longName254 := strings.Repeat(label63+".", 3) + strings.Repeat("b", 60) + ".c"
	longName253 := strings.Repeat(label63+".", 3) + strings.Repeat("b", 59) + ".c"
	if len(longName254) != 254 || len(longName253) != 253 {
		t.Fatalf("test verisi hatalı: %d %d", len(longName254), len(longName253))
	}
	cases := []struct{ in, want string }{
		{"discord.com", "discord.com"},
		{"DISCORD.COM", "discord.com"},
		{"cdn.discordapp.com", "cdn.discordapp.com"},
		{"a-b.co", "a-b.co"},
		{"../../etc/x", ""},
		{"a/b", ""},
		{"a/b.com", ""},
		{"foo", ""},
		{"-x.com", ""},
		{"x-.com", ""},
		{"x..com", ""},
		{".com", ""},
		{"x.com.", ""},
		{"..", ""},
		{"a b.com", ""},
		{"", ""},
		{"x.com\nevil.com", ""},
		// Etiket en fazla 63, tüm ad en fazla 253 karakter.
		{label63 + ".com", label63 + ".com"},
		{label63 + "a.com", ""},
		{longName253, longName253},
		{longName254, ""},
	}
	for _, c := range cases {
		if got := runBashArg(t, fn, c.in); got != c.want {
			t.Errorf("valid_domain(%q)=%q, beklenen %q", c.in, got, c.want)
		}
	}
}

// runBashArg, valid_domain'i tek argümanla çağırır; reddedilirse "" döner.
func runBashArg(t *testing.T, fn, arg string) string {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash yok")
	}
	cmd := exec.Command(bash, "-c", fn+"\nvalid_domain \"$1\" || true", "bash", arg)
	out, err := cmd.Output()
	if err != nil {
		t.Fatalf("bash hata: %v", err)
	}
	return string(out)
}

// TestHelperSyncResolvers, resolver senkronunu geçici dizinde çalıştırır:
// geçerli domainler marker'lı dosya olur, hostile satırlar atlanır, kullanıcının
// marker'sız dosyası ezilmez/silinmez, listeden çıkan bizim dosyamız silinir.
func TestHelperSyncResolvers(t *testing.T) {
	t.Parallel()
	h := testHelper()
	dir := t.TempDir()
	rdir := filepath.Join(dir, "resolver")
	if err := os.MkdirAll(rdir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(path, content string) {
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(rdir, "mine.com"), "nameserver 9.9.9.9\n")
	write(filepath.Join(rdir, "old.com"), ResolverMarker+"\nnameserver 1.1.1.1\n")
	hostlist := filepath.Join(dir, "hostlist.txt")
	write(hostlist, "discord.com\nDISCORD.COM\n../../evil\na/b\nfoo\n-x.com\nx..com\nmine.com\n  spaced.org  \n")

	script := "set -euo pipefail\n" +
		"RESOLVER_DIR=" + shellQuote(rdir) + "\nRESOLVER_MARKER=" + shellQuote(ResolverMarker) + "\nHOSTLIST=" + shellQuote(hostlist) + "\n" +
		bashFunc(t, h, "valid_domain") + "\n" + bashFunc(t, h, "is_managed") + "\n" +
		bashFunc(t, h, "remove_resolvers") + "\n" + bashFunc(t, h, "sync_resolvers") + "\n" +
		bashFunc(t, h, "has_listed_resolver") + "\n" +
		"flush_dns() { :; }\nsync_resolvers\nls \"$RESOLVER_DIR\"\nhas_listed_resolver && echo HAS\n" +
		// stop yolu: remove_resolvers " " yalnızca marker'lıları siler.
		"echo --\nremove_resolvers \" \"\nls \"$RESOLVER_DIR\"\n(has_listed_resolver && echo USER)\n"
	parts := strings.SplitN(strings.Join(strings.Fields(runBash(t, script)), ","), ",--,", 2)
	if len(parts) != 2 || parts[0] != "discord.com,mine.com,spaced.org,HAS" || parts[1] != "mine.com,USER" {
		t.Fatalf("resolver çıktısı beklenmedik: %q", parts)
	}
	if mine, _ := os.ReadFile(filepath.Join(rdir, "mine.com")); string(mine) != "nameserver 9.9.9.9\n" {
		t.Errorf("kullanıcının resolver dosyası değişti: %q", mine)
	}
}

// TestHelperDNSStatusCountsUserFile, status'un "dns:" satırının hostlist'teki
// bir domain için kullanıcıya ait (marker'sız) resolver dosyasını da saydığını,
// listede olmayan dosyayı saymadığını doğrular.
func TestHelperDNSStatusCountsUserFile(t *testing.T) {
	t.Parallel()
	h := testHelper()
	dir := t.TempDir()
	rdir := filepath.Join(dir, "resolver")
	if err := os.MkdirAll(rdir, 0o755); err != nil {
		t.Fatal(err)
	}
	hostlist := filepath.Join(dir, "hostlist.txt")
	if err := os.WriteFile(hostlist, []byte("mine.com\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run := func(file string) string {
		if file != "" {
			if err := os.WriteFile(filepath.Join(rdir, file), []byte("nameserver 9.9.9.9\n"), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		return strings.TrimSpace(runBash(t, "RESOLVER_DIR="+shellQuote(rdir)+"\nHOSTLIST="+shellQuote(hostlist)+"\n"+
			bashFunc(t, h, "valid_domain")+"\n"+bashFunc(t, h, "has_listed_resolver")+"\n"+
			"if has_listed_resolver; then echo dolu; else echo bos; fi\n"))
	}
	if got := run("other.com"); got != "bos" {
		t.Errorf("listede olmayan dosya sayılmamalı: %q", got)
	}
	if got := run("mine.com"); got != "dolu" {
		t.Errorf("kullanıcının listedeki dosyası sayılmalı: %q", got)
	}
}

// TestHelperStartOrder, 443 yönlendirmesinin EN SON yüklendiğini doğrular:
// daemon dinlemeden yönlendirme açık kalırsa tüm HTTPS kırılır.
func TestHelperStartOrder(t *testing.T) {
	t.Parallel()
	s := testHelper()
	from, to := strings.Index(s, "  start)"), strings.Index(s, "  stop)")
	if from < 0 || to < from {
		t.Fatalf("start dalı bulunamadı: from=%d to=%d", from, to)
	}
	start := s[from:to]
	prev := -1
	for _, step := range []string{`pfctl -a "$PF_ANCHOR" -F all`, `write_plist "$port"`, "sync_resolvers", `daemon_start "$port"`, `verify_listen "$port"`, `pfctl -f "$PF_CONF"`, "pfctl -e", `load_anchor "$port"`, "pfctl -s nat"} {
		i := strings.Index(start, step)
		if i < 0 || i < prev {
			t.Fatalf("start sırası bozuk: %q (idx %d, önceki %d)", step, i, prev)
		}
		prev = i
	}
	tail := start[prev:]
	for _, want := range []string{`pfctl -a "$PF_ANCHOR" -F all`, "daemon_stop", `remove_resolvers " "`, `rm -f "$PLIST"`, "exit 1"} {
		if !strings.Contains(tail, want) {
			t.Errorf("com.apple referansı yoksa start geri almalı: %q eksik", want)
		}
	}
}

func TestHelperScriptCommands(t *testing.T) {
	t.Parallel()
	s := HelperScript("/Users/x/.spoofdpi-tr/bin/tpws", "/Users/x/.spoofdpi-tr/hostlist.txt", "/Users/x/.spoofdpi-tr/excludes.txt")
	for _, want := range []string{"start)", "stop)", "status)", "pfctl", "launchctl"} {
		if !strings.Contains(s, want) {
			t.Errorf("HelperScript %q içermeli", want)
		}
	}
	if !strings.HasPrefix(s, "#!/bin/bash") {
		t.Error("HelperScript shebang ile başlamalı")
	}
	// BUG1: helper plist'i kendisi GÜNCEL portla üretmeli (gömülü tpws bin +
	// hostlist). write_plist fonksiyonu ve gömülü yollar mevcut olmalı.
	for _, want := range []string{
		"write_plist",
		"/Users/x/.spoofdpi-tr/bin/tpws",
		"/Users/x/.spoofdpi-tr/hostlist.txt",
		"--split-pos=2",
		"--oob=tls",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("HelperScript plist üretimi %q içermeli", want)
		}
	}
	// BUG2: tpws'in portu gerçekten dinlediğini doğrulayan kontrol olmalı.
	if !strings.Contains(s, "verify_listen") || !strings.Contains(s, "LISTEN") {
		t.Error("HelperScript tpws listen doğrulaması içermeli")
	}
}

// TestHelperScriptValidatesPort, helper'ın ayrıcalık sınırında port'u
// doğruladığını garanti eder. sudoers 'helper *' olduğundan kullanıcı keyfi
// argümanla çağırabilir; helper sayısal-olmayan port'u reddetmelidir.
func TestHelperScriptValidatesPort(t *testing.T) {
	t.Parallel()
	s := HelperScript("/Users/x/.spoofdpi-tr/bin/tpws", "/Users/x/.spoofdpi-tr/hostlist.txt", "/Users/x/.spoofdpi-tr/excludes.txt")
	// Rakam-dışı reddi (case kalıbı) ve aralık kontrolü mevcut olmalı.
	for _, want := range []string{"*[!0-9]*", "65535", "-lt 1"} {
		if !strings.Contains(s, want) {
			t.Errorf("HelperScript port doğrulaması %q içermeli", want)
		}
	}
	// set -euo pipefail hâlâ korunmalı.
	if !strings.Contains(s, "set -euo pipefail") {
		t.Error("HelperScript 'set -euo pipefail' içermeli")
	}
}

// TestHelperPlistSingleSource, plist'in TEK üreticisinin helper write_plist
// olduğunu (#2) ve doğru anahtarları/argümanları ürettiğini doğrular. Go tarafı
// artık plist üretmediğinden plist içeriği yalnızca helper script'te yaşar.
func TestHelperPlistSingleSource(t *testing.T) {
	t.Parallel()
	s := HelperScript("/Users/x/.spoofdpi-tr/bin/tpws", "/Users/x/.spoofdpi-tr/hostlist.txt", "/Users/x/.spoofdpi-tr/excludes.txt")
	for _, want := range []string{
		"write_plist",
		"<key>Label</key>",
		"<key>RunAtLoad</key>",
		"<key>KeepAlive</key>\n\t<true/>",
		"<key>ThrottleInterval</key>",
		"<key>ProcessType</key>",
		"<string>Adaptive</string>",
		"<key>StandardOutPath</key>",
		"<key>StandardErrorPath</key>",
		"--user=root",
		"--bind-addr=127.0.0.1",
		"--hostlist=${HOSTLIST}",
		"--hostlist-exclude=${EXCLUDES}",
		"--split-pos=2",
		"--oob=tls",
		"--port=${port}",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("helper write_plist %q içermeli", want)
		}
	}
}

// TestHelperStopStaysOffAcrossBoot, kullanıcının "her açılışta kapalı" şartını
// korur: launchd /Library/LaunchDaemons altındaki her plist'i açılışta yükler ve
// anchor kuralları bellekte olduğundan stop plist'i siler, anchor'ı boşaltır ve resolver dosyalarını kaldırır.
func TestHelperStopStaysOffAcrossBoot(t *testing.T) {
	t.Parallel()
	s := HelperScript("/Users/x/.spoofdpi-tr/bin/tpws", "/Users/x/.spoofdpi-tr/hostlist.txt", "/Users/x/.spoofdpi-tr/excludes.txt")
	from, to := strings.Index(s, "  stop)"), strings.Index(s, "  status)")
	if from < 0 || to < from {
		t.Fatalf("stop dalı bulunamadı: from=%d to=%d", from, to)
	}
	if !strings.Contains(s[from:to], "do_stop") {
		t.Error("stop dalı do_stop çağırmalı")
	}
	doStop := bashFunc(t, s, "do_stop")
	for _, want := range []string{`rm -f "$PLIST"`, `pfctl -a "$PF_ANCHOR" -F all`, `remove_resolvers " "`} {
		if !strings.Contains(doStop, want) {
			t.Errorf("do_stop %q içermeli", want)
		}
	}
}

// TestHelperNewAnchorAndRules, kuralların com.apple alt anchor'ına stdin'den
// yüklendiğini, tek negatif tablo kullandığını ve eski kalıpların gitmediğini doğrular.
func TestHelperNewAnchorAndRules(t *testing.T) {
	t.Parallel()
	s := testHelper()
	for _, want := range []string{
		`PF_ANCHOR="com.apple/spoofdpi-tr"`,
		`pfctl -a "$PF_ANCHOR" -f -`,
		"table <spoofdpi-tr-skip> const { 127.0.0.0/8 10.0.0.0/8 172.16.0.0/12 192.168.0.0/16 169.254.0.0/16 100.64.0.0/10 }",
		"rdr on lo0 inet proto tcp from any to ! <spoofdpi-tr-skip> port 443 -> 127.0.0.1 port ${port}",
		"pass out route-to (lo0 127.0.0.1) inet proto tcp from any to ! <spoofdpi-tr-skip> port 443 user { >root }",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("helper %q içermeli", want)
		}
	}
	// Kaynak adreste liste negasyonu (OR'lu kurallara açılan hata) ve eski
	// anchor dosyası kullanılmamalı.
	for _, dont := range []string{"{ !127.0.0.0/8", "/etc/pf.anchors", "ANCHOR_PATH", "write_anchor"} {
		if strings.Contains(s, dont) {
			t.Errorf("helper %q içermemeli", dont)
		}
	}
}

// TestHelperResolverSafety, resolver yazımının doğrulama + marker koruması
// taşıdığını (metin düzeyinde) doğrular; davranış testleri ayrıca bash'te koşar.
func TestHelperResolverSafety(t *testing.T) {
	t.Parallel()
	s := testHelper()
	for _, want := range []string{
		`^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$`,
		`RESOLVER_MARKER="# managed by spoofdpi-tr"`,
		"nameserver 1.1.1.1",
		"nameserver 1.0.0.1",
		"dscacheutil -flushcache",
		"killall -HUP mDNSResponder",
		`echo "dns: dolu"`,
		`echo "dns: bos"`,
		`grep -qF "rdr-anchor \"com.apple/*\""`,
	} {
		if !strings.Contains(s, want) {
			t.Errorf("helper %q içermeli", want)
		}
	}
	// Yazmadan önce marker kontrolü; silmeden önce marker kontrolü.
	sync := bashFunc(t, s, "sync_resolvers")
	if iw, ic := strings.Index(sync, `> "$f"`), strings.Index(sync, `is_managed "$f" || continue`); ic < 0 || iw < ic {
		t.Error("sync_resolvers yazmadan ÖNCE is_managed kontrolü yapmalı")
	}
	rm := bashFunc(t, s, "remove_resolvers")
	if iw, ic := strings.Index(rm, `rm -f`), strings.Index(rm, `is_managed "$f" || continue`); ic < 0 || iw < ic {
		t.Error("remove_resolvers silmeden ÖNCE is_managed kontrolü yapmalı")
	}
	// Doğrulanmamış hostlist satırı dosya yoluna girmemeli.
	if !strings.Contains(sync, `d="$(valid_domain "$line")" || continue`) {
		t.Error("sync_resolvers valid_domain ile süzmeli")
	}
}

// TestInstallScriptNoPFConfPatch, install'ın artık pf.conf'a anchor satırı
// yazmadığını; yalnızca eski yama varsa temizlediğini doğrular.
func TestInstallScriptNoPFConfPatch(t *testing.T) {
	t.Parallel()
	clean := InstallScript("rdr-anchor \"com.apple/*\"\n", "/x/tpws", "anil")
	// (Helper heredoc'u kendi pfctl çağrılarını içerir; yalnızca pf.conf yazımı/yeniden yüklemesi aranır.)
	if strings.Contains(clean, `cat > "`+PFConfPath+`"`) || strings.Contains(clean, "if pfctl -f") {
		t.Errorf("temiz pf.conf'ta install pf.conf'a dokunmamalı:\n%s", clean)
	}
	for _, l := range []string{`rdr-anchor "spoofdpi-tr"`, `load anchor "spoofdpi-tr"`, "/etc/pf.anchors/spoofdpi-tr\" <<"} {
		if strings.Contains(clean, l) {
			t.Errorf("install eski anchor satırını yazmamalı: %q", l)
		}
	}
	legacy := InstallScript(legacyPFConf, "/x/tpws", "anil")
	assertSafeCleanupOrder(t, legacy)
}

// TestUpgradeAndUninstallLegacyCleanup, upgrade-helper ve uninstall betiklerinin
// eski yamayı aynı güvenli sırayla temizlediğini doğrular.
func TestUpgradeAndUninstallLegacyCleanup(t *testing.T) {
	t.Parallel()
	assertSafeCleanupOrder(t, refreshHelperScript(legacyPFConf))
	assertSafeCleanupOrder(t, UninstallScript(legacyPFConf))
	if strings.Contains(refreshHelperScript("# clean\n"), "if pfctl -f") {
		t.Error("eski yama yoksa upgrade pfctl çalıştırmamalı")
	}
	// Uninstall, helper stop'u (anchor + resolver temizliği) önce çağırır.
	u := UninstallScript("# clean\n")
	if !strings.Contains(u, HelperPath+`" stop`) {
		t.Errorf("uninstall helper stop çağırmalı:\n%s", u)
	}
}

// assertSafeCleanupOrder, #1 boot güvenliğini garanti eder: pf.conf önce yeniden
// yazılır, pfctl -f BAŞARISI koşulla doğrulanır ve eski anchor dosyası
// YALNIZCA pfctl başarılıysa silinir; hata yutulmaz (|| true yok).
func assertSafeCleanupOrder(t *testing.T, s string) {
	t.Helper()
	pfIdx := strings.Index(s, "if pfctl -f")
	rmIdx := strings.Index(s, `rm -f "`+AnchorPath+`"`)
	writeIdx := strings.Index(s, `cat > "`+PFConfPath+`"`)
	if pfIdx < 0 || rmIdx < 0 || writeIdx < 0 {
		t.Fatalf("beklenen satırlar yok: if pfctl=%d rm=%d write=%d\n%s", pfIdx, rmIdx, writeIdx, s)
	}
	if !(writeIdx < pfIdx && pfIdx < rmIdx) {
		t.Errorf("sıra: pf.conf yaz < if pfctl -f < anchor rm olmalı (%d,%d,%d)", writeIdx, pfIdx, rmIdx)
	}
	if strings.Contains(s, `pfctl -f "`+PFConfPath+`" 2>/dev/null || true`) || strings.Contains(s, `pfctl -f "`+PFConfPath+`" || true`) {
		t.Error("pfctl -f hatası '|| true' ile YUTULMAMALI")
	}
	if !strings.Contains(s, "HATA: pfctl -f") {
		t.Error("pfctl -f başarısızlığı için hata mesajı olmalı")
	}
}

func TestSudoersRule(t *testing.T) {
	t.Parallel()
	r := SudoersRule("anil")
	want := "anil ALL=(root) NOPASSWD: /usr/local/libexec/spoofdpi-tr-helper *\n"
	if r != want {
		t.Errorf("SudoersRule=%q, beklenen %q", r, want)
	}
}

// TestHelperAutostartCommand, autostart dalının varlığını ve usage satırını doğrular.
func TestHelperAutostartCommand(t *testing.T) {
	t.Parallel()
	s := testHelper()
	for _, want := range []string{"autostart)", "start|stop|status|autostart"} {
		if !strings.Contains(s, want) {
			t.Errorf("helper %q içermeli", want)
		}
	}
}

// TestHelperCheckPort, start/autostart'ın paylaştığı check_port'u gerçek bash'te
// sınar: sudoers 'helper *' olduğundan argüman ayrıcalık sınırında doğrulanmalı.
func TestHelperCheckPort(t *testing.T) {
	t.Parallel()
	fn := bashFunc(t, testHelper(), "check_port")
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash yok")
	}
	for arg, wantOK := range map[string]bool{
		"988": true, "1": true, "65535": true,
		"abc": false, "0": false, "70000": false, "1;rm": false, "": false, "-5": false,
	} {
		err := exec.Command(bash, "-c", fn+"\ncheck_port \"$1\"", "x", arg).Run()
		if (err == nil) != wantOK {
			t.Errorf("check_port(%q): ok=%v, beklenen %v", arg, err == nil, wantOK)
		}
	}
}

// helperAutostart, helper'ın autostart dalını gerçek bash'te çalıştırır;
// BOOT_PLIST geçici dosyaya yönlendirilir, launchctl/chown no-op stub'lanır.
func helperAutostart(t *testing.T, plist string, args ...string) (string, error) {
	t.Helper()
	return helperRun(t, plist, "", "", args...)
}

// helperRun, helper'ı gerçek bash'te çalıştırır: BOOT_PLIST ve (verilirse)
// WATCH_PIDFILE geçici yollara yönlendirilir; marker verilirse do_stop o dosyayı
// yaratan bir taslakla değiştirilir (gerçek pfctl/launchctl koşmaz).
func helperRun(t *testing.T, plist, pidfile, marker string, args ...string) (string, error) {
	t.Helper()
	bash, err := exec.LookPath("bash")
	if err != nil {
		t.Skip("bash yok")
	}
	dir := t.TempDir()
	for _, stub := range []string{"launchctl", "chown"} {
		if err := os.WriteFile(filepath.Join(dir, stub), []byte("#!/bin/bash\nexit 0\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	h := strings.Replace(testHelper(), `BOOT_PLIST="`+BootDaemonPath+`"`, `BOOT_PLIST="`+plist+`"`, 1)
	if pidfile != "" {
		h = strings.Replace(h, `WATCH_PIDFILE="`+WatchPidPath+`"`, `WATCH_PIDFILE="`+pidfile+`"`, 1)
	}
	if marker != "" {
		h = strings.Replace(h, "\ncmd=\"${1:-}\"", "\ndo_stop() { : > '"+marker+"'; }\ncmd=\"${1:-}\"", 1)
	}
	f := filepath.Join(dir, "helper.sh")
	if err := os.WriteFile(f, []byte(h), 0o755); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(bash, append([]string{f}, args...)...)
	cmd.Env = append(os.Environ(), "PATH="+dir+":"+os.Getenv("PATH"), "WATCH_INTERVAL=0.1")
	out, err := cmd.CombinedOutput()
	return string(out), err
}

// TestHelperAutostartPlist, autostart <port> boot plist'ini doğru içerikle
// yazar, off siler, geçersiz argüman plist'i hiç oluşturmaz.
func TestHelperAutostartPlist(t *testing.T) {
	t.Parallel()
	plist := filepath.Join(t.TempDir(), "boot.plist")
	if out, err := helperAutostart(t, plist, "autostart", "1234"); err != nil {
		t.Fatalf("autostart 1234: %v\n%s", err, out)
	}
	data, err := os.ReadFile(plist)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"<string>" + BootDaemonID + "</string>",
		"<string>" + HelperPath + "</string>",
		"<string>start</string>",
		"<string>1234</string>",
		"<key>RunAtLoad</key>",
		"/var/log/spoofdpi-tr-boot.out.log",
		"/var/log/spoofdpi-tr-boot.err.log",
	} {
		if !strings.Contains(string(data), want) {
			t.Errorf("boot plist %q içermeli:\n%s", want, data)
		}
	}
	if strings.Contains(string(data), "KeepAlive") {
		t.Error("boot plist KeepAlive içermemeli")
	}
	if out, err := helperAutostart(t, plist, "autostart", "off"); err != nil {
		t.Fatalf("autostart off: %v\n%s", err, out)
	}
	data, err = os.ReadFile(plist)
	if err != nil {
		t.Fatalf("autostart off plist'i SİLMEMELİ, stop olarak yazmalı: %v", err)
	}
	if !strings.Contains(string(data), "<string>stop</string>") ||
		strings.Contains(string(data), "<string>start</string>") ||
		strings.Contains(string(data), "<string>1234</string>") {
		t.Errorf("autostart off plist'i [helper, stop] olmalı:\n%s", data)
	}
	os.Remove(plist)
	for _, bad := range [][]string{{"autostart"}, {"autostart", "abc"}, {"autostart", "0"}, {"autostart", "70000"}, {"autostart", "1;rm"}} {
		if _, err := helperAutostart(t, plist, bad...); err == nil {
			t.Errorf("%v reddedilmeli", bad)
		}
		if _, err := os.Stat(plist); err == nil {
			t.Errorf("%v plist yazmamalı", bad)
			os.Remove(plist)
		}
	}
}

// TestUninstallRemovesBootPlist, kaldırmanın boot plist'ini de sildiğini doğrular.
func TestUninstallRemovesBootPlist(t *testing.T) {
	t.Parallel()
	u := UninstallScript("")
	if !strings.Contains(u, "rm -f \""+BootDaemonPath+"\"") {
		t.Error("UninstallScript boot plist'ini silmeli")
	}
	if !strings.Contains(u, "unwatch") {
		t.Error("UninstallScript bekçiyi durdurmalı")
	}
	if !strings.Contains(u, "rm -f /var/log/spoofdpi-tr-*.log") {
		t.Error("UninstallScript günlükleri silmeli")
	}
	if !strings.Contains(u, "rm -f \""+WatchPidPath+"\"") {
		t.Error("UninstallScript bekçi pidfile'ını silmeli")
	}
}

// startDummy, kısa ömürlü bir süreç başlatır; Wait ile hasat edilir (zombi ps'te
// lstart göstermeye devam eder).
func startDummy(t *testing.T, secs string) *exec.Cmd {
	t.Helper()
	c := exec.Command("sleep", secs)
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	go c.Wait()
	t.Cleanup(func() { _ = c.Process.Kill() })
	return c
}

func waitFor(d time.Duration, cond func() bool) bool {
	for end := time.Now().Add(d); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		if cond() {
			return true
		}
	}
	return cond()
}

func exists(p string) bool { _, err := os.Stat(p); return err == nil }

// TestHelperWatchRunsStopWhenTargetDies, bekçinin hedef süreç ölünce do_stop
// çalıştırdığını, hedef yaşarken çalıştırmadığını ve pidfile'ı temizlediğini
// gerçek bash'te sınar.
func TestHelperWatchRunsStopWhenTargetDies(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	pidfile, marker, plist := filepath.Join(dir, "w.pid"), filepath.Join(dir, "stopped"), filepath.Join(dir, "boot.plist")

	long := startDummy(t, "30")
	out, err := helperRun(t, plist, pidfile, marker, "watch", strconv.Itoa(long.Process.Pid))
	if err != nil {
		t.Fatalf("watch: %v\n%s", err, out)
	}
	if !exists(pidfile) {
		t.Fatal("watch pidfile yazmalı")
	}
	if waitFor(500*time.Millisecond, func() bool { return exists(marker) }) {
		t.Fatal("hedef yaşarken do_stop çalışmamalı")
	}
	_ = long.Process.Kill()
	if !waitFor(5*time.Second, func() bool { return exists(marker) }) {
		t.Fatal("hedef ölünce do_stop çalışmalı")
	}
	if !waitFor(2*time.Second, func() bool { return !exists(pidfile) }) {
		t.Error("bekçi pidfile'ı silmeli")
	}
}

// TestHelperUnwatch, unwatch'ın bekçiyi öldürdüğünü (hedef sonra ölse de stop
// çalışmaz) ve pidfile'ı sildiğini sınar.
func TestHelperUnwatch(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	pidfile, marker, plist := filepath.Join(dir, "w.pid"), filepath.Join(dir, "stopped"), filepath.Join(dir, "boot.plist")
	target := startDummy(t, "30")
	if out, err := helperRun(t, plist, pidfile, marker, "watch", strconv.Itoa(target.Process.Pid)); err != nil {
		t.Fatalf("watch: %v\n%s", err, out)
	}
	raw, err := os.ReadFile(pidfile)
	if err != nil {
		t.Fatal(err)
	}
	wpid, _ := strconv.Atoi(strings.TrimSpace(string(raw)))
	if out, err := helperRun(t, plist, pidfile, marker, "unwatch"); err != nil {
		t.Fatalf("unwatch: %v\n%s", err, out)
	}
	if exists(pidfile) {
		t.Error("unwatch pidfile'ı silmeli")
	}
	if !waitFor(2*time.Second, func() bool { return syscall.Kill(wpid, 0) != nil }) {
		t.Error("unwatch bekçiyi öldürmeli")
	}
	_ = target.Process.Kill()
	if waitFor(500*time.Millisecond, func() bool { return exists(marker) }) {
		t.Error("unwatch sonrası do_stop çalışmamalı")
	}
}

// TestHelperWatchRejectsBadPid, watch'ın pid'i ayrıcalık sınırında doğruladığını sınar.
func TestHelperWatchRejectsBadPid(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	pidfile, plist := filepath.Join(dir, "w.pid"), filepath.Join(dir, "boot.plist")
	for _, bad := range []string{"abc", "0", "1;rm", "123456789", "-1", ""} {
		out, err := helperRun(t, plist, pidfile, "", "watch", bad)
		ee, ok := err.(*exec.ExitError)
		if !ok || ee.ExitCode() != 2 {
			t.Errorf("watch %q exit 2 olmalı: %v\n%s", bad, err, out)
		}
	}
	// Var olmayan ama geçerli biçimli pid: exit 1, pidfile yok.
	if _, err := helperRun(t, plist, pidfile, "", "watch", "99999999"); err == nil {
		t.Error("var olmayan pid exit 1 vermeli")
	}
	if exists(pidfile) {
		t.Error("başarısız watch pidfile yazmamalı")
	}
}

// TestHelperStatusWatchLine, status'a watch satırı eklendiğini doğrular.
func TestHelperStatusWatchLine(t *testing.T) {
	t.Parallel()
	for _, want := range []string{"watch: aktif", "watch: yok", "watcher_pid"} {
		if !strings.Contains(testHelper(), want) {
			t.Errorf("helper %q içermeli", want)
		}
	}
}
