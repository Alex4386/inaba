import SwiftUI

/// yoke: inaba on iPhone and iPad, in place of the web UI. Signed in, it shows the server's hosts,
/// a host's threads, and a thread; signed out, the sign-in.
@main
struct YokeApp: App {
    @UIApplicationDelegateAdaptor(AppDelegate.self) private var delegate
    @State private var session = Session()
    @Environment(\.scenePhase) private var scenePhase

    var body: some Scene {
        WindowGroup {
            Group {
                if session.inaba == nil {
                    SignInView()
                } else {
                    RootView()
                }
            }
            .environment(session)
            .environment(Pusher.shared)
            .animation(.smooth, value: session.inaba == nil)
            // Notifications follow the sign-in: registered for each server signed in to, each time yoke comes to the
            // front (a server may have turned them on since, and handles expire).
            .task(id: "\(session.inaba?.token ?? "") \(scenePhase == .active)") {
                guard scenePhase == .active else { return }
                await Pusher.shared.update(for: session.inaba)
            }
        }
        .commands {
            YokeCommands()
            InspectorCommands()
        }
        // A thread in a window of its own, opened from its menu on iPad and the Mac: a window as the main one is, its
        // sidebar and all, on that thread.
        WindowGroup(id: "thread", for: ThreadLink.self) { $link in
            if let link, session.inaba != nil {
                RootView(start: link).environment(session).environment(Pusher.shared)
                    // Links opened in the app go to the main window.
                    .handlesExternalEvents(preferring: [], allowing: [])
            }
        }
        // A thread's panel in a window of its own, opened from its toolbar on iPad and the Mac (PaneWindow).
        WindowGroup(id: "pane", for: PaneLink.self) { $link in
            if let link, session.inaba != nil {
                PaneWindow(link: link).environment(session)
            }
        }
    }
}
