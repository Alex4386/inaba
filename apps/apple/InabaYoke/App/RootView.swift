import InabaAPI
import SwiftUI

/// Hosts, a host's projects and threads, a thread: three columns on iPad, a stack on iPhone, as the split
/// view collapses by itself. What is picked is kept per window, by id, and comes back with it, except on iPhone, where
/// it would open the app on the thread rather than the list. While a thread is on screen it is marked read.
struct RootView: View {
    @Environment(Session.self) private var session
    @Environment(\.scenePhase) private var scenePhase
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

    private var thread: Inaba_V1_Thread? { workspace?.threads?.first { $0.id == threadID } }

    var body: some View {
        NavigationSplitView(preferredCompactColumn: $front) {
            HostsList(selectedID: $hostID, selected: $host, empty: $noHosts, reload: reload)
                #if !targetEnvironment(macCatalyst)
                // The Mac has Settings… (⌘,) in its app menu; iPhone and iPad have no menu bar always there to hold it.
                .toolbar {
                    ToolbarItem(placement: .topBarTrailing) { accountMenu }
                }
                #endif
        } content: {
            Group {
                // Only once the host and its workspace agree: a host picked by a link is the workspace's before the list has read it.
                if let host, let workspace, host.id == workspace.hostID {
                    ThreadsList(host: host, workspace: workspace, selectedID: $threadID, reload: reload, openProject: $openProject,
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
            Group {
                if let host, let workspace, host.id == workspace.hostID, let thread {
                    ThreadView(host: host, workspace: workspace, thread: thread, onOpen: { threadID = $0 }, onEnded: { threadID = "" })
                        // Read once it has been on screen a moment, so a stream of events sends one mark.
                        .task(id: "\(thread.id) \(thread.activitySeq) \(scenePhase == .active)") {
                            guard scenePhase == .active else { return }
                            try? await Task.sleep(for: .seconds(1))
                            guard !Task.isCancelled else { return }
                            await workspace.markSeen(thread)
                        }
                } else if let host, let workspace, host.id == workspace.hostID {
                    HostHome(host: host, workspace: workspace, threadID: $threadID)
                } else {
                    ContentUnavailableView("No Thread Selected", systemImage: "bubble.left.and.text.bubble.right")
                }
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
            if !userKey.isEmpty, userKey != key { (hostID, threadID) = ("", "") }
            userKey = key
        }
        .onChange(of: hostID, initial: true) { old, new in
            // Another host: its own threads, none picked yet unless a link asked for one. A link's thread is picked
            // even with no change seen: a notification that launched yoke picks its host before this first runs.
            if let pendingThread { threadID = pendingThread } else if old != new, !old.isEmpty { threadID = "" }
            pendingThread = nil
            workspace = new.isEmpty ? nil : session.inaba.map { HostWorkspace(inaba: $0, hostID: new) }
        }
        // A notification tapped for this window: its host, then its thread, as if picked.
        // Initial too: a notification that launched the app is in before this view is.
        .onChange(of: scene.opened, initial: true) { _, link in
            // Here, before a notification's thread is picked, so as not to set that aside too.
            if !launched {
                launched = true
                if UIDevice.current.userInterfaceIdiom == .phone { (hostID, threadID) = ("", "") }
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
            guard !hostID.isEmpty, host?.id != hostID, let inaba = session.inaba,
                  let r = try? await inaba.hosts.listHosts(request: Inaba_V1_ListHostsRequest()).value() else { return }
            if let found = r.hosts.first(where: { $0.id == hostID }) { host = found } else { hostID = "" }
        }
        // The picked thread's host, read here as well as by its list of threads: a notification's thread opens past
        // that list on iPhone, which is then never on screen to read them, and the thread would stay unknown.
        .task(id: "\(workspace?.hostID ?? "") \(threadID) \(reload)") {
            guard let workspace, !threadID.isEmpty else { return }
            // Until they have been read once: a first read as yoke launches may fail.
            while workspace.threads == nil, !Task.isCancelled {
                await workspace.refresh()
                if workspace.threads == nil { try? await Task.sleep(for: .seconds(2)) }
            }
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

    /// Settings, where the account, notifications, about and an administrator's administration all are: one tap.
    private var accountMenu: some View {
        Button("Settings", systemImage: "person.crop.circle") { settings = true }
    }

    /// A code or token waiting in a sheet.
    private struct Pending: Identifiable {
        let value: String
        var id: String { value }
    }

    private func open(host: String, thread: String?, project: String? = nil, projectThreads: Bool = false) {
        if host == hostID {
            if let thread { threadID = thread }
        } else {
            pendingThread = thread
            hostID = host
        }
        if thread != nil { front = .detail }
        reload += 1
        // Once the host's own threads list is up to take it.
        Task { @MainActor in
            if projectThreads { openProjectThreads = project } else { openProject = project }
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
