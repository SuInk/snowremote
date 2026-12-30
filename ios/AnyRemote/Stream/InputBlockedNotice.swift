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
                Text("鼠标键盘暂时没反应").font(.subheadline.weight(.semibold))
                Text(Self.reason(window)).font(.footnote).foregroundStyle(Color.white.opacity(0.85))
            }
            .frame(maxWidth: .infinity, alignment: .leading)
            Button(action: close) {
                Image(systemName: "xmark").font(.system(size: 11, weight: .bold)).frame(width: 32, height: 32)
                    .contentShape(Rectangle())
            }
            .padding(.top, -6)
            .accessibilityLabel("关闭提示")
        }
        .foregroundStyle(Color.white)
        .padding(.leading, 14).padding(.trailing, 6).padding(.vertical, 12)
        .background(Color.black.opacity(0.85), in: RoundedRectangle(cornerRadius: 14))
        .overlay { RoundedRectangle(cornerRadius: 14).stroke(Color.white.opacity(0.16)) }
        .frame(maxWidth: 480)
        .padding(12)
    }

    static func reason(_ window: String) -> String {
        "最前面的「\(short(window))」有管理员权限，Windows 不让 SnowRemote 操作它。请在那台电脑上打开 SnowRemote 设置里的「控制管理员窗口和锁屏」，或者把这个窗口最小化、关掉。"
    }

    static func short(_ name: String) -> String {
        name.count > 24 ? name.prefix(23) + "…" : name
    }
}
