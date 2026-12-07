package macos

import (
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/anilsoylu/SpoofDPI-Turkiye/internal/engine"
)

// CurrentUser, sudoers kuralı ve plist için gerçek (login) kullanıcı adını döndürür.
func CurrentUser() (string, error) {
	u, err := user.Current()
	if err != nil {
		return "", err
	}
	return u.Username, nil
}

// Status lines the helper prints when each part of the protection is in place.
const (
	StatusTpwsRunning  = "tpws: calisiyor"
	StatusAnchorLoaded = "pf-anchor: dolu"
	StatusDNSSet       = "dns: dolu"
)

// ProtectionLine is the verdict line `spoofdpi-tr status` prints; the menu bar
// app reads it back verbatim.
func ProtectionLine(on bool) string {
	if on {
		return "Koruma : acik"
	}
	return "Koruma : kapali"
}

// IsRunning, helper'a status sorarak tpws daemon'unun yüklü olup olmadığını döndürür.
// Parolasızdır (sudoers). Hata durumunda false döner.
func IsRunning() bool {
	out, err := exec.Command("sudo", "-n", HelperPath, "status").Output()
	if err != nil {
		return false
	}
	return strings.Contains(string(out), StatusTpwsRunning)
}

// ProtectionOn reports from the helper status output whether protection is
// really on: tpws running, the PF anchor loaded and, when domainCount > 0, the
// split-DNS files in place; with a missing half 443 either bypasses nothing,
// never flows, or DNS returns the fake IP. With no domains there is nothing to
// resolve, so the helper's "dns: bos" must not read as off. (IsRunning only
// asks about tpws.)
func ProtectionOn(statusOut string, domainCount int) bool {
	wants := []string{StatusTpwsRunning, StatusAnchorLoaded}
	if domainCount > 0 {
		wants = append(wants, StatusDNSSet)
	}
	for _, want := range wants {
		if !strings.Contains(statusOut, want) {
			return false
		}
	}
	return true
}

// On, helper'ı parolasız sudo ile çağırarak servisi başlatır (PF + tpws daemon).
// Önce domainleri tpws'in okuyacağı hostlist dosyasına yazar, sonra helper'ı
// çağırır. Daemon, plist'teki --hostlist yolundan domainleri DOSYADAN okur;
// helper start her zaman bootout+bootstrap yaptığından tpws taze başlar ve
// güncel hostlist'i yeniden okur (add/remove sonrası yeni domain bypass görür).
func On(tpwsPort int, domains []string) error {
	if err := engine.WriteHostlist(domains); err != nil {
		return fmt.Errorf("hostlist yazılamadı: %w", err)
	}
	if err := engine.WriteExcludes(); err != nil {
		return fmt.Errorf("excludes yazılamadı: %w", err)
	}
	return runHelper("start", strconv.Itoa(tpwsPort))
}

// Off, helper ile servisi durdurur (tpws daemon bootout + anchor flush).
func Off() error {
	return runHelper("stop")
}

// Autostart, açılışta korumayı başlatan boot işini verilen portla yazar (mode=always).
func Autostart(port int) error {
	return runHelper("autostart", strconv.Itoa(port))
}

// AutostartOff, boot işini "açılışta stop" olarak yazar (idempotent; app modu).
func AutostartOff() error {
	return runHelper("autostart", "off")
}

// Watch, verilen pid ölünce korumayı kapatan bekçiyi başlatır.
func Watch(pid int) error {
	return runHelper("watch", strconv.Itoa(pid))
}

// Unwatch, bekçiyi durdurur.
func Unwatch() error {
	return runHelper("unwatch")
}

func runHelper(args ...string) error {
	cmd := exec.Command("sudo", append([]string{"-n", HelperPath}, args...)...)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// Status, helper'dan ham durum metnini döndürür (parolasız).
func Status() (string, error) {
	out, err := exec.Command("sudo", "-n", HelperPath, "status").CombinedOutput()
	return string(out), err
}

// InstallScript, install sırasında TEK bir osascript admin diyaloğuyla
// çalıştırılacak kök kurulum bash betiğini üretir. Bu betik:
//   - helper'ı /usr/local/libexec'e yazar (root:wheel 0755)
//   - sudoers kuralını yazar (0440, visudo -cf ile doğrular)
//   - eski sürümden kalan pf.conf yamasını temizler (bkz. legacyPFCleanupScript)
//
// pf.conf ARTIK yamalanmaz: kurallar com.apple/spoofdpi-tr anchor'ına helper
// tarafından yüklenir.
//
// PLIST TEK KAYNAK (#2): LaunchDaemon plist'i bu betik YAZMAZ. Plist'in TEK
// üreticisi helper'ın write_plist'idir; install sonrası çağrılan
// `helper start <port>` plist'i güncel portla yazar. Böylece plist iki yerde
// (Go + bash) üretilmez ve sapma riski ortadan kalkar.
//
// Betik, gömülü heredoc'lar üzerinden dosya içeriklerini taşır; çağıran taraf
// bunu `osascript -e 'do shell script "..." with administrator privileges'` ile
// çalıştırır. Bu fonksiyon SAFtır (yalnızca metin üretir).
func InstallScript(pfConf string, tpwsBin string, sudoUser string) string {
	helper := HelperScript(tpwsBin, engine.HostlistPath(), engine.ExcludePath())
	sudoers := SudoersRule(sudoUser)

	var b strings.Builder
	b.WriteString("set -e\n")
	b.WriteString("mkdir -p /usr/local/libexec\n")

	// helper
	writeHeredoc(&b, HelperPath, helper)
	fmt.Fprintf(&b, "chown root:wheel %q\n", HelperPath)
	fmt.Fprintf(&b, "chmod 755 %q\n", HelperPath)

	// sudoers (önce geçici, visudo -cf ile doğrula, sonra taşı)
	tmpSudoers := SudoersPath + ".tmp"
	writeHeredoc(&b, tmpSudoers, sudoers)
	fmt.Fprintf(&b, "chmod 440 %q\n", tmpSudoers)
	fmt.Fprintf(&b, "visudo -cf %q\n", tmpSudoers)
	fmt.Fprintf(&b, "mv %q %q\n", tmpSudoers, SudoersPath)

	// Eski sürümün pf.conf yaması + anchor dosyası (varsa)
	b.WriteString(legacyPFCleanupScript(pfConf))

	// LaunchDaemon dizininin var olduğundan emin ol (plist'i helper yazacak).
	fmt.Fprintf(&b, "mkdir -p %q\n", filepath.Dir(LaunchDaemonPath))

	return b.String()
}

// UninstallScript, uninstall için TEK osascript admin bloğunda çalışacak betiği
// üretir. SAFtır (yalnızca metin üretir).
//
// Helper `stop` com.apple/spoofdpi-tr anchor'ını boşaltır ve resolver
// dosyalarını siler; eski sürümden kalan pf.conf yaması da temizlenir.
func UninstallScript(pfConf string) string {
	var b strings.Builder
	// Hata olsa bile betiğin geri kalanı kontrollü ilerlesin; pfctl başarısını
	// AÇIKÇA bayrakla izleriz (|| true ile yutmadan).
	b.WriteString("set +e\n")

	// Daemon'u durdur (best-effort; pf güvenliğini etkilemez).
	fmt.Fprintf(&b, "%q unwatch 2>/dev/null\n", HelperPath)
	fmt.Fprintf(&b, "%q stop 2>/dev/null\n", HelperPath)

	b.WriteString(legacyPFCleanupScript(pfConf))

	// LaunchDaemon, helper ve sudoers'ı sil (pf'den bağımsız; her durumda).
	for _, p := range []string{LaunchDaemonPath, BootDaemonPath, HelperPath, SudoersPath} {
		fmt.Fprintf(&b, "rm -f %q\n", p)
	}
	// Launchd günlükleri (/var/log) ve bekçi pidfile'ı.
	b.WriteString("rm -f /var/log/spoofdpi-tr-*.log\n")
	fmt.Fprintf(&b, "rm -f %q\n", WatchPidPath)
	return b.String()
}

// legacyPFCleanupScript, eski sürümün pf.conf'a eklediği anchor satırlarını ve
// /etc/pf.anchors/spoofdpi-tr dosyasını temizleyen betik parçasını üretir
// (pf.conf'ta eski satır yoksa boş döner). install, upgrade-helper ve
// uninstall paylaşır; yan etkisizdir (metin üretir). `set -e` altında da,
// `set +e` altında da güvenlidir.
//
// BOOT GÜVENLİĞİ (#1): pf.conf'ta `load anchor ... from <AnchorPath>` satırı
// varken anchor dosyasını silmek, boot'ta pfctl -f /etc/pf.conf'un BAŞARISIZ
// olmasına yol açar (dangling load anchor → kural yüklenemez → internet bozulur).
// Bu yüzden SIRA katıdır ve pfctl hatası YUTULMAZ:
//
//  1. pf.conf'tan anchor satırlarını çıkar (yeni içerik yazılır).
//  2. pfctl -f /etc/pf.conf çalıştır ve BAŞARISINI doğrula.
//  3. SADECE (2) başarılıysa anchor dosyasını sil. pfctl -f başarısızsa anchor
//     dosyası KORUNUR (load anchor hâlâ geçerli kalır) ve hata raporlanır.
func legacyPFCleanupScript(pfConf string) string {
	if !HasLegacyAnchor(pfConf) {
		return ""
	}
	var b strings.Builder
	writeHeredoc(&b, PFConfPath, PFConfWithoutAnchor(pfConf))
	fmt.Fprintf(&b, "if pfctl -f %q; then\n", PFConfPath)
	fmt.Fprintf(&b, "  rm -f %q\n", AnchorPath)
	// Eski anchor'daki bellekte yüklü kurallar da boşalsın.
	fmt.Fprintf(&b, "  pfctl -a %q -F all 2>/dev/null || true\n", AnchorName)
	b.WriteString("else\n")
	fmt.Fprintf(&b, "  echo \"HATA: pfctl -f %s basarisiz — anchor dosyasi (%s) KORUNDU; pf.conf butunlugu icin manuel kontrol gerekli.\" >&2\n", PFConfPath, AnchorPath)
	b.WriteString("fi\n")
	return b.String()
}

// writeHeredoc, içeriği tek tırnaklı (genişletmesiz) heredoc ile dosyaya yazar.
// Sınırlayıcı tırnaklı olduğundan içerikteki $ ve “ kaçışsız korunur.
func writeHeredoc(b *strings.Builder, path, content string) {
	const delim = "SPOOFDPI_TR_EOF"
	fmt.Fprintf(b, "cat > %q <<'%s'\n", path, delim)
	b.WriteString(content)
	if !strings.HasSuffix(content, "\n") {
		b.WriteString("\n")
	}
	fmt.Fprintf(b, "%s\n", delim)
}

// RunAdmin, verilen bash betiğini tek bir macOS yönetici (admin) diyaloğuyla
// çalıştırır: osascript ... with administrator privileges. Betik geçici bir
// dosyaya yazılır ve `bash <dosya>` admin olarak koşturulur (tırnak kaçışı
// dertlerini önler). YAN ETKİLİDİR — yalnızca install/uninstall'da çağrılır.
func RunAdmin(bashScript, prompt string) error {
	tmp, err := os.CreateTemp("", "spoofdpi-tr-*.sh")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.WriteString(bashScript); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}

	// osascript: bash <tmp> komutunu admin yetkisiyle çalıştır.
	inner := fmt.Sprintf("/bin/bash %s", shellQuote(tmp.Name()))
	osa := fmt.Sprintf("do shell script %s with prompt %s with administrator privileges",
		appleScriptQuote(inner), appleScriptQuote(prompt))

	cmd := exec.Command("osascript", "-e", osa)
	cmd.Stdout = os.Stdout
	cmd.Stderr = os.Stderr
	return cmd.Run()
}

// shellQuote, tek bir yolu güvenli biçimde tek tırnağa alır.
func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// appleScriptQuote, AppleScript string literali üretir (çift tırnak + kaçış).
func appleScriptQuote(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}
