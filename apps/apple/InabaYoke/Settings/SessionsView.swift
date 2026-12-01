import InabaAPI
import SwiftUI

/// The browsers the account is signed in to, to sign any of them out. yoke signs in with a token, listed under API Tokens.
struct SessionsView: View {
    @Environment(Session.self) private var session
    @State private var sessions: [Inaba_V1_LoginSession]?
    @State private var error = ""
    @State private var revoking: String?
    @State private var problem: String?

    var body: some View {
        List {
            Section {
                ForEach(sessions ?? [], id: \.id) { s in
                    HStack {
                        Label {
                            VStack(alignment: .leading, spacing: 2) {
                                Text(verbatim: browserName(s.userAgent))
                                Text("Signed in \(s.createdAt.date.formatted(date: .abbreviated, time: .shortened))")
                                    .font(.caption).foregroundStyle(.secondary)
                            }
                        } icon: {
                            Image(systemName: Self.symbol(s.userAgent))
                        }
                        Spacer()
                        if revoking == s.id { ProgressView() }
                    }
                    .swipeActions {
                        Button("Sign Out", systemImage: "rectangle.portrait.and.arrow.right", role: .destructive) { Task { await revoke(s) } }
                    }
                    .contextMenu {
                        Button("Sign Out", systemImage: "rectangle.portrait.and.arrow.right", role: .destructive) { Task { await revoke(s) } }
                    }
                }
            } footer: {
                if sessions?.isEmpty == false { Text("yoke signs in with an API token, so it is listed under API Tokens, not here.") }
            }
        }
        .overlay {
            if let sessions, sessions.isEmpty {
                ContentUnavailableView("No Browsers", systemImage: "macbook.and.iphone", description: Text("This account is not signed in to the web UI anywhere."))
            } else {
                LoadingOverlay(loaded: sessions != nil, error: error, retry: load)
            }
        }
        .navigationTitle("Signed-In Browsers")
        .refreshable { await load() }
        .task { await load() }
        .problemAlert($problem)
    }

    static func symbol(_ agent: String) -> String {
        agent.contains("iPhone") || agent.contains("Android") ? "iphone" : agent.contains("iPad") ? "ipad" : "laptopcomputer"
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        do {
            sessions = try await inaba.auth.listSessions(request: Inaba_V1_ListSessionsRequest()).value().sessions
            error = ""
        } catch {
            self.error = Problem.describe(error)
        }
    }

    private func revoke(_ s: Inaba_V1_LoginSession) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_RevokeSessionRequest()
        req.id = s.id
        revoking = s.id
        defer { revoking = nil }
        do {
            _ = try await inaba.auth.revokeSession(request: req).value()
            sessions?.removeAll { $0.id == s.id }
        } catch {
            problem = Problem.describe(error)
        }
    }
}
