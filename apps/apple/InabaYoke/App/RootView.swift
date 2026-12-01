import InabaAPI
import SwiftUI

/// Hosts, a host's threads, a thread: three columns on iPad, a stack on iPhone, as the split view
/// collapses by itself. What is picked is kept per window, by id, and comes back with it.
struct RootView: View {
    @Environment(Session.self) private var session
    @Environment(\.scenePhase) private var scenePhase
    @SceneStorage("host") private var hostID = ""
    @SceneStorage("thread") private var threadID = ""
    @State private var host: Inaba_V1_Host?
    @State private var thread: Inaba_V1_Thread?
    @State private var account = false
    /// Bumped to read the lists again: ⌘R, and coming back to the app.
    @State private var reload = 0

    var body: some View {
        NavigationSplitView {
            HostsList(selectedID: $hostID, selected: $host, reload: reload)
                .toolbar {
                    ToolbarItem(placement: .topBarTrailing) {
                        Button("Account", systemImage: "person.crop.circle") { account = true }
                    }
                }
        } content: {
            if let host {
                ThreadsList(host: host, selectedID: $threadID, selected: $thread, reload: reload)
            } else {
                ContentUnavailableView("No Host Selected", systemImage: "server.rack", description: Text("Pick a host to see its threads."))
            }
        } detail: {
            if let host, let thread {
                ThreadView(host: host, thread: thread)
            } else {
                ContentUnavailableView("No Thread Selected", systemImage: "bubble.left.and.text.bubble.right")
            }
        }
        .onChange(of: hostID) { old, _ in
            // Another host: its own threads, none picked yet.
            if !old.isEmpty { (threadID, thread) = ("", nil) }
        }
        // A tapped notification: its host, then its thread, as if picked.
        .onChange(of: Pusher.shared.opened) { _, link in
            guard let link else { return }
            hostID = link.host
            Pusher.shared.opened = nil
            reload += 1
            // After the host's change has cleared the thread it had.
            Task { @MainActor in threadID = link.thread }
        }
        .onChange(of: scenePhase) { _, phase in
            guard phase == .active else { return }
            reload += 1
            Task { await session.refreshUser() }
        }
        .focusedSceneValue(\.refresh) { reload += 1 }
        .focusedSceneValue(\.showAccount) { account = true }
        .sheet(isPresented: $account) { AccountView() }
    }
}
