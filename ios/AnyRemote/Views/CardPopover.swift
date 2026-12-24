import SwiftUI

/// ⋯ of a computer's card. Not a system Menu: that one opens upwards from anywhere in the lower half of
/// the screen, over the cards and ⋯ itself, whatever room there is below. This opens below ⋯ when it fits.
struct CardPopover<Items: View>: ViewModifier {
    @Binding var shown: Bool
    @ViewBuilder var items: Items
    /// Measured first: a popover is told its side, and is cut short where it doesn't fit.
    @State private var height: CGFloat?
    @State private var below = true
    @State private var picked: (() -> Void)?

    func body(content: Content) -> some View {
        content
            .background {
                if shown, height == nil {
                    menu.fixedSize(horizontal: false, vertical: true).hidden()
                        .onGeometryChange(for: CGRect.self) { $0.frame(in: .global) } action: { f in
                            below = Self.fitsBelow(f)
                            height = f.height
                        }
                }
            }
            .popover(isPresented: Binding(get: { shown && height != nil }, set: { if !$0 { shown = false } }),
                     arrowEdge: below ? .top : .bottom) {
                // Scrolls where it fits on neither side: a phone held sideways, large text.
                ScrollView { menu }
                    .scrollBounceBehavior(.basedOnSize)
                    .frame(width: 256)
                    .frame(idealHeight: height, maxHeight: height)
                    .environment(\.menuPick) { picked = $0; shown = false }
                    // Only once it is gone: a sheet or question can't come up while this one still is.
                    .onDisappear { height = nil; picked?(); picked = nil }
                    .presentationCompactAdaptation(.popover)
            }
    }

    private var menu: some View {
        VStack(spacing: 0) { items }
            .padding(.vertical, 8)
            .frame(width: 256)
            .buttonStyle(CardMenuRow())
            .menuStyle(.button)
            .menuOrder(.fixed)
            .environment(\.inCardPopover, true)
    }

    /// `menu`: as measured, centered on ⋯. Where it fits on neither side, the one with more room.
    private static func fitsBelow(_ menu: CGRect) -> Bool {
        guard let w = UIApplication.shared.connectedScenes.lazy.compactMap({ ($0 as? UIWindowScene)?.keyWindow }).first else { return true }
        return CardMenuSide.below(dots: menu.midY, height: menu.height, top: w.safeAreaInsets.top,
                                  bottom: w.bounds.height - w.safeAreaInsets.bottom)
    }
}

/// Which side of ⋯ its menu opens on.
enum CardMenuSide {
    /// Half of ⋯, the popover's arrow, and the margin it keeps from the screen's edge.
    static let gap: CGFloat = 40

    static func below(dots y: CGFloat, height: CGFloat, top: CGFloat, bottom: CGFloat) -> Bool {
        let under = bottom - y - gap, over = y - top - gap
        return height <= under || under >= over
    }
}

extension EnvironmentValues {
    /// Whether a menu's items are drawn by CardPopover, not by the system's menu.
    @Entry var inCardPopover = false
    /// Does what was picked in a menu: at once in the system's, which closes by itself.
    @Entry var menuPick: (@escaping () -> Void) -> Void = { $0() }
}

private struct CardMenuRow: ButtonStyle {
    func makeBody(configuration: Configuration) -> some View {
        configuration.label
            .labelStyle(RowLabel())
            .foregroundStyle(configuration.role == .destructive ? Color.red : Color.primary)
            .frame(maxWidth: .infinity, minHeight: 44, alignment: .leading)
            .padding(.horizontal, 20)
            .background(Color.primary.opacity(configuration.isPressed ? 0.1 : 0))
            .contentShape(Rectangle())
    }

    private struct RowLabel: LabelStyle {
        func makeBody(configuration: Configuration) -> some View {
            HStack(spacing: 12) {
                configuration.icon.frame(width: 26)
                configuration.title
            }
        }
    }
}

/// Items side by side, their names below, in one row of the menu.
struct CardMenuTiles<Items: View>: View {
    @Environment(\.inCardPopover) private var popover
    @ViewBuilder var items: Items

    var body: some View {
        if popover {
            HStack(spacing: 0) { items }.buttonStyle(Tile()).padding(.horizontal, 8)
        } else {
            ControlGroup { items }
        }
    }

    private struct Tile: ButtonStyle {
        func makeBody(configuration: Configuration) -> some View {
            configuration.label
                .labelStyle(TileLabel())
                .foregroundStyle(Color.primary)
                .frame(maxWidth: .infinity, minHeight: 60)
                .background(Color.primary.opacity(configuration.isPressed ? 0.1 : 0), in: RoundedRectangle(cornerRadius: 12))
                .contentShape(Rectangle())
        }
    }

    private struct TileLabel: LabelStyle {
        func makeBody(configuration: Configuration) -> some View {
            VStack(spacing: 5) {
                configuration.icon.font(.title3).frame(height: 24)
                configuration.title.font(.caption).lineLimit(1).minimumScaleFactor(0.8)
            }
        }
    }
}

/// The › of an item with more behind it: the system's menu draws its own.
struct SubmenuChevron: ViewModifier {
    @Environment(\.inCardPopover) private var popover
    func body(content: Content) -> some View {
        content.overlay(alignment: .trailing) {
            if popover {
                Image(systemName: "chevron.right").font(.footnote.weight(.semibold)).foregroundStyle(.secondary)
                    .padding(.trailing, 20).allowsHitTesting(false)
            }
        }
    }
}
