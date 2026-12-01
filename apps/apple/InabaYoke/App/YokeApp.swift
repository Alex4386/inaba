import SwiftUI

/// yoke: inaba on iPhone and iPad, in place of the web UI. Signed in, it shows the server's hosts,
/// a host's threads, and a thread; signed out, the sign-in.
@main
struct YokeApp: App {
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
            .animation(.smooth, value: session.inaba == nil)
        }
        .commands { YokeCommands() }
    }
}
