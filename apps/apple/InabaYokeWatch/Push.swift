import Foundation
import InabaAPI
import InabaActivity
import UserNotifications
import WatchKit

/// The watch's own notifications, so they arrive with the iPhone off or away. As the iPhone app does (Pusher there):
/// - once signed in, and only when the server forwards notifications (push.relay.enable);
/// - the watch's APNs token goes through the relay, for the watch app's topic, to a handle bound to the server's key;
/// - the server gets the handle and the watch's own key, as another of the account's devices;
/// - each launch does it again, and a background refresh about weekly, as handles expire after 30 days.
/// The server sends to the iPhone and the watch both; the system shows each once, where the person is.
@MainActor
final class WatchPusher {
    static let shared = WatchPusher()
    /// The group the app and its notification extension share the watch's key in.
    static let group = "group.me.alex4386.inaba.yoke"

    private var inaba: Inaba?
    private var serverKey = ""

    /// The relay this build pushes through, the iPhone app's.
    private var relay: PushRelay? {
        (Bundle.main.object(forInfoDictionaryKey: "YokePushRelay") as? String).flatMap(URL.init(string:)).map(PushRelay.init)
    }

    /// The server's device id, to remove it when signing out.
    private var deviceID: String? {
        get { UserDefaults.standard.string(forKey: "pushDevice") }
        set { UserDefaults.standard.set(newValue, forKey: "pushDevice") }
    }

    /// The last APNs token, for the background refresh to register again without waiting on APNs.
    private var token: Data? {
        get { UserDefaults.standard.data(forKey: "pushToken") }
        set { UserDefaults.standard.set(newValue, forKey: "pushToken") }
    }

    #if DEBUG
    private static let sandbox = true  // Xcode's builds push through APNs' sandbox; TestFlight and the App Store's don't.
    #else
    private static let sandbox = false
    #endif

    /// Registers for the signed-in server, if it forwards notifications; asks for permission the first time.
    /// Notifications turned off in the watch's settings take it off the server too; the key stays.
    // shortcut: no switch and no state shown on the watch; the iPhone's Devices lists and removes it until the watch
    // app next opens, as the iPhone's own row does. Add a switch if asked.
    /// True when it registers.
    @discardableResult
    func update(for inaba: Inaba) async -> Bool {
        self.inaba = inaba
        guard relay != nil, let config = try? await inaba.notifications.getPushConfig(request: Inaba_V1_GetPushConfigRequest()).value(),
              config.relayEnabled, !config.relayKey.isEmpty, self.inaba?.token == inaba.token else { return false }
        serverKey = config.relayKey
        let center = UNUserNotificationCenter.current()
        switch await center.notificationSettings().authorizationStatus {
        case .denied:
            await leaveServer(inaba)
            return false
        case .notDetermined:
            guard (try? await center.requestAuthorization(options: [.alert, .sound])) == true else { return false }
        default: break
        }
        WKApplication.shared().registerForRemoteNotifications()
        WKApplication.shared().scheduleBackgroundRefresh(withPreferredDate: .now + 7 * 86400, userInfo: nil) { _ in }
        return true
    }

    /// The background refresh: a new handle for the last token, as the app may not be opened for weeks.
    func renew(for inaba: Inaba) async {
        if await update(for: inaba), let token { await registered(token: token) }
    }

    /// The token APNs gave this launch: through the relay to a handle, and to the server.
    func registered(token: Data) async {
        self.token = token
        guard let inaba, let relay, !serverKey.isEmpty, let key = PushKey.loadOrMake(group: Self.group),
              let handle = try? await relay.register(token: token, sandbox: Self.sandbox, serverKey: serverKey, app: "watch") else { return }
        var req = Inaba_V1_RegisterDeviceRequest()
        let label = String(localized: "Inaba Yoke on \(WKInterfaceDevice.current().model), \(Date.now.formatted(date: .abbreviated, time: .omitted))")
        (req.platform, req.endpoint, req.publicKey, req.relayURL, req.label) =
            (.apns, handle.handle, key.publicKey.rawRepresentation.base64URLEncoded, relay.url.absoluteString, label)
        let id = try? await inaba.notifications.registerDevice(request: req).value().id
        // Signed out meanwhile: not kept, as the device goes with the old sign-in's token when it is revoked.
        if self.inaba?.token == inaba.token { deviceID = id }
    }

    /// Signing out: the key goes at once, so nothing still on its way opens, and APNs stops sending here. Then the
    /// server forgets this watch, while the token still lets it (the iPhone revoking the token takes it already).
    func forget(_ inaba: Inaba?) async {
        let id = deviceID
        (deviceID, token) = (nil, nil)
        // Another sign-in may have started registering already: that one stays.
        if self.inaba?.token == inaba?.token { (self.inaba, serverKey) = (nil, "") }
        PushKey.remove(group: Self.group)
        WKApplication.shared().unregisterForRemoteNotifications()
        if let inaba { await leaveServer(inaba, id: id) }
    }

    private func leaveServer(_ inaba: Inaba, id: String? = nil) async {
        guard let id = id ?? deviceID else { return }
        deviceID = nil
        var req = Inaba_V1_DeleteDeviceRequest()
        req.id = id
        _ = await inaba.notifications.deleteDevice(request: req)
    }
}
