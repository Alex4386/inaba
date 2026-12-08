import InabaAPI
import SwiftUI
import UserNotifications
import WatchKit

/// Inaba Yoke on Apple Watch: installed with the iPhone app, it runs on its own once the iPhone has handed it the sign-in.
@main
struct WatchApp: App {
    @WKApplicationDelegateAdaptor(WatchDelegate.self) private var delegate

    var body: some Scene {
        WindowGroup {
            RootView().environment(WatchSession.shared)
        }
    }
}

/// The threads once signed in; before, how to be.
struct RootView: View {
    @Environment(WatchSession.self) private var session

    var body: some View {
        if let inaba = session.inaba {
            ThreadsView(inaba: inaba).id(inaba.token)
                // The watch's own notifications, again each launch, as handles expire.
                .task(id: inaba.token) { await WatchPusher.shared.update(for: inaba) }
        } else {
            ContentUnavailableView {
                Label("Not Signed In", systemImage: "iphone")
            } description: {
                Text("Open Inaba Yoke on your iPhone and sign in. This watch is signed in with it.")
            }
        }
    }
}

/// The watch's APNs token, and a tapped notification, the watch's own or the iPhone's shown here, opening its thread.
/// Its address is the web UI's, on the server signed in to (the server's notify).
final class WatchDelegate: NSObject, WKApplicationDelegate, UNUserNotificationCenterDelegate {
    func applicationDidFinishLaunching() {
        UNUserNotificationCenter.current().delegate = self
    }

    func didRegisterForRemoteNotifications(withDeviceToken deviceToken: Data) {
        Task { await WatchPusher.shared.registered(token: deviceToken) }
    }

    /// The refresh WatchPusher schedules, to renew the handle with the app not opened.
    func handle(_ backgroundTasks: Set<WKRefreshBackgroundTask>) {
        for task in backgroundTasks {
            Task { @MainActor in
                if task is WKApplicationRefreshBackgroundTask, let inaba = WatchSession.shared.inaba {
                    await WatchPusher.shared.renew(for: inaba)
                }
                task.setTaskCompletedWithSnapshot(false)
            }
        }
    }

    func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification) async -> UNNotificationPresentationOptions {
        [.banner, .list, .sound]
    }

    @MainActor
    func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse) async {
        guard let url = (response.notification.request.content.userInfo["url"] as? String).flatMap(URL.init(string:)),
              let route = WorkspaceRoute(url), route.thread != nil else { return }
        WatchSession.shared.opened = route
    }
}
