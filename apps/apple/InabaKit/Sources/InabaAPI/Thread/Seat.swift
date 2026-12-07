import InabaProto

/// A thread's driver seat as presence says it: Inaba Yoke's HostWorkspace.Seat, for one thread, for the watch and
/// for a reply written into a notification.
public struct Seat: Equatable, Sendable {
    public let mine: Bool
    public let taken: Bool
    public let byAnotherUser: Bool
    public let driver: String

    public init(_ r: Inaba_V1_HeartbeatResponse, client: String, thread: String, me: String?) {
        let people = r.present.filter { $0.userID != me }
        // Another user's, unless the driver is one of this account's own clients, as heldByOther in the web's presence.tsx.
        byAnotherUser = !r.driver.isEmpty && r.driver != client
            && (!r.clients.contains(r.driver) || people.contains { $0.threadID == thread && $0.clients.contains(r.driver) })
        (mine, taken, driver) = (r.driver == client, !r.driver.isEmpty, r.driver)
    }

    /// A free seat or one's own is anyone's, another user's only for those the server says take seats.
    public func mayTake(takesSeats: Bool) -> Bool { !byAnotherUser || takesSeats }
}
