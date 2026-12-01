import InabaAPI
import SwiftUI

/// A well-known agent: how it starts when the registry cannot be reached, and its own CLI.
struct AgentPreset: Identifiable {
    let id: String
    let registry: String
    let name: String
    let command: String
    var terminal = ""
    var resume = ""

    // The agents most people want, first. Their commands come from the ACP registry when it answers, pinned to its version.
    static let featured: [AgentPreset] = [
        .init(id: "claude", registry: "claude-acp", name: "Claude", command: "npx -y @agentclientprotocol/claude-agent-acp", terminal: "claude", resume: "claude --resume {session}"),
        .init(id: "codex", registry: "codex-acp", name: "Codex", command: "npx -y @agentclientprotocol/codex-acp", terminal: "codex", resume: "codex resume {session}"),
        .init(id: "gemini", registry: "gemini", name: "Gemini CLI", command: "npx -y @google/gemini-cli --acp", terminal: "gemini"),
        .init(id: "copilot", registry: "github-copilot-cli", name: "GitHub Copilot", command: "npx -y @github/copilot --acp", terminal: "copilot"),
        // Published in the registry only as a download; this runs the CLI already installed.
        .init(id: "opencode", registry: "opencode", name: "OpenCode", command: "opencode acp", terminal: "opencode"),
        .init(id: "grok", registry: "grok-build", name: "Grok", command: "npx -y @xai-official/grok agent stdio", terminal: "grok"),
        .init(id: "qwen", registry: "qwen-code", name: "Qwen Code", command: "npx -y @qwen-code/qwen-code --acp", terminal: "qwen"),
        .init(id: "kilo", registry: "kilo", name: "Kilo", command: "npx -y @kilocode/cli acp"),
    ]

    static let registryIDs = Dictionary(uniqueKeysWithValues: featured.map { ($0.id, $0.registry) })
}

/// Adding a provider: which agent, from the well-known ones or the ACP registry; then what to call it and how it runs.
struct AddProviderView: View {
    @Environment(\.dismiss) private var dismiss
    let host: Inaba_V1_Host
    let registry: [Inaba_V1_AcpAgent]
    let taken: [String]
    let onAdded: () async -> Void
    @State private var query = ""
    @State private var draft: Inaba_V1_ProviderConfig?

    private var listed: [Inaba_V1_AcpAgent] {
        let q = query.trimmingCharacters(in: .whitespaces).lowercased()
        return registry.filter { q.isEmpty || $0.name.lowercased().contains(q) || $0.description_p.lowercased().contains(q) }
    }

    var body: some View {
        List {
            if query.isEmpty {
                Section("Featured") {
                    ForEach(AgentPreset.featured) { p in
                        Button { draft = config(p) } label: {
                            HStack(spacing: 12) {
                                AgentIcon(source: registry.first { $0.id == p.registry }?.icon ?? "")
                                Text(verbatim: p.name).foregroundStyle(.primary)
                            }
                        }
                    }
                }
            }
            Section {
                ForEach(listed, id: \.id) { a in
                    Button { draft = config(a) } label: {
                        HStack(spacing: 12) {
                            AgentIcon(source: a.icon)
                            VStack(alignment: .leading, spacing: 2) {
                                Text(verbatim: a.name).foregroundStyle(.primary)
                                Text(verbatim: a.description_p).font(.caption).foregroundStyle(.secondary).lineLimit(2)
                            }
                        }
                    }
                }
                Button("Something Else") { draft = blank }
            } header: {
                Text("ACP Registry")
            } footer: {
                if registry.isEmpty { Text("The registry could not be reached; the featured agents still work.") }
            }
        }
        .searchable(text: $query, prompt: Text("Search the registry"))
        .navigationTitle("Add Provider")
        .navigationBarTitleDisplayMode(.inline)
        .navigationDestination(item: Binding(get: { draft.map(Draft.init) }, set: { draft = $0?.config })) { d in
            NewProviderForm(host: host, draft: d.config) {
                await onAdded()
                dismiss()
            }
        }
    }

    private struct Draft: Hashable {
        let config: Inaba_V1_ProviderConfig
    }

    private var blank: Inaba_V1_ProviderConfig {
        var c = Inaba_V1_ProviderConfig()
        c.enabled = true
        return c
    }

    private func config(_ p: AgentPreset) -> Inaba_V1_ProviderConfig {
        let r = registry.first { $0.id == p.registry }
        var c = blank
        (c.id, c.displayName) = (HostAdmin.freeID(p.id, taken: taken), p.name)
        c.command = r.map(\.command).flatMap { $0.isEmpty ? nil : $0 } ?? HostAdmin.words(p.command)
        (c.terminal, c.terminalResume, c.env) = (HostAdmin.words(p.terminal), HostAdmin.words(p.resume), r?.env ?? [:])
        return c
    }

    private func config(_ a: Inaba_V1_AcpAgent) -> Inaba_V1_ProviderConfig {
        var c = blank
        let id = a.id.hasSuffix("-acp") ? String(a.id.dropLast(4)) : a.id
        (c.id, c.displayName, c.command, c.env) = (HostAdmin.freeID(id, taken: taken), a.name, a.command, a.env)
        return c
    }
}

/// What to call the new provider and how it runs, then adding it.
private struct NewProviderForm: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    @State var draft: Inaba_V1_ProviderConfig
    let onAdded: () async -> Void
    @State private var command = ""
    @State private var terminal = ""
    @State private var resume = ""
    @State private var env = ""
    @State private var busy = false
    @State private var problem: String?

    private var validID: Bool {
        !draft.id.isEmpty && draft.id.allSatisfy { ($0.isASCII && ($0.isLowercase || $0.isNumber)) || $0 == "-" || $0 == "_" }
    }

    var body: some View {
        Form {
            Section {
                TextField("ID", text: $draft.id).font(.body.monospaced()).textInputAutocapitalization(.never).autocorrectionDisabled()
                TextField("Display Name", text: $draft.displayName)
            } header: {
                Text("Identity")
            } footer: {
                Text("Lowercase letters, digits, - and _. Threads record it, so renaming is adding anew.")
            }
            Section {
                field("Command", $command, prompt: "npx -y @agentclientprotocol/claude-agent-acp")
                field("Terminal Command", $terminal, prompt: "claude")
                field("Resume Command", $resume, prompt: "claude --resume {session}")
            } header: {
                Text("Runtime")
            } footer: {
                Text("The command starts the agent speaking ACP; the others are optional. Arguments are split at spaces.")
            }
            Section("Environment") {
                TextField("Environment", text: $env, prompt: Text(verbatim: "KEY=value"), axis: .vertical)
                    .lineLimit(2...8).font(.body.monospaced()).textInputAutocapitalization(.never).autocorrectionDisabled()
            }
        }
        .navigationTitle(Text(verbatim: draft.displayName.isEmpty ? String(localized: "New Provider") : draft.displayName))
        .navigationBarTitleDisplayMode(.inline)
        .toolbar {
            ToolbarItem(placement: .confirmationAction) {
                if busy { ProgressView() } else { Button("Add") { Task { await add() } }.disabled(!validID || HostAdmin.words(command).isEmpty) }
            }
        }
        .onAppear {
            (command, terminal, resume) = (draft.command.joined(separator: " "), draft.terminal.joined(separator: " "), draft.terminalResume.joined(separator: " "))
            env = HostAdmin.lines(draft.env, separator: "=")
        }
        .problemAlert($problem)
    }

    private func field(_ title: LocalizedStringKey, _ text: Binding<String>, prompt: String) -> some View {
        TextField(title, text: text, prompt: Text(verbatim: prompt), axis: .vertical)
            .font(.body.monospaced()).textInputAutocapitalization(.never).autocorrectionDisabled()
            .accessibilityLabel(Text(title))
    }

    private func add() async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_SaveProviderConfigRequest()
        req.config = draft
        (req.config.command, req.config.terminal, req.config.terminalResume) = (HostAdmin.words(command), HostAdmin.words(terminal), HostAdmin.words(resume))
        req.config.env = HostAdmin.pairs(env, separator: "=")
        busy = true
        defer { busy = false }
        do {
            _ = try await inaba.host(host.id).providers.saveProviderConfig(request: req).value()
            await onAdded()
        } catch {
            problem = Problem.describe(error)
        }
    }
}
