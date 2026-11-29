import Foundation
import UURemoteKit
import WebRTC

/// Computers running UU Remote (网易UU远程), reached through a UU account: their desktops and
/// terminals, next to AnyRemote's own computers. Built on UURemoteKit, an independent client of the
/// UU Remote protocol (NetEase doesn't make or support it).
@MainActor
final class UURemoteService: ObservableObject {
    let account: UURemoteAccount
    let connections: UURemoteConnections
    /// The UU computer whose desktop is open full screen.
    @Published var desktop: UUDesktopTarget?

    init() {
        // UU connections are WebRTC; nothing here plays or records sound, so keep WebRTC's audio
        // off — it would otherwise open the microphone the moment a connection starts.
        let audio = RTCAudioSession.sharedInstance()
        audio.useManualAudio = true
        audio.isAudioEnabled = false
        account = UURemoteAccount(
            storage: UUKeychainCredentialStorage(service: "dev.suink.anyremote.uu"),
            clientName: "AnyRemote"
        )
        connections = UURemoteConnections(account: account)
    }

    func open(_ device: UUDeviceInfo) {
        desktop = UUDesktopTarget(device: device)
    }
}

struct UUDesktopTarget: Identifiable {
    let device: UUDeviceInfo
    var id: String { device.deviceID }
    var target: UURemoteTarget { UURemoteTarget(deviceID: device.deviceID) }
    var name: String { device.alias.isEmpty ? "UU 电脑" : device.alias }
}

extension UUDeviceInfo {
    var displayName: String { alias.isEmpty ? UUDeviceInfo.platformName(platform) : alias }
}

/// Keys a phone keyboard lacks, in the host's own key codes: Mac virtual key codes, or Windows
/// virtual-key codes for a Windows host.
enum UUKey: String {
    case escape, tab, backspace, enter, left, right, up, down

    func code(windows: Bool) -> Int32 {
        switch self {
        case .escape: return windows ? 0x1B : 53
        case .tab: return windows ? 0x09 : 48
        case .backspace: return windows ? 0x08 : 51
        case .enter: return windows ? 0x0D : 36
        case .left: return windows ? 0x25 : 123
        case .right: return windows ? 0x27 : 124
        case .up: return windows ? 0x26 : 126
        case .down: return windows ? 0x28 : 125
        }
    }
}
