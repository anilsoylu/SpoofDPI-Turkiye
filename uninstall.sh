#!/bin/bash
set -euo pipefail

BIN_NAME="spoofdpi-tr"

# System paths (checked against internal/macos by internal/contracts).
HELPER_PATH="/usr/local/libexec/spoofdpi-tr-helper"
SUDOERS_PATH="/etc/sudoers.d/spoofdpi-tr"
ANCHOR_PATH="/etc/pf.anchors/spoofdpi-tr" # legacy
PF_ANCHOR="com.apple/spoofdpi-tr"
RESOLVER_DIR="/etc/resolver"
RESOLVER_MARKER="# managed by spoofdpi-tr"
LAUNCHD_PATH="/Library/LaunchDaemons/com.spoofdpi-tr.plist"
LAUNCHD_ID="com.spoofdpi-tr"
BOOT_PATH="/Library/LaunchDaemons/com.spoofdpi-tr.boot.plist"
PF_CONF="/etc/pf.conf"
WATCH_PID="/var/run/spoofdpi-tr-watch.pid"
SPOOF_DIR="$HOME/.spoofdpi-tr"

# Platform kontrolü — yalnızca macOS.
if [ "$(uname -s)" != "Darwin" ]; then
  echo "Bu araç şu an yalnızca macOS destekler." >&2
  exit 1
fi

echo "SpoofDPI Türkiye kaldırılıyor..."

# Yöntem 1: binary PATH'teyse kendi kendine temizlesin (-y ile onay atlama).
# Bu, anchor'ı boşaltır, split-DNS dosyalarını ve helper/sudoers/LaunchDaemon'u siler
# ve ~/.spoofdpi-tr dizinini (tpws binary dahil) kaldırır.
if command -v "$BIN_NAME" &>/dev/null; then
  "$BIN_NAME" uninstall -y
  echo "✓ Kaldırıldı"
  exit 0
fi

# Yöntem 2: Fallback — binary bulunamazsa manuel temizlik (root gerekir).
echo "Binary bulunamadı — manuel temizlik (yönetici parolası istenebilir)..."

# Bekçiyi durdur (hata önemsiz); helper silinmeden önce çalışmalı.
sudo "$HELPER_PATH" unwatch 2>/dev/null || true

# LaunchDaemon'u durdur (tpws root daemon).
sudo launchctl bootout system "$LAUNCHD_PATH" 2>/dev/null \
  || sudo launchctl unload -w "$LAUNCHD_PATH" 2>/dev/null || true

# Anchor'ı boşalt (bellekteki kurallar) ve split-DNS dosyalarını sil. Yalnızca
# marker'lı ("# managed by spoofdpi-tr") dosyalar bizimdir.
sudo pfctl -a "$PF_ANCHOR" -F all 2>/dev/null || true
for f in "$RESOLVER_DIR"/*; do
  if [ -f "$f" ] && [ ! -L "$f" ] && [ "$(head -n 1 "$f")" = "$RESOLVER_MARKER" ]; then
    sudo rm -f "$f"
  fi
done
sudo dscacheutil -flushcache 2>/dev/null || true
sudo killall -HUP mDNSResponder 2>/dev/null || true

# Eski sürümden kalan pf.conf yaması: satırlarımızı çıkar ve pf'yi yeniden yükle.
# BOOT GÜVENLİĞİ (#1): eski anchor dosyasını YALNIZCA pfctl -f başarılıysa sil.
# `load anchor ... from $ANCHOR_PATH` satırı pf.conf'tan çıkmadan veya pfctl
# başarısızken anchor dosyası silinirse boot'ta pf yüklemesi kırılır.
anchor_safe_to_remove=1
if [ -f "$PF_CONF" ] && grep -q '"spoofdpi-tr"' "$PF_CONF"; then
  sudo sed -i '' \
    -e '/^[[:space:]]*rdr-anchor[[:space:]]*"spoofdpi-tr"/d' \
    -e '/^[[:space:]]*anchor[[:space:]]*"spoofdpi-tr"/d' \
    -e '/^[[:space:]]*load anchor[[:space:]]*"spoofdpi-tr"/d' \
    "$PF_CONF" 2>/dev/null || true
  if ! sudo pfctl -f "$PF_CONF"; then
    anchor_safe_to_remove=0
    echo "HATA: pfctl -f $PF_CONF başarısız — anchor dosyası ($ANCHOR_PATH) KORUNDU." >&2
  fi
fi

# Sistem dosyalarını sil. Eski anchor dosyası yalnızca pf güvenliyse silinir.
sudo rm -f "$HELPER_PATH" "$SUDOERS_PATH" "$LAUNCHD_PATH" "$BOOT_PATH" 2>/dev/null || true
sudo rm -f /var/log/spoofdpi-tr-*.log "$WATCH_PID" 2>/dev/null || true
if [ "$anchor_safe_to_remove" -eq 1 ]; then
  sudo rm -f "$ANCHOR_PATH" 2>/dev/null || true
fi

# Yapılandırma + tpws binary dizinini sil.
rm -rf "$SPOOF_DIR"

# Manager binary'lerini sil (iki yaygın konum).
rm -f "/usr/local/bin/$BIN_NAME" "$HOME/.local/bin/$BIN_NAME"

echo "✓ Kaldırıldı"
