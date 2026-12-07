import SwiftUI
import AppKit

// MARK: - Menu bar panel (native macOS / Control Center style)

// Screens inside the popover: navigation happens in a single window, not in sheets.
enum PanelScreen {
    case main
    case settings
    case test
}

struct MenuBarPanel: View {
    @EnvironmentObject private var state: AppState
    @State private var domainsText: String = ""
    // Active screen. Sheets are not used; the back button returns to main.
    @State private var screen: PanelScreen = .main
    // Whether the TextEditor is focused. domainsText syncs with state.domains only while
    // the editor is NOT focused, so typing is never overwritten while external or
    // post-save changes still show up.
    @FocusState private var domainsFocused: Bool
    // The DOMAINS section is collapsible and starts collapsed to keep the panel compact.
    @State private var domainsExpanded = false

    // Discord quick profile: one root domain per line.
    private let discordDomains = [
        "discord.com",
        "discord.gg",
        "discordapp.com",
    ]

    var body: some View {
        Group {
            switch screen {
            case .main:
                mainScreen
            case .settings:
                SettingsScreen(onBack: { screen = .main })
                    .environmentObject(state)
            case .test:
                ConnectionTestScreen(onBack: { screen = .main })
                    .environmentObject(state)
            }
        }
        .frame(width: 332)
        // Report the full ideal height so the hosting popover sizes to the
        // content (NSHostingController.sizingOptions = .preferredContentSize).
        .fixedSize(horizontal: false, vertical: true)
        // Refresh the status every time the window opens: the service may have changed
        // outside the app (terminal, reboot). refresh() takes about 60ms, unnoticeable here.
        .onAppear {
            state.refresh()
            syncDomainsTextIfUnfocused()
        }
        // Sync the text when state.domains changes externally or after a save, but only
        // while the editor is not focused (never overwrite typing).
        .onChange(of: state.domains) { _, _ in syncDomainsTextIfUnfocused() }
    }

    // MARK: - Main screen

    private var mainScreen: some View {
        VStack(alignment: .leading, spacing: 16) {
            header

            if state.cliInstalled {
                heroSection
                domainsSection
            } else {
                installCard
            }

            Divider()
            footer
        }
        .padding(16)
    }

    // Syncs domainsText with state.domains, only while the editor is not focused, so
    // typing is never overwritten while external or post-save changes still show up.
    private func syncDomainsTextIfUnfocused() {
        guard !domainsFocused else { return }
        let joined = state.domains.joined(separator: "\n")
        if domainsText != joined {
            domainsText = joined
        }
    }

    // MARK: - Header

    private var header: some View {
        HStack(spacing: 7) {
            Image(systemName: "shield.fill")
                .font(.system(size: 13))
                .foregroundStyle(.green)
            Text(state.t("app.title"))
                .font(.headline)
            Spacer()
        }
    }

    // MARK: - Hero: protection status card and action feedback

    private var heroSection: some View {
        VStack(alignment: .leading, spacing: 8) {
            protectionCard
            if !state.lastMessage.isEmpty {
                feedbackRow
            }
        }
    }

    private var protectionCard: some View {
        HStack(alignment: .center, spacing: 12) {
            Image(systemName: state.running ? "checkmark.shield.fill" : "shield.slash")
                .font(.system(size: 28))
                .foregroundStyle(state.running ? AnyShapeStyle(.green) : AnyShapeStyle(.secondary))
                .symbolRenderingMode(.hierarchical)

            VStack(alignment: .leading, spacing: 2) {
                Text(state.running ? state.t("status.protected.title") : state.t("status.off.title"))
                    .font(.headline)
                Text(subtitle)
                    .font(.caption)
                    .foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
            }

            Spacer(minLength: 8)

            if state.busy {
                ProgressView().controlSize(.small)
            } else {
                Toggle("", isOn: Binding(
                    get: { state.running },
                    set: { _ in state.toggle() }
                ))
                .labelsHidden()
                .toggleStyle(.switch)
                .tint(.green)
            }
        }
        .padding(14)
        .background(heroBackground)
        .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
        .animation(.easeInOut(duration: 0.2), value: state.running)
    }

    private var subtitle: String {
        if state.running {
            // "<count> sites protected · port <port>"
            return "\(state.domains.count) \(state.t("status.protected.sub")) · \(state.t("row.port").lowercased()) \(state.port)"
        } else {
            return state.t("status.off.sub")
        }
    }

    @ViewBuilder
    private var heroBackground: some View {
        if state.running {
            Color.green.opacity(0.12)
        } else {
            Color(nsColor: .quaternaryLabelColor).opacity(0.6)
        }
    }

    private var feedbackRow: some View {
        HStack(spacing: 6) {
            Image(systemName: "checkmark.circle.fill")
                .font(.caption)
                .foregroundStyle(.green)
            Text(state.lastMessage)
                .font(.caption)
                .foregroundStyle(.secondary)
                .lineLimit(2)
        }
        .padding(.horizontal, 2)
    }

    // MARK: - Not installed warning card

    private var installCommand = "curl -fsSL https://raw.githubusercontent.com/anilsoylu/SpoofDPI-Turkiye/master/install.sh | bash"

    private var installCard: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack(alignment: .center, spacing: 12) {
                Image(systemName: "exclamationmark.triangle.fill")
                    .font(.system(size: 26))
                    .foregroundStyle(.orange)
                    .symbolRenderingMode(.hierarchical)
                VStack(alignment: .leading, spacing: 2) {
                    Text(state.t("install.incomplete"))
                        .font(.headline)
                    Text(state.t("install.run"))
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
                Spacer(minLength: 0)
            }

            HStack(spacing: 8) {
                Text(installCommand)
                    .font(.caption.monospaced())
                    .textSelection(.enabled)
                    .lineLimit(3)
                    .frame(maxWidth: .infinity, alignment: .leading)
                Button {
                    let pb = NSPasteboard.general
                    pb.clearContents()
                    pb.setString(installCommand, forType: .string)
                } label: {
                    Image(systemName: "doc.on.doc")
                }
                .buttonStyle(.borderless)
                .help("Kopyala")
            }
            .padding(10)
            .background(.quaternary, in: RoundedRectangle(cornerRadius: 8, style: .continuous))
        }
        .padding(14)
        .background(Color.orange.opacity(0.10))
        .clipShape(RoundedRectangle(cornerRadius: 12, style: .continuous))
    }

    // MARK: - Domains

    private var domainsSection: some View {
        VStack(alignment: .leading, spacing: 8) {
            // Collapsible header row; the whole row is clickable.
            Button {
                domainsExpanded.toggle()
            } label: {
                HStack {
                    Text(state.t("section.domains"))
                        .font(.caption)
                        .fontWeight(.semibold)
                        .foregroundStyle(.secondary)
                    Text("\(state.domains.count)")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                        .monospacedDigit()
                    Spacer()
                    Image(systemName: domainsExpanded ? "chevron.down" : "chevron.right")
                        .font(.caption)
                        .foregroundStyle(.secondary)
                }
            }
            .buttonStyle(.plain)
            .contentShape(Rectangle())

            if domainsExpanded {
                Text(state.t("domains.hint"))
                    .font(.caption)
                    .foregroundStyle(.secondary)

                TextEditor(text: $domainsText)
                    .font(.body.monospaced())
                    .frame(height: 110)
                    .scrollContentBackground(.hidden)
                    .padding(6)
                    .background(.quaternary, in: RoundedRectangle(cornerRadius: 8))
                    .focused($domainsFocused)

                HStack(spacing: 8) {
                    Button {
                        domainsText = discordDomains.joined(separator: "\n")
                    } label: {
                        Label(state.t("btn.discordprofile"), systemImage: "bolt.fill")
                            .font(.callout)
                    }
                    .buttonStyle(.bordered)
                    .controlSize(.small)
                    .disabled(state.busy)

                    Spacer()
                }

                Button {
                    // Save -> CLI set -> persist. When it finishes, re-sync the text with the
                    // normalized list, so a save really persists and the domains survive closing and
                    // reopening the panel.
                    state.applyDomains(domainsText) { normalized in
                        domainsText = normalized.joined(separator: "\n")
                    }
                } label: {
                    Text(state.t("btn.saveapply"))
                        .frame(maxWidth: .infinity)
                }
                .buttonStyle(.borderedProminent)
                .tint(.green)
                .disabled(state.busy)
            }
        }
    }

    // MARK: - Footer

    private var footer: some View {
        HStack {
            Button {
                screen = .test
            } label: {
                Label(state.t("footer.test"), systemImage: "clock.arrow.circlepath")
            }
            Spacer()
            Button {
                screen = .settings
            } label: {
                Label(state.t("footer.settings"), systemImage: "gearshape")
            }
        }
        .buttonStyle(.plain)
        .font(.subheadline)
        .foregroundStyle(.primary)
    }
}
