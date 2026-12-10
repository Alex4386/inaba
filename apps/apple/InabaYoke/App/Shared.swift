import InabaAPI
import InabaUI
import SwiftUI
import UIKit

// Views and rules every area of yoke shares, kept here so each exists once.

/// A page shown on its own, as a sheet or from a link: in a stack of its own, with a close button.
struct SheetStack<Content: View>: View {
    @ViewBuilder let content: Content
    @Environment(\.dismiss) private var dismiss

    var body: some View {
        NavigationStack {
            content.toolbar {
                ToolbarItem(placement: .close) { CloseButton { dismiss() } }
            }
            .macInlineTitle()
        }
    }
}

extension View {
    /// The title in the bar on the Mac, whose windows have no large titles; iPhone and iPad keep theirs. Pages
    /// pushed after it follow it.
    func macInlineTitle() -> some View {
        #if targetEnvironment(macCatalyst)
        navigationBarTitleDisplayMode(.inline)
        #else
        self
        #endif
    }
}

extension ToolbarItemPlacement {
    /// Where a sheet's close button goes: top left on iPhone and iPad, as iOS puts the xmark; on the Mac, where it
    /// is Done, at the right with the sheet's other way out.
    static var close: ToolbarItemPlacement {
        ProcessInfo.processInfo.isMacCatalystApp ? .confirmationAction : .cancellationAction
    }
}

/// Closes a sheet: iOS 26's close button, an xmark in the bar's glass; Done before it, and on the Mac, whose sheets
/// say it in words.
struct CloseButton: View {
    let action: () -> Void

    var body: some View {
        if #available(iOS 26, *), !ProcessInfo.processInfo.isMacCatalystApp {
            Button(role: .close, action: action)
        } else {
            Button("Done", action: action)
        }
    }
}

/// A More menu's symbol: from iOS 26 the bar's glass is its circle, so the symbol is the bare ellipsis, as Apple's apps have it.
var moreSymbol: String {
    if #available(iOS 26, macCatalyst 26, *) { "ellipsis" } else { "ellipsis.circle" }
}

/// A bar's symbol: bare from iOS 26, where the bar's glass is its circle; in a circle of its own (filled, for an
/// option that is on) before it.
func barSymbol(_ name: String, filled: Bool = false) -> String {
    if #available(iOS 26, macCatalyst 26, *) { name } else { name + (filled ? ".circle.fill" : ".circle") }
}

extension View {
    /// A bar over the content's edge: iOS 26's, which the scroll edge effect runs under; an inset before it.
    @ViewBuilder func edgeBar(_ edge: VerticalEdge, spacing: CGFloat? = nil, @ViewBuilder _ content: () -> some View) -> some View {
        if #available(iOS 26, macCatalyst 26, *) {
            safeAreaBar(edge: edge, spacing: spacing, content: content)
        } else {
            safeAreaInset(edge: edge, spacing: spacing, content: content)
        }
    }

    /// A sheet's confirming button in its bar: tinted glass from iOS 26, as Mail's send; the bar's own style before it.
    @ViewBuilder func prominentInBar() -> some View {
        if #available(iOS 26, macCatalyst 26, *) { buttonStyle(.glassProminent) } else { self }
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

extension Inaba_V1_User {
    func may(_ p: Inaba_V1_Permission) -> Bool { admin || permissions.contains(p) }
}

/// Someone's picture, fetched signed in as the server serves it to those signed in; their initial on a colour of
/// their own (from their id, as the web UI picks it) until it comes.
struct Avatar: View {
    @Environment(Session.self) private var session
    let id: String
    let url: String
    let name: String
    var size: CGFloat = 30
    @State private var image: UIImage?
    @ScaledMetric(relativeTo: .body) private var metric = 1.0
    private var scale: CGFloat { metric * idiomScale }

    var body: some View {
        Group {
            if let image {
                Image(uiImage: image).resizable().scaledToFill()
            } else {
                Text(verbatim: String(name.prefix(1)).uppercased())
                    .font(.system(size: size * scale * 0.45, weight: .semibold))
                    .foregroundStyle(.white)
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .background(Color.stable(id))
            }
        }
        .frame(width: size * scale, height: size * scale)
        .clipShape(.circle)
        .accessibilityHidden(true)
        .task(id: url) { await load() }
    }

    private func load() async {
        // The server gives a path under its own address, such as /v1/avatars/{id}?v=….
        guard !url.isEmpty, let inaba = session.inaba, let full = URL(string: inaba.server.absoluteString + url) else {
            image = nil  // a removed picture goes, not only a changed one
            return
        }
        var req = URLRequest(url: full)
        if let token = inaba.token { req.setValue("Bearer \(token)", forHTTPHeaderField: "Authorization") }
        if let (data, _) = try? await URLSession.shared.data(for: req) { image = UIImage(data: data) }
    }
}

extension Avatar {
    /// A person's picture, or their initial.
    init(user: Inaba_V1_User, size: CGFloat = 40) {
        self.init(id: user.id, url: user.avatarURL, name: user.shownName, size: size)
    }
}

extension Color {
    /// A colour made from an id, the same on every launch and as the web UI picks it.
    static func stable(_ id: String) -> Color {
        let hue = id.unicodeScalars.reduce(0) { ($0 * 31 + Int($1.value)) % 360 }
        return Color(hue: Double(hue) / 360, saturation: 0.55, brightness: 0.65)
    }
}

/// One line of text that scrolls, as a marquee, when it is wider than its room: the open thread's long title (in its
/// navigation bar, and its row in a list beside it), where other rows and the Live Activity cut it. It pauses at its start each time round; with Reduce Motion on, or
/// when it fits, it is cut at its end instead. VoiceOver reads it whole.
struct MarqueeText: View {
    let text: String
    var font: Font = .headline

    @Environment(\.accessibilityReduceMotion) private var reduceMotion
    /// Its width on one line uncut, and the room it has.
    @State private var full: CGFloat = 0
    @State private var room: CGFloat = 0
    /// When it last began from its start: when it came, or changed.
    @State private var start = Date()

    /// Points a second it moves, the gap between its two copies, and how long it rests at its start.
    private static let speed = 30.0, gap: CGFloat = 40, rest = 1.5

    var body: some View {
        Text(verbatim: text).font(font).lineLimit(1).truncationMode(.tail)
            .background(alignment: .leading) {
                Text(verbatim: text).font(font).lineLimit(1).fixedSize().hidden()
                    .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { full = $0 }
            }
            .onGeometryChange(for: CGFloat.self) { $0.size.width } action: { room = $0 }
            .opacity(moving ? 0 : 1)
            .overlay(alignment: .leading) {
                if moving {
                    TimelineView(.animation) { context in
                        let x = offset(at: context.date)
                        HStack(spacing: Self.gap) {
                            Text(verbatim: text)
                            Text(verbatim: text)
                        }
                        .font(font).lineLimit(1).fixedSize()
                        .offset(x: -x)
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .clipped()
                        .mask {
                            // Its leading edge fades only while it moves: at rest its first letter is drawn whole.
                            HStack(spacing: 0) {
                                LinearGradient(colors: [.clear, .black], startPoint: .leading, endPoint: .trailing).frame(width: x > 0 ? 8 : 0)
                                Rectangle()
                                LinearGradient(colors: [.black, .clear], startPoint: .leading, endPoint: .trailing).frame(width: 8)
                            }
                        }
                    }
                }
            }
            .onChange(of: text) { start = Date() }
            .accessibilityElement(children: .ignore)
            .accessibilityLabel(Text(verbatim: text))
    }

    private var moving: Bool { !reduceMotion && room > 0 && full > room + 1 }

    /// How far it has moved at date: at rest, then the width of one copy and the gap, round again.
    private func offset(at date: Date) -> CGFloat {
        let lap = Double(full + Self.gap) / Self.speed
        let t = max(0, date.timeIntervalSince(start)).truncatingRemainder(dividingBy: Self.rest + lap)
        return t < Self.rest ? 0 : CGFloat((t - Self.rest) * Self.speed)
    }
}
