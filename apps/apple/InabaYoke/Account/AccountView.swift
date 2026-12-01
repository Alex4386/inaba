import InabaAPI
import SwiftUI

/// Who is signed in where, signing out, and about yoke: its version, privacy policy and support.
struct AccountView: View {
    @Environment(Session.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var confirm = false

    /// The server as it was typed: its port too, which tells two servers on one machine apart.
    private var server: String {
        guard let url = session.inaba?.server else { return "" }
        return [url.host(), url.port.map(String.init)].compactMap { $0 }.joined(separator: ":")
    }

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    LabeledContent("Name") {
                        if let u = session.user { Text(verbatim: u.displayName.isEmpty ? u.name : u.displayName) } else { ProgressView() }
                    }
                    LabeledContent("Server") { Text(verbatim: server) }
                }
                Section {
                    Button("Sign Out", role: .destructive) { confirm = true }
                        .confirmationDialog("Sign out of \(server)?", isPresented: $confirm, titleVisibility: .visible) {
                            Button("Sign Out", role: .destructive) {
                                dismiss()
                                session.signOut()
                            }
                        } message: {
                            footer
                        }
                } footer: {
                    footer
                }
                Section("About yoke") {
                    LabeledContent("Version") { Text(verbatim: Links.version) }
                    Link("Privacy Policy", destination: Links.privacy)
                    Link("Support", destination: Links.support)
                }
            }
            .navigationTitle("Account")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                // Closing confirms nothing, so it is not drawn as the prominent button.
                ToolbarItem(placement: .cancellationAction) {
                    if #available(iOS 26.0, *) {
                        Button(role: .close) { dismiss() }
                    } else {
                        Button("Done") { dismiss() }
                    }
                }
            }
        }
    }

    private var footer: Text {
        session.inaba?.tokenID == nil
            ? Text("The API token you signed in with stays; revoke it in the web UI.")
            : Text("Signing out revokes this device's API token.")
    }
}
