import SwiftUI

// Liquid Glass, with a material where the system has no glass yet (before macOS and iOS 26).

extension View {
    @ViewBuilder public func glass(tint: Color? = nil, in shape: some Shape) -> some View {
        if #available(macOS 26.0, iOS 26.0, *) {
            glassEffect(tint.map { Glass.regular.tint($0.opacity(0.35)) } ?? .regular, in: shape)
        } else {
            background((tint ?? .clear).opacity(0.15), in: shape).background(.regularMaterial, in: shape)
        }
    }

    @ViewBuilder public func prominentGlassButton() -> some View {
        if #available(macOS 26.0, iOS 26.0, *) { buttonStyle(.glassProminent) } else { buttonStyle(.borderedProminent) }
    }

    @ViewBuilder public func glassButton() -> some View {
        if #available(macOS 26.0, iOS 26.0, *) { buttonStyle(.glass) } else { buttonStyle(.bordered) }
    }
}

@ViewBuilder public func glassGroup(@ViewBuilder _ content: () -> some View) -> some View {
    if #available(macOS 26.0, iOS 26.0, *) { GlassEffectContainer(spacing: 8) { content() } } else { content() }
}

/// A sheet's Done or Cancel, which only closes it: the system's close button (an xmark) from iOS 26, the title
/// before. VoiceOver still says the title.
public struct CloseButton: View {
    private let title: Text
    private let action: () -> Void

    public init(_ title: Text, action: @escaping () -> Void) {
        (self.title, self.action) = (title, action)
    }

    public var body: some View {
        if #available(macOS 26.0, iOS 26.0, *) {
            Button(role: .close, action: action) { Label { title } icon: { Image(systemName: "xmark") } }
        } else {
            Button(action: action) { title }
        }
    }
}

/// A sheet's Save or Submit: the system's confirm button (a checkmark in tinted glass) from iOS 26, the title before.
public struct ConfirmButton: View {
    private let title: Text
    private let action: () -> Void

    public init(_ title: Text, action: @escaping () -> Void) {
        (self.title, self.action) = (title, action)
    }

    public var body: some View {
        if #available(macOS 26.0, iOS 26.0, *) {
            Button(role: .confirm, action: action) { Label { title } icon: { Image(systemName: "checkmark") } }
        } else {
            Button(action: action) { title }
        }
    }
}

extension ToolbarContent {
    /// Out of the bar's shared glass, for what is not a control, such as a title of two lines.
    @ToolbarContentBuilder public func withoutSharedBackground() -> some ToolbarContent {
        if #available(macOS 26.0, iOS 26.0, *) { sharedBackgroundVisibility(.hidden) } else { self }
    }
}

/// A gap between groups of toolbar items, so each group has a glass of its own where the system has glass.
@ToolbarContentBuilder public func toolbarGap(_ placement: ToolbarItemPlacement = .automatic) -> some ToolbarContent {
    if #available(macOS 26.0, iOS 26.0, *) { ToolbarSpacer(.fixed, placement: placement) }
}
