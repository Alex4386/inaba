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

/// A sheet's or edit page's confirming toolbar action: from iOS 26 a checkmark in tinted glass, as Calendar and
/// Contacts have it, still named by its title for VoiceOver; the word before, and on the Mac, whose sheets say it.
struct ConfirmButton: View {
    let title: LocalizedStringKey
    let action: () -> Void

    init(_ title: LocalizedStringKey, action: @escaping () -> Void) {
        (self.title, self.action) = (title, action)
    }

    var body: some View {
        if #available(iOS 26.0, *), !ProcessInfo.processInfo.isMacCatalystApp {
            Button(title, systemImage: "checkmark", role: .confirm, action: action)
        } else {
            Button(title, action: action)
        }
    }
}

/// A sheet's Cancel: from iOS 26 the system's xmark, as SheetStack's close; the word before, and on the Mac.
struct CancelButton: View {
    let action: () -> Void

    var body: some View {
        if #available(iOS 26.0, *), !ProcessInfo.processInfo.isMacCatalystApp {
            Button(role: .cancel, action: action)
        } else {
            Button("Cancel", action: action)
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

/// What a token or an MCP client's grant may do, by its scopes (TokenScopes in server.proto); none is the whole API.
enum TokenScopes {
    static let read = "threads.read", act = "threads.act"

    /// "Read and act in threads" or "Read threads"; nil for full access.
    static func text(_ scopes: [String]) -> String? {
        scopes.contains(act) ? String(localized: "Read and act in threads") : scopes.contains(read) ? String(localized: "Read threads") : nil
    }
}
