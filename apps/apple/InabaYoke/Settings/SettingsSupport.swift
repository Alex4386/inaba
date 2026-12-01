import InabaAPI
import SwiftUI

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
