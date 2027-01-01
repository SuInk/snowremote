import SwiftUI

/// Why nothing happens on the computer, and what to do about it: the window in front runs as
/// administrator there, and Windows lets no mouse or keys through.
struct InputBlockedNotice: View {
    let window: String
    let close: () -> Void

    var body: some View {
        HStack(alignment: .top, spacing: 10) {
            Image(systemName: "exclamationmark.shield.fill").foregroundStyle(.orange)
            VStack(alignment: .leading, spacing: 3) {
                Text(say("鼠标键盘暂时没反应", "Remote input blocked")).font(.subheadline.weight(.semibold))
                Text(Self.reason(window)).font(.footnote).foregroundStyle(Color.white.opacity(0.85))
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            Button(action: close) {
                Image(systemName: "xmark").font(.system(size: 11, weight: .bold)).frame(width: 32, height: 32)
                    .contentShape(Rectangle())
            }
            .padding(.top, -6)
            .accessibilityLabel(say("关闭提示", "Dismiss"))
        }
        .foregroundStyle(Color.white)
        .padding(.leading, 14).padding(.trailing, 6).padding(.vertical, 12)
        .background(Color.black.opacity(0.85), in: RoundedRectangle(cornerRadius: 14))
        .overlay { RoundedRectangle(cornerRadius: 14).stroke(Color.white.opacity(0.16)) }
        .frame(maxWidth: 480)
        .padding(12)
    }

    static func reason(_ window: String) -> String {
        let reason = window == "?"
            ? say("Windows 未能执行这次操作，可能需要管理员权限。", "Windows could not deliver this input. Administrator access may be required. ")
            : say("「\(short(window))」以管理员身份运行，Windows 可能会阻止远程操作。", "“\(short(window))” runs as administrator. Windows may block remote input. ")
        return reason + say("请在被控电脑上打开 SnowRemote，按提示开启或重新授权「控制管理员窗口和锁屏」，然后重试。",
                            "Open SnowRemote on the remote PC. Enable or reauthorize “Control administrator windows and the lock screen”, then try again.")
    }

    static func short(_ name: String) -> String {
        name.count > 24 ? name.prefix(23) + "…" : name
    }
}
