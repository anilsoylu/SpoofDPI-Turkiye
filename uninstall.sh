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

if [ "$(uname -s)" != "Darwin" ]; then
  echo "Bu araç şu an yalnızca macOS destekler." >&2
  exit 1
fi

echo "SpoofDPI Türkiye kaldırılıyor..."

# Method 1: if the binary is on PATH, let it clean up itself (-y skips the prompt).
# It empties the anchor, removes the split-DNS files, the helper, sudoers and
# LaunchDaemon, and deletes ~/.spoofdpi-tr (including the tpws binary).
if command -v "$BIN_NAME" &>/dev/null; then
  "$BIN_NAME" uninstall -y
  echo "✓ Kaldırıldı"
  exit 0
fi

# Method 2: fallback when the binary is not found: manual cleanup (needs root).
echo "Binary bulunamadı — manuel temizlik (yönetici parolası istenebilir)..."

# Stop the watcher (errors are ignored); this must run before the helper is deleted.
sudo "$HELPER_PATH" unwatch 2>/dev/null || true

# Stop the LaunchDaemon (the root tpws daemon).
sudo launchctl bootout system "$LAUNCHD_PATH" 2>/dev/null \
  || sudo launchctl unload -w "$LAUNCHD_PATH" 2>/dev/null || true

# Empty the anchor (in-memory rules) and remove the split-DNS files. Only files
# carrying the marker ("# managed by spoofdpi-tr") are ours.
sudo pfctl -a "$PF_ANCHOR" -F all 2>/dev/null || true
for f in "$RESOLVER_DIR"/*; do
  if [ -f "$f" ] && [ ! -L "$f" ] && [ "$(head -n 1 "$f")" = "$RESOLVER_MARKER" ]; then
    sudo rm -f "$f"
  fi
done
sudo dscacheutil -flushcache 2>/dev/null || true
sudo killall -HUP mDNSResponder 2>/dev/null || true

# Leftover pf.conf patch from an older version: remove our lines and reload pf.
# Boot safety: delete the legacy anchor file only if pfctl -f succeeded. If the
# `load anchor ... from $ANCHOR_PATH` line is still in pf.conf, or pfctl failed,
# deleting the file would break pf loading at boot.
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

# Remove system files. The legacy anchor file is deleted only when pf is safe.
sudo rm -f "$HELPER_PATH" "$SUDOERS_PATH" "$LAUNCHD_PATH" "$BOOT_PATH" 2>/dev/null || true
sudo rm -f /var/log/spoofdpi-tr-*.log "$WATCH_PID" 2>/dev/null || true
if [ "$anchor_safe_to_remove" -eq 1 ]; then
  sudo rm -f "$ANCHOR_PATH" 2>/dev/null || true
fi

# Remove the config and tpws binary directory.
rm -rf "$SPOOF_DIR"

# Remove the manager binaries (two common locations).
rm -f "/usr/local/bin/$BIN_NAME" "$HOME/.local/bin/$BIN_NAME"

echo "✓ Kaldırıldı"
