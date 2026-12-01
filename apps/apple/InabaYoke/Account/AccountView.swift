import InabaAPI
import SwiftUI

/// Who is signed in where, their settings, signing out, and about yoke: its version, privacy policy and support.
struct AccountView: View {
    @Environment(Session.self) private var session
    @Environment(Pusher.self) private var pusher
    @Environment(\.openURL) private var openURL
    @Environment(\.dismiss) private var dismiss
    @State private var confirm = false
    @State private var serverVersion = ""

    /// The server as it was typed: its port too, which tells two servers on one machine apart.
    private var server: String {
        guard let url = session.inaba?.server else { return "" }
        return [url.host(), url.port.map(String.init)].compactMap { $0 }.joined(separator: ":")
    }

    var body: some View {
        NavigationStack {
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
                    LabeledContent("Notifications") { notificationState }
                    if pusher.state == .denied {
                        Button("Turn On in Settings") {
                            if let url = URL(string: UIApplication.openNotificationSettingsURLString) { openURL(url) }
                        }
                    } else if case .failed = pusher.state {
                        Button("Try Again") { Task { await pusher.update(for: session.inaba) } }
                    }
                } footer: {
                    notificationFooter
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
                    if !serverVersion.isEmpty { LabeledContent("Server Version") { Text(verbatim: serverVersion) } }
                    Link("Source Code", destination: URL(string: "https://github.com/Alex4386/inaba")!)
                    Link("Privacy Policy", destination: Links.privacy)
                    Link("Support", destination: Links.support)
                }
            }
            .navigationTitle("Account")
            .task { serverVersion = await session.config(server: session.inaba?.server.absoluteString ?? "")?.version ?? "" }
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

    @ViewBuilder private var notificationState: some View {
        switch pusher.state {
        case .on: Text("On")
        case .denied: Text("Off")
        case .notOffered: Text("Not Offered")
        case .failed: Text("Not Working").foregroundStyle(.red)
        case .unknown: ProgressView()
        }
    }

    @ViewBuilder private var notificationFooter: some View {
        switch pusher.state {
        case .notOffered: Text("This server does not send notifications to the app. Its operator can turn them on (push.relay.enable).")
        case .failed(let why): Text(verbatim: why)
        case .on: Text("Sealed on the server so only this device can read them; the relay and Apple carry them unread.")
        default: EmptyView()
        }
    }

    private var footer: Text {
        session.inaba?.tokenID == nil
            ? Text("The API token you signed in with stays; revoke it in the web UI.")
            : Text("Signing out revokes this device's API token.")
    }
}
