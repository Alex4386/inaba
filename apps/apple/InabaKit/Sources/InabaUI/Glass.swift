import SwiftUI

// Liquid Glass, with a material where the system has no glass yet (before macOS and iOS 26).

extension View {
    @ViewBuilder public func glass(tint: Color? = nil, in shape: some Shape) -> some View {
        if #available(macOS 26.0, iOS 26.0, *) {
            glassEffect(tint.map { Glass.regular.tint($0.opacity(0.35)) } ?? .regular, in: shape)
        } else {
            material(tint: tint, in: shape)
        }
    }

    /// A standard material, for what sits in the content layer, as a banner that only informs: Liquid Glass is for
    /// controls and navigation.
    public func material(tint: Color? = nil, in shape: some Shape) -> some View {
        background((tint ?? .clear).opacity(0.15), in: shape).background(.regularMaterial, in: shape)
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
