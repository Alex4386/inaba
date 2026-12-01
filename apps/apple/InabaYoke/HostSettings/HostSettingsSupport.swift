import InabaAPI
import SwiftUI

/// A caller's place on a host, by the names the server sends (Host.role, HostAccess.role).
enum HostRole {
    static func label(_ role: String) -> LocalizedStringKey {
        switch role {
        case "owner": "Owner"
        case "manager": "Manager"
        case "member": "Member"
        case "everyone": "Everyone"
        default: "No Access"
        }
    }
}

extension Inaba_V1_Host {
    /// Its owner or a manager: who looks after its members and invites.
    var canShare: Bool { role == "owner" || role == "manager" }
}

/// Amounts said as people read them.
enum Amount {
    static func bytes(_ n: UInt64) -> String { Int64(clamping: n).formatted(.byteCount(style: .memory)) }
    static func share(_ used: UInt64, of total: UInt64) -> Double? { total == 0 ? nil : Double(used) / Double(total) }
    static func uptime(_ seconds: UInt64) -> String {
        Duration.seconds(Int64(clamping: seconds)).formatted(.units(allowed: [.days, .hours, .minutes], width: .abbreviated, maximumUnitCount: 2))
    }
}

/// A figure with a meter of how full it is, as a row of a grouped list.
struct MeterRow: View {
    let title: LocalizedStringKey
    let value: String
    var detail: String = ""
    var share: Double?

    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            LabeledContent(title) { Text(verbatim: value).monospacedDigit() }
            if let share { ProgressView(value: min(max(share, 0), 1)).accessibilityHidden(true) }
            if !detail.isEmpty { Text(verbatim: detail).font(.caption).foregroundStyle(.secondary) }
        }
        .accessibilityElement(children: .combine)
    }
}

/// A picture the server sends as a data: URL (a host's, an agent's), or the registry's from its address.
struct RemoteImage: View {
    let source: String
    var fallback = "cpu"

    var body: some View {
        if let data = Data(dataURL: source), let ui = UIImage(data: data) {
            Image(uiImage: ui).resizable().scaledToFill()
        } else if let url = URL(string: source), url.scheme?.hasPrefix("http") == true {
            AsyncImage(url: url) { $0.resizable().scaledToFit() } placeholder: { Image(systemName: fallback).foregroundStyle(.secondary) }
        } else {
            Image(systemName: fallback).foregroundStyle(.secondary)
        }
    }
}

/// A picked picture, made a square PNG of side points, as data: URL the server keeps (at most 256 KiB).
enum Picture {
    static func dataURL(_ data: Data, side: CGFloat = 128) -> String? {
        guard let image = UIImage(data: data) else { return nil }
        let scale = max(side / image.size.width, side / image.size.height)
        let size = CGSize(width: image.size.width * scale, height: image.size.height * scale)
        let format = UIGraphicsImageRendererFormat()
        format.scale = 1
        let png = UIGraphicsImageRenderer(size: CGSize(width: side, height: side), format: format).pngData { _ in
            image.draw(in: CGRect(x: (side - size.width) / 2, y: (side - size.height) / 2, width: size.width, height: size.height))
        }
        return "data:image/png;base64," + png.base64EncodedString()
    }
}
