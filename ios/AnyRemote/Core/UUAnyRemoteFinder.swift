import Combine
import Darwin
import Foundation
import UURemoteKit

/// An AnyRemote computer reached through UU Remote: `endpoint` is a tunnel on this device
/// (127.0.0.1:<port>) that UU's port mapping carries to AnyRemote on the computer.
struct UUAnyRemoteHost: Codable, Equatable {
    var deviceID: String // the UU device
    var hostID: String
    var name: String
    var hasGUI: Bool
    var endpoint: String
    var via: String // the UU device's name

    enum CodingKeys: String, CodingKey {
        case deviceID = "device_id", hostID = "host_id", name, hasGUI = "has_gui", endpoint, via
    }
}

/// Finds which of the account's UU computers also run AnyRemote, and keeps a tunnel to each that's
/// online. Looking costs a UU connection, so each computer is asked once (again after half an hour
/// when it had no AnyRemote); the answers are remembered. Shared by the iPhone and Mac apps.
@MainActor
final class UUAnyRemoteFinder {
    /// AnyRemote's port on the computer (protocol.DefaultPort).
    nonisolated static let anyRemotePort: UInt16 = 7890

    private let account: UURemoteAccount
    private let connections: UURemoteConnections
    private(set) var hosts: [UUAnyRemoteHost] = []
    var onChange: (([UUAnyRemoteHost]) -> Void)?

    private struct Found: Codable { var hostID: String; var name: String; var hasGUI: Bool }
    private var found: [String: Found] = [:] // by UU device ID
    private var tunnels: [String: UUTunnel] = [:]
    private var tried: [String: Date] = [:]
    private var probing: Set<String> = []
    private var watch: AnyCancellable?
    private static let storeKey = "uuAnyRemoteHosts"

    init(account: UURemoteAccount, connections: UURemoteConnections) {
        self.account = account
        self.connections = connections
        if let data = UserDefaults.standard.data(forKey: Self.storeKey),
           let saved = try? JSONDecoder().decode([String: Found].self, from: data) {
            found = saved
        }
        watch = account.$devices.combineLatest(account.$isLoggedIn)
            .receive(on: RunLoop.main)
            .sink { [weak self] devices, signedIn in self?.update(devices: signedIn ? devices : []) }
    }

    /// Looks again at the computers that had no AnyRemote.
    func lookAgain() {
        tried.removeAll()
        update(devices: account.isLoggedIn ? account.devices : [])
    }

    private func update(devices: [UUDeviceInfo]) {
        let online = devices.filter {
            $0.isComputer && $0.isOnline && $0.deviceID != account.credentials.deviceID && !$0.isRegistration(of: account.clientName)
        }
        let ids = Set(online.map(\.deviceID))
        for (id, t) in tunnels where !ids.contains(id) {
            t.stop()
            tunnels[id] = nil
        }
        for d in online {
            if found[d.deviceID] != nil {
                _ = tunnel(for: d.deviceID)
            } else if !probing.contains(d.deviceID), tried[d.deviceID].map({ Date().timeIntervalSince($0) > 1800 }) ?? true {
                probe(d)
            }
        }
        let next: [UUAnyRemoteHost] = online.compactMap { d in
            guard let h = found[d.deviceID], let t = tunnels[d.deviceID] else { return nil }
            return UUAnyRemoteHost(deviceID: d.deviceID, hostID: h.hostID, name: h.name, hasGUI: h.hasGUI,
                                   endpoint: t.endpoint, via: Self.name(of: d))
        }
        if next != hosts {
            hosts = next
            onChange?(next)
        }
    }

    private static func name(of d: UUDeviceInfo) -> String {
        d.alias.isEmpty ? UUDeviceInfo.platformName(d.platform) : d.alias
    }

    private func tunnel(for deviceID: String) -> UUTunnel? {
        if let t = tunnels[deviceID] { return t }
        let target = UURemoteTarget(deviceID: deviceID)
        let t = UUTunnel(deviceID: deviceID, remotePort: Self.anyRemotePort) { [connections] in
            try await connections.openStream(to: target, host: "127.0.0.1", port: Self.anyRemotePort)
        }
        do { try t.start() } catch { return nil }
        tunnels[deviceID] = t
        return t
    }

    /// Asks the UU computer's AnyRemote, if it has one, who it is.
    private func probe(_ d: UUDeviceInfo) {
        probing.insert(d.deviceID)
        tried[d.deviceID] = Date()
        let target = UURemoteTarget(deviceID: d.deviceID)
        Task {
            defer { probing.remove(d.deviceID) }
            guard let fd = try? await connections.openStream(to: target, host: "127.0.0.1", port: Self.anyRemotePort,
                                                             timeout: .seconds(15)) else { return }
            let info = await Task.detached { Self.fetchInfo(fd) }.value
            guard let info, !info.hostID.isEmpty else { return }
            found[d.deviceID] = Found(hostID: info.hostID, name: info.hostname.isEmpty ? Self.name(of: d) : info.hostname,
                                      hasGUI: info.hasGUI)
            if let data = try? JSONEncoder().encode(found) { UserDefaults.standard.set(data, forKey: Self.storeKey) }
            update(devices: account.isLoggedIn ? account.devices : [])
        }
    }

    private struct Info: Decodable {
        var hostID: String
        var hostname: String?
        var hasGUI: Bool?
        enum CodingKeys: String, CodingKey { case hostID = "host_id", hostname, hasGUI = "has_gui" }
    }

    /// GET /api/v1/info over a stream to AnyRemote; closes the stream.
    private nonisolated static func fetchInfo(_ fd: Int32) -> (hostID: String, hostname: String, hasGUI: Bool)? {
        defer { close(fd) }
        var tv = timeval(tv_sec: 15, tv_usec: 0)
        setsockopt(fd, SOL_SOCKET, SO_RCVTIMEO, &tv, socklen_t(MemoryLayout<timeval>.size))
        let req = Array("GET /api/v1/info HTTP/1.0\r\nHost: 127.0.0.1\r\n\r\n".utf8)
        guard req.withUnsafeBytes({ write(fd, $0.baseAddress, $0.count) }) == req.count else { return nil }
        var resp = Data()
        var buf = [UInt8](repeating: 0, count: 16 * 1024)
        while resp.count < 1 << 20 {
            let n = buf.withUnsafeMutableBytes { read(fd, $0.baseAddress, $0.count) }
            if n < 0, errno == EINTR { continue }
            guard n > 0 else { break }
            resp.append(contentsOf: buf[0 ..< n])
        }
        guard let sep = resp.range(of: Data("\r\n\r\n".utf8)) else { return nil }
        let head = String(decoding: resp[..<sep.lowerBound], as: UTF8.self)
        guard head.hasPrefix("HTTP/1."), head.split(separator: "\r\n").first?.contains(" 200 ") == true,
              let info = try? JSONDecoder().decode(Info.self, from: resp[sep.upperBound...])
        else { return nil }
        return (info.hostID, info.hostname ?? "", info.hasGUI ?? false)
    }
}
