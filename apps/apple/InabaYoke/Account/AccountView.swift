import InabaAPI
import SwiftUI

/// Who is signed in where, their settings, signing out, and about yoke: its version, privacy policy and support.
struct AccountView: View {
    @Environment(Session.self) private var session
    @Environment(\.openURL) private var openURL
    @Environment(\.dismiss) private var dismiss
    @State private var serverVersion = ""

    /// The server as it was typed: its port too, which tells two servers on one machine apart.
    private var server: String {
        guard let url = session.inaba?.server else { return "" }
        return [url.host(), url.port.map(String.init)].compactMap { $0 }.joined(separator: ":")
    }

    var body: some View {
        Form {
            Section {
                if let u = session.user {
                    NavigationLink { SettingsView() } label: { ProfileHeader(user: u) }
                        .accessibilityHint("Opens settings")
                } else {
                    ProgressView()
                }
                LabeledContent("Server") { Text(verbatim: server) }
            }
            Section {
                // Not confirmed: signing out loses nothing and ends nobody's work (decisions.md).
                Button("Sign Out", role: .destructive) {
                    dismiss()
                    session.signOut()
                }
            } footer: {
                footer
            }
            Section("About Inaba Yoke") {
                LabeledContent("Version") { Text(verbatim: Links.version) }
                if !serverVersion.isEmpty { LabeledContent("Server Version") { Text(verbatim: serverVersion) } }
                Link("Source Code", destination: URL(string: "https://github.com/Alex4386/inaba")!)
                Link("Privacy Policy", destination: Links.privacy)
                Link("Support", destination: Links.support)
            }
        }
        .navigationTitle("Account")
        .task { serverVersion = await session.config(server: session.inaba?.server.absoluteString ?? "")?.version ?? "" }
        .navigationBarTitleDisplayMode(.inline)
    }

    private var footer: Text {
        session.inaba?.tokenID == nil
            ? Text("The API token you signed in with stays; revoke it in the web UI.")
            : Text("Signing out revokes this device's API token.")
    }
}
