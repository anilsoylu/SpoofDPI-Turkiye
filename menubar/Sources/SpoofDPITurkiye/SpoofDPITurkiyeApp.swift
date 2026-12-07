import SwiftUI
import AppKit
import Combine

// MARK: - AppDelegate (menü çubuğu simgesi + popover)

// MenuBarExtra(.window) yerine NSStatusItem + NSPopover: MenuBarExtra penceresi
// içerik yüksekliği değişince ya içeriği kırpıyor ya da (küçülürken) alt
// kenarına sabitlenip menü çubuğundan kopuyordu. Popover SwiftUI'nin ideal
// boyutunu izler ve simgeye bağlı kalır.
@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate {
    private let state = AppState()
    private let popover = NSPopover()
    private var statusItem: NSStatusItem?
    private var iconUpdates: AnyCancellable?

    func applicationDidFinishLaunching(_ notification: Notification) {
        // Dock ikonu ve uygulama menüsünü gizle; sadece menü çubuğu simgesi
        NSApp.setActivationPolicy(.accessory)
        NSApp.mainMenu = editMenuBar()

        let host = NSHostingController(rootView: MenuBarPanel().environmentObject(state))
        host.sizingOptions = [.preferredContentSize]
        popover.contentViewController = host
        popover.behavior = .transient

        let item = NSStatusBar.system.statusItem(withLength: NSStatusItem.squareLength)
        item.button?.target = self
        item.button?.action = #selector(togglePopover)
        statusItem = item

        iconUpdates = state.$running.sink { [weak self] running in
            let image = NSImage(systemSymbolName: running ? "shield.fill" : "shield",
                                accessibilityDescription: "SpoofDPI Türkiye")
            image?.isTemplate = true
            self?.statusItem?.button?.image = image
        }

        state.applyLaunchPolicy()
    }

    // Çıkışta (Çıkış düğmesi, oturum kapatma, kapanış) app modunda korumayı
    // senkron kapatır; süreç bitmeden CLI'ın dönmesi beklenir.
    func applicationWillTerminate(_ notification: Notification) {
        state.stopForQuit()
    }

    // Menüsüz uygulamada Cmd+C/V/X/A/Z kısayolları çalışmaz; görünmeyen bir
    // Edit menüsü bunları metin alanlarına (TextEditor, port alanı) iletir.
    private func editMenuBar() -> NSMenu {
        let edit = NSMenu(title: "Edit")
        edit.addItem(withTitle: "Undo", action: Selector(("undo:")), keyEquivalent: "z")
        edit.addItem(withTitle: "Redo", action: Selector(("redo:")), keyEquivalent: "Z")
        edit.addItem(.separator())
        edit.addItem(withTitle: "Cut", action: #selector(NSText.cut(_:)), keyEquivalent: "x")
        edit.addItem(withTitle: "Copy", action: #selector(NSText.copy(_:)), keyEquivalent: "c")
        edit.addItem(withTitle: "Paste", action: #selector(NSText.paste(_:)), keyEquivalent: "v")
        edit.addItem(withTitle: "Select All", action: #selector(NSText.selectAll(_:)), keyEquivalent: "a")
        let editItem = NSMenuItem()
        editItem.submenu = edit
        let bar = NSMenu()
        bar.addItem(editItem)
        return bar
    }

    @objc private func togglePopover() {
        guard let button = statusItem?.button else { return }
        if popover.isShown {
            popover.performClose(nil)
        } else {
            // TextEditor klavye odağı alabilsin diye uygulamayı öne al.
            NSApp.activate(ignoringOtherApps: true)
            popover.show(relativeTo: button.bounds, of: button, preferredEdge: .minY)
        }
    }
}

// MARK: - Uygulama

// SwiftUI App/Scene yok: boş bir Settings sahnesi bile açılışta pencere
// gösteriyordu. Arayüzün tamamı popover'da; AppKit döngüsü yeterli.
@main
@MainActor
enum SpoofDPITurkiyeMain {
    // NSApplication.delegate zayıf referanstır; delegate burada yaşar.
    private static let delegate = AppDelegate()

    static func main() {
        let app = NSApplication.shared
        app.delegate = delegate
        app.run()
    }
}
