import InabaAPI
import InabaUI
import SwiftUI

/// The server's hosts, those online first.
struct HostsList: View {
    @Environment(Session.self) private var session
    @Binding var selectedID: String
    @Binding var selected: Inaba_V1_Host?
    let reload: Int
    @State private var hosts: [Inaba_V1_Host]?
    @State private var error = ""

    var body: some View {
        List(selection: Binding(get: { selectedID.isEmpty ? nil : selectedID }, set: { pick($0 ?? "") })) {
            ForEach(hosts ?? [], id: \.id) { h in
                NavigationLink(value: h.id) {
                    Label {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(verbatim: h.name)
                            subtitle(h).font(.caption).foregroundStyle(.secondary)
                        }
                    } icon: {
                        Badge(symbol: "server.rack", on: h.online, size: 28)
                    }
                }
                .accessibilityValue(h.online ? Text("Online") : Text("Offline"))
            }
        }
        .overlay {
            if let hosts, hosts.isEmpty {
                ContentUnavailableView {
                    Label("No Hosts", systemImage: "server.rack")
                } description: {
                    Text("Run `inaba login` on a computer to add it as a host.")
                } actions: {
                    Button("Refresh") { Task { await load() } }
                }
            } else if hosts == nil, !error.isEmpty {
                ContentUnavailableView {
                    Label("Can't Reach the Server", systemImage: "wifi.exclamationmark")
                } description: {
                    Text(verbatim: error)
                } actions: {
                    Button("Try Again") { Task { await load() } }
                }
            } else if hosts == nil {
                ProgressView()
            }
        }
        .safeAreaInset(edge: .bottom) {
            if hosts != nil, !error.isEmpty { ProblemBanner(text: error) }
        }
        .navigationTitle("Hosts")
        .refreshable { await load() }
        .task(id: reload) { await load() }
    }

    /// Where it runs and whose it is; an offline host says so in words, not by colour alone.
    private func subtitle(_ h: Inaba_V1_Host) -> Text {
        let place = Self.platform(os: h.os, arch: h.arch)
        let what = h.shared ? Text("Shared by \(h.ownerName)") : Text(verbatim: place)
        return h.online ? what : Text("Offline") + Text(verbatim: place.isEmpty && !h.shared ? "" : " · ") + what
    }

    /// What a person calls the machine, not what Go does: "macOS · Apple silicon", not "darwin · arm64".
    static func platform(os: String, arch: String) -> String {
        let name = ["darwin": "macOS", "linux": "Linux", "windows": "Windows", "freebsd": "FreeBSD"][os] ?? os
        let chip: String = switch (os, arch) {
        case ("darwin", "arm64"): "Apple silicon"
        case ("darwin", "amd64"): "Intel"
        case (_, "amd64"): "x86-64"
        case (_, "arm64"): "ARM64"
        default: arch
        }
        return [name, chip].filter { !$0.isEmpty }.joined(separator: " · ")
    }

    private func pick(_ id: String) {
        selectedID = id
        selected = hosts?.first { $0.id == id }
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        switch await inaba.hosts.listHosts(request: Inaba_V1_ListHostsRequest()).result {
        case .success(let r):
            hosts = r.hosts.sorted { ($0.online ? 0 : 1, $0.name.localizedLowercase) < ($1.online ? 0 : 1, $1.name.localizedLowercase) }
            error = ""
            // The picked host as just read (or as the window last had it), so its state is current.
            selected = hosts?.first { $0.id == selectedID }
        case .failure(let e):
            error = Problem.describe(e)
            if e.code == .unauthenticated { await session.refreshUser() }
        }
    }
}
