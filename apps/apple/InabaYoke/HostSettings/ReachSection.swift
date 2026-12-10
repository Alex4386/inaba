import InabaAPI
import SwiftUI

/// Where agents at one level of a host may reach through inaba's agent tools, beyond their own threads and project:
/// the web UI's ReachEditor.tsx and the Android app's ReachSection.kt. The host's, a project's and a thread's are the
/// same sections of a Form; the narrower overrides the wider. Saved with its own button, as whoever saves it is who
/// the agents act as.
struct ReachSection: View {
    @Environment(Session.self) private var session
    let host: Inaba_V1_Host
    var projectID = ""
    var threadID = ""
    var disabled = false

    private enum Mode: Hashable { case inherit, nothing, reach }

    /// The level's own list, nil where it follows the level below.
    @State private var own: Inaba_V1_AgentReach?
    @State private var read = false
    @State private var error = ""
    @State private var problem: String?
    @State private var hosts: [Inaba_V1_Host] = []
    /// The projects of each host, read as it is picked.
    @State private var projects: [String: [Inaba_V1_Project]] = [:]
    @State private var mode = Mode.nothing
    @State private var draft = Inaba_V1_AgentReach()
    @State private var saving = false

    private var inherits: Bool { !projectID.isEmpty || !threadID.isEmpty }

    var body: some View {
        Section {
            if read {
                Picker("Reach Other Threads", selection: $mode) {
                    if inherits { Text("Follow the Host's or Project's").tag(Mode.inherit) }
                    Text("Nothing").tag(Mode.nothing)
                    Text("Chosen Hosts").tag(Mode.reach)
                }
                .disabled(disabled)
            } else if error.isEmpty {
                ProgressView()
            } else {
                Text(verbatim: error).foregroundStyle(.red)
            }
        } header: {
            // The one view always shown, whichever rows are: what the section reads hangs on it, once.
            Text("Reach Other Threads")
                .task(id: host.id + "/" + projectID + "/" + threadID) { await load() }
                .task(id: draft.targets.map(\.hostID)) { await loadProjects() }
                .problemAlert($problem)
        } footer: {
            VStack(alignment: .leading, spacing: 4) {
                Text("Lets agents use inaba's tools to message other threads, start threads and hand their work over, on this host or others. The person in the thread is asked each time, unless auto mode is on. Agents act as whoever saves this, on the hosts chosen here: anyone who can run a thread here, and any agent running here, uses that access.")
                Text(inherits ? "Overrides the setting it would otherwise follow." : "For every thread on this host, unless its project or the thread itself says otherwise.")
            }
        }
        if read {
            if mode == .reach {
                Section {
                    Toggle("Any Host I Can Use", isOn: $draft.anyHost).disabled(disabled)
                } footer: {
                    Text("Every host you can use, now and later, with all their projects.")
                }
                if !draft.anyHost {
                    ForEach(hosts, id: \.id) { h in
                        Section {
                            Toggle(isOn: hostBinding(h.id)) {
                                if h.id == host.id { Text("\(h.name) (This Host)") } else { Text(verbatim: h.name) }
                            }
                            if draft.targets.contains(where: { $0.hostID == h.id }) {
                                Toggle("All Projects", isOn: allBinding(h.id))
                                ForEach(projects[h.id] ?? [], id: \.id) { p in
                                    Toggle(isOn: projectBinding(h.id, p.id)) { Text(verbatim: p.name) }
                                }
                            }
                        }
                        .disabled(disabled)
                    }
                }
                Section {
                    Toggle("Auto Mode", isOn: $draft.auto).disabled(disabled)
                } footer: {
                    Text("Agents go ahead without asking. They still reach only what is chosen here, and a message passes through at most three agents.")
                }
            }
            Section {
                Button {
                    Task { await save() }
                } label: {
                    HStack {
                        Text("Save")
                        if saving { ProgressView() }
                    }
                }
                .disabled(disabled || saving)
            } footer: {
                VStack(alignment: .leading, spacing: 4) {
                    if mode == .reach { Text("Agents here will act as you on these hosts.") }
                    if let own, !own.setBy.isEmpty { Text("Set by \(own.setByName.isEmpty ? own.setBy : own.setByName): agents here act as them.") }
                    if let own, !own.lostHosts.isEmpty {
                        Text("No longer reached, as whoever set this cannot use them now: \(own.lostHosts.map { id in hosts.first { $0.id == id }?.name ?? id }.joined(separator: ", "))")
                            .foregroundStyle(.orange)
                    }
                }
            }
        }
    }

    private func hostBinding(_ id: String) -> Binding<Bool> {
        Binding {
            draft.targets.contains { $0.hostID == id }
        } set: { on in
            if on {
                var t = Inaba_V1_ReachTarget()
                t.hostID = id
                draft.targets.append(t)
            } else {
                draft.targets.removeAll { $0.hostID == id }
            }
        }
    }

    /// All of a host's projects: no project named. Turned off by picking one.
    private func allBinding(_ id: String) -> Binding<Bool> {
        Binding {
            draft.targets.first { $0.hostID == id }?.projectIds.isEmpty ?? false
        } set: { on in
            if on, let i = draft.targets.firstIndex(where: { $0.hostID == id }) { draft.targets[i].projectIds = [] }
        }
    }

    private func projectBinding(_ id: String, _ project: String) -> Binding<Bool> {
        Binding {
            draft.targets.first { $0.hostID == id }?.projectIds.contains(project) ?? false
        } set: { on in
            guard let i = draft.targets.firstIndex(where: { $0.hostID == id }) else { return }
            if on { draft.targets[i].projectIds.append(project) } else { draft.targets[i].projectIds.removeAll { $0 == project } }
        }
    }

    private func take(_ all: Inaba_V1_AgentReaches) {
        let level: Inaba_V1_AgentReach? = !threadID.isEmpty ? all.threads[threadID] : !projectID.isEmpty ? all.projects[projectID] : all.hasHost ? all.host : nil
        own = level
        if let level {
            mode = level.anyHost || !level.targets.isEmpty ? .reach : .nothing
        } else {
            mode = inherits ? .inherit : .nothing
        }
        draft = level ?? Inaba_V1_AgentReach()
        read = true
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_GetAgentReachRequest()
        req.hostID = host.id
        switch await inaba.agentReach.getAgentReach(request: req).result {
        case .success(let all): take(all)
        case .failure(let e): error = Problem.describe(e)
        }
        if let r = try? await inaba.hosts.listHosts(request: Inaba_V1_ListHostsRequest()).value() { hosts = r.hosts }
    }

    private func loadProjects() async {
        guard let inaba = session.inaba else { return }
        for id in draft.targets.map(\.hostID) where projects[id] == nil {
            let r = try? await inaba.host(id).projects.listProjects(request: Inaba_V1_ListProjectsRequest()).value()
            projects[id] = (r?.projects ?? []).filter { !$0.archived }
        }
    }

    private func save() async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_SetAgentReachRequest()
        (req.hostID, req.projectID, req.threadID) = (host.id, projectID, threadID)
        switch mode {
        case .inherit: break
        case .nothing: req.reach = Inaba_V1_AgentReach()
        case .reach: req.reach = draft
        }
        saving = true
        defer { saving = false }
        switch await inaba.agentReach.setAgentReach(request: req).result {
        case .success(let all): take(all)
        case .failure(let e): problem = Problem.describe(e)
        }
    }
}
