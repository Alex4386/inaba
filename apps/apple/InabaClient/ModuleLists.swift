import SwiftUI

// MARK: - MCP servers

/// The MCP servers the host gives its threads' agents, as the web UI and Inaba Yoke list them: each turned on and
/// off here, edited in a sheet. A project can still go without one in its own settings.
struct McpServersSection: View {
    @Environment(Host.self) private var host
    @State private var servers: [Inaba_V1_McpServer] = []
    @State private var projects: [Inaba_V1_Project] = []
    @State private var editing: Inaba_V1_McpServer?
    @State private var importing = false
    @State private var error = ""
    /// nil on a host from before the setting, which then shows none.
    @State private var settings: Inaba_V1_McpSettings?

    var body: some View {
        Section {
            if let settings {
                Toggle(isOn: Binding(get: { settings.agentsSetUp }, set: { on in Task { await run { try await allowAgents(on) } } })) {
                    Text("Allow Agents to Set Up MCP Servers")
                    Text("Agents can add MCP servers to this host and open their sign-in in the thread's browser, when someone who can change this host's settings asks them to.")
                }
                .toggleStyle(.switch)
            }
            ForEach(servers, id: \.id) { m in
                HStack {
                    Label {
                        Text(verbatim: m.name)
                        Text(verbatim: m.url.isEmpty ? ([m.command] + m.args).joined(separator: " ") : m.url).lineLimit(1)
                        Text(verbatim: scope(m))
                    } icon: { RowIcon(symbol: m.url.isEmpty ? "terminal" : "globe", tint: m.enabled ? .accentColor : .gray) }
                    Spacer()
                    switch m.signIn {
                    case .signedOut: Button("Sign In…") { Task { await run { try await signIn(m) } } }
                    case .expired: Button("Sign In Again…") { Task { await run { try await signIn(m) } } }
                    case .signedIn: Button("Sign Out") { Task { await run { try await signOut(m) } } }
                    default: EmptyView()
                    }
                    Button("Edit…") { editing = m }
                    Toggle("", isOn: Binding(get: { m.enabled }, set: { on in
                        var next = m
                        next.enabled = on
                        Task { await run { try await save(next) } }
                    }))
                    .labelsHidden().toggleStyle(.switch)
                }
            }
            if servers.isEmpty { Text("No MCP Servers").foregroundStyle(.secondary) }
            if !error.isEmpty { Text(error).foregroundStyle(.red).textSelection(.enabled) }
            // At the group's foot, as System Settings puts its add buttons.
            HStack {
                Spacer()
                Button("Import from Other Agents…") { importing = true }
                Button("Add MCP Server…") {
                    var m = Inaba_V1_McpServer()
                    m.enabled = true
                    editing = m
                }
            }
        } header: {
            Text("MCP Servers")
        } footer: {
            Text("Given to the agents of this host's threads on top of their own, when their agent starts. A project can go without one in its settings.")
        }
        .task { await load() }
        // A sign-in finishes in the browser, which says nothing back: coming back from it shows how it went.
        .onReceive(NotificationCenter.default.publisher(for: NSApplication.didBecomeActiveNotification)) { _ in Task { await load() } }
        .sheet(item: Binding(get: { editing.map(EditingServer.init) }, set: { editing = $0?.server })) { e in
            McpServerEditor(server: e.server, projects: projects, save: save, remove: remove)
        }
        .sheet(isPresented: $importing, onDismiss: { Task { await load() } }) {
            ImportMcpServers(have: servers, projects: projects)
        }
    }

    private struct EditingServer: Identifiable {
        let server: Inaba_V1_McpServer
        var id: String { server.id.isEmpty ? "\u{0}new" : server.id }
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

    /// Opens the server's sign-in page in the browser; its callback comes back to this host through the inaba server it is
    /// signed in to, or, with Use Local Sign-In, straight to this host's loopback, which this Mac's browser reaches.
    private func signIn(_ m: Inaba_V1_McpServer) async throws {
        let local = m.localSignIn && m.oauthClientID.isEmpty
        let server = (host.status.server.isEmpty ? host.serverURL : host.status.server).trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        // shortcut: the host's id is read from its sign-in file, as the host does not report it; move to EmbedStatus if it ever does.
        struct Credentials: Decodable { let hostId: String }
        let id = (try? JSONDecoder().decode(Credentials.self, from: Data(contentsOf: host.dataDir.appendingPathComponent("credentials.json"))))?.hostId ?? ""
        guard local || (!server.isEmpty && !id.isEmpty) else { throw CocoaError(.featureUnsupported, userInfo: [NSLocalizedDescriptionKey: String(localized: "Signing in to an MCP server needs this Mac signed in to an inaba server.")]) }
        var req = Inaba_V1_BeginMcpServerSignInRequest()
        req.id = m.id
        if !server.isEmpty, !id.isEmpty { req.redirectUri = "\(server)/oauth/mcp/\(id)/callback" }
        let r = try await host.rpc("/inaba.v1.McpService/BeginMcpServerSignIn", req, as: Inaba_V1_BeginMcpServerSignInResponse.self)
        if let url = URL(string: r.authorizationURL) { NSWorkspace.shared.open(url) }
    }

    private func signOut(_ m: Inaba_V1_McpServer) async throws {
        var req = Inaba_V1_SignOutMcpServerRequest()
        req.id = m.id
        _ = try await host.rpc("/inaba.v1.McpService/SignOutMcpServer", req, as: Inaba_V1_SignOutMcpServerResponse.self)
        await load()
    }

    private func load() async {
        await run {
            servers = try await host.rpc("/inaba.v1.McpService/ListMcpServers", Inaba_V1_ListMcpServersRequest(), as: Inaba_V1_ListMcpServersResponse.self).servers
        }
        projects = (try? await host.rpc("/inaba.v1.ProjectService/ListProjects", Inaba_V1_ListProjectsRequest(), as: Inaba_V1_ListProjectsResponse.self).projects) ?? []
        settings = try? await host.rpc("/inaba.v1.McpService/GetMcpSettings", Inaba_V1_GetMcpSettingsRequest(), as: Inaba_V1_McpSettings.self)
    }

    private func allowAgents(_ on: Bool) async throws {
        guard var next = settings else { return }
        next.agentsSetUp = on
        settings = try await host.rpc("/inaba.v1.McpService/SaveMcpSettings", next, as: Inaba_V1_McpSettings.self)
    }

    /// Saves one, new or changed, and reads the list again; throws so the editor stays open on a failure.
    private func save(_ m: Inaba_V1_McpServer) async throws {
        _ = try await host.rpc(m.id.isEmpty ? "/inaba.v1.McpService/CreateMcpServer" : "/inaba.v1.McpService/UpdateMcpServer", m, as: Inaba_V1_McpServer.self)
        await load()
        // The host asks an address server whether it wants a sign-in after it is saved; one look later shows the answer.
        if servers.contains(where: { !$0.url.isEmpty && $0.signIn == .unspecified }) {
            Task {
                try? await Task.sleep(for: .seconds(3))
                await load()
            }
        }
    }

    private func remove(_ m: Inaba_V1_McpServer) async throws {
        var req = Inaba_V1_DeleteMcpServerRequest()
        req.id = m.id
        _ = try await host.rpc("/inaba.v1.McpService/DeleteMcpServer", req, as: Inaba_V1_DeleteMcpServerResponse.self)
        await load()
    }

    private func run(_ f: () async throws -> Void) async {
        do {
            try await f()
            error = ""
        } catch {
            self.error = error.localizedDescription
        }
    }
}

/// Other agents' MCP servers on the host, or those in pasted text, each picked to add as it is, as the web UI's.
private struct ImportMcpServers: View {
    /// The picker's tag for pasting, which no agent's name is.
    private static let paste = "\u{0}paste"
    @Environment(Host.self) private var host
    @Environment(\.dismiss) private var dismiss
    let have: [Inaba_V1_McpServer]
    let projects: [Inaba_V1_Project]
    @State private var agents: [String]?
    @State private var agent = ""
    @State private var found: [Inaba_V1_ImportableMcpServer]?
    @State private var text = ""
    @State private var picked: [Int] = []
    @State private var busy = false
    @State private var error = ""

    var body: some View {
        VStack(spacing: 0) {
            Form {
                Section {
                    if let agents {
                        Picker("Agent", selection: $agent) {
                            Text("Choose an Agent").tag("")
                            ForEach(agents, id: \.self) { Text(verbatim: $0).tag($0) }
                            Divider()
                            Text("Pasted Text").tag(Self.paste)
                        }
                        .disabled(busy)
                    } else {
                        ProgressView()
                    }
                } header: {
                    Text("Import MCP Servers")
                } footer: {
                    if agent != Self.paste {
                        Text("MCP servers set up in another agent on this host, in its own settings and in this host's projects' folders: choose the agent, then the servers. Each is added as it is, with its environment and headers.")
                    }
                }
                if agent == Self.paste {
                    Section {
                        TextEditor(text: $text).font(.body.monospaced()).frame(minHeight: 120).labelsHidden()
                        Button("Find Servers") { Task { await read() } }
                            .disabled(busy || text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
                    } footer: {
                        Text("Paste JSON from a server's docs, or an Add to Cursor / VS Code link.")
                    }
                }
                if !agent.isEmpty && (agent != Self.paste || found != nil) {
                Section {
                    if let found {
                        if found.isEmpty {
                            if agent == Self.paste {
                                Text("The text has no MCP server inaba can add.").foregroundStyle(.secondary)
                            } else {
                                Text("\(agent) has no MCP server inaba can add.").foregroundStyle(.secondary)
                            }
                        }
                        ForEach(Array(found.enumerated()), id: \.offset) { i, f in
                            Toggle(isOn: Binding(get: { picked.contains(i) }, set: { on in
                                if on { picked.append(i) } else { picked.removeAll { $0 == i } }
                            })) {
                                Text(verbatim: f.server.name)
                                Text(verbatim: f.server.url.isEmpty ? ([f.server.command] + f.server.args).joined(separator: " ") : f.server.url).lineLimit(1)
                                Text(verbatim: detail(f))
                            }
                            .toggleStyle(.checkbox)
                            .disabled(busy || taken(i))
                            .help(f.paths.joined(separator: "\n"))
                        }
                    } else {
                        ProgressView()
                    }
                }
                }
                if !error.isEmpty {
                    Section { Text(error).foregroundStyle(.red).textSelection(.enabled) }
                }
            }
            .formStyle(.grouped)
            HStack {
                Spacer()
                if busy { ProgressView().controlSize(.small) }
                Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
                Button("Add") { Task { await add() } }
                    .keyboardShortcut(.defaultAction)
                    .disabled(busy || picked.isEmpty)
            }
            .padding(16)
        }
        .frame(width: 560, height: 560)
        // Nothing is read until an agent is chosen: first only which agents there are.
        .task(id: agent) {
            (found, picked, error) = (nil, [], "")
            if agent == Self.paste { return }
            var req = Inaba_V1_ListImportableMcpServersRequest()
            req.agent = agent
            do {
                let r = try await host.rpc("/inaba.v1.McpService/ListImportableMcpServers", req, as: Inaba_V1_ListImportableMcpServersResponse.self)
                if agent.isEmpty { agents = r.agents } else { found = r.servers }
            } catch {
                if agent.isEmpty { agents = [] } else { found = [] }
                self.error = error.localizedDescription
            }
        }
    }

    /// The servers in the pasted text, in place of any agent's.
    private func read() async {
        (found, picked, error) = (nil, [], "")
        busy = true
        defer { busy = false }
        var req = Inaba_V1_ListImportableMcpServersRequest()
        req.text = text
        do {
            found = try await host.rpc("/inaba.v1.McpService/ListImportableMcpServers", req, as: Inaba_V1_ListImportableMcpServersResponse.self).servers
        } catch {
            self.error = error.localizedDescription
        }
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

    private func add() async {
        guard let found else { return }
        busy = true
        defer { busy = false }
        do {
            for i in picked { _ = try await host.rpc("/inaba.v1.McpService/CreateMcpServer", found[i].server, as: Inaba_V1_McpServer.self) }
            dismiss()
        } catch {
            self.error = error.localizedDescription
        }
    }
}

/// Adding or changing an MCP server: a command with its arguments and environment, or an address with headers; and which projects get it.
private struct McpServerEditor: View {
    let server: Inaba_V1_McpServer
    let projects: [Inaba_V1_Project]
    let save: (Inaba_V1_McpServer) async throws -> Void
    let remove: (Inaba_V1_McpServer) async throws -> Void
    @Environment(\.dismiss) private var dismiss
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
    @State private var scoped: Set<String> = []
    @State private var busy = false
    @State private var removing = false
    @State private var error = ""

    var body: some View {
        VStack(spacing: 0) {
            Form {
                Section {
                    TextField("Name", text: $name)
                    Picker("Runs As", selection: $http) {
                        Text("Command").tag(false)
                        Text("Address").tag(true)
                    }
                    .pickerStyle(.segmented)
                } footer: {
                    Text("A command the agent starts on this host, or an address it reaches over HTTP.")
                }
                if http {
                    Section {
                        TextField("Address", text: $url, prompt: Text(verbatim: "https://example.com/mcp"))
                        lines("Headers", $headers, prompt: "Authorization: Bearer …")
                    } footer: {
                        Text("Streamable HTTP. Agents that cannot use HTTP servers leave it out.")
                    }
                    Section {
                        TextField("Client ID", text: $clientID)
                        // Write-only: the host never sends a stored secret back, so empty keeps it, for the same client ID.
                        SecureField("Client Secret", text: $clientSecret, prompt: Text(server.oauthClientSecretSet && clientID.trimmingCharacters(in: .whitespaces) == server.oauthClientID ? "Unchanged" : "Optional"))
                    } header: {
                        Text(verbatim: "OAuth")
                    } footer: {
                        Text("Only for a server that cannot register inaba by itself, when signing in asks for one. Every thread on this host uses the one sign-in.")
                    }
                    Section {
                        Toggle("Use Local Sign-In", isOn: $localSignIn).toggleStyle(.checkbox)
                    } footer: {
                        Text("For a server that accepts only a local address to come back to after signing in, as Atlassian's does. Signing in opens in this Mac's browser and finishes by itself. Not used with a client ID.")
                    }
                } else {
                    Section {
                        TextField("Command", text: $command, prompt: Text(verbatim: "npx")).font(.body.monospaced())
                        lines("Arguments", $args, prompt: "-y\n@modelcontextprotocol/server-everything")
                        lines("Environment", $env, prompt: "KEY=value")
                    } footer: {
                        Text("Arguments one per line.")
                    }
                }
                if !projects.isEmpty {
                    Section {
                        ForEach(projects, id: \.id) { p in
                            Toggle(p.name, isOn: Binding(get: { scoped.contains(p.id) }, set: { on in
                                if on { scoped.insert(p.id) } else { scoped.remove(p.id) }
                            }))
                        }
                    } header: {
                        Text("Projects")
                    } footer: {
                        Text("Only threads in the chosen projects get it; none chosen means every thread.")
                    }
                }
                if !error.isEmpty {
                    Section { Text(error).foregroundStyle(.red).textSelection(.enabled) }
                }
            }
            .formStyle(.grouped)
            HStack {
                if !server.id.isEmpty {
                    Button("Remove…", role: .destructive) { removing = true }
                }
                Spacer()
                if busy { ProgressView().controlSize(.small) }
                Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
                Button(server.id.isEmpty ? "Add" : "Save") { Task { await submit() } }
                    .keyboardShortcut(.defaultAction)
                    .disabled(busy || name.trimmingCharacters(in: .whitespaces).isEmpty || (http ? url : command).trimmingCharacters(in: .whitespaces).isEmpty)
            }
            .padding(16)
        }
        .frame(width: 560, height: 600)
        .onAppear(perform: take)
        .confirmationDialog("Remove \(server.name)?", isPresented: $removing) {
            Button("Remove", role: .destructive) { Task { await act { try await remove(server) } } }
        } message: {
            Text("Threads stop getting it the next time their agent starts.")
        }
    }

    private func lines(_ label: LocalizedStringKey, _ text: Binding<String>, prompt: String) -> some View {
        TextField(label, text: text, prompt: Text(verbatim: prompt), axis: .vertical)
            .lineLimit(2...8).font(.body.monospaced())
    }

    private func take() {
        let m = server
        (name, http, command, args, url, clientID) = (m.name, !m.url.isEmpty, m.command, m.args.joined(separator: "\n"), m.url, m.oauthClientID)
        env = m.env.sorted { $0.key < $1.key }.map { "\($0.key)=\($0.value)" }.joined(separator: "\n")
        headers = m.headers.sorted { $0.key < $1.key }.map { "\($0.key): \($0.value)" }.joined(separator: "\n")
        scoped = Set(m.projectIds)
        localSignIn = m.localSignIn
    }

    private func submit() async {
        var m = server
        // Scoped ids this list does not know (it failed to load, or the project is gone) are kept: none
        // left would give the server to every thread.
        let added = projects.map(\.id).filter { scoped.contains($0) && !server.projectIds.contains($0) }
        m.projectIds = server.projectIds.filter(scoped.contains) + added
        m.name = name.trimmingCharacters(in: .whitespaces)
        if http {
            (m.url, m.headers, m.command, m.args, m.env) = (url.trimmingCharacters(in: .whitespaces), Self.pairs(headers, ":"), "", [], [:])
            (m.oauthClientID, m.oauthClientSecret, m.localSignIn) = (clientID.trimmingCharacters(in: .whitespaces), clientSecret, localSignIn)
        } else {
            let a = args.split(whereSeparator: \.isNewline).map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
            (m.command, m.args, m.env, m.url, m.headers) = (command.trimmingCharacters(in: .whitespaces), a, Self.pairs(env, "="), "", [:])
            (m.oauthClientID, m.oauthClientSecret, m.localSignIn) = ("", "", false)
        }
        await act { try await save(m) }
    }

    private func act(_ f: () async throws -> Void) async {
        busy = true
        defer { busy = false }
        do {
            try await f()
            dismiss()
        } catch {
            self.error = error.localizedDescription
        }
    }

    /// "KEY=value" or "Name: value" lines to a map; a line without the separator is a key with no value.
    private static func pairs(_ text: String, _ separator: Character) -> [String: String] {
        var out: [String: String] = [:]
        for line in text.split(whereSeparator: \.isNewline) {
            let parts = line.split(separator: separator, maxSplits: 1)
            let key = parts.first.map { $0.trimmingCharacters(in: .whitespaces) } ?? ""
            if !key.isEmpty { out[key] = parts.count > 1 ? parts[1].trimmingCharacters(in: .whitespaces) : "" }
        }
        return out
    }
}

// MARK: - Instructions

/// The host's instructions to its threads' agents, for every project, as the web UI and Inaba Yoke list them: each turned
/// on and off here, edited in a sheet, saved whole. A project goes without some, and adds its own, in its settings.
struct InstructionsSection: View {
    @Environment(Host.self) private var host
    @State private var items: [Inaba_V1_Instruction] = []
    @State private var editing: Inaba_V1_Instruction?
    @State private var error = ""

    var body: some View {
        Section {
            ForEach(items, id: \.id) { i in
                HStack {
                    Label {
                        Text(verbatim: i.name)
                        Text(verbatim: i.text).lineLimit(2)
                    } icon: { RowIcon(symbol: "text.quote", tint: i.enabled ? .accentColor : .gray) }
                    Spacer()
                    Button("Edit…") { editing = i }
                    Toggle("", isOn: Binding(get: { i.enabled }, set: { on in
                        var next = i
                        next.enabled = on
                        Task { await run { try await put(next) } }
                    }))
                    .labelsHidden().toggleStyle(.switch)
                }
            }
            if items.isEmpty { Text("No Instructions").foregroundStyle(.secondary) }
            if !error.isEmpty { Text(error).foregroundStyle(.red).textSelection(.enabled) }
            HStack {
                Spacer()
                Button("Add Instruction…") {
                    var i = Inaba_V1_Instruction()
                    i.enabled = true
                    editing = i
                }
            }
        } header: {
            Text("Instructions")
        } footer: {
            Text("Told to the agents of every project, in this order, when their agent starts; a project can go without some and add its own in its settings.")
        }
        .task { await run { items = try await host.rpc("/inaba.v1.InstructionService/GetInstructions", Inaba_V1_GetInstructionsRequest(), as: Inaba_V1_Instructions.self).host } }
        .sheet(item: Binding(get: { editing.map(EditingInstruction.init) }, set: { editing = $0?.instruction })) { e in
            InstructionEditor(instruction: e.instruction, save: put) { i in try await save(items.filter { $0.id != i.id }) }
        }
    }

    private struct EditingInstruction: Identifiable {
        let instruction: Inaba_V1_Instruction
        var id: String { instruction.id.isEmpty ? "\u{0}new" : instruction.id }
    }

    /// Saves the host's items whole; throws so the editor stays open on a failure.
    private func save(_ next: [Inaba_V1_Instruction]) async throws {
        var req = Inaba_V1_SaveHostInstructionsRequest()
        req.host = next
        items = try await host.rpc("/inaba.v1.InstructionService/SaveHostInstructions", req, as: Inaba_V1_Instructions.self).host
    }

    /// In place of the one with its id, or added at the end.
    private func put(_ i: Inaba_V1_Instruction) async throws {
        try await save(i.id.isEmpty ? items + [i] : items.map { $0.id == i.id ? i : $0 })
    }

    private func run(_ f: () async throws -> Void) async {
        do {
            try await f()
            error = ""
        } catch {
            self.error = error.localizedDescription
        }
    }
}

private struct InstructionEditor: View {
    let instruction: Inaba_V1_Instruction
    let save: (Inaba_V1_Instruction) async throws -> Void
    let remove: (Inaba_V1_Instruction) async throws -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var text = ""
    @State private var busy = false
    @State private var removing = false
    @State private var error = ""

    var body: some View {
        VStack(spacing: 0) {
            Form {
                Section {
                    TextField("Name", text: $name)
                } footer: {
                    Text("Told to the agents of every project that does not go without it.")
                }
                Section("What the Agent Is Told") {
                    TextEditor(text: $text).font(.body).frame(minHeight: 260).labelsHidden()
                }
                if !error.isEmpty {
                    Section { Text(error).foregroundStyle(.red).textSelection(.enabled) }
                }
            }
            .formStyle(.grouped)
            HStack {
                if !instruction.id.isEmpty {
                    Button("Remove…", role: .destructive) { removing = true }
                }
                Spacer()
                if busy { ProgressView().controlSize(.small) }
                Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
                Button(instruction.id.isEmpty ? "Add" : "Save") {
                    var i = instruction
                    (i.name, i.text) = (name, text)
                    Task { await act { try await save(i) } }
                }
                .keyboardShortcut(.defaultAction)
                .disabled(busy || name.trimmingCharacters(in: .whitespaces).isEmpty || text.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }
            .padding(16)
        }
        .frame(width: 560, height: 520)
        .onAppear { (name, text) = (instruction.name, instruction.text) }
        .confirmationDialog("Remove \(instruction.name)?", isPresented: $removing) {
            Button("Remove", role: .destructive) { Task { await act { try await remove(instruction) } } }
        } message: {
            Text("Threads stop being told it the next time their agent starts.")
        }
    }

    private func act(_ f: () async throws -> Void) async {
        busy = true
        defer { busy = false }
        do {
            try await f()
            dismiss()
        } catch {
            self.error = error.localizedDescription
        }
    }
}
