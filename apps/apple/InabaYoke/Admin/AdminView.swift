import InabaAPI
import SwiftUI

/// The server's administration, for administrators: an overview, accounts, hosts, housekeeping.
/// Pushed in a stack (from Account), or shown in SheetStack; onOpenHost opens a host's workspace.
struct AdminView: View {
    @Environment(Session.self) private var session
    var onOpenHost: (Inaba_V1_Host) -> Void = { _ in }

    var body: some View {
        if session.user?.admin == true {
            List {
                Section {
                    NavigationLink { AdminOverviewView(onOpenHost: onOpenHost) } label: { Label("Overview", systemImage: "gauge.with.dots.needle.33percent") }
                    NavigationLink { AccountsView(onOpenHost: onOpenHost) } label: { Label("Accounts", systemImage: "person.2") }
                    NavigationLink { AdminHostsView(onOpenHost: onOpenHost) } label: { Label("Hosts", systemImage: "server.rack") }
                    NavigationLink { HousekeepingView() } label: { Label("Housekeeping", systemImage: "trash.slash") }
                }
                Section {
                    NavigationLink { AboutInabaView() } label: { Label("About inaba", systemImage: "info.circle") }
                }
            }
            .navigationTitle("Administration")
        } else {
            ContentUnavailableView("Administrators Only", systemImage: "person.badge.shield.checkmark", description: Text("Only an administrator of this server can open its administration."))
        }
    }
}

/// The server's version, its source, and its license.
struct AboutInabaView: View {
    @Environment(Session.self) private var session
    @State private var version: String?

    private static let repository = URL(string: "https://github.com/Alex4386/inaba")!

    var body: some View {
        Form {
            Section {
                LabeledContent("Server Version") {
                    if let version { Text(verbatim: version.isEmpty ? "—" : version) } else { ProgressView() }
                }
                LabeledContent("App Version") { Text(verbatim: Links.version) }
            }
            Section {
                Link("Source Code", destination: Self.repository)
                Link("License", destination: Self.repository.appending(path: "blob/main/LICENSE"))
                Link("Third-Party Notices", destination: Self.repository.appending(path: "blob/main/THIRD_PARTY_NOTICES.txt"))
            }
        }
        .navigationTitle("About inaba")
        .task {
            guard let inaba = session.inaba else { return }
            version = (try? await Inaba.config(server: inaba.server))?.version ?? ""
        }
    }
}
