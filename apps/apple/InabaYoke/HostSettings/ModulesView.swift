import InabaAPI
import SwiftUI

/// A host's optional parts, turned on and off while it runs, and the settings of those that have their own.
struct ModulesView: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    @State private var modules: [Inaba_V1_Module]?
    @State private var error = ""
    @State private var busy = ""
    @State private var problem: String?

    var body: some View {
        Form {
            ForEach(modules ?? [], id: \.name) { m in
                Section {
                    Toggle(isOn: Binding(get: { m.enabled }, set: { on in Task { await set(m, on) } })) {
                        HStack {
                            Text(verbatim: m.title.isEmpty ? m.name : m.title)
                            if busy == m.name { ProgressView() }
                        }
                    }
                    .disabled(busy == m.name)
                    if m.enabled, m.error.isEmpty, let settings = settings(m) {
                        NavigationLink(destination: settings) { Text("Settings") }
                    }
                } header: {
                    // Said once, above the first: it scrolls with the list, as Settings' explanations do.
                    if m.name == modules?.first?.name {
                        Text("Turning one off hides it and stops what it runs; its data stays for when it is turned on again. Threads are not touched.")
                            .textCase(nil)
                    }
                } footer: {
                    VStack(alignment: .leading, spacing: 4) {
                        Text(verbatim: m.description_p)
                        if !m.error.isEmpty { Text("Turned on, but could not start: \(m.error)").foregroundStyle(.red) }
                    }
                }
            }
        }
        .overlay {
            if modules?.isEmpty == true { ContentUnavailableView("No Modules", systemImage: "puzzlepiece.extension", description: Text("This host has no optional parts.")) }
        }
        .loading(modules, error: error) { await load() }
        .navigationTitle("Modules")
        .refreshable { await load() }
        .task { await load() }
        .problemAlert($problem)
    }

    private func settings(_ m: Inaba_V1_Module) -> AnyView? {
        switch m.name {
        case "browser": AnyView(BrowserSettingsView(host: host))
        case "desktop": AnyView(DesktopSettingsView(host: host))
        case "devices": AnyView(DevicesSettingsView(host: host))
        case "mcp": AnyView(McpServersView(host: host))
        case "instructions": AnyView(InstructionsView(host: host))
        default: nil
        }
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        switch await inaba.host(host.id).modules.listModules(request: Inaba_V1_ListModulesRequest()).result {
        case .success(let r): (modules, error) = (r.modules, "")
        case .failure(let e): error = Problem.describe(e)
        }
    }

    private func set(_ m: Inaba_V1_Module, _ on: Bool) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_SetModuleRequest()
        (req.name, req.enabled) = (m.name, on)
        busy = m.name
        defer { busy = "" }
        do {
            let next = try await inaba.host(host.id).modules.setModule(request: req).value()
            if let i = modules?.firstIndex(where: { $0.name == next.name }) { modules?[i] = next }
        } catch {
            problem = Problem.describe(error)
        }
    }
}

/// A module's settings, read once and saved as a whole, as the web UI's useModuleSettings does.
@MainActor @Observable
final class ModuleSettings<T: ProtobufMessage> {
    var value: T?
    var error = ""
    var saving = false
    var problem: String?

    func load(_ read: () async -> ResponseMessage<T>) async {
        switch await read().result {
        case .success(let v): (value, error) = (v, "")
        case .failure(let e): error = Problem.describe(e)
        }
    }

    func save(_ write: () async -> ResponseMessage<T>) async {
        saving = true
        defer { saving = false }
        switch await write().result {
        case .success(let v): value = v
        case .failure(let e): problem = Problem.describe(e)
        }
    }
}

/// Whether agents may use the host's screen, keeping it awake, a desktop of its own on a Linux host with none, and what it
/// can see and do now.
struct DesktopSettingsView: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    @State private var model = ModuleSettings<Inaba_V1_DesktopSettings>()
    @State private var state: Inaba_V1_DesktopState?
    @State private var draft = Inaba_V1_DesktopSettings()

    var body: some View {
        Form {
            if let state {
                Section("Status") {
                    if state.available {
                        LabeledContent("Displays") { Text(state.displays.count, format: .number) }
                        LabeledContent("Screen") { permission(state.permissions.capture) }
                        LabeledContent("Input") { permission(state.permissions.input) }
                    } else {
                        Text(verbatim: state.detail).foregroundStyle(.secondary)
                    }
                    if !state.permissions.hint.isEmpty { Text(verbatim: state.permissions.hint).font(.footnote).foregroundStyle(.secondary) }
                }
            }
            if model.value != nil {
                Section {
                    Toggle("Let Agents Use the Desktop", isOn: $draft.agentAccess)
                } footer: {
                    Text("Gives threads' agents tools to see this machine's screen and use its mouse and keyboard, as the person at it can. Applies to agent sessions started after the change.")
                }
                Section {
                    Toggle("Keep the Screen Awake", isOn: $draft.keepAwake)
                } footer: {
                    Text("While the module runs, this machine's display does not sleep and its screen does not lock. Anyone at the machine can use it unlocked.")
                }
                // A desktop of the host's own is Linux's alone.
                if host.os == "linux" || draft.headless {
                    Section {
                        Toggle("Desktop of Its Own (Headless)", isOn: $draft.headless)
                    } footer: {
                        Text("For a Linux machine with no screen, such as a server: the host runs a virtual display (Xvfb) with a desktop session in it, and that is the desktop shown here and given to agents. Programs the host starts after this open on it. Needs Xvfb installed.")
                    }
                    if draft.headless {
                        Section {
                            TextField("Size", text: $draft.headlessSize, prompt: Text(verbatim: "1920x1080"))
                                .font(.body.monospaced()).textInputAutocapitalization(.never).autocorrectionDisabled()
                            TextField("Session", text: $draft.headlessSession, prompt: Text(verbatim: "startxfce4"))
                                .font(.body.monospaced()).textInputAutocapitalization(.never).autocorrectionDisabled()
                        } footer: {
                            Text("The command that starts the desktop in it, run with sh. Empty starts the first of Xfce, LXQt, LXDE, Openbox, IceWM or Fluxbox that is installed, or none.")
                        }
                    }
                }
            }
        }
        .loading(model.value, error: model.error) { await load() }
        .navigationTitle("Desktop")
        .toolbar { saveButton(model, changed: model.value != draft) { await save() } }
        .task { await load() }
        .problemAlert($model.problem)
    }

    private func permission(_ p: Inaba_V1_DesktopPermission) -> Text {
        switch p {
        case .granted: Text("Allowed")
        case .denied: Text("Not Allowed")
        default: Text("Unknown")
        }
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        let d = inaba.host(host.id).desktop
        await model.load { await d.getDesktopSettings(request: Inaba_V1_GetDesktopSettingsRequest()) }
        if let v = model.value { draft = v }
        state = try? await d.getDesktopState(request: Inaba_V1_GetDesktopStateRequest()).value()
    }

    private func save() async {
        guard let inaba = session.inaba else { return }
        let d = inaba.host(host.id).desktop
        var next = draft
        next.headlessSize = next.headlessSize.trimmingCharacters(in: .whitespaces)
        next.headlessSession = next.headlessSession.trimmingCharacters(in: .whitespaces)
        await model.save { [next] in await d.saveDesktopSettings(request: next) }
        if let v = model.value { draft = v }
        // What it shows changes with the desktop it is.
        state = try? await d.getDesktopState(request: Inaba_V1_GetDesktopStateRequest()).value()
    }
}

/// Whether agents may use the host's simulators and emulators, and where its Android SDK is.
struct DevicesSettingsView: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    @State private var model = ModuleSettings<Inaba_V1_DevicesSettings>()
    @State private var draft = Inaba_V1_DevicesSettings()

    var body: some View {
        Form {
            if model.value != nil {
                Section {
                    Toggle("Let Agents Use Devices", isOn: $draft.agentAccess)
                } footer: {
                    Text("Threads' agents can list, open, screenshot and use this host's simulators and emulators.")
                }
                Section {
                    TextField("Android SDK Folder", text: $draft.androidSdkPath, prompt: Text(verbatim: "/opt/android-sdk"))
                        .font(.body.monospaced())
                        .textInputAutocapitalization(.never)
                        .autocorrectionDisabled()
                } header: {
                    Text("Android SDK Folder")
                } footer: {
                    Text("An absolute path. Leave empty to find it from ANDROID_HOME or the usual places. Takes effect the next time the device tools start.")
                }
            }
        }
        .loading(model.value, error: model.error) { await load() }
        .navigationTitle("Devices")
        .toolbar { saveButton(model, changed: model.value != draft) { await save() } }
        .task { await load() }
        .problemAlert($model.problem)
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        let d = inaba.host(host.id).devices
        await model.load { await d.getDevicesSettings(request: Inaba_V1_GetDevicesSettingsRequest()) }
        if let v = model.value { draft = v }
    }

    private func save() async {
        guard let inaba = session.inaba else { return }
        let d = inaba.host(host.id).devices
        var next = draft
        next.androidSdkPath = next.androidSdkPath.trimmingCharacters(in: .whitespaces)
        await model.save { [next] in await d.saveDevicesSettings(request: next) }
        if let v = model.value { draft = v }
    }
}

/// How the host's browsers start: Chrome and its switches; and the named profiles projects may pick.
struct BrowserSettingsView: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    @State private var model = ModuleSettings<Inaba_V1_BrowserSettings>()
    @State private var chrome = ""
    @State private var flags = ""
    @State private var newProfile = ""
    @State private var deleting: String?

    var body: some View {
        Form {
            if let s = model.value {
                Section {
                    TextField("Chrome", text: $chrome, prompt: Text(verbatim: s.chromeInUse.isEmpty ? "/usr/bin/google-chrome" : s.chromeInUse))
                        .font(.body.monospaced()).textInputAutocapitalization(.never).autocorrectionDisabled()
                } header: {
                    Text("Chrome")
                } footer: {
                    if s.chromeInUse.isEmpty {
                        Text("No Chrome or Chromium found on this host. Install one, or give the path of one here; until then no browser starts.").foregroundStyle(.red)
                    } else {
                        Text("The path of the Chrome or Chromium to run; leave it empty for the one found on this host. Running now: \(s.chromeInUse)")
                    }
                }
                Section {
                    TextField("Chrome Switches", text: $flags, prompt: Text(verbatim: "--lang=ko"), axis: .vertical)
                        .font(.body.monospaced()).textInputAutocapitalization(.never).autocorrectionDisabled()
                        .lineLimit(3...8)
                } header: {
                    Text("Chrome Switches")
                } footer: {
                    Text("One per line, like --lang=ko. inaba sets --user-data-dir and --remote-debugging-* itself.")
                }
                Section {
                    ForEach(s.profiles, id: \.self) { p in
                        LabeledContent {
                            Button("Delete", role: .destructive) { deleting = p }
                        } label: {
                            Text(verbatim: p).font(.body.monospaced())
                        }
                        .swipeActions { Button("Delete", role: .destructive) { deleting = p } }
                    }
                    HStack {
                        TextField("New Profile", text: $newProfile, prompt: Text(verbatim: "work"))
                            .font(.body.monospaced()).textInputAutocapitalization(.never).autocorrectionDisabled()
                            .onSubmit { Task { await create() } }
                        Button("Create") { Task { await create() } }
                            .disabled(newProfile.trimmingCharacters(in: .whitespaces).isEmpty || model.saving)
                    }
                } header: {
                    Text("Profiles")
                } footer: {
                    Text("Profiles projects can pick in their settings, so logins carry over between them. A project picks its own unless told otherwise.")
                }
            }
        }
        .loading(model.value, error: model.error) { await load() }
        .navigationTitle("Browser")
        .toolbar { saveButton(model, changed: true) { await save() } }
        .task { await load() }
        .confirmationDialog(Text("Delete \(deleting ?? "")?"), isPresented: Binding(get: { deleting != nil }, set: { if !$0 { deleting = nil } }), titleVisibility: .visible, presenting: deleting) { p in
            Button("Delete", role: .destructive) { Task { await delete(p) } }
        } message: { _ in
            Text("Its browser stops, and its cookies, logins and storage are deleted. Projects that picked it go back to their own profile.")
        }
        .problemAlert($model.problem)
    }

    private func take() {
        guard let s = model.value else { return }
        chrome = s.chromePath
        flags = HostAdmin.showFlags(s.defaults.flags)
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        let b = inaba.host(host.id).browser
        await model.load { await b.getBrowserSettings(request: Inaba_V1_GetBrowserSettingsRequest()) }
        take()
    }

    private func save() async {
        guard let inaba = session.inaba, var next = model.value else { return }
        let b = inaba.host(host.id).browser
        next.chromePath = chrome.trimmingCharacters(in: .whitespaces)
        next.defaults.flags = HostAdmin.nonEmptyLines(flags)
        await model.save { [next] in await b.saveBrowserSettings(request: next) }
        take()
    }

    private func create() async {
        let name = newProfile.trimmingCharacters(in: .whitespaces).lowercased()
        guard let inaba = session.inaba, !name.isEmpty else { return }
        let b = inaba.host(host.id).browser
        var req = Inaba_V1_CreateBrowserProfileRequest()
        req.profile = name
        await model.save { [req] in await b.createBrowserProfile(request: req) }
        if model.problem == nil { newProfile = "" }
    }

    private func delete(_ p: String) async {
        guard let inaba = session.inaba else { return }
        let b = inaba.host(host.id).browser
        var req = Inaba_V1_DeleteBrowserProfileRequest()
        req.profile = p
        await model.save { [req] in await b.deleteBrowserProfile(request: req) }
    }
}

/// The Save button of a settings page, spinning while it saves.
@MainActor @ToolbarContentBuilder
func saveButton<T>(_ model: ModuleSettings<T>, changed: Bool, save: @escaping () async -> Void) -> some ToolbarContent {
    ToolbarItem(placement: .confirmationAction) {
        if model.saving {
            ProgressView()
        } else {
            ConfirmButton("Save") { Task { await save() } }.disabled(model.value == nil || !changed)
        }
    }
}
