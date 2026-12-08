import InabaActivity
import UserNotifications

/// Opens a notification the server sealed to this watch (the "s" the relay carried through APNs), as the
/// iPhone's extension does, but with CryptoKit: the watch has no libinaba. Until it is opened, or if it cannot
/// be, the stand-in "New notification" shows.
final class NotificationService: UNNotificationServiceExtension {
    private var handler: ((UNNotificationContent) -> Void)?
    private var content: UNMutableNotificationContent?

    override func didReceive(_ request: UNNotificationRequest, withContentHandler contentHandler: @escaping (UNNotificationContent) -> Void) {
        handler = contentHandler
        let content = (request.content.mutableCopy() as? UNMutableNotificationContent) ?? UNMutableNotificationContent()
        self.content = content
        if let sealed = request.content.userInfo["s"] as? String,
           let key = PushKey.load(group: "group.me.alex4386.inaba.yoke"),
           let message = try? Sealed.open(PushMessage.self, base64URL: sealed, with: key) {
            content.title = message.title
            content.body = message.body
            // One stack per thread: the tag is the thread's id, then what happened.
            if let tag = message.tag { content.threadIdentifier = String(tag.prefix { $0 != "/" }) }
            // The watch app opens the thread from it when tapped.
            if let url = message.url { content.userInfo["url"] = url }
            content.userInfo.removeValue(forKey: "s")
        }
        contentHandler(content)
    }

    // Out of time: what there is, the stand-in at worst.
    override func serviceExtensionTimeWillExpire() {
        if let handler, let content { handler(content) }
    }
}
