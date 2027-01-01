import dnssd
import Foundation
import Network

/// Finds computers on the local network through Bonjour (_snowremote._tcp, plus _anyremote._tcp for
/// older hosts). iOS lets an app browse Bonjour with the Local Network permission alone, where UDP
/// broadcast needs Apple's multicast entitlement. Each computer's TXT record says its ID, name,
/// port and addresses.
final class BonjourBrowser {
    private static let serviceTypes = ["_snowremote._tcp", "_anyremote._tcp"]
    private var browsers: [String: NWBrowser] = [:]
    private var resultsByType: [String: Set<NWBrowser.Result>] = [:]
    private var deniedByType: [String: Bool] = [:]
    private let queue = DispatchQueue(label: "com.snowremote.app.bonjour")
    var onChange: (([NearbyHost]) -> Void)?
    /// Whether iOS keeps the app off the local network (设置 › 隐私与安全性 › 本地网络 is off).
    var onDenied: ((Bool) -> Void)?

    func start() {
        queue.async { [weak self] in
            self?.startAllLocked()
        }
    }

    private func startAllLocked() {
        for type in Self.serviceTypes where browsers[type] == nil {
            startTypeLocked(type)
        }
    }

    private func startTypeLocked(_ type: String) {
        let params = NWParameters.tcp
        params.includePeerToPeer = true
        let b = NWBrowser(for: .bonjourWithTXTRecord(type: type, domain: nil), using: params)
        b.browseResultsChangedHandler = { [weak self] results, _ in
            guard let self else { return }
            self.resultsByType[type] = results
            self.reportLocked()
        }
        b.stateUpdateHandler = { [weak self, weak b] state in
            guard let self else { return }
            var denied = false
            if case let .waiting(e) = state, case let .dns(code) = e { denied = code == kDNSServiceErr_PolicyDenied }
            self.deniedByType[type] = denied
            let anyDenied = self.deniedByType.values.contains(true)
            NSLog("[bonjour:%@] %@", type, String(describing: state))
            DispatchQueue.main.async { self.onDenied?(anyDenied) }
            if case .failed = state { // e.g. the network went away: start over
                b?.cancel()
                if self.browsers[type] === b {
                    self.browsers[type] = nil
                    self.resultsByType[type] = nil
                    self.queue.asyncAfter(deadline: .now() + 2) { [weak self] in
                        self?.startTypeLocked(type)
                    }
                }
            }
        }
        browsers[type] = b
        b.start(queue: queue)
    }

    func stop() {
        queue.async { [weak self] in
            guard let self else { return }
            self.browsers.values.forEach { $0.cancel() }
            self.browsers = [:]
            self.resultsByType = [:]
            self.deniedByType = [:]
        }
    }

    private func reportLocked() {
        let localV4s = Self.localPhysicalIPv4s()
        var byID: [String: NearbyHost] = [:]
        // Read legacy _anyremote._tcp first so _snowremote._tcp wins metadata while keeping all addresses.
        for type in Self.serviceTypes.reversed() {
            guard let results = resultsByType[type] else { continue }
            for r in results {
                guard case let .bonjour(txt) = r.metadata else { continue }
                let d = txt.dictionary
                guard let id = d["id"], !id.isEmpty, let port = d["port"], !port.isEmpty else { continue }
                let rawAddrs = (d["addrs"] ?? "").split(separator: ",").map { $0.trimmingCharacters(in: .whitespaces) }.filter { !$0.isEmpty }
                let addrs = Self.prioritizeAddrs(rawAddrs, localV4s: localV4s)
                guard !addrs.isEmpty else { continue }
                var name = d["name"] ?? ""
                if name.isEmpty, case let .service(service, _, _, _) = r.endpoint { name = service }
                var eps = addrs.map { $0.contains(":") ? "[\($0)]:\(port)" : "\($0):\(port)" }
                if let prev = byID[id] {
                    for old in prev.endpoint.split(separator: ",").map(String.init) where !eps.contains(old) {
                        eps.append(old)
                    }
                }
                byID[id] = NearbyHost(hostID: id, name: name, endpoint: eps.joined(separator: ","),
                                      source: "lan", hasGUI: d["gui"] != "0")
            }
        }
        let list = byID.values.sorted { $0.name < $1.name }
        DispatchQueue.main.async { self.onChange?(list) }
    }

    /// Reads the iPhone/iPad's own Wi-Fi / Ethernet IPv4 octets so same-subnet LAN addresses sort
    /// ahead of virtual adapters (WSL, Hyper-V, Docker) a Windows or Linux host may also have.
    private static func localPhysicalIPv4s() -> [[UInt8]] {
        var ptr: UnsafeMutablePointer<ifaddrs>?
        guard getifaddrs(&ptr) == 0, let first = ptr else { return [] }
        defer { freeifaddrs(first) }
        var out: [[UInt8]] = []
        var cur: UnsafeMutablePointer<ifaddrs>? = first
        while let ifa = cur?.pointee {
            cur = ifa.ifa_next
            guard (ifa.ifa_flags & UInt32(IFF_UP)) != 0,
                  (ifa.ifa_flags & UInt32(IFF_LOOPBACK)) == 0,
                  let sa = ifa.ifa_addr, sa.pointee.sa_family == sa_family_t(AF_INET) else { continue }
            let name = String(cString: ifa.ifa_name).lowercased()
            if name.hasPrefix("utun") || name.hasPrefix("ipsec") || name.hasPrefix("ppp") ||
               name.hasPrefix("awdl") || name.hasPrefix("llw") || name.hasPrefix("anpi") { continue }
            let sin = UnsafeRawPointer(sa).assumingMemoryBound(to: sockaddr_in.self).pointee
            let raw = UInt32(bigEndian: sin.sin_addr.s_addr)
            let o: [UInt8] = [UInt8((raw >> 24) & 0xff), UInt8((raw >> 16) & 0xff), UInt8((raw >> 8) & 0xff), UInt8(raw & 0xff)]
            if isPrivateIPv4(o), !out.contains(o) { out.append(o) }
        }
        return out
    }

    private static func parseIPv4(_ s: String) -> [UInt8]? {
        let parts = s.split(separator: ".", omittingEmptySubsequences: false)
        guard parts.count == 4 else { return nil }
        var out: [UInt8] = []
        for p in parts {
            guard let b = UInt8(p) else { return nil }
            out.append(b)
        }
        return out
    }

    private static func isPrivateIPv4(_ o: [UInt8]) -> Bool {
        o[0] == 10 || (o[0] == 172 && (16...31).contains(o[1])) || (o[0] == 192 && o[1] == 168)
    }

    static func prioritizeAddrs(_ raw: [String], localV4s: [[UInt8]]) -> [String] {
        struct Item { let addr: String; let rank: Int; let index: Int }
        var items: [Item] = []
        var seen = Set<String>()
        for (idx, s) in raw.enumerated() where seen.insert(s).inserted {
            if let o = parseIPv4(s) {
                // Drop loopback, link-local 169.254/16, unspecified, and Clash/Surge Fake-IP 198.18/15.
                if o[0] == 0 || o[0] == 127 || o[0] >= 240 || (o[0] == 169 && o[1] == 254) ||
                   (o[0] == 198 && (o[1] == 18 || o[1] == 19)) { continue }
                let rank: Int
                if localV4s.contains(where: { $0[0] == o[0] && $0[1] == o[1] && $0[2] == o[2] }) {
                    rank = 0
                } else if o[0] == 192 && o[1] == 168 {
                    rank = 1
                } else if o[0] == 10 {
                    rank = 2
                } else if isPrivateIPv4(o) {
                    rank = 3
                } else if o[0] == 100 && (64...127).contains(o[1]) {
                    rank = 6 // Tailscale CGNAT has its own discovery source; keep only as last resort
                } else {
                    rank = 4
                }
                items.append(Item(addr: s, rank: rank, index: idx))
            } else if s.contains(":") && !s.lowercased().hasPrefix("fe80:") && s != "::1" {
                items.append(Item(addr: s, rank: 5, index: idx))
            }
        }
        return items.sorted { $0.rank != $1.rank ? $0.rank < $1.rank : $0.index < $1.index }.map(\.addr)
    }
}

/// Finds the screen sharing and SSH that computers announce on the local network, and where each is.
/// On the main thread.
final class ServiceBrowser: NSObject, NetServiceDelegate {
    private var browsers: [ConnectWay: NWBrowser] = [:]
    private var asked: [ConnectWay: [String: NetService]] = [:]
    private var found: [String: FoundService] = [:]
    var onChange: (([FoundService]) -> Void)?

    func start() {
        browse(.vnc, "_rfb._tcp")
        browse(.ssh, "_ssh._tcp")
    }

    func stop() {
        browsers.values.forEach { $0.cancel() }
        browsers = [:]
        asked.values.flatMap(\.values).forEach { $0.stop() }
        asked = [:]
    }

    private func browse(_ way: ConnectWay, _ type: String) {
        guard browsers[way] == nil else { return }
        let b = NWBrowser(for: .bonjour(type: type, domain: nil), using: .tcp)
        b.browseResultsChangedHandler = { [weak self] results, _ in
            let names = Set(results.compactMap { r -> String? in
                if case let .service(name, _, _, _) = r.endpoint { return name }
                return nil
            })
            self?.look(way, type, names)
        }
        b.stateUpdateHandler = { [weak self, weak b] state in
            guard case .failed = state else { return } // e.g. the network went away: start over
            DispatchQueue.main.asyncAfter(deadline: .now() + 2) {
                guard let self, let b, self.browsers[way] === b else { return }
                self.browsers[way] = nil
                self.browse(way, type)
            }
        }
        browsers[way] = b
        b.start(queue: .main)
    }

    private func look(_ way: ConnectWay, _ type: String, _ names: Set<String>) {
        for (name, s) in asked[way] ?? [:] where !names.contains(name) {
            s.stop()
            asked[way]?[name] = nil
        }
        found = found.filter { $0.value.way != way || names.contains($0.value.name) }
        for name in names where asked[way]?[name] == nil {
            let s = NetService(domain: "local.", type: type, name: name)
            s.delegate = self
            asked[way, default: [:]][name] = s
            s.resolve(withTimeout: 5)
        }
        tell()
    }

    func netServiceDidResolveAddress(_ s: NetService) {
        guard let host = s.hostName, s.port > 0 else { return }
        let way: ConnectWay = s.type.hasPrefix("_rfb") ? .vnc : .ssh
        guard asked[way]?[s.name] === s else { return }
        let f = FoundService(way: way, name: s.name, host: host.hasSuffix(".") ? String(host.dropLast()) : host,
                             addrs: (s.addresses ?? []).compactMap(Self.numeric), port: s.port)
        found[f.id] = f
        tell()
    }

    private func tell() { onChange?(found.values.sorted { $0.id < $1.id }) }

    private static func numeric(_ address: Data) -> String? {
        var out = [CChar](repeating: 0, count: Int(NI_MAXHOST))
        let ok = address.withUnsafeBytes { raw -> Bool in
            guard let sa = raw.baseAddress?.assumingMemoryBound(to: sockaddr.self) else { return false }
            return getnameinfo(sa, socklen_t(address.count), &out, socklen_t(out.count), nil, 0, NI_NUMERICHOST) == 0
        }
        return ok ? String(cString: out) : nil
    }
}
