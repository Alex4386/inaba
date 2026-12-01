import InabaAPI
import SwiftUI

/// An account's picture, read with the token as the server serves it only to those signed in; initials without one.
struct Avatar: View {
    @Environment(Session.self) private var session
    let user: Inaba_V1_User
    var size: CGFloat = 40
    @ScaledMetric(relativeTo: .body) private var scale = 1.0
    @State private var image: UIImage?

    var body: some View {
        Group {
            if let image {
                Image(uiImage: image).resizable().scaledToFill()
            } else {
                Text(verbatim: String((user.displayName.isEmpty ? user.name : user.displayName).prefix(1)).uppercased())
                    .font(.system(size: size * scale * 0.42, weight: .semibold))
                    .foregroundStyle(.white)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(Color.accentColor.gradient)
            }
        }
        .frame(width: size * scale, height: size * scale)
        .clipShape(.circle)
        .accessibilityHidden(true)
        .task(id: user.avatarURL) { await load() }
    }

    private func load() async {
        guard !user.avatarURL.isEmpty, let inaba = session.inaba,
              let url = URL(string: inaba.server.absoluteString + user.avatarURL) else {
            image = nil
            return
        }
        var req = URLRequest(url: url)
        if let token = inaba.token { req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization") }
        if let (data, _) = try? await URLSession.shared.data(for: req) { image = UIImage(data: data) }
    }
}

extension View {
    /// An action's failure, said in an alert that clears it.
    func problemAlert(_ problem: Binding<String?>) -> some View {
        alert("Something Went Wrong", isPresented: Binding(get: { problem.wrappedValue != nil }, set: { if !$0 { problem.wrappedValue = nil } })) {
            Button("OK") {}
        } message: {
            Text(verbatim: problem.wrappedValue ?? "")
        }
    }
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
