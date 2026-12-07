import InabaAPI
import SwiftUI

/// The MCP servers a host gives its threads' agents, on top of their own.
struct McpServersView: View {
    @Environment(Session.self) private var session
    @Environment(\.openURL) private var openURL
    @Environment(\.scenePhase) private var scenePhase
    let host: Inaba_V1_Host
    @State private var servers: [Inaba_V1_McpServer]?
    @State private var projects: [Inaba_V1_Project] = []
    @State private var error = ""
    @State private var editing: Inaba_V1_McpServer?
    @State private var deleting: Inaba_V1_McpServer?
    @State private var importing = false
    @State private var problem: String?
    /// nil on a host from before the setting, which then shows none.
    @State private var settings: Inaba_V1_McpSettings?

    var body: some View {
        List {
            if let settings {
                Section {
                    Toggle("Allow Agents to Set Up MCP Servers", isOn: Binding(get: { settings.agentsSetUp }, set: { on in Task { await allowAgents(on) } }))
                } footer: {
                    Text("Agents can add MCP servers to this host and open their sign-in in the thread's browser, when someone who can change this host's settings asks them to.")
                }
            }
            Section {
                ForEach(servers ?? [], id: \.id) { m in
                    HStack(spacing: 12) {
                        Image(systemName: m.url.isEmpty ? "terminal" : "globe").foregroundStyle(.secondary).accessibilityHidden(true)
                        Button { editing = m } label: {
                            VStack(alignment: .leading, spacing: 2) {
                                Text(verbatim: m.name).foregroundStyle(.primary)
                                Text(verbatim: m.url.isEmpty ? ([m.command] + m.args).joined(separator: " ") : m.url)
                                    .font(.caption.monospaced()).foregroundStyle(.secondary).lineLimit(1)
                                Text(verbatim: scope(m)).font(.caption).foregroundStyle(.secondary)
                            }
                        }
                        Spacer()
                        Toggle("Turned On", isOn: Binding(get: { m.enabled }, set: { on in Task { await toggle(m, on) } }))
                            .labelsHidden()
                    }
                    // Shortcuts only: signing in, and deleting, are in the server's own screen.
                    .swipeActions {
                        Button("Delete", role: .destructive) { deleting = m }
                        Button("Edit") { editing = m }
                    }
                    .contextMenu {
                        Button("Edit", systemImage: "pencil") { editing = m }
                        Button("Delete", systemImage: "trash", role: .destructive) { deleting = m }
                    }
                }
            } footer: {
                Text("MCP servers this host gives its threads' agents, on top of their own. A thread gets them when its agent starts.")
            }
        }
        .overlay {
            // It covers the whole list, so not over the setting's switch: then the toolbar's button adds the first one.
            if servers?.isEmpty == true && settings == nil {
                ContentUnavailableView {
                    Label("No MCP Servers", systemImage: "server.rack")
                } actions: {
                    Button("Add MCP Server") { editing = Self.blank }
                    Button("Import from Other Agents") { importing = true }
                }
            }
        }
        .loading(servers, error: error) { await load() }
        .navigationTitle("MCP Servers")
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Menu("Add MCP Server", systemImage: "plus") {
                    Button("New MCP Server", systemImage: "plus") { editing = Self.blank }
                    Button("Import from Other Agents", systemImage: "square.and.arrow.down") { importing = true }
                }
            }
        }
        .refreshable { await load() }
        .task { await load() }
        // A sign-in finishes in the browser, which says nothing back: coming back from it shows how it went.
        .onChange(of: scenePhase) { _, phase in
            if phase == .active { Task { await load() } }
        }
        // Signing in, out or deleting there ends in its sheet closing: the list is read again then.
        .sheet(item: Binding(get: { editing.map(Editing.init) }, set: { editing = $0?.server }), onDismiss: { Task { await load() } }) { e in
            SheetStack {
                McpServerEditor(server: e.server, projects: projects, host: host, save: { try await save($0) },
                                signIn: { await signIn($0) }, signOut: { await signOut($0) }, delete: { await delete($0) })
            }
        }
        .sheet(isPresented: $importing, onDismiss: { Task { await load() } }) {
            SheetStack { ImportMcpServersView(host: host, have: servers ?? [], projects: projects) }
        }
        .confirmationDialog(Text("Delete \(deleting?.name ?? "")?"), isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }), titleVisibility: .visible, presenting: deleting) { m in
            Button("Delete", role: .destructive) { Task { await delete(m) } }
        } message: { _ in
            Text("Threads stop getting it the next time their agent starts.")
        }
        .problemAlert($problem)
    }

    private struct Editing: Identifiable {
        let server: Inaba_V1_McpServer
        var id: String { server.id }
    }

    private static var blank: Inaba_V1_McpServer {
        var m = Inaba_V1_McpServer()
        m.enabled = true
        return m
    }

    private func scope(_ m: Inaba_V1_McpServer) -> String {
        let scope = m.projectIds.isEmpty ? String(localized: "Every thread") : m.projectIds.map { id in projects.first { $0.id == id }?.name ?? id }.joined(separator: ", ")
        let signIn: String? = switch m.signIn {
        case .signedIn: String(localized: "Signed in")
        case .signedOut: String(localized: "Not signed in")
        case .expired: String(localized: "Signed out, sign in again")
        default: nil
        }
        return ([scope] + [signIn].compactMap { $0 }).joined(separator: " · ")
    }

    /// Opens the server's sign-in page in this device's browser; says whether it opened. Its callback comes back to the
    /// host through this inaba server, or, with local sign-in, to the host's loopback, which this device cannot load:
    /// then the person pastes the address it ended at (the editor's Sign In Manually).
    private func signIn(_ m: Inaba_V1_McpServer) async -> Bool {
        guard let inaba = session.inaba else { return false }
        var req = Inaba_V1_BeginMcpServerSignInRequest()
        req.id = m.id
        req.redirectUri = inaba.server.appending(path: "oauth/mcp/\(host.id)/callback").absoluteString
        do {
            let r = try await inaba.host(host.id).mcp.beginMcpServerSignIn(request: req).value()
            guard let url = URL(string: r.authorizationURL) else { return false }
            openURL(url)
            return true
        } catch {
            problem = Problem.describe(error)
            await load()
            return false
        }
    }

    private func signOut(_ m: Inaba_V1_McpServer) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_SignOutMcpServerRequest()
        req.id = m.id
        do {
            _ = try await inaba.host(host.id).mcp.signOutMcpServer(request: req).value()
        } catch {
            problem = Problem.describe(error)
        }
        await load()
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        let h = inaba.host(host.id)
        switch await h.mcp.listMcpServers(request: Inaba_V1_ListMcpServersRequest()).result {
        case .success(let r): (servers, error) = (r.servers, "")
        case .failure(let e): error = Problem.describe(e)
        }
        if let r = try? await h.projects.listProjects(request: Inaba_V1_ListProjectsRequest()).value() { projects = r.projects }
        settings = try? await h.mcp.getMcpSettings(request: Inaba_V1_GetMcpSettingsRequest()).value()
    }

    private func allowAgents(_ on: Bool) async {
        guard let inaba = session.inaba, var next = settings else { return }
        next.agentsSetUp = on
        settings = next
        do {
            settings = try await inaba.host(host.id).mcp.saveMcpSettings(request: next).value()
        } catch {
            problem = Problem.describe(error)
            await load()
        }
    }

    /// Saves a server, new or changed; throws so the editor stays open on a failure.
    private func save(_ m: Inaba_V1_McpServer) async throws {
        guard let inaba = session.inaba else { return }
        let mcp = inaba.host(host.id).mcp
        _ = try await (m.id.isEmpty ? mcp.createMcpServer(request: m) : mcp.updateMcpServer(request: m)).value()
        await load()
        // The host asks an address server whether it wants a sign-in after it is saved; one look later shows the answer.
        if servers?.contains(where: { !$0.url.isEmpty && $0.signIn == .unspecified }) == true {
            Task {
                try? await Task.sleep(for: .seconds(3))
                await load()
            }
        }
    }

    private func toggle(_ m: Inaba_V1_McpServer, _ on: Bool) async {
        var next = m
        next.enabled = on
        do { try await save(next) } catch { problem = Problem.describe(error) }
    }

    private func delete(_ m: Inaba_V1_McpServer) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_DeleteMcpServerRequest()
        req.id = m.id
        do {
            _ = try await inaba.host(host.id).mcp.deleteMcpServer(request: req).value()
        } catch {
            problem = Problem.describe(error)
        }
        await load()
    }
}

/// Other agents' MCP servers on the host, or those in pasted text, each picked to add as it is, as the web UI's.
private struct ImportMcpServersView: View {
    /// The picker's choice for pasted text: a space starts no agent's name.
    private static let paste = " paste"
    @Environment(Session.self) private var session
    @Environment(\.dismiss) private var dismiss
    let host: Inaba_V1_Host
    let have: [Inaba_V1_McpServer]
    let projects: [Inaba_V1_Project]
    @State private var agents: [String]?
    @State private var agent = ""
    @State private var found: [Inaba_V1_ImportableMcpServer]?
    @State private var error = ""
    @State private var picked: [Int] = []
    @State private var busy = false
    @State private var problem: String?
    @State private var text = ""
    @State private var reading = false
    @State private var pasteError = ""

    var body: some View {
        List {
            Section {
                Picker("Agent", selection: $agent) {
                    Text("Choose an Agent").tag("")
                    ForEach(agents ?? [], id: \.self) { Text(verbatim: $0).tag($0) }
                    Text("Pasted Text").tag(Self.paste)
                }
                .disabled(busy || reading)
            }
            if agent == Self.paste {
                Section {
                    TextEditor(text: $text)
                        .font(.body.monospaced())
                        .autocorrectionDisabled()
                        .textInputAutocapitalization(.never)
                        .frame(minHeight: 120)
                    Button("Find Servers") { Task { await read() } }
                        .disabled(reading || busy || text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                    if !pasteError.isEmpty { Text(verbatim: pasteError).foregroundStyle(.red) }
                } footer: {
                    Text("Paste JSON from a server's docs, or an Add to Cursor / VS Code link.")
                }
            }
            Section {
                if found == nil, agent == Self.paste ? reading : !agent.isEmpty { ProgressView() }
                ForEach(Array((found ?? []).enumerated()), id: \.offset) { i, f in
                    let m = f.server
                    Button {
                        if let at = picked.firstIndex(of: i) { picked.remove(at: at) } else { picked.append(i) }
                    } label: {
                        HStack(spacing: 12) {
                            Image(systemName: picked.contains(i) ? "checkmark.circle.fill" : "circle")
                                .foregroundStyle(picked.contains(i) ? AnyShapeStyle(.tint) : AnyShapeStyle(.secondary)).accessibilityHidden(true)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(verbatim: m.name).foregroundStyle(.primary)
                                Text(verbatim: m.url.isEmpty ? ([m.command] + m.args).joined(separator: " ") : m.url)
                                    .font(.caption.monospaced()).foregroundStyle(.secondary).lineLimit(1)
                                Text(verbatim: detail(f)).font(.caption).foregroundStyle(.secondary)
                            }
                        }
                    }
                    .disabled(busy || taken(i))
                    .accessibilityAddTraits(picked.contains(i) ? .isSelected : [])
                }
            } footer: {
                if agent != Self.paste {
                    Text("MCP servers set up in another agent on this host, in its own settings and in this host's projects' folders: choose the agent, then the servers. Each is added as it is, with its environment and headers.")
                }
            }
        }
        .overlay {
            if found?.isEmpty == true {
                ContentUnavailableView("No MCP Servers to Import", systemImage: "server.rack",
                                       description: agent == Self.paste ? Text("The text has no MCP server inaba can add.")
                                           : Text("\(agent) has no MCP server inaba can add."))
            }
        }
        .loading(agents, error: error) { await load() }
        .navigationTitle("Import MCP Servers")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                if busy { ProgressView() } else {
                    ConfirmButton("Add") { Task { await add() } }.disabled(picked.isEmpty)
                }
            }
        }
        .task(id: agent) { await load() }
        .problemAlert($problem)
    }

    /// A name the host has, or one of the same name picked already, cannot be added again.
    private func taken(_ i: Int) -> Bool {
        guard let name = found?[i].server.name else { return true }
        return have.contains { $0.name == name } || picked.contains { $0 != i && found?[$0].server.name == name }
    }

    private func detail(_ f: Inaba_V1_ImportableMcpServer) -> String {
        let scope = f.server.projectIds.isEmpty ? String(localized: "Every thread")
            : f.server.projectIds.map { id in projects.first { $0.id == id }?.name ?? id }.joined(separator: ", ")
        var parts = [scope]
        if have.contains(where: { $0.name == f.server.name }) { parts.append(String(localized: "Already added")) }
        return parts.joined(separator: " · ")
    }

    /// Nothing is read until an agent is chosen: first only which agents there are, then the chosen one's servers.
    private func load() async {
        guard let inaba = session.inaba else { return }
        (found, picked) = (nil, [])
        if agent == Self.paste { return }
        var req = Inaba_V1_ListImportableMcpServersRequest()
        req.agent = agent
        switch await inaba.host(host.id).mcp.listImportableMcpServers(request: req).result {
        case .success(let r):
            if agent.isEmpty { (agents, error) = (r.agents, "") } else { found = r.servers }
        case .failure(let e):
            if agent.isEmpty { error = Problem.describe(e) } else { (found, problem) = ([], Problem.describe(e)) }
        }
    }

    /// The host reads the text, as JSON or an install link, and its message for text it cannot read is shown under it.
    private func read() async {
        guard let inaba = session.inaba else { return }
        (found, picked, pasteError, reading) = (nil, [], "", true)
        defer { reading = false }
        var req = Inaba_V1_ListImportableMcpServersRequest()
        req.text = text
        switch await inaba.host(host.id).mcp.listImportableMcpServers(request: req).result {
        case .success(let r): found = r.servers
        case .failure(let e): pasteError = Problem.describe(e)
        }
    }

    private func add() async {
        guard let inaba = session.inaba, let found else { return }
        busy = true
        defer { busy = false }
        do {
            for i in picked { _ = try await inaba.host(host.id).mcp.createMcpServer(request: found[i].server).value() }
            dismiss()
        } catch {
            problem = Problem.describe(error)
        }
    }
}

/// Finishing a local sign-in from a browser not on the host: the address it ended at, which does not load there, is
/// pasted and handed to the host, which takes the sign-in from it.
private struct McpSignInAddressView: View {
    @Environment(Session.self) private var session
    @Environment(\.dismiss) private var dismiss
    let host: Inaba_V1_Host
    let server: Inaba_V1_McpServer
    let done: () async -> Void
    @State private var address = ""
    @State private var busy = false
    @State private var error = ""

    var body: some View {
        Form {
            Section {
                TextField("Address", text: $address, prompt: Text(verbatim: "http://127.0.0.1:…/oauth/mcp/callback?code=…"), axis: .vertical)
                    .lineLimit(1...6).font(.body.monospaced())
                    .keyboardType(.URL).textInputAutocapitalization(.never).autocorrectionDisabled()
                PasteButton(payloadType: String.self) { strings in address = strings.first ?? "" }
                if !error.isEmpty { Text(verbatim: error).foregroundStyle(.red) }
            } footer: {
                Text("After you sign in to \(server.name), the browser goes to a page on 127.0.0.1 that does not load. Copy that page's whole address from the address bar and paste it here.")
            }
        }
        .navigationTitle("Paste the Address")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                if busy { ProgressView() } else {
                    ConfirmButton("Sign In") { Task { await complete() } }
                        .disabled(address.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                }
            }
        }
    }

    private func complete() async {
        guard let inaba = session.inaba else { return }
        (busy, error) = (true, "")
        defer { busy = false }
        var req = Inaba_V1_CompleteMcpServerSignInRequest()
        (req.id, req.callbackURL) = (server.id, address.trimmingCharacters(in: .whitespacesAndNewlines))
        do {
            _ = try await inaba.host(host.id).mcp.completeMcpServerSignIn(request: req).value()
            await done()
            dismiss()
        } catch {
            self.error = Problem.describe(error)
        }
    }
}

/// Adding or changing an MCP server: a command with its arguments and environment, or an address with headers; and which projects get it.
private struct McpServerEditor: View {
    let server: Inaba_V1_McpServer
    let projects: [Inaba_V1_Project]
    let host: Inaba_V1_Host
    let save: (Inaba_V1_McpServer) async throws -> Void
    let signIn: (Inaba_V1_McpServer) async -> Bool
    let signOut: (Inaba_V1_McpServer) async -> Void
    let delete: (Inaba_V1_McpServer) async -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var pasting = false
    @State private var deleting = false
    @State private var name = ""
    @State private var http = false
    @State private var command = ""
    @State private var args = ""
    @State private var env = ""
    @State private var url = ""
    @State private var headers = ""
    @State private var clientID = ""
    @State private var clientSecret = ""
    @State private var localSignIn = false
    @State private var enabled = true
    @State private var scoped: Set<String> = []
    @State private var busy = false
    @State private var problem: String?

    var body: some View {
        Form {
            Section {
                TextField("Name", text: $name).textInputAutocapitalization(.never).autocorrectionDisabled()
                Picker("Runs As", selection: $http) {
                    Text("Command").tag(false)
                    Text("Address").tag(true)
                }
                .pickerStyle(.segmented)
                Toggle("Turned On", isOn: $enabled)
            } footer: {
                Text("A command the agent starts on this host, or an address it reaches over HTTP.")
            }
            if http {
                Section {
                    TextField("Address", text: $url, prompt: Text(verbatim: "https://example.com/mcp"))
                        .keyboardType(.URL).textInputAutocapitalization(.never).autocorrectionDisabled()
                } footer: {
                    Text("Streamable HTTP. Agents that cannot use HTTP servers leave it out.")
                }
                Section("Headers") { multiline($headers, "Headers", prompt: "Authorization: Bearer …") }
                Section {
                    TextField("Client ID", text: $clientID).textInputAutocapitalization(.never).autocorrectionDisabled()
                    // Write-only: the host never sends a stored secret back, so empty keeps it, for the same client ID.
                    SecureField("Client Secret", text: $clientSecret, prompt: Text(server.oauthClientSecretSet && clientID.trimmingCharacters(in: .whitespaces) == server.oauthClientID ? "Unchanged" : "Optional"))
                } header: {
                    Text(verbatim: "OAuth")
                } footer: {
                    Text("Only for a server that cannot register inaba by itself, when signing in asks for one. Every thread on this host uses the one sign-in.")
                }
                Section {
                    Toggle("Use Local Sign-In", isOn: $localSignIn)
                } footer: {
                    Text("For a server that only lets a sign-in come back to localhost, as Atlassian's does. The sign-in comes back to this host itself; in a browser on another device it ends on a page that does not load, whose address you then paste to finish. Not used with a client ID.")
                }
            } else {
                Section("Command") {
                    TextField("Command", text: $command, prompt: Text(verbatim: "npx")).font(.body.monospaced())
                        .textInputAutocapitalization(.never).autocorrectionDisabled()
                }
                Section {
                    multiline($args, "Arguments", prompt: "-y\n@modelcontextprotocol/server-everything")
                } header: {
                    Text("Arguments")
                } footer: {
                    Text("One per line.")
                }
                Section("Environment") { multiline($env, "Environment", prompt: "KEY=value") }
            }
            signInSection
            Section {
                ForEach(projects, id: \.id) { p in
                    Button {
                        if scoped.contains(p.id) { scoped.remove(p.id) } else { scoped.insert(p.id) }
                    } label: {
                        HStack {
                            Text(verbatim: p.name).foregroundStyle(.primary)
                            Spacer()
                            if scoped.contains(p.id) { Image(systemName: "checkmark").foregroundStyle(.tint) }
                        }
                    }
                    .accessibilityAddTraits(scoped.contains(p.id) ? .isSelected : [])
                }
            } header: {
                Text("Projects")
            } footer: {
                Text("Only threads in the chosen projects get it; none chosen means every thread.")
            }
            if !server.id.isEmpty {
                Section {
                    Button("Delete MCP Server", role: .destructive) { deleting = true }
                }
            }
        }
        .navigationTitle(server.id.isEmpty ? "Add MCP Server" : "Edit MCP Server")
        .navigationDestination(isPresented: $pasting) {
            McpSignInAddressView(host: host, server: server) { dismiss() }
        }
        .confirmationDialog(Text("Delete \(server.name)?"), isPresented: $deleting, titleVisibility: .visible) {
            Button("Delete", role: .destructive) {
                Task {
                    await delete(server)
                    dismiss()
                }
            }
        } message: {
            Text("Threads stop getting it the next time their agent starts.")
        }
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                if busy { ProgressView() } else {
                    ConfirmButton("Save") { Task { await submit() } }
                        .disabled(name.trimmingCharacters(in: .whitespaces).isEmpty || (http ? url : command).trimmingCharacters(in: .whitespaces).isEmpty)
                }
            }
        }
        .onAppear(perform: take)
        .problemAlert($problem)
    }

    /// Signing in to a saved address server that asks for it: in this device's browser; with local sign-in, which
    /// comes back to the host's loopback this device cannot load, by hand, pasting the address it ended at.
    @ViewBuilder private var signInSection: some View {
        let local = server.localSignIn && server.oauthClientID.isEmpty
        switch server.signIn {
        case .signedOut, .expired:
            Section {
                if local {
                    Button("Sign In Manually…") {
                        Task { if await signIn(server) { pasting = true } }
                    }
                } else {
                    Button(server.signIn == .expired ? "Sign In Again" : "Sign In") {
                        Task { if await signIn(server) { dismiss() } }
                    }
                }
            } header: {
                Text("Sign-In")
            } footer: {
                if local {
                    Text("This server signs in through the host itself: start it from a thread, where it opens in the thread's browser. Here, the page opens in this device's browser and ends on an address that does not load; paste that address to finish.")
                }
            }
        case .signedIn:
            Section("Sign-In") {
                Button("Sign Out") {
                    Task {
                        await signOut(server)
                        dismiss()
                    }
                }
            }
        default:
            EmptyView()
        }
    }

    private func multiline(_ text: Binding<String>, _ label: LocalizedStringKey, prompt: String) -> some View {
        TextField(label, text: text, prompt: Text(verbatim: prompt), axis: .vertical)
            .lineLimit(2...8).font(.body.monospaced())
            .textInputAutocapitalization(.never).autocorrectionDisabled()
    }

    private func take() {
        let m = server
        (name, enabled, http) = (m.name, m.enabled, !m.url.isEmpty)
        (command, args, env) = (m.command, m.args.joined(separator: "\n"), HostAdmin.lines(m.env, separator: "="))
        (url, headers, clientID, localSignIn) = (m.url, HostAdmin.lines(m.headers, separator: ": "), m.oauthClientID, m.localSignIn)
        scoped = Set(m.projectIds)
    }

    private func submit() async {
        var m = server
        // Scoped ids this list does not know (it failed to load, or the project is gone) are kept: none
        // left would give the server to every thread.
        let added = projects.map(\.id).filter { scoped.contains($0) && !server.projectIds.contains($0) }
        (m.name, m.enabled, m.projectIds) = (name.trimmingCharacters(in: .whitespaces), enabled, server.projectIds.filter(scoped.contains) + added)
        if http {
            (m.url, m.headers, m.command, m.args, m.env) = (url.trimmingCharacters(in: .whitespaces), HostAdmin.pairs(headers, separator: ":"), "", [], [:])
            (m.oauthClientID, m.oauthClientSecret, m.localSignIn) = (clientID.trimmingCharacters(in: .whitespaces), clientSecret, localSignIn)
        } else {
            (m.command, m.args, m.env, m.url, m.headers) = (command.trimmingCharacters(in: .whitespaces), HostAdmin.nonEmptyLines(args), HostAdmin.pairs(env, separator: "="), "", [:])
            (m.oauthClientID, m.oauthClientSecret, m.localSignIn) = ("", "", false)
        }
        busy = true
        defer { busy = false }
        do {
            try await save(m)
            dismiss()
        } catch {
            problem = Problem.describe(error)
        }
    }
}
