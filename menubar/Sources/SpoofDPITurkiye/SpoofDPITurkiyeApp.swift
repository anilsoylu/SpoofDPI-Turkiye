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
enum SpoofDPITurkiyeMain {
    @MainActor
    static func main() {
        let app = NSApplication.shared
        let delegate = AppDelegate()
        app.delegate = delegate
        app.run()
    }
}
