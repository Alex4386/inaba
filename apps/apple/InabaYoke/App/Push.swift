import Foundation
import InabaAPI
import InabaPush
import UIKit
import UserNotifications
#if canImport(ActivityKit) && os(iOS) && !targetEnvironment(macCatalyst)
import InabaActivity
#endif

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
        // A key kept from before is this install's, as the Keychain keeps it on this device alone: the device id kept
        // with it is then this install's too, where one a backup brought to another phone is that phone's.
        let installed = PushKey.load(group: Self.group) != nil
        guard let key = PushKey.loadOrMake(group: Self.group) else {
            state = .failed(String(localized: "The notification key could not be saved on this device."))
            return
        }
        // On an iPhone or iPad, the Secure Enclave's key, which the Live Activity's widget can use as it cannot the Keychain.
        let enclave = PushKey.enclaveOrMake(group: Self.group)
        do {
            let handle = try await relay.register(token: token, sandbox: Self.sandbox, serverKey: serverKey)
            let register = { (publicKey: Data) in
                var req = Inaba_V1_RegisterDeviceRequest()
                (req.platform, req.endpoint, req.publicKey, req.relayURL, req.label) =
                    (.apns, handle.handle, publicKey.base64URLEncoded, relay.url.absoluteString, Session.device)
                return try await inaba.notifications.registerDevice(request: req).value()
            }
            let forget = { (id: String) in
                var gone = Inaba_V1_DeleteDeviceRequest()
                gone.id = id
                _ = await inaba.notifications.deleteDevice(request: gone)
            }
            let before = installed ? deviceID : nil
            var device: Inaba_V1_PushDevice?
            if let enclave {
                do {
                    device = try await register(enclave.publicKey.x963Representation)
                } catch let e as ConnectError where e.code == .resourceExhausted && before != nil {
                    // The new key is a new device to the server, and the account is at its limit: the one it replaces
                    // goes first, then the key is given again.
                    if let before { await forget(before) }
                    device = try? await register(enclave.publicKey.x963Representation)
                } catch let e as ConnectError where e.code == .invalidArgument {
                    // A server from before it takes X25519 keys alone.
                }
            }
            if device == nil { device = try await register(key.publicKey.rawRepresentation) }
            guard let device else { return }
            // A new key (the enclave's first, or one made again after a restore) is a new device to the server, which
            // would push each notification to the one before too: it goes.
            if let before, before != device.id { await forget(before) }
            deviceID = device.id
            state = .on
            LiveActivities.resume()
            await catchUp()
        } catch {
            state = .failed(Problem.describe(error))
        }
    }

    #if DEBUG
    private static let sandbox = true  // Xcode's builds push through APNs' sandbox; TestFlight and the App Store's don't.
    #else
    private static let sandbox = false
    #endif

    /// A Live Activity's push token, registered at the relay as the device's own is, for the server to push the
    /// thread's turn to, sealed to this device's key. Not before the device is registered: that gives them all again,
    /// as it does each time yoke comes to the front. since is when the activity was started, so the server tells this
    /// turn's end from the one before's.
    func follow(activityToken token: Data, host: String, thread: String, since: Double?) async {
        // The token often comes as the phone is locked after sending: without this, iOS suspends yoke before the
        // server hears of the activity, and nothing is pushed to it, its end included.
        let time = BackgroundTime("Live Activity")
        defer { time.end() }
        // Tried once more a little later, as the token comes once: failing leaves the activity to what yoke itself
        // sees while open, until it next comes to the front.
        for attempt in 0..<2 {
            if attempt > 0 { try? await Task.sleep(for: .seconds(5)) }
            guard let inaba, let relay, !serverKey.isEmpty, let deviceID else { return }
            guard let handle = try? await relay.register(token: token, sandbox: Self.sandbox, serverKey: serverKey) else { continue }
            var req = Inaba_V1_StartLiveActivityRequest()
            (req.deviceID, req.hostID, req.threadID, req.handle) = (deviceID, host, thread, handle.handle)
            if let since { req.since = Google_Protobuf_Timestamp(timeIntervalSince1970: since) }
            if (try? await inaba.notifications.startLiveActivity(request: req).value()) != nil { return }
        }
    }

    /// The server restarted, forgetting the Live Activities it followed (its wake, internal/server WakeApps): each running
    /// one is given again, and the threads of their hosts read, so a turn that ended meanwhile ends here at once.
    func restarted() async -> UIBackgroundFetchResult {
        let hosts = LiveActivities.hosts
        guard !hosts.isEmpty, let inaba = signedIn else { return .noData }
        // iOS gives a push like this about 30 s and ends yoke past it, while a slow call waits URLSession's 60 s: what
        // is not done in 20 s is cancelled (Connect's calls stop on it), and the activities wait for yoke to open.
        let done = await withTaskGroup(of: Bool.self) { group in
            group.addTask { await self.giveAgain(hosts, inaba); return true }
            group.addTask { try? await Task.sleep(for: .seconds(20)); return false }
            let first = await group.next() ?? false
            group.cancelAll()
            return first
        }
        return done ? .newData : .failed
    }

    private func giveAgain(_ hosts: Set<String>, _ inaba: Inaba) async {
        // Launched for this alone, yoke has not registered yet, which giving them again needs.
        if self.inaba == nil || serverKey.isEmpty { await update(for: inaba) }
        LiveActivities.resume()
        // As HostWorkspace reads them.
        await withTaskGroup(of: Void.self) { group in
            for h in hosts {
                group.addTask {
                    guard let r = try? await inaba.host(h).threads.listThreads(request: Inaba_V1_ListThreadsRequest()).value() else { return }
                    await LiveActivities.update(hostID: h, threads: r.threads)
                }
            }
        }
    }

    /// Removes the notifications shown here that the server took back: their question was answered, or their thread
    /// read, elsewhere. Matched by the tag the extension kept, or for one shown before it kept it, the request's
    /// identifier, which is its tag when that is short.
    static func withdraw(_ ws: [PushMessage.Withdrawal]) async {
        guard !ws.isEmpty else { return }
        let center = UNUserNotificationCenter.current()
        let shown = await center.deliveredNotifications()
        let gone = Withdrawals.removed(shown.map {
            let info = $0.request.content.userInfo
            return .init(tag: info["tag"] as? String ?? $0.request.identifier, at: (info["at"] as? NSNumber)?.int64Value ?? 0)
        }, by: ws)
        center.removeDeliveredNotifications(withIdentifiers: gone.map { shown[$0].request.identifier })
    }

    /// Removes what the server took back while a push could not say it: iOS holds back pushes that show nothing,
    /// and never wakes an app the person closed. Each time yoke comes to the front and registers again.
    private func catchUp() async {
        guard let inaba,
              let list = try? await inaba.notifications.listWithdrawals(request: Inaba_V1_ListWithdrawalsRequest()).value() else { return }
        await Self.withdraw(list.withdrawals.map { .init(tag: $0.tag, before: $0.before.seconds * 1000 + Int64($0.before.nanos / 1_000_000)) })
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

    /// A thread's notification is answered by writing into it, as Messages' are.
    static let threadCategory = UNNotificationCategory(
        identifier: PushMessage.threadCategory,
        actions: [UNTextInputNotificationAction(identifier: "reply", title: String(localized: "Reply"), textInputButtonTitle: String(localized: "Send"), textInputPlaceholder: "")],
        intentIdentifiers: [])

    /// The client a reply written into a notification is sent from, apart from any window's.
    private var replyClient: String {
        if let id = UserDefaults.standard.string(forKey: "replyClient") { return id }
        let id = UUID().uuidString
        UserDefaults.standard.set(id, forKey: "replyClient")
        return id
    }

    /// The sign-in, for what yoke may have been launched for alone, before Session has signed in: then as Session keeps it.
    var signedIn: Inaba? {
        let server = UserDefaults.standard.string(forKey: "server") ?? ""
        return inaba ?? URL(string: server).flatMap { url in Keychain.token(for: server).map { Inaba(server: url, token: $0) } }
    }

    /// Sends a reply written into a thread's notification. The seat is taken when no one holds it or this account
    /// holds it in another tab or app; another user's is left alone, and a notification says the reply was not sent.
    func reply(_ text: String, to link: ThreadLink) async {
        let text = text.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !text.isEmpty else { return }
        guard let inaba = signedIn else { return }
        let client = replyClient
        var req = Inaba_V1_HeartbeatRequest()
        (req.clientID, req.hostID, req.threadID) = (client, link.host, link.thread)
        do {
            let me = try await inaba.auth.whoAmI(request: Inaba_V1_WhoAmIRequest()).value()
            var seat = Seat(try await inaba.presence.heartbeat(request: req).value(), client: client, thread: link.thread, me: me.id)
            if seat.byAnotherUser { return notSent(String(localized: "In use by another user."), link) }
            if !seat.mine {
                (req.take, req.from) = (true, seat.driver)
                seat = Seat(try await inaba.presence.heartbeat(request: req).value(), client: client, thread: link.thread, me: me.id)
                guard seat.mine else { return notSent(String(localized: "Couldn't take control; someone else has it."), link) }
            }
            _ = try await inaba.host(link.host).threads.startTurn(request: .with { ($0.threadID, $0.text) = (link.thread, text) }).value()
        } catch {
            notSent(Problem.describe(error), link)
        }
    }

    /// Says a reply was not sent, in the thread's stack, opening the thread when tapped.
    private func notSent(_ why: String, _ link: ThreadLink) {
        let content = UNMutableNotificationContent()
        (content.title, content.body, content.threadIdentifier) = (String(localized: "Reply Not Sent"), why, link.thread)
        content.userInfo["url"] = "/ui/hosts/\(link.host)/threads/\(link.thread)"
        UNUserNotificationCenter.current().add(UNNotificationRequest(identifier: UUID().uuidString, content: content, trigger: nil))
    }

    /// Signing out: the server forgets this device, while the token still lets yoke ask it to, and this
    /// device stops taking notifications: without the key, the extension cannot open one still on its way.
    func forget() async {
        await leaveServer()
        LiveActivities.endAll()
        PushKey.remove(group: Self.group)
        (deviceID, inaba, serverKey, state) = (nil, nil, "", .unknown)
    }
}

/// UIKit's half: the APNs token, and notifications shown while yoke is open or tapped.
final class AppDelegate: NSObject, UIApplicationDelegate, UNUserNotificationCenterDelegate {
    func application(_ application: UIApplication, didFinishLaunchingWithOptions launchOptions: [UIApplication.LaunchOptionsKey: Any]? = nil) -> Bool {
        UNUserNotificationCenter.current().delegate = self
        UNUserNotificationCenter.current().setNotificationCategories([Pusher.threadCategory])
        #if canImport(ActivityKit) && os(iOS) && !targetEnvironment(macCatalyst)
        StopTurnIntent.stop = LiveActivities.stop
        PlanIntent.act = LiveActivities.plan
        #endif
        return true
    }

    func application(_ application: UIApplication, didRegisterForRemoteNotificationsWithDeviceToken deviceToken: Data) {
        Task { await Pusher.shared.registered(token: deviceToken) }
    }

    // A push that shows nothing, from the relay ("w", sealed as a notification is): notifications to remove, or the server
    // saying it restarted.
    func application(_ application: UIApplication, didReceiveRemoteNotification userInfo: [AnyHashable: Any]) async -> UIBackgroundFetchResult {
        guard let sealed = userInfo["w"] as? String,
              let m = try? SealedPush.open(base64URL: sealed, with: PushKey.keys(group: Pusher.group)) else { return .noData }
        if m.restarted == true { return await Pusher.shared.restarted() }
        guard let ws = m.withdraw else { return .noData }
        await Pusher.withdraw(ws)
        return .newData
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
        if let written = response as? UNTextInputNotificationResponse {
            return await Pusher.shared.reply(written.userText, to: target)
        }
        await MainActor.run {
            // The one in front is not active yet while the tap is still bringing yoke up: then any window, and with none
            // connected yet, as when the tap launched yoke, the first to connect.
            let scenes = UIApplication.shared.connectedScenes
            let scene = response.targetScene ?? scenes.first { $0.activationState == .foregroundActive } ?? scenes.first { SceneDelegate.windows.object(forKey: $0) != nil }
            if let scene, let window = SceneDelegate.windows.object(forKey: scene) { window.opened = target } else { SceneDelegate.pending = target }
        }
    }
}

/// Time iOS gives yoke to finish in the background, given back when done or when iOS says it is up, whichever is first:
/// one not given back by then has iOS end yoke.
@MainActor private final class BackgroundTime {
    private var id = UIBackgroundTaskIdentifier.invalid

    init(_ name: String) {
        id = UIApplication.shared.beginBackgroundTask(withName: name) { [weak self] in self?.end() }
    }

    /// Nothing for one iOS gave no time (.invalid), or given back already.
    func end() {
        guard id != .invalid else { return }
        UIApplication.shared.endBackgroundTask(id)
        id = .invalid
    }
}

/// One window's half: the thread a notification tapped for it is about, for its RootView to open. SwiftUI puts it
/// in that window's environment, as it is an ObservableObject.
final class SceneDelegate: NSObject, UIWindowSceneDelegate, ObservableObject {
    @Published var opened: ThreadLink?
    /// The window's scene, whose title RootView sets to the thread on screen.
    weak var windowScene: UIWindowScene?
    /// A notification tapped before any window was there to take it.
    @MainActor static var pending: ThreadLink?
    /// Each window's own, by its scene: the scene's delegate is SwiftUI's, which holds this one out of reach, so a tap
    /// for a window already open found none and its thread was never opened.
    @MainActor static let windows = NSMapTable<UIScene, SceneDelegate>.weakToWeakObjects()

    func scene(_ scene: UIScene, willConnectTo session: UISceneSession, options connectionOptions: UIScene.ConnectionOptions) {
        // The notification that launched yoke comes with its window; a reply written into one opens nothing.
        let launching = connectionOptions.notificationResponse.flatMap { r in
            r.actionIdentifier == UNNotificationDefaultActionIdentifier ? (r.notification.request.content.userInfo["url"] as? String).flatMap(ThreadLink.init) : nil
        }
        Self.windows.setObject(self, forKey: scene)
        // Told: windowScene is weak, so not published, and a window drawn before this came titles itself now.
        objectWillChange.send()
        windowScene = scene as? UIWindowScene
        if let link = launching ?? Self.pending { opened = link }
        Self.pending = nil
    }
}

/// A thread a notification is about, from its web UI address: …/hosts/{host}/threads/{thread}; and what a thread's
/// window of its own opens on.
struct ThreadLink: Codable, Hashable {
    var host: String
    var thread: String

    init(host: String, thread: String) {
        (self.host, self.thread) = (host, thread)
    }

    init?(_ url: String) {
        let parts = (URLComponents(string: url)?.path ?? url).split(separator: "/").map { String($0).removingPercentEncoding ?? String($0) }
        guard let h = parts.firstIndex(of: "hosts"), parts.count > h + 3, parts[h + 2] == "threads" else { return nil }
        (host, thread) = (parts[h + 1], parts[h + 3])
    }
}
