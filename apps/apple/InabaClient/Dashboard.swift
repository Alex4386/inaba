import SwiftUI

/// The app's own window: how the host is doing on the left, what it says on the right, and its
/// controls in the toolbar. Settings stay under ⌘,.
struct DashboardView: View {
    static let windowID = "dashboard"

    @Environment(Host.self) private var host
    @Environment(Access.self) private var access
    @Environment(Tools.self) private var tools
    @Environment(\.openWindow) private var openWindow
    @Environment(\.openSettings) private var openSettings
    @AppStorage(SettingsTab.key) private var settingsTab = SettingsTab.account
    @AppStorage(SettingsTab.moduleKey) private var settingsModule = ""

    var body: some View {
        HSplitView {
            overview.frame(minWidth: 320, idealWidth: 360, maxWidth: 440)
            LogView().frame(minWidth: 360, maxWidth: .infinity, maxHeight: .infinity)
        }
        .frame(minWidth: 760, minHeight: 460)
        .navigationTitle("Inaba")
        .toolbar { controls }
        // A window to switch to: in the Dock and ⌘-Tab while it is open, the menu bar alone once it closes.
        .onAppear {
            NSApp.setActivationPolicy(.regular)
            NSApp.activate()
        }
        .onDisappear { leaveDock() }
        .task { await tools.watch() }
        .task { await host.loadModules() }
    }

    private var overview: some View {
        let st = host.status
        return ScrollView {
            VStack(spacing: 18) {
                VStack(spacing: 12) {
                    Badge(host: st, size: 64)
                    VStack(spacing: 3) {
                        Text(st.title).font(.system(size: 22, weight: .semibold))
                        if !st.detail.isEmpty { Text(st.detail).font(.callout).foregroundStyle(.secondary).multilineTextAlignment(.center) }
                    }
                    if !host.problem.isEmpty {
                        Label(host.problem, systemImage: "exclamationmark.triangle.fill")
                            .font(.caption).foregroundStyle(.red).textSelection(.enabled)
                            .multilineTextAlignment(.center).fixedSize(horizontal: false, vertical: true)
                    }
                    if st.signedOut {
                        Button {
                            host.askSignIn()
                            show(Setup.windowID)
                        } label: { Text(host.signInTitle).frame(minWidth: 120) }
                            .buttonStyle(.borderedProminent).controlSize(.large)
                            .disabled(st.attached)
                        if st.attached { SignInElsewhere().multilineTextAlignment(.center) }
                    }
                }
                .frame(maxWidth: .infinity)
                .padding(.top, 12)

                VStack(alignment: .leading, spacing: 6) {
                    Text("This Mac").font(.subheadline.weight(.semibold)).foregroundStyle(.secondary).padding(.leading, 4)
                    Panel {
                        // The desktop's two permissions matter only while its module is on.
                        if host.desktopWanted {
                            row("Screen & System Audio Recording", "rectangle.inset.filled.on.rectangle", access.capture, on: "Shared", off: "Not allowed", tab: .modules, module: "desktop")
                            PanelDivider()
                            row(LocalizedStringKey(Access.inputPane), "cursorarrow.rays", access.input, on: "Allowed", off: "Not allowed", tab: .modules, module: "desktop")
                            PanelDivider()
                        }
                        row("Full Disk Access", "internaldrive", access.disk, on: "Allowed", off: "Optional", optional: true, tab: .general)
                        PanelDivider()
                        row("Tools", "shippingbox", !tools.missing, on: "Ready", off: "Some missing", optional: true, tab: .general)
                    }
                }
            }
            .padding(20)
        }
        .background(Color(nsColor: .windowBackgroundColor))
    }

    /// One thing the host relies on; each opens Settings on the tab where it is set.
    private func row(_ title: LocalizedStringKey, _ symbol: String, _ ok: Bool, on: LocalizedStringKey, off: LocalizedStringKey, optional: Bool = false, tab: SettingsTab, module: String? = nil) -> some View {
        Button {
            settingsTab = tab
            if let module { settingsModule = module }
            openSettings()
        } label: {
            PanelRow(symbol: symbol, title: title, subtitle: nil, tint: ok ? .green : .secondary) {
                HStack(spacing: 6) {
                    Text(ok ? on : off).font(.callout).foregroundStyle(ok || optional ? Color.secondary : Color.orange)
                    Image(systemName: "chevron.right").font(.caption.weight(.semibold)).foregroundStyle(.tertiary)
                }
            }
            .contentShape(.rect)
        }
        .buttonStyle(.plain)
    }

    @ToolbarContentBuilder private var controls: some ToolbarContent {
        ToolbarItemGroup {
            Button(host.running ? "Stop" : "Start", systemImage: host.running ? "stop.fill" : "play.fill") {
                host.running ? host.stop() : host.start()
            }
            .disabled(host.status.signedOut)
            .help(host.running ? "Stop the host" : "Start the host")
            RestartButton(title: "Restart", systemImage: "arrow.clockwise")
                .help("Reopen Inaba")
        }
        ToolbarItemGroup {
            Button("Open Inaba", systemImage: "safari") { host.openWebUI() }
                .disabled(host.status.signedOut)
                .help("Open the web UI")
            SettingsLink { Label("Settings", systemImage: "gearshape") }
                .help("Settings (⌘,)")
        }
    }

    private func show(_ id: String) {
        openWindow(id: id)
        NSApp.activate()
    }
}

/// The menu bar alone once the last of the app's windows closes; one still open (the setup, the
/// dashboard, Settings) keeps it in the Dock. Looked at once the closing window has gone.
@MainActor func leaveDock() {
    DispatchQueue.main.async {
        if !NSApp.windows.contains(where: { $0.isVisible && $0.canBecomeMain }) { NSApp.setActivationPolicy(.accessory) }
    }
}

/// Reopens inaba, which restarts the host it runs. That ends running turns, for everyone using the
/// host, so it asks first, as the web does.
struct RestartButton: View {
    @Environment(Host.self) private var host
    let title: LocalizedStringKey
    var systemImage = ""
    var restart: @MainActor () -> Void = { Host.shared.relaunch() }
    @State private var asking = false

    var body: some View {
        Button {
            // A host the CLI runs is not this app's to restart, and one that is off runs nothing, so neither asks.
            if host.status.state == .running, !host.status.attached { asking = true } else { restart() }
        } label: {
            if systemImage.isEmpty { Text(title) } else { Label(title, systemImage: systemImage) }
        }
        .confirmationDialog(host.status.hostName.isEmpty ? "Restart this Mac?" : "Restart \(host.status.hostName)?", isPresented: $asking) {
            Button("Restart", role: .destructive, action: restart)
            Button("Not now", role: .cancel) {}
        } message: {
            Text("Turns that are running on it will end, for everyone using it. It is back in a few seconds.")
        }
    }
}

/// The host's log, newest at the bottom.
struct LogView: View {
    @Environment(Host.self) private var host

    var body: some View {
        if host.logs.isEmpty {
            ContentUnavailableView("No log yet", systemImage: "text.alignleft", description: Text("The host's log shows here once it starts."))
        } else {
            ScrollViewReader { proxy in
                List(Array(host.logs.suffix(300).enumerated()), id: \.offset) { i, line in
                    HStack(alignment: .firstTextBaseline, spacing: 8) {
                        Circle().fill(color(line.level)).frame(width: 6, height: 6)
                        Text("\(line.message) \(line.attrs.map { "\($0.key)=\($0.value)" }.sorted().joined(separator: " "))")
                            .font(.caption.monospaced()).textSelection(.enabled)
                    }
                    .id(i)
                }
                .onAppear { proxy.scrollTo(min(host.logs.count, 300) - 1, anchor: .bottom) }
                .onChange(of: host.logs.count) { proxy.scrollTo(min(host.logs.count, 300) - 1, anchor: .bottom) }
            }
        }
    }

    private func color(_ level: String) -> Color {
        switch level {
        case "ERROR": return .red
        case "WARN": return .orange
        case "DEBUG": return .gray
        default: return .blue
        }
    }
}
