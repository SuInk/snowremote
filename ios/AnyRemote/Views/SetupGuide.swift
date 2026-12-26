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

/// What the guide says: the same as the Android app's SetupGuide.kt.
struct SetupSteps: Equatable {
    /// How the phone will find the computer.
    enum Way { case wifi, account, tailscale }

    static let site = "anyremote.0oq.net"

    let way: Way
    /// iOS keeps the app off the local network: nothing on this Wi-Fi can be found.
    var blocked = false

    static func way(signedIn: Bool, tailscale: Bool) -> Way {
        signedIn ? .account : tailscale ? .tailscale : .wifi
    }

    func second(_ english: Bool) -> String {
        switch way {
        case .wifi: english ? "Put both on the same Wi-Fi" : "电脑和手机连同一个 Wi-Fi"
        case .account: english ? "Sign in there with the same account, or use the same Wi-Fi" : "在电脑上登录同一个账号，或连同一个 Wi-Fi"
        case .tailscale: english ? "Sign in there with the same Tailscale account, or use the same Wi-Fi" : "在电脑上登录同一个 Tailscale 账号，或连同一个 Wi-Fi"
        }
    }
}

/// Instead of an empty list, while the phone knows no computer: what to do at the computer, in order. It
/// gives way to the computer as soon as one is found.
struct SetupGuide: View {
    let steps: SetupSteps
    /// The two are on different networks: an account finds the computer too.
    let signIn: () -> Void

    var body: some View {
        VStack(spacing: 0) {
            Image(systemName: "laptopcomputer.and.iphone")
                .font(.system(size: 52, weight: .light))
                .foregroundStyle(Color.accentColor)
                .accessibilityHidden(true)
            Text(say("连接你的电脑", "Connect your computer"))
                .font(.title2.weight(.bold))
                .padding(.top, 14)
                .accessibilityAddTraits(.isHeader)

            VStack(alignment: .leading, spacing: 20) {
                step("1") {
                    Text(say("在电脑上打开这个网址，装好 AnyRemote", "On the computer, open this site and install AnyRemote"))
                    ShareLink(item: URL(string: "https://" + SetupSteps.site)!) {
                        HStack(spacing: 8) {
                            Text(SetupSteps.site).fontWeight(.semibold)
                            Image(systemName: "square.and.arrow.up").font(.footnote.weight(.semibold))
                        }
                        .foregroundStyle(Color.accentColor)
                        .frame(minHeight: 44)
                        .padding(.horizontal, 14)
                        .background(Color.accentColor.opacity(0.12), in: RoundedRectangle(cornerRadius: 10, style: .continuous))
                    }
                    .buttonStyle(.plain)
                    .accessibilityHint(say("把网址发到电脑", "Send the address to the computer"))
                }
                step("2") {
                    Text(steps.second(Say.english))
                    if steps.blocked {
                        Button(say("先打开「本地网络」权限", "Turn on Local Network first")) {
                            if let u = URL(string: UIApplication.openSettingsURLString) { UIApplication.shared.open(u) }
                        }
                        .font(.body.weight(.semibold))
                        .buttonStyle(.plain)
                        .foregroundStyle(Color.accentColor)
                        .frame(minHeight: 44)
                    }
                }
                step(nil) { Text(say("电脑会自动出现在这里", "The computer shows up here by itself")) }
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            .padding(18)
            .background(Color(uiColor: .secondarySystemGroupedBackground), in: RoundedRectangle(cornerRadius: 14, style: .continuous))
            .padding(.top, 22)

            if steps.way == .wifi {
                Button(action: signIn) {
                    Text(say("不在同一个 Wi-Fi？登录账号", "Not on the same Wi-Fi? Sign in"))
                        .font(.subheadline)
                        .foregroundStyle(Color.accentColor)
                        .frame(maxWidth: .infinity, minHeight: 44)
                        .contentShape(Rectangle())
                }
                .buttonStyle(.plain)
                .padding(.top, 8)
            }
        }
        .frame(maxWidth: 440)
        .frame(maxWidth: .infinity)
        .padding(.top, 20)
    }

    /// nil: the last one, which the phone does: it is looking.
    private func step(_ n: String?, @ViewBuilder _ content: () -> some View) -> some View {
        HStack(alignment: .top, spacing: 12) {
            ZStack {
                if let n {
                    Circle().fill(Color.accentColor)
                    Text(n).font(.footnote.weight(.bold)).foregroundStyle(.white)
                } else {
                    ProgressView().accessibilityHidden(true)
                }
            }
            .frame(width: 24, height: 24)
            VStack(alignment: .leading, spacing: 8, content: content)
                .fixedSize(horizontal: false, vertical: true)
                .frame(minHeight: 24)
        }
    }
}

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
                row("hand.draw", say("单指滑动，移动鼠标", "Slide one finger to move the mouse"))
                row("hand.tap", say("点一下，就是点击", "Tap to click"))
                row("arrow.up.and.down", say("双指滚动，捏合放大", "Two fingers scroll, pinch to zoom"))
                row(arrow ? "chevron.left" : "dock.rectangle", arrow ? say("点右边的箭头，打字和返回", "Tap the arrow at the edge to type or go back")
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
