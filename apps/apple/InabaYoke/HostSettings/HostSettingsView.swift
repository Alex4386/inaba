import InabaAPI
import SwiftUI

/// One host's settings: about, usage, sharing, agents, modules, automations, and removing it.
/// Pushed in a stack, or shown in SheetStack; onChanged tells the hosts list its name or look changed.
struct HostSettingsView: View {
    /// The host as the caller last read it; `host` is this screen's copy, which About edits.
    private let given: Inaba_V1_Host
    @State private var host: Inaba_V1_Host
    var onChanged: () -> Void = {}
    var onRemoved: () -> Void = {}
    var onOpenThread: (String) -> Void = { _ in }
    @State private var removing: Inaba_V1_Host?

    init(host: Inaba_V1_Host, onChanged: @escaping () -> Void = {}, onRemoved: @escaping () -> Void = {}, onOpenThread: @escaping (String) -> Void = { _ in }) {
        (given, _host) = (host, State(initialValue: host))
        (self.onChanged, self.onRemoved, self.onOpenThread) = (onChanged, onRemoved, onOpenThread)
    }

    private var platform: String { HostsList.platform(os: host.os, arch: host.arch) }

    var body: some View {
        Form {
            Section {
                HStack(spacing: 14) {
                    HostIcon(host: host, size: 52)
                    VStack(alignment: .leading, spacing: 3) {
                        Text(verbatim: host.name).font(.title3.bold())
                        Group {
                            Text(host.online ? "Online" : "Offline") + Text(verbatim: " · ") + Text(host.shared ? "Shared" : "Personal")
                            if !platform.isEmpty { Text(verbatim: platform) }
                        }
                        .font(.subheadline).foregroundStyle(.secondary)
                    }
                }
                .accessibilityElement(children: .combine)
            }
            Section {
                NavigationLink { HostAboutView(host: $host, onChanged: onChanged) } label: { Label("About", systemImage: "info.circle") }
                NavigationLink { HostUsageView(host: host, onOpenThread: onOpenThread) } label: { Label("Usage", systemImage: "chart.bar") }
                    .disabled(!host.online)
                if host.canShare {
                    NavigationLink { HostSharingView(host: host) } label: { Label("Sharing", systemImage: "person.2") }
                }
            }
            Section {
                NavigationLink { ProvidersView(host: host) } label: { Label("Providers", systemImage: "cpu") }
                NavigationLink { ModulesView(host: host) } label: { Label("Modules", systemImage: "puzzlepiece.extension") }
                NavigationLink { AutomationsView(host: host, onOpenThread: onOpenThread) } label: { Label("Automations", systemImage: "clock.arrow.2.circlepath") }
            } footer: {
                if !host.online { Text("\(host.name) is offline. Its settings show once it is back.") }
            }
            .disabled(!host.online)
            if host.removable {
                Section {
                    Button("Remove Host", role: .destructive) { removing = host }
                }
            }
        }
        .navigationTitle("Host Settings")
        .navigationBarTitleDisplayMode(.inline)
        .removeHostDialog($removing) { _ in onRemoved() }
        // The caller reads its hosts again every few seconds: one coming online opens its settings.
        .onChange(of: given) { _, h in host = h }
    }
}

extension EnvironmentValues {
    /// Told the id of a host just removed, so the window showing it leaves it.
    @Entry var hostRemoved: (String) -> Void = { _ in }
}

extension View {
    /// Asks before removing a host, then removes it: from the settings, or a host row's menu.
    func removeHostDialog(_ host: Binding<Inaba_V1_Host?>, onRemoved: @escaping (Inaba_V1_Host) -> Void) -> some View {
        modifier(RemoveHostDialog(host: host, onRemoved: onRemoved))
    }
}

private struct RemoveHostDialog: ViewModifier {
    @Environment(Session.self) private var session
    @Environment(\.hostRemoved) private var hostRemoved
    @Binding var host: Inaba_V1_Host?
    let onRemoved: (Inaba_V1_Host) -> Void
    @State private var problem: String?

    func body(content: Content) -> some View {
        content
            .confirmationDialog(
                Text("Remove \(host?.name ?? "")?"),
                isPresented: Binding(get: { host != nil }, set: { if !$0 { host = nil } }),
                titleVisibility: .visible,
                presenting: host
            ) { h in
                Button("Remove Host", role: .destructive) { Task { await remove(h) } }
            } message: { h in
                Text(h.shared
                    ? "Nobody on this server can use it any more. The machine keeps its threads; run inaba login there to add it again."
                    : "It stops being your host. The machine keeps its threads; run inaba login there to add it again.")
            }
            .problemAlert($problem)
    }

    private func remove(_ h: Inaba_V1_Host) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_DeleteHostRequest()
        req.id = h.id
        do {
            _ = try await inaba.hosts.deleteHost(request: req).value()
            onRemoved(h)
            hostRemoved(h.id)
        } catch {
            problem = Problem.describe(error)
        }
    }
}
