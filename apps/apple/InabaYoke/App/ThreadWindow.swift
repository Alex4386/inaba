import InabaAPI
import SwiftUI

/// A thread in a window of its own, on iPad and the Mac: the whole thread, its conversation and inspector, with no
/// sidebar. Unlike a panel's window (PaneWindow) it drives: the window is a client of its own to presence, with its
/// own host workspace, so two windows on two threads each drive theirs, and the same thread in two windows has one
/// driver and one watcher, as two web tabs do. The window is titled with the thread.
struct ThreadWindow: View {
    @Environment(Session.self) private var session
    @Environment(\.scenePhase) private var scenePhase
    @Environment(\.openWindow) private var openWindow
    @Environment(\.dismissWindow) private var dismissWindow
    @EnvironmentObject private var scene: SceneDelegate
    /// The window's thread; a fork or /clear's new thread takes its place, as in the main window.
    @Binding var link: ThreadLink
    /// This window, to the server's presence, as RootView's.
    @SceneStorage("client") private var clientID = ""
    @State private var host: Inaba_V1_Host?
    @State private var workspace: HostWorkspace?
    /// A read of the host's threads has landed: a thread missing from it is gone.
    @State private var read = false
    /// The account has no such host, or no longer.
    @State private var hostGone = false

    private var thread: Inaba_V1_Thread? { workspace?.threads?.first { $0.id == link.thread } }

    var body: some View {
        NavigationStack {
            if let host, let workspace, let thread {
                ThreadView(host: host, workspace: workspace, thread: thread, onOpen: { link.thread = $0 }, onEnded: { dismissWindow() })
                    .markedSeen(thread, in: workspace)
            } else if hostGone || read && host != nil {
                ContentUnavailableView("Thread Not Found", systemImage: "bubble.left.and.text.bubble.right")
            } else {
                ProgressView()
            }
        }
        .threadInspector()
        // Another thread a link in it opens, in a window of its own too; its host removed closes this one.
        .environment(\.openThread) { h, t in openWindow(id: "thread", value: ThreadLink(host: h, thread: t)) }
        .environment(\.hostRemoved) { id in if id == link.host { dismissWindow() } }
        // The scene's title, which the window list and the Mac's Window menu show: SwiftUI gives it no navigation title.
        // Again once the scene is connected, which may come after this is first drawn.
        .onChange(of: [thread.map { $0.title.isEmpty ? String(localized: "New thread") : $0.title } ?? "", "\(scene.windowScene != nil)"], initial: true) { _, v in
            if !v[0].isEmpty { scene.windowScene?.title = v[0] }
        }
        // Links opened in the app go to the main window, which has their sheets and its sidebar to show them in.
        .handlesExternalEvents(preferring: [], allowing: [])
        // A fork or /clear's thread: read at once, waited for meanwhile rather than said to be gone.
        .onChange(of: link.thread) { read = false }
        // A notification tapped while this window is in front: its thread's own window.
        .onChange(of: scene.opened, initial: true) { _, opened in
            guard let opened else { return }
            scene.opened = nil
            openWindow(id: "thread", value: opened)
        }
        // The host, read again as the hosts list reads it, for its being online and what may be done on it. One no
        // longer the account's, removed in another window or the account signed in being another, closes this one.
        .task(id: "\(link.host) \(session.inaba?.token ?? "") \(scenePhase != .background)") {
            guard let inaba = session.inaba else { return }
            if workspace?.hostID != link.host || workspace?.inaba.token != inaba.token { (workspace, host, read, hostGone) = (HostWorkspace(inaba: inaba, hostID: link.host), nil, false, false) }
            guard scenePhase != .background else { return }
            while !Task.isCancelled {
                if let r = try? await inaba.hosts.listHosts(request: Inaba_V1_ListHostsRequest()).value(), !Task.isCancelled {
                    let now = r.hosts.first { $0.id == link.host }
                    if now != host { host = now }
                    if now == nil { hostGone = true; return dismissWindow() }
                }
                // Sooner until first read: a first call as yoke launches may fail.
                try? await Task.sleep(for: .seconds(host == nil ? 2 : 5))
            }
        }
        // The thread's state, as the main window's lists read it every few seconds; the account's marks once.
        .task(id: "\(link.host) \(link.thread) \(session.inaba?.token ?? "") \(workspace != nil) \(scenePhase != .background)") {
            guard let workspace, scenePhase != .background else { return }
            async let account: Void = workspace.refreshAccount()
            while !Task.isCancelled {
                if await workspace.refresh() { read = true }
                try? await Task.sleep(for: .seconds(3))
            }
            await account
        }
        .task(id: "\(link.thread) \(workspace != nil) \(scenePhase)") { await heartbeat() }
        // A window closed lets its seat go at once, as a web tab closing does.
        .onDisappear { if let workspace { Task { await workspace.leave() } } }
    }

    /// Says where this window is every few seconds, as RootView's heartbeat does for the main window.
    private func heartbeat() async {
        guard let workspace else { return }
        if clientID.isEmpty { clientID = UUID().uuidString }
        let thread = link.thread
        repeat {
            await workspace.beat(client: clientID, thread: thread, me: session.user?.id, stealth: session.user?.stealth ?? false)
            guard scenePhase != .background else { return }
            try? await Task.sleep(for: .seconds(10))
        } while !Task.isCancelled
    }
}
