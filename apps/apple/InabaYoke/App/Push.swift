import Foundation
import InabaAPI
import InabaPush
import UIKit
import UserNotifications

/// Notifications for yoke: when the server forwards them (push.relay.enable), and once turned on in Devices
/// (or asked the first time a thread is started or a message sent, when they mean something), yoke gets its APNs
/// token, has its relay (YokePushRelay in Info.plist) turn the token into a handle bound to that server's key, and gives the server the handle and its own public key. Each
/// launch does it again, as handles expire. What arrives is sealed; the extension opens it.
@MainActor @Observable
final class Pusher: NSObject {
    static let shared = Pusher()
    /// The Keychain group the app and its notification extension share the key in.
    static let group = "group.me.alex4386.inaba.yoke"

    /// notAsked: offered, but the person has not been asked for permission yet.
    enum State: Equatable { case unknown, notOffered, notAsked, denied, off, on, failed(String) }
    private(set) var state = State.unknown

    /// The relay this build of the app pushes through: whoever builds it sets their own.
    private var relay: PushRelay? {
        (Bundle.main.object(forInfoDictionaryKey: "YokePushRelay") as? String).flatMap(URL.init(string:)).map(PushRelay.init)
    }

    /// Turned off in Devices: not registered again until it is turned on there.
    private var turnedOff: Bool {
        get { UserDefaults.standard.bool(forKey: "pushOff") }
        set { UserDefaults.standard.set(newValue, forKey: "pushOff") }
    }

    /// The server's device id, to remove it when signing out.
    private var deviceID: String? {
        get { UserDefaults.standard.string(forKey: "pushDevice") }
        set { UserDefaults.standard.set(newValue, forKey: "pushDevice") }
    }

    private var inaba: Inaba?
    private var serverKey = ""

    /// Registers for the signed-in server, if it forwards notifications and they are allowed; never asks.
    func update(for inaba: Inaba?) async {
        self.inaba = inaba
        guard let inaba else { return }
        guard relay != nil else {
            state = .notOffered
            return
        }
        let config: Inaba_V1_GetPushConfigResponse
        do {
            config = try await inaba.notifications.getPushConfig(request: Inaba_V1_GetPushConfigRequest()).value()
        } catch {
            state = .failed(Problem.describe(error))  // offline is not "not offered": Try Again shows
            return
        }
        guard config.relayEnabled, !config.relayKey.isEmpty else {
            state = .notOffered
            return
        }
        serverKey = config.relayKey
        if turnedOff {
            state = .off
            return
        }
        switch await UNUserNotificationCenter.current().notificationSettings().authorizationStatus {
        case .notDetermined: state = .notAsked
        case .denied: state = .denied
        default: UIApplication.shared.registerForRemoteNotifications()
        }
    }

    /// Devices' switch: on asks for permission if it has not been asked and registers; off takes this device off
    /// the server and stops registering it.
    func turn(on: Bool) async {
        if on {
            turnedOff = false
            if state == .notAsked {
                await ask()
            } else {
                await update(for: inaba)
            }
        } else {
            turnedOff = true
            await leaveServer()
            state = .off
        }
    }

    /// Asks for permission if it has not been asked yet, and registers once it is given: when a thread is
    /// started or a message sent, as that is when "tell me when the agent needs me" means something, or Turn On.
    func ask() async {
        guard state == .notAsked, !turnedOff else { return }
        guard (try? await UNUserNotificationCenter.current().requestAuthorization(options: [.alert, .sound, .badge])) == true else {
            state = .denied
            return
        }
        UIApplication.shared.registerForRemoteNotifications()
    }

    /// The token APNs gave this launch: through the relay to a handle, and to the server.
    func registered(token: Data) async {
        guard let inaba, let relay, !serverKey.isEmpty else { return }
        guard let key = PushKey.loadOrMake(group: Self.group) else {
            state = .failed(String(localized: "The notification key could not be saved on this device."))
            return
        }
        do {
            #if DEBUG
            let sandbox = true  // Xcode's builds push through APNs' sandbox; TestFlight and the App Store's don't.
            #else
            let sandbox = false
            #endif
            let handle = try await relay.register(token: token, sandbox: sandbox, serverKey: serverKey)
            var req = Inaba_V1_RegisterDeviceRequest()
            (req.platform, req.endpoint, req.publicKey, req.relayURL, req.label) =
                (.apns, handle.handle, key.publicKey.rawRepresentation.base64URLEncoded, relay.url.absoluteString, Session.device)
            deviceID = try await inaba.notifications.registerDevice(request: req).value().id
            state = .on
        } catch {
            state = .failed(Problem.describe(error))
        }
    }

    /// This device was removed in Devices: off until yoke opens again or it is turned on.
    func removed() {
        (deviceID, state) = (nil, .off)
    }

    /// The server forgets this device, while the token still lets yoke ask it to, and APNs stops sending to it.
    private func leaveServer() async {
        if let inaba, let id = deviceID {
            var req = Inaba_V1_DeleteDeviceRequest()
            req.id = id
            _ = await inaba.notifications.deleteDevice(request: req)
        }
        deviceID = nil
        UIApplication.shared.unregisterForRemoteNotifications()
    }

    func failed(_ error: Error) {
        state = .failed(error.localizedDescription)
    }

    /// Signing out: the server forgets this device, while the token still lets yoke ask it to, and this
    /// device stops taking notifications: without the key, the extension cannot open one still on its way.
    func forget() async {
        await leaveServer()
        PushKey.remove(group: Self.group)
        (deviceID, inaba, serverKey, state) = (nil, nil, "", .unknown)
    }
}

/// UIKit's half: the APNs token, and notifications shown while yoke is open or tapped.
final class AppDelegate: NSObject, UIApplicationDelegate, UNUserNotificationCenterDelegate {
    func application(_ application: UIApplication, didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]? = nil) -> Bool {
        UNUserNotificationCenter.current().delegate = self
        return true
    }

    func application(_ application: UIApplication, didRegisterForRemoteNotificationsWithDeviceToken deviceToken: Data) {
        Task { await Pusher.shared.registered(token: deviceToken) }
    }

    func application(_ application: UIApplication, didFailToRegisterForRemoteNotificationsWithError error: Error) {
        Task { @MainActor in Pusher.shared.failed(error) }
    }

    // Shown as a banner while yoke is open too, as one arriving for another thread should be.
    func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification) async -> UNNotificationPresentationOptions {
        [.banner, .list, .sound]
    }

    // Each window gets a delegate of its own, so a tapped notification can be handed to one window only.
    func application(_ application: UIApplication, configurationForConnecting session: UISceneSession, options: UIScene.ConnectionOptions) -> UISceneConfiguration {
        let config = UISceneConfiguration(name: nil, sessionRole: session.role)
        config.delegateClass = SceneDelegate.self
        return config
    }

    // A tapped notification opens its thread in the window the system tapped it for, or the one in front, and no other.
    func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse) async {
        guard let url = response.notification.request.content.userInfo["url"] as? String, let target = ThreadLink(url) else { return }
        await MainActor.run {
            let scene = response.targetScene ?? UIApplication.shared.connectedScenes.first { $0.activationState == .foregroundActive }
            (scene?.delegate as? SceneDelegate)?.opened = target
        }
    }
}

/// One window's half: the thread a notification tapped for it is about, for its RootView to open. SwiftUI puts it
/// in that window's environment, as it is an ObservableObject.
final class SceneDelegate: NSObject, UIWindowSceneDelegate, ObservableObject {
    @Published var opened: ThreadLink?
}

/// A thread a notification is about, from its web UI address: …/hosts/{host}/threads/{thread}.
struct ThreadLink: Equatable {
    let host: String
    let thread: String

    init?(_ url: String) {
        let parts = (URLComponents(string: url)?.path ?? url).split(separator: "/").map { String($0).removingPercentEncoding ?? String($0) }
        guard let h = parts.firstIndex(of: "hosts"), parts.count > h + 3, parts[h + 2] == "threads" else { return nil }
        (host, thread) = (parts[h + 1], parts[h + 3])
    }
}
