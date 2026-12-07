import Foundation
import SwiftUI
import AppKit

// MARK: - Config JSON modeli

// Yalnızca app'in kullandığı alanlar (port + domains + mode). Go config'i ek alanlar
// (enable_doh, dns_addr) da yazabilir; Codable bilinmeyen anahtarları yok sayar.
// spoofdpi_version ARTIK YAZILMIYOR — zorunlu alan koymak decode'u bozardı.
private struct ConfigJSON: Codable {
    var port: Int
    var domains: [String]
    var mode: String?   // "app" | "always"; eksik/boş = app
}

// MARK: - Bağlantı testi sonucu

struct TestResult {
    var status: String   // "HTTP 200", "—", "..."
    var reachable: Bool
    var testing: Bool
}

// MARK: - AppState

@MainActor
final class AppState: ObservableObject {
    @Published var running: Bool = false
    @Published var port: Int = 988
    @Published var domains: [String] = []
    @Published var version: String = (Bundle.main.infoDictionary?["CFBundleShortVersionString"] as? String) ?? "1.0.0"
    @Published var cliInstalled: Bool = false
    @Published var busy: Bool = false
    @Published var mode: String = "app"

    @Published var lang: Lang = .tr
    @Published var lastMessage: String = ""
    @Published var testResults: [String: TestResult] = [:]

    // Çeviri kısayolu
    func t(_ key: String) -> String {
        Localization.t(key, lang: lang)
    }

    init() {
        refresh()
    }

    func refresh() {
        cliInstalled = CLI.findBinary() != nil

        let configPath = (NSHomeDirectory() as NSString)
            .appendingPathComponent(".spoofdpi-tr/config.json")
        if let data = try? Data(contentsOf: URL(fileURLWithPath: configPath)),
           let cfg = try? JSONDecoder().decode(ConfigJSON.self, from: data) {
            port = cfg.port
            domains = cfg.domains
            mode = (cfg.mode?.isEmpty ?? true) ? "app" : cfg.mode!
        } else {
            port = 988
            domains = []
            mode = "app"
        }

        running = isServiceRunning()
    }

    // MARK: - Servis durumu

    private func isServiceRunning() -> Bool {
        // Koruma ancak tpws çalışıyor, PF anchor yüklü VE split-DNS dosyaları
        // yerindeyken gerçekten açıktır; biri eksikse 443 ya bypasssız akar, ya
        // hiç akmaz ya da DNS sahte IP döner. Eski kod
        // gevşek kelime eşleşmesi yapıyor, bulamazsa launchctl'de etiketi görünce
        // "açık" diyordu — bu yüzden kapalıyken açık görünüyordu.
        guard cliInstalled else { return false }
        let out = CLI.status().out.lowercased()
        return out.contains("tpws: calisiyor") && out.contains("pf-anchor: dolu")
            && out.contains("dns: dolu")
    }

    // MARK: - Aksiyonlar

    // Kullanıcının koruma niyeti: yalnızca anahtar çevrilince değişir; uygulama
    // kapanırken koruma kapansa bile korunur, böylece sonraki açılışta geri gelir.
    private static let wantedKey = "protectionWanted"

    func toggle() {
        busy = true
        Task {
            let wasRunning = running
            UserDefaults.standard.set(!wasRunning, forKey: Self.wantedKey)
            if running {
                let r = CLI.off()
                lastMessage = r.out.trimmingCharacters(in: .whitespacesAndNewlines)
            } else {
                let r = CLI.on()
                lastMessage = r.out.trimmingCharacters(in: .whitespacesAndNewlines)
            }
            if lastMessage.isEmpty {
                if wasRunning {
                    lastMessage = lang == .tr ? "Koruma kapatıldı." : "Protection turned off."
                } else {
                    lastMessage = lang == .tr ? "Koruma açıldı." : "Protection turned on."
                }
            }
            refresh()
            busy = false
        }
    }

    // Açılış kancası (applicationDidFinishLaunching, ilk refresh sonrası): app
    // modunda niyet "açık" ise koruma geri açılır; niyet kapalıysa kapalı kalır.
    // Niyet hiç kaydedilmemişse (eski sürümden geçiş) mevcut durumdan türetilir.
    func applyLaunchPolicy() {
        guard cliInstalled, mode == "app" else { return }
        let defaults = UserDefaults.standard
        if defaults.object(forKey: Self.wantedKey) == nil {
            defaults.set(running, forKey: Self.wantedKey)
        }
        if defaults.bool(forKey: Self.wantedKey) && !running {
            toggle()
        }
        // Çökme/zorla kapatma/güç kaybında korumayı kapatacak bekçi.
        CLI.watch(ProcessInfo.processInfo.processIdentifier)
    }

    // Çıkış kancası (applicationWillTerminate; oturum kapatma/kapanışta da
    // tetiklenir): app modunda koruma açıksa SENKRON kapatır, niyete dokunmaz.
    func stopForQuit() {
        // Mod uygulama açıkken terminalden değişmiş olabilir (spoofdpi-tr mode
        // always); bayat değere göre always modda korumayı kapatmamak için
        // config ve durum yeniden okunur.
        refresh()
        guard cliInstalled, mode == "app", running else { return }
        CLI.off()
    }

    func setMode(_ m: String) {
        guard m != mode else { return }
        busy = true
        Task {
            let r = CLI.mode(m)
            if !r.ok {
                lastMessage = r.out.trimmingCharacters(in: .whitespacesAndNewlines)
            } else if m == "app" {
                CLI.watch(ProcessInfo.processInfo.processIdentifier)
            } else {
                CLI.unwatch()
            }
            refresh()
            busy = false
        }
    }

    func restart() {
        busy = true
        Task {
            CLI.off()
            let r = CLI.on()
            lastMessage = r.out.trimmingCharacters(in: .whitespacesAndNewlines)
            refresh()
            busy = false
        }
    }

    // applyDomains, metni satırlara böler, CLI ile kaydeder+uygular, sonra
    // config'ten okunan NORMALIZE edilmiş listeyi onSaved ile geri verir.
    // Çağıran taraf bununla TextEditor metnini yalnızca KAYDET sonrası
    // senkronlar (BUG3: kullanıcı yazarken ezilmez).
    func applyDomains(_ text: String, onSaved: (([String]) -> Void)? = nil) {
        busy = true
        Task {
            let lines = text
                .components(separatedBy: .newlines)
                .map { $0.trimmingCharacters(in: .whitespaces) }
                .filter { !$0.isEmpty }
            let r = CLI.set(lines)
            lastMessage = r.out.trimmingCharacters(in: .whitespacesAndNewlines)
            if lastMessage.isEmpty {
                lastMessage = lang == .tr
                    ? "Domainler kaydedildi ve uygulandı."
                    : "Domains saved and applied."
            }
            refresh()
            busy = false
            onSaved?(domains)
        }
    }

    func uninstall() {
        busy = true
        Task {
            CLI.uninstall()
            lastMessage = lang == .tr ? "Kaldırıldı." : "Uninstalled."
            refresh()
            busy = false
            // Kaldırma sonrası ortada çalışmayan bir panel bırakma; çık.
            // (@MainActor bağlamında main thread'de çalışır.)
            NSApplication.shared.terminate(nil)
        }
    }

    // MARK: - Eski yardımcılar (geriye uyumluluk)

    func addDomain(_ domain: String) {
        let trimmed = domain.trimmingCharacters(in: .whitespaces)
        guard !trimmed.isEmpty else { return }
        busy = true
        Task {
            CLI.add(trimmed)
            refresh()
            busy = false
        }
    }

    func removeDomain(_ domain: String) {
        busy = true
        Task {
            CLI.remove(domain)
            refresh()
            busy = false
        }
    }

    // setPort, portu değiştirir; servis çalışıyorsa CLI refreshIfRunning ile
    // helper'ı yeni portla yeniden başlatır (BUG1 fix sayesinde plist + anchor
    // birlikte güncellenir). Async; UI busy göstergesiyle donmaz.
    func setPort(_ p: Int, onDone: (() -> Void)? = nil) {
        busy = true
        Task {
            let r = CLI.setPort(p)
            lastMessage = r.out.trimmingCharacters(in: .whitespacesAndNewlines)
            if lastMessage.isEmpty {
                lastMessage = lang == .tr ? "Port \(p) olarak ayarlandı." : "Port set to \(p)."
            }
            refresh()
            busy = false
            onDone?()
        }
    }

    // MARK: - Bağlantı testi

    func runConnectionTests() {
        let targets: [(String, String)] = [
            ("Discord",            "https://discord.com"),
            ("OpenAI / Codex",     "https://api.openai.com"),
            ("Anthropic / Claude", "https://api.anthropic.com"),
            ("GitHub",             "https://github.com"),
        ]

        for (name, _) in targets {
            testResults[name] = TestResult(status: "...", reachable: false, testing: true)
        }

        Task {
            await withTaskGroup(of: (String, TestResult).self) { group in
                for (name, urlStr) in targets {
                    group.addTask {
                        guard let url = URL(string: urlStr) else {
                            return (name, TestResult(status: "—", reachable: false, testing: false))
                        }
                        var request = URLRequest(url: url, timeoutInterval: 6)
                        request.httpMethod = "HEAD"
                        do {
                            let (_, response) = try await URLSession.shared.data(for: request)
                            let code = (response as? HTTPURLResponse)?.statusCode ?? 0
                            return (name, TestResult(status: "HTTP \(code)", reachable: true, testing: false))
                        } catch {
                            return (name, TestResult(status: "—", reachable: false, testing: false))
                        }
                    }
                }
                for await (name, result) in group {
                    testResults[name] = result
                }
            }
        }
    }
}
