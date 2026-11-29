import ServiceManagement
import SwiftUI

/// ⌘, : the standard settings window, a tab each for the host, the desktop and the log.
struct SettingsView: View {
    var body: some View {
        TabView {
            Tab("General", systemImage: "gearshape") { GeneralSettings() }
            Tab("Desktop", systemImage: "display") { DesktopSettings() }
            Tab("Tools", systemImage: "shippingbox") {
                ScrollView {
                    VStack(alignment: .leading, spacing: 12) {
                        Text("What agents and the browser run on. inaba installs what is missing into its own folder; what this Mac has already is used as it is.")
                            .font(.callout).foregroundStyle(.secondary)
                        ToolsList()
                    }
                    .padding(20)
                }
            }
            Tab("Log", systemImage: "text.alignleft") { LogSettings() }
        }
        .frame(width: 540, height: 440)
    }
}

struct GeneralSettings: View {
    @Environment(Host.self) private var host
    @Environment(\.openWindow) private var openWindow
    @State private var atLogin = SMAppService.mainApp.status == .enabled

    var body: some View {
        let st = host.status
        Form {
            Section {
                HStack(spacing: 12) {
                    Badge(symbol: st.connected ? "hare.fill" : "hare", on: st.state == .running, tint: st.tint, size: 40)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(st.title).font(.headline)
                        if !st.detail.isEmpty { Text(st.detail).font(.callout).foregroundStyle(.secondary) }
                    }
                    Spacer()
                    Toggle("Host", isOn: Binding(get: { host.running }, set: { $0 ? host.start() : host.stop() }))
                        .toggleStyle(.switch).labelsHidden().disabled(st.signedOut)
                }
                if st.state == .failed, !st.signedOut, !st.error.isEmpty {
                    Label(st.error, systemImage: "exclamationmark.triangle.fill")
                        .foregroundStyle(.red).textSelection(.enabled).fixedSize(horizontal: false, vertical: true)
                }
            }
            Section("Server") {
                LabeledContent("Server", value: st.server.isEmpty ? "Not signed in" : st.server)
                if !st.hostName.isEmpty { LabeledContent("This Mac", value: st.hostName) }
                Button(st.signedOut ? "Sign in…" : "Sign in again…") {
                    Setup.done = false
                    openWindow(id: Setup.windowID)
                }
            }
            Section {
                Toggle("Open at login", isOn: $atLogin).onChange(of: atLogin) {
                    do { if atLogin { try SMAppService.mainApp.register() } else { try SMAppService.mainApp.unregister() } }
                    catch { host.lastError = error.localizedDescription; atLogin = SMAppService.mainApp.status == .enabled }
                }
            }
            Section("About") {
                LabeledContent("Version", value: st.version)
                LabeledContent("Data") {
                    Button(host.dataDir.path) { NSWorkspace.shared.activateFileViewerSelecting([host.dataDir]) }
                        .buttonStyle(.link).lineLimit(1).truncationMode(.middle)
                }
            }
        }
        .formStyle(.grouped)
    }
}

struct DesktopSettings: View {
    @Environment(Access.self) private var access

    var body: some View {
        Form {
            Section {
                row("Screen Recording", "rectangle.inset.filled.on.rectangle", "Shows this Mac's screen in the web UI.", access.capture, access.askCapture)
                row("Accessibility", "cursorarrow.rays", "Clicks and types on this Mac from the web UI.", access.input, access.askInput)
            } footer: {
                Text("Allowed in System Settings but still off here? That entry is for an older build: remove inaba there with − and allow it again.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            if !access.capture {
                Section {
                    Button("Reopen inaba") { Host.shared.relaunch() }
                } footer: {
                    Text("macOS applies Screen Recording once inaba starts again.").font(.caption).foregroundStyle(.secondary)
                }
            }
        }
        .formStyle(.grouped)
    }

    private func row(_ title: String, _ symbol: String, _ detail: String, _ on: Bool, _ ask: @escaping () -> Void) -> some View {
        HStack(spacing: 12) {
            Badge(symbol: symbol, on: on, tint: .blue, size: 32)
            VStack(alignment: .leading, spacing: 1) {
                Text(title)
                Text(detail).font(.caption).foregroundStyle(.secondary)
            }
            Spacer()
            if on {
                Image(systemName: "checkmark.circle.fill").foregroundStyle(.green).font(.title3).help("Allowed")
            } else {
                Button("Allow…", action: ask)
            }
        }
    }
}

struct LogSettings: View {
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
