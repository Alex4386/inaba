import SwiftUI

/// The app's own window: how the host is doing on the left, what it says on the right, and its
/// controls in the toolbar. Settings stay under ⌘,.
struct DashboardView: View {
    static let windowID = "dashboard"

    @Environment(Host.self) private var host
    @Environment(Access.self) private var access
    @Environment(Tools.self) private var tools
    @Environment(\.openWindow) private var openWindow

    var body: some View {
        HSplitView {
            overview.frame(minWidth: 320, idealWidth: 360, maxWidth: 440)
            LogView().frame(minWidth: 360, maxWidth: .infinity, maxHeight: .infinity)
        }
        .frame(minWidth: 760, minHeight: 460)
        .navigationTitle("inaba")
        .toolbar { controls }
        // A window to switch to: in the Dock and ⌘-Tab while it is open, the menu bar alone once it closes.
        .onAppear {
            NSApp.setActivationPolicy(.regular)
            NSApp.activate()
        }
        .onDisappear { NSApp.setActivationPolicy(.accessory) }
        .task { await tools.watch() }
    }

    private var overview: some View {
        let st = host.status
        return ScrollView {
            VStack(spacing: 12) {
                VStack(spacing: 10) {
                    Badge(host: st, size: 64)
                    VStack(spacing: 2) {
                        Text(st.title).font(.title2.weight(.semibold))
                        if !st.detail.isEmpty { Text(st.detail).font(.callout).foregroundStyle(.secondary) }
                    }
                    if !st.failure.isEmpty {
                        Label(st.failure, systemImage: "exclamationmark.triangle.fill")
                            .font(.caption).foregroundStyle(.red).textSelection(.enabled)
                            .multilineTextAlignment(.center).fixedSize(horizontal: false, vertical: true)
                    }
                    if st.signedOut {
                        Button { show(Setup.windowID) } label: { Text("Sign in…").frame(width: 160) }
                            .prominentGlassButton().controlSize(.large)
                    }
                }
                .frame(maxWidth: .infinity)
                .padding(.vertical, 20)
                .glass(in: .rect(cornerRadius: 20))

                glassGroup {
                    LazyVGrid(columns: [GridItem(.flexible(), spacing: 10), GridItem(.flexible(), spacing: 10)], spacing: 10) {
                        tile("Screen", access.capture ? "Shared" : "Not allowed", "rectangle.inset.filled.on.rectangle", access.capture)
                        tile("Control", access.input ? "Allowed" : "Not allowed", "cursorarrow.rays", access.input)
                        tile("Files", access.disk ? "Full Disk Access" : "Optional", "internaldrive.fill", access.disk, optional: true)
                        tile("Tools", tools.missing ? "Some missing" : "Ready", "shippingbox.fill", !tools.missing, optional: true)
                    }
                }
            }
            .padding(14)
        }
    }

    /// One thing the host relies on; one not set up opens Settings, where it is.
    private func tile(_ title: String, _ detail: String, _ symbol: String, _ on: Bool, optional: Bool = false) -> some View {
        SettingsLink {
            HStack(spacing: 10) {
                Badge(symbol: symbol, on: on, tint: .blue, size: 32)
                VStack(alignment: .leading, spacing: 1) {
                    Text(title).font(.callout.weight(.semibold))
                    Text(detail).font(.caption).foregroundStyle(on || optional ? Color.secondary : Color.orange)
                }
                Spacer(minLength: 0)
            }
            .padding(10)
            .contentShape(.rect)
            .glass(in: .rect(cornerRadius: 14))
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
            Button("Restart", systemImage: "arrow.clockwise") { host.relaunch() }
                .help("Reopen inaba")
        }
        ToolbarItemGroup {
            Button("Open inaba", systemImage: "safari") { host.openWebUI() }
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
