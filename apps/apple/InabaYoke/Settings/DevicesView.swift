import InabaAPI
import SwiftUI

/// Every device of the account that gets notifications: browsers and apps, to test or remove.
struct DevicesView: View {
    @Environment(Session.self) private var session
    @Environment(Pusher.self) private var pusher
    @Environment(\.openURL) private var openURL
    @State private var devices: [Inaba_V1_PushDevice]?
    @State private var error = ""
    @State private var removing: Inaba_V1_PushDevice?
    @State private var problem: String?
    @State private var sent: String?

    /// The id the server gave this device, as Pusher keeps it.
    private var thisDevice: String? { UserDefaults.standard.string(forKey: "pushDevice") }

    var body: some View {
        List {
            Section {
                Toggle("Get Notifications on This Device", isOn: Binding(get: { pusher.state == .on }, set: { on in
                    Task {
                        await pusher.turn(on: on)
                        await load()
                    }
                }))
                // Not where it cannot be: the server sends none, or Settings has them off for yoke.
                .disabled(pusher.state == .notOffered || pusher.state == .denied || pusher.state == .unknown)
                if pusher.state == .denied {
                    Button("Turn On in Settings") {
                        if let url = URL(string: UIApplication.openNotificationSettingsURLString) { openURL(url) }
                    }
                } else if case .failed = pusher.state {
                    Button("Try Again") { Task { await pusher.update(for: session.inaba) } }
                }
            } footer: {
                switch pusher.state {
                case .notOffered: Text("This server does not send notifications to the app. Its operator can turn them on (push.relay.enable).")
                case .denied: Text("Notifications for Inaba Yoke are off in Settings.")
                case .failed(let why): Text(verbatim: why)
                case .on: Text("Sealed on the server so only this device can read them; the relay and Apple carry them unread.")
                default: EmptyView()
                }
            }
            ForEach(devices ?? [], id: \.id) { d in
                Label {
                    VStack(alignment: .leading, spacing: 2) {
                        HStack {
                            Text(verbatim: Self.name(d))
                            if d.id == thisDevice { Text("This Device").font(.caption).foregroundStyle(.secondary) }
                        }
                        Group {
                            if d.hasLastUsedAt {
                                Text("\(Self.platform(d.platform)) · Last used \(d.lastUsedAt.date.formatted(.relative(presentation: .named)))")
                            } else {
                                Text("\(Self.platform(d.platform)) · Never used")
                            }
                        }
                        .font(.caption).foregroundStyle(.secondary)
                    }
                } icon: {
                    Image(systemName: Self.symbol(d.platform))
                }
                .accessibilityElement(children: .combine)
                .swipeActions(edge: .leading) {
                    Button("Send Test", systemImage: "paperplane") { Task { await test(d) } }.tint(.accentColor)
                }
                .swipeActions {
                    Button("Remove", systemImage: "trash", role: .destructive) { removing = d }
                }
                .contextMenu {
                    Button("Send Test", systemImage: "paperplane") { Task { await test(d) } }
                    Button("Remove", systemImage: "trash", role: .destructive) { removing = d }
                }
            }
        }
        .overlay {
            if let devices, devices.isEmpty {
                ContentUnavailableView("No Devices", systemImage: "bell.slash", description: Text("Turn on notifications in Inaba Yoke or in the web UI to get them on a device."))
            }
        }
        .loading(devices, error: error, retry: load)
        .navigationTitle("Devices")
        .refreshable { await load() }
        .task { await load() }
        .confirmationDialog(Text(verbatim: removing.map(Self.name) ?? ""), isPresented: Binding(get: { removing != nil }, set: { if !$0 { removing = nil } }), titleVisibility: .visible, presenting: removing) { d in
            Button("Remove Device", role: .destructive) { Task { await remove(d) } }
        } message: { d in
            d.id == thisDevice
                ? Text("This device gets no notifications until Inaba Yoke opens again.")
                : Text("It will get no more notifications until it is turned on there again.")
        }
        .alert("Test Sent", isPresented: Binding(get: { sent != nil }, set: { if !$0 { sent = nil } })) {
            Button("OK") {}
        } message: {
            Text("A test notification is on its way to \(sent ?? "").")
        }
        .problemAlert($problem)
    }

    static func name(_ d: Inaba_V1_PushDevice) -> String {
        d.label.isEmpty ? String(localized: "Browser") : d.label
    }

    static func platform(_ p: Inaba_V1_PushPlatform) -> String {
        switch p {
        case .apns: String(localized: "Apple")
        case .fcm: String(localized: "Android")
        default: String(localized: "Web")
        }
    }

    static func symbol(_ p: Inaba_V1_PushPlatform) -> String {
        switch p {
        case .apns: "apple.logo"
        case .fcm: "candybarphone"
        default: "globe"
        }
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        do {
            devices = try await inaba.notifications.listDevices(request: Inaba_V1_ListDevicesRequest()).value().devices
            error = ""
        } catch {
            self.error = Problem.describe(error)
        }
    }

    private func test(_ d: Inaba_V1_PushDevice) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_TestDeviceRequest()
        req.id = d.id
        do {
            _ = try await inaba.notifications.testDevice(request: req).value()
            sent = Self.name(d)
            await load()
        } catch {
            problem = Problem.describe(error)
        }
    }

    private func remove(_ d: Inaba_V1_PushDevice) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_DeleteDeviceRequest()
        req.id = d.id
        do {
            _ = try await inaba.notifications.deleteDevice(request: req).value()
            devices?.removeAll { $0.id == d.id }
            if d.id == thisDevice { Pusher.shared.removed() }
        } catch {
            problem = Problem.describe(error)
        }
    }
}
