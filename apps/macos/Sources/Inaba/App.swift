import ApplicationServices
import ServiceManagement
import SwiftUI

@main
struct InabaApp: App {
    @StateObject private var host = Host.shared

    init() {
        // Signed in, the host starts with the app; signed out, it says so and waits.
        Task { @MainActor in Host.shared.start() }
    }

    var body: some Scene {
        MenuBarExtra {
            MenuContent().environmentObject(host)
        } label: {
            Image(systemName: host.status.connected ? "hare.fill" : "hare")
        }
        Window("inaba", id: "main") {
            MainWindow().environmentObject(host)
        }
        .windowResizability(.contentSize)
    }
}

private func stateText(_ st: Inaba_V1_EmbedStatus) -> String {
    switch st.state {
    case .running: return st.connected ? "Connected" : "Running, not connected"
    case .starting: return "Starting…"
    case .failed: return st.signedOut ? "Not signed in" : "Stopped: \(st.error)"
    case .restart: return "Restarting…"
    default: return "Stopped"
    }
}

struct MenuContent: View {
    @EnvironmentObject var host: Host
    @Environment(\.openWindow) private var openWindow

    var body: some View {
        Text(stateText(host.status))
        if !host.status.hostName.isEmpty { Text("\(host.status.hostName) · \(host.status.server)") }
        Divider()
        Button("Open web UI") { host.openWebUI() }.disabled(host.status.server.isEmpty && host.serverURL.isEmpty)
        Button("Open inaba…") {
            openWindow(id: "main")
            NSApp.activate()
        }
        Divider()
        if host.running { Button("Stop host") { host.stop() } } else { Button("Start host") { host.start() } }
        Button("Quit") {
            host.stop()
            DispatchQueue.main.asyncAfter(deadline: .now() + 1) { NSApp.terminate(nil) }
        }.keyboardShortcut("q")
    }
}

struct MainWindow: View {
    @EnvironmentObject var host: Host
    @State private var server = Host.shared.serverURL
    @State private var capture = CGPreflightScreenCaptureAccess()
    @State private var input = AXIsProcessTrusted()
    @State private var atLogin = SMAppService.mainApp.status == .enabled

    var body: some View {
        Form {
            Section("Host") {
                LabeledContent("Status", value: stateText(host.status))
                if !host.status.hostName.isEmpty { LabeledContent("Signed in as", value: "\(host.status.hostName) on \(host.status.server)") }
                LabeledContent("Version", value: host.status.version)
                HStack {
                    if host.running { Button("Stop") { host.stop() } } else { Button("Start") { host.start() } }
                    Button("Open web UI") { host.openWebUI() }
                }
                if !host.lastError.isEmpty { Text(host.lastError).foregroundStyle(.red) }
            }
            Section("Sign in") {
                TextField("Server", text: $server, prompt: Text("https://inaba.example.com"))
                    .onChange(of: server) { host.serverURL = server }
                if let login = host.login {
                    LabeledContent("Code", value: login.userCode).font(.title3.monospaced())
                    Text("Approve this machine in the page that opened, then it connects by itself.").foregroundStyle(.secondary)
                } else {
                    Button("Sign in") { host.signIn() }.disabled(server.isEmpty)
                }
            }
            Section("Desktop") {
                LabeledContent("Screen Recording", value: capture ? "Allowed" : "Not allowed")
                LabeledContent("Accessibility", value: input ? "Allowed" : "Not allowed")
                HStack {
                    Button("Ask for access") {
                        _ = CGRequestScreenCaptureAccess()
                        _ = AXIsProcessTrustedWithOptions([kAXTrustedCheckOptionPrompt.takeUnretainedValue() as String: true] as CFDictionary)
                    }
                    Button("Open Privacy settings") {
                        NSWorkspace.shared.open(URL(string: "x-apple.systempreferences:com.apple.preference.security?Privacy_ScreenCapture")!)
                    }
                    Button("Check again") { capture = CGPreflightScreenCaptureAccess(); input = AXIsProcessTrusted() }
                }
            }
            Section("App") {
                Toggle("Open at login", isOn: $atLogin).onChange(of: atLogin) {
                    do { if atLogin { try SMAppService.mainApp.register() } else { try SMAppService.mainApp.unregister() } }
                    catch { host.lastError = error.localizedDescription; atLogin = SMAppService.mainApp.status == .enabled }
                }
            }
            Section("Log") {
                ScrollView {
                    LazyVStack(alignment: .leading, spacing: 2) {
                        ForEach(Array(host.logs.suffix(200).enumerated()), id: \.offset) { _, line in
                            Text("\(line.level) \(line.message) \(line.attrs.map { "\($0.key)=\($0.value)" }.sorted().joined(separator: " "))")
                                .font(.caption.monospaced()).textSelection(.enabled)
                        }
                    }
                }.frame(height: 180)
            }
        }
        .formStyle(.grouped)
        .frame(width: 520)
    }
}
