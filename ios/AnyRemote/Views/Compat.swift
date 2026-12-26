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

    /// A button of a panel over the picture: the system's, though the panel's tiles are plain.
    @ViewBuilder
    func panelButtonStyle() -> some View {
        if #available(iOS 26.0, *) {
            self.buttonStyle(.glass)
        } else {
            self.buttonStyle(.bordered)
        }
    }
}

/// The way out of a panel over the picture, as the system's sheets have it: ✕, or ✓ when it `saves`.
struct PanelCloseButton: View {
    var saves = false
    let action: () -> Void

    var body: some View {
        Group {
            if #available(iOS 26.0, *) {
                if saves {
                    Button(role: .confirm, action: action) { icon }.buttonStyle(.glassProminent)
                } else {
                    Button(role: .close, action: action) { icon }.buttonStyle(.glass)
                }
            } else if saves {
                Button(action: action) { icon }.buttonStyle(.borderedProminent)
            } else {
                Button(action: action) { icon }.buttonStyle(.bordered)
            }
        }
        .buttonBorderShape(.circle)
        .accessibilityLabel(saves ? "完成" : "收起")
    }

    private var icon: some View {
        Image(systemName: saves ? "checkmark" : "xmark").fontWeight(.semibold).frame(width: 20, height: 22)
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
