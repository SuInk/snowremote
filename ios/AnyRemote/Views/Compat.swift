import SwiftUI

extension View {
    /// Liquid Glass on iOS 26 and later, a material elsewhere.
    @ViewBuilder
    func glassButtonStyle() -> some View {
        modifier(GlassButtonStyle())
    }

    @ViewBuilder
    func glassProminentButtonStyle() -> some View {
        if #available(iOS 26.0, *) {
            self.buttonStyle(.glassProminent)
        } else {
            self.buttonStyle(.borderedProminent)
        }
    }
}


/// Buttons in one bar share its glass (StreamControls): plain icons, close together, so a row of
/// them fits a phone's width.
private struct InGlassBarKey: EnvironmentKey {
    static let defaultValue = false
}

extension EnvironmentValues {
    var inGlassBar: Bool {
        get { self[InGlassBarKey.self] }
        set { self[InGlassBarKey.self] = newValue }
    }
}

private struct GlassButtonStyle: ViewModifier {
    @Environment(\.inGlassBar) private var inBar

    @ViewBuilder
    func body(content: Content) -> some View {
        if inBar {
            content.buttonStyle(.bouncyIcon).contentShape(Rectangle())
        } else if #available(iOS 26.0, *) {
            content.buttonStyle(.glass)
        } else {
            content.buttonStyle(.bordered)
        }
    }
}
