import InabaAPI
import SwiftUI

/// The browsers the account is signed in to, to sign any of them out. yoke and other apps are under Signed-In Apps (AppsView).
struct SessionsView: View {
    @Environment(Session.self) private var session
    @State private var sessions: [Inaba_V1_LoginSession]?
    @State private var credit: Inaba_V1_LocationCredit?
    @State private var error = ""
    @State private var revoking: String?
    @State private var problem: String?

    var body: some View {
        List {
            Section {
                ForEach(sessions ?? [], id: \.id) { s in
                    // An older server does not name the browser; its own words are read here then.
                    let name = s.device.isEmpty ? browserName(s.userAgent) : s.device
                    NavigationLink {
                        SignInDetailView(facts: .init(id: s.id, title: name, device: s.device, os: s.os, model: s.model, appVersion: s.appVersion, createdIP: s.createdIp, created: s.createdAt.date))
                    } label: {
                        HStack {
                            Label {
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(verbatim: name)
                                    SignInDetails(created: s.createdAt.date, lastUsed: s.hasLastUsedAt ? s.lastUsedAt.date : nil, location: SignInPlace.text(s.location, local: s.localNetwork), ip: s.lastIp)
                                }
                            } icon: {
                                Image(systemName: Self.symbol(s.userAgent))
                            }
                            Spacer()
                            if revoking == s.id { ProgressView() }
                        }
                    }
                    .swipeActions {
                        Button("Sign Out", systemImage: "rectangle.portrait.and.arrow.right", role: .destructive) { Task { await revoke(s) } }
                    }
                    .contextMenu {
                        Button("Sign Out", systemImage: "rectangle.portrait.and.arrow.right", role: .destructive) { Task { await revoke(s) } }
                    }
                }
            } footer: {
                if sessions?.isEmpty == false {
                    VStack(alignment: .leading, spacing: 4) {
                        Text("Inaba Yoke and other apps are listed under Signed-In Apps, not here.")
                        LocationCreditLink(credit: credit)
                    }
                }
            }
        }
        .overlay {
            if let sessions, sessions.isEmpty {
                ContentUnavailableView("No Browsers", systemImage: "macbook.and.iphone", description: Text("This account is not signed in to the web UI anywhere."))
            }
        }
        .loading(sessions, error: error, retry: load)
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
            let r = try await inaba.auth.listSessions(request: Inaba_V1_ListSessionsRequest()).value()
            (sessions, credit) = (r.sessions, r.hasLocationCredit ? r.locationCredit : nil)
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

/// When a sign-in was made and last used, and where from, under its name: a browser's or an app's.
struct SignInDetails: View {
    let created: Date
    let lastUsed: Date?
    let location: String
    let ip: String

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text("Signed in \(created.formatted(date: .abbreviated, time: .shortened))")
            if let lastUsed { Text("Last used \(lastUsed.formatted(.relative(presentation: .named)))") }
            let place = [location, ip].filter { !$0.isEmpty }.joined(separator: " · ")
            if !place.isEmpty { Text(verbatim: place) }
        }
        .font(.caption).foregroundStyle(.secondary)
    }
}
