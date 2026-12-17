import InabaAPI
import InabaUI
import SwiftUI

/// Every online host's threads in one list, as the watch's Recent: those asking for an answer, then those working, then
/// the latest of the rest, each saying its project and, with more than one host, its host; the offline hosts under them.
/// Read again every few seconds while the window is up, through each host's workspace, the one its thread opens with,
/// so a row's marks and actions are the host's own. Picked from the top of the hosts, as Mail's All Inboxes is.
struct RecentList: View {
    @Environment(\.scenePhase) private var scenePhase
    @Environment(Session.self) private var session
    /// The open thread's host and thread, "" for none.
    let hostID: String
    @Binding var threadID: String
    let reload: Int
    /// A host's workspace, one a window (RootView's).
    let workspace: (String) -> HostWorkspace?
    /// What was searched for: the threads whose title, project, host or agent says it, all of them, in place of the list.
    var query = ""
    /// The one host searched, as picked from its own screen; "" for every host.
    var scope = ""
    var title: LocalizedStringKey = "Recent"
    /// Its own rename and end dialogs are put up: off where another screen in front puts them up (RootView).
    var dialogs = true
    /// Shows a project's threads in its host's own list, for a project the search found.
    var onOpenProject: (_ host: String, _ project: String) -> Void = { _, _ in }
    /// Opens a thread as a notification does: its host, then it.
    let onOpen: (_ host: String, _ thread: String) -> Void
    @State private var hosts: [Inaba_V1_Host]?
    @State private var shown: [HostWorkspace] = []
    @State private var error = ""
    /// Hosts the last read said were online: one counts as offline only once two reads say so, as in the hosts list.
    @State private var wasOnline: Set<String> = []
    @State private var limit = RecentList.page
    /// Messages that say what was searched for, by host, asked of each once typing pauses.
    @State private var hits: [String: [Inaba_V1_SearchHit]] = [:]

    /// How many of the quiet threads are listed at first, and how many more each Show More adds.
    private static let page = 30

    private var selectedID: String { threadID.isEmpty ? "" : "\(hostID)/\(threadID)" }

    var body: some View {
        let byHost = Dictionary(shown.map { ($0.hostID, $0) }, uniquingKeysWith: { a, _ in a })
        let online = (hosts ?? []).filter(\.online)
        let offline = (hosts ?? []).filter { !$0.online }
        // Online, but its threads could not be read: said under the list, with why, as an offline host is.
        let failing = online.filter { byHost[$0.id]?.error.isEmpty == false }
        let all = online.flatMap { h in (byHost[h.id]?.threads ?? []).map { HostThread(host: h, thread: $0) } }
        let recent = RecentThreads(all, limit: limit)
        let q = query.trimmingCharacters(in: .whitespaces)
        let searched = online.filter { scope.isEmpty || $0.id == scope }
        let found = q.isEmpty ? [] : all.filter { t in
            guard scope.isEmpty || t.host.id == scope else { return false }
            let w = byHost[t.host.id]
            return [t.thread.title, w?.project(t.thread.projectID)?.name ?? "", t.host.name, w?.agentName(t.thread.provider) ?? ""]
                .contains { $0.localizedStandardContains(q) }
        }
        List(selection: Binding(get: { selectedID.isEmpty ? nil : selectedID }, set: { id in
            guard let id else { return threadID = "" }
            if let t = all.first(where: { $0.id == id }) { onOpen(t.host.id, t.thread.id) }
        })) {
            if !q.isEmpty {
                section(found.isEmpty ? nil : "Threads", found, byHost)
                messages(searched, all, byHost)
                projects(searched, q, byHost)
            } else {
                section("Needs you", recent.asks, byHost)
                section("Working", recent.working, byHost)
                section(recent.asks.isEmpty && recent.working.isEmpty ? nil : "Earlier", recent.earlier, byHost)
                if recent.more > 0 {
                    Button("Show More", systemImage: "chevron.down") { limit += Self.page }
                        .selectionDisabled()
                }
                // Said rather than left out: their threads are not in the list above.
                if !failing.isEmpty {
                    Section {
                        ForEach(failing, id: \.id) { h in
                            Label {
                                VStack(alignment: .leading, spacing: 2) {
                                    Text("Can't Reach \(h.name)")
                                    Text(verbatim: byHost[h.id]?.error ?? "").font(.caption).foregroundStyle(.secondary)
                                }
                            } icon: {
                                Image(systemName: "exclamationmark.triangle").foregroundStyle(.red)
                            }
                            .selectionDisabled()
                        }
                    }
                }
                if !offline.isEmpty {
                    Section("Offline") {
                        ForEach(offline, id: \.id) { h in
                            Label {
                                VStack(alignment: .leading, spacing: 2) {
                                    Text(verbatim: h.name)
                                    Text("Its threads show once it is back.").font(.caption).foregroundStyle(.secondary)
                                }
                            } icon: {
                                HostIcon(host: h)
                            }
                            .selectionDisabled()
                        }
                    }
                }
            }
        }
        .listStyle(.sidebar)
        .overlay {
            if hosts == nil, !error.isEmpty {
                ContentUnavailableView {
                    Label("Can't Reach the Server", systemImage: "wifi.exclamationmark")
                } description: {
                    Text(verbatim: error)
                } actions: {
                    Button("Try Again") { Task { await load(account: true) } }
                }
            } else if hosts?.isEmpty == true {
                ContentUnavailableView("No Hosts", systemImage: "server.rack", description: Text("Add a computer to start."))
            } else if hosts == nil || (all.isEmpty && online.contains { h in byHost[h.id].map { $0.threads == nil && $0.error.isEmpty } ?? true }) {
                ProgressView()
            } else if !q.isEmpty, found.isEmpty, searched.allSatisfy({ (hits[$0.id] ?? []).isEmpty }),
                      !searched.contains(where: { h in byHost[h.id]?.projects?.contains { !$0.archived && $0.name.localizedStandardContains(q) } == true }) {
                ContentUnavailableView.search(text: q)
            } else if all.isEmpty, offline.isEmpty, failing.isEmpty {
                ContentUnavailableView("No Threads", systemImage: "text.bubble")
            }
        }
        .safeAreaInset(edge: .bottom) {
            if hosts != nil, !error.isEmpty { ProblemBanner(text: error) }
        }
        .navigationTitle(title)
        .task(id: "\(query) \(scope)") { await search() }
        .refreshable { await load(account: true) }
        .task(id: "\(reload) \(scenePhase != .background)") {
            guard scenePhase != .background else { return }
            // The account's marks each time it comes back, as a host's list reads them.
            var account = true
            while !Task.isCancelled {
                await load(account: account)
                account = false
                try? await Task.sleep(for: .seconds(5))
            }
        }
        // Each host's rename and end dialogs, and its alert, over the list.
        .background {
            ForEach(shown, id: \.hostID) { w in
                Color.clear.modifier(WorkspaceDialogs(workspace: w, enabled: dialogs) { t in
                    if w.hostID == hostID, t.id == threadID { threadID = "" }
                })
            }
        }
    }

    /// The messages found, each opening its thread; with more than one host, the host's name on each.
    @ViewBuilder private func messages(_ searched: [Inaba_V1_Host], _ all: [HostThread], _ byHost: [String: HostWorkspace]) -> some View {
        let found = searched.flatMap { h in (hits[h.id] ?? []).map { (h, $0) } }
        if !found.isEmpty {
            Section("Messages") {
                ForEach(found, id: \.1) { h, hit in
                    NavigationLink(value: "\(h.id)/\(hit.threadID)") {
                        SearchHitRow(hit: hit, thread: all.first { $0.id == "\(h.id)/\(hit.threadID)" }?.thread)
                    }
                }
            }
        }
    }

    /// The projects whose name says what was searched for, each opening its threads in its host's list.
    @ViewBuilder private func projects(_ searched: [Inaba_V1_Host], _ q: String, _ byHost: [String: HostWorkspace]) -> some View {
        let found = searched.flatMap { h in (byHost[h.id]?.projects ?? []).filter { !$0.archived && $0.name.localizedStandardContains(q) }.map { (h, $0) } }
        if !found.isEmpty {
            Section("Projects") {
                ForEach(found, id: \.1.id) { h, p in
                    Button { onOpenProject(h.id, p.id) } label: {
                        Label {
                            Text(verbatim: (hosts?.count ?? 0) > 1 ? "\(p.name) · \(h.name)" : p.name)
                        } icon: { ProjectIcon(project: p) }
                    }
                    .selectionDisabled()
                }
            }
        }
    }

    /// The messages that say what was typed, of each host searched, asked once typing pauses.
    private func search() async {
        let q = query.trimmingCharacters(in: .whitespacesAndNewlines)
        guard q.count >= 2 else { return hits = [:] }
        try? await Task.sleep(for: .milliseconds(200))
        guard !Task.isCancelled else { return }
        var found: [String: [Inaba_V1_SearchHit]] = [:]
        await withTaskGroup(of: (String, [Inaba_V1_SearchHit]).self) { group in
            for w in shown where scope.isEmpty || w.hostID == scope {
                group.addTask {
                    let r = try? await w.inaba.host(w.hostID).threads.searchThreads(request: .with { $0.query = q }).value()
                    return (w.hostID, r?.hits ?? [])
                }
            }
            for await (id, h) in group { found[id] = h }
        }
        guard !Task.isCancelled else { return }
        hits = found
    }

    @ViewBuilder private func section(_ title: LocalizedStringKey?, _ items: [HostThread], _ byHost: [String: HostWorkspace]) -> some View {
        if !items.isEmpty {
            Section {
                ForEach(items) { t in
                    if let w = byHost[t.host.id] { row(t, w) }
                }
            } header: {
                if let title { Text(title) }
            }
        }
    }

    private func row(_ t: HostThread, _ w: HostWorkspace) -> some View {
        let p = w.project(t.thread.projectID)
        let project = p?.name ?? String(localized: "No project")
        return NavigationLink(value: t.id) {
            // The host only where there is more than one to tell apart.
            ThreadRow(thread: t.thread, agent: w.agentName(t.thread.provider),
                      unread: t.id != selectedID && t.thread.isUnread(marks: w.marks),
                      muted: w.snoozes.thread(t.thread.id),
                      project: (hosts?.count ?? 0) > 1 ? "\(project) · \(t.host.name)" : project, projectIcon: p)
        }
        .modifier(ThreadActions(workspace: w, thread: t.thread, shown: t.id == selectedID, onOpen: { onOpen(t.host.id, $0) }))
    }

    /// The hosts, then the threads of each online one through its workspace; with account, the marks, snoozes and agents too.
    private func load(account: Bool) async {
        guard let inaba = session.inaba else { return }
        switch await inaba.hosts.listHosts(request: Inaba_V1_ListHostsRequest()).result {
        case .success(let r):
            var list = r.hosts
            for i in list.indices where !list[i].online && wasOnline.contains(list[i].id) { list[i].online = true }
            wasOnline = Set(r.hosts.filter(\.online).map(\.id))
            list.sort { ($0.online ? 0 : 1, $0.name.localizedLowercase) < ($1.online ? 0 : 1, $1.name.localizedLowercase) }
            let now = list.filter(\.online).compactMap { workspace($0.id) }
            let unread = now.filter { w in account || !shown.contains { $0 === w } }
            // A host whose threads could not be read keeps those it had, as on the watch: its workspace keeps them.
            await withTaskGroup(of: Void.self) { group in
                for w in now { group.addTask { await w.refresh() } }
                for w in unread { group.addTask { await w.refreshAccount() } }
            }
            shown = now
            if list != hosts { hosts = list }
            error = ""
        case .failure(let e):
            error = Problem.describe(e)
        }
    }
}
