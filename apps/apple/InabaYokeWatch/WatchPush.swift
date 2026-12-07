import InabaAPI
import InabaPush
import SwiftUI
import UserNotifications
import WatchKit

/// This watch's own notifications, as Pusher is the iPhone's: off until turned on in Settings, then registered at each
/// launch, as relay handles expire. Its APNs token goes through the relay (YokePushRelay) as "apns-watch", and the
/// server is given the handle and this watch's own key, which its notification extension opens with.
///
/// While the iPhone is connected, its notification shows on the watch already: a watch that is quiet then registers
/// so that its notifications carry the alert's id, as the iPhone's do, and watchOS shows the two as one (the relay's
/// device.Apart); one that is not rings with its own.
@MainActor @Observable
final class WatchPusher {
    static let shared = WatchPusher()
    /// The Keychain group the watch app and its notification extension share the key in.
    static let group = "group.me.alex4386.inaba.yoke.watch"

    enum State: Equatable { case off, working, on, notOffered, denied, failed(String) }
    private(set) var state = State.off

    /// Enable Watch Notifications.
    private(set) var enabled = UserDefaults.standard.bool(forKey: "watchPush")
    /// Quiet while the iPhone is connected; on unless turned off.
    private(set) var quietNearPhone = UserDefaults.standard.object(forKey: "watchPushQuiet") as? Bool ?? true

    /// The server's id for this watch, to take it off when turned off.
    private var deviceID: String? {
        get { UserDefaults.standard.string(forKey: "watchPushDevice") }
        set { UserDefaults.standard.set(newValue, forKey: "watchPushDevice") }
    }

    private var relay: PushRelay? {
        (Bundle.main.object(forInfoDictionaryKey: "YokePushRelay") as? String).flatMap(URL.init(string:)).map(PushRelay.init)
    }

    private var inaba: Inaba?
    private var serverKey = ""

    /// At launch and sign-in: registers again if turned on; never asks for permission.
    func update(for inaba: Inaba?) async {
        self.inaba = inaba
        guard enabled, inaba != nil else {
            state = .off
            return
        }
        await register(asking: false)
    }

    /// Settings' switch: on asks for permission if it has not been asked and registers; off takes this watch off the server.
    func turn(on: Bool) async {
        enabled = on
        UserDefaults.standard.set(on, forKey: "watchPush")
        if on {
            await register(asking: true)
        } else {
            await leaveServer()
            state = .off
        }
    }

    /// Settings' second switch: the relay keeps it in the handle, so the watch registers again with it.
    func quiet(_ on: Bool) async {
        quietNearPhone = on
        UserDefaults.standard.set(on, forKey: "watchPushQuiet")
        if enabled { await register(asking: false) }
    }

    private func register(asking: Bool) async {
        guard let inaba else { return }
        guard relay != nil else {
            state = .notOffered
            return
        }
        state = .working
        do {
            let config = try await inaba.notifications.getPushConfig(request: Inaba_V1_GetPushConfigRequest()).value()
            guard config.relayEnabled, !config.relayKey.isEmpty else {
                state = .notOffered
                return
            }
            serverKey = config.relayKey
        } catch {
            state = .failed(error.localizedDescription)
            return
        }
        let center = UNUserNotificationCenter.current()
        switch await center.notificationSettings().authorizationStatus {
        case .denied:
            state = .denied
            return
        case .notDetermined:
            guard asking, (try? await center.requestAuthorization(options: [.alert, .sound])) == true else {
                state = asking ? .denied : .off
                return
            }
        default:
            break
        }
        WKApplication.shared().registerForRemoteNotifications()
    }

    /// The token APNs gave this launch: through the relay to a handle, and to the server.
    func registered(token: Data) async {
        guard enabled, let inaba, let relay, !serverKey.isEmpty else { return }
        guard let key = PushKey.loadOrMake(group: Self.group) else {
            state = .failed(String(localized: "The notification key could not be saved on this watch."))
            return
        }
        do {
            #if DEBUG
            let sandbox = true  // Xcode's builds push through APNs' sandbox; TestFlight and the App Store's don't.
            #else
            let sandbox = false
            #endif
            let handle = try await relay.register(token: token, sandbox: sandbox, serverKey: serverKey, platform: "apns-watch", apart: !quietNearPhone)
            var req = Inaba_V1_RegisterDeviceRequest()
            (req.platform, req.endpoint, req.publicKey, req.relayURL, req.label) =
                (.apns, handle.handle, key.publicKey.rawRepresentation.base64URLEncoded, relay.url.absoluteString, WKInterfaceDevice.current().name)
            deviceID = try await inaba.notifications.registerDevice(request: req).value().id
            state = .on
        } catch {
            state = .failed(error.localizedDescription)
        }
    }

    func failed(_ error: Error) {
        state = .failed(error.localizedDescription)
    }

    /// The server forgets this watch, and APNs stops sending to it.
    private func leaveServer() async {
        if let inaba, let id = deviceID {
            _ = await inaba.notifications.deleteDevice(request: .with { $0.id = id })
        }
        deviceID = nil
        WKApplication.shared().unregisterForRemoteNotifications()
    }
}

/// The watch's settings: its own notifications.
struct WatchSettingsView: View {
    @State private var pusher = WatchPusher.shared

    var body: some View {
        List {
            Section {
                Toggle("Enable Watch Notifications", isOn: Binding(get: { pusher.enabled }, set: { on in Task { await pusher.turn(on: on) } }))
                if pusher.enabled {
                    Toggle("Quiet While iPhone Is Connected", isOn: Binding(get: { pusher.quietNearPhone }, set: { on in Task { await pusher.quiet(on) } }))
                }
            } footer: {
                status
            }
        }
        .navigationTitle("Settings")
    }

    @ViewBuilder private var status: some View {
        switch pusher.state {
        case .off: Text("This watch gets notifications on its own, even away from your iPhone.")
        case .working: ProgressView()
        case .on:
            if pusher.quietNearPhone {
                Text("On. While your iPhone is connected, its notification shows here instead, and this watch's own doesn't ring as well.")
            } else {
                Text("On. This watch rings with its own notifications, even while your iPhone is connected.")
            }
        case .notOffered: Text("This server does not send notifications to the app. Its operator can turn them on (push.relay.enable).")
        case .denied: Text("Notifications are turned off for Inaba Yoke in the Watch app on your iPhone.")
        case .failed(let why): Text(verbatim: why)
        }
    }
}
