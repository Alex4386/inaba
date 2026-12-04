import ServiceManagement
import SwiftUI

/// ⌘, : macOS's own settings window, as System Settings draws it: a tab per part in the toolbar, each a
/// grouped form of sections. How the host is doing day to day is the dashboard's.
struct SettingsView: View {
    @Environment(Host.self) private var host
    @State private var settings = HostSettings()
    @AppStorage(SettingsTab.key) private var tab = SettingsTab.account

    var body: some View {
        TabView(selection: $tab) {
            Tab("Account", systemImage: "person.crop.circle", value: .account) { AccountSettings() }
            Tab("General", systemImage: "gearshape", value: .general) { GeneralSettings() }
            Tab("Agents", systemImage: "sparkles", value: .agents) { AgentsSettings() }
            Tab("Modules", systemImage: "square.grid.2x2", value: .modules) { ModulesSettings() }
            Tab("Developers", systemImage: "hammer", value: .developers) { DevelopersSettings() }
        }
        .frame(width: 620)
        .environment(settings)
        // What the host has set, read again whenever it comes up: here or the CLI's.
        .task(id: host.status.state == .running) { await settings.load() }
        // Open with the setup or the dashboard, it keeps the app in the Dock after they close: until it closes too.
        .onDisappear { leaveDock() }
    }
}

/// The Settings window's tabs, kept as the one last open; what opens Settings for one thing sets it first.
enum SettingsTab: String {
    case account, general, agents, modules, developers
    static let key = "settings.tab"
    /// The module the Modules tab shows, by name.
    static let moduleKey = "settings.module"
}

// MARK: - The host's own settings, through its API

/// The host's settings the window shows, as the host has them. Each change is saved at once, and what
/// the host keeps comes back.
@MainActor @Observable
final class HostSettings {
    var modules: [Inaba_V1_Module] = []
    var providers: [Inaba_V1_ProviderConfig] = []
    var providersFile = ""
    var desktop: Inaba_V1_DesktopSettings?
    var browser: Inaba_V1_BrowserSettings?
    var devices: Inaba_V1_DevicesSettings?
    var error = ""
    var checking = false

    private var host: Host { .shared }

    func load() async {
        guard host.status.state == .running else { return }
        await run {
            self.modules = try await self.host.rpc("/inaba.v1.ModuleService/ListModules", Inaba_V1_ListModulesRequest(), as: Inaba_V1_ListModulesResponse.self).modules
            let p = try await self.host.rpc("/inaba.v1.ProviderConfigService/ListProviderConfigs", Inaba_V1_ListProviderConfigsRequest(), as: Inaba_V1_ListProviderConfigsResponse.self)
            (self.providers, self.providersFile) = (p.configs, p.path)
        }
        host.desktopOn = on("desktop")
        // A module that is off serves no settings: nil hides them.
        desktop = on("desktop") ? try? await host.rpc("/inaba.v1.DesktopService/GetDesktopSettings", Inaba_V1_GetDesktopSettingsRequest()) : nil
        browser = on("browser") ? try? await host.rpc("/inaba.v1.BrowserService/GetBrowserSettings", Inaba_V1_GetBrowserSettingsRequest()) : nil
        devices = on("devices") ? try? await host.rpc("/inaba.v1.DevicesService/GetDevicesSettings", Inaba_V1_GetDevicesSettingsRequest()) : nil
    }

    func on(_ module: String) -> Bool { modules.first { $0.name == module }?.enabled == true }

    func setModule(_ name: String, _ enabled: Bool) async {
        var req = Inaba_V1_SetModuleRequest()
        (req.name, req.enabled) = (name, enabled)
        await run { _ = try await self.host.rpc("/inaba.v1.ModuleService/SetModule", req, as: Inaba_V1_Module.self) }
        await load()
    }

    func save(_ config: Inaba_V1_ProviderConfig) async {
        await run { try await self.store(config) }
    }

    /// Saves an agent, new or not, and reads the list again; what went wrong is the caller's to show.
    func store(_ config: Inaba_V1_ProviderConfig) async throws {
        var req = Inaba_V1_SaveProviderConfigRequest()
        req.config = config
        _ = try await host.rpc("/inaba.v1.ProviderConfigService/SaveProviderConfig", req, as: Inaba_V1_ProviderConfig.self)
        try await reloadProviders()
    }

    func remove(_ id: String) async throws {
        var req = Inaba_V1_DeleteProviderConfigRequest()
        req.id = id
        _ = try await host.rpc("/inaba.v1.ProviderConfigService/DeleteProviderConfig", req, as: Inaba_V1_DeleteProviderConfigResponse.self)
        try await reloadProviders()
    }

    private func reloadProviders() async throws {
        let p = try await host.rpc("/inaba.v1.ProviderConfigService/ListProviderConfigs", Inaba_V1_ListProviderConfigsRequest(), as: Inaba_V1_ListProviderConfigsResponse.self)
        (providers, providersFile) = (p.configs, p.path)
    }

    /// The agents to add one from, as the host lists them with the ids they would take; none from a host that cannot say, leaving "Other…".
    var registry: [Inaba_V1_AcpAgent] = []
    func loadRegistry() async {
        guard host.status.state == .running else { return }
        registry = (try? await host.rpc("/inaba.v1.ProviderConfigService/ListAcpAgents", Inaba_V1_ListAcpAgentsRequest(), as: Inaba_V1_ListAcpAgentsResponse.self).agents) ?? []
    }

    func checkProviders() async {
        checking = true
        defer { checking = false }
        await run {
            self.providers = try await self.host.rpc("/inaba.v1.ProviderConfigService/CheckProviders", Inaba_V1_CheckProvidersRequest(), as: Inaba_V1_ListProviderConfigsResponse.self).configs
        }
    }

    func save(_ s: Inaba_V1_DesktopSettings) async {
        await run { self.desktop = try await self.host.rpc("/inaba.v1.DesktopService/SaveDesktopSettings", s) }
    }

    func save(_ s: Inaba_V1_BrowserSettings) async {
        await run { self.browser = try await self.host.rpc("/inaba.v1.BrowserService/SaveBrowserSettings", s) }
    }

    func resetProfile(_ name: String) async {
        var req = Inaba_V1_DeleteBrowserProfileRequest()
        req.profile = name
        await run { self.browser = try await self.host.rpc("/inaba.v1.BrowserService/DeleteBrowserProfile", req) }
    }

    func save(_ s: Inaba_V1_DevicesSettings) async {
        await run { self.devices = try await self.host.rpc("/inaba.v1.DevicesService/SaveDevicesSettings", s) }
    }

    /// Runs a call, keeping what went wrong to show.
    private func run(_ f: () async throws -> Void) async {
        do {
            try await f()
            error = ""
        } catch {
            self.error = error.localizedDescription
        }
    }
}

// MARK: - Account

struct AccountSettings: View {
    @Environment(Host.self) private var host
    @Environment(\.openWindow) private var openWindow

    var body: some View {
        let st = host.status
        Form {
            Section {
                HStack(spacing: 14) {
                    Badge(host: st, size: 44)
                    VStack(alignment: .leading, spacing: 2) {
                        Text(st.hostName.isEmpty ? String(localized: "This Mac") : st.hostName).font(.headline)
                        Text(st.title).foregroundStyle(.secondary)
                    }
                    Spacer()
                    Button(host.running ? (st.attached ? "Let Go" : "Stop") : "Start") { host.running ? host.stop() : host.start() }
                        .disabled(st.signedOut)
                }
                .padding(.vertical, 4)
            } footer: {
                if st.attached {
                    Text("Another inaba on this Mac runs this host, such as the CLI's: the app sets it up, but offers it no screen or control.")
                } else if !host.problem.isEmpty {
                    Text(host.problem).foregroundStyle(.red).textSelection(.enabled)
                }
            }
            Section {
                LabeledContent("Address") { Text(st.server.isEmpty ? String(localized: "Not signed in") : st.server).textSelection(.enabled) }
                if !st.hostName.isEmpty { LabeledContent("Host name") { Text(st.hostName).textSelection(.enabled) } }
                LabeledContent("Status") { StatusDot(on: st.connected, text: st.title, tint: st.tint) }
            } header: {
                Text("Server")
            } footer: {
                HStack {
                    Spacer()
                    Button(host.signInTitle) {
                        host.askSignIn()
                        openWindow(id: Setup.windowID)
                    }
                    .disabled(st.attached)
                    Button("Open Inaba…") { host.openWebUI() }.disabled(st.signedOut)
                }
            }
        }
        .formStyle(.grouped)
        .frame(minHeight: 380)
    }
}

// MARK: - General

struct GeneralSettings: View {
    @Environment(Host.self) private var host
    @Environment(Access.self) private var access
    @Environment(Tools.self) private var tools

    var body: some View {
        Form {
            Section {
                LanguagePicker()
                OpenAtLoginToggle()
            }
            Updates()
            // Screen Recording and Accessibility are the desktop module's, asked for in Modules once it is on.
            Section("Permissions") {
                PermissionRow(symbol: "internaldrive", title: "Full Disk Access", detail: "Optional: folders macOS guards, such as Desktop and Documents.", on: access.disk, ask: access.askDisk)
            }
            Section {
                ForEach(tools.items) { item in tool(item) }
            } header: {
                Text("Tools")
            } footer: {
                if tools.needsRestart {
                    HStack {
                        Text("Restart the host to use what was installed.")
                        Spacer()
                        RestartButton(title: "Restart", restart: tools.restartHost)
                    }
                }
            }
            Section("Data") {
                LabeledContent {
                    Button("Show in Finder") { NSWorkspace.shared.activateFileViewerSelecting([host.dataDir]) }
                } label: {
                    Text("Folder")
                    Text(host.dataDir.path).lineLimit(1).truncationMode(.middle).textSelection(.enabled)
                }
                // What leaves this Mac, and for whom: GitHub sees the address an update check comes from.
                Link("Privacy Policy", destination: URL(string: "https://github.com/Alex4386/inaba/blob/main/docs/CLIENT-PRIVACY.md")!)
            }
        }
        .formStyle(.grouped)
        .frame(minHeight: 480)
        .task { await tools.watch() }
    }

    private func tool(_ item: Tools.Item) -> some View {
        let error = tools.errors[item.id]
        return LabeledContent {
            if tools.installing.contains(item.id) {
                ProgressView().controlSize(.small)
            } else if item.path == nil {
                Button("Install") { tools.install(item.id) }
            } else {
                Label(item.ours ? "Installed by Inaba" : "Installed", systemImage: "checkmark.circle.fill").foregroundStyle(.green).labelStyle(.titleAndIcon)
            }
        } label: {
            Label {
                Text(item.title)
                Text(error ?? item.purpose).foregroundStyle(error == nil ? Color.secondary : Color.red)
            } icon: { RowIcon(symbol: item.symbol) }
        }
        .help(item.path ?? "")
    }
}

// MARK: - Agents

struct AgentsSettings: View {
    @Environment(HostSettings.self) private var settings
    /// The agent being edited in the sheet, and whether it is one being added.
    @State private var editing: Inaba_V1_ProviderConfig?
    @State private var adding = false

    var body: some View {
        HostForm {
            Section {
                ForEach(settings.providers, id: \.id) { p in
                    HStack {
                        Label {
                            Text(p.displayName.isEmpty ? p.id : p.displayName)
                            Text(detail(p)).foregroundStyle(failed(p) ? Color.red : Color.secondary)
                        } icon: { mark(p) }
                        Spacer()
                        Button("Edit…") { (editing, adding) = (p, false) }
                        Toggle("", isOn: Binding(get: { p.enabled }, set: { on in
                            var c = p
                            c.enabled = on
                            Task { await settings.save(c) }
                        }))
                        .labelsHidden().toggleStyle(.switch)
                    }
                }
            } header: {
                Text("Agents")
            } footer: {
                HStack(alignment: .firstTextBaseline) {
                    if !settings.providersFile.isEmpty {
                        Text("Kept in \(settings.providersFile).").textSelection(.enabled)
                    }
                    Spacer()
                    Menu("Add Agent") {
                        // The ones most people want, then the rest of the registry a level down, as the web shows more on request.
                        ForEach(settings.registry.filter(\.featured), id: \.id) { a in
                            Button(a.name) { (editing, adding) = (newAgent(from: a), true) }
                        }
                        let rest = settings.registry.filter { !$0.featured && !$0.command.isEmpty }
                        if !rest.isEmpty {
                            Menu("ACP Registry") {
                                ForEach(rest, id: \.id) { a in
                                    Button(a.name.isEmpty ? a.id : a.name) { (editing, adding) = (newAgent(from: a), true) }
                                }
                            }
                        }
                        if !settings.registry.isEmpty { Divider() }
                        Button("Other…") { (editing, adding) = (newAgent(from: nil), true) }
                    }
                    .fixedSize()
                    Button(settings.checking ? "Checking…" : "Check Again") { Task { await settings.checkProviders() } }.disabled(settings.checking)
                }
            }
        }
        .sheet(item: Binding(get: { editing.map(Editing.init) }, set: { editing = $0?.config })) { e in
            AgentEditor(saved: e.config, isNew: adding)
        }
        // Checked once on its own, so each agent says whether it starts without a button press first.
        .task(id: settings.providers.isEmpty) {
            if settings.providers.contains(where: { checkable($0) && !$0.hasStatus }) { await settings.checkProviders() }
        }
        .task { await settings.loadRegistry() }
    }

    /// A new agent from the registry's entry, under the id the host suggests, or a blank one.
    private func newAgent(from a: Inaba_V1_AcpAgent?) -> Inaba_V1_ProviderConfig {
        var c = Inaba_V1_ProviderConfig()
        c.enabled = true
        guard let a else { return c }
        // A host too old to suggest an id offers the registry's.
        c.id = a.providerID.isEmpty ? a.id : a.providerID
        (c.displayName, c.command, c.env, c.terminal, c.terminalResume) = (a.name, a.command, a.env, a.terminal, a.terminalResume)
        return c
    }

    /// The shell is not an agent that starts: there is nothing to check.
    private func checkable(_ p: Inaba_V1_ProviderConfig) -> Bool { p.id != "shell" && p.enabled }

    private func failed(_ p: Inaba_V1_ProviderConfig) -> Bool { checkable(p) && p.hasStatus && !p.status.ok }

    @ViewBuilder private func mark(_ p: Inaba_V1_ProviderConfig) -> some View {
        if checkable(p), settings.checking, !p.hasStatus || !p.status.ok {
            ProgressView().controlSize(.mini).frame(width: 12, height: 12)
        } else {
            let color: Color = !checkable(p) ? (p.enabled ? .green : .gray) : !p.hasStatus ? .gray : p.status.ok ? .green : .red
            Circle().fill(color).frame(width: 9, height: 9).frame(width: 12, height: 12)
        }
    }

    private func detail(_ p: Inaba_V1_ProviderConfig) -> String {
        if p.id == "shell" { return String(localized: "Runs commands in a terminal, no agent.") }
        if !p.enabled { return String(localized: "Off: threads cannot use it.") }
        if !p.hasStatus { return settings.checking ? String(localized: "Checking that it starts… (npx may download it first)") : p.command.joined(separator: " ") }
        if !p.status.ok { return p.status.error.isEmpty ? String(localized: "Did not start.") : p.status.error }
        return String(localized: "Starts: \([p.status.name, p.status.version].filter { !$0.isEmpty }.joined(separator: " "))")
    }
}

/// The sheet's item: a config, told apart by its id (a new one has none yet).
private struct Editing: Identifiable {
    let config: Inaba_V1_ProviderConfig
    var id: String { config.id.isEmpty ? "\u{0}new" : config.id }
}

/// One agent's settings, as the web UI has them: its name, the commands that start it, its
/// environment and which of its models the pickers show. Saved with Save; a new one needs an id.
struct AgentEditor: View {
    @Environment(HostSettings.self) private var settings
    @Environment(\.dismiss) private var dismiss
    let saved: Inaba_V1_ProviderConfig
    let isNew: Bool
    @State private var draft = Inaba_V1_ProviderConfig()
    @State private var command = ""
    @State private var terminal = ""
    @State private var resume = ""
    @State private var env: [EnvRow] = []
    @State private var error = ""
    @State private var busy = false
    @State private var removing = false

    struct EnvRow: Identifiable {
        let id = UUID()
        var name = ""
        var value = ""
    }

    var body: some View {
        VStack(spacing: 0) {
            Form {
                Section {
                    if isNew {
                        TextField(text: $draft.id, prompt: Text("claude")) {
                            Text("Id")
                            Text("Lowercase letters, digits, - and _. Threads keep it, so it cannot change later.")
                        }
                    }
                    TextField("Name", text: $draft.displayName, prompt: Text(draft.id))
                }
                if !draft.builtin {
                    Section("How it starts") {
                        TextField(text: $command, prompt: Text("npx -y @agentclientprotocol/claude-agent-acp")) {
                            Text("Command")
                            Text("Starts the agent speaking ACP on stdio.")
                        }
                        TextField(text: $terminal, prompt: Text("claude")) {
                            Text("Terminal command")
                            Text("Its own CLI, for terminal mode. Empty leaves terminal mode out.")
                        }
                        TextField(text: $resume, prompt: Text("claude --resume {session}")) {
                            Text("Resume command")
                            Text("Continues a session in its CLI: {session} becomes the session id.")
                        }
                        Toggle(isOn: Binding(get: { !draft.noPromptSuggestions }, set: { draft.noPromptSuggestions = !$0 })) {
                            Text("Prompt suggestions")
                            Text("The agent predicts your next prompt, at the cost of a request a turn.")
                        }
                    }
                    Section {
                        ForEach($env) { $row in
                            HStack {
                                TextField("Name", text: $row.name, prompt: Text("NAME")).labelsHidden().font(.body.monospaced())
                                TextField("Value", text: $row.value, prompt: Text("value")).labelsHidden().font(.body.monospaced())
                                Button { env.removeAll { $0.id == row.id } } label: { Image(systemName: "minus.circle") }.buttonStyle(.borderless)
                            }
                        }
                    } header: {
                        HStack {
                            Text("Environment")
                            Spacer()
                            Button { env.append(EnvRow()) } label: { Image(systemName: "plus") }.buttonStyle(.borderless)
                        }
                    }
                    if !isNew {
                        Section {
                            if saved.models.isEmpty {
                                Text("None yet: the agent lists its models once one of its threads has run here.").foregroundStyle(.secondary)
                            }
                            ForEach(saved.models, id: \.value) { m in
                                Toggle(isOn: Binding(
                                    get: { !draft.hiddenModels.contains(m.value) },
                                    set: { on in on ? draft.hiddenModels.removeAll { $0 == m.value } : draft.hiddenModels.append(m.value) })) {
                                    Text(m.name.isEmpty ? m.value : m.name)
                                    Text(m.value).font(.caption.monospaced())
                                }
                                .controlSize(.mini)
                            }
                        } header: {
                            Text("Models")
                        } footer: {
                            Text("Ones turned off are left out of the pickers; a thread already on one keeps it.")
                        }
                    }
                }
                if !error.isEmpty {
                    Section { Text(error).foregroundStyle(.red).textSelection(.enabled) }
                }
            }
            .formStyle(.grouped)
            HStack {
                if !isNew, !saved.builtin {
                    Button("Remove…", role: .destructive) { removing = true }
                }
                Spacer()
                if busy { ProgressView().controlSize(.small) }
                Button("Cancel") { dismiss() }.keyboardShortcut(.cancelAction)
                Button(isNew ? "Add" : "Save") { Task { await save() } }
                    .keyboardShortcut(.defaultAction)
                    .disabled(busy || draft.id.isEmpty || (!draft.builtin && words(command).isEmpty)
                        || isNew && settings.providers.contains { $0.id == draft.id })
            }
            .padding(16)
        }
        .frame(width: 560, height: 600)
        .onAppear {
            draft = saved
            (command, terminal, resume) = (saved.command.joined(separator: " "), saved.terminal.joined(separator: " "), saved.terminalResume.joined(separator: " "))
            env = saved.env.sorted { $0.key < $1.key }.map { EnvRow(name: $0.key, value: $0.value) }
        }
        .confirmationDialog("Remove \(saved.displayName.isEmpty ? saved.id : saved.displayName)?", isPresented: $removing) {
            Button("Remove", role: .destructive) { Task { await remove() } }
        } message: {
            Text("It is no longer offered for new threads. Its threads stay, and are kept as they are.")
        }
    }

    // shortcut: arguments split at spaces, as the web UI does; one holding a space needs the config file.
    private func words(_ s: String) -> [String] { s.split(whereSeparator: \.isWhitespace).map(String.init) }

    private func save() async {
        var c = draft
        if !c.builtin {
            (c.command, c.terminal, c.terminalResume) = (words(command), words(terminal), words(resume))
            c.env = Dictionary(env.filter { !$0.name.trimmingCharacters(in: .whitespaces).isEmpty }.map { ($0.name.trimmingCharacters(in: .whitespaces), $0.value) }, uniquingKeysWith: { _, b in b })
        }
        c.clearStatus()
        c.models = []
        busy = true
        defer { busy = false }
        do {
            try await settings.store(c)
            dismiss()
            if isNew {
                // The id just taken is not suggested again.
                await settings.loadRegistry()
                await settings.checkProviders()
            }
        } catch {
            self.error = error.localizedDescription
        }
    }

    private func remove() async {
        busy = true
        defer { busy = false }
        do {
            try await settings.remove(saved.id)
            dismiss()
        } catch {
            self.error = error.localizedDescription
        }
    }
}

// MARK: - Modules

/// The modules in a list, as Safari's Settings lists its extensions; the one picked shows on the right: its
/// switch, then what it has to set while it is on, as smaller switches under it, as the HIG has a grouped
/// form's subordinate settings.
struct ModulesSettings: View {
    @Environment(Host.self) private var host
    @Environment(HostSettings.self) private var settings
    @Environment(Access.self) private var access
    @AppStorage(SettingsTab.moduleKey) private var selected = ""
    @State private var resetting: String?

    var body: some View {
        if host.status.state != .running || settings.modules.isEmpty {
            HostForm { EmptyView() }
        } else {
            HStack(spacing: 0) {
                List(settings.modules, id: \.name, selection: Binding(get: { current?.name }, set: { selected = $0 ?? "" })) { m in
                    HStack {
                        Label {
                            Text(m.title.isEmpty ? m.name : m.title)
                        } icon: { RowIcon(symbol: Self.symbol(m.name), tint: m.enabled ? .accentColor : .gray) }
                        Spacer(minLength: 4)
                        // On, a green dot, as System Settings marks what is on; off, none.
                        if m.enabled {
                            Circle().fill(.green).frame(width: 7, height: 7).accessibilityLabel(Text("On"))
                        }
                    }
                }
                .listStyle(.sidebar)
                .frame(width: 200)
                Divider()
                if let m = current { detail(m) }
            }
            .frame(minHeight: 420, idealHeight: 560)
            .confirmationDialog("Reset the profile \(resetting ?? "")?", isPresented: Binding(get: { resetting != nil }, set: { if !$0 { resetting = nil } })) {
                Button("Reset", role: .destructive) { if let n = resetting { Task { await settings.resetProfile(n) } } }
            } message: {
                Text("Its browser stops, and its cookies, logins and storage are deleted. The next browser to use it starts empty.")
            }
        }
    }

    /// The module picked, or the first while none is (or the one picked is gone).
    private var current: Inaba_V1_Module? {
        settings.modules.first { $0.name == selected } ?? settings.modules.first
    }

    private func detail(_ m: Inaba_V1_Module) -> some View {
        HostForm {
            Section {
                Toggle(isOn: Binding(get: { m.enabled }, set: { on in Task {
                    await settings.setModule(m.name, on)
                    // Turning the desktop on is the owner's yes: macOS's own prompt follows, for the first permission still missing.
                    if m.name == "desktop", settings.on("desktop") {
                        if !access.capture { access.askCapture() } else if !access.input { access.askInput() }
                    }
                } })) {
                    Label {
                        Text(m.title.isEmpty ? m.name : m.title)
                        Text(m.error.isEmpty ? m.description_p : m.error).foregroundStyle(m.error.isEmpty ? Color.secondary : Color.red)
                    } icon: { RowIcon(symbol: Self.symbol(m.name), tint: m.enabled ? .accentColor : .gray) }
                }
            }
            if m.enabled, m.name == "mcp" {
                McpServersSection()
            } else if m.enabled, m.name == "instructions" {
                InstructionsSection()
            } else if m.enabled {
                Section {
                    options(m.name)
                } footer: {
                    if m.name == "desktop" {
                        HStack(alignment: .firstTextBaseline) {
                            Text(access.capture ? "Allowed but still off here? Remove Inaba in System Settings with −, and allow it again."
                                                : "macOS applies Screen & System Audio Recording once Inaba starts again.")
                            Spacer()
                            if !access.capture { RestartButton(title: "Reopen Inaba") }
                        }
                    }
                }
            }
        }
    }

    @ViewBuilder private func options(_ module: String) -> some View {
        switch module {
        case "desktop":
            PermissionRow(symbol: "rectangle.inset.filled.on.rectangle", title: "Screen & System Audio Recording", detail: "Shows this Mac's screen in the web UI.", on: access.capture, ask: access.askCapture)
            PermissionRow(symbol: "cursorarrow.rays", title: LocalizedStringKey(Access.inputPane), detail: "Clicks and types on this Mac from the web UI.", on: access.input, ask: access.askInput)
            if let d = settings.desktop {
                sub("Agents may use the screen", "When a thread allows it.", d.agentAccess) { var s = d; s.agentAccess = $0; await settings.save(s) }
                sub("Keep this Mac awake", "While someone watches or an agent drives the screen.", d.keepAwake) { var s = d; s.keepAwake = $0; await settings.save(s) }
            }
        case "browser":
            if let b = settings.browser {
                // A named profile, when set, is used in place of the sharing: so it is a third choice here, not a field of its own.
                // The name is the one the web UI gave, or "shared" when picked here.
                Picker(selection: Binding(
                    get: { !b.defaults.profile.isEmpty ? "profile" : b.defaults.sharing == .thread ? "thread" : "project" },
                    set: { v in
                        var s = b
                        switch v {
                        case "profile": s.defaults.profile = b.defaults.profile.isEmpty ? "shared" : b.defaults.profile
                        case "thread": (s.defaults.profile, s.defaults.sharing) = ("", .thread)
                        default: (s.defaults.profile, s.defaults.sharing) = ("", .project)
                        }
                        Task { await settings.save(s) }
                    })) {
                    Text("One per project").tag("project")
                    Text("One per thread").tag("thread")
                    Text(b.defaults.profile.isEmpty || b.defaults.profile == "shared" ? "One for everything" : "One for everything (\(b.defaults.profile))").tag("profile")
                } label: {
                    Text("Browser profiles")
                    Text("Where the browser keeps logins and cookies, until reset below.")
                }
                CommitField(title: "Chrome", detail: "Leave empty for the one found on this Mac.", value: b.chromePath,
                            prompt: b.chromeInUse.isEmpty ? String(localized: "Found on this Mac") : b.chromeInUse) { v in var s = b; s.chromePath = v; await settings.save(s) }
                CommitField(title: "Chrome switches", detail: "One per line, like --lang=ko. inaba sets --user-data-dir and --remote-debugging-* itself.",
                            value: b.defaults.flags.joined(separator: "\n"), prompt: "--lang=ko", lines: true) { v in
                    var s = b
                    s.defaults.flags = v.split(whereSeparator: \.isNewline).map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
                    await settings.save(s)
                }
                ForEach(b.profiles, id: \.self) { name in
                    LabeledContent {
                        Button("Reset…") { resetting = name }
                    } label: {
                        Text("Profile \(name)")
                        Text("Shared by every project that uses it.")
                    }
                }
            }
        case "devices":
            if let d = settings.devices {
                sub("Agents may use devices", "Phones and simulators, when a thread allows it.", d.agentAccess) { var s = d; s.agentAccess = $0; await settings.save(s) }
                CommitField(title: "Android SDK", detail: "Leave empty for the one found on this Mac.", value: d.androidSdkPath, prompt: String(localized: "Found on this Mac")) { v in
                    var s = d; s.androidSdkPath = v; await settings.save(s)
                }
            }
        default:
            EmptyView()
        }
    }

    /// A module's own setting: a mini switch, saved at once.
    private func sub(_ title: LocalizedStringKey, _ detail: LocalizedStringKey, _ on: Bool, _ save: @escaping (Bool) async -> Void) -> some View {
        Toggle(isOn: Binding(get: { on }, set: { v in Task { await save(v) } })) {
            Text(title)
            Text(detail)
        }
        .controlSize(.mini)
    }

    private static func symbol(_ module: String) -> String {
        switch module {
        case "desktop": return "display"
        case "browser": return "globe"
        case "devices": return "iphone"
        case "mcp": return "server.rack"
        case "instructions": return "text.quote"
        default: return "puzzlepiece.extension"
        }
    }
}

/// A text setting saved when it is left (Return, Tab or a click elsewhere), not on each key, and not only on Return.
struct CommitField: View {
    let title: LocalizedStringKey
    let detail: LocalizedStringKey
    let value: String
    var prompt = ""
    var lines = false
    let save: (String) async -> Void
    @State private var text = ""
    @FocusState private var focused: Bool

    var body: some View {
        TextField(text: $text, prompt: Text(prompt), axis: lines ? .vertical : .horizontal) {
            Text(title)
            Text(detail)
        }
        .lineLimit(lines ? 2...6 : 1...1)
        .focused($focused)
        .onAppear { text = value }
        .onChange(of: value) { if !focused { text = value } }
        .onChange(of: focused) { if !focused { commit() } }
        .onSubmit { if !lines { commit() } }
        .onDisappear { commit() }
    }

    private func commit() {
        guard text != value else { return }
        Task { await save(text) }
    }
}

/// A grouped form of the host's settings: what it says when they cannot be read, and what went wrong saving them.
struct HostForm<Content: View>: View {
    @Environment(Host.self) private var host
    @Environment(HostSettings.self) private var settings
    @ViewBuilder let content: Content

    var body: some View {
        if host.status.state != .running {
            ContentUnavailableView("The host is not running", systemImage: "power", description: Text("Its settings show once it runs."))
                .frame(minHeight: 360)
        } else {
            Form {
                content
                if !settings.error.isEmpty {
                    Section { Text(settings.error).foregroundStyle(.red).textSelection(.enabled) }
                }
            }
            .formStyle(.grouped)
            .frame(minHeight: 420, idealHeight: 560)
        }
    }
}

/// A permission macOS keeps: allowed, or a button that asks for it.
struct PermissionRow: View {
    let symbol: String
    let title: LocalizedStringKey
    let detail: LocalizedStringKey
    let on: Bool
    let ask: () -> Void

    var body: some View {
        LabeledContent {
            if on {
                Label("Allowed", systemImage: "checkmark.circle.fill").foregroundStyle(.green).labelStyle(.titleAndIcon)
            } else {
                Button("Allow…", action: ask)
            }
        } label: {
            Label { Text(title); Text(detail) } icon: { RowIcon(symbol: symbol) }
        }
    }
}

/// A row's icon in a coloured rounded square, as System Settings draws them.
struct RowIcon: View {
    let symbol: String
    var tint: Color = .accentColor

    var body: some View {
        Image(systemName: symbol)
            .font(.system(size: 12, weight: .semibold))
            .foregroundStyle(.white)
            .frame(width: 22, height: 22)
            .background(tint.gradient, in: .rect(cornerRadius: 6, style: .continuous))
    }
}

// MARK: - Developers

/// The command line, as Tailscale offers its own: `inaba` in /usr/local/bin, a link to the CLI inside
/// this app, so a terminal runs the same inaba the app does, and an update of the app updates it too.
struct DevelopersSettings: View {
    @State private var cli = CommandLineTool.shared
    @State private var replacing = false

    var body: some View {
        Form {
            Section {
                LabeledContent {
                    switch cli.state {
                    case .installed: StateLabel(on: true, onText: String(localized: "Installed"))
                    case .elsewhere: Text("Another copy").foregroundStyle(.orange)
                    case .other: Text("Another inaba").foregroundStyle(.orange)
                    case .missing: StateLabel(on: false, offText: String(localized: "Not installed"))
                    }
                } label: {
                    Text("inaba in the terminal")
                    Text(cli.detail)
                }
                if cli.unstable {
                    Text("Move Inaba to the Applications folder first: macOS runs it from a temporary copy, which a link would lose.")
                        .foregroundStyle(.orange)
                }
                if !cli.error.isEmpty {
                    Text(cli.error).foregroundStyle(.red).textSelection(.enabled)
                }
            } header: {
                Text("Command Line")
            } footer: {
                HStack {
                    Text("Links \(CommandLineTool.link) to the inaba inside this app. Asks for an administrator's password when that folder needs one.")
                    Spacer()
                    if cli.state == .installed || cli.state == .elsewhere {
                        Button("Remove") { Task { await cli.remove() } }.disabled(cli.busy)
                    }
                    if cli.state != .installed {
                        Button(cli.state == .missing ? "Install" : "Use This App's") {
                            if cli.state == .other { replacing = true } else { Task { await cli.install() } }
                        }
                        .disabled(cli.busy || cli.unstable)
                    }
                }
            }
            if cli.state == .installed {
                Section("Try It") {
                    ForEach(["inaba open .", "inaba thread list"], id: \.self) { command in
                        LabeledContent {
                            Button("Copy") {
                                NSPasteboard.general.clearContents()
                                NSPasteboard.general.setString(command, forType: .string)
                            }
                        } label: {
                            Text(command).font(.body.monospaced()).textSelection(.enabled)
                        }
                    }
                }
            }
        }
        .formStyle(.grouped)
        .onAppear { cli.look() }
        .confirmationDialog("Replace the inaba at \(CommandLineTool.link)?", isPresented: $replacing) {
            Button("Replace", role: .destructive) { Task { await cli.install() } }
        } message: {
            Text("It is not this app's: one installed another way, such as a download. A link to this app's inaba takes its place.")
        }
    }
}

/// /usr/local/bin/inaba, and whether it is this app's.
@MainActor @Observable
final class CommandLineTool {
    /// One for the app: what the launch's install says shows in the setup and in Settings alike.
    static let shared = CommandLineTool()
    static let link = "/usr/local/bin/inaba"
    enum State { case missing, installed, elsewhere, other }

    private(set) var state = State.missing
    private(set) var busy = false
    var error = ""
    /// The CLI inside this app, which the link points to.
    let target = Bundle.main.bundleURL.appendingPathComponent("Contents/Helpers/inaba").path
    /// Run from a copy that goes away (macOS's translocation of a downloaded app, or a disk image): a link to it would break.
    /// (A drive under /Volumes is fine, as long as it is not read-only, as a disk image is.)
    var unstable: Bool {
        target.contains("/AppTranslocation/")
            || (try? Bundle.main.bundleURL.resourceValues(forKeys: [.volumeIsReadOnlyKey]).volumeIsReadOnly) == true
    }

    var detail: String {
        switch state {
        case .installed: String(localized: "\(Self.link) runs this app's inaba.")
        case .elsewhere: String(localized: "\(Self.link) runs the inaba of another copy of the app.")
        case .other: String(localized: "\(Self.link) is an inaba installed another way.")
        case .missing: String(localized: "Run inaba from any terminal.")
        }
    }

    func look() {
        let fm = FileManager.default
        if let to = try? fm.destinationOfSymbolicLink(atPath: Self.link) {
            state = to == target ? .installed : to.hasSuffix(".app/Contents/Helpers/inaba") ? .elsewhere : .other
        } else {
            state = fm.fileExists(atPath: Self.link) ? .other : .missing
        }
    }

    /// At launch: a link made into an inaba.app whose path is gone, or that only differs in case (the app is Inaba.app
    /// since), runs this app's inaba again. Only when no password is needed; a link elsewhere is left as it is.
    func repair() {
        let fm = FileManager.default
        guard !unstable, fm.isWritableFile(atPath: (Self.link as NSString).deletingLastPathComponent),
              let to = try? fm.destinationOfSymbolicLink(atPath: Self.link), to != target,
              to.lowercased().hasSuffix("/inaba.app/contents/helpers/inaba"),
              !fm.fileExists(atPath: to) || to.lowercased() == target.lowercased()
        else { return }
        try? fm.removeItem(atPath: Self.link)
        try? fm.createSymbolicLink(atPath: Self.link, withDestinationPath: target)
    }

    /// At launch, before the setup: a Mac without an inaba gets this app's, asking for a password once.
    /// One installed another way, or another copy's, is left to Settings; a cancelled prompt is not asked again.
    func installAtLaunch() async {
        look()
        guard state == .missing, !unstable, !UserDefaults.standard.bool(forKey: "cli.declined") else { return }
        await install()
        // Still missing with no error: the person cancelled the password prompt.
        if state == .missing, error.isEmpty { UserDefaults.standard.set(true, forKey: "cli.declined") }
    }

    func install() async {
        await run("mkdir -p /usr/local/bin && ln -sfn \(Self.shellQuoted(target)) \(Self.link)")
    }

    func remove() async {
        await run("rm -f \(Self.link)")
        // Removed on purpose: the next launch does not put it back.
        if state == .missing { UserDefaults.standard.set(true, forKey: "cli.declined") }
    }

    /// Runs it as this user where it may, else as an administrator, asked for by macOS.
    private func run(_ command: String) async {
        busy = true
        error = ""
        defer { busy = false; look() }
        let dir = "/usr/local/bin"
        let mine = FileManager.default.isWritableFile(atPath: dir)
            && (!FileManager.default.fileExists(atPath: Self.link) || FileManager.default.isWritableFile(atPath: Self.link) || (try? FileManager.default.destinationOfSymbolicLink(atPath: Self.link)) != nil)
        let (tool, args) = mine
            ? ("/bin/sh", ["-c", command])
            : ("/usr/bin/osascript", ["-e", "do shell script \(Self.appleScriptQuoted(command)) with administrator privileges"])
        let result: (Int32, String) = await Task.detached {
            let p = Process()
            p.executableURL = URL(fileURLWithPath: tool)
            p.arguments = args
            let err = Pipe()
            p.standardError = err
            do { try p.run() } catch { return (-1, error.localizedDescription) }
            p.waitUntilExit()
            return (p.terminationStatus, String(data: err.fileHandleForReading.readDataToEndOfFile(), encoding: .utf8) ?? "")
        }.value
        // Cancelling the password prompt is a choice, not a failure (osascript's -128).
        if result.0 != 0, !result.1.contains("-128") { error = result.1.trimmingCharacters(in: .whitespacesAndNewlines) }
    }

    static func shellQuoted(_ s: String) -> String { "'" + s.replacingOccurrences(of: "'", with: "'\\''") + "'" }
    static func appleScriptQuoted(_ s: String) -> String {
        "\"" + s.replacingOccurrences(of: "\\", with: "\\\\").replacingOccurrences(of: "\"", with: "\\\"") + "\""
    }
}

// MARK: - Updates

/// Checks for a newer build and installs it, as inaba update does: the host replaces the app and
/// asks for a restart, which the app carries out. A section of General; About is the system's panel.
private struct Updates: View {
    @Environment(Host.self) private var host
    @State private var channel = ""
    /// The channel the running build came from, as the host says; the picker may name another.
    @State private var installed = ""
    /// How often the host checks by itself, nil until it says, and left so by a host too old to.
    @State private var checkEvery: UInt32?
    @State private var found: Inaba_V1_CheckUpgradeResponse?
    @State private var said = ""
    @State private var busy = false
    @State private var askGh = false
    @State private var upgrading = false

    var body: some View {
        Section {
            LabeledContent("Version") {
                Text(verbatim: [host.status.version.isEmpty ? "—" : host.status.version, installed.isEmpty ? "" : name(installed)].filter { !$0.isEmpty }.joined(separator: " · "))
                    .textSelection(.enabled)
            }
            Picker("Channel", selection: $channel) {
                Text("Release").tag("release")
                Text("Pre-release").tag("pre-release")
                Text("Nightly").tag("nightly")
            }
            .disabled(busy || !host.running)
            if let checkEvery {
                // The hours the host's automatic check may be set to (the host's updateEvery).
                Picker(selection: Binding(get: { checkEvery }, set: { setCheckEvery($0) })) {
                    Text("Never").tag(UInt32(0))
                    Text("Every Hour").tag(UInt32(1))
                    Text("Every 6 Hours").tag(UInt32(6))
                    Text("Every Day").tag(UInt32(24))
                    Text("Every Week").tag(UInt32(168))
                } label: {
                    Text("Check Automatically")
                    Text("The host asks GitHub for a newer build of its channel this often, which lets GitHub see its IP address. Nightly builds are not checked.")
                }
                .disabled(!host.running)
            }
        } header: {
            Text("Updates")
        } footer: {
            HStack(alignment: .firstTextBaseline) {
                Text(busy ? String(localized: "Working…") : said).textSelection(.enabled)
                Spacer()
                Group {
                    if let found, found.available {
                        Button("Update to \(found.latest)…") { upgrading = true }.buttonStyle(.borderedProminent)
                    } else {
                        Button(channel == "nightly" ? "Check for Updates…" : "Check for Updates") {
                            if channel == "nightly" { askGh = true } else { run(upgrade: false) }
                        }
                    }
                }
                .disabled(busy || !host.running)
            }
        }
        // Lending the user's own GitHub sign-in is asked each time, as the web asks it.
        .confirmationDialog("Fetch nightly builds with gh?", isPresented: $askGh) {
            Button("Use gh") { run(upgrade: false) }
            Button("Not now", role: .cancel) {}
        } message: {
            Text("Nightly builds are GitHub Actions artifacts: the host fetches them with the gh CLI, as the GitHub account signed in to it there.")
        }
        // Updating restarts the host, which ends other people's turns.
        .confirmationDialog(host.status.hostName.isEmpty ? "Update this Mac?" : "Update \(host.status.hostName)?", isPresented: $upgrading) {
            Button("Update") { run(upgrade: true) }
            Button("Not now", role: .cancel) {}
        } message: {
            Text("It fetches the newest \(channelName) build and restarts onto it. Turns that are running on it will end, for everyone using it. If it runs that build already, nothing happens.")
        }
        // The host says which channel it runs, as the web reads it; one too old to say is offered releases.
        .task(id: host.status.state == .running) {
            guard channel.isEmpty, host.status.state == .running else { return }
            let info = try? await host.rpc("/inaba.v1.SystemService/GetSystemInfo", Inaba_V1_GetSystemInfoRequest(), as: Inaba_V1_SystemInfo.self)
            installed = info?.updateChannel ?? ""
            channel = installed.isEmpty ? "release" : installed
            checkEvery = (try? await host.rpc("/inaba.v1.SystemService/GetUpdateCheck", Inaba_V1_GetUpdateCheckRequest(), as: Inaba_V1_UpdateCheck.self))?.everyHours
        }
        .onChange(of: channel) { found = nil; said = "" }
    }

    private var channelName: String { name(channel) }

    private func name(_ channel: String) -> String {
        switch channel {
        case "nightly": String(localized: "Nightly")
        case "pre-release": String(localized: "Pre-release")
        default: String(localized: "Release")
        }
    }

    private func setCheckEvery(_ hours: UInt32) {
        var req = Inaba_V1_UpdateCheck()
        req.everyHours = hours
        Task {
            do {
                checkEvery = try await host.rpc("/inaba.v1.SystemService/SetUpdateCheck", req, as: Inaba_V1_UpdateCheck.self).everyHours
            } catch {
                said = error.localizedDescription
            }
        }
    }

    private func run(upgrade: Bool) {
        var req = Inaba_V1_UpgradeHostRequest()
        req.channel = channel
        // A nightly update follows a check the user let gh do: a new channel needs a new check.
        req.useGh = channel == "nightly"
        busy = true
        Task {
            defer { busy = false }
            do {
                if upgrade {
                    let r = try await host.rpc("/inaba.v1.SystemService/UpgradeHost", req, as: Inaba_V1_UpgradeHostResponse.self)
                    said = r.updated ? String(localized: "Updated to \(r.to); restarting…") : String(localized: "\(r.to) is the newest.")
                    found = nil
                } else {
                    let r = try await host.rpc("/inaba.v1.SystemService/CheckUpgrade", req, as: Inaba_V1_CheckUpgradeResponse.self)
                    found = r
                    said = r.available ? String(localized: "\(r.latest) is out; this is \(r.current.isEmpty ? String(localized: "a build of your own") : r.current).") : String(localized: "\(r.current) is the newest.")
                }
            } catch {
                said = error.localizedDescription
            }
        }
    }
}

// MARK: - Pieces

/// The app's language, chosen as System Settings › Language & Region › Applications chooses it, and
/// asked to relaunch as it asks: macOS applies it when the app opens.
private struct LanguagePicker: View {
    @Environment(Host.self) private var host
    @State private var choice = AppLanguage.chosen() ?? ""
    @State private var asking = false

    var body: some View {
        Picker("Language", selection: $choice) {
            Text("System Default").tag("")
            ForEach(AppLanguage.localizations(), id: \.self) { Text(verbatim: AppLanguage.name($0)).tag($0) }
        }
        .onChange(of: choice) {
            AppLanguage.choose(choice.isEmpty ? nil : choice)
            asking = true
        }
        .alert("Language setting for Inaba has changed. Do you want to relaunch the app now?", isPresented: $asking) {
            Button("Relaunch Now") { host.relaunch() }
            Button("Don’t Relaunch", role: .cancel) {}
        } message: {
            // Relaunching restarts the host this app runs, as the Restart button does.
            if host.status.state == .running, !host.status.attached {
                Text("Inaba will not use the new language until relaunched. Turns that are running on this Mac will end, for everyone using it.")
            } else {
                Text("Inaba will not use the new language until relaunched.")
            }
        }
    }
}

/// Open at login, as macOS keeps it; in Settings and at the end of the setup.
struct OpenAtLoginToggle: View {
    @Environment(Host.self) private var host
    @State private var on = SMAppService.mainApp.status == .enabled

    var body: some View {
        Toggle(isOn: $on) {
            Text("Open at login")
            Text(!on && UserDefaults.standard.bool(forKey: "identity.loginItemLost")
                 ? "Inaba's identity changed with this version: turn this on again if it was."
                 : "So this Mac is there whenever you reach for it.")
        }
        .onChange(of: on) {
            do { if on { try SMAppService.mainApp.register() } else { try SMAppService.mainApp.unregister() } }
            catch { host.lastError = error.localizedDescription; on = SMAppService.mainApp.status == .enabled }
            if on { UserDefaults.standard.removeObject(forKey: "identity.loginItemLost") }
        }
    }
}
