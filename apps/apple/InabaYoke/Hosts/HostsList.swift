import InabaAPI
import InabaUI
import SwiftUI

/// The server's hosts, those online first.
struct HostsList: View {
    @Environment(Session.self) private var session
    @Binding var selection: Inaba_V1_Host?
    @State private var hosts: [Inaba_V1_Host]?
    @State private var error = ""

    var body: some View {
        List(selection: Binding(get: { selection?.id }, set: { id in selection = hosts?.first { $0.id == id } })) {
            ForEach(hosts ?? [], id: \.id) { h in
                NavigationLink(value: h.id) {
                    Label {
                        VStack(alignment: .leading, spacing: 2) {
                            Text(h.name)
                            Text(h.shared ? "Shared by \(h.ownerName)" : [h.os, h.arch].filter { !$0.isEmpty }.joined(separator: " · "))
                                .font(.caption).foregroundStyle(.secondary)
                        }
                    } icon: {
                        Badge(symbol: "server.rack", on: h.online, size: 28)
                    }
                }
                .accessibilityValue(h.online ? "Online" : "Offline")
            }
        }
        .overlay {
            if let hosts, hosts.isEmpty {
                ContentUnavailableView("No Hosts", systemImage: "server.rack", description: Text("Run `inaba login` on a computer to add it as a host."))
            } else if hosts == nil, !error.isEmpty {
                ContentUnavailableView("Can't Reach the Server", systemImage: "wifi.exclamationmark", description: Text(error))
            } else if hosts == nil {
                ProgressView()
            }
        }
        .navigationTitle("Hosts")
        .refreshable { await load() }
        .task { await load() }
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        switch await inaba.hosts.listHosts(request: Inaba_V1_ListHostsRequest()).result {
        case .success(let r):
            hosts = r.hosts.sorted { ($0.online ? 0 : 1, $0.name.localizedLowercase) < ($1.online ? 0 : 1, $1.name.localizedLowercase) }
            error = ""
            // The picked host as just read, so a host that came online shows so in its threads too.
            if let id = selection?.id { selection = hosts?.first { $0.id == id } }
        case .failure(let e):
            error = e.message ?? e.localizedDescription
        }
    }
}
