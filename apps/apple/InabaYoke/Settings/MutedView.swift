import InabaAPI
import SwiftUI

/// The threads and projects muted on each host, to unmute. Muting quiets finished turns only; questions and failures still notify.
struct MutedView: View {
    @Environment(Session.self) private var session
    @State private var groups: [(host: Inaba_V1_Host, snoozes: [Inaba_V1_Snooze])]?
    @State private var names: [String: String] = [:]
    @State private var error = ""
    @State private var problem: String?

    var body: some View {
        List {
            ForEach(groups ?? [], id: \.host.id) { g in
                Section {
                    ForEach(g.snoozes, id: \.targetID) { s in
                        row(s)
                            .swipeActions {
                                Button("Unmute", systemImage: "bell") { Task { await clear(s) } }.tint(.accentColor)
                            }
                            .contextMenu {
                                Button("Unmute", systemImage: "bell") { Task { await clear(s) } }
                            }
                    }
                } header: {
                    Text(verbatim: g.host.name)
                }
            }
        }
        .overlay {
            if let groups, groups.isEmpty {
                ContentUnavailableView("Nothing Muted", systemImage: "bell.slash", description: Text("Mute a thread or a project from its menu. Muting quiets finished turns only; questions and failures still notify."))
            } else {
                LoadingOverlay(loaded: groups != nil, error: error, retry: load)
            }
        }
        .navigationTitle("Muted")
        .refreshable { await load() }
        .task { await load() }
        .problemAlert($problem)
    }

    private func row(_ s: Inaba_V1_Snooze) -> some View {
        HStack {
            Label {
                VStack(alignment: .leading, spacing: 2) {
                    if let name = names[s.targetID] {
                        Text(verbatim: name)
                    } else {
                        Text(verbatim: s.targetID).font(.body.monospaced())
                    }
                    Group {
                        if s.hasUntil {
                            Text("Until \(s.until.date.formatted(date: .abbreviated, time: .shortened))")
                        } else {
                            Text("Forever")
                        }
                    }
                    .font(.caption).foregroundStyle(.secondary)
                }
            } icon: {
                Image(systemName: s.kind == .project ? "folder" : "bubble.left")
            }
            Spacer()
            Button("Unmute") { Task { await clear(s) } }
                .buttonStyle(.borderless)
        }
        .accessibilityElement(children: .combine)
        .accessibilityValue(s.kind == .project ? Text("Project") : Text("Thread"))
        .accessibilityAction(named: "Unmute") { Task { await clear(s) } }
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        do {
            let hosts = try await inaba.hosts.listHosts(request: Inaba_V1_ListHostsRequest()).value().hosts
            var found: [(host: Inaba_V1_Host, snoozes: [Inaba_V1_Snooze])] = []
            for h in hosts {
                var req = Inaba_V1_ListSnoozesRequest()
                req.hostID = h.id
                let live = try await inaba.notifications.listSnoozes(request: req).value().snoozes.filter { !$0.hasUntil || $0.until.date > .now }
                    .map { s in var s = s; s.hostID = h.id; return s }
                if !live.isEmpty { found.append((h, live)) }
            }
            groups = found.sorted { $0.host.name.localizedLowercase < $1.host.name.localizedLowercase }
            error = ""
            for g in found where g.host.online { await name(g.snoozes, on: inaba.host(g.host.id)) }
        } catch {
            self.error = Problem.describe(error)
        }
    }

    /// Names are a nicety: anything the host cannot answer stays shown by its id.
    private func name(_ snoozes: [Inaba_V1_Snooze], on host: InabaHost) async {
        if snoozes.contains(where: { $0.kind == .project }),
           let projects = try? await host.projects.listProjects(request: Inaba_V1_ListProjectsRequest()).value().projects {
            for p in projects { names[p.id] = p.name }
        }
        for s in snoozes where s.kind == .thread {
            var req = Inaba_V1_GetThreadRequest()
            req.threadID = s.targetID
            if let t = try? await host.threads.getThread(request: req).value(), !t.title.isEmpty { names[s.targetID] = t.title }
        }
    }

    private func clear(_ s: Inaba_V1_Snooze) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_ClearSnoozeRequest()
        (req.hostID, req.kind, req.targetID) = (s.hostID, s.kind, s.targetID)
        do {
            _ = try await inaba.notifications.clearSnooze(request: req).value()
            groups = groups?.compactMap { g in
                let left = g.snoozes.filter { $0.targetID != s.targetID || $0.hostID != s.hostID }
                return left.isEmpty ? nil : (g.host, left)
            }
        } catch {
            problem = Problem.describe(error)
        }
    }
}
