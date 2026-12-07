package macos

import (
	"fmt"
	"strings"
)

// HelperScript, root yetkisiyle çalışan bash helper script metnini üretir.
// /usr/local/libexec/spoofdpi-tr-helper olarak yazılır (root:wheel 0755).
//
// Sudoers kuralı sayesinde bu script parolasız `sudo` ile çağrılabilir; tüm
// ayrıcalıklı işlemler (pfctl, launchctl, anchor + plist dosyası yazımı) burada
// yapılır.
//
// tpwsBin, hostlist ve excludes install anında gömülür (kurulum kullanıcısına
// göre sabit yollar). Böylece helper, plist'i HER `start <port>` çağrısında
// GÜNCEL portla kendisi yeniden üretebilir (BUG1 fix): port değişince anchor
// da plist de aynı porta hizalanır ve daemon taze başlar.
//
// excludes (--hostlist-exclude), desync'i tolere edemeyen ama engelli de
// olmayan host'lara desync uygulanmamasını sağlar (düz relay); örn.
// Discord güncelleme CDN'i desync'li handshake'e yanıt vermez.
//
// Komutlar:
//
//	start <tpwsPort>               : plist'i GÜNCEL portla yaz, pf'yi yükle+aktif et,
//	                                 kuralları com.apple/spoofdpi-tr anchor'ına yükle,
//	                                 split-DNS resolver dosyalarını yaz, tpws daemon'u
//	                                 (yeniden) başlat ve portu gerçekten dinleyene
//	                                 kadar doğrula.
//	                                 Domainler tpws tarafından --hostlist
//	                                 dosyasından okunur; daemon taze başladığında
//	                                 güncel hostlist'i yeniden okur.
//	stop                           : tpws daemon'u durdur, anchor'ı boşalt, resolver
//	                                 dosyalarını ve plist'i sil ki açılışta koruma
//	                                 kendiliğinden geri gelmesin.
//	autostart <port>|off           : mode=always için açılışta `start <port>` çalıştıran
//	                                 boot plist'ini yaz (şimdi yüklenmez) ya da sil.
//	watch <pid>                    : <pid> ölünce (çökme/zorla kapatma) stop'u çalıştıran
//	                                 ayrık bekçiyi başlat; unwatch onu durdurur.
//	status                         : tpws çalışıyor mu + anchor dolu mu + dns dolu mu.
func HelperScript(tpwsBin, hostlist, excludes string) string {
	// %[n]$s ile alan adlarını sabitlere bağlıyoruz; bash içindeki $1/$2 gibi
	// değişkenler Go format dizisinde %% kaçışıyla korunur.
	return fmt.Sprintf(`#!/bin/bash
# spoofdpi-tr root helper — sudoers ile parolasız çağrılır.
# Tüm ayrıcalıklı PF/launchctl işlemleri burada yapılır.
set -euo pipefail

PF_ANCHOR=%[1]q
PF_CONF=%[2]q
PLIST=%[3]q
DAEMON_ID=%[4]q
TPWS_BIN=%[5]q
HOSTLIST=%[6]q
EXCLUDES=%[7]q
RESOLVER_DIR=%[8]q
RESOLVER_MARKER=%[9]q
BOOT_PLIST=%[11]q
BOOT_ID=%[12]q
HELPER=%[13]q
WATCH_PIDFILE=%[14]q
WATCH_INTERVAL="${WATCH_INTERVAL:-2}"

# load_anchor, kuralları Apple'ın com.apple alt anchor'ına stdin'den yükler
# (kalıcı kural dosyası yok; açılışta kendiliğinden gelmez). Tek negatif tablo:
# "from { !a !b }" listesi pfctl'de OR'lu kurallara açılır ve dışlama işlemez.
# Hedef (to) özel/LAN bloklarında değilse 443 yönlendirilir. "user { >root }"
# tpws'in kendi çıkışının tekrar yönlendirilmesini (döngü) önler.
load_anchor() {
  local port="$1"
  pfctl -a "$PF_ANCHOR" -f - 2>/dev/null <<EOF
table <spoofdpi-tr-skip> const { 127.0.0.0/8 10.0.0.0/8 172.16.0.0/12 192.168.0.0/16 169.254.0.0/16 100.64.0.0/10 }
rdr on lo0 inet proto tcp from any to ! <spoofdpi-tr-skip> port 443 -> 127.0.0.1 port ${port}
pass out route-to (lo0 127.0.0.1) inet proto tcp from any to ! <spoofdpi-tr-skip> port 443 user { >root }
EOF
}

# check_port, $1'i ayrıcalık sınırında doğrular: yalnızca 1-65535 aralığında
# ondalık sayı. Aksi halde mesajı basıp 2 ile çıkar (start ve autostart paylaşır).
check_port() {
  case "$1" in
    ''|*[!0-9]*) echo "gecersiz port: $1" >&2; exit 2 ;;
  esac
  if [ "$1" -lt 1 ] || [ "$1" -gt 65535 ]; then
    echo "port 1-65535 araliginda olmali: $1" >&2; exit 2
  fi
}

# check_pid, $1'i doğrular: yalnızca rakam, 1..99999999. Aksi halde 2 ile çıkar.
check_pid() {
  case "$1" in
    ''|*[!0-9]*) echo "gecersiz pid: $1" >&2; exit 2 ;;
  esac
  if [ "${#1}" -gt 8 ] || [ "$1" -lt 1 ]; then
    echo "pid 1-99999999 araliginda olmali: $1" >&2; exit 2
  fi
}

# write_boot_plist, açılışta çalışacak tek seferlik işi yazar: "start <port>"
# (mode=always) ya da "stop" (mode=app: çökme/elektrik kesintisinden kalanı
# her açılışta temizler). KeepAlive yok; şimdi bootstrap edilmez.
# Kullanım: write_boot_plist start <port> | write_boot_plist stop
write_boot_plist() {
  local args="		<string>$1</string>"
  [ $# -lt 2 ] || args="${args}
		<string>$2</string>"
  cat > "$BOOT_PLIST" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>${BOOT_ID}</string>
	<key>ProgramArguments</key>
	<array>
		<string>${HELPER}</string>
${args}
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>StandardOutPath</key>
	<string>/var/log/spoofdpi-tr-boot.out.log</string>
	<key>StandardErrorPath</key>
	<string>/var/log/spoofdpi-tr-boot.err.log</string>
</dict>
</plist>
EOF
  chown root:wheel "$BOOT_PLIST" 2>/dev/null || true
  chmod 644 "$BOOT_PLIST"
}

# valid_domain, $1'i küçük harfe çevirip YALNIZCA geçerli bir DNS adıysa
# (en az iki etiket; slash, nokta-dizisi, baştaki/sondaki tire yok; etiket en
# fazla 63, tüm ad en fazla 253 karakter) yazdırır.
# HOSTLIST kullanıcı tarafından yazılabilir (güvenilmez); sonuç dosya adı olur.
valid_domain() {
  local d re
  re='^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?(\.[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?)+$'
  d="$(printf '%%s' "$1" | tr 'A-Z' 'a-z')"
  [ "${#d}" -le 253 ] || return 1
  [[ "$d" =~ $re ]] || return 1
  printf '%%s' "$d"
}

# is_managed, dosya bizim marker'ımızla başlıyorsa (symlink değil) doğrudur.
is_managed() {
  [ -f "$1" ] && [ ! -L "$1" ] && [ "$(head -n 1 "$1" 2>/dev/null)" = "$RESOLVER_MARKER" ]
}

flush_dns() {
  dscacheutil -flushcache 2>/dev/null || true
  killall -HUP mDNSResponder 2>/dev/null || true
}

# remove_resolvers, marker'lı resolver dosyalarından $1 (boşlukla çevrili
# " a.com b.com " listesi) içinde OLMAYANLARI siler. Kullanıcının dosyalarına dokunmaz.
remove_resolvers() {
  local keep="$1" f name
  for f in "$RESOLVER_DIR"/*; do
    is_managed "$f" || continue
    name="${f##*/}"
    case "$keep" in
      *" ${name} "*) ;;
      *) rm -f "$f" ;;
    esac
  done
}

# sync_resolvers, hostlist'teki her domain için /etc/resolver/<domain> yazar
# (macOS yerel split DNS: yalnızca bu domainler 1.1.1.1'e sorulur; ISP DNS'in
# sahte IP'si atlanır), listeden çıkanları siler.
sync_resolvers() {
  local keep=" " line d f
  mkdir -p "$RESOLVER_DIR"
  if [ -r "$HOSTLIST" ]; then
    while read -r line || [ -n "$line" ]; do
      d="$(valid_domain "$line")" || continue
      f="$RESOLVER_DIR/$d"
      if [ -e "$f" ] || [ -L "$f" ]; then
        is_managed "$f" || continue
      fi
      printf '%%s\nnameserver 1.1.1.1\nnameserver 1.0.0.1\n' "$RESOLVER_MARKER" > "$f"
      chmod 644 "$f"
      keep="${keep}${d} "
    done < "$HOSTLIST"
  fi
  remove_resolvers "$keep"
  flush_dns
}

# has_listed_resolver, hostlist'teki en az bir geçerli domain için
# $RESOLVER_DIR/<domain> düz dosyası varsa (bizim ya da kullanıcının) doğrudur.
has_listed_resolver() {
  local line d
  [ -r "$HOSTLIST" ] || return 1
  while read -r line || [ -n "$line" ]; do
    d="$(valid_domain "$line")" || continue
    [ -f "$RESOLVER_DIR/$d" ] && return 0
  done < "$HOSTLIST"
  return 1
}

# write_plist, LaunchDaemon plist'ini GÜNCEL portla yeniden üretir (BUG1 fix).
# tpws bin + hostlist yolu install anında gömülüdür; yalnızca port değişkendir.
#
# Desync stratejisi kasten "--split-pos=2" (midsld YOK): midsld, SNI konumuna
# bağlı hesap yapar ve alışılmadık ClientHello'ları bozar (Discord masaüstü
# updater'ı native-tls ile asılı kalır/RST yer); düz "2" her hello şekliyle
# çalışır ve DPI'ı yine atlatır (ölçüldü: curl + native-tls probe 200).
write_plist() {
  local port="$1"
  cat > "$PLIST" <<EOF
<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key>
	<string>${DAEMON_ID}</string>
	<key>ProgramArguments</key>
	<array>
		<string>${TPWS_BIN}</string>
		<string>--user=root</string>
		<string>--port=${port}</string>
		<string>--bind-addr=127.0.0.1</string>
		<string>--hostlist=${HOSTLIST}</string>
		<string>--hostlist-exclude=${EXCLUDES}</string>
		<string>--split-pos=2</string>
		<string>--oob=tls</string>
	</array>
	<key>RunAtLoad</key>
	<true/>
	<key>KeepAlive</key>
	<true/>
	<key>ThrottleInterval</key>
	<integer>5</integer>
	<key>ProcessType</key>
	<string>Adaptive</string>
	<key>StandardOutPath</key>
	<string>/var/log/spoofdpi-tr-tpws.out.log</string>
	<key>StandardErrorPath</key>
	<string>/var/log/spoofdpi-tr-tpws.err.log</string>
</dict>
</plist>
EOF
  chown root:wheel "$PLIST" 2>/dev/null || true
  chmod 644 "$PLIST"
}

# port_listener_pids, 127.0.0.1:<port>'u DİNLEYEN PID'leri (varsa) yazdırır.
port_listener_pids() {
  lsof -nP -iTCP:"$1" -sTCP:LISTEN -t 2>/dev/null || true
}

# daemon_start, eski örneği TAMAMEN temizleyip (port boşalana kadar bekleyerek)
# plist'i taze bootstrap eder ve YENİ daemon'ın gerçekten dinlediğini doğrular.
#
# #4: bootout asenkron tamamlanabilir ve eski tpws portu hâlâ tutuyor olabilir;
# bu durumda hemen bootstrap edilirse verify_listen ESKİ process'i "başladı"
# sanır (yanlış pozitif). Bu yüzden bootstrap'tan ÖNCE port BOŞALANA kadar
# bekleriz; takılı kalan stale tpws varsa öldürürüz.
# #7: sabit süre yerine port-boşaldı sinyaliyle beklenir (yük-bağımsız, ~max 10sn).
daemon_start() {
  local port="$1" i pids
  if launchctl print "system/${DAEMON_ID}" >/dev/null 2>&1; then
    launchctl bootout "system/${DAEMON_ID}" >/dev/null 2>&1 || true
  fi
  # bootout'un oturmasını VE portun boşalmasını bekle (yük-bağımsız, ~max 10sn).
  for i in $(seq 1 20); do
    if ! launchctl print "system/${DAEMON_ID}" >/dev/null 2>&1 \
       && [ -z "$(port_listener_pids "$port")" ]; then
      break
    fi
    sleep 0.5
  done
  # Hâlâ portu tutan stale dinleyici kaldıysa zorla öldür (eski tpws), sonra
  # portun gerçekten boşalmasını kısa süre bekle.
  pids="$(port_listener_pids "$port")"
  if [ -n "$pids" ]; then
    kill -TERM $pids 2>/dev/null || true
    for i in 1 2 3 4 5 6; do
      [ -z "$(port_listener_pids "$port")" ] && break
      sleep 0.5
    done
    pids="$(port_listener_pids "$port")"
    if [ -n "$pids" ]; then
      kill -KILL $pids 2>/dev/null || true
      sleep 0.5
    fi
  fi
  launchctl enable "system/${DAEMON_ID}" >/dev/null 2>&1 || true
  launchctl bootstrap system "$PLIST"
}

# do_stop, korumayı kapatır: daemon + anchor + resolver + plist. İdempotent;
# stop komutu ve watch bekçisi paylaşır.
do_stop() {
  daemon_stop
  pfctl -a "$PF_ANCHOR" -F all 2>/dev/null || true
  remove_resolvers " "
  flush_dns
  # launchd bootstraps every plist in /Library/LaunchDaemons at boot, so leaving
  # the file behind turns protection back on by itself. start rewrites it.
  rm -f "$PLIST"
}

# watcher_pid, pidfile'ın adını verdiği bekçi YAŞIYORSA (ve komut satırı bu
# script ise; PID yeniden kullanımına karşı) pid'ini yazdırır.
watcher_pid() {
  local wp cmd
  wp="$(cat "$WATCH_PIDFILE" 2>/dev/null || true)"
  case "$wp" in ''|*[!0-9]*) return 0 ;; esac
  cmd="$(ps -p "$wp" -o command= 2>/dev/null || true)"
  case "$cmd" in
    *"${0##*/}"*) printf '%%s' "$wp" ;;
  esac
}

kill_watcher() {
  local wp
  wp="$(watcher_pid)"
  [ -z "$wp" ] || kill "$wp" 2>/dev/null || true
  rm -f "$WATCH_PIDFILE"
}

daemon_stop() {
  launchctl bootout "system/${DAEMON_ID}" >/dev/null 2>&1 || \
    launchctl unload -w "$PLIST" >/dev/null 2>&1 || true
}

# verify_listen, YENİ tpws daemon'ının verilen portu gerçekten DİNLEDİĞİNİ
# doğrular (#4: yanlış pozitif önleme). Yalnızca "biri dinliyor" yetmez; dinleyen
# PID, launchctl'in bizim DAEMON_ID için bildirdiği PID ile EŞLEŞMELİDİR. Böylece
# bootout'tan sağ kalan eski bir process "yeni daemon başladı" sanılmaz.
# KeepAlive ile daemon yüklü görünse bile süreç çökebilir; ~max 5sn dene.
verify_listen() {
  local port="$1" i lpids dpid
  for i in $(seq 1 10); do
    lpids="$(port_listener_pids "$port")"
    if [ -n "$lpids" ]; then
      # launchctl'in bildirdiği PID dinleyiciler arasında mı?
      dpid="$(launchctl print "system/${DAEMON_ID}" 2>/dev/null \
        | sed -n 's/.*[[:space:]]pid = \([0-9][0-9]*\).*/\1/p' | head -n1 || true)"
      if [ -n "$dpid" ]; then
        for p in $lpids; do
          [ "$p" = "$dpid" ] && return 0
        done
      else
        # launchctl PID raporlamadıysa (bazı sürümler), en azından port dinleniyor.
        return 0
      fi
    fi
    sleep 0.5
  done
  return 1
}

cmd="${1:-}"
case "$cmd" in
  start)
    port="${2:-}"
    # Domainler tpws tarafından --hostlist dosyasından okunur; helper yalnızca
    # PF + daemon yaşam döngüsünü yönetir. daemon_start her zaman bootout+
    # bootstrap yaptığından tpws taze başlar ve güncel hostlist'i yeniden okur.
    if [ -z "$port" ]; then echo "kullanim: start <port>" >&2; exit 2; fi
    # GÜVENLİK: sudoers kuralı 'helper *' olduğundan kullanıcı bu root script'i
    # doğrudan keyfi argümanla çağırabilir; Go tarafının int doğrulamasına
    # GÜVENME. port'u burada, ayrıcalık sınırında doğrula (bkz. check_port).
    check_port "$port"
    # Sıra önemli: 443 yönlendirmesi EN SON yüklenir. Daemon dinlemeden
    # yönlendirme açık kalırsa tüm HTTPS kırılır; set -e ile önceki adımlardaki
    # bir hata yönlendirmeyi hiç yüklemeden çıkar. Çalışan servis yeniden
    # başlatılırken (add/remove/port) eski yönlendirme de önce kaldırılır ki
    # tpws kapalıyken trafik ölü porta gitmesin.
    pfctl -a "$PF_ANCHOR" -F all 2>/dev/null || true
    write_plist "$port"
    sync_resolvers
    daemon_start "$port"
    if ! verify_listen "$port"; then
      echo "HATA: tpws ${port} portunu dinlemiyor (daemon baslatilamadi)." >&2
      echo "Teshis: launchctl print system/${DAEMON_ID} ve /var/log/spoofdpi-tr-tpws.err.log" >&2
      exit 1
    fi
    # pfctl -f her çağrıda "Use of -f option..." bilgi satırını stderr'e basar;
    # bu gürültü CLI çıktısına ve menubar geri bildirimine sızardı. Hata
    # durumunda set -e zaten abort eder; sonraki verify_listen + status
    # kontrolleri gerçek arızayı yakalar.
    pfctl -f "$PF_CONF" 2>/dev/null
    pfctl -e 2>/dev/null || true
    load_anchor "$port"
    main_nat="$(pfctl -s nat 2>/dev/null || true)"
    if ! grep -qF %[10]q <<<"$main_nat"; then
      echo "HATA: /etc/pf.conf com.apple/* anchor'ina referans vermiyor; yonlendirme etkin degil." >&2
      pfctl -a "$PF_ANCHOR" -F all 2>/dev/null || true
      daemon_stop
      remove_resolvers " "
      flush_dns
      rm -f "$PLIST"
      exit 1
    fi
    echo "spoofdpi-tr basladi (port ${port})"
    ;;
  stop)
    do_stop
    echo "spoofdpi-tr durdu"
    ;;
  autostart)
    # Boot işini yazar. <port>: açılışta start (mode=always). off: açılışta
    # stop (mode=app; çökme/güç kesintisinden kalanı temizler), plist silinmez.
    # Argüman yine ayrıcalık sınırında doğrulanır.
    arg="${2:-}"
    case "$arg" in
      off)
        write_boot_plist stop
        echo "acilista baslatma kapali (acilista stop)"
        ;;
      *)
        if [ -z "$arg" ]; then echo "kullanim: autostart <port>|off" >&2; exit 2; fi
        check_port "$arg"
        write_boot_plist start "$arg"
        echo "acilista baslatma acik (port ${arg})"
        ;;
    esac
    ;;
  watch)
    # Uygulama çökerse/zorla kapatılırsa korumayı kapatan bekçi. <pid> yalnızca
    # rakam olmalı; başlangıç zamanı (lstart) PID yeniden kullanımını ayırt eder.
    wpid="${2:-}"
    check_pid "$wpid"
    started="$(ps -p "$wpid" -o lstart= 2>/dev/null || true)"
    if [ -z "$started" ]; then echo "pid yok: $wpid" >&2; exit 1; fi
    kill_watcher
    (
      while [ "$(ps -p "$wpid" -o lstart= 2>/dev/null || true)" = "$started" ]; do
        sleep "$WATCH_INTERVAL"
      done
      do_stop || true
      rm -f "$WATCH_PIDFILE"
    ) </dev/null >/dev/null 2>&1 &
    echo "$!" > "$WATCH_PIDFILE"
    echo "bekci basladi (pid ${wpid})"
    ;;
  unwatch)
    kill_watcher
    echo "bekci durdu"
    ;;
  status)
    # "calisiyor" yalnızca daemon yüklü VE port dinleniyorsa raporlanır; böylece
    # çökmüş ama yüklü görünen daemon "calisiyor" demez (BUG2 doğrulaması).
    listening=0
    if lsof -nP -iTCP -sTCP:LISTEN 2>/dev/null | grep -q tpws; then
      listening=1
    fi
    if launchctl print "system/${DAEMON_ID}" >/dev/null 2>&1 && [ "$listening" -eq 1 ]; then
      echo "tpws: calisiyor"
    else
      echo "tpws: durdu"
    fi
    # Loaded rules mean nothing while pf is disabled or the main ruleset does
    # not reference com.apple/* (a macOS update can reset /etc/pf.conf).
    pf_info="$(pfctl -s info 2>/dev/null || true)"
    anchor_nat="$(pfctl -a "$PF_ANCHOR" -s nat 2>/dev/null || true)"
    main_nat="$(pfctl -s nat 2>/dev/null || true)"
    if grep -q "Status: Enabled" <<<"$pf_info" \
       && grep -q rdr <<<"$anchor_nat" \
       && grep -qF %[10]q <<<"$main_nat"; then
      echo "pf-anchor: dolu"
    else
      echo "pf-anchor: bos"
    fi
    if [ -n "$(watcher_pid)" ]; then
      echo "watch: aktif"
    else
      echo "watch: yok"
    fi
    # DNS half: a resolver file exists for at least one listed domain.
    if has_listed_resolver; then
      echo "dns: dolu"
    else
      echo "dns: bos"
    fi
    ;;
  *)
    echo "kullanim: spoofdpi-tr-helper start|stop|status|autostart|watch|unwatch" >&2
    exit 2
    ;;
esac
`, PFAnchor, PFConfPath, LaunchDaemonPath, LaunchDaemonID, tpwsBin, hostlist, excludes,
		ResolverDir, ResolverMarker, AppleRdrAnchorRef, BootDaemonPath, BootDaemonID, HelperPath, WatchPidPath)
}

// Plist üretimi TEK KAYNAK olarak helper'ın write_plist fonksiyonundadır (#2);
// Go tarafı plist üretmez. Bkz. HelperScript içindeki write_plist.

// SudoersRule, helper'ın parolasız çağrılmasını sağlayan sudoers satırını üretir.
// /etc/sudoers.d/spoofdpi-tr olarak yazılır (chmod 440, visudo -cf ile doğrula).
func SudoersRule(user string) string {
	return fmt.Sprintf("%s ALL=(root) NOPASSWD: %s *\n", user, HelperPath)
}

// xmlEscape, plist string'leri için minimal XML kaçışı yapar.
func xmlEscape(s string) string {
	r := strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
	)
	return r.Replace(s)
}
