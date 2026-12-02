import InabaAPI
import SwiftUI

/// The account's other ways to hear about threads beside its devices: webhook, ntfy, Discord, Slack, Telegram.
struct ChannelsView: View {
    @Environment(Session.self) private var session
    @State private var channels: [Inaba_V1_NotificationChannel]?
    @State private var error = ""
    @State private var editing: ChannelForm.Mode?
    @State private var removing: Inaba_V1_NotificationChannel?
    @State private var busy: String?
    @State private var problem: String?
    @State private var tested: (name: String, delivery: Inaba_V1_ChannelDelivery)?

    var body: some View {
        List {
            Section {
                ForEach(channels ?? [], id: \.id) { c in
                    row(c)
                        .swipeActions {
                            Button("Delete", systemImage: "trash", role: .destructive) { removing = c }
                            Button("Send Test", systemImage: "paperplane") { Task { await test(c) } }.tint(.accentColor)
                        }
                        .contextMenu {
                            Button("Send Test", systemImage: "paperplane") { Task { await test(c) } }
                            Button("Edit", systemImage: "pencil") { editing = .edit(c) }
                            Divider()
                            Button("Delete", systemImage: "trash", role: .destructive) { removing = c }
                        }
                }
            } footer: {
                if channels?.isEmpty == false { Text("They hear the same events by the same rules as your devices: not while you have the thread on screen, nor finished turns of what you muted.") }
            }
        }
        .overlay {
            if let channels, channels.isEmpty {
                ContentUnavailableView {
                    Label("No Channels", systemImage: "bell.badge")
                } description: {
                    Text("Also hear about threads by webhook, ntfy, Discord, Slack or Telegram, by the same rules as push.")
                } actions: {
                    Button("Add Channel") { editing = .create }
                }
            }
        }
        .loading(channels, error: error, retry: load)
        .navigationTitle("Channels")
        .toolbar {
            ToolbarItem(placement: .primaryAction) {
                Button("Add Channel", systemImage: "plus") { editing = .create }
            }
        }
        .sheet(item: $editing, onDismiss: { Task { await load() } }) { ChannelForm(mode: $0) }
        .refreshable { await load() }
        .task { await load() }
        .confirmationDialog(Text(verbatim: removing.map(ChannelKind.name) ?? ""), isPresented: Binding(get: { removing != nil }, set: { if !$0 { removing = nil } }), titleVisibility: .visible, presenting: removing) { c in
            Button("Delete Channel", role: .destructive) { Task { await remove(c) } }
        } message: { _ in
            Text("It will be sent nothing more.")
        }
        .alert(tested?.delivery.error.isEmpty == false ? "Not Delivered" : "Delivered", isPresented: Binding(get: { tested != nil }, set: { if !$0 { tested = nil } })) {
            Button("OK") {}
        } message: {
            if let t = tested {
                t.delivery.error.isEmpty ? Text("\(t.name) answered with status \(t.delivery.status).") : Text(verbatim: t.delivery.error)
            }
        }
        .problemAlert($problem)
    }

    private func row(_ c: Inaba_V1_NotificationChannel) -> some View {
        Toggle(isOn: Binding(get: { c.enabled }, set: { on in Task { await toggle(c, on) } })) {
            Label {
                VStack(alignment: .leading, spacing: 2) {
                    Text(verbatim: ChannelKind.name(c))
                    Text(verbatim: events(c)).font(.caption).foregroundStyle(.secondary)
                    if c.automationsOnly { Text("Only threads automations started").font(.caption).foregroundStyle(.secondary) }
                    delivery(c).font(.caption)
                }
            } icon: {
                Image(systemName: ChannelKind(c).symbol)
            }
        }
        .disabled(busy == c.id)
    }

    private func events(_ c: Inaba_V1_NotificationChannel) -> String {
        c.events.isEmpty ? String(localized: "All events") : c.events.map(ChannelKind.event).formatted(.list(type: .and))
    }

    @ViewBuilder private func delivery(_ c: Inaba_V1_NotificationChannel) -> some View {
        if busy == c.id {
            ProgressView().controlSize(.small)
        } else if c.hasLastDelivery {
            let d = c.lastDelivery
            let when = d.time.date.formatted(.relative(presentation: .named))
            if d.error.isEmpty {
                Text("Delivered (\(d.status)) \(when)").foregroundStyle(.secondary)
            } else {
                Text("Failed \(when): \(d.error)").foregroundStyle(.red)
            }
        } else {
            Text("Nothing sent yet").foregroundStyle(.secondary)
        }
    }

    private func load() async {
        guard let inaba = session.inaba else { return }
        do {
            channels = try await inaba.notifications.listChannels(request: Inaba_V1_ListChannelsRequest()).value().channels
            error = ""
        } catch {
            self.error = Problem.describe(error)
        }
    }

    private func toggle(_ c: Inaba_V1_NotificationChannel, _ on: Bool) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_NotificationChannel()
        (req.id, req.label, req.events, req.automationsOnly, req.enabled) = (c.id, c.label, c.events, c.automationsOnly, on)
        let i = channels?.firstIndex { $0.id == c.id }
        if let i { channels?[i].enabled = on }  // the switch stays where it was put while the server answers
        busy = c.id
        defer { busy = nil }
        do {
            _ = try await inaba.notifications.updateChannel(request: req).value()
            await load()
        } catch {
            if let i, channels?.indices.contains(i) == true { channels?[i].enabled = c.enabled }
            problem = Problem.describe(error)
        }
    }

    private func test(_ c: Inaba_V1_NotificationChannel) async {
        guard let inaba = session.inaba, busy == nil else { return }
        var req = Inaba_V1_TestChannelRequest()
        req.id = c.id
        busy = c.id
        defer { busy = nil }
        do {
            tested = (ChannelKind.name(c), try await inaba.notifications.testChannel(request: req).value())
            await load()
        } catch {
            problem = Problem.describe(error)
        }
    }

    private func remove(_ c: Inaba_V1_NotificationChannel) async {
        guard let inaba = session.inaba else { return }
        var req = Inaba_V1_DeleteChannelRequest()
        req.id = c.id
        do {
            _ = try await inaba.notifications.deleteChannel(request: req).value()
            channels?.removeAll { $0.id == c.id }
        } catch {
            problem = Problem.describe(error)
        }
    }
}

/// A channel's kind: its symbol, help, and the fields where it delivers, named as in its config message.
enum ChannelKind: String, CaseIterable, Identifiable {
    case webhook, ntfy, discord, slack, telegram
    var id: String { rawValue }

    struct Field {
        let key: String
        let label: LocalizedStringKey
        var secure = false
        var optional = false
        var placeholder = ""
        var url = false
    }

    init(_ c: Inaba_V1_NotificationChannel) {
        switch c.config {
        case .webhook: self = .webhook
        case .ntfy: self = .ntfy
        case .discord: self = .discord
        case .slack: self = .slack
        case .telegram: self = .telegram
        case nil: self = ChannelKind(rawValue: c.kind) ?? .webhook
        }
    }

    var title: String {
        switch self {
        case .webhook: String(localized: "Webhook")
        case .ntfy: "ntfy"
        case .discord: "Discord"
        case .slack: "Slack"
        case .telegram: "Telegram"
        }
    }

    var symbol: String {
        switch self {
        case .webhook: "point.3.connected.trianglepath.dotted"
        case .ntfy: "bell.and.waves.left.and.right"
        case .discord: "bubble.left.and.bubble.right"
        case .slack: "number"
        case .telegram: "paperplane"
        }
    }

    var help: LocalizedStringKey {
        switch self {
        case .webhook: "A POST of JSON to any address, signed in X-Inaba-Signature-256 with a secret shown once."
        case .ntfy: "A message to an ntfy topic, on ntfy.sh or your own server."
        case .discord: "A message to a Discord channel, through a webhook from its integration settings."
        case .slack: "A message to a Slack channel, through an incoming webhook."
        case .telegram: "A message from your bot, made with @BotFather, to a chat it is in."
        }
    }

    var fields: [Field] {
        switch self {
        case .webhook: [Field(key: "url", label: "Address", placeholder: "https://", url: true)]
        case .ntfy: [Field(key: "serverUrl", label: "Server", placeholder: "https://ntfy.sh", url: true), Field(key: "topic", label: "Topic"),
                     Field(key: "accessToken", label: "Access Token (Optional)", secure: true, optional: true)]
        case .discord: [Field(key: "webhookUrl", label: "Webhook Address", secure: true, placeholder: "https://discord.com/api/webhooks/…")]
        case .slack: [Field(key: "webhookUrl", label: "Webhook Address", secure: true, placeholder: "https://hooks.slack.com/…")]
        case .telegram: [Field(key: "botToken", label: "Bot Token", secure: true), Field(key: "chatId", label: "Chat ID")]
        }
    }

    /// Where it delivers, from the fields as typed.
    func config(_ v: [String: String]) -> Inaba_V1_NotificationChannel.OneOf_Config {
        func f(_ k: String) -> String { (v[k] ?? "").trimmingCharacters(in: .whitespacesAndNewlines) }
        switch self {
        case .webhook:
            var c = Inaba_V1_WebhookChannel()
            c.url = f("url")
            return .webhook(c)
        case .ntfy:
            var c = Inaba_V1_NtfyChannel()
            (c.serverURL, c.topic, c.accessToken) = (f("serverUrl"), f("topic"), f("accessToken"))
            return .ntfy(c)
        case .discord:
            var c = Inaba_V1_DiscordChannel()
            c.webhookURL = f("webhookUrl")
            return .discord(c)
        case .slack:
            var c = Inaba_V1_SlackChannel()
            c.webhookURL = f("webhookUrl")
            return .slack(c)
        case .telegram:
            var c = Inaba_V1_TelegramChannel()
            (c.botToken, c.chatID) = (f("botToken"), f("chatId"))
            return .telegram(c)
        }
    }

    static func name(_ c: Inaba_V1_NotificationChannel) -> String { c.label.isEmpty ? ChannelKind(c).title : c.label }

    /// An event's name as people read it, by the server's name for it (ChannelEvents.all); one newer than this
    /// build shows as the server names it.
    static func event(_ e: String) -> String {
        switch e {
        case "turn.ended": String(localized: "A turn finished")
        case "turn.failed": String(localized: "A turn failed")
        case "input.needed": String(localized: "The agent waits for an answer")
        case "agent.notified": String(localized: "The agent sends a notification")
        default: e
        }
    }
}
