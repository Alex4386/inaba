import InabaAPI
import SwiftUI

/// The MCP servers a host gives its threads' agents, on top of their own.
struct McpServersView: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    @State private var servers: [Inaba_V1_McpServer]?
    @State private var projects: [Inaba_V1_Project] = []
    @State private var error = ""
    @State private var editing: Inaba_V1_McpServer?
    @State private var deleting: Inaba_V1_McpServer?
    @State private var problem: String?

    var body: some View {
        List {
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
            if servers?.isEmpty == true {
                ContentUnavailableView {
                    Label("No MCP Servers", systemImage: "server.rack")
                } actions: {
                    Button("Add MCP Server") { editing = Self.blank }
                }
            }
        }
        .loading(servers, error: error) { await load() }
        .navigationTitle("MCP Servers")
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button("Add MCP Server", systemImage: "plus") { editing = Self.blank }.keyboardShortcut("n")
            }
        }
        .refreshable { await load() }
        .task { await load() }
        .sheet(item: Binding(get: { editing.map(Editing.init) }, set: { editing = $0?.server })) { e in
            SheetStack { McpServerEditor(server: e.server, projects: projects) { try await save($0) } }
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
        m.projectIds.isEmpty ? String(localized: "Every thread") : m.projectIds.map { id in projects.first { $0.id == id }?.name ?? id }.joined(separator: ", ")
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        let h = inaba.host(host.id)
        switch await h.mcp.listMcpServers(request: Inaba_V1_ListMcpServersRequest()).result {
        case .success(let r): (servers, error) = (r.servers, "")
        case .failure(let e): error = Problem.describe(e)
        }
        if let r = try? await h.projects.listProjects(request: Inaba_V1_ListProjectsRequest()).value() { projects = r.projects }
    }

    /// Saves a server, new or changed; throws so the editor stays open on a failure.
    private func save(_ m: Inaba_V1_McpServer) async throws {
        guard let inaba = session.inaba else { return }
        let mcp = inaba.host(host.id).mcp
        _ = try await (m.id.isEmpty ? mcp.createMcpServer(request: m) : mcp.updateMcpServer(request: m)).value()
        await load()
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

/// Adding or changing an MCP server: a command with its arguments and environment, or an address with headers; and which projects get it.
private struct McpServerEditor: View {
    let server: Inaba_V1_McpServer
    let projects: [Inaba_V1_Project]
    let save: (Inaba_V1_McpServer) async throws -> Void
    @Environment(\.dismiss) private var dismiss
    @State private var name = ""
    @State private var http = false
    @State private var command = ""
    @State private var args = ""
    @State private var env = ""
    @State private var url = ""
    @State private var headers = ""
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
        }
        .navigationTitle(server.id.isEmpty ? "Add MCP Server" : "Edit MCP Server")
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                if busy { ProgressView() } else {
                    Button("Save") { Task { await submit() } }
                        .disabled(name.trimmingCharacters(in: .whitespaces).isEmpty || (http ? url : command).trimmingCharacters(in: .whitespaces).isEmpty)
                }
            }
        }
        .onAppear(perform: take)
        .problemAlert($problem)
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
        (url, headers) = (m.url, HostAdmin.lines(m.headers, separator: ": "))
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
        } else {
            (m.command, m.args, m.env, m.url, m.headers) = (command.trimmingCharacters(in: .whitespaces), HostAdmin.nonEmptyLines(args), HostAdmin.pairs(env, separator: "="), "", [:])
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
