import InabaAPI
import PhotosUI
import SwiftUI

/// The agents a host runs, from its config file: whether each starts, turning them on and off, and changing them.
struct ProvidersView: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    @State private var configs: [Inaba_V1_ProviderConfig]?
    @State private var path = ""
    @State private var registry: [Inaba_V1_AcpAgent] = []
    @State private var error = ""
    @State private var checking = false
    @State private var adding = false
    @State private var problem: String?

    var body: some View {
        List {
            Section {
                ForEach(configs ?? [], id: \.id) { c in
                    NavigationLink {
                        ProviderDetailView(host: host, saved: c, registry: registry) { await load() }
                    } label: {
                        HStack(spacing: 12) {
                            AgentIcon(source: icon(c))
                            VStack(alignment: .leading, spacing: 2) {
                                Text(verbatim: c.displayName.isEmpty ? c.id : c.displayName)
                                ProviderStatusLine(config: c, checking: checking).font(.caption)
                            }
                            Spacer()
                            Toggle("Offered", isOn: Binding(get: { c.enabled }, set: { on in Task { await toggle(c, on) } }))
                                .labelsHidden()
                        }
                        .accessibilityElement(children: .combine)
                        // Combined, the switch is not reachable on its own; activating the row opens it.
                        .accessibilityAction(named: Text(c.enabled ? "Turn Off" : "Turn On")) { Task { await toggle(c, !c.enabled) } }
                    }
                }
            } footer: {
                VStack(alignment: .leading, spacing: 4) {
                    if let at = checkedAt { Text("Checked \(at, format: .relative(presentation: .named))") }
                    if !path.isEmpty { Text("Kept in \(path) on the host.") }
                }
            }
        }
        .loading(configs, error: error) { await load() }
        .navigationTitle("Providers")
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button("Add Provider", systemImage: "plus") { adding = true }
            }
            ToolbarItem(placement: .secondaryAction) {
                Button("Check Now", systemImage: "arrow.clockwise") { Task { await check() } }.disabled(checking)
            }
        }
        // Pulling checks every agent again, as Check now does.
        .refreshable { await check() }
        .task { await load(checkIfStale: true) }
        .sheet(isPresented: $adding) {
            SheetStack { AddProviderView(host: host, registry: registry) {
                // Checking starts every agent and can take minutes: the sheet closes once the list is read again.
                await load(added: true)
                Task { await check() }
            } }
        }
        .problemAlert($problem)
    }

    private var checkedAt: Date? {
        configs?.compactMap { $0.status.hasCheckedAt ? $0.status.checkedAt.date : nil }.max()
    }

    private func icon(_ c: Inaba_V1_ProviderConfig) -> String {
        HostAdmin.agentIcon(id: c.id, command: c.command, icon: c.icon, registry: registry) ?? ""
    }

    private func take(_ r: Inaba_V1_ListProviderConfigsResponse) {
        (configs, path, error) = (r.configs, r.path, "")
    }

    private func load(checkIfStale: Bool = false, added: Bool = false) async {
        guard let inaba = session.inaba else { return }
        let p = inaba.host(host.id).providers
        switch await p.listProviderConfigs(request: Inaba_V1_ListProviderConfigsRequest()).result {
        case .success(let r):
            take(r)
            let stale = r.configs.contains { $0.enabled && !$0.builtin && (!$0.status.hasCheckedAt || $0.status.checkedAt.date < .now.addingTimeInterval(-600)) }
            if checkIfStale, stale { await check() }
        case .failure(let e): error = Problem.describe(e)
        }
        // The ids the host suggests are free ones, so once one is taken they are read again.
        if registry.isEmpty || added, let r = try? await p.listAcpAgents(request: Inaba_V1_ListAcpAgentsRequest()).value() { registry = r.agents }
    }

    private func check() async {
        guard let inaba = session.inaba else { return }
        checking = true
        defer { checking = false }
        switch await inaba.host(host.id).providers.checkProviders(request: Inaba_V1_CheckProvidersRequest()).result {
        case .success(let r): take(r)
        case .failure(let e): problem = Problem.describe(e)
        }
    }

    private func toggle(_ c: Inaba_V1_ProviderConfig, _ on: Bool) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_SaveProviderConfigRequest()
        req.config = c
        req.config.enabled = on
        do {
            _ = try await inaba.host(host.id).providers.saveProviderConfig(request: req).value()
        } catch {
            problem = Problem.describe(error)
        }
        await load()
    }
}

/// Whether a provider's agent starts, from the last check.
struct ProviderStatusLine: View {
    let config: Inaba_V1_ProviderConfig
    var checking = false

    var body: some View {
        if !config.enabled {
            Text("Off").foregroundStyle(.secondary)
        } else if config.builtin {
            Text("Built in").foregroundStyle(.secondary)
        } else if !config.status.hasCheckedAt {
            Text(checking ? "Checking…" : "Not checked yet").foregroundStyle(.secondary)
        } else if config.status.ok {
            Label {
                Text(verbatim: [config.status.name, config.status.version].filter { !$0.isEmpty }.joined(separator: " "))
                    + (config.status.name.isEmpty ? Text("Ready") : Text(verbatim: ""))
            } icon: {
                Image(systemName: "checkmark.circle.fill").foregroundStyle(.green)
            }
            .foregroundStyle(.secondary)
        } else {
            Label {
                Text(verbatim: config.status.error.isEmpty ? String(localized: "Not found") : config.status.error).lineLimit(2)
            } icon: {
                Image(systemName: "exclamationmark.triangle.fill")
            }
            .foregroundStyle(.red)
        }
    }
}

/// An agent's picture: its own, or the ACP registry's; a chip when it has none.
struct AgentIcon: View {
    let source: String
    @ScaledMetric(relativeTo: .body) private var side = 26.0

    var body: some View {
        RemoteImage(source: source, fallback: "cpu")
            .frame(width: side, height: side)
            .clipShape(.rect(cornerRadius: 6))
            .accessibilityHidden(true)
    }
}

/// One provider: its picture and name, how it runs, its environment, and the models offered for it.
struct ProviderDetailView: View {
    @Environment(Session.self) private var session
    @Environment(\.dismiss) private var dismiss
    let host: Inaba_V1_Host
    let saved: Inaba_V1_ProviderConfig
    let registry: [Inaba_V1_AcpAgent]
    let onSaved: () async -> Void
    @State private var draft = Inaba_V1_ProviderConfig()
    @State private var command = ""
    @State private var terminal = ""
    @State private var resume = ""
    /// Lock Version turned on before a version is typed: the field stays until it is turned off.
    @State private var locking = false
    @State private var env: [EnvRow] = []
    @State private var photo: PhotosPickerItem?
    @State private var busy = false
    @State private var removing = false
    @State private var problem: String?
    /// The draft is taken once: coming back from the models screen keeps what was typed.
    @State private var loaded = false

    struct EnvRow: Identifiable {
        let id = UUID()
        var key: String
        var value: String
    }

    private var edited: Inaba_V1_ProviderConfig {
        var c = draft
        // Models are saved on their own screen, and the status is the host's: both as last read.
        (c.models, c.hiddenModels, c.status) = (saved.models, saved.hiddenModels, saved.status)
        if !c.builtin {
            (c.command, c.terminal, c.terminalResume) = (HostAdmin.words(command), HostAdmin.words(terminal), HostAdmin.words(resume))
            c.env = Dictionary(env.filter { !$0.key.trimmingCharacters(in: .whitespaces).isEmpty }.map { ($0.key.trimmingCharacters(in: .whitespaces), $0.value) }, uniquingKeysWith: { _, b in b })
        }
        return c
    }

    var body: some View {
        Form {
            Section {
                HStack(spacing: 14) {
                    AgentIcon(source: HostAdmin.agentIcon(id: draft.id, command: draft.command, icon: draft.icon, registry: registry) ?? "")
                        .scaleEffect(1.5).frame(width: 44, height: 44)
                    VStack(alignment: .leading) {
                        Text(verbatim: draft.id).font(.headline.monospaced())
                        ProviderStatusLine(config: saved).font(.caption)
                    }
                }
                PhotosPicker(selection: $photo, matching: .images) { Label("Change Icon", systemImage: "photo") }
                if !draft.icon.isEmpty { Button("Use the Registry's Icon") { draft.icon = "" } }
                TextField("Display Name", text: $draft.displayName, prompt: Text(verbatim: draft.id))
                Toggle("Offered for New Threads", isOn: $draft.enabled)
            }
            if !draft.builtin {
                Section {
                    field("Command", $command, prompt: "npx -y @agentclientprotocol/claude-agent-acp")
                    if let version = HostAdmin.packageVersion(HostAdmin.words(command)) {
                        Toggle("Lock Version", isOn: Binding(get: { locking || !version.isEmpty }, set: { on in
                            locking = on
                            // On, it keeps the version the agent last said it was, when the host checked it.
                            lock(on ? saved.status.version : "")
                        }))
                        if locking || !version.isEmpty {
                            TextField("Version", text: Binding(get: { version }, set: lock), prompt: Text(verbatim: "1.2.3"))
                                .font(.body.monospaced()).textInputAutocapitalization(.never).autocorrectionDisabled()
                        }
                    }
                    field("Terminal Command", $terminal, prompt: "claude")
                    field("Resume Command", $resume, prompt: "claude --resume {session}")
                    Toggle("Prompt Suggestions", isOn: Binding(get: { !draft.noPromptSuggestions }, set: { draft.noPromptSuggestions = !$0 }))
                } header: {
                    Text("Runtime")
                } footer: {
                    Text("The command starts the agent speaking ACP. The terminal command starts its own CLI, and the resume command continues a session in it: {session} becomes the session's id. Arguments are split at spaces.")
                        + Text(verbatim: "\n\n")
                        + Text("With Lock Version on, an npx or uvx agent stays at that version. Off, it starts the newest each time.")
                }
                Section("Environment") {
                    ForEach($env) { $row in
                        HStack {
                            TextField("Name", text: $row.key).font(.body.monospaced())
                            TextField("Value", text: $row.value).font(.body.monospaced())
                        }
                        .textInputAutocapitalization(.never).autocorrectionDisabled()
                    }
                    .onDelete { env.remove(atOffsets: $0) }
                    Button("Add Variable", systemImage: "plus") { env.append(EnvRow(key: "", value: "")) }
                }
            }
            if !saved.models.isEmpty {
                Section {
                    NavigationLink {
                        ProviderModelsView(host: host, saved: saved) { await onSaved() }
                    } label: {
                        LabeledContent("Models") { Text("\(saved.models.count - saved.hiddenModels.count) of \(saved.models.count) shown") }
                    }
                }
            }
            Section {
                Button("Revert Changes") { take() }.disabled(edited == saved)
                if !saved.builtin {
                    Button("Remove Provider", role: .destructive) { removing = true }
                }
            }
        }
        .navigationTitle(Text(verbatim: saved.displayName.isEmpty ? saved.id : saved.displayName))
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                if busy { ProgressView() } else { ConfirmButton("Save") { Task { await save() } }.disabled(edited == saved) }
            }
        }
        .onAppear {
            if !loaded { take(); loaded = true }
        }
        .onChange(of: photo) { _, item in Task { await usePhoto(item) } }
        .confirmationDialog(Text("Remove \(saved.id)?"), isPresented: $removing, titleVisibility: .visible) {
            Button("Remove", role: .destructive) { Task { await remove() } }
        } message: {
            Text("New threads cannot use it any more. Threads that used it keep their history.")
        }
        .problemAlert($problem)
    }

    private func field(_ title: LocalizedStringKey, _ text: Binding<String>, prompt: String) -> some View {
        TextField(title, text: text, prompt: Text(verbatim: prompt), axis: .vertical)
            .font(.body.monospaced()).textInputAutocapitalization(.never).autocorrectionDisabled()
            .accessibilityLabel(Text(title))
    }

    /// The command with its package at version, or following the newest for "".
    private func lock(_ version: String) {
        command = HostAdmin.withPackageVersion(HostAdmin.words(command), version).joined(separator: " ")
    }

    private func take() {
        draft = saved
        (command, terminal, resume) = (saved.command.joined(separator: " "), saved.terminal.joined(separator: " "), saved.terminalResume.joined(separator: " "))
        env = saved.env.sorted { $0.key < $1.key }.map { EnvRow(key: $0.key, value: $0.value) }
    }

    private func usePhoto(_ item: PhotosPickerItem?) async {
        guard let item else { return }
        photo = nil
        guard let data = try? await item.loadTransferable(type: Data.self), let url = Picture.dataURL(data, side: 64) else { return }
        guard url.utf8.count <= 128 << 10 else { problem = String(localized: "That picture is too large even when shrunk."); return }
        draft.icon = url
    }

    private func save() async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_SaveProviderConfigRequest()
        req.config = edited
        busy = true
        defer { busy = false }
        do {
            _ = try await inaba.host(host.id).providers.saveProviderConfig(request: req).value()
            await onSaved()
            dismiss()
        } catch {
            problem = Problem.describe(error)
        }
    }

    private func remove() async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_DeleteProviderConfigRequest()
        req.id = saved.id
        do {
            _ = try await inaba.host(host.id).providers.deleteProviderConfig(request: req).value()
            await onSaved()
            dismiss()
        } catch {
            problem = Problem.describe(error)
        }
    }
}

/// The models a provider's agent offered, each shown in the pickers or left out of them.
private struct ProviderModelsView: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    let saved: Inaba_V1_ProviderConfig
    let onSaved: () async -> Void
    @State private var hidden: Set<String> = []
    @State private var query = ""
    @State private var problem: String?

    private var listed: [Inaba_V1_SessionOption.Choice] {
        let q = query.trimmingCharacters(in: .whitespaces).lowercased()
        return saved.models.filter { q.isEmpty || $0.name.lowercased().contains(q) || $0.value.lowercased().contains(q) }
    }

    var body: some View {
        List {
            Section {
                ForEach(listed, id: \.value) { m in
                    Toggle(isOn: Binding(get: { !hidden.contains(m.value) }, set: { on in
                        if on { hidden.remove(m.value) } else { hidden.insert(m.value) }
                        Task { await save() }
                    })) {
                        Text(verbatim: m.name.isEmpty ? m.value : m.name)
                        if !m.description_p.isEmpty { Text(verbatim: m.description_p) }
                    }
                }
            } footer: {
                Text("Hidden models are left out of the pickers; a thread already on one keeps it.")
            }
        }
        .searchable(text: $query)
        .navigationTitle("Models")
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Menu("Show or Hide All", systemImage: "eye") {
                    Button("Show All") { hidden = []; Task { await save() } }
                    Button("Hide All") { hidden = Set(saved.models.map(\.value)); Task { await save() } }
                }
            }
        }
        .onAppear { hidden = Set(saved.hiddenModels) }
        .problemAlert($problem)
    }

    private func save() async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_SaveProviderConfigRequest()
        req.config = saved
        req.config.hiddenModels = saved.models.map(\.value).filter(hidden.contains)
        do {
            _ = try await inaba.host(host.id).providers.saveProviderConfig(request: req).value()
            await onSaved()
        } catch {
            problem = Problem.describe(error)
        }
    }
}
