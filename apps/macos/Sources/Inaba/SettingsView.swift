import ServiceManagement
import SwiftUI

/// ⌘, : macOS's own settings window, a tab per part. How the host is doing is the dashboard's.
struct SettingsView: View {
    var body: some View {
        TabView {
            Tab("General", systemImage: "gearshape") { GeneralSettings() }
            Tab("Desktop", systemImage: "display") { DesktopSettings() }
            Tab("Tools", systemImage: "shippingbox") { ToolsSettings() }
        }
        .frame(width: 520)
        .frame(minHeight: 360)
    }
}

struct ToolsSettings: View {
    @Environment(Tools.self) private var tools

    var body: some View {
        Form {
            Section {
                ForEach(tools.items) { ToolRow(item: $0) }
            } footer: {
                Text("What agents and the browser run on. inaba installs what is missing into its own folder; what this Mac has already is used as it is.")
                    .font(.caption).foregroundStyle(.secondary)
            }
            if tools.needsRestart {
                Section {
                    LabeledContent("Restart the host to use what was installed") {
                        Button("Restart") { tools.restartHost() }
                    }
                }
            }
        }
        .formStyle(.grouped)
        .task { await tools.watch() }
    }
}

struct GeneralSettings: View {
    @Environment(Host.self) private var host
    @Environment(\.openWindow) private var openWindow
    @State private var atLogin = SMAppService.mainApp.status == .enabled

    var body: some View {
        let st = host.status
        Form {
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
                row("Full Disk Access (optional)", "internaldrive.fill", "Lets agents read folders macOS guards, such as Desktop, Documents and Mail.", access.disk, access.askDisk)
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
