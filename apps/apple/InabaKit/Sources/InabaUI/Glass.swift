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
