import InabaClient
import SwiftUI

/// Who is signed in where, and signing out.
struct AccountView: View {
    @Environment(Session.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var confirm = false

    var body: some View {
        NavigationStack {
            Form {
                Section {
                    LabeledContent("Name", value: session.user.map { $0.displayName.isEmpty ? $0.name : $0.displayName } ?? "…")
                    LabeledContent("Server", value: session.inaba?.server.host() ?? "")
                }
                Section {
                    Button("Sign Out", role: .destructive) { confirm = true }
                } footer: {
                    Text("This device's API token stays listed in the web UI until it is revoked there.")
                }
            }
            .navigationTitle("Account")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) { Button("Done") { dismiss() } }
            }
            .confirmationDialog("Sign out of \(session.inaba?.server.host() ?? "the server")?", isPresented: $confirm, titleVisibility: .visible) {
                Button("Sign Out", role: .destructive) {
                    dismiss()
                    session.signOut()
                }
            }
        }
    }
}
