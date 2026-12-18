import InabaAPI
import PhotosUI
import SwiftUI
import UIKit

/// One project's own settings, as the web UI's: its name and picture, pinning and archiving it, its folder, and removing
/// it here; what its new threads start with, its agent tools, instructions and browser each on a page of its own. Each change is saved as it is made, for everyone on the host.
struct ProjectSettingsView: View {
    @Environment(Session.self) private var session
    @Environment(\.dismiss) private var dismiss
    let host: Inaba_V1_Host
    let workspace: HostWorkspace
    /// As changed here, ahead of the host's answer, so a control does not snap back meanwhile.
    @State var project: Inaba_V1_Project
    @State private var name = ""
    @State private var photo: PhotosPickerItem?
    @State private var problem: String?
    @State private var removing = false
    @State private var modules: [Inaba_V1_Module] = []

    private var service: InabaHost? { session.inaba?.host(host.id) }
    private var defaults: Inaba_V1_NewThreadDefaults { project.newThread }
    private var provider: Inaba_V1_Provider? { workspace.providers?.first { $0.id == defaults.provider } }
    private var newName: String { name.trimmingCharacters(in: .whitespaces) }
    /// A module's page is linked only where it runs.
    private func runs(_ name: String) -> Bool { modules.contains { $0.name == name && $0.enabled && $0.error.isEmpty } }

    var body: some View {
        Form {
            Section {
                TextField("Name", text: $name)
                    .submitLabel(.done)
                    .onSubmit(rename)
                if !newName.isEmpty, newName != project.name {
                    Button("Save Name", action: rename)
                }
            } header: {
                Text("Name")
            } footer: {
                Text("What the threads list calls it, for everyone.")
            }
            Section {
                LabeledContent("Icon") { ProjectIcon(project: project) }
                PhotosPicker(selection: $photo, matching: .images) {
                    Label(project.icon.isEmpty ? "Use a Picture" : "Change Picture", systemImage: "photo")
                }
                if !project.icon.isEmpty {
                    Button("Remove Picture", role: .destructive) { change({ $0.icon = "" }) { $0.icon = "" } }
                }
            } footer: {
                Text("Without a picture, its initial on a color of its own.")
            }
            Section {
                Toggle("Pin to Top", isOn: Binding(get: { project.pinned }, set: { on in change({ $0.pinned = on }) { $0.pinned = on } }))
                Toggle("Archived", isOn: Binding(get: { project.archived }, set: { on in change({ $0.archived = on }) { $0.archived = on } }))
            } footer: {
                Text("Pinned projects come first in the threads list, for everyone. Archived ones are left out of it; All Projects still lists them.")
            }
            AutoResumeSection(host: host, projectID: project.id)
            AutoContinueSection(host: host, projectID: project.id)
            Section {
                LabeledContent("Folder") {
                    Text(verbatim: project.cwd).font(.callout.monospaced()).textSelection(.enabled).environment(\.layoutDirection, .leftToRight)
                }
                Button("Copy Path", systemImage: "doc.on.doc") { UIPasteboard.general.string = project.cwd }
            }
            // Split as the web UI's tabs are, so each part is found without scrolling past the rest.
            Section {
                NavigationLink {
                    Form {
                        Section {
                            Picker("Agent", selection: Binding(get: { defaults.provider }, set: { id in setDefaults { ($0.provider, $0.options) = (id, [:]) } })) {
                                Text("Pick Each Time").tag("")
                                ForEach(workspace.providers ?? [], id: \.id) { p in Text(verbatim: p.shownName).tag(p.id) }
                            }
                            if let provider {
                                SessionOptionRows(options: provider.options, chosen: Binding(get: { defaults.options }, set: { o in setDefaults { $0.options = o } }))
                            }
                            Picker("Start In", selection: Binding(get: { defaults.worktree }, set: { on in setDefaults { $0.worktree = on } })) {
                                Text("The Project's Folder").tag(false)
                                Text("New Worktree").tag(true)
                            }
                        } footer: {
                            Text("What a new thread here starts with; each can still be changed when starting it.")
                        }
                    }
                    .navigationTitle("New Threads")
                } label: {
                    Label("New Threads", systemImage: "plus.bubble")
                }
                let toolModules = modules.filter(\.agentTools)
                if !toolModules.isEmpty {
                    NavigationLink {
                        Form {
                            ProjectToolsSection(host: host, projectID: project.id, modules: toolModules, tools: project.tools) { t in change({ $0.tools = t }) { $0.tools = t } }
                        }
                        .navigationTitle("Agent Tools")
                    } label: {
                        Label("Agent Tools", systemImage: "wrench.and.screwdriver")
                    }
                }
                if runs("instructions") {
                    NavigationLink {
                        ProjectInstructionsView(host: host, projectID: project.id)
                    } label: {
                        Label("Instructions", systemImage: "text.quote")
                    }
                }
                if runs("agent-tools") {
                    NavigationLink {
                        Form { ReachSection(host: host, projectID: project.id) }
                            .navigationTitle("Reach Other Threads")
                    } label: {
                        Label("Reach Other Threads", systemImage: "point.3.connected.trianglepath.dotted")
                    }
                }
                if runs("browser"), host.may(.hostSettings) {
                    NavigationLink {
                        Form { ProjectBrowserSection(host: host, projectID: project.id) }
                            .navigationTitle("Browser")
                    } label: {
                        Label("Browser", systemImage: "globe")
                    }
                }
            }
            Section {
                Button("Remove Project…", systemImage: "trash", role: .destructive) { removing = true }
                    // On the button, so from iOS 26 it comes from what asked for it.
                    .confirmationDialog(Text("Remove \(project.name)?"), isPresented: $removing, titleVisibility: .visible) {
                        Button("Remove Project", role: .destructive) {
                            let p = project
                            dismiss()
                            Task { await workspace.remove(p) }
                        }
                        Button("Keep It", role: .cancel) {}
                    } message: {
                        Text("The folder and its files are not touched. Threads running in it keep running and move to Other Threads.")
                    }
            }
        }
        .navigationTitle(Text(verbatim: project.name))
        .navigationBarTitleDisplayMode(.inline)
        .onAppear { name = project.name }
        .onChange(of: photo) { _, item in Task { await usePhoto(item) } }
        .task { if workspace.providers == nil { await workspace.refreshAccount() } }
        .task {
            if let r = try? await service?.modules.listModules(request: Inaba_V1_ListModulesRequest()).value() { modules = r.modules }
        }
        .problemAlert($problem)
    }

    private func rename() {
        let n = newName
        guard !n.isEmpty, n != project.name else { return }
        change({ $0.name = n }) { $0.name = n }
    }

    private func setDefaults(_ edit: (inout Inaba_V1_NewThreadDefaults) -> Void) {
        var d = defaults
        edit(&d)
        change({ $0.newThread = d }) { $0.newThread = d }
    }

    private func usePhoto(_ item: PhotosPickerItem?) async {
        guard let item else { return }
        photo = nil
        do {
            guard let data = try await item.loadTransferable(type: Data.self), let url = Picture.dataURL(data) else { return }
            guard url.utf8.count <= 256 << 10 else { problem = String(localized: "That picture is too large even when shrunk."); return }
            change({ $0.icon = url }) { $0.icon = url }
        } catch {
            problem = Problem.describe(error)
        }
    }

    /// Shows a change at once and saves it; a failure is said, and the project goes back to what the host has.
    private func change(_ local: (inout Inaba_V1_Project) -> Void, _ request: @escaping (inout Inaba_V1_UpdateProjectRequest) -> Void) {
        local(&project)
        let id = project.id
        Task {
            guard let service else { return }
            var req = Inaba_V1_UpdateProjectRequest()
            req.projectID = id
            request(&req)
            do {
                _ = try await service.projects.updateProject(request: req).value()
                await workspace.refresh()
            } catch {
                problem = Problem.describe(error)
                await workspace.refresh()
                if let p = workspace.project(id) { (project, name) = (p, p.name) }
            }
        }
    }
}

/// Which of the tools the host gives agents this project's agents get: each module's, and each MCP server's. As the web
/// UI's, the servers are listed only to those who may see the host's settings.
private struct ProjectToolsSection: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    let projectID: String
    /// The host's modules that give agents tools.
    let modules: [Inaba_V1_Module]
    let tools: Inaba_V1_ProjectTools
    let set: (Inaba_V1_ProjectTools) -> Void
    @State private var servers: [Inaba_V1_McpServer] = []
    @State private var serversShown = true

    var body: some View {
        // A section a module, its MCP servers in it under its switch, as Settings groups a switch and what it turns
        // on: in one list, a server read as another module of the same name.
        Group {
            ForEach(Array(modules.enumerated()), id: \.element.name) { i, m in
                let moduleOn = !tools.offModules.contains(m.name)
                Section {
                    Toggle(isOn: Binding(get: { moduleOn }, set: { on in set(with { $0.offModules = toggled($0.offModules, m.name, on) }) })) {
                        Text(verbatim: m.title.isEmpty ? m.name : m.title)
                        Text(verbatim: m.description_p)
                    }
                    if m.name == "mcp" && !servers.isEmpty {
                        // Folded under the module's switch, set in when open.
                        DisclosureGroup(isExpanded: $serversShown) {
                            ForEach(servers, id: \.id) { s in
                                Toggle(isOn: Binding(get: { moduleOn && !tools.offMcpServers.contains(s.id) },
                                                     set: { on in set(with { $0.offMcpServers = toggled($0.offMcpServers, s.id, on) }) })) {
                                    Text(verbatim: s.name)
                                    Text("MCP Server: \(s.url.isEmpty ? s.command : s.url)")
                                }
                                .disabled(!moduleOn)
                            }
                        } label: {
                            LabeledContent("MCP Servers") { Text(verbatim: "\(servers.count)") }
                        }
                    }
                } footer: {
                    if i == modules.count - 1 { Text("What this project's agents get of the tools this host gives agents. A thread gets them when its agent starts.") }
                }
            }
        }
        .task { await load() }
    }

    private func with(_ edit: (inout Inaba_V1_ProjectTools) -> Void) -> Inaba_V1_ProjectTools {
        var t = tools
        edit(&t)
        return t
    }

    private func toggled(_ off: [String], _ key: String, _ on: Bool) -> [String] {
        on ? off.filter { $0 != key } : off + [key]
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        let h = inaba.host(host.id)
        // Only for those who may see the host's settings, and only with the MCP module on.
        if host.may(.hostSettings), let r = try? await h.mcp.listMcpServers(request: Inaba_V1_ListMcpServersRequest()).value() {
            servers = r.servers.filter { $0.enabled && ($0.projectIds.isEmpty || $0.projectIds.contains(projectID)) }
        }
    }
}

/// Which of the host's instructions this project's agents are told, and the project's own after them, as the web UI's.
private struct ProjectInstructionsView: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    let projectID: String
    @State private var loaded: Inaba_V1_Instructions?
    @State private var error = ""
    @State private var editing: Inaba_V1_Instruction?
    @State private var deleting: Inaba_V1_Instruction?
    @State private var problem: String?

    private var own: Inaba_V1_ProjectInstructions { loaded?.projects[projectID] ?? .init() }

    var body: some View {
        List {
            let fromHost = loaded?.host.filter(\.enabled) ?? []
            if !fromHost.isEmpty {
                Section {
                    ForEach(fromHost, id: \.id) { i in
                        Toggle(isOn: Binding(get: { !own.off.contains(i.id) }, set: { on in
                            var next = own
                            next.off = on ? next.off.filter { $0 != i.id } : next.off + [i.id]
                            Task { do { try await store(next) } catch { problem = Problem.describe(error) } }
                        })) {
                            Text(verbatim: i.name)
                            Text(verbatim: i.text).lineLimit(2)
                        }
                    }
                } header: {
                    Text("The Host's")
                }
            }
            Section {
                ForEach(own.own, id: \.id) { i in
                    InstructionRow(instruction: i, edit: { editing = i }, delete: { deleting = i }) { on in
                        var next = i
                        next.enabled = on
                        Task { do { try await put(next) } catch { problem = Problem.describe(error) } }
                    }
                }
                Button("Add Instruction", systemImage: "plus") { editing = .blank }
            } header: {
                Text("This Project's Instructions")
            } footer: {
                Text("Told only to this project's agents, after the host's, in this order.")
            }
        }
        .loading(loaded, error: error) { await load() }
        .navigationTitle("Instructions")
        .refreshable { await load() }
        .task { await load() }
        .sheet(item: Binding(get: { editing.map(EditingInstruction.init) }, set: { editing = $0?.instruction })) { e in
            SheetStack { InstructionEditor(instruction: e.instruction, footer: "Told only to this project's agents, after the host's, in this order.") { try await put($0) } }
        }
        .confirmationDialog(Text("Delete \(deleting?.name ?? "")?"), isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }), titleVisibility: .visible, presenting: deleting) { i in
            Button("Delete", role: .destructive) {
                var next = own
                next.own = next.own.filter { $0.id != i.id }
                Task { do { try await store(next) } catch { problem = Problem.describe(error) } }
            }
        } message: { _ in
            Text("Threads stop being told it the next time their agent starts.")
        }
        .problemAlert($problem)
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        switch await inaba.host(host.id).instructions.getInstructions(request: Inaba_V1_GetInstructionsRequest()).result {
        case .success(let r): (loaded, error) = (r, "")
        case .failure(let e): error = Problem.describe(e)
        }
    }

    /// Saves the project's whole; throws so an editor stays open on a failure.
    private func store(_ next: Inaba_V1_ProjectInstructions) async throws {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_SaveProjectInstructionsRequest()
        (req.projectID, req.instructions) = (projectID, next)
        loaded = try await inaba.host(host.id).instructions.saveProjectInstructions(request: req).value()
    }

    /// In place of the one with its id, or added at the end.
    private func put(_ i: Inaba_V1_Instruction) async throws {
        var next = own
        next.own = i.id.isEmpty ? next.own + [i] : next.own.map { $0.id == i.id ? i : $0 }
        try await store(next)
    }
}

/// Whose browser profile a project's threads use and their Chrome switches, kept in the host's browser settings; shown
/// only where the host has the browser module.
private struct ProjectBrowserSection: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    let projectID: String
    @State private var model = ModuleSettings<Inaba_V1_BrowserSettings>()
    /// The named profile picked; empty for the project's own.
    @State private var profile = ""
    @State private var flags = ""
    @State private var resetting = false

    var body: some View {
        Group {
            if let s = model.value {
                Section {
                    // Keyed apart from the person's Profile: a browser profile is プロファイル/配置文件, a person's プロフィール/个人资料.
                    Picker(String(localized: "projectBrowser.profile", defaultValue: "Profile"), selection: Binding(get: { profile }, set: { p in
                        profile = p
                        Task { await store() }
                    })) {
                        Text("This Project's Own").tag("")
                        ForEach(s.profiles, id: \.self) { p in Text(verbatim: p).tag(p) }
                    }
                    TextField("Chrome Switches", text: $flags, prompt: Text(verbatim: "--proxy-server=http://127.0.0.1:8080"), axis: .vertical)
                        .font(.body.monospaced()).textInputAutocapitalization(.never).autocorrectionDisabled()
                        .lineLimit(2...6)
                    Button("Save") { Task { await store() } }
                    // A named profile is shared, so it is reset or deleted in the host's settings, where its other projects show.
                    if profile.isEmpty {
                        Button("Reset Profile", role: .destructive) { resetting = true }
                    }
                } header: {
                    Text("Browser")
                } footer: {
                    Text("Whose logins this project's threads use: its own, or a profile made in the host's browser settings, shared with every project that picks it. Switches go one per line, used instead of the host's of the same name.")
                }
                .disabled(model.saving)
            }
        }
        .task { await load() }
        .confirmationDialog(Text("Reset \(String(localized: "this project's profile"))?"), isPresented: $resetting, titleVisibility: .visible) {
            Button("Reset", role: .destructive) { Task { await reset() } }
        } message: {
            Text("Its browser stops, and its cookies, logins and storage are deleted. The next browser to use it starts empty.")
        }
        .problemAlert($model.problem)
    }

    private func take() {
        let own = model.value?.projects[projectID]
        profile = own?.profile ?? ""
        flags = HostAdmin.showFlags(own?.flags ?? [])
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        let b = inaba.host(host.id).browser
        await model.load { await b.getBrowserSettings(request: Inaba_V1_GetBrowserSettingsRequest()) }
        take()
    }

    private func store() async {
        guard let inaba = session.inaba, var next = model.value else { return }
        let b = inaba.host(host.id).browser
        next.projects[projectID] = projectBrowserEntry(profile: profile, flags: HostAdmin.nonEmptyLines(flags))
        await model.save { [next] in await b.saveBrowserSettings(request: next) }
        take()
    }

    private func reset() async {
        guard let inaba = session.inaba else { return }
        let b = inaba.host(host.id).browser
        var req = Inaba_V1_DeleteBrowserProfileRequest()
        req.projectID = projectID
        await model.save { [req] in await b.deleteBrowserProfile(request: req) }
    }
}
