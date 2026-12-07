[Türkçe](#türkçe) | [English](#english)

## Türkçe

SpoofDPI Türkiye, macOS'ta DPI (Derin Paket İnceleme) engellerini seçtiğiniz alan adları için aşan bir komut satırı aracı ve menü çubuğu uygulamasıdır. Tarayıcıda olduğu gibi masaüstü uygulamalarında da çalışır, Discord masaüstü dahil. Listede olmayan trafiğe dokunmaz.

Yalnızca macOS (Apple Silicon ve Intel).

### Kurulum

```bash
curl -fsSL https://raw.githubusercontent.com/anilsoylu/SpoofDPI-Turkiye/master/install.sh | bash
```

Betik `spoofdpi-tr` komutunu kurar (release varsa indirir, yoksa Go ile derler) ve tpws motorunu kaynaktan derler; bunun için Xcode Command Line Tools gerekir (`xcode-select --install`). Ardından kurulumu tamamlayın:

```bash
spoofdpi-tr install
```

Port ve bypass edilecek servisleri sorar, bir kez yönetici parolası ister. Bundan sonra açıp kapatmak parola istemez.

Eski bir sürümden güncellediyseniz bir kez `spoofdpi-tr upgrade-helper` çalıştırın.

### Kullanım

```bash
spoofdpi-tr on                  # korumayı aç
spoofdpi-tr off                 # korumayı kapat
spoofdpi-tr status              # durum
spoofdpi-tr list                # listedeki alan adları
spoofdpi-tr add discord.com     # alan adı ekle
spoofdpi-tr remove discord.com  # alan adı çıkar
spoofdpi-tr set a.com b.com     # listeyi baştan yaz
spoofdpi-tr port 9090           # portu değiştir (varsayılan 988)
spoofdpi-tr mode always         # çalışma modu: app ya da always
spoofdpi-tr update-engine       # tpws'i son zapret kaynağından yeniden derle
spoofdpi-tr upgrade-helper      # kurulu helper'ı güncelle
spoofdpi-tr uninstall           # kaldır
```

Alt alan adları otomatik kapsanır: `discord.com` eklemek `cdn.discord.com` gibi adresleri de kapsar. Geçersiz bir girdi uyarıyla atlanır.

İki çalışma modu var:

- `app` (varsayılan): koruma yalnızca menü çubuğu uygulaması açıkken ve anahtarı açıkken çalışır. Uygulamadan çıkınca kapanır, uygulama çökerse de küçük bir bekçi süreç kapatır. Anahtar açık bırakıldıysa uygulama bir sonraki açılışta korumayı geri açar.
- `always`: uygulama olmadan sürekli çalışır ve bilgisayar açılınca kendiliğinden başlar. `off` açılışta başlatmayı da kapatır.

### Menü çubuğu uygulaması

Menü çubuğunda durur, Dock'ta görünmez. Açma/kapama anahtarı, alan adı listesi (tek tıkla Discord profili dahil), bağlantı testi ve ayarlar (port, mod, Türkçe/İngilizce) içerir.

```bash
cd menubar
./build-app.sh
open "SpoofDPI-Türkiye.app"
```

Derlemek için Go ve Xcode Command Line Tools gerekir. Uygulama kendi içindeki `spoofdpi-tr`'yi kullanır, ama sistem kurulumu için önce bir kez `spoofdpi-tr install` çalışmış olmalıdır. Kurulum eksikse korumayı açmaya çalıştığınızda uygulama bunu söyler.

### Kaldırma

```bash
curl -fsSL https://raw.githubusercontent.com/anilsoylu/SpoofDPI-Turkiye/master/uninstall.sh | bash
```

`spoofdpi-tr uninstall` aynı işi yapar. Korumayı kapatır; helper, sudoers kuralı, LaunchDaemon ve `/etc/resolver` altındaki kendi dosyalarını siler, `~/.spoofdpi-tr` dizinini kaldırır. Yönetici onayı verilmezse hiçbir şey silinmez. `spoofdpi-tr` komutunun kendisi `/usr/local/bin` ya da `~/.local/bin` içinde kalır; isterseniz elle silin.

### Nasıl çalışır

macOS PF (Packet Filter), 443 numaralı porta giden trafiği yerel tpws motoruna yönlendirir ([bol-van/zapret](https://github.com/bol-van/zapret)). tpws, listedeki alan adları için TLS `ClientHello`'yu bölüp out-of-band bir baytla gönderir (`--split-pos=2 --oob=tls`), böylece DPI alan adını okuyamaz. Diğer bağlantılar olduğu gibi geçer. Yönlendirme sistem proxy'sine bağlı olmadığı için proxy ayarını dinlemeyen uygulamalar da kapsanır.

PF kuralları Apple'ın kendi anchor'ı altına (`com.apple/spoofdpi-tr`) yüklenir, `/etc/pf.conf` değiştirilmez. Listedeki her alan adı için `/etc/resolver/<alan adı>` dosyası yazılır; bu adlar 1.1.1.1 ve 1.0.0.1 üzerinden çözülür, operatör DNS'inin verdiği sahte IP devre dışı kalır. Bu dosyalar `# managed by spoofdpi-tr` satırıyla başlar ve araç yalnızca bunlara dokunur.

### Güvenlik

- tpws indirilmez, kurulumda kaynaktan derlenir.
- TLS şifresi çözülmez; araç trafiğin içeriğini görmez.
- 443 trafiğini yönlendirmek root yetkisi ister. Kurulum bu yüzden bir kez parola sorar ve yalnızca `spoofdpi-tr-helper` için parolasız bir sudoers kuralı ekler. Helper aldığı port ve pid argümanlarını kendisi doğrular.

---

## English

SpoofDPI Turkiye is a command line tool and menu bar app that gets past DPI (Deep Packet Inspection) blocks on macOS for the domains you choose. It works in desktop apps as well as browsers, including the Discord desktop app. Traffic to other domains is left alone.

macOS only (Apple Silicon and Intel).

### Install

```bash
curl -fsSL https://raw.githubusercontent.com/anilsoylu/SpoofDPI-Turkiye/master/install.sh | bash
```

The script installs the `spoofdpi-tr` command (downloaded from a release, or built with Go if there is none) and builds the tpws engine from source, which needs Xcode Command Line Tools (`xcode-select --install`). Then finish the setup:

```bash
spoofdpi-tr install
```

It asks for a port and the services to bypass, and asks for your admin password once. Turning protection on and off needs no password after that.

If you upgraded from an older version, run `spoofdpi-tr upgrade-helper` once.

### Usage

```bash
spoofdpi-tr on                  # turn protection on
spoofdpi-tr off                 # turn protection off
spoofdpi-tr status              # show status
spoofdpi-tr list                # list domains
spoofdpi-tr add discord.com     # add a domain
spoofdpi-tr remove discord.com  # remove a domain
spoofdpi-tr set a.com b.com     # replace the list
spoofdpi-tr port 9090           # change the port (default 988)
spoofdpi-tr mode always         # run mode: app or always
spoofdpi-tr update-engine       # rebuild tpws from the latest zapret source
spoofdpi-tr upgrade-helper      # refresh the installed helper
spoofdpi-tr uninstall           # remove everything
```

Subdomains are covered: adding `discord.com` also covers `cdn.discord.com` and the like. Invalid entries are skipped with a warning.

There are two run modes:

- `app` (default): protection runs only while the menu bar app is open and its switch is on. Quitting the app turns it off, and a small watchdog turns it off if the app crashes. If the switch was left on, the app turns protection back on at its next launch.
- `always`: runs without the app and starts by itself at boot. `off` also turns off start at boot.

### Menu bar app

The app sits in the menu bar with no Dock icon. It has an on/off switch, the domain list (with a one-click Discord profile), a connection test, and settings for port, mode and language (Turkish or English).

```bash
cd menubar
./build-app.sh
open "SpoofDPI-Türkiye.app"
```

Building needs Go and Xcode Command Line Tools. The app uses its own bundled `spoofdpi-tr`, but `spoofdpi-tr install` has to run once for the system setup. If it hasn't, the app says so when you try to turn protection on.

### Uninstall

```bash
curl -fsSL https://raw.githubusercontent.com/anilsoylu/SpoofDPI-Turkiye/master/uninstall.sh | bash
```

`spoofdpi-tr uninstall` does the same. It turns protection off, deletes the helper, the sudoers rule, the LaunchDaemon and its own files under `/etc/resolver`, and removes `~/.spoofdpi-tr`. If you decline the admin prompt, nothing is removed. The `spoofdpi-tr` command itself stays in `/usr/local/bin` or `~/.local/bin`; delete it by hand if you like.

### How it works

macOS PF (Packet Filter) redirects traffic bound for port 443 to the local tpws engine ([bol-van/zapret](https://github.com/bol-van/zapret)). For domains on the list, tpws splits the TLS `ClientHello` and sends it with an out-of-band byte (`--split-pos=2 --oob=tls`), so the DPI cannot read the domain name. Other connections pass through unchanged. The redirect does not depend on the system proxy, so apps that ignore proxy settings are covered too.

The PF rules load under Apple's own anchor (`com.apple/spoofdpi-tr`); `/etc/pf.conf` is not modified. For each listed domain the tool writes `/etc/resolver/<domain>`, so those names resolve through 1.1.1.1 and 1.0.0.1 and the fake IP from the ISP's DNS is skipped. These files start with `# managed by spoofdpi-tr`, and the tool touches no others.

### Security

- tpws is not downloaded; it is built from source during install.
- TLS is never decrypted, and the tool cannot see the content of your traffic.
- Redirecting port 443 needs root. Installation therefore asks for your password once and adds a passwordless sudoers rule for `spoofdpi-tr-helper` only. The helper validates the port and pid arguments it receives.

---

MIT License. Copyright (c) 2026 Anıl Soylu
