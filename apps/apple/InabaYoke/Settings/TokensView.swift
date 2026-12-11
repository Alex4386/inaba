import InabaAPI
import SwiftUI

/// The account's API tokens: scripts send one as an Authorization: Bearer header to act as the person.
struct TokensView: View {
    @Environment(Session.self) private var session
    @State private var tokens: [Inaba_V1_Token]?
    @State private var error = ""
    @State private var creating = false
    @State private var revoking: Inaba_V1_Token?
    @State private var problem: String?

    var body: some View {
        List {
            Section {
                ForEach(tokens ?? [], id: \.id) { t in
                    VStack(alignment: .leading, spacing: 2) {
                        HStack {
                            Text(verbatim: t.name)
                            if t.id == session.inaba?.tokenID {
                                Text("This Device").font(.caption).foregroundStyle(.secondary)
                            }
                        }
                        Group {
                            Text("Created \(t.createdAt.date.formatted(date: .abbreviated, time: .omitted))")
                            Text(verbatim: TokenScopes.text(t.scopes) ?? String(localized: "Full access"))
                        }
                        .font(.caption).foregroundStyle(.secondary)
                    }
                    .accessibilityElement(children: .combine)
                    .swipeActions {
                        Button("Revoke", systemImage: "trash", role: .destructive) { revoking = t }
                    }
                    .contextMenu {
                        Button("Copy Name", systemImage: "doc.on.doc") { UIPasteboard.general.string = t.name }
                        Button("Revoke", systemImage: "trash", role: .destructive) { revoking = t }
                    }
                }
            } footer: {
                Text("Scripts send a token as an Authorization: Bearer header to act as you. Apps you signed in are under Signed-In Apps.")
            }
        }
        .overlay {
            if let tokens, tokens.isEmpty {
                ContentUnavailableView {
                    Label("No API Tokens", systemImage: "key.horizontal")
                } actions: {
                    Button("New Token") { creating = true }
                }
            }
        }
        .loading(tokens, error: error, retry: load)
        .navigationTitle("API Tokens")
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button("New Token", systemImage: "plus") { creating = true }
            }
        }
        .sheet(isPresented: $creating, onDismiss: { Task { await load() } }) { NewTokenView() }
        .refreshable { await load() }
        .task { await load() }
        .confirmationDialog(Text(verbatim: revoking?.name ?? ""), isPresented: Binding(get: { revoking != nil }, set: { if !$0 { revoking = nil } }), titleVisibility: .visible, presenting: revoking) { t in
            Button("Revoke Token", role: .destructive) { Task { await revoke(t) } }
        } message: { t in
            t.id == session.inaba?.tokenID
                ? Text("Inaba Yoke signs in with this token. Revoking it signs this device out.")
                : Text("Scripts using it will be refused.")
        }
        .problemAlert($problem)
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        do {
            tokens = try await inaba.auth.listTokens(request: Inaba_V1_ListTokensRequest()).value().tokens
            error = ""
        } catch {
            self.error = Problem.describe(error)
        }
    }

    private func revoke(_ t: Inaba_V1_Token) async {
        guard let inaba = session.inaba else { return }
        if t.id == inaba.tokenID {
            session.signOut()
            return
        }
        var req = Inaba_V1_RevokeTokenRequest()
        req.id = t.id
        do {
            _ = try await inaba.auth.revokeToken(request: req).value()
            tokens?.removeAll { $0.id == t.id }
            // Signed in with a pasted token, yoke can't tell it was this one; the server can, and signs out.
            if inaba.tokenID == nil { await session.refreshUser() }
        } catch {
            problem = Problem.describe(error)
        }
    }
}

/// Naming a new token, then its secret, shown this once.
private struct NewTokenView: View {
    @Environment(Session.self) private var session
    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var forMCP = false
    @State private var read = true
    @State private var act = false
    /// Whether an administrator allowed MCP connections; until then only full access is offered.
    @State private var mcpEnabled = false
    @State private var secret = ""
    @State private var busy = false
    @State private var error = ""

    var body: some View {
        NavigationStack {
            Form {
                if secret.isEmpty {
                    Section {
                        TextField("Name", text: $name)
                            .onSubmit { Task { await create() } }
                    }
                    Section {
                        Picker("Access", selection: $forMCP) {
                            Text("Full Access").tag(false)
                            Text("For MCP Clients").tag(true).selectionDisabled(!mcpEnabled)
                        }
                        .pickerStyle(.inline)
                        .labelsHidden()
                    } footer: {
                        if forMCP {
                            Text("Works only at the server’s MCP endpoint, for other AI agents.")
                        } else if mcpEnabled {
                            Text("The whole API, as you.")
                        } else {
                            Text("The whole API, as you. MCP connections are off on this server.")
                        }
                    }
                    if forMCP {
                        Section {
                            // Act implies read: turning Act on turns Read on, and it stays on when Act goes off.
                            Toggle("Read Threads", isOn: $read).disabled(act)
                            Toggle("Act in Threads", isOn: Binding(get: { act }, set: { act = $0; if $0 { read = true } }))
                        } footer: {
                            Text("Act in Threads lets the agent start threads and send messages, so it can run commands on your hosts through their agents. Read Threads lets it see everything in your threads, including what commands printed.")
                        }
                    }
                    if !error.isEmpty {
                        Section { Text(verbatim: error).foregroundStyle(.red) }
                    }
                } else {
                    SecretSection(title: "Secret", secret: secret, footer: "Copy it now; it is not shown again.")
                }
            }
            .navigationTitle("New Token")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                if secret.isEmpty {
                    ToolbarItem(placement: .cancellationAction) { CancelButton { dismiss() } }
                    ToolbarItem(placement: .confirmationAction) {
                        if busy { ProgressView() } else {
                            ConfirmButton("Create") { Task { await create() } }
                                .disabled(name.trimmingCharacters(in: .whitespaces).isEmpty || forMCP && !read && !act)
                        }
                    }
                } else {
                    ToolbarItem(placement: .confirmationAction) { ConfirmButton("Done") { dismiss() } }
                }
            }
        }
        .task { mcpEnabled = await session.config(server: session.inaba?.server.absoluteString ?? "")?.mcpEnabled ?? false }
        .presentationDetents([.medium, .large])
        .interactiveDismissDisabled(!secret.isEmpty)
    }

    private func create() async {
        let n = name.trimmingCharacters(in: .whitespaces)
        guard !n.isEmpty, !busy, let inaba = session.inaba else { return }
        var req = Inaba_V1_CreateTokenRequest()
        req.name = n
        if forMCP { req.scopes = act ? [TokenScopes.read, TokenScopes.act] : [TokenScopes.read] }
        busy = true
        defer { busy = false }
        do {
            secret = try await inaba.auth.createToken(request: req).value().secret
        } catch {
            self.error = Problem.describe(error)
        }
    }
}
