import AppKit
import Combine
import Foundation
import UURemoteKit

// A C API over a UU Remote account for the Go Mac app. Calls return at once; what they lead to
// shows in ar_uu_status's JSON, which the app reads again when ar_uu_version changes.

@MainActor
private final class Bridge {
    static let shared = Bridge()

    let account: UURemoteAccount
    let connections: UURemoteConnections
    let finder: UUAnyRemoteFinder
    var busy = false
    var error = ""
    var codeSent = false
    private var watch: [Any] = []

    init() {
        account = UURemoteAccount(
            storage: UUKeychainCredentialStorage(service: "dev.suink.anyremote.uu"),
            clientName: "AnyRemote"
        )
        connections = UURemoteConnections(account: account)
        finder = UUAnyRemoteFinder(account: account, connections: connections)
        finder.onChange = { [weak self] _ in self?.changed() }
        watch.append(account.objectWillChange.sink { [weak self] in
            DispatchQueue.main.async { self?.changed() }
        })
        Task {
            await account.ready()
            if account.isLoggedIn { try? await account.refreshDevices() }
            changed()
        }
        // Presence changes: look again now and then.
        Timer.scheduledTimer(withTimeInterval: 60, repeats: true) { _ in
            Task { @MainActor in
                let a = Bridge.shared.account
                if a.isLoggedIn { try? await a.refreshDevices() }
            }
        }
    }

    func changed() {
        let s = status()
        let data = (try? JSONSerialization.data(withJSONObject: s)) ?? Data("{}".utf8)
        Snapshot.set(data)
    }

    private func status() -> [String: Any] {
        var qr = ""
        var qrHint = ""
        switch account.qrLoginState {
        case .idle: break
        case .generating: qrHint = "正在生成二维码…"
        case .waiting: qrHint = "等待扫码"
        case .scanned: qrHint = "已扫码，请在手机上确认"
        case .confirmed: qrHint = "登录成功"
        case .expired: qrHint = "二维码已过期"
        case .failed(let why): qrHint = why
        }
        if account.qrLoginState != .idle, let png = account.qrImageData { qr = png.base64EncodedString() }
        let devices: [[String: Any]] = account.desktopDevices.map {
            ["id": $0.deviceID, "name": $0.alias.isEmpty ? UUDeviceInfo.platformName($0.platform) : $0.alias,
             "online": $0.isOnline, "platform": UUDeviceInfo.platformName($0.platform)]
        }
        let hosts: [[String: Any]] = finder.hosts.map {
            ["device_id": $0.deviceID, "host_id": $0.hostID, "name": $0.name, "has_gui": $0.hasGUI,
             "endpoint": $0.endpoint, "via": $0.via]
        }
        return [
            "signed_in": account.isLoggedIn,
            "nickname": account.nickname.isEmpty ? account.userID : account.nickname,
            "busy": busy,
            "error": error.isEmpty ? (account.loginError ?? "") : error,
            "code_sent": codeSent,
            "qr_png": qr,
            "qr_hint": qrHint,
            "devices": devices,
            "hosts": hosts,
        ]
    }

    func run(_ work: @escaping @MainActor () async throws -> Void, failure: String) {
        busy = true
        error = ""
        changed()
        Task {
            do { try await work() } catch { self.error = failure + "：" + error.localizedDescription }
            busy = false
            changed()
        }
    }
}

/// The latest status JSON, readable from any thread.
private enum Snapshot {
    nonisolated(unsafe) static var data = Data("{}".utf8)
    nonisolated(unsafe) static var version: Int64 = 0
    nonisolated(unsafe) static var returned: UnsafeMutablePointer<CChar>?
    static let lock = NSLock()

    static func set(_ d: Data) {
        lock.lock()
        if d != data {
            data = d
            version += 1
        }
        lock.unlock()
    }
}

private func onMain(_ body: @escaping @MainActor () -> Void) {
    DispatchQueue.main.async { MainActor.assumeIsolated { body() } }
}

private func str(_ p: UnsafePointer<CChar>?) -> String {
    p.map { String(cString: $0) } ?? ""
}

/// Starts the bridge: signs back in with saved credentials and starts finding AnyRemote computers.
@_cdecl("ar_uu_start")
public func ar_uu_start() {
    onMain { _ = Bridge.shared }
}

/// Bumps when ar_uu_status would say something new.
@_cdecl("ar_uu_version")
public func ar_uu_version() -> Int64 {
    Snapshot.lock.lock()
    defer { Snapshot.lock.unlock() }
    return Snapshot.version
}

/// The status as JSON. The string stays valid until the next call.
@_cdecl("ar_uu_status")
public func ar_uu_status() -> UnsafePointer<CChar>? {
    Snapshot.lock.lock()
    defer { Snapshot.lock.unlock() }
    free(Snapshot.returned)
    var bytes = [UInt8](Snapshot.data)
    bytes.append(0)
    Snapshot.returned = bytes.withUnsafeBufferPointer { buf in
        let p = UnsafeMutablePointer<CChar>.allocate(capacity: buf.count)
        buf.withMemoryRebound(to: CChar.self) { p.initialize(from: $0.baseAddress!, count: buf.count) }
        return p
    }
    return UnsafePointer(Snapshot.returned)
}

@_cdecl("ar_uu_send_code")
public func ar_uu_send_code(_ mobile: UnsafePointer<CChar>?) {
    let m = str(mobile).filter(\.isNumber)
    onMain {
        let b = Bridge.shared
        b.run({
            try await b.account.sendSMSCode(countryCode: "86", mobile: m)
            b.codeSent = true
        }, failure: "验证码没发出去")
    }
}

@_cdecl("ar_uu_login_sms")
public func ar_uu_login_sms(_ mobile: UnsafePointer<CChar>?, _ code: UnsafePointer<CChar>?) {
    let m = str(mobile).filter(\.isNumber)
    let c = str(code).trimmingCharacters(in: .whitespaces)
    onMain {
        let b = Bridge.shared
        b.run({
            try await b.account.loginBySMS(countryCode: "86", mobile: m, code: c)
            if !b.account.isLoggedIn { b.error = b.account.loginError ?? "登录没有成功，请重试" }
            b.codeSent = false
        }, failure: "登录失败")
    }
}

@_cdecl("ar_uu_start_qr")
public func ar_uu_start_qr() {
    onMain {
        let b = Bridge.shared
        b.error = ""
        Task {
            _ = try? await b.account.startQRLogin()
            b.changed()
        }
    }
}

@_cdecl("ar_uu_logout")
public func ar_uu_logout() {
    onMain {
        let b = Bridge.shared
        b.account.logout()
        b.codeSent = false
        b.error = ""
        b.changed()
    }
}

/// Fetches the account's computers again and looks again for AnyRemote on them.
@_cdecl("ar_uu_refresh")
public func ar_uu_refresh() {
    onMain {
        let b = Bridge.shared
        Task {
            try? await b.account.refreshDevices()
            b.finder.lookAgain()
            b.changed()
        }
    }
}
