import InabaAPI
import SwiftUI

/// Hosts, a host's projects and threads, a thread: three columns on iPad, a stack on iPhone, as the split
/// view collapses by itself. Recent, at the top of the hosts, puts every host's threads in the middle column instead,
/// as Mail's All Inboxes does. On iPhone, Recent and Projects (the hosts, then a host's projects) are instead the two
/// tabs of the tab bar at the foot, each keeping its own place, as the Phone app's tabs do, with Search, Recent's
/// threads by what was typed, as its own button at the end. The window opens on Recent again when it was the last
/// picked on this device. What is
/// picked is kept per window, by id, and comes back with it, except on iPhone, where it would open the app on the
/// thread rather than the list. While a thread is on screen it is marked read.
struct RootView: View {
    @Environment(Session.self) private var session
    @Environment(\.scenePhase) private var scenePhase
    /// Compact where the split view is one stack: an iPhone, but not a large one turned on its side, whose columns
    /// stand side by side.
    @Environment(\.horizontalSizeClass) private var sizeClass
    @EnvironmentObject private var scene: SceneDelegate
    @SceneStorage("host") private var hostID = ""
    @SceneStorage("thread") private var threadID = ""
    /// Whose host and thread those are: another account, or server, signed in since starts this window afresh.
    @SceneStorage("user") private var userKey = ""
    /// This window, to the server's presence: one person in two windows is in two places.
    @SceneStorage("client") private var clientID = ""
    @State private var host: Inaba_V1_Host?
    @State private var noHosts = false
    @State private var workspace: HostWorkspace?
    /// Each host's workspace, made once for the window: Recent's rows and the open thread share their host's, so a
    /// thread read or pinned in one shows so in the other.
    @State private var workspaces: [String: HostWorkspace] = [:]
    /// Recent is in the middle column, in place of a host's threads; on iPhone, Recent's tab is the one picked.
    @State private var recent = false
    /// On iPhone, where the tab not shown was, its host and thread: the two tabs share the window's one of each.
    @State private var parked: [Bool: (host: String, thread: String)] = [:]
    /// Recent's column in front on iPhone, as front is the Projects tab's.
    @State private var recentFront = NavigationSplitViewColumn.sidebar
    /// On iPhone, the Search tab is picked: Recent, by what was typed.
    @State private var searching = false
    @State private var query = ""
    /// The host whose screen Search was picked from, which it looks through unless All Hosts is picked.
    @State private var searchHost: Inaba_V1_Host?
    @State private var searchScope = ""
    /// Recent was the last picked on this device.
    @AppStorage("recentThreads") private var recentMode = false
    @State private var openProject: String?
    @State private var openProjectThreads: String?
    /// A thread a link opens on another host, picked once that host's change has cleared the one it had.
    @State private var pendingThread: String?
    @State private var settings = false
    /// A machine's code to approve, or an invite to accept, from a link opened in the app.
    @State private var approving: String?
    @State private var joining: String?
    /// Bumped to read the lists again: ⌘R, and coming back to the app.
    @State private var reload = 0
    /// The app went to the background since it was last active.
    @State private var backgrounded = false
    /// What was picked when the window was last open has been set aside, on iPhone.
    @State private var launched = false
    /// The column in front where they are stacked, as on iPhone: picking a row moves it, and a link's thread asks for
    /// the thread's, as its row is not in the list to be picked while the list has not been read.
    @State private var front = NavigationSplitViewColumn.sidebar
    /// The thread a read of the host's threads that began after it was picked looked for: until then, one missing
    /// from the list is still on its way rather than gone.
    @State private var readFor = ""

    /// The picked thread, as far as what has been read says.
    private var pick: ThreadPick {
        let known = host != nil && host?.id == workspace?.hostID
        return pickThread(hostID.isEmpty ? "" : threadID, in: workspace?.threads, hostKnown: known, readSince: readFor == threadID)
    }

    private var phone: Bool { UIDevice.current.userInterfaceIdiom == .phone }

    var body: some View {
        Group {
            if phone {
                // Recent and Projects in the tab bar at the foot. iPad and the Mac keep Recent as the sidebar's first
                // row, the form a tab bar takes in a sidebar there.
                phoneTabs
            } else {
                split
            }
        }
        // A host removed from its settings or its row: this window leaves it if it was on it.
        .environment(\.hostRemoved) { id in
            if hostID == id { hostID = "" }
            reload += 1
        }
        .environment(\.openThread) { host, thread in open(host: host, thread: thread) }
        .onChange(of: session.user?.id, initial: true) { _, id in
            guard let id, let server = session.inaba?.server.absoluteString else { return }
            let key = "\(server) \(id)"
            if !userKey.isEmpty, userKey != key {
                (hostID, threadID) = ("", "")
                workspaces = [:]
            }
            userKey = key
        }
        .onChange(of: hostID, initial: true) { old, new in
            // Another host: its own threads, none picked yet unless a link asked for one. A link's thread is picked
            // even with no change seen: a notification that launched yoke picks its host before this first runs.
            if let pendingThread { threadID = pendingThread } else if old != new, !old.isEmpty { threadID = "" }
            pendingThread = nil
            readFor = ""
            workspace = new.isEmpty ? nil : kept(new)
        }
        // A notification tapped for this window: its host, then its thread, as if picked.
        // Initial too: a notification that launched the app is in before this view is.
        .onChange(of: scene.opened, initial: true) { _, link in
            // Not when a notification's thread is about to be picked: the host it names may be the one set aside, which
            // set back in the same moment is no change, and its thread would not be picked.
            if !launched {
                launched = true
                recent = recentMode
                if phone, link == nil { (hostID, threadID) = ("", "") }
            }
            guard let link else { return }
            scene.opened = nil
            open(host: link.host, thread: link.thread)
        }
        // A web UI address opened in the app.
        .onOpenURL { url in
            if let code = HostAdmin.deviceCode(in: url) {
                approving = code
            } else if url.pathComponents.contains("invite"), let token = HostAdmin.inviteToken(url.absoluteString) {
                joining = token
            } else if let route = WorkspaceRoute(url) {
                open(host: route.host, thread: route.thread, project: route.project, projectThreads: route.projectThreads)
            }
        }
        .onChange(of: scenePhase) { _, phase in
            if phase == .background { backgrounded = true }
            guard phase == .active else { return }
            // Hosts' direct connections, and the proxy's socket, may not outlive the background: calls go through the
            // server until they are made again.
            if backgrounded { Inaba.resetDirect() }
            backgrounded = false
            reload += 1
            Task { await session.refreshUser() }
        }
        // The picked host, read here as well as by the list: on iPhone a window restored on a host opens past the
        // list, which is then never on screen to read it, and the host would stay unknown.
        .task(id: "\(hostID) \(reload)") {
            // Until it is read: a first call as yoke launches may fail, and nothing else reads it then.
            while !hostID.isEmpty, host?.id != hostID, let inaba = session.inaba, !Task.isCancelled {
                if let r = try? await inaba.hosts.listHosts(request: Inaba_V1_ListHostsRequest()).value(), !Task.isCancelled {
                    if let found = r.hosts.first(where: { $0.id == hostID }) { host = found } else { hostID = "" }
                    return
                }
                try? await Task.sleep(for: .seconds(2))
            }
        }
        // The picked thread's host, read here as well as by its list of threads: a notification's thread opens past
        // that list on iPhone, which is then never on screen to read them, and the thread would stay unknown.
        .task(id: "\(workspace?.hostID ?? "") \(threadID) \(reload)") {
            guard let workspace, !threadID.isEmpty else { return }
            let id = threadID
            if workspace.threads?.contains(where: { $0.id == id }) == true { return readFor = id }
            // Until a read lands: a first read as yoke launches may fail.
            while !Task.isCancelled {
                if await workspace.refresh() { return readFor = id }
                try? await Task.sleep(for: .seconds(2))
            }
        }
        // Back from a thread on iPhone: no longer on it. The split view does not clear the pick itself, as the
        // threads list is in a tab bar of its own, through which it does not see it.
        .onChange(of: front) { old, new in
            if old == .detail, new != .detail { threadID = "" }
        }
        .task(id: "\(hostID) \(threadID) \(scenePhase)") { await heartbeat() }
        // A window closed lets its seat go at once, as a web tab closing does.
        .onDisappear { if let workspace { Task { await workspace.leave() } } }
        .focusedSceneValue(\.refresh) { reload += 1 }
        .focusedSceneValue(\.showSettings) { settings = true }
        .sheet(isPresented: $settings) { SheetStack { SettingsView { h in settings = false; open(host: h.id, thread: nil) } } }
        .sheet(item: Binding(get: { approving.map(Pending.init) }, set: { approving = $0?.value })) { p in
            SheetStack { ApproveMachineView(code: p.value) { h in approving = nil; if let h { open(host: h.id, thread: nil) } } }
        }
        .sheet(item: Binding(get: { joining.map(Pending.init) }, set: { joining = $0?.value })) { p in
            SheetStack { AcceptInviteView(token: p.value) { h in joining = nil; open(host: h.id, thread: nil) } }
        }
    }

    /// Hosts, a host's projects and threads, a thread; on iPhone, the Projects tab.
    private var split: some View {
        NavigationSplitView(preferredCompactColumn: $front) {
            HostsList(selectedID: $hostID, selected: $host, empty: $noHosts, recent: $recent, reload: reload)
                #if !targetEnvironment(macCatalyst)
                // The Mac has Settings… (⌘,) in its app menu; iPhone and iPad have no menu bar always there to hold it.
                .toolbar {
                    ToolbarItem(placement: .topBarTrailing) { accountMenu }
                }
                #endif
        } content: {
            Group {
                if recent, !phone {
                    RecentList(hostID: hostID, threadID: $threadID, reload: reload, workspace: kept, onOpen: { open(host: $0, thread: $1) })
                // Only once the host and its workspace agree: a host picked by a link is the workspace's before the list has read it.
                } else if let host, let workspace, host.id == workspace.hostID {
                    // A thread picked comes to the front itself: on iPhone the list is in its own tab bar, through which
                    // the stack does not see the pick.
                    ThreadsList(host: host, workspace: workspace, selectedID: Binding(get: { threadID }, set: { id in
                                    threadID = id
                                    if !id.isEmpty { front = .detail }
                                }), reload: reload, openProject: $openProject,
                                openProjectThreads: $openProjectThreads)
                        .id(workspace.hostID)
                } else if noHosts {
                    ContentUnavailableView("No Hosts", systemImage: "server.rack", description: Text("Add a computer to start."))
                } else {
                    ContentUnavailableView("No Host Selected", systemImage: "server.rack", description: Text("Pick a host to see its threads."))
                }
            }
            // Room for its part of the toolbar, which with the sidebar hidden also holds the window's buttons, the
            // sidebar's toggle and the title, and which the system does not shrink to the column.
            .navigationSplitViewColumnWidth(min: 400, ideal: 400)
        } detail: {
            detail
        }
    }

    /// The open thread, or what stands in for it.
    private var detail: some View {
        Group {
            if let host, let workspace, host.id == workspace.hostID, case .thread(let thread) = pick {
                ThreadView(host: host, workspace: workspace, thread: thread, onOpen: { threadID = $0 }, onEnded: { threadID = "" })
                    // Read once it has been on screen a moment, so a stream of events sends one mark.
                    .task(id: "\(thread.id) \(thread.activitySeq) \(scenePhase == .active)") {
                        guard scenePhase == .active else { return }
                        try? await Task.sleep(for: .seconds(1))
                        guard !Task.isCancelled else { return }
                        await workspace.markSeen(thread)
                    }
            } else if pick == .loading, let workspace, !workspace.error.isEmpty {
                // Its reads keep failing, and on iPhone the list that would say so is not on screen. They go on
                // being tried; Try Again tries at once. With no host read, it is the server that is not reached.
                ContentUnavailableView {
                    if let host, host.id == workspace.hostID, !host.online {
                        Label("\(host.name) Is Offline", systemImage: "moon.zzz")
                    } else if let host, host.id == workspace.hostID {
                        Label("Can't Reach \(host.name)", systemImage: "exclamationmark.triangle")
                    } else {
                        Label("Can't Reach the Server", systemImage: "exclamationmark.triangle")
                    }
                } description: {
                    Text(verbatim: workspace.error)
                } actions: {
                    Button("Try Again") { reload += 1 }
                }
            } else if pick == .loading {
                // A thread asked for, as a notification's that launched yoke, while what it needs is still read.
                ProgressView()
            } else if pick == .gone {
                ContentUnavailableView("Thread Not Found", systemImage: "bubble.left.and.text.bubble.right")
            } else if !recent, let host, let workspace, host.id == workspace.hostID {
                HostHome(host: host, workspace: workspace, threadID: $threadID)
            } else {
                ContentUnavailableView("No Thread Selected", systemImage: "bubble.left.and.text.bubble.right")
            }
        }
        // A thread fills the screen on iPhone, its message box at the foot, as Messages': no tab bar under it. Not
        // where the columns stand side by side, where it is always on screen and would hide the bar for good.
        .toolbar(phone && sizeClass == .compact && (recent ? recentFront : front) == .detail ? .hidden : .automatic, for: .tabBar)
    }

    /// Recent, Projects and Search in the tab bar at the foot, on iPhone.
    private var phoneTabs: some View {
        let tab = Binding<PhoneTab>(get: { searching ? .search : recent ? .recent : .projects }, set: { tab in
            if tab == .search, !searching {
                // From a host's own screen, Search looks through that host first, as its own field did.
                // The Projects tab's list is a host's while one is picked: going back to the hosts unpicks it.
                searchHost = !recent && !hostID.isEmpty && host?.id == hostID ? host : nil
                searchScope = searchHost?.id ?? ""
            }
            searching = tab == .search
            pickTab(tab != .projects)
        })
        // Search is Recent's threads, found by what was typed: the tab bar's own search button, at its end.
        return TabView(selection: tab) {
            Tab("Recent", systemImage: "clock", value: PhoneTab.recent) { recentTab(query: "") }
            Tab("Projects", systemImage: "folder", value: PhoneTab.projects) { split }
            Tab(value: PhoneTab.search, role: .search) {
                recentTab(query: query)
                    .searchable(text: $query, prompt: searchHost.map { Text("Search \($0.name)") } ?? Text("Threads, Messages and Projects"))
                    .hostScopes(searchHost, scope: $searchScope)
            }
        }
        // Search stands apart at the bar's end, as Photos' does, its field showing once it is picked.
        .searchOnSearchTab()
    }

    /// The tabs at the foot on iPhone.
    private enum PhoneTab { case recent, projects, search }

    /// Recent's threads beside the open one, all of them or those found by a search.
    private func recentTab(query: String) -> some View {
        NavigationSplitView(preferredCompactColumn: $recentFront) {
            RecentList(hostID: hostID, threadID: $threadID, reload: reload, workspace: kept, query: query, scope: query.isEmpty ? "" : searchScope,
                       title: searching ? "Search" : "Recent", onOpenProject: { open(host: $0, thread: nil, project: $1, projectThreads: true) },
                       onOpen: { open(host: $0, thread: $1) })
                .toolbar {
                    ToolbarItem(placement: .topBarTrailing) { accountMenu }
                }
        } detail: {
            detail
        }
    }

    /// Settings, where the account, notifications, about and an administrator's administration all are: one tap.
    private var accountMenu: some View {
        Button("Settings", systemImage: "person.crop.circle") { settings = true }
    }

    /// A code or token waiting in a sheet.
    private struct Pending: Identifiable {
        let value: String
        var id: String { value }
    }

    /// The host's workspace for this window, made the first time it is asked for.
    private func kept(_ id: String) -> HostWorkspace? {
        if let w = workspaces[id] { return w }
        guard let inaba = session.inaba else { return nil }
        let w = HostWorkspace(inaba: inaba, hostID: id)
        workspaces[id] = w
        return w
    }

    private func open(host: String, thread: String?, project: String? = nil, projectThreads: Bool = false) {
        // A thread opens beside Recent, or in Recent's tab; a host or a project is shown in its own list, whose tab
        // takes the link's place rather than the one it had.
        if thread == nil || project != nil, recent {
            if phone { parked[true] = (hostID, threadID) }
            (recent, searching) = (false, false)
        }
        if host == hostID {
            if let thread { threadID = thread }
        } else {
            pendingThread = thread
            hostID = host
        }
        if thread != nil {
            if phone, recent { recentFront = .detail } else { front = .detail }
        } else if phone {
            // The host's own list, with the project it asks for over it: the Projects tab may still be on its hosts.
            front = .content
        }
        reload += 1
        // Once the host's own threads list is up to take it.
        Task { @MainActor in
            if projectThreads { openProjectThreads = project } else { openProject = project }
        }
    }

    /// Another tab picked on iPhone: the one left keeps its place, and the one picked takes back its own.
    private func pickTab(_ toRecent: Bool) {
        guard toRecent != recent else { return }
        parked[recent] = (hostID, threadID)
        let (h, t) = parked[toRecent] ?? ("", "")
        (recent, recentMode) = (toRecent, toRecent)
        if h == hostID {
            threadID = t
        } else {
            pendingThread = t.isEmpty ? nil : t
            hostID = h
        }
    }

    /// Says where this window is every few seconds, so others see it there; a window going away says it is no
    /// longer looking.
    private func heartbeat() async {
        guard workspace != nil, !hostID.isEmpty else { return }
        if clientID.isEmpty { clientID = UUID().uuidString }
        let (host, thread) = (hostID, threadID)
        repeat {
            // The workspace as it is now: it may have been made again for this host since the loop began.
            if let workspace, workspace.hostID == host {
                await workspace.beat(client: clientID, thread: thread, me: session.user?.id, stealth: session.user?.stealth ?? false)
            }
            guard scenePhase != .background else { return }
            try? await Task.sleep(for: .seconds(10))
        } while !Task.isCancelled
    }
}

private extension View {
    /// The search field only with Search picked: iOS 26's; before it, Search is a tab like the others.
    @ViewBuilder func searchOnSearchTab() -> some View {
        if #available(iOS 26.0, *) { tabViewSearchActivation(.searchTabSelection) } else { self }
    }
}

private extension View {
    /// The host Search was picked from, or every host: picked under the field, as Mail's mailboxes are.
    @ViewBuilder func hostScopes(_ host: Inaba_V1_Host?, scope: Binding<String>) -> some View {
        if let host {
            searchScopes(scope) {
                Text(verbatim: host.name).tag(host.id)
                Text("All Hosts").tag("")
            }
        } else {
            self
        }
    }
}
