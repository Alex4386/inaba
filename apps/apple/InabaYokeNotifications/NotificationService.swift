import InabaPush
import UserNotifications

/// Opens a notification the server sealed to this device (the "s" the relay carried through APNs) and
/// shows what it says. Until it is opened, or if it cannot be, the stand-in "New notification" shows.
final class NotificationService: UNNotificationServiceExtension {
    private var handler: ((UNNotificationContent) -> Void)?
    private var content: UNMutableNotificationContent?

    override func didReceive(_ request: UNNotificationRequest, withContentHandler contentHandler: @escaping (UNNotificationContent) -> Void) {
        handler = contentHandler
        let content = (request.content.mutableCopy() as? UNMutableNotificationContent) ?? UNMutableNotificationContent()
        self.content = content
        if let sealed = request.content.userInfo["s"] as? String,
           let key = PushKey.load(group: "group.me.alex4386.inaba.yoke"),
           let message = try? SealedPush.open(base64URL: sealed, with: key) {
            content.title = message.title
            content.body = message.body
            // One stack per thread: the tag is the thread's id, then what happened.
            if let tag = message.tag {
                // Kept for a withdrawal to find it by: the request's identifier is the tag only when it is short enough.
                content.userInfo["tag"] = tag
                content.threadIdentifier = String(tag.prefix { $0 != "/" })
                if let picture = Self.picture(event: String(tag.drop { $0 != "/" }.dropFirst())) { content.attachments = [picture] }
            }
            if let url = message.url {
                content.userInfo["url"] = url
                content.categoryIdentifier = PushMessage.threadCategory
            }
            if let at = message.at { content.userInfo["at"] = at }
            content.userInfo.removeValue(forKey: "s")
        }
        contentHandler(content)
    }

    /// The picture of what happened (finished, failed, a question, the agent's word), from this extension's own
    /// files (scripts/notification-icons), never the payload. A copy: the system moves an attachment's file away.
    static func picture(event: String) -> UNNotificationAttachment? {
        guard let file = Bundle.main.url(forResource: "event-\(event)", withExtension: "png") else { return nil }
        let copy = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString + ".png")
        guard (try? FileManager.default.copyItem(at: file, to: copy)) != nil else { return nil }
        return try? UNNotificationAttachment(identifier: event, url: copy)
    }

    // Out of time: what there is, the stand-in at worst.
    override func serviceExtensionTimeWillExpire() {
        if let handler, let content { handler(content) }
    }
}
