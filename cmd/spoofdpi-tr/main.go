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

// version is set through ldflags at build time.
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
		err = runInstall()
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
	case "watch": // internal: used by the menu bar app
		err = runWatch(args)
	case "unwatch": // internal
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

// runInstall runs the interactive install: one admin dialog places all system
// files, and everything after is passwordless.
func runInstall() error {
	p := cli.New(os.Stdin, os.Stdout)

	cfg, err := config.Load()
	if err != nil {
		return err
	}

	fmt.Println("SpoofDPI Türkiye kurulumu (tpws + PF)")
	fmt.Println()

	if !engine.IsInstalled() {
		return fmt.Errorf("tpws motoru bulunamadı: %s — önce tpws'i bu yola yerleştirin", engine.BinPath())
	}

	// Ask for the port until it is valid.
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

	// Pick categories.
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

	// Custom domains.
	var rejected []string
	if add, _ := p.AskYesNo("Özel domain eklemek ister misiniz?", false); add {
		for {
			line, _ := p.AskLine("  Domain (boş bırak=bitir)")
			if line == "" {
				break
			}
			domains = append(domains, line)
		}
	}
	cfg.Domains, rejected = config.SplitDomains(domains)
	warnRejected(rejected)

	if err := cfg.Save(); err != nil {
		return err
	}

	// Root install, one admin dialog.
	if err := installSystemFiles(); err != nil {
		return err
	}

	// Start (passwordless).
	if err := startProtection(cfg); err != nil {
		return fmt.Errorf("başlatma hatası: %w", err)
	}

	if len(cfg.Domains) == 0 {
		fmt.Printf("\n✓ Kuruldu ve başlatıldı. ⚠ Hiç domain seçili değil — 'spoofdpi-tr add <domain>' ekleyin.\n")
	} else {
		fmt.Printf("\n✓ Kuruldu ve başlatıldı — port %d, %d domain için DPI bypass aktif.\n", cfg.Port, len(cfg.Domains))
	}
	fmt.Println("Bundan sonra 'on'/'off'/'status' parolasız çalışır.")
	return nil
}

// installSystemFiles places the helper and sudoers rule in one admin dialog and
// cleans up a legacy pf.conf patch in the same dialog.
func installSystemFiles() error {
	// An unreadable pf.conf skips the legacy cleanup.
	pfConf, _ := os.ReadFile(macos.PFConfPath)

	user, err := macos.CurrentUser()
	if err != nil {
		return err
	}

	script := macos.InstallScript(string(pfConf), user)
	fmt.Println("\nSistem dosyaları yükleniyor — yönetici parolası istenebilir (tek seferlik)...")
	return macos.RunAdmin(script, "SpoofDPI Türkiye kurulum izni")
}

// startProtection turns protection on and records the intent. Only On's error
// is returned; once protection is on, later failures are only warnings.
func startProtection(cfg *config.Config) error {
	if err := macos.On(cfg.Port, cfg.Domains); err != nil {
		return err
	}
	setWanted(true)
	warnAutostart(syncAutostart(cfg))
	return nil
}

func runOn() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if !installedSystemFiles() {
		return fmt.Errorf("kurulu değil — önce 'spoofdpi-tr install' çalıştırın")
	}
	if err := startProtection(cfg); err != nil {
		return err
	}
	if len(cfg.Domains) == 0 {
		fmt.Printf("⚠ Hiç domain seçili değil — bypass hiçbir trafiği etkilemez.\n")
	} else {
		fmt.Printf("✓ Açık — port %d, %d domain için DPI bypass aktif.\n", cfg.Port, len(cfg.Domains))
	}
	return nil
}

// setWanted stores the protection intent; failure is only a warning. The
// config is reloaded because macos.On takes seconds and the app may have saved
// it meanwhile.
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

// runOff turns protection off. --keep-intent (internal, app quit) leaves the
// intent unchanged so protection returns at the next launch.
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
			fmt.Println(macos.ProtectionLine(macos.ProtectionOn(out, len(cfg.Domains))))
		}
	} else {
		fmt.Println("Kurulum: yok (install gerekli)")
	}
	// A stale helper can report status wrongly (notably the pf check). A
	// missing helper gets no warning; install was suggested above.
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
	domains, rejected, err := mergeDomains(cfg.Domains, args)
	warnRejected(rejected)
	if err != nil {
		return err
	}
	cfg.Domains = domains
	if err := cfg.Save(); err != nil {
		return err
	}
	fmt.Printf("✓ Eklendi. Toplam %d domain.\n", len(cfg.Domains))
	return refreshIfRunning(cfg)
}

// mergeDomains adds the valid args to base. It fails when args were given but
// none is valid, so a typo can never wipe or silently skip the user's list.
// No args at all is allowed (set with no args clears the list).
func mergeDomains(base, args []string) (domains, rejected []string, err error) {
	valid, rejected := config.SplitDomains(args)
	if len(args) > 0 && len(valid) == 0 {
		return nil, rejected, fmt.Errorf("geçerli alan adı yok, yapılandırma değişmedi")
	}
	domains = config.NormalizeDomains(append(append([]string{}, base...), valid...))
	return domains, rejected, nil
}

func warnRejected(rejected []string) {
	for _, r := range rejected {
		fmt.Fprintf(os.Stderr, "⚠ geçersiz alan adı atlandı: %s\n", r)
	}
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
	domains, rejected, err := mergeDomains(nil, args)
	warnRejected(rejected)
	if err != nil {
		return err
	}
	cfg.Domains = domains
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
	n, err := parsePort(args[0])
	if err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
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
	fi, statErr := os.Stdin.Stat()
	isTTY := statErr == nil && (fi.Mode()&os.ModeCharDevice) != 0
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

	pfConf, pfErr := os.ReadFile(macos.PFConfPath)
	return uninstall(pfConf, pfErr, macos.RunAdmin, func() error {
		dir, err := config.Dir()
		if err != nil {
			return err
		}
		return os.RemoveAll(dir)
	})
}

// uninstall runs the admin cleanup first and removes the user directory (which
// holds the tpws binary the LaunchDaemon points at) only after it succeeded, so
// a cancelled password dialog leaves a working install behind.
func uninstall(pfConf []byte, pfErr error, runAdmin func(script, prompt string) error, removeUserDir func() error) error {
	// The legacy pf.conf patch, if any, is removed from the current content;
	// an unreadable pf.conf means no legacy cleanup, not no admin cleanup.
	if pfErr != nil {
		pfConf = nil
	}
	fmt.Println("Sistem dosyaları kaldırılıyor — yönetici parolası istenebilir...")
	if err := runAdmin(macos.UninstallScript(string(pfConf)), "SpoofDPI Türkiye kaldırma izni"); err != nil {
		return fmt.Errorf("sistem temizliği başarısız, hiçbir şey kaldırılmadı; tekrar deneyin: %w", err)
	}
	if err := removeUserDir(); err != nil {
		fmt.Fprintf(os.Stderr, "uyarı: config silinemedi: %v\n", err)
	}
	fmt.Println("✓ Tamamen kaldırıldı.")
	return nil
}

// runUpdateEngine rebuilds tpws from the latest zapret source. A running
// service is stopped first and restarted afterwards, even when the build
// fails (the old binary stays in place then).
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

// runUpgradeHelper refreshes an outdated helper with one admin dialog. An old
// helper can report "on" while pf is off and skips the boot cleanup after
// stop. A legacy pf.conf patch is cleaned up in the same dialog.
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
	// Restart a running service so the anchor and resolvers are rebuilt.
	if wasRunning {
		cfg, err := config.Load()
		if err != nil {
			return err
		}
		return refreshIfRunning(cfg)
	}
	return nil
}

// refreshIfRunning restarts a running service with the new hostlist and port.
//
// Partial success: the config is already saved. If applying it to the running
// service fails, we print a warning with the fix and return nil, so the process
// does not exit 1 as if the save had failed.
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

// runWatch starts the watcher that stops protection when <pid> dies (internal).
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

// parsePid accepts only an integer >= 1.
func parsePid(s string) (int, error) {
	pid, err := strconv.Atoi(s)
	if err != nil || pid < 1 {
		return 0, fmt.Errorf("geçersiz pid: %s", s)
	}
	return pid, nil
}

// parsePort accepts only 1-65535 written as plain digits: no sign, space or suffix.
func parsePort(s string) (int, error) {
	n, err := strconv.Atoi(s)
	if err != nil || s[0] == '+' || s[0] == '-' {
		return 0, fmt.Errorf("kullanım: spoofdpi-tr port <1-65535>")
	}
	if err := config.ValidatePort(n); err != nil {
		return 0, err
	}
	return n, nil
}

// syncAutostart writes the boot job for the mode: always starts at boot on the
// current port; app stops at boot, which cleans up after a crash or power loss.
func syncAutostart(cfg *config.Config) error {
	if cfg.RunMode() == config.ModeAlways {
		return macos.Autostart(cfg.Port)
	}
	return macos.AutostartOff()
}

// runMode shows or changes the run mode. The always boot job is written only
// while the service runs; app mode (or a stopped service) writes the harmless
// stop-at-boot job.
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
		// A watcher would stop protection when the app quits.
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

// warnAutostart prints a boot job error as a warning; the mode is already saved.
func warnAutostart(err error) {
	if err != nil {
		fmt.Fprintf(os.Stderr, "⚠ açılışta başlatma güncellenemedi: %v\n", err)
	}
}

// installedSystemFiles reports whether the helper exists, which marks an install.
func installedSystemFiles() bool {
	info, err := os.Stat(macos.HelperPath)
	return err == nil && !info.IsDir()
}

// hasFlag reports whether args contains any of flags.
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
