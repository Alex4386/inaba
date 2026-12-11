import InabaAPI
import SwiftUI

/// The apps the account is signed in to (yoke on each device, and any other app that signed in the same way),
/// to sign any of them out: apart from the API tokens and the browsers, as the web UI's profile lists them.
struct AppsView: View {
    @Environment(Session.self) private var session
    @State private var apps: [Inaba_V1_SignedInApp]?
    @State private var credit: Inaba_V1_LocationCredit?
    @State private var error = ""
    @State private var signingOut: Inaba_V1_SignedInApp?
    @State private var revoking: String?
    @State private var problem: String?

    var body: some View {
        List {
            Section {
                ForEach(apps ?? [], id: \.id) { a in
                    NavigationLink {
                        SignInDetailView(facts: .init(id: a.id, title: Self.title(a), device: a.device, os: a.os, model: a.model, appVersion: a.appVersion, createdIP: a.createdIp, created: a.createdAt.date))
                    } label: {
                        HStack {
                            Label {
                                VStack(alignment: .leading, spacing: 2) {
                                    HStack {
                                        Text(verbatim: Self.title(a))
                                        if a.current { Text("This Device").font(.caption).foregroundStyle(.secondary) }
                                    }
                                    let device = [a.device, a.os].filter { !$0.isEmpty }.joined(separator: " · ")
                                    if !device.isEmpty { Text(verbatim: device).font(.caption).foregroundStyle(.secondary) }
                                    // An MCP client's grant: where it sends the browser back to, and what it may do.
                                    if !a.clientName.isEmpty {
                                        Group {
                                            a.redirectHost.isEmpty ? Text("MCP client, an app on its own device") : Text("MCP client at \(a.redirectHost)")
                                            if let scopes = TokenScopes.text(a.scopes) { Text(verbatim: scopes) }
                                        }
                                        .font(.caption).foregroundStyle(.secondary)
                                    }
                                    SignInDetails(created: a.createdAt.date, lastUsed: a.hasLastUsedAt ? a.lastUsedAt.date : nil, location: SignInPlace.text(a.location, local: a.localNetwork), ip: a.lastIp)
                                }
                            } icon: {
                                Image(systemName: a.clientName.isEmpty ? Self.symbol(a.model + " " + a.name) : "point.3.connected.trianglepath.dotted")
                            }
                            Spacer()
                            if revoking == a.id { ProgressView() }
                        }
                        .accessibilityElement(children: .combine)
                    }
                    // This device signs out from Settings' own Sign Out, as the web UI keeps its own browser's.
                    .swipeActions {
                        if !a.current {
                            Button("Sign Out", systemImage: "rectangle.portrait.and.arrow.right", role: .destructive) { signingOut = a }
                        }
                    }
                    .contextMenu {
                        if !a.current {
                            Button("Sign Out", systemImage: "rectangle.portrait.and.arrow.right", role: .destructive) { signingOut = a }
                        }
                    }
                }
            } footer: {
                VStack(alignment: .leading, spacing: 4) {
                    if apps?.contains(where: { !$0.clientName.isEmpty }) == true {
                        Text("An MCP client’s name is the one it gave itself.")
                    }
                    LocationCreditLink(credit: credit)
                }
            }
        }
        .overlay {
            if let apps, apps.isEmpty {
                ContentUnavailableView("No Apps", systemImage: "apps.iphone", description: Text("No app is signed in to this account."))
            }
        }
        .loading(apps, error: error, retry: load)
        .navigationTitle("Signed-In Apps")
        .refreshable { await load() }
        .task { await load() }
        .confirmationDialog(Text(verbatim: signingOut.map(Self.title) ?? ""), isPresented: Binding(get: { signingOut != nil }, set: { if !$0 { signingOut = nil } }), titleVisibility: .visible, presenting: signingOut) { a in
            Button("Sign Out", role: .destructive) { Task { await revoke(a) } }
        } message: { a in
            a.clientName.isEmpty ? Text("The app on that device will have to sign in again.") : Text("That MCP client will have to be allowed again.")
        }
        .problemAlert($problem)
    }

    /// An MCP client by the name it gave itself, quoted as its own claim; any other app by its sign-in's name.
    static func title(_ a: Inaba_V1_SignedInApp) -> String {
        a.clientName.isEmpty ? a.name : String(localized: "“\(a.clientName)”")
    }

    /// The device, from its model ("iPad16,5", "Mac14,2") or the name the app signed in with, such as "Inaba Yoke on iPad, …".
    static func symbol(_ name: String) -> String {
        name.contains("iPad") ? "ipad" : name.contains("Watch") ? "applewatch" : name.contains("Mac") ? "laptopcomputer" : "iphone"
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        switch await inaba.auth.listApps(request: Inaba_V1_ListAppsRequest()).result {
        case .success(let r): (apps, credit, error) = (r.apps, r.hasLocationCredit ? r.locationCredit : nil, "")
        // A server from before ListApps keeps apps among its API tokens, as the web UI says by hiding the list.
        case .failure(let e) where e.code == .unimplemented: error = String(localized: "This server lists signed-in apps under API Tokens. Update it to list them here.")
        case .failure(let e): error = Problem.describe(e)
        }
    }

    private func revoke(_ a: Inaba_V1_SignedInApp) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_RevokeAppRequest()
        req.id = a.id
        revoking = a.id
        defer { revoking = nil }
        do {
            _ = try await inaba.auth.revokeApp(request: req).value()
            apps?.removeAll { $0.id == a.id }
        } catch {
            problem = Problem.describe(error)
        }
    }
}
