import InabaAPI
import SwiftUI

extension Avatar {
    /// A person's picture, or their initial.
    init(user: Inaba_V1_User, size: CGFloat = 40) {
        self.init(url: user.avatarURL, name: user.displayName.isEmpty ? user.name : user.displayName, size: size)
    }
}

extension View {
}

/// A list's first read: a spinner, then why it failed with Try Again.
struct LoadingOverlay: View {
    let loaded: Bool
    let error: String
    let retry: () async -> Void

    var body: some View {
        if !loaded, !error.isEmpty {
            ContentUnavailableView {
                Label("Can't Load", systemImage: "exclamationmark.triangle")
            } description: {
                Text(verbatim: error)
            } actions: {
                Button("Try Again") { Task { await retry() } }
            }
        } else if !loaded {
            ProgressView()
        }
    }
}

/// A secret shown once: selectable, with Copy and Share.
struct SecretSection: View {
    let title: LocalizedStringKey
    let secret: String
    let footer: LocalizedStringKey

    var body: some View {
        Section {
            Text(verbatim: secret)
                .font(.body.monospaced())
                .textSelection(.enabled)
            Button("Copy", systemImage: "doc.on.doc") { UIPasteboard.general.string = secret }
            ShareLink(item: secret)
        } header: {
            Text(title)
        } footer: {
            Text(footer)
        }
    }
}

/// The agent language chosen in Settings, kept on this device as the web UI keeps its own.
enum AgentLanguageSetting {
    static let key = "agentLanguage"

    /// The tag a thread yoke starts is made with: CreateThreadRequest.language.
    static var tag: String {
        AgentLanguage.tag(choice: UserDefaults.standard.string(forKey: key) ?? "interface", interface: interface)
    }

    /// yoke's own language, as iOS picked it from its localizations.
    static var interface: String { Bundle.main.preferredLocalizations.first ?? "en" }
}
