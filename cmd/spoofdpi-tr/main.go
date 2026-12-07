package main

import (
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/anilsoylu/SpoofDPI-Turkiye/internal/blocklist"
	"github.com/anilsoylu/SpoofDPI-Turkiye/internal/cli"
	"github.com/anilsoylu/SpoofDPI-Turkiye/internal/config"
	"github.com/anilsoylu/SpoofDPI-Turkiye/internal/engine"
	"github.com/anilsoylu/SpoofDPI-Turkiye/internal/macos"
)

// version, derleme sırasında ldflags ile gömülür; varsayılan "dev".
var version = "dev"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(1)
	}

	cmd := os.Args[1]
	args := os.Args[2:]

	var err error
	switch cmd {
	case "version", "-v", "--version":
		fmt.Printf("spoofdpi-tr %s\n", version)
	case "install":
		err = runInstall(args)
	case "on", "start":
		err = runOn()
	case "off", "stop":
		err = runOff(args)
	case "status":
		err = runStatus()
	case "add":
		err = runAdd(args)
	case "remove":
		err = runRemove(args)
	case "list":
		err = runList()
	case "set":
		err = runSet(args)
	case "port":
		err = runPort(args)
	case "watch": // dahili: menü çubuğu uygulaması kullanır
		err = runWatch(args)
	case "unwatch": // dahili
		err = macos.Unwatch()
	case "mode":
		err = runMode(args)
	case "uninstall":
		err = runUninstall(args)
	case "update-engine":
		err = runUpdateEngine()
	case "upgrade-helper":
		err = runUpgradeHelper()
	case "help", "-h", "--help":
		usage()
	default:
		fmt.Fprintf(os.Stderr, "bilinmeyen komut: %s\n\n", cmd)
		usage()
		os.Exit(1)
	}

	if err != nil {
		fmt.Fprintf(os.Stderr, "hata: %v\n", err)
		os.Exit(1)
	}
}

func usage() {
	fmt.Print(`spoofdpi-tr — Türkiye için tpws+PF transparan DPI bypass yöneticisi

Kullanım:
  spoofdpi-tr <komut> [argümanlar]

Komutlar:
  install         İnteraktif kurulum (port, servisler, domainler) — bir kez admin onayı
  on              Bypass'ı başlat (parolasız)
  off             Bypass'ı durdur (parolasız)
  status          Servis ve yapılandırma durumunu göster
  add <domain>    Bypass listesine domain ekle
  remove <dom>    Bypass listesinden domain çıkar
  set <domain...> Bypass listesini verilen domainlerle tamamen değiştir
  list            Bypass edilen domainleri göster
  port <numara>   tpws redirect portunu değiştir (1-65535)
  mode [app|always]  Çalışma modu: app (uygulama açıkken) ya da always (her zaman, açılışta da)
  uninstall       Tüm yapılandırma ve sistem dosyalarını kaldır [-y]
  update-engine   tpws motorunu son zapret sürümünden yeniden derle
  upgrade-helper  Kurulu helper'ı güncel şablonla yenile (tek seferlik admin)
  version         Sürümü göster
`)
}

// runInstall, interaktif kurulumu yürütür. Tek bir osascript admin diyaloğuyla
// tüm sistem dosyalarını yerleştirir; sonrası parolasızdır.
func runInstall(args []string) error {
	_ = args
	p := cli.New(os.Stdin, os.Stdout)

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	fmt.Println("SpoofDPI Türkiye kurulumu (tpws + PF)")
	fmt.Println()

	// tpws motoru hazır mı?
	if !engine.IsInstalled() {
		return fmt.Errorf("tpws motoru bulunamadı: %s — önce tpws'i bu yola yerleştirin", engine.BinPath())
	}

	// 1. Port sor (geçersizse tekrar sor).
	for {
		port, err := p.AskInt("tpws redirect portu", cfg.Port)
		if err != nil {
			return err
		}
		if err := config.ValidatePort(port); err != nil {
			fmt.Fprintf(os.Stderr, "Hata: %v\n", err)
			continue
		}
		cfg.Port = port
		break
	}

	// 2. Kategori seç.
	fmt.Println("\nHangi servisler bypass edilsin?")
	var domains []string
	for _, c := range blocklist.Categories() {
		yes, err := p.AskYesNo("  "+c.Title, true)
		if err != nil {
			return err
		}
		if yes {
			domains = append(domains, c.Domains...)
		}
	}

	// 3. Özel domain.
	if add, _ := p.AskYesNo("Özel domain eklemek ister misiniz?", false); add {
		for {
			line, _ := p.AskLine("  Domain (boş bırak=bitir)")
			if line == "" {
				break
			}
			domains = append(domains, line)
		}
	}
	cfg.Domains = config.NormalizeDomains(domains)

	// 4. Kaydet.
	if err := cfg.Save(); err != nil {
		return err
	}

	// 5. ROOT KURULUM — tek admin diyaloğu.
	if err := installSystemFiles(cfg); err != nil {
		return err
	}

	// 6. Başlat (parolasız).
	if err := macos.On(cfg.Port, cfg.Domains); err != nil {
		return fmt.Errorf("başlatma hatası: %w", err)
	}
	setWanted(true)
	warnAutostart(syncAutostart(cfg))

	if len(cfg.Domains) == 0 {
		fmt.Printf("\n✓ Kuruldu ve başlatıldı. ⚠ Hiç domain seçili değil — 'spoofdpi-tr add <domain>' ekleyin.\n")
	} else {
		fmt.Printf("\n✓ Kuruldu ve başlatıldı — port %d, %d domain için DPI bypass aktif.\n", cfg.Port, len(cfg.Domains))
	}
	fmt.Println("Bundan sonra 'on'/'off'/'status' parolasız çalışır.")
	return nil
}

// installSystemFiles, helper ve sudoers'ı tek admin diyaloğuyla yerleştirir;
// eski sürümün pf.conf yaması varsa aynı diyalogda temizler.
func installSystemFiles(cfg *config.Config) error {
	// Eski yama temizliği için mevcut pf.conf (okunamazsa temizlik atlanır).
	pfConf, _ := os.ReadFile(macos.PFConfPath)

	user, err := macos.CurrentUser()
	if err != nil {
		return err
	}

	tpwsBin := engine.BinPath()

	// Plist'i install betiği YAZMAZ; install sonrası macos.On() çağrısı
	// `helper start <port>` ile plist'i TEK KAYNAK olarak üretir (#2).
	script := macos.InstallScript(string(pfConf), tpwsBin, user)
	fmt.Println("\nSistem dosyaları yükleniyor — yönetici parolası istenebilir (tek seferlik)...")
	return macos.RunAdmin(script, "SpoofDPI Türkiye kurulum izni")
}

func runOn() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if !installedSystemFiles() {
		return fmt.Errorf("kurulu değil — önce 'spoofdpi-tr install' çalıştırın")
	}
	if err := macos.On(cfg.Port, cfg.Domains); err != nil {
		return err
	}
	// Koruma açıldı; bundan sonraki hatalar uyarıdır (durum zaten değişti).
	setWanted(true)
	warnAutostart(syncAutostart(cfg))
	if len(cfg.Domains) == 0 {
		fmt.Printf("⚠ Hiç domain seçili değil — bypass hiçbir trafiği etkilemez.\n")
	} else {
		fmt.Printf("✓ Açık — port %d, %d domain için DPI bypass aktif.\n", cfg.Port, len(cfg.Domains))
	}
	return nil
}

// setWanted, koruma niyetini config'e yazar; başarısızlık yalnızca uyarıdır.
// Config taze okunur: macOS.On saniyeler sürer ve bu arada başka bir süreç
// (uygulamadan domain/port kaydı) config'i değiştirmiş olabilir.
func setWanted(v bool) {
	cfg, err := config.Load()
	if err == nil {
		cfg.Wanted = &v
		err = cfg.Save()
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "⚠ koruma niyeti kaydedilemedi: %v\n", err)
	}
}

// runOff, korumayı kapatır. --keep-intent (dahili; uygulama çıkışı) niyeti
// değiştirmez, böylece sonraki açılışta koruma geri gelir.
func runOff(args []string) error {
	if !installedSystemFiles() {
		return fmt.Errorf("kurulu değil — önce 'spoofdpi-tr install' çalıştırın")
	}
	if err := macos.Off(); err != nil {
		return err
	}
	if !hasFlag(args, "--keep-intent") {
		setWanted(false)
	}
	warnAutostart(macos.AutostartOff())
	fmt.Println("✓ Kapalı — 443 trafiği doğrudan akıyor.")
	return nil
}

func runStatus() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	fmt.Printf("Port   : %d\n", cfg.Port)
	fmt.Printf("Domain : %d\n", len(cfg.Domains))
	fmt.Printf("Mod    : %s\n", cfg.RunMode())
	fmt.Printf("tpws   : %v\n", engine.IsInstalled())
	if installedSystemFiles() {
		out, err := macos.Status()
		fmt.Print(strings.TrimRight(out, "\n") + "\n")
		if err != nil {
			fmt.Fprintf(os.Stderr, "hata: durum okunamadı: %v\n", err)
		} else {
			protection := "kapali"
			if macos.ProtectionOn(out) {
				protection = "acik"
			}
			fmt.Printf("Koruma : %s\n", protection)
		}
	} else {
		fmt.Println("Kurulum: yok (install gerekli)")
	}
	// Kurulu helper eskiyse durum satırları (özellikle pf kontrolü) kör
	// olabilir; kullanıcıyı tek seferlik yenilemeye yönlendir. Helper hiç
	// yoksa (kurulum yok) uyarı basılmaz — yukarıda install önerildi zaten.
	if stale, err := macos.HelperStale(); err == nil && stale {
		fmt.Println("UYARI: helper güncel değil — yenileyin: spoofdpi-tr upgrade-helper")
	}
	return nil
}

func runAdd(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("kullanım: spoofdpi-tr add <domain>")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	cfg.Domains = config.NormalizeDomains(append(cfg.Domains, args...))
	if err := cfg.Save(); err != nil {
		return err
	}
	fmt.Printf("✓ Eklendi. Toplam %d domain.\n", len(cfg.Domains))
	return refreshIfRunning(cfg)
}

func runRemove(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("kullanım: spoofdpi-tr remove <domain>")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	rm := map[string]bool{}
	for _, a := range config.NormalizeDomains(args) {
		rm[a] = true
	}
	var kept []string
	for _, d := range cfg.Domains {
		if !rm[d] {
			kept = append(kept, d)
		}
	}
	cfg.Domains = kept
	if err := cfg.Save(); err != nil {
		return err
	}
	fmt.Printf("✓ Çıkarıldı. Toplam %d domain.\n", len(cfg.Domains))
	return refreshIfRunning(cfg)
}

func runSet(args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	cfg.Domains = config.NormalizeDomains(args)
	if err := cfg.Save(); err != nil {
		return err
	}
	fmt.Printf("✓ %d domain ayarlandı.\n", len(cfg.Domains))
	return refreshIfRunning(cfg)
}

func runList() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if len(cfg.Domains) == 0 {
		fmt.Println("(domain yok)")
		return nil
	}
	for _, d := range cfg.Domains {
		fmt.Println(d)
	}
	return nil
}

func runPort(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("kullanım: spoofdpi-tr port <1-65535>")
	}
	n := 0
	if _, err := fmt.Sscanf(args[0], "%d", &n); err != nil || args[0] == "" {
		return fmt.Errorf("kullanım: spoofdpi-tr port <1-65535>")
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if err := config.ValidatePort(n); err != nil {
		return err
	}
	cfg.Port = n
	if err := cfg.Save(); err != nil {
		return err
	}
	fmt.Printf("✓ Port %d olarak ayarlandı.\n", n)
	return refreshIfRunning(cfg)
}

func runUninstall(args []string) error {
	fi, _ := os.Stdin.Stat()
	isTTY := (fi.Mode() & os.ModeCharDevice) != 0
	forceYes := hasFlag(args, "-y", "--yes")

	if isTTY && !forceYes {
		p := cli.New(os.Stdin, os.Stdout)
		ok, err := p.AskYesNo("Tüm yapılandırma ve sistem dosyaları silinsin mi?", false)
		if err != nil {
			return err
		}
		if !ok {
			fmt.Println("İptal edildi.")
			return nil
		}
	}

	// Eski pf.conf yaması (varsa) mevcut içerikten çıkarılır.
	if data, err := os.ReadFile(macos.PFConfPath); err == nil {
		script := macos.UninstallScript(string(data))
		fmt.Println("Sistem dosyaları kaldırılıyor — yönetici parolası istenebilir...")
		if err := macos.RunAdmin(script, "SpoofDPI Türkiye kaldırma izni"); err != nil {
			fmt.Fprintf(os.Stderr, "uyarı: sistem temizliği hatası: %v\n", err)
		}
	}

	// Kullanıcı config dizinini sil (tpws binary'si dahil).
	if dir, err := config.Dir(); err == nil {
		if err := os.RemoveAll(dir); err != nil {
			fmt.Fprintf(os.Stderr, "uyarı: config silinemedi: %v\n", err)
		}
	}

	fmt.Println("✓ Tamamen kaldırıldı.")
	return nil
}

// runUpdateEngine, tpws motorunu son zapret kaynağından yeniden derleyip kurar.
// Servis çalışıyorsa önce durdurulur, derleme sonrası (başarılı da olsa,
// başarısız da olsa) eski haline döndürülür; derleme başarısızsa eski binary
// yerinde kaldığından servis eski motorla devam eder.
func runUpdateEngine() error {
	running := installedSystemFiles() && macos.IsRunning()
	if running {
		if err := macos.Off(); err != nil {
			return fmt.Errorf("servis durdurulamadı: %w", err)
		}
	}

	fmt.Println("tpws motoru güncelleniyor (son zapret kaynağından derleniyor)...")
	buildErr := engine.BuildFromSource(engine.ZapretRepo)

	if running {
		cfg, err := config.Load()
		if err != nil {
			return fmt.Errorf("config okunamadı, servis kapalı kaldı — 'spoofdpi-tr on' ile başlatın: %w", err)
		}
		if err := macos.On(cfg.Port, cfg.Domains); err != nil {
			return fmt.Errorf("servis başlatılamadı — 'spoofdpi-tr on' ile deneyin: %w", err)
		}
	}
	if buildErr != nil {
		return buildErr
	}
	fmt.Println("✓ tpws motoru güncellendi.")
	return nil
}

// runUpgradeHelper, diskteki helper güncel şablondan sapmışsa TEK yönetici
// diyaloğuyla yeniler. Eski helper'la durum tespiti kör kalır (pf kapalıyken
// bile "açık" raporu) ve stop sonrası açılış temizliği yapılmaz; yenileme
// bunları kalıcı düzeltir. Eski sürümün pf.conf yaması varsa aynı diyalogda
// temizlenir (sudoers/plist'e dokunulmaz).
func runUpgradeHelper() error {
	stale, err := macos.HelperStale()
	if err != nil {
		return fmt.Errorf("helper okunamadı — önce 'spoofdpi-tr install' çalıştırın: %w", err)
	}
	pfConf, _ := os.ReadFile(macos.PFConfPath)
	if !stale && !macos.HasLegacyAnchor(string(pfConf)) {
		fmt.Println("✓ helper güncel.")
		return nil
	}
	wasRunning := macos.IsRunning()
	fmt.Println("Helper güncelleniyor — yönetici parolası istenebilir (tek seferlik)...")
	if err := macos.RefreshHelper(string(pfConf)); err != nil {
		return fmt.Errorf("helper yenilenemedi: %w", err)
	}
	fmt.Println("✓ helper güncellendi.")
	// Servis çalışıyorsa yeni helper'la yeniden başlat (anchor/resolver yenilenir).
	if wasRunning {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		return refreshIfRunning(cfg)
	}
	return nil
}

// refreshIfRunning, servis çalışıyorsa yeni hostlist/port ile yeniden başlatır.
//
// KISMİ BAŞARI (#3): config zaten DİSKE KAYDEDİLDİ (çağıran "✓ kaydedildi"
// yazdı). Servis çalışıyorken canlı uygulama BAŞARISIZ olursa kullanıcı bunu
// AÇIKÇA bilmeli: kaydedilen ayar çalışan servise uygulanamadı. Bu durumda
// hata DÖNDÜRMEYİZ (config kaydı başarılı; süreç exit 1 ile "her şey bozuldu"
// dememeli), bunun yerine net bir uyarı + düzeltme adımı yazarız.
func refreshIfRunning(cfg *config.Config) error {
	if !installedSystemFiles() || !macos.IsRunning() {
		return nil
	}
	if err := macos.On(cfg.Port, cfg.Domains); err != nil {
		fmt.Fprintf(os.Stderr,
			"⚠ config kaydedildi ama çalışan servise uygulanamadı: %v\n"+
				"  Yeni ayarları etkinleştirmek için: spoofdpi-tr on\n", err)
		return nil
	}
	warnAutostart(syncAutostart(cfg))
	fmt.Println("✓ Servis yeni ayarlarla yeniden yüklendi.")
	return nil
}

// runWatch, <pid> ölünce korumayı kapatan bekçiyi başlatır (dahili komut).
func runWatch(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("kullanım: spoofdpi-tr watch <pid>")
	}
	pid, err := parsePid(args[0])
	if err != nil {
		return err
	}
	return macos.Watch(pid)
}

// parsePid, yalnızca tamsayı ve >= 1 olan pid'i kabul eder.
func parsePid(s string) (int, error) {
	pid, err := strconv.Atoi(s)
	if err != nil || pid < 1 {
		return 0, fmt.Errorf("geçersiz pid: %s", s)
	}
	return pid, nil
}

// syncAutostart, boot işini moda göre yazar: always → açılışta start (güncel
// port); app → açılışta stop (çökme/güç kesintisinden kalanı temizler).
func syncAutostart(cfg *config.Config) error {
	if cfg.RunMode() == config.ModeAlways {
		return macos.Autostart(cfg.Port)
	}
	return macos.AutostartOff()
}

// runMode, çalışma modunu gösterir ya da değiştirir. Servis çalışırken always
// boot işini yazar; app (ve servis kapalıyken) boot işini siler (zararsız).
func runMode(args []string) error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		fmt.Println(cfg.RunMode())
		return nil
	}
	if err := config.ValidateMode(args[0]); err != nil {
		return err
	}
	cfg.Mode = args[0]
	if err := cfg.Save(); err != nil {
		return err
	}
	fmt.Printf("✓ Mod: %s\n", cfg.Mode)
	if !installedSystemFiles() {
		return nil
	}
	if cfg.Mode == config.ModeAlways {
		// always modunda bekçi olmamalı; uygulama kapanınca korumayı kapatırdı.
		_ = macos.Unwatch()
		if macos.IsRunning() {
			warnAutostart(macos.Autostart(cfg.Port))
		} else {
			fmt.Println("Not: açılışta başlatma, koruma açıldıktan sonra etkinleşir — 'spoofdpi-tr on'.")
		}
		return nil
	}
	warnAutostart(macos.AutostartOff())
	return nil
}

// warnAutostart, boot işi hatasını (mod zaten kaydedildi) uyarı olarak yazar.
func warnAutostart(err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "⚠ açılışta başlatma güncellenemedi: %v\n", err)
	}
}

// installedSystemFiles, helper'ın yerinde olup olmadığını döndürür (kurulum işareti).
func installedSystemFiles() bool {
	info, err := os.Stat(macos.HelperPath)
	return err == nil && !info.IsDir()
}

// hasFlag, args içinde verilen bayraklardan biri var mı kontrol eder.
func hasFlag(args []string, flags ...string) bool {
	for _, a := range args {
		for _, f := range flags {
			if a == f {
				return true
			}
		}
	}
	return false
}
