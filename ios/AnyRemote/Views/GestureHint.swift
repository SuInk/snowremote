import SwiftUI

/// The first use is said in Chinese and English. Chinese for anyone with it among the phone's languages,
/// also behind English: the rest of the app is in Chinese.
enum Say {
    static let english = inEnglish(Locale.preferredLanguages)

    static func inEnglish(_ languages: [String]) -> Bool {
        !languages.isEmpty && !languages.contains { $0.lowercased().hasPrefix("zh") }
    }
}

func say(_ zh: String, _ en: String) -> String { Say.english ? en : zh }

/// The first time a computer's desktop shows: what the fingers do, once. Then never again, nor for
/// someone who used a computer before there was this.
enum GestureHint {
    static let key = "gestureHintSeen"

    /// At launch: whoever has connected before knows.
    static func skipIfUsed(_ used: Bool) {
        if used, UserDefaults.standard.object(forKey: key) == nil { UserDefaults.standard.set(true, forKey: key) }
    }
}

struct GestureHintCard: View {
    /// The picture has all of the screen, and the toolbar is behind the arrow at its edge.
    let arrow: Bool
    let done: () -> Void

    var body: some View {
        ZStack {
            Color.black.opacity(0.55)
            VStack(alignment: .leading, spacing: 18) {
                row("hand.draw", say("单指移动，点一下点击", "One finger moves, tap to click"))
                row("arrow.up.and.down", say("双指滚动，捏合放大", "Two fingers scroll, pinch to zoom"))
                row(arrow ? "chevron.left" : "dock.rectangle", arrow ? say("打字和返回：点右边箭头", "Tap the arrow at the edge to type or go back")
                    : say("打字和返回在底栏", "Type or go back from the bar below"))
                Button(action: done) {
                    Text(say("知道了", "Got it")).font(.headline).frame(maxWidth: .infinity, minHeight: 40)
                }
                .buttonStyle(.borderedProminent)
                .padding(.top, 4)
            }
            .padding(22)
            .frame(maxWidth: 330)
            .background(Color(white: 0.13), in: RoundedRectangle(cornerRadius: 20, style: .continuous))
            .padding(24)
        }
        .foregroundStyle(.white)
        .contentShape(Rectangle())
        .onTapGesture(perform: done)
    }

    private func row(_ symbol: String, _ text: String) -> some View {
        HStack(spacing: 14) {
            Image(systemName: symbol).font(.title3).foregroundStyle(Color.accentColor).frame(width: 30).accessibilityHidden(true)
            Text(text).fixedSize(horizontal: false, vertical: true)
        }
    }
}
