import ServiceManagement
import SwiftUI

/// ⌘, : macOS's own settings window, as System Settings draws it: a tab per part in the toolbar, each a
/// grouped form of sections. How the host is doing day to day is the dashboard's.
struct SettingsView: View {
    @Environment(Host.self) private var host
    @State private var settings = HostSettings()

    var body: some View {
        TabView {
            Tab("Account", systemImage: "person.crop.circle") { AccountSettings() }
            Tab("General", systemImage: "gearshape") { GeneralSettings() }
            Tab("Agents", systemImage: "sparkles") { AgentsSettings() }
            Tab("Modules", systemImage: "square.grid.2x2") { ModulesSettings() }
            Tab("About", systemImage: "info.circle") { AboutSettings() }
        }
        .frame(width: 620)
        .environment(settings)
        // What the host has set, read again whenever it comes up: here or the CLI's.
        .task(id: host.status.state == .running) { await settings.load() }
    }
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
        var req = Inaba_V1_SaveProviderConfigRequest()
        req.config = config
        await run {
            let saved = try await self.host.rpc("/inaba.v1.ProviderConfigService/SaveProviderConfig", req, as: Inaba_V1_ProviderConfig.self)
            if let i = self.providers.firstIndex(where: { $0.id == saved.id }) { self.providers[i] = saved }
        }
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
                        Text(st.hostName.isEmpty ? "This Mac" : st.hostName).font(.headline)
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
                } else if !st.failure.isEmpty {
                    Text(st.failure).foregroundStyle(.red).textSelection(.enabled)
                }
            }
            Section {
                LabeledContent("Address") { Text(st.server.isEmpty ? "Not signed in" : st.server).textSelection(.enabled) }
                if !st.hostName.isEmpty { LabeledContent("Host name") { Text(st.hostName).textSelection(.enabled) } }
                LabeledContent("Status") { StatusDot(on: st.connected, text: st.title, tint: st.tint) }
            } header: {
                Text("Server")
            } footer: {
                HStack {
                    Spacer()
                    Button(st.signedOut ? "Sign In…" : "Sign In Again…") {
                        Setup.done = false
                        host.signInAgain = true
                        openWindow(id: Setup.windowID)
                    }
                    .disabled(st.attached)
                    Button("Open inaba…") { host.openWebUI() }.disabled(st.signedOut)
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
            Section { OpenAtLoginToggle() }
            Section {
                permission("rectangle.inset.filled.on.rectangle", "Screen Recording", "Shows this Mac's screen in the web UI.", access.capture, access.askCapture)
                permission("cursorarrow.rays", "Accessibility", "Clicks and types on this Mac from the web UI.", access.input, access.askInput)
                permission("internaldrive", "Full Disk Access", "Optional: folders macOS guards, such as Desktop and Documents.", access.disk, access.askDisk)
            } header: {
                Text("Permissions")
            } footer: {
                HStack(alignment: .firstTextBaseline) {
                    Text(access.capture ? "Allowed but still off here? Remove inaba in System Settings with −, and allow it again."
                                        : "macOS applies Screen Recording once inaba starts again.")
                    Spacer()
                    if !access.capture { Button("Reopen inaba") { host.relaunch() } }
                }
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
                        Button("Restart") { tools.restartHost() }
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
            }
        }
        .formStyle(.grouped)
        .frame(minHeight: 480)
        .task { await tools.watch() }
    }

    private func permission(_ symbol: String, _ title: String, _ detail: String, _ on: Bool, _ ask: @escaping () -> Void) -> some View {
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

    private func tool(_ item: Tools.Item) -> some View {
        let error = tools.errors[item.id]
        return LabeledContent {
            if tools.installing.contains(item.id) {
                ProgressView().controlSize(.small)
            } else if item.path == nil {
                Button("Install") { tools.install(item.id) }
            } else {
                Label(item.ours ? "Installed by inaba" : "Installed", systemImage: "checkmark.circle.fill").foregroundStyle(.green).labelStyle(.titleAndIcon)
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

    var body: some View {
        HostForm {
            Section {
                ForEach(settings.providers, id: \.id) { p in
                    Toggle(isOn: Binding(get: { p.enabled }, set: { on in
                        var c = p
                        c.enabled = on
                        Task { await settings.save(c) }
                    })) {
                        Label {
                            Text(p.displayName.isEmpty ? p.id : p.displayName)
                            Text(detail(p)).foregroundStyle(failed(p) ? Color.red : Color.secondary)
                        } icon: { mark(p) }
                    }
                }
            } header: {
                Text("Agents")
            } footer: {
                HStack(alignment: .firstTextBaseline) {
                    if !settings.providersFile.isEmpty {
                        Text("Kept in \(settings.providersFile). Commands and models are set in the web UI.").textSelection(.enabled)
                    }
                    Spacer()
                    Button(settings.checking ? "Checking…" : "Check Again") { Task { await settings.checkProviders() } }.disabled(settings.checking)
                }
            }
        }
        // Checked once on its own, so each agent says whether it starts without a button press first.
        .task(id: settings.providers.isEmpty) {
            if settings.providers.contains(where: { checkable($0) && !$0.hasStatus }) { await settings.checkProviders() }
        }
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
        if p.id == "shell" { return "Runs commands in a terminal, no agent." }
        if !p.enabled { return "Off: threads cannot use it." }
        if !p.hasStatus { return settings.checking ? "Checking that it starts… (npx may download it first)" : p.command.joined(separator: " ") }
        if !p.status.ok { return p.status.error.isEmpty ? "Did not start." : p.status.error }
        return "Starts: " + [p.status.name, p.status.version].filter { !$0.isEmpty }.joined(separator: " ")
    }
}

// MARK: - Modules

/// A section per module: its switch, then what it has to set while it is on. Its own settings are
/// smaller switches, under it, as the HIG has a grouped form's subordinate settings.
struct ModulesSettings: View {
    @Environment(HostSettings.self) private var settings
    @State private var chromePath = ""
    @State private var sdkPath = ""

    var body: some View {
        HostForm {
            ForEach(settings.modules, id: \.name) { m in
                Section {
                    Toggle(isOn: Binding(get: { m.enabled }, set: { on in Task { await settings.setModule(m.name, on) } })) {
                        Label {
                            Text(m.title.isEmpty ? m.name : m.title)
                            Text(m.error.isEmpty ? m.description_p : m.error).foregroundStyle(m.error.isEmpty ? Color.secondary : Color.red)
                        } icon: { RowIcon(symbol: Self.symbol(m.name), tint: m.enabled ? .accentColor : .gray) }
                    }
                    if m.enabled { options(m.name) }
                }
            }
        }
    }

    @ViewBuilder private func options(_ module: String) -> some View {
        switch module {
        case "desktop":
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
                    Text("Where the browser keeps logins and cookies; they stay until reset in the web UI.")
                }
                TextField("Chrome", text: $chromePath, prompt: Text(b.chromeInUse.isEmpty ? "Found on this Mac" : URL(fileURLWithPath: b.chromeInUse).lastPathComponent))
                    .help(b.chromeInUse)
                    .onSubmit { var s = b; s.chromePath = chromePath; Task { await settings.save(s) } }
                    .onAppear { chromePath = b.chromePath }
            }
        case "devices":
            if let d = settings.devices {
                sub("Agents may use devices", "Phones and simulators, when a thread allows it.", d.agentAccess) { var s = d; s.agentAccess = $0; await settings.save(s) }
                TextField("Android SDK", text: $sdkPath, prompt: Text("Found on this Mac"))
                    .onSubmit { var s = d; s.androidSdkPath = sdkPath; Task { await settings.save(s) } }
                    .onAppear { sdkPath = d.androidSdkPath }
            }
        default:
            EmptyView()
        }
    }

    /// A module's own setting: a mini switch, saved at once.
    private func sub(_ title: String, _ detail: String, _ on: Bool, _ save: @escaping (Bool) async -> Void) -> some View {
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
        default: return "puzzlepiece.extension"
        }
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

// MARK: - About

struct AboutSettings: View {
    @Environment(Host.self) private var host

    var body: some View {
        VStack(spacing: 22) {
            HStack(alignment: .top, spacing: 24) {
                AppMark(size: 112)
                VStack(alignment: .leading, spacing: 4) {
                    Text("inaba for macOS").font(.headline)
                    Text("Version \(host.status.version.isEmpty ? "—" : host.status.version)").font(.callout).foregroundStyle(.secondary).textSelection(.enabled)
                    Spacer().frame(height: 6)
                    Link("Source code", destination: URL(string: "https://github.com/Alex4386/inaba")!)
                    Link("Report an issue", destination: URL(string: "https://github.com/Alex4386/inaba/issues")!)
                }
                .font(.callout)
            }
            Text("Coding agents on this Mac, from anywhere.").font(.callout).foregroundStyle(.secondary)
            Updates()
        }
        .padding(32)
        .frame(maxWidth: .infinity)
    }
}

/// Checks for a newer build and installs it, as inaba update does: the host replaces the app and
/// asks for a restart, which the app carries out.
private struct Updates: View {
    @Environment(Host.self) private var host
    @State private var channel = ""
    @State private var found: Inaba_V1_CheckUpgradeResponse?
    @State private var said = ""
    @State private var busy = false

    var body: some View {
        VStack(spacing: 8) {
            HStack {
                Picker("Channel", selection: $channel) {
                    Text("Release").tag("release")
                    Text("Pre-release").tag("pre-release")
                    Text("Nightly").tag("nightly")
                }
                .fixedSize()
                if let found, found.available {
                    Button("Update to \(found.latest)") { run(upgrade: true) }.buttonStyle(.borderedProminent)
                } else {
                    Button("Check for Updates") { run(upgrade: false) }
                }
            }
            .disabled(busy || !host.running)
            Text(busy ? "Working…" : said).font(.caption).foregroundStyle(.secondary).textSelection(.enabled)
        }
        .onAppear { if channel.isEmpty { channel = Self.channel(of: host.status.version) } }
        .onChange(of: channel) { found = nil; said = "" }
    }

    /// The channel a version came from, as selfupdate.ChannelOf says; a build of one's own follows nightly.
    static func channel(of v: String) -> String {
        if v.hasPrefix("nightly-") || v.isEmpty || v.hasPrefix("0.0.0") || v.hasPrefix("(devel)") { return "nightly" }
        return v.hasPrefix("v") && v.contains("-") ? "pre-release" : "release"
    }

    private func run(upgrade: Bool) {
        var req = Inaba_V1_UpgradeHostRequest()
        req.channel = channel
        // Nightlies are Actions artifacts, fetched with the gh CLI signed in on this Mac.
        req.useGh = channel == "nightly"
        busy = true
        Task {
            defer { busy = false }
            do {
                if upgrade {
                    let r = try await host.rpc("/inaba.v1.SystemService/UpgradeHost", req, as: Inaba_V1_UpgradeHostResponse.self)
                    said = r.updated ? "Updated to \(r.to); restarting…" : "\(r.to) is the newest."
                    found = nil
                } else {
                    let r = try await host.rpc("/inaba.v1.SystemService/CheckUpgrade", req, as: Inaba_V1_CheckUpgradeResponse.self)
                    found = r
                    said = r.available ? "\(r.latest) is out; this is \(r.current.isEmpty ? "a build of your own" : r.current)." : "\(r.current) is the newest."
                }
            } catch {
                said = error.localizedDescription
            }
        }
    }
}

// MARK: - Pieces

/// A label behind a green dot when on, a grey one when not, as Tailscale and System Settings show a state.
struct StatusDot: View {
    let on: Bool
    let text: String
    var tint: Color? = nil

    var body: some View {
        HStack(spacing: 8) {
            Circle().fill(tint ?? (on ? .green : .gray)).frame(width: 9, height: 9)
            Text(text)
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
            Text("So this Mac is there whenever you reach for it.")
        }
        .onChange(of: on) {
            do { if on { try SMAppService.mainApp.register() } else { try SMAppService.mainApp.unregister() } }
            catch { host.lastError = error.localizedDescription; on = SMAppService.mainApp.status == .enabled }
        }
    }
}
