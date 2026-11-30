import SwiftUI

// The app's own windows draw with macOS's colours, as System Settings does: a card of rows on the
// window's background, a hairline between them.

/// A card of rows, each parted from the next by `PanelDivider`.
struct Panel<Content: View>: View {
    @ViewBuilder let content: Content

    var body: some View {
        VStack(spacing: 0) { content }
            .background(Color(nsColor: .controlBackgroundColor), in: .rect(cornerRadius: 12))
            .overlay(RoundedRectangle(cornerRadius: 12).strokeBorder(Color(nsColor: .separatorColor).opacity(0.5), lineWidth: 0.5))
    }
}

/// One row of a panel: what it is, a line on it, and its control or state on the right.
struct PanelRow<Trailing: View>: View {
    let symbol: String
    let title: String
    let subtitle: String
    var tint: Color = .secondary
    @ViewBuilder let trailing: Trailing

    var body: some View {
        HStack(spacing: 14) {
            Image(systemName: symbol)
                .font(.system(size: 15, weight: .medium))
                .foregroundStyle(tint)
                .frame(width: 22)
                .contentTransition(.symbolEffect(.replace))
            VStack(alignment: .leading, spacing: 2) {
                Text(title).font(.body.weight(.medium))
                if !subtitle.isEmpty {
                    Text(subtitle).font(.system(size: 11.5)).foregroundStyle(.secondary)
                        .fixedSize(horizontal: false, vertical: true)
                }
            }
            Spacer(minLength: 16)
            trailing
        }
        .padding(.horizontal, 16)
        .padding(.vertical, 12)
    }
}

extension PanelRow where Trailing == EmptyView {
    init(symbol: String, title: String, subtitle: String, tint: Color = .secondary) {
        self.init(symbol: symbol, title: title, subtitle: subtitle, tint: tint) { EmptyView() }
    }
}

/// The hairline between rows, from under the text, as macOS lists draw it.
struct PanelDivider: View {
    var body: some View {
        Rectangle().fill(Color(nsColor: .separatorColor).opacity(0.45)).frame(height: 0.5).padding(.leading, 52)
    }
}

/// Done, or not yet: a row's state on its right.
struct StateLabel: View {
    let on: Bool
    var onText = "Ready"
    var offText = "Skipped"

    var body: some View {
        Label(on ? onText : offText, systemImage: on ? "checkmark.circle.fill" : "minus.circle")
            .font(.callout)
            .foregroundStyle(on ? Color.green : Color.secondary)
            .labelStyle(.titleAndIcon)
    }
}

/// inaba's mark, as an app icon would draw it.
struct AppMark: View {
    var size: CGFloat = 72

    var body: some View {
        Image(systemName: "hare.fill")
            .font(.system(size: size * 0.48, weight: .semibold))
            .foregroundStyle(.white)
            .frame(width: size, height: size)
            .background(LinearGradient(colors: [Color(red: 0.98, green: 0.45, blue: 0.62), Color(red: 0.62, green: 0.36, blue: 0.95)], startPoint: .topLeading, endPoint: .bottomTrailing),
                        in: .rect(cornerRadius: size * 0.22, style: .continuous))
            .shadow(color: .black.opacity(0.12), radius: 12, y: 6)
            .accessibilityLabel("inaba")
    }
}
