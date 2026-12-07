// Package macos, macOS Packet Filter (PF) kurallarını ve root helper script'ini
// üreten saf fonksiyonlar sağlar. Bu dosyadaki fonksiyonlar yan etkisizdir
// (metin üretir); gerçek pfctl çağrıları helper script'tedir.
package macos

import "strings"

// PFAnchor, kurallarımızın yüklendiği anchor'dır: Apple'ın kendi anchor'ının alt
// anchor'ı. Stok /etc/pf.conf zaten `rdr-anchor "com.apple/*"` ve
// `anchor "com.apple/*"` içerdiğinden pf.conf'a dokunmak gerekmez.
const PFAnchor = "com.apple/spoofdpi-tr"

// AppleRdrAnchorRef, ana kural setinin com.apple alt anchor'larını
// değerlendirdiğini gösteren satırdır (`pfctl -s nat` çıktısında aranır).
const AppleRdrAnchorRef = `rdr-anchor "com.apple/*"`

// ResolverDir ve ResolverMarker: bölünmüş DNS (split DNS) dosyaları. Marker
// ilk satırdır; yalnızca marker'lı dosyalar bizimdir, kullanıcının dosyasına
// dokunulmaz.
const (
	ResolverDir    = "/etc/resolver"
	ResolverMarker = "# managed by spoofdpi-tr"
)

// LEGACY: eski sürümler pf.conf'u yamalar ve /etc/pf.anchors/spoofdpi-tr
// yazardı. Bu sabitler yalnızca o kalıntıları temizlemek içindir.
const AnchorName = "spoofdpi-tr"

// Yol sabitleri — helper script ve manager bu yolları paylaşır.
const (
	AnchorPath       = "/etc/pf.anchors/" + AnchorName // legacy
	PFConfPath       = "/etc/pf.conf"
	HelperPath       = "/usr/local/libexec/spoofdpi-tr-helper"
	SudoersPath      = "/etc/sudoers.d/spoofdpi-tr"
	LaunchDaemonPath = "/Library/LaunchDaemons/com.spoofdpi-tr.plist"
	LaunchDaemonID   = "com.spoofdpi-tr"
	// Açılışta başlatma işi (mode=always): helper autostart yazar/siler.
	BootDaemonPath = "/Library/LaunchDaemons/com.spoofdpi-tr.boot.plist"
	BootDaemonID   = "com.spoofdpi-tr.boot"
	// Bekçi (watch) sürecinin pid dosyası.
	WatchPidPath = "/var/run/spoofdpi-tr-watch.pid"
)

// HasLegacyAnchor, pf.conf'ta eski sürümden kalma anchor satırı olup olmadığını döndürür.
func HasLegacyAnchor(pfConf string) bool {
	return PFConfWithoutAnchor(pfConf) != pfConf
}

// PFConfWithoutAnchor, eklenen üç anchor satırını metinden çıkarır (uninstall).
// Anchor'a ait herhangi bir satır içeren tüm satırlar atılır.
func PFConfWithoutAnchor(patched string) string {
	src := strings.Split(patched, "\n")
	var kept []string
	for _, l := range src {
		t := strings.TrimSpace(l)
		if isAnchorLine(t) {
			continue
		}
		kept = append(kept, l)
	}
	return strings.Join(kept, "\n")
}

// isAnchorLine, bir satırın bizim anchor referanslarımızdan biri olup olmadığını
// belirler. Hem rdr-anchor/anchor/load anchor varyantlarını yakalar.
func isAnchorLine(t string) bool {
	q := `"` + AnchorName + `"`
	if !strings.Contains(t, q) {
		return false
	}
	return strings.HasPrefix(t, "rdr-anchor ") ||
		strings.HasPrefix(t, "anchor ") ||
		strings.HasPrefix(t, "load anchor ")
}
