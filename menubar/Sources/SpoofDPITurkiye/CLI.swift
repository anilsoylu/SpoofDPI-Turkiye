import Foundation

/// Layer that locates the spoofdpi-tr binary and runs it with Process.
enum CLI {

    /// Looks for the spoofdpi-tr binary in known locations and returns its full path.
    static func findBinary() -> String? {
        // 0. CLI embedded in the app bundle (self-contained install); checked first.
        if let res = Bundle.main.resourceURL?.appendingPathComponent("spoofdpi-tr"),
           FileManager.default.isExecutableFile(atPath: res.path) {
            return res.path
        }
        // 1. Search PATH.
        if let pathEnv = ProcessInfo.processInfo.environment["PATH"] {
            for dir in pathEnv.split(separator: ":") {
                let candidate = "\(dir)/spoofdpi-tr"
                if FileManager.default.isExecutableFile(atPath: candidate) {
                    return candidate
                }
            }
        }
        // 2. Fixed locations.
        let fixed = [
            "/usr/local/bin/spoofdpi-tr",
            "/opt/homebrew/bin/spoofdpi-tr",
            (NSHomeDirectory() as NSString).appendingPathComponent(".local/bin/spoofdpi-tr")
        ]
        for path in fixed {
            if FileManager.default.isExecutableFile(atPath: path) {
                return path
            }
        }
        return nil
    }

    /// Runs the binary with the given arguments and collects stdout and stderr.
    /// - Returns: (out: combined output, ok: true when the exit code is 0)
    @discardableResult
    static func run(_ args: [String]) -> (out: String, ok: Bool) {
        guard let bin = findBinary() else {
            return ("spoofdpi-tr bulunamadı", false)
        }
        let process = Process()
        process.executableURL = URL(fileURLWithPath: bin)
        process.arguments = args

        let pipe = Pipe()
        process.standardOutput = pipe
        process.standardError = pipe

        do {
            try process.run()
        } catch {
            return ("Process başlatılamadı: \(error.localizedDescription)", false)
        }
        let data = pipe.fileHandleForReading.readDataToEndOfFile()
        process.waitUntilExit()

        let out = String(data: data, encoding: .utf8) ?? ""
        let ok = process.terminationStatus == 0
        return (out, ok)
    }

    // MARK: - Helpers

    @discardableResult
    static func on() -> (out: String, ok: Bool) { run(["on"]) }

    @discardableResult
    static func off(keepIntent: Bool = false) -> (out: String, ok: Bool) {
        run(keepIntent ? ["off", "--keep-intent"] : ["off"])
    }

    @discardableResult
    static func setPort(_ p: Int) -> (out: String, ok: Bool) { run(["port", "\(p)"]) }

    /// Sets the run mode ("app" or "always").
    @discardableResult
    static func mode(_ m: String) -> (out: String, ok: Bool) { run(["mode", m]) }

    /// Starts the watcher: when this pid dies (crash or force quit), protection turns off.
    @discardableResult
    static func watch(_ pid: Int32) -> (out: String, ok: Bool) { run(["watch", "\(pid)"]) }

    /// Stops the watcher.
    @discardableResult
    static func unwatch() -> (out: String, ok: Bool) { run(["unwatch"]) }

    /// Returns the output of `spoofdpi-tr status`.
    @discardableResult
    static func status() -> (out: String, ok: Bool) { run(["status"]) }

    /// Replaces the whole domain list with the given one.
    @discardableResult
    static func set(_ domains: [String]) -> (out: String, ok: Bool) { run(["set"] + domains) }

    /// Removes all configuration (-y skips the confirmation prompt).
    @discardableResult
    static func uninstall() -> (out: String, ok: Bool) { run(["uninstall", "-y"]) }
}
