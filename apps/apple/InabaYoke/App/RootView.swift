import InabaAPI
import SwiftUI

/// On iPhone, Recent and Projects (the hosts, then a host's projects, then a thread, a stack) are the two tabs of the
/// tab bar at the foot, each keeping its own place, as the Phone app's tabs do, with Search, Recent's threads by what
/// was typed, as its own button at the end. On iPad and the Mac the same tabs head one sidebar, the picked host's
/// projects under them, each a section of its threads, every thread a tab of its own (wideTabs). The window opens on
/// Recent again when it was the last picked on this device. What is picked is kept per window, by id, and comes back
/// with it, except on iPhone, where it would open the app on the thread rather than the list. While a thread is on
/// screen it is marked read.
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
    /// Recent's tab is the one picked.
    @State private var recent = false
    /// On iPhone, where the tab not shown was, its host and thread: the two tabs share the window's one of each.
    @State private var parked: [Bool: (host: String, thread: String)] = [:]
    /// Recent's column in front on iPhone, as front is the Projects tab's.
    @State private var recentFront = NavigationSplitViewColumn.sidebar
    /// The Search tab is picked: Recent, by what was typed.
    @State private var searching = false
    @State private var query = ""
    /// The host whose screen Search was picked from, which it looks through unless All Hosts is picked.
    @State private var searchHost: Inaba_V1_Host?
    @State private var searchScope = ""
    /// Recent was the last picked on this device.
    @AppStorage("recentThreads") private var recentMode = false
    @State private var openProject: String?
    @State private var openProjectThreads: String?
    /// A Host menu command for the host's own list to do once it is up (iPad, the Mac).
    @State private var hostCommand: HostCommand?
    /// A thread a link opens on another host, picked once that host's change has cleared the one it had.
    @State private var pendingThread: String?
    @State private var settings = false
    @State private var addingHost = false
    /// The sidebar's tabs as the person arranged them, threads dragged to the tab bar among them (iPad, the Mac).
    @AppStorage("sidebarTabs") private var savedCustomization = Data()
    @State private var customization: TabViewCustomization?
    @AppStorage("projectSort") private var sort = ProjectSort.recent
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
    /// The iPhone's tabs and stacks: an iPhone, and an iPad window too narrow for a sidebar (Split View, Slide Over, a
    /// narrow window), whose tab bar would have no room for the hosts, Settings or the threads.
    private var stacked: Bool { phone || sizeClass == .compact }

    /// The tab whose screen a thread not in the sidebar is pushed over, on iPad and the Mac.
    private var baseTab: RootTab { searching ? .search : recent ? .recent : .projects }

    var body: some View {
        Group {
            if stacked {
                // Recent and Projects in the tab bar at the foot.
                phoneTabs
            } else {
                wideTabs
            }
        }
        // A host removed from its settings or its row: this window leaves it if it was on it.
        .environment(\.hostRemoved) { id in hostRemoved(id) }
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
        // An iPad window narrowed to the stacks with a thread open: the thread stays in front.
        .onChange(of: stacked) { _, now in
            if now, !threadID.isEmpty { if recent { recentFront = .detail } else { front = .detail } }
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

    /// Hosts, a host's projects and threads, a thread: the Projects tab on iPhone.
    private var split: some View {
        NavigationSplitView(preferredCompactColumn: $front) {
            HostsList(selectedID: $hostID, selected: $host, empty: $noHosts, reload: reload)
                .toolbar {
                    ToolbarItem(placement: .topBarTrailing) { accountMenu }
                }
        } content: {
            hostThreads
                // Room for its part of the toolbar where the columns stand side by side (a large iPhone on its side).
                .navigationSplitViewColumnWidth(min: 400, ideal: 400)
        } detail: {
            detail
        }
    }

    /// The picked host's projects and threads, its terminals, settings and search: the middle of the Projects tab on
    /// iPhone, the whole Projects tab on iPad and the Mac.
    @ViewBuilder private var hostThreads: some View {
        // Only once the host and its workspace agree: a host picked by a link is the workspace's before the list has read it.
        if let host, let workspace, host.id == workspace.hostID {
            // A thread picked comes to the front itself: on iPhone the list is in its own tab bar, through which
            // the stack does not see the pick.
            ThreadsList(host: host, workspace: workspace, selectedID: Binding(get: { threadID }, set: { id in
                            threadID = id
                            if !id.isEmpty { front = .detail }
                        }), reload: reload, openProject: $openProject,
                        openProjectThreads: $openProjectThreads, command: $hostCommand,
                        inFront: stacked || threadID.isEmpty && baseTab == .projects)
                .id(workspace.hostID)
        } else if noHosts, stacked {
            ContentUnavailableView("No Hosts", systemImage: "server.rack", description: Text("Add a computer to start."))
        } else if noHosts {
            // Here as well as in the hosts' menu: on iPad and the Mac no list of hosts stands beside it, as on iPhone.
            ContentUnavailableView {
                Label("No Hosts", systemImage: "server.rack")
            } description: {
                Text("Add a computer to start.")
            } actions: {
                Button("Add Host") { addingHost = true }.buttonStyle(.borderedProminent)
            }
        } else {
            ContentUnavailableView("No Host Selected", systemImage: "server.rack", description: Text("Pick a host to see its threads."))
        }
    }

    /// The open thread, or what stands in for it.
    private var detail: some View {
        Group {
            if let host, let workspace, host.id == workspace.hostID, case .thread(let thread) = pick {
                ThreadView(host: host, workspace: workspace, thread: thread, onOpen: { threadID = $0 }, onEnded: { threadID = "" })
                    .markedSeen(thread, in: workspace)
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
        .toolbar(sizeClass == .compact && (recent ? recentFront : front) == .detail ? .hidden : .automatic, for: .tabBar)
    }

    /// Recent, Projects and Search in the tab bar at the foot, on iPhone.
    private var phoneTabs: some View {
        let tab = Binding<RootTab>(get: { searching ? .search : recent ? .recent : .projects }, set: { tab in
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
            Tab("Recent", systemImage: "clock", value: RootTab.recent) { recentTab(query: "") }
            Tab("Projects", systemImage: "folder", value: RootTab.projects) { split }
            Tab(value: RootTab.search, role: .search) {
                recentTab(query: query).searchField(query: $query, host: searchHost, scope: $searchScope)
            }
        }
        // Search stands apart at the bar's end, as Photos' does, its field showing once it is picked.
        .searchOnSearchTab()
    }

    /// The window's tabs: on iPhone the first three, at the foot; on iPad and the Mac those and each thread of the
    /// picked host, in the sidebar.
    private enum RootTab: Hashable { case recent, projects, search, thread(String) }

    /// Recent's threads beside the open one, all of them or those found by a search: on iPhone.
    private func recentTab(query: String) -> some View {
        NavigationSplitView(preferredCompactColumn: $recentFront) {
            recentList(query: query)
                .toolbar {
                    ToolbarItem(placement: .topBarTrailing) { accountMenu }
                }
        } detail: {
            detail
        }
    }

    /// Recent's threads, all of them or those found by a search; dialogs, whether its own put up the rename and end
    /// dialogs: on iPad and the Mac only the screen in front does, its tabs all being kept.
    private func recentList(query: String, dialogs: Bool = true) -> some View {
        RecentList(hostID: hostID, threadID: $threadID, reload: reload, workspace: kept, query: query, scope: query.isEmpty ? "" : searchScope,
                   title: searching ? "Search" : "Recent", dialogs: dialogs, onOpenProject: { open(host: $0, thread: nil, project: $1, projectThreads: true) },
                   onOpen: { open(host: $0, thread: $1) })
    }

    /// iPad and the Mac: one sidebar, as Music's and Mail's, the hosts a menu at its head. Recent, Projects (the host's
    /// own list: its terminals, settings, search and archived projects) and Search, then each of the host's projects,
    /// in the threads list's order, a section of its threads, each a tab showing that thread, which can be dragged
    /// into the tab bar the sidebar folds into. A thread picked anywhere else is its tab picked. One container, not a
    /// split view inside the tab view, which would give two sidebars and two toggles.
    private var wideTabs: some View {
        let shown = host != nil && host?.id == workspace?.hostID ? workspace : nil
        let threads = shown?.threads ?? []
        let projects = sortProjects((shown?.projects ?? []).filter { !$0.archived }, threads: threads, by: sort)
        // As the threads list has them: those of no project the host has, under the projects.
        let known = Set((shown?.projects ?? []).map(\.id))
        // The open thread stays among them once archived, until another is picked, as Mail's message moved away does:
        // its tab, and what is typed in it, are not taken from under it.
        let inSidebar = { (t: Inaba_V1_Thread) in !t.isArchived || t.id == threadID }
        let others = threads.filter { !known.contains($0.projectID) && inSidebar($0) }
        let sidebarProjects = Set(projects.map(\.id))
        let listed = threads.contains { $0.id == threadID && (sidebarProjects.contains($0.projectID) || !known.contains($0.projectID)) }
        let base = baseTab
        let tab = Binding<RootTab>(get: { listed ? .thread(threadID) : base }, set: { tab in
            if case .thread(let id) = tab { return threadID = id }
            if tab == .search, !searching {
                // From a host's own screen, Search looks through that host first, as on iPhone.
                searchHost = !recent && host?.id == hostID ? host : nil
                searchScope = searchHost?.id ?? ""
            }
            threadID = ""
            (searching, recent) = (tab == .search, tab == .recent)
            if tab != .search { recentMode = recent }
        })
        // A thread the sidebar does not list, as an archived one: pushed over the tab it was picked in. A tab picked must
        // be one the sidebar has. Not one still being read, which takes its own tab once it is.
        let unlisted = { (t: RootTab) in
            Binding(get: { !threadID.isEmpty && !listed && base == t && pick != .loading }, set: { if !$0, !listed { threadID = "" } })
        }
        // Only the screen in front puts up a thread's rename and end dialogs: the tabs not shown are kept, and two
        // dialogs asked for at once left one of them out.
        let dialogs = { (t: RootTab) in threadID.isEmpty && base == t }
        return TabView(selection: tab) {
            Tab("Recent", systemImage: "clock", value: RootTab.recent) {
                NavigationStack { recentList(query: "", dialogs: dialogs(.recent)).navigationDestination(isPresented: unlisted(.recent)) { detail } }
            }
            .customizationID("recent")
            Tab("Projects", systemImage: "folder", value: RootTab.projects) {
                NavigationStack { hostThreads.navigationDestination(isPresented: unlisted(.projects)) { detail } }
            }
            // The sidebar's, not the tab bar's: there Recent and Search stand, and the threads dragged up beside them.
            .defaultVisibility(.hidden, for: .tabBar)
            .customizationID("projects")
            Tab(value: RootTab.search, role: .search) {
                NavigationStack {
                    recentList(query: query, dialogs: dialogs(.search)).searchField(query: $query, host: searchHost, scope: $searchScope)
                        .navigationDestination(isPresented: unlisted(.search)) { detail }
                }
            }
            .customizationID("search")
            if let shown {
                ForEach(projects, id: \.id) { p in
                    TabSection(p.name) {
                        ForEach(pinnedFirst(threads.filter { $0.projectID == p.id && inSidebar($0) }), id: \.id) { threadTab($0, shown) }
                    }
                    .sectionActions {
                        Button("New Thread", systemImage: "plus") { open(host: shown.hostID, thread: nil, project: p.id) }
                        Button("All Threads", systemImage: "list.bullet") { open(host: shown.hostID, thread: nil, project: p.id, projectThreads: true) }
                    }
                    .defaultVisibility(.hidden, for: .tabBar)
                    .customizationID("project \(p.id)")
                }
                TabSection("Other Threads") {
                    ForEach(others, id: \.id) { threadTab($0, shown) }
                }
                .defaultVisibility(.hidden, for: .tabBar)
                .customizationID("other threads")
            }
        }
        .tabViewStyle(.sidebarAdaptable)
        // Kept in the window and saved as it changes, not read back from the defaults at each update: decoded again,
        // it was a new value each time, which the tab view wrote back, and drew itself again without end.
        .tabViewCustomization(Binding(get: { customization ?? TabViewCustomization() }, set: { c in
            guard c != customization else { return }
            customization = c
            if let data = try? JSONEncoder().encode(c) { savedCustomization = data }
        }))
        .onAppear {
            if customization == nil { customization = (try? JSONDecoder().decode(TabViewCustomization.self, from: savedCustomization)) ?? TabViewCustomization() }
        }
        .tabViewSidebarHeader {
            // Given the account outright: the system hosts the header on its own, and laid out again (turning the
            // iPad), it did not have it.
            HostPicker(selectedID: $hostID, selected: $host, empty: $noHosts, adding: $addingHost, reload: reload)
                .environment(session)
                .environment(\.openThread) { host, thread in open(host: host, thread: thread) }
                .environment(\.hostRemoved) { id in hostRemoved(id) }
        }
        #if !targetEnvironment(macCatalyst)
        // The Mac has Settings… (⌘,) in its app menu; the iPad's menu bar is not always there to hold it.
        .tabViewSidebarBottomBar { accountMenu }
        #endif
        .searchOnSearchTab()
        // Here, not on the sidebar's header, which the system hosts on its own and drew without end for a value that
        // changes at each update.
        .windowCommand(\.addHost) { addingHost = true }
        // The menu bar's New Thread, Search and Host menu while the host's own list is not in front, which gives them
        // itself while it is: it does what they ask once shown.
        .background {
            if let shown, base != .projects || !threadID.isEmpty {
                Color.clear
                    .windowCommand(\.newThread, shown.canStart ? { hostAction(.newThread) } : nil)
                    .windowCommand(\.search) { hostAction(.search) }
                    .windowCommand(\.hostCommands, HostCommands(
                        addProject: host?.may(.manageProjects) == true ? { hostAction(.addProject) } : nil,
                        allProjects: { hostAction(.allProjects) },
                        newTerminal: { hostAction(.newTerminal) },
                        settings: host?.may(.hostSettings) == true ? { hostAction(.settings) } : nil))
            }
        }
        // The sidebar's threads read every few seconds, as the threads list reads them while it is on screen, which
        // it is not while another tab is.
        .task(id: "\(shown?.hostID ?? "") \(reload) \(scenePhase != .background) \(tab.wrappedValue == .projects)") {
            guard let shown, scenePhase != .background, tab.wrappedValue != .projects else { return }
            var pass = 0
            while !Task.isCancelled {
                // The account's marks again every half minute: a thread read in a window of its own is read here too.
                // shortcut: up to 30 s late; a mark told between the windows would make it at once.
                if pass % 10 == 0 { await shown.refreshAccount() }
                pass += 1
                await shown.refresh()
                try? await Task.sleep(for: .seconds(3))
            }
        }
        // Renaming and ending from a thread tab's menu, while a thread is shown: Recent's and Projects' lists ask
        // over themselves.
        .background {
            if let shown {
                Color.clear.modifier(WorkspaceDialogs(workspace: shown, enabled: !threadID.isEmpty) { t in
                    if t.id == threadID { threadID = "" }
                })
            }
        }
    }

    /// A thread in the sidebar: its title, a symbol of what it is doing, a mark while unread, and the row's swipes and
    /// menu. It shows the thread only while picked, so threads not on screen do not follow theirs.
    private func threadTab(_ t: Inaba_V1_Thread, _ workspace: HostWorkspace) -> some TabContent<RootTab> {
        let actions = ThreadActions(workspace: workspace, thread: t, shown: t.id == threadID, onOpen: { threadID = $0 },
                                    onNewThread: { open(host: workspace.hostID, thread: nil, project: $0) })
        return Tab(value: RootTab.thread(t.id)) {
            NavigationStack { if threadID == t.id { detail } }.threadInspector()
        } label: {
            Label { ThreadTitle(thread: t) } icon: { Image(systemName: ThreadGlyph.symbol(t)) }
        }
        // Mail's unread dot, as the threads list has it.
        .badge(t.id != threadID && t.isUnread(marks: workspace.marks) ? Text(Image(systemName: "circle.fill")).accessibilityLabel(Text("Unread")) : nil)
        .swipeActions(edge: .leading) { actions.leading }
        .swipeActions(edge: .trailing) { actions.trailing }
        .contextMenu { actions.menu }
        // In the sidebar only, until dragged into the tab bar.
        .defaultVisibility(.hidden, for: .tabBar)
        .customizationID("thread \(t.id)")
    }

    /// Settings, where the account, notifications, about and an administrator's administration all are: one tap.
    private var accountMenu: some View {
        Button { settings = true } label: { SidebarLabel("Settings", systemImage: "person.crop.circle") }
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

    /// A host's removal: this window leaves it if it was on it.
    private func hostRemoved(_ id: String) {
        if hostID == id { hostID = "" }
        reload += 1
    }

    /// A Host menu command while the host's own list is not in front: the list is brought up, and does it.
    private func hostAction(_ command: HostCommand) {
        threadID = ""
        (recent, searching) = (false, false)
        hostCommand = command
    }

    private func open(host: String, thread: String?, project: String? = nil, projectThreads: Bool = false) {
        // A thread opens beside Recent, or in Recent's tab; a host or a project is shown in its own list, whose tab
        // takes the link's place rather than the one it had. On iPad and the Mac that is the Projects tab, in place of
        // the thread's.
        if thread == nil || project != nil, recent || !stacked {
            if stacked { parked[true] = (hostID, threadID) } else { threadID = "" }
            (recent, searching) = (false, false)
        }
        if host == hostID {
            if let thread { threadID = thread }
        } else {
            pendingThread = thread
            hostID = host
        }
        if thread != nil {
            if stacked, recent { recentFront = .detail } else { front = .detail }
        } else if stacked {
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
    /// Search's field, over the host Search was picked from, or every host.
    func searchField(query: Binding<String>, host: Inaba_V1_Host?, scope: Binding<String>) -> some View {
        searchable(text: query, prompt: host.map { Text("Search \($0.name)") } ?? Text("Threads, Messages and Projects"))
            .hostScopes(host, scope: scope)
    }

    /// The search field only with Search picked: iOS 26's; before it, Search is a tab like the others.
    @ViewBuilder func searchOnSearchTab() -> some View {
        if #available(iOS 26.0, *) { tabViewSearchActivation(.searchTabSelection) } else { self }
    }
}

extension View {
    /// A thread marked read once it has been on screen a moment, so a stream of events sends one mark: the main
    /// window's and a thread's own (ThreadWindow).
    func markedSeen(_ thread: Inaba_V1_Thread, in workspace: HostWorkspace) -> some View {
        modifier(MarkedSeen(thread: thread, workspace: workspace))
    }
}

/// What markedSeen does: here for the scene's phase, which a view extension does not read.
private struct MarkedSeen: ViewModifier {
    @Environment(\.scenePhase) private var scenePhase
    let thread: Inaba_V1_Thread
    let workspace: HostWorkspace

    func body(content: Content) -> some View {
        content.task(id: "\(thread.id) \(thread.activitySeq) \(scenePhase == .active)") {
            guard scenePhase == .active else { return }
            try? await Task.sleep(for: .seconds(1))
            guard !Task.isCancelled else { return }
            await workspace.markSeen(thread)
        }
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

/// A sidebar button's label as its rows have theirs: the title black, the symbol tinted.
private struct SidebarLabel: View {
    let title: LocalizedStringKey
    let systemImage: String
    init(_ title: LocalizedStringKey, systemImage: String) {
        self.title = title
        self.systemImage = systemImage
    }
    var body: some View {
        Label { Text(title).foregroundStyle(Color.primary) } icon: { Image(systemName: systemImage) }
    }
}
