import SwiftUI

/// yoke: inaba on iPhone and iPad, in place of the web UI. Signed in, it shows the server's hosts,
/// a host's threads, and a thread; signed out, the sign-in.
@main
struct YokeApp: App {
    @UIApplicationDelegateAdaptor(AppDelegate.self) private var delegate
    @State private var session = Session()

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
            // Notifications follow the sign-in: registered for each server signed in to, each launch.
            .task(id: session.inaba?.token) { await Pusher.shared.update(for: session.inaba) }
        }
        .commands { YokeCommands() }
    }
}
