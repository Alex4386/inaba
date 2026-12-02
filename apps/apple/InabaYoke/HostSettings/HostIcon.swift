import InabaAPI
import InabaUI
import SwiftUI

/// A host at a glance: its picture, the icon it was given, or a mark for the system it last connected from.
struct HostIcon: View {
    let host: Inaba_V1_Host
    var size: CGFloat = 28

    /// The icons a host can be given, by the name the server keeps, as SF Symbols.
    static let icons: [(name: String, symbol: String, label: LocalizedStringKey)] = [
        ("server", "server.rack", "Server"),
        ("laptop", "laptopcomputer", "Laptop"),
        ("desktop", "desktopcomputer", "Desktop"),
        ("cloud", "cloud", "Cloud"),
        ("board", "cpu", "Board"),
        ("storage", "externaldrive", "Storage"),
    ]

    static func systemSymbol(os: String) -> String {
        switch os {
        case "darwin": "apple.logo"
        case "windows": "pc"
        case "": "desktopcomputer"
        default: "server.rack"
        }
    }

    static func symbol(_ host: Inaba_V1_Host) -> String {
        icons.first { $0.name == host.icon }?.symbol ?? systemSymbol(os: host.os)
    }

    @ScaledMetric(relativeTo: .body) private var metric = 1.0
    private var scale: CGFloat { metric * idiomScale }

    var body: some View {
        if !host.image.isEmpty {
            RemoteImage(source: host.image, fallback: Self.symbol(host))
                .frame(width: size * scale, height: size * scale)
                .clipShape(.circle)
                .overlay(alignment: .bottomTrailing) {
                    Circle().fill(host.online ? Color.green : Color.gray).frame(width: 8, height: 8)
                        .overlay(Circle().stroke(.background, lineWidth: 1.5))
                }
                .accessibilityHidden(true)
        } else {
            Badge(symbol: Self.symbol(host), on: host.online, size: size).accessibilityHidden(true)
        }
    }
}
