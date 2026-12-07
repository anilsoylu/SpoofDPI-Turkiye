import Foundation
import SwiftUI
import AppKit

// MARK: - Config JSON model

// Only the fields the app uses (port, domains, mode, wanted). The Go config may also
// write extra fields (enable_doh, dns_addr); Codable ignores unknown keys. Do not add a
// required field here: it would break decoding of existing config files.
private struct ConfigJSON: Codable {
    var port: Int
    var domains: [String]?   // older CLI versions wrote null when the list was empty
    var mode: String?   // "app" or "always"; any value other than "always" means app
    var wanted: Bool?   // protection intent (written by CLI on/off); nil = never saved
}

// MARK: - Connection test result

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
    // True once a CLI is found and `spoofdpi-tr install` has put the root helper in place.
    @Published var installed: Bool = false
    @Published var busy: Bool = false
    @Published var mode: String = "app"

    @Published var lang: Lang = .tr
    @Published var lastMessage: String = ""
    @Published var testResults: [String: TestResult] = [:]

    func t(_ key: String) -> String {
        Localization.t(key, lang: lang)
    }

    init() {
        refresh()
    }

    func refresh() {
        installed = CLI.findBinary() != nil
            && FileManager.default.fileExists(atPath: Self.helperPath)

        if let cfg = Self.readConfig() {
            port = cfg.port
            domains = cfg.domains ?? []
            mode = Self.runMode(cfg)
        } else {
            port = 988
            domains = []
            mode = "app"
        }

        running = isServiceRunning()
    }

    private nonisolated static func readConfig() -> ConfigJSON? {
        let path = (NSHomeDirectory() as NSString)
            .appendingPathComponent(".spoofdpi-tr/config.json")
        guard let data = try? Data(contentsOf: URL(fileURLWithPath: path)) else { return nil }
        return try? JSONDecoder().decode(ConfigJSON.self, from: data)
    }

    // Same as RunMode in Go: only the exact string "always" means always.
    private nonisolated static func runMode(_ cfg: ConfigJSON) -> String {
        cfg.mode == "always" ? "always" : "app"
    }

    // CLI calls block until the helper finishes (start can take seconds); run them
    // off the main actor so the panel stays responsive.
    @discardableResult
    private func offMain<T: Sendable>(_ work: @escaping @Sendable () -> T) async -> T {
        await Task.detached(operation: work).value
    }

    private func watchFailedMessage() -> String {
        lang == .tr
            ? "Çökme bekçisi başlatılamadı. Şunu deneyin: spoofdpi-tr upgrade-helper"
            : "Crash watchdog could not start. Try: spoofdpi-tr upgrade-helper"
    }

    // MARK: - Service status

    private static let helperPath = "/usr/local/libexec/spoofdpi-tr-helper"
    private static let protectionOnLine = "Koruma : acik"

    private func isServiceRunning() -> Bool {
        // The CLI decides; the app only reads its verdict line.
        guard installed else { return false }
        return CLI.status().out.contains(Self.protectionOnLine)
    }

    // MARK: - Actions

    func toggle() {
        busy = true
        Task {
            let wasRunning = running
            if running {
                let r = await offMain { CLI.off() }
                lastMessage = r.out.trimmingCharacters(in: .whitespacesAndNewlines)
            } else {
                let r = await offMain { CLI.on() }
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

    // Launch hook (applicationDidFinishLaunching, after the first refresh). In app mode,
    // protection is restored if the saved intent (config.json "wanted") is on, and stays
    // off otherwise. With no saved intent (upgrade from an older version) it is derived
    // from the current state. Runs detached so sudo processes do not delay launch.
    func applyLaunchPolicy() {
        guard installed, mode == "app" else { return }
        let pid = ProcessInfo.processInfo.processIdentifier
        let wanted = Self.readConfig()?.wanted ?? running
        let wasRunning = running
        // Keep the toggle and restart actions from racing the launch on/watch calls.
        busy = true
        Task.detached { [weak self] in
            // Start the watcher first (it kills any older one) so protection is always supervised.
            let w = CLI.watch(pid)
            let on = (wanted && !wasRunning) ? CLI.on() : nil
            await MainActor.run {
                guard let self else { return }
                if !w.ok { self.lastMessage = self.watchFailedMessage() }
                if let on, !on.ok {
                    self.lastMessage = on.out.trimmingCharacters(in: .whitespacesAndNewlines)
                }
                self.refresh()
                self.busy = false
            }
        }
    }

    // Quit hook (applicationWillTerminate; also fires on logout and shutdown). In app mode
    // it turns protection off synchronously and stops the watcher, leaving the saved
    // intent untouched (--keep-intent). It reads the mode from config.json instead of
    // calling refresh(): the status query needs sudo and would delay logout/shutdown.
    // The mode may have been changed from a terminal.
    func stopForQuit() {
        guard installed, let cfg = Self.readConfig(), Self.runMode(cfg) == "app" else { return }
        CLI.off(keepIntent: true)
        CLI.unwatch()
    }

    func setMode(_ m: String) {
        guard m != mode else { return }
        busy = true
        Task {
            let r = await offMain { CLI.mode(m) }
            if !r.ok {
                lastMessage = r.out.trimmingCharacters(in: .whitespacesAndNewlines)
            } else if m == "app" {
                let pid = ProcessInfo.processInfo.processIdentifier
                if !(await offMain { CLI.watch(pid) }).ok {
                    lastMessage = watchFailedMessage()
                }
            } else {
                await offMain { CLI.unwatch() }
            }
            refresh()
            busy = false
        }
    }

    // applyDomains splits the text into lines, saves and applies it through the CLI, then
    // hands the normalized list read back from config to onSaved. The caller syncs the
    // TextEditor text only after a save, so typing is never overwritten.
    func applyDomains(_ text: String, onSaved: (([String]) -> Void)? = nil) {
        busy = true
        Task {
            let lines = text
                .components(separatedBy: .newlines)
                .map { $0.trimmingCharacters(in: .whitespaces) }
                .filter { !$0.isEmpty }
            let r = await offMain { CLI.set(lines) }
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
            let r = await offMain { CLI.uninstall() }
            refresh()
            busy = false
            guard r.ok else {
                // Nothing was removed (e.g. the admin dialog was cancelled); stay open.
                lastMessage = r.out.trimmingCharacters(in: .whitespacesAndNewlines)
                return
            }
            // Do not leave a broken panel running after uninstall; quit.
            NSApplication.shared.terminate(nil)
        }
    }

    // setPort changes the port; if the service is running, the CLI's refreshIfRunning
    // restarts the helper on the new port (plist and anchor are updated together).
    // Async, so the busy indicator does not freeze the UI.
    func setPort(_ p: Int, onDone: (() -> Void)? = nil) {
        busy = true
        Task {
            let r = await offMain { CLI.setPort(p) }
            lastMessage = r.out.trimmingCharacters(in: .whitespacesAndNewlines)
            if lastMessage.isEmpty {
                lastMessage = lang == .tr ? "Port \(p) olarak ayarlandı." : "Port set to \(p)."
            }
            refresh()
            busy = false
            onDone?()
        }
    }

    // MARK: - Connection test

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
