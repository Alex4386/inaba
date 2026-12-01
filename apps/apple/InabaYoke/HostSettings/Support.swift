import InabaAPI
import SwiftUI

/// A page shown on its own, as a sheet or from a link: in a stack of its own, with a close button.
struct SheetStack<Content: View>: View {
    @ViewBuilder let content: Content
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            content.toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    if #available(iOS 26.0, *) {
                        Button(role: .close) { dismiss() }
                    } else {
                        Button("Done") { dismiss() }
                    }
                }
            }
        }
    }
}

extension View {
    /// An action that failed, told in an alert; clearing the text closes it.
    func problemAlert(_ problem: Binding<String?>) -> some View {
        alert("Something Went Wrong", isPresented: Binding(get: { problem.wrappedValue != nil }, set: { if !$0 { problem.wrappedValue = nil } })) {
            Button("OK", role: .cancel) {}
        } message: {
            Text(verbatim: problem.wrappedValue ?? "")
        }
    }

    /// What a list shows in place of its rows: a spinner while it loads, why it could not, or that it is empty.
    func loading<T>(_ value: T?, error: String, retry: @escaping () async -> Void) -> some View {
        overlay {
            if value == nil, !error.isEmpty {
                ContentUnavailableView {
                    Label("Couldn't Load", systemImage: "exclamationmark.triangle")
                } description: {
                    Text(verbatim: error)
                } actions: {
                    Button("Try Again") { Task { await retry() } }
                }
            } else if value == nil {
                ProgressView()
            }
        }
    }
}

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
    func allows(_ p: Inaba_V1_Permission) -> Bool { grants.contains(p) }
}

extension Inaba_V1_User {
    func may(_ p: Inaba_V1_Permission) -> Bool { admin || permissions.contains(p) }
    var shownName: String { displayName.isEmpty ? name : displayName }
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
        if source.hasPrefix("data:"), let data = Self.data(source), let ui = UIImage(data: data) {
            Image(uiImage: ui).resizable().scaledToFill()
        } else if let url = URL(string: source), url.scheme?.hasPrefix("http") == true {
            AsyncImage(url: url) { $0.resizable().scaledToFit() } placeholder: { Image(systemName: fallback).foregroundStyle(.secondary) }
        } else {
            Image(systemName: fallback).foregroundStyle(.secondary)
        }
    }

    static func data(_ url: String) -> Data? {
        guard let comma = url.firstIndex(of: ","), url[..<comma].hasSuffix(";base64") else { return nil }
        return Data(base64Encoded: String(url[url.index(after: comma)...]))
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

/// Someone's picture, fetched signed in as the server serves it to those signed in; their initial until it comes.
struct Avatar: View {
    @Environment(Session.self) private var session
    let url: String
    let name: String
    var size: CGFloat = 30
    @State private var image: UIImage?
    @ScaledMetric(relativeTo: .body) private var scale = 1.0

    var body: some View {
        Group {
            if let image {
                Image(uiImage: image).resizable().scaledToFill()
            } else {
                Text(verbatim: String(name.prefix(1)).uppercased())
                    .font(.system(size: size * scale * 0.45, weight: .semibold))
                    .foregroundStyle(.white)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(Color.accentColor.gradient)
            }
        }
        .frame(width: size * scale, height: size * scale)
        .clipShape(.circle)
        .accessibilityHidden(true)
        .task(id: url) { await load() }
    }

    private func load() async {
        // The server gives a path under its own address, such as /v1/avatars/{id}?v=….
        guard !url.isEmpty, let inaba = session.inaba, let full = URL(string: inaba.server.absoluteString + url) else { return }
        var req = URLRequest(url: full)
        if let token = inaba.token { req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization") }
        if let (data, _) = try? await URLSession.shared.data(for: req) { image = UIImage(data: data) }
    }
}
