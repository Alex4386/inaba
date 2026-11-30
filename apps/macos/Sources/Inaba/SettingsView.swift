import ServiceManagement
import SwiftUI

/// ⌘, : macOS's own settings window, as its own apps draw it: a tab per part in the toolbar, labels on
/// the left, what they set on the right. How the host is doing day to day is the dashboard's.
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
        VStack(spacing: 18) {
            VStack(spacing: 8) {
                Badge(host: st, size: 64)
                Text(st.hostName.isEmpty ? "This Mac" : st.hostName).font(.headline)
            }
            Grid(alignment: .leading, horizontalSpacing: 10, verticalSpacing: 8) {
                field("Server") { Text(st.server.isEmpty ? "Not signed in" : st.server).textSelection(.enabled) }
                if !st.hostName.isEmpty { field("Host") { Text(st.hostName).textSelection(.enabled) } }
                field("Status") { StatusDot(on: st.connected, text: st.title, tint: st.tint) }
                if st.attached {
                    field("") {
                        Text("Another inaba on this Mac runs this host, such as the CLI's: the app sets it up, but offers it no screen or control. Stop that one to let the app run it.")
                            .font(.caption).foregroundStyle(.secondary).frame(maxWidth: 360, alignment: .leading)
                    }
                }
                if !st.failure.isEmpty {
                    field("") { Text(st.failure).font(.caption).foregroundStyle(.red).textSelection(.enabled).frame(maxWidth: 360, alignment: .leading) }
                }
                field("") {
                    HStack {
                        Button(host.running ? (st.attached ? "Let Go" : "Stop") : "Start") { host.running ? host.stop() : host.start() }
                            .disabled(st.signedOut)
                        Button(st.signedOut ? "Sign In…" : "Sign In Again…") {
                            Setup.done = false
                            openWindow(id: Setup.windowID)
                        }
                        .disabled(st.attached)
                        Button("Open inaba…") { host.openWebUI() }.disabled(st.signedOut)
                    }
                }
            }
        }
        .padding(28)
        .frame(maxWidth: .infinity)
    }
}

// MARK: - General

struct GeneralSettings: View {
    @Environment(Host.self) private var host
    @Environment(Access.self) private var access
    @Environment(Tools.self) private var tools

    var body: some View {
        Form {
            LabeledContent("General:") { OpenAtLoginToggle() }
            LabeledContent("Desktop:") {
                VStack(alignment: .leading, spacing: 8) {
                    permission("Screen Recording", "Shows this Mac's screen in the web UI.", access.capture, access.askCapture)
                    permission("Accessibility", "Clicks and types on this Mac from the web UI.", access.input, access.askInput)
                    permission("Full Disk Access", "Optional. Lets agents work in folders macOS guards, such as Desktop, Documents and Mail.", access.disk, access.askDisk)
                    if !access.capture {
                        note("macOS applies Screen Recording once inaba starts again.") { Button("Reopen inaba") { host.relaunch() } }
                    }
                    Text("Allowed in System Settings but still off here? That entry is for an older build: remove inaba there with −, and allow it again.")
                        .font(.caption).foregroundStyle(.secondary).fixedSize(horizontal: false, vertical: true)
                }
            }
            LabeledContent("Tools:") {
                VStack(alignment: .leading, spacing: 8) {
                    ForEach(tools.items) { item in tool(item) }
                    if tools.needsRestart {
                        note("Restart the host to use what was installed.") { Button("Restart") { tools.restartHost() } }
                    }
                }
            }
            LabeledContent("Data:") {
                HStack {
                    Text(host.dataDir.path).lineLimit(1).truncationMode(.middle).textSelection(.enabled)
                    Spacer()
                    Button("Show in Finder") { NSWorkspace.shared.activateFileViewerSelecting([host.dataDir]) }
                }
            }
        }
        .formStyle(.columns)
        .padding(24)
        .task { await tools.watch() }
    }

    private func permission(_ title: String, _ detail: String, _ on: Bool, _ ask: @escaping () -> Void) -> some View {
        line(StatusDot(on: on, text: title), detail) {
            Button(on ? "Open Settings" : "Allow…", action: ask)
        }
    }

    private func tool(_ item: Tools.Item) -> some View {
        let error = tools.errors[item.id]
        return line(StatusDot(on: item.path != nil, text: item.title), error ?? item.purpose, failed: error != nil) {
            if tools.installing.contains(item.id) {
                ProgressView().controlSize(.small)
            } else if item.path == nil {
                Button("Install") { tools.install(item.id) }
            } else if item.ours {
                Text("Installed by inaba").font(.caption).foregroundStyle(.secondary)
            }
        }
        .help(item.path ?? "")
    }
}

// MARK: - Agents

struct AgentsSettings: View {
    @Environment(Host.self) private var host
    @Environment(HostSettings.self) private var settings

    var body: some View {
        HostForm {
            LabeledContent("Agents:") {
                VStack(alignment: .leading, spacing: 10) {
                    ForEach(settings.providers, id: \.id) { p in
                        line(Toggle(p.displayName.isEmpty ? p.id : p.displayName, isOn: Binding(
                            get: { p.enabled },
                            set: { on in
                                var c = p
                                c.enabled = on
                                Task { await settings.save(c) }
                            })), detail(p), failed: p.hasStatus && !p.status.ok && !p.status.error.isEmpty) {
                            if p.hasStatus { Circle().fill(p.status.ok ? Color.green : Color.orange).frame(width: 9, height: 9) }
                        }
                    }
                    if !settings.providersFile.isEmpty {
                        Text("Kept in \(settings.providersFile). Commands and models are set up in the web UI.")
                            .font(.caption).foregroundStyle(.secondary).textSelection(.enabled)
                    }
                }
            }
            LabeledContent("") {
                HStack {
                    Button("Check Again") { Task { await settings.checkProviders() } }.disabled(settings.checking)
                    if settings.checking { ProgressView().controlSize(.small) }
                }
            }
        }
    }

    private func detail(_ p: Inaba_V1_ProviderConfig) -> String {
        guard p.hasStatus else { return p.command.joined(separator: " ") }
        if !p.status.ok { return p.status.error.isEmpty ? "Not checked yet" : p.status.error }
        return [p.status.name, p.status.version].filter { !$0.isEmpty }.joined(separator: " ")
    }
}

// MARK: - Modules

struct ModulesSettings: View {
    @Environment(HostSettings.self) private var settings
    @State private var chromePath = ""
    @State private var profile = ""
    @State private var sdkPath = ""

    var body: some View {
        HostForm {
            LabeledContent("Modules:") {
                VStack(alignment: .leading, spacing: 10) {
                    ForEach(settings.modules, id: \.name) { m in
                        line(Toggle(m.title.isEmpty ? m.name : m.title, isOn: Binding(
                            get: { m.enabled },
                            set: { on in Task { await settings.setModule(m.name, on) } })),
                             m.error.isEmpty ? m.description_p : m.error, failed: !m.error.isEmpty) { EmptyView() }
                    }
                }
            }
            if let d = settings.desktop {
                LabeledContent("Desktop:") {
                    VStack(alignment: .leading, spacing: 8) {
                        line(toggle("Agents may use the screen", d.agentAccess) { var s = d; s.agentAccess = $0; await settings.save(s) },
                             "Agents see and drive this Mac's screen, when a thread allows it.") { EmptyView() }
                        line(toggle("Keep this Mac awake", d.keepAwake) { var s = d; s.keepAwake = $0; await settings.save(s) },
                             "While someone watches or an agent drives the screen.") { EmptyView() }
                    }
                }
            }
            if let b = settings.browser {
                LabeledContent("Browser:") {
                    VStack(alignment: .leading, spacing: 8) {
                        TextField("Chrome", text: $chromePath, prompt: Text(b.chromeInUse.isEmpty ? "Found on this Mac" : b.chromeInUse))
                            .onSubmit { var s = b; s.chromePath = chromePath; Task { await settings.save(s) } }
                        Picker("Profiles", selection: Binding(
                            get: { b.defaults.sharing == .thread ? Inaba_V1_BrowserSharing.thread : .project },
                            set: { v in var s = b; s.defaults.sharing = v; Task { await settings.save(s) } })) {
                            Text("One per project").tag(Inaba_V1_BrowserSharing.project)
                            Text("One per thread").tag(Inaba_V1_BrowserSharing.thread)
                        }
                        .pickerStyle(.radioGroup)
                        TextField("Shared profile", text: $profile, prompt: Text("None: as above"))
                            .onSubmit { var s = b; s.defaults.profile = profile; Task { await settings.save(s) } }
                        Text("Logins stay in a profile until it is reset in the web UI. A shared profile is every thread's.")
                            .font(.caption).foregroundStyle(.secondary)
                    }
                    .onAppear { (chromePath, profile) = (b.chromePath, b.defaults.profile) }
                }
            }
            if let d = settings.devices {
                LabeledContent("Devices:") {
                    VStack(alignment: .leading, spacing: 8) {
                        line(toggle("Agents may use devices", d.agentAccess) { var s = d; s.agentAccess = $0; await settings.save(s) },
                             "Agents see and drive phones and simulators, when a thread allows it.") { EmptyView() }
                        TextField("Android SDK", text: $sdkPath, prompt: Text("Found on this Mac"))
                            .onSubmit { var s = d; s.androidSdkPath = sdkPath; Task { await settings.save(s) } }
                    }
                    .onAppear { sdkPath = d.androidSdkPath }
                }
            }
        }
    }

    /// A checkbox that saves the settings it changes at once.
    private func toggle(_ title: String, _ on: Bool, _ save: @escaping (Bool) async -> Void) -> some View {
        Toggle(title, isOn: Binding(get: { on }, set: { v in Task { await save(v) } }))
    }
}

/// A form of the host's settings: what it says when they cannot be read, and what went wrong saving them.
struct HostForm<Content: View>: View {
    @Environment(Host.self) private var host
    @Environment(HostSettings.self) private var settings
    @ViewBuilder let content: Content

    var body: some View {
        if host.status.state != .running {
            ContentUnavailableView("The host is not running", systemImage: "power", description: Text("Its settings show once it runs."))
                .padding(40)
        } else {
            // Long, as the modules are: it scrolls in a window of a settings window's size.
            ScrollView {
                Form {
                    content
                    if !settings.error.isEmpty {
                        LabeledContent("") { Text(settings.error).font(.caption).foregroundStyle(.red).textSelection(.enabled) }
                    }
                }
                .formStyle(.columns)
                .padding(24)
            }
            .frame(minHeight: 360, idealHeight: 520)
        }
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

/// A setting: what it is, a line on it under, and its button at the right edge.
@MainActor private func line(_ title: some View, _ detail: String, failed: Bool = false, @ViewBuilder trailing: () -> some View) -> some View {
    HStack(alignment: .firstTextBaseline) {
        VStack(alignment: .leading, spacing: 2) {
            title
            if !detail.isEmpty {
                Text(detail).font(.caption).foregroundStyle(failed ? Color.red : Color.secondary)
                    .fixedSize(horizontal: false, vertical: true).padding(.leading, 20)
            }
        }
        Spacer(minLength: 12)
        trailing()
    }
}

@MainActor private func note(_ text: String, @ViewBuilder trailing: () -> some View) -> some View {
    HStack {
        Text(text).font(.callout)
        Spacer(minLength: 12)
        trailing()
    }
}

/// A grid row with its label on the right of its column, as a settings window's.
@MainActor private func field(_ label: String, @ViewBuilder _ value: () -> some View) -> some View {
    GridRow {
        Text(label.isEmpty ? "" : label + ":").font(.body.weight(.semibold)).gridColumnAlignment(.trailing)
        value()
    }
}

/// Open at login, as macOS keeps it; in Settings and at the end of the setup.
struct OpenAtLoginToggle: View {
    @Environment(Host.self) private var host
    @State private var on = SMAppService.mainApp.status == .enabled

    var body: some View {
        Toggle("Open at login", isOn: $on).onChange(of: on) {
            do { if on { try SMAppService.mainApp.register() } else { try SMAppService.mainApp.unregister() } }
            catch { host.lastError = error.localizedDescription; on = SMAppService.mainApp.status == .enabled }
        }
    }
}
