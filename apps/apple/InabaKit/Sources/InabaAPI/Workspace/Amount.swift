import Foundation
import InabaProto

/// Amounts said as people read them.
public enum Amount {
    public static func bytes(_ n: UInt64) -> String { Int64(clamping: n).formatted(.byteCount(style: .memory)) }
    public static func share(_ used: UInt64, of total: UInt64) -> Double? { total == 0 ? nil : Double(used) / Double(total) }
    public static func uptime(_ seconds: UInt64) -> String {
        Duration.seconds(Int64(clamping: seconds)).formatted(.units(allowed: [.days, .hours, .minutes], width: .abbreviated, maximumUnitCount: 2))
    }
}

extension Inaba_V1_Host {
    /// Whether the account may do this on the host, as the server granted it.
    public func may(_ p: Inaba_V1_Permission) -> Bool { grants.contains(p) }
}
