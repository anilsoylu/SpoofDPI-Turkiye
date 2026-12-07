import SwiftUI
import AppKit
import Combine

// MARK: - AppDelegate (menu bar icon and popover)

// NSStatusItem + NSPopover instead of MenuBarExtra(.window): the MenuBarExtra window
// either clipped the content when its height changed or, when shrinking, stuck to
// its bottom edge and detached from the menu bar. The popover follows SwiftUI's
// ideal size and stays attached to the icon.
@MainActor
final class AppDelegate: NSObject, NSApplicationDelegate {
    private let state = AppState()
    private let popover = NSPopover()
    private var statusItem: NSStatusItem?
    private var iconUpdates: AnyCancellable?

    func applicationDidFinishLaunching(_ notification: Notification) {
        // Hide the Dock icon and app menu; only the menu bar icon remains.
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

    // On quit (Quit button, logout, shutdown) in app mode, protection is turned off
    // synchronously; the process waits for the CLI to return.
    func applicationWillTerminate(_ notification: Notification) {
        state.stopForQuit()
    }

    // Cmd+C/V/X/A/Z do not work in an app without a menu; an invisible Edit menu
    // forwards them to text fields (TextEditor, port field).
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
            // Activate the app so the TextEditor can take keyboard focus.
            NSApp.activate(ignoringOtherApps: true)
            popover.show(relativeTo: button.bounds, of: button, preferredEdge: .minY)
        }
    }
}

// MARK: - Application

// No SwiftUI App/Scene: even an empty Settings scene opened a window at launch.
// The whole UI lives in the popover, so the AppKit run loop is enough.
@main
@MainActor
enum SpoofDPITurkiyeMain {
    // NSApplication.delegate is a weak reference; the delegate lives here.
    private static let delegate = AppDelegate()

    static func main() {
        let app = NSApplication.shared
        app.delegate = delegate
        app.run()
    }
}
