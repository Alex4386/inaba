import SwiftUI

/// What sizes tuned beside iOS text are multiplied by: the Mac idiom draws body text at 13 pt to iOS's 17, which
/// @ScaledMetric does not know, so icons sized for iOS stand too large beside Mac text.
public let idiomScale: CGFloat = ProcessInfo.processInfo.isMacCatalystApp ? 13.0 / 17.0 : 1

/// A round symbol filled with its colour when on, as Control Center draws its modules.
public struct Badge: View {
    let image: Image
    let on: Bool
    var tint: Color
    var size: CGFloat
    /// Grows with the reader's text size, as the label beside it does.
    @ScaledMetric(relativeTo: .body) private var metric = 1.0
    private var scale: CGFloat { metric * idiomScale }

    public init(image: Image, on: Bool, tint: Color = .accentColor, size: CGFloat = 30) {
        (self.image, self.on, self.tint, self.size) = (image, on, tint, size)
    }

    public init(symbol: String, on: Bool, tint: Color = .accentColor, size: CGFloat = 30) {
        self.init(image: Image(systemName: symbol), on: on, tint: tint, size: size)
    }

    public var body: some View {
        image
            .font(.system(size: size * scale * 0.45, weight: .semibold))
            .foregroundStyle(on ? .white : .secondary)
            .frame(width: size * scale, height: size * scale)
            .background(on ? AnyShapeStyle(tint.gradient) : AnyShapeStyle(.quaternary), in: .circle)
            .contentTransition(.symbolEffect(.replace))
    }
}

/// Done, or not yet: a row's state on its right.
public struct StateLabel: View {
    let on: Bool
    var onText: String
    var offText: String

    public init(on: Bool, onText: String = "Ready", offText: String = "Skipped") {
        (self.on, self.onText, self.offText) = (on, onText, offText)
    }

    public var body: some View {
        Label(on ? onText : offText, systemImage: on ? "checkmark.circle.fill" : "minus.circle")
            .font(.callout)
            .foregroundStyle(on ? Color.green : Color.secondary)
            .labelStyle(.titleAndIcon)
    }
}

/// Online or not: a dot and what it says, as a list row's trailing state.
public struct StatusDot: View {
    let on: Bool
    let text: String
    var tint: Color

    public init(on: Bool, text: String, tint: Color? = nil) {
        (self.on, self.text, self.tint) = (on, text, tint ?? (on ? .green : .gray))
    }

    public var body: some View {
        HStack(spacing: 8) {
            Circle().fill(tint).frame(width: 9, height: 9)
            Text(text)
        }
        .accessibilityElement(children: .combine)
    }
}
