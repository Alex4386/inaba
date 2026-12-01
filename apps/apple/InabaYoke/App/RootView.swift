import InabaAPI
import SwiftUI

/// Hosts, a host's projects and threads, a thread: three columns on iPad, a stack on iPhone, as the split
/// view collapses by itself. What is picked is kept per window, by id, and comes back with it. While a
/// thread is on screen it is marked read, and the server is told so it holds back pushes about it.
struct RootView: View {
    @Environment(Session.self) private var session
    @Environment(\.scenePhase) private var scenePhase
    @SceneStorage("host") private var hostID = ""
    @SceneStorage("thread") private var threadID = ""
    /// This window, to the server's presence: one person in two windows is in two places.
    @SceneStorage("client") private var clientID = ""
    @State private var host: Inaba_V1_Host?
    @State private var workspace: HostWorkspace?
    @State private var openProject: String?
    @State private var account = false
    @State private var settings = false
    @State private var admin = false
    /// A machine's code to approve, or an invite to accept, from a link opened in the app.
    @State private var approving: String?
    @State private var joining: String?
    /// Bumped to read the lists again: ⌘R, and coming back to the app.
    @State private var reload = 0

    private var thread: Inaba_V1_Thread? { workspace?.threads?.first { $0.id == threadID } }

    var body: some View {
        NavigationSplitView {
            HostsList(selectedID: $hostID, selected: $host, reload: reload)
                .toolbar {
                    ToolbarItem(placement: .topBarTrailing) { accountMenu }
                }
        } content: {
            if let host, let workspace {
                ThreadsList(host: host, workspace: workspace, selectedID: $threadID, reload: reload, openProject: $openProject)
            } else {
                ContentUnavailableView("No Host Selected", systemImage: "server.rack", description: Text("Pick a host to see its threads."))
            }
        } detail: {
            if let host, let workspace, let thread {
                ThreadView(host: host, workspace: workspace, thread: thread, onOpen: { threadID = $0 }, onEnded: { threadID = "" })
                    // Read once it has been on screen a moment, so a stream of events sends one mark.
                    .task(id: "\(thread.id) \(thread.activitySeq) \(scenePhase == .active)") {
                        guard scenePhase == .active else { return }
                        try? await Task.sleep(for: .seconds(1))
                        guard !Task.isCancelled else { return }
                        await workspace.markSeen(thread)
                    }
            } else if let host, let workspace {
                HostHome(host: host, workspace: workspace, threadID: $threadID)
            } else {
                ContentUnavailableView("No Thread Selected", systemImage: "bubble.left.and.text.bubble.right")
            }
        }
        // A host removed from its settings or its row: this window leaves it if it was on it.
        .environment(\.hostRemoved) { id in
            if hostID == id { hostID = "" }
            reload += 1
        }
        .onChange(of: hostID, initial: true) { old, new in
            // Another host: its own threads, none picked yet.
            if old != new, !old.isEmpty { threadID = "" }
            workspace = new.isEmpty ? nil : session.inaba.map { HostWorkspace(inaba: $0, hostID: new) }
        }
        // A tapped notification: its host, then its thread, as if picked.
        .onChange(of: Pusher.shared.opened) { _, link in
            guard let link else { return }
            Pusher.shared.opened = nil
            open(host: link.host, thread: link.thread)
        }
        // A web UI address opened in the app.
        .onOpenURL { url in
            if let code = HostAdmin.deviceCode(in: url) {
                approving = code
            } else if url.pathComponents.contains("invite"), let token = HostAdmin.inviteToken(url.absoluteString) {
                joining = token
            } else if let route = WorkspaceRoute(url) {
                open(host: route.host, thread: route.thread, project: route.project)
            }
        }
        .onChange(of: scenePhase) { _, phase in
            guard phase == .active else { return }
            reload += 1
            Task { await session.refreshUser() }
        }
        .task(id: "\(hostID) \(threadID) \(scenePhase)") { await heartbeat() }
        .focusedSceneValue(\.refresh) { reload += 1 }
        .focusedSceneValue(\.showAccount) { account = true }
        .sheet(isPresented: $account) { SheetStack { AccountView() } }
        .sheet(isPresented: $settings) { SheetStack { SettingsView() } }
        .sheet(isPresented: $admin) { SheetStack { AdminView { h in admin = false; open(host: h.id, thread: nil) } } }
        .sheet(item: Binding(get: { approving.map(Pending.init) }, set: { approving = $0?.value })) { p in
            SheetStack { ApproveMachineView(code: p.value) { h in approving = nil; if let h { open(host: h.id, thread: nil) } } }
        }
        .sheet(item: Binding(get: { joining.map(Pending.init) }, set: { joining = $0?.value })) { p in
            SheetStack { AcceptInviteView(token: p.value) { h in joining = nil; open(host: h.id, thread: nil) } }
        }
    }

    private var accountMenu: some View {
        Menu("Account", systemImage: "person.crop.circle") {
            Button("Account…", systemImage: "person.crop.circle") { account = true }
            Button("Settings…", systemImage: "gearshape") { settings = true }
            if session.user?.admin == true {
                Button("Administration…", systemImage: "building.columns") { admin = true }
            }
        }
    }

    /// A code or token waiting in a sheet.
    private struct Pending: Identifiable {
        let value: String
        var id: String { value }
    }

    private func open(host: String, thread: String?, project: String? = nil) {
        hostID = host
        reload += 1
        // After the host's change has cleared the thread it had.
        Task { @MainActor in
            if let thread { threadID = thread }
            openProject = project
        }
    }

    /// Says where this window is every few seconds, so others see it there and pushes about the thread
    /// on screen are held back; a window going away says it is no longer looking.
    private func heartbeat() async {
        guard let inaba = session.inaba, let workspace, !hostID.isEmpty else { return }
        if clientID.isEmpty { clientID = UUID().uuidString }
        var req = Inaba_V1_HeartbeatRequest()
        (req.clientID, req.hostID, req.threadID, req.visible) = (clientID, hostID, threadID, scenePhase == .active)
        repeat {
            if let r = try? await inaba.presence.heartbeat(request: req).value() {
                let me = session.user?.id
                workspace.people = r.present.filter { $0.userID != me }
            }
            guard scenePhase != .background else { return }
            try? await Task.sleep(for: .seconds(10))
        } while !Task.isCancelled
    }
}
