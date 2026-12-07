import Foundation

// MARK: - Dil

enum Lang: String, CaseIterable {
    case tr = "TR"
    case en = "EN"
}

// MARK: - Çeviri sözlüğü

private let translations: [String: [Lang: String]] = [
    "btn.saveapply":            [.tr: "Kaydet ve Uygula",      .en: "Save & Apply"],
    "btn.apply":                [.tr: "Uygula",                .en: "Apply"],
    // Onay
    "uninstall.confirm":        [.tr: "SpoofDPI Türkiye'yi tamamen kaldırmak istediğinizden emin misiniz?",
                                 .en: "Are you sure you want to completely uninstall SpoofDPI Türkiye?"],
    "uninstall.confirm.btn":    [.tr: "Kaldır",               .en: "Uninstall"],
    "cancel":                   [.tr: "İptal",                 .en: "Cancel"],

    // MARK: - Native panel (yeni tasarım)
    "app.title":                [.tr: "SpoofDPI Türkiye",      .en: "SpoofDPI Türkiye"],
    "row.port":                 [.tr: "Port",                  .en: "Port"],
    "section.domains":          [.tr: "ALAN ADLARI",           .en: "DOMAINS"],
    "domains.hint":             [.tr: "Her satıra bir alan adı yazın.", .en: "One domain per line."],
    "footer.test":              [.tr: "Bağlantı testi",        .en: "Connection test"],
    "footer.settings":          [.tr: "Ayarlar",               .en: "Settings"],
    // Bağlantı testi sayfası
    "test.title":               [.tr: "Bağlantı Testi",        .en: "Connection Test"],
    "test.run":                 [.tr: "Testi Çalıştır",        .en: "Run Test"],
    "test.idle":                [.tr: "Test edilmedi",         .en: "Not tested"],
    // Ayarlar sayfası
    "settings.title":           [.tr: "Ayarlar",               .en: "Settings"],
    "settings.port":            [.tr: "Port",                  .en: "Port"],
    "settings.port.invalid":    [.tr: "Port 1-65535 aralığında olmalı.", .en: "Port must be between 1 and 65535."],
    "settings.mode":            [.tr: "Çalışma modu",          .en: "Run mode"],
    "settings.mode.app":        [.tr: "Uygulama açıkken",      .en: "While the app is open"],
    "settings.mode.always":     [.tr: "Her zaman (uygulamasız)", .en: "Always (without the app)"],
    "settings.mode.app.hint":   [.tr: "Koruma uygulama açıkken ve anahtar açıkken çalışır; uygulamadan çıkınca kapanır.",
                                 .en: "Protection runs while the app is open and the switch is on; it stops when you quit."],
    "settings.mode.always.hint": [.tr: "Koruma uygulama olmadan da çalışır ve bilgisayar açılınca kendiliğinden başlar.",
                                  .en: "Protection runs without the app and starts by itself when the computer boots."],
    "settings.language":        [.tr: "Dil",                   .en: "Language"],
    "settings.version":         [.tr: "Sürüm",                 .en: "Version"],
    "settings.uninstall":       [.tr: "SpoofDPI'ı Kaldır",     .en: "Uninstall SpoofDPI"],
    "settings.quit":            [.tr: "Uygulamadan Çık",       .en: "Quit App"],
    "done":                     [.tr: "Bitti",                 .en: "Done"],

    // MARK: - Durum kartı (kahraman) + geri bildirim + kurulum
    "status.protected.title":   [.tr: "Korunuyorsunuz",        .en: "Protected"],
    "status.protected.sub":     [.tr: "site korunuyor",        .en: "sites protected"],
    "status.off.title":         [.tr: "Koruma kapalı",         .en: "Protection off"],
    "status.off.sub":           [.tr: "Açmak için anahtarı kullanın", .en: "Use the switch to turn on"],
    "btn.discordprofile":       [.tr: "Discord profili",       .en: "Discord profile"],
    "install.incomplete":       [.tr: "Kurulum tamamlanmamış",  .en: "Setup incomplete"],
    "install.run":              [.tr: "Terminal'de şunu çalıştırın:", .en: "Run this in Terminal:"],
]

// MARK: - Namespace (AppState.Localization.t erişimi için)

enum Localization {
    static func t(_ key: String, lang: Lang) -> String {
        translations[key]?[lang] ?? key
    }
}
