import InabaAPI
import SwiftUI

/// A thread of one of the account's hosts, as the watch lists it.
struct WatchThread: Identifiable, Hashable {
    let host: Inaba_V1_Host
    var thread: Inaba_V1_Thread
    var id: String { host.id + "/" + thread.id }
}

/// An online host and its projects, as the watch lists them.
struct WatchHost: Hashable {
    let host: Inaba_V1_Host
    let projects: [Inaba_V1_Project]
}

/// A host's project in the list, or its threads in none ("" for the project).
private struct ProjectRoute: Hashable {
    let host: String
    let project: String
}

/// The online hosts' threads on two pages: Recent, every host's in one list, those asking for an answer first,
/// then those working, then the rest, last active first; and All, by host, then project, as the iPhone lists
/// them. Read again every few seconds while it is on screen.
struct ThreadsView: View {
    @Environment(WatchSession.self) private var session
    let inaba: Inaba
    @State private var threads: [WatchThread]?
    @State private var hosts: [WatchHost] = []
    @State private var error = ""
    @State private var path = NavigationPath()
    /// How hosts and their projects are ordered, as the iPhone orders projects.
    @AppStorage("projectSort") private var sort = ProjectSort.recent
    @State private var sorting = false
    /// The host whose menu is open, from the ellipsis over its projects.
    @State private var hostMenu: Inaba_V1_Host?

    /// How many of the quiet ones are listed: the watch is for what is going on now.
    private static let recent = 20

    var body: some View {
        NavigationStack(path: $path) {
            TabView {
                List {
                    let all = threads ?? []
                    let asks = all.filter { $0.thread.status == .waiting }
                    let working = all.filter { $0.thread.status != .waiting && $0.thread.isWorking }
                    let rest = all.filter { $0.thread.status != .waiting && !$0.thread.isWorking }.prefix(Self.recent)
                    section("Needs you", asks)
                    section("Working", working)
                    section(asks.isEmpty && working.isEmpty ? nil : "Earlier", Array(rest))
                }
                .overlay { loading(empty: threads?.isEmpty == true) }
                .navigationTitle("Recent")

                List(sortedHosts, id: \.host.id) { h in
                    NavigationLink(value: h) { HostRow(host: h.host, threads: threads(of: h.host.id)) }
                }
                .overlay { loading(empty: threads != nil && hosts.isEmpty) }
                .navigationTitle("All")
                // Where Messages puts its filter.
                .toolbar {
                    ToolbarItem(placement: .topBarLeading) {
                        Button("Sort By", systemImage: "line.3.horizontal.decrease") { sorting = true }
                    }
                }
                .sheet(isPresented: $sorting) {
                    List {
                        Picker("Sort By", selection: $sort) {
                            Text("Most Recent").tag(ProjectSort.recent)
                            Text("Name").tag(ProjectSort.name)
                            Text("Date Added").tag(ProjectSort.created)
                        }
                        .pickerStyle(.inline)
                    }
                    .onChange(of: sort) { sorting = false }
                }
            }
            .tabViewStyle(.verticalPage)
            .navigationDestination(for: WatchThread.self) { t in
                ThreadScreen(inaba: inaba, item: t)
            }
            .navigationDestination(for: WatchHost.self) { h in
                // As last read, not as when it was opened.
                hostScreen(hosts.first { $0.host.id == h.host.id } ?? h)
            }
            .navigationDestination(for: ProjectRoute.self) { r in
                projectScreen(r)
            }
        }
        .task {
            while !Task.isCancelled {
                await load()
                try? await Task.sleep(for: .seconds(10))
            }
        }
        .onChange(of: session.opened, initial: true) { _, route in
            guard let route, let thread = route.thread else { return }
            session.opened = nil
            Task { await open(host: route.host, thread: thread) }
        }
    }

    /// What a page shows before the first read, when it failed, or when there is nothing.
    @ViewBuilder private func loading(empty: Bool) -> some View {
        if threads == nil {
            if error.isEmpty { ProgressView() } else { Text(error).font(.footnote).foregroundStyle(.secondary).multilineTextAlignment(.center) }
        } else if empty {
            ContentUnavailableView("No Threads", systemImage: "text.bubble")
        }
    }

    /// The hosts in the order picked: last active first, by name, or last added first.
    private var sortedHosts: [WatchHost] {
        var last: [String: Date] = [:]
        for t in threads ?? [] { last[t.host.id] = max(last[t.host.id] ?? .distantPast, t.thread.lastActive) }
        return hosts.sorted { a, b in
            switch sort {
            case .name: a.host.name.localizedStandardCompare(b.host.name) == .orderedAscending
            case .created: a.host.createdAt.date > b.host.createdAt.date
            case .recent: (last[a.host.id] ?? .distantPast) > (last[b.host.id] ?? .distantPast)
            }
        }
    }

    private func threads(of host: String) -> [WatchThread] {
        (threads ?? []).filter { $0.host.id == host }
    }

    /// A host's projects, pinned first and then in the order picked, as the iPhone sorts them, and its threads in none.
    private func hostScreen(_ h: WatchHost) -> some View {
        let list = threads(of: h.host.id)
        let known = Set(h.projects.map(\.id))
        let floating = list.filter { !known.contains($0.thread.projectID) }
        return List {
            ForEach(sortProjects(h.projects, threads: list.map(\.thread), by: sort), id: \.id) { p in
                NavigationLink(value: ProjectRoute(host: h.host.id, project: p.id)) {
                    ProjectRow(name: p.name, threads: list.filter { $0.thread.projectID == p.id })
                }
            }
            if !floating.isEmpty {
                NavigationLink(value: ProjectRoute(host: h.host.id, project: "")) {
                    ProjectRow(name: String(localized: "Other Threads"), threads: floating)
                }
            }
        }
        .overlay { if h.projects.isEmpty && floating.isEmpty { ContentUnavailableView("No Threads", systemImage: "text.bubble") } }
        .navigationTitle(Text(verbatim: h.host.name))
        .toolbar {
            ToolbarItem(placement: .topBarTrailing) {
                Button("More", systemImage: "ellipsis") { hostMenu = h.host }
            }
        }
        // watchOS has no Menu: the host's menu is a list on a sheet, as the thread's is.
        .sheet(isPresented: Binding(get: { hostMenu != nil }, set: { if !$0 { hostMenu = nil } })) {
            if let hostMenu { HostMenu(inaba: inaba, host: hostMenu) }
        }
    }

    /// A project's threads, pinned first, then last active first.
    private func projectScreen(_ r: ProjectRoute) -> some View {
        let h = hosts.first { $0.host.id == r.host }
        let known = Set(h?.projects.map(\.id) ?? [])
        let list = threads(of: r.host).filter { r.project.isEmpty ? !known.contains($0.thread.projectID) : $0.thread.projectID == r.project }
        let pinned = list.filter(\.thread.isPinned) + list.filter { !$0.thread.isPinned }
        let name = r.project.isEmpty ? String(localized: "Other Threads") : h?.projects.first { $0.id == r.project }?.name ?? ""
        return List(pinned) { t in
            NavigationLink(value: t) { ThreadRow(item: t, showsHost: false) }
        }
        .overlay { if list.isEmpty { ContentUnavailableView("No Threads", systemImage: "text.bubble") } }
        .navigationTitle(Text(verbatim: name))
    }

    @ViewBuilder private func section(_ title: LocalizedStringKey?, _ items: [WatchThread]) -> some View {
        if !items.isEmpty {
            Section {
                ForEach(items) { t in
                    NavigationLink(value: t) { ThreadRow(item: t) }
                }
            } header: {
                if let title { Text(title) }
            }
        }
    }

    private func load() async {
        do {
            let online = try await inaba.hosts.listHosts(request: Inaba_V1_ListHostsRequest()).value().hosts.filter(\.online)
            let found = await withTaskGroup(of: (WatchHost, Result<[WatchThread], Error>).self) { group in
                for host in online {
                    group.addTask {
                        let api = inaba.host(host.id)
                        async let threads = api.threads.listThreads(request: Inaba_V1_ListThreadsRequest()).result
                        async let projects = try? api.projects.listProjects(request: Inaba_V1_ListProjectsRequest()).value().projects
                        let list = await threads.map { $0.threads.filter { !$0.isArchived }.map { WatchThread(host: host, thread: $0) } }.mapError { $0 as Error }
                        return (WatchHost(host: host, projects: (await projects ?? []).filter { !$0.archived }), list)
                    }
                }
                return await group.reduce(into: [(WatchHost, Result<[WatchThread], Error>)]()) { $0.append($1) }
            }
            // A host whose threads could not be read keeps those it had: none would say it has no threads, as right
            // after a notification opened the app, with the watch's network still waking. With none read at all, it failed.
            let before = threads
            if before == nil, !found.isEmpty, let failed = found.lazy.compactMap({ r -> Error? in if case .failure(let e) = r.1 { e } else { nil } }).first,
               !found.contains(where: { if case .success = $0.1 { true } else { false } }) {
                throw failed
            }
            // In the order the server lists them, as the iPhone's host picker.
            hosts = online.compactMap { h in found.first { $0.0.host.id == h.id }?.0 }
            threads = found.flatMap { h, read in (try? read.get()) ?? before?.filter { $0.host.id == h.host.id } ?? [] }
                .sorted { ($0.thread.lastActive, $1.id) > ($1.thread.lastActive, $0.id) }
            error = ""
        } catch {
            self.error = error.localizedDescription
        }
    }

    /// A notification's thread: opened from the list, or read on its own when the list does not have it yet.
    private func open(host: String, thread: String) async {
        // Tried a few times: the watch's network may still be waking as the notification opens the app.
        for attempt in 0..<5 where !Task.isCancelled {
            if threads == nil || attempt > 0 { await load() }
            if let t = threads?.first(where: { $0.host.id == host && $0.thread.id == thread }) {
                path = NavigationPath([t])
                return
            }
            if let h = try? await inaba.hosts.listHosts(request: Inaba_V1_ListHostsRequest()).value().hosts.first(where: { $0.id == host }),
               let t = try? await inaba.host(host).threads.getThread(request: .with { $0.threadID = thread }).value() {
                path = NavigationPath([WatchThread(host: h, thread: t)])
                return
            }
            try? await Task.sleep(for: .seconds(1))
        }
    }
}

/// A host, and how many of its threads ask for an answer or are working.
private struct HostRow: View {
    let host: Inaba_V1_Host
    let threads: [WatchThread]

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(verbatim: host.name).lineLimit(1)
            Activity(threads: threads)
        }
    }
}

/// A project, and how many of its threads ask for an answer or are working.
private struct ProjectRow: View {
    let name: String
    let threads: [WatchThread]

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            Text(verbatim: name).lineLimit(2)
            Activity(threads: threads)
        }
    }
}

/// How many threads ask for an answer, and how many are working, or how many there are when none do either.
private struct Activity: View {
    let threads: [WatchThread]

    var body: some View {
        let asks = threads.filter { $0.thread.status == .waiting }.count
        let working = threads.filter { $0.thread.status != .waiting && $0.thread.isWorking }.count
        HStack(spacing: 6) {
            if asks > 0 { Text("\(asks) need you").foregroundStyle(.blue) }
            if working > 0 { Text("\(working) working").foregroundStyle(.secondary) }
            if asks == 0 && working == 0 { Text("\(threads.count) threads").foregroundStyle(.secondary) }
        }
        .font(.footnote)
        .lineLimit(1)
    }
}

/// A thread's title, its host unless the list is the host's, and what it is doing.
struct ThreadRow: View {
    let item: WatchThread
    var showsHost = true

    var body: some View {
        VStack(alignment: .leading, spacing: 2) {
            HStack(spacing: 4) {
                if item.thread.isWorking { ProgressView().controlSize(.mini).frame(width: 14, height: 14) }
                if item.thread.title.isEmpty { Text("New thread").lineLimit(2) } else { Text(verbatim: item.thread.title).lineLimit(2) }
            }
            StateText(state: item.thread.state, at: item.thread.lastActive).font(.footnote)
            if showsHost { Text(verbatim: item.host.name).font(.footnote).foregroundStyle(.secondary).lineLimit(1) }
        }
    }
}

/// A thread's state in words, as Inaba Yoke says it on the iPhone.
struct StateText: View {
    let state: ThreadState
    let at: Date

    var body: some View {
        switch state {
        case .asks: Text("Needs you").foregroundStyle(.blue).fontWeight(.medium)
        case .working(let what): (what.isEmpty ? Text("Working…") : Text(verbatim: what)).foregroundStyle(.secondary).lineLimit(1)
        case .waiting(let what, let more): (more > 0 ? Text("Waiting: \(what) and \(more) more…") : Text("Waiting: \(what)…")).foregroundStyle(.secondary).lineLimit(1)
        case .background(let n): Text("\(Int(n)) background agents").foregroundStyle(.secondary)
        case .failed: Text("Failed").foregroundStyle(.red)
        case .inTerminal: Text("In the terminal").foregroundStyle(.secondary)
        case .done, .notStarted: Text(at, style: .relative).foregroundStyle(.secondary)
        }
    }
}
