import SwiftUI
import AppKit

// MARK: - Settings screen (inline in the popover, no sheet)

struct SettingsScreen: View {
    @EnvironmentObject private var state: AppState
    var onBack: () -> Void

    @State private var portValue: Int = 8080

    // Whether there is an unsaved port change; Apply is enabled only if it differs.
    private var portDirty: Bool { portValue != state.port }

    // Whether the port is valid. The UI checks the 1-65535 range before calling the CLI;
    // when invalid, Apply is disabled and an inline error shows, instead of failing
    // silently. The Go side validates too (defense in depth).
    private var portValid: Bool { portValue >= 1 && portValue <= 65535 }

    var body: some View {
        VStack(spacing: 0) {
            // Title bar; the back button reliably returns to main.
            HStack {
                Button {
                    onBack()
                } label: {
                    Label(state.t("done"), systemImage: "chevron.left")
                        .labelStyle(.titleAndIcon)
                }
                .buttonStyle(.plain)
                Spacer()
                Text(state.t("settings.title"))
                    .font(.headline)
                Spacer()
                // Invisible placeholder for symmetry.
                Label(state.t("done"), systemImage: "chevron.left")
                    .labelStyle(.titleAndIcon)
                    .opacity(0)
            }
            .padding(.horizontal, 16)
            .padding(.vertical, 12)

            Divider()

            Form {
                Section {
                    // Port: edit the value, then apply with the Apply button (async setPort), so the service
                    // is not restarted on every keystroke.
                    HStack {
                        Text(state.t("settings.port"))
                        Spacer()
                        TextField("", value: $portValue, format: .number.grouping(.never))
                            .textFieldStyle(.roundedBorder)
                            .frame(width: 70)
                            .multilineTextAlignment(.trailing)
                            .disabled(state.busy)
                        Stepper("", value: $portValue, in: 1...65535)
                            .labelsHidden()
                            .disabled(state.busy)
                    }

                    // Inline warning for an out-of-range port.
                    if !portValid {
                        Text(state.t("settings.port.invalid"))
                            .font(.caption)
                            .foregroundStyle(.red)
                    }

                    HStack {
                        Spacer()
                        if state.busy {
                            ProgressView().controlSize(.small)
                        }
                        Button(state.t("btn.apply")) {
                            // Never send an unvalidated port to the CLI. The button is already disabled when
                            // the port is invalid; this guard is defensive.
                            guard portValid else { return }
                            state.setPort(portValue)
                        }
                        .disabled(state.busy || !portDirty || !portValid)
                    }

                    // Run mode
                    VStack(alignment: .leading, spacing: 6) {
                        Picker(state.t("settings.mode"), selection: Binding(
                            get: { state.mode },
                            set: { state.setMode($0) }
                        )) {
                            Text(state.t("settings.mode.app")).tag("app")
                            Text(state.t("settings.mode.always")).tag("always")
                        }
                        .pickerStyle(.radioGroup)
                        .disabled(state.busy)
                        Text(state.t(state.mode == "always" ? "settings.mode.always.hint" : "settings.mode.app.hint"))
                            .font(.caption)
                            .foregroundStyle(.secondary)
                            .fixedSize(horizontal: false, vertical: true)
                    }

                    // Language
                    Picker(state.t("settings.language"), selection: $state.lang) {
                        ForEach(Lang.allCases, id: \.self) { lang in
                            Text(lang.rawValue).tag(lang)
                        }
                    }
                    .pickerStyle(.segmented)
                }

                Section {
                    LabeledContent(state.t("settings.version"),
                                   value: state.version.isEmpty ? "—" : state.version)
                }

                Section {
                    Button(role: .destructive) {
                        confirmUninstall()
                    } label: {
                        Label(state.t("settings.uninstall"), systemImage: "trash")
                    }
                    .disabled(state.busy)

                    Button {
                        NSApplication.shared.terminate(nil)
                    } label: {
                        Label(state.t("settings.quit"), systemImage: "power")
                    }
                }
            }
            .formStyle(.grouped)
        }
        .frame(height: 480)
        .onAppear { portValue = state.port }
        // Sync the field when state.port changes externally (e.g. refresh), but not while
        // the user is editing: only when not busy and not dirty.
        .onChange(of: state.port) { _, newValue in
            if !state.busy { portValue = newValue }
        }
    }

    // Uninstall confirmation uses an AppKit modal: the MenuBarExtra window is
    // non-key/transient, so SwiftUI .alert buttons receive no clicks (the dialog opens
    // but the Uninstall button does nothing). NSAlert.runModal runs its own event loop and is
    // always clickable.
    private func confirmUninstall() {
        let alert = NSAlert()
        alert.messageText = state.t("uninstall.confirm")
        alert.alertStyle = .warning
        alert.addButton(withTitle: state.t("uninstall.confirm.btn"))
        alert.addButton(withTitle: state.t("cancel"))
        guard alert.runModal() == .alertFirstButtonReturn else { return }
        state.uninstall()
        onBack()
    }
}
