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
        case "files": AnyView(FilesSettingsView(host: host))
        case "mcp": AnyView(McpServersView(host: host))
        case "instructions": AnyView(InstructionsView(host: host))
        case "agent-tools": AnyView(Form { ReachSection(host: host) }.navigationTitle("Reach Other Threads"))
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

/// Whether agents may use the host's screen, keeping it awake, a desktop of its own on a Linux host with none, the
/// desktop helper on a Windows host, and what it can see and do now.
struct DesktopSettingsView: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    @State private var model = ModuleSettings<Inaba_V1_DesktopSettings>()
    @State private var state: Inaba_V1_DesktopState?
    @State private var draft = Inaba_V1_DesktopSettings()
    /// The Windows desktop helper as the host last said, and whether a request for it is on its way or was made.
    @State private var helper = Inaba_V1_DesktopHelper()
    @State private var asking = false
    @State private var asked = false

    /// Who shares a headless desktop, with its label and help.
    private static let sharings: [(Inaba_V1_DesktopSharing, LocalizedStringKey, LocalizedStringKey)] = [
        (.unspecified, "The Whole Host", "One desktop for every thread; programs the host starts open on it."),
        (.project, "Each Project", "A project's threads share one; a thread outside any project has its own."),
        (.thread, "Each Thread", "Every thread has its own, stopped when the thread is deleted."),
    ]

    var body: some View {
        Form {
            // Shared per project or per thread, the host's own screen is not the desktop threads get: its state would
            // mislead.
            if let state, !(model.value?.headless == true && model.value?.headlessSharing != .unspecified) {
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
                    Toggle("Allow Desktop Use Automatically", isOn: $draft.agentAutoAllow)
                        .disabled(!draft.agentAccess)
                } footer: {
                    Text("When off, an agent asks in its thread's chat each time it starts using the desktop, and uses it once someone there allows it.")
                }
                Section {
                    Toggle("Keep the Screen Awake", isOn: $draft.keepAwake)
                } footer: {
                    Text("While the module runs, this machine's display does not sleep and its screen does not lock. Anyone at the machine can use it unlocked.")
                }
                // The desktop helper is Windows' alone, and installed, updated and removed only at the machine: these ask
                // the person there.
                if host.os == "windows" || helper.state != .unspecified {
                    Section {
                        LabeledContent("Secure Screens and Administrator Windows") { helperState }
                        if helper.state == .notInstalled {
                            Button("Request Install") { Task { await request(.install) } }.disabled(waiting)
                        }
                        if ours && !helper.update.isEmpty {
                            Button("Request Update") { Task { await request(.update) } }.disabled(waiting)
                        }
                        if ours {
                            Button("Request Removal", role: .destructive) { Task { await request(.remove) } }.disabled(waiting)
                        }
                    } footer: {
                        VStack(alignment: .leading, spacing: 4) {
                            if waiting { Text("Waiting for an answer at the machine.") }
                            if asked { Text("Asked at the machine: someone there approves it in the inaba icon's question, then in Windows' administrator prompt.") }
                            Text("Windows hosts: inaba-desktop-helper, a service run as SYSTEM, shows and drives the lock screen, UAC prompts, the Ctrl+Alt+Del screen and windows run as administrator, and sends Ctrl+Alt+Del. Installed, it is in use. It is installed, updated and removed only at the machine: a request from here asks the person there, in a question from the inaba icon, and then Windows asks for an administrator. Anyone who can drive this desktop, people and, with the setting above, agents, can then answer UAC prompts, which makes them administrator of this PC when the person signed in is one, and can use the lock screen and Ctrl+Alt+Del's screen. Passwords typed into them pass through inaba.")
                        }
                    }
                }
                // GNOME without its prompt is Linux's alone.
                if host.os == "linux" || draft.gnomeDirect {
                    Section {
                        Toggle("Share GNOME Without Asking", isOn: $draft.gnomeDirect)
                    } footer: {
                        Text("GNOME hosts: shares this screen through GNOME's own remote desktop API instead of its screen-sharing portal, so GNOME never asks the person at the machine before the screen is seen and driven from here. Any program of the signed-in user's can do the same; this lets inaba. It also gives a GNOME session with no monitor (one started headless) a virtual monitor of the size below. Off, GNOME asks at the machine once, when a person first opens the desktop here.")
                    }
                }
                // A desktop of the host's own is Linux's alone.
                if host.os == "linux" || draft.headless {
                    Section {
                        Toggle("Desktop of Its Own (Headless)", isOn: $draft.headless)
                    } footer: {
                        Text("For a Linux machine with no screen, such as a server: the host runs a virtual display (Xvfb) with a desktop session in it, and that is the desktop shown here and given to agents. Programs the host starts after this open on it. Needs Xvfb installed.")
                    }
                    // The headless display's size, which a GNOME session with no monitor gets one of too.
                    if draft.headless || draft.gnomeDirect {
                        Section {
                            TextField("Size", text: $draft.headlessSize, prompt: Text(verbatim: "1920x1080"))
                                .font(.body.monospaced()).textInputAutocapitalization(.never).autocorrectionDisabled()
                            if draft.headless {
                                TextField("Session", text: $draft.headlessSession, prompt: Text(verbatim: "startxfce4"))
                                    .font(.body.monospaced()).textInputAutocapitalization(.never).autocorrectionDisabled()
                            }
                        } footer: {
                            if draft.headless {
                                Text("The command that starts the desktop in it, run with sh. Empty starts the first of Xfce, LXQt, LXDE, Openbox, IceWM or Fluxbox that is installed, or none.")
                            }
                        }
                    }
                    if draft.headless {
                        Section {
                            Picker("Shared By", selection: $draft.headlessSharing) {
                                ForEach(Self.sharings, id: \.0) { choice in
                                    VStack(alignment: .leading) {
                                        Text(choice.1)
                                        Text(choice.2).font(.footnote).foregroundStyle(.secondary)
                                    }
                                    .tag(choice.0)
                                }
                            }
                            .pickerStyle(.inline)
                        } footer: {
                            Text("Per project or per thread, each starts when first used, gets the DISPLAY of that thread's agents and shells, and stops once unused for a while. The host's own DISPLAY is then left as it was.")
                        }
                    }
                }
            }
        }
        .loading(model.value, error: model.error) { await load() }
        .navigationTitle("Desktop")
        .toolbar { saveButton(model, changed: model.value != draft) { await save() } }
        .task { await load() }
        // The person at the machine answers when they do: read the helper again until the question is gone.
        .task(id: helper.asking) {
            guard helper.asking != .unspecified, let inaba = session.inaba else { return }
            while (try? await Task.sleep(for: .seconds(3))) != nil {
                if let v = try? await inaba.host(host.id).desktop.getDesktopSettings(request: Inaba_V1_GetDesktopSettingsRequest()).value() {
                    helper = v.helper
                }
            }
        }
        .problemAlert($model.problem)
    }

    private func permission(_ p: Inaba_V1_DesktopPermission) -> Text {
        switch p {
        case .granted: Text("Allowed")
        case .denied: Text("Not Allowed")
        default: Text("Unknown")
        }
    }

    private var ours: Bool { helper.state == .stopped || helper.state == .running }
    private var waiting: Bool { asking || helper.asking != .unspecified }

    private var helperState: Text {
        if !helper.update.isEmpty { return Text("Update Available: \(helper.version) → \(helper.update)") }
        let state: Text = switch helper.state {
        case .notInstalled: Text("Not Installed")
        case .stopped: Text("Installed, Not Running")
        case .running: Text("Running")
        case .otherUser: Text("Installed for Another User")
        default: Text("Unknown")
        }
        return helper.version.isEmpty ? state : state + Text(verbatim: " (\(helper.version))")
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        let d = inaba.host(host.id).desktop
        await model.load { await d.getDesktopSettings(request: Inaba_V1_GetDesktopSettingsRequest()) }
        if let v = model.value {
            draft = v
            helper = v.helper
        }
        state = try? await d.getDesktopState(request: Inaba_V1_GetDesktopStateRequest()).value()
    }

    private func request(_ action: Inaba_V1_DesktopHelperAction) async {
        guard let inaba = session.inaba else { return }
        asking = true
        defer { asking = false }
        var req = Inaba_V1_RequestDesktopHelperRequest()
        req.action = action
        switch await inaba.host(host.id).desktop.requestDesktopHelper(request: req).result {
        case .success(let h):
            helper = h
            asked = true
        case .failure(let e): model.problem = Problem.describe(e)
        }
    }

    private func save() async {
        guard let inaba = session.inaba else { return }
        let d = inaba.host(host.id).desktop
        var next = draft
        next.headlessSize = next.headlessSize.trimmingCharacters(in: .whitespaces)
        next.headlessSession = next.headlessSession.trimmingCharacters(in: .whitespaces)
        // The helper is the host's to say, and desktopHelper sent true would ask to install it.
        next.desktopHelper = false
        next.clearHelper()
        await model.save { [next] in await d.saveDesktopSettings(request: next) }
        if let v = model.value {
            draft = v
            helper = v.helper
        }
        // What it shows changes with the desktop it is.
        state = try? await d.getDesktopState(request: Inaba_V1_GetDesktopStateRequest()).value()
    }
}

/// Whether files outside a thread's folder may be viewed from the thread.
struct FilesSettingsView: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    @State private var model = ModuleSettings<Inaba_V1_FilesSettings>()
    @State private var draft = Inaba_V1_FilesSettings()

    var body: some View {
        Form {
            if model.value != nil {
                Section {
                    Toggle("Allow Viewing Files Outside the Thread's Folder", isOn: $draft.outside)
                } footer: {
                    Text("Anyone who can use a thread can open any file this host's user can read, by its full path, to view it. Nothing outside the thread's folder is changed from here.")
                }
            }
        }
        .loading(model.value, error: model.error) { await load() }
        .navigationTitle("Files")
        .toolbar { saveButton(model, changed: model.value != draft) { await save() } }
        .task { await load() }
        .problemAlert($model.problem)
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        let f = inaba.host(host.id).files
        await model.load { await f.getFilesSettings(request: Inaba_V1_GetFilesSettingsRequest()) }
        if let v = model.value { draft = v }
    }

    private func save() async {
        guard let inaba = session.inaba else { return }
        let f = inaba.host(host.id).files
        await model.save { [draft] in await f.saveFilesSettings(request: draft) }
        if let v = model.value { draft = v }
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
