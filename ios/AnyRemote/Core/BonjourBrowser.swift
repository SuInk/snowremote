import dnssd
import Foundation
import Network

/// Finds computers on the local network through Bonjour (_anyremote._tcp). iOS lets an app browse
/// Bonjour with the Local Network permission alone, where UDP broadcast needs Apple's multicast
/// entitlement. Each computer's TXT record says its ID, name, port and addresses.
final class BonjourBrowser {
    private var browser: NWBrowser?
    private let queue = DispatchQueue(label: "net.0oq.anyremote.bonjour")
    var onChange: (([NearbyHost]) -> Void)?
    /// Whether iOS keeps the app off the local network (设置 › 隐私与安全性 › 本地网络 is off).
    var onDenied: ((Bool) -> Void)?

    func start() {
        guard browser == nil else { return }
        let params = NWParameters.tcp
        params.includePeerToPeer = true
        let b = NWBrowser(for: .bonjourWithTXTRecord(type: "_anyremote._tcp", domain: nil), using: params)
        b.browseResultsChangedHandler = { [weak self] results, _ in
            self?.report(results)
        }
        b.stateUpdateHandler = { [weak self] state in
            var denied = false
            if case let .waiting(e) = state, case let .dns(code) = e { denied = code == kDNSServiceErr_PolicyDenied }
            NSLog("[bonjour] %@", String(describing: state))
            DispatchQueue.main.async { self?.onDenied?(denied) }
            if case .failed = state { // e.g. the network went away: start over
                self?.stop()
                self?.queue.asyncAfter(deadline: .now() + 2) { self?.start() }
            }
        }
        browser = b
        b.start(queue: queue)
    }

    func stop() {
        browser?.cancel()
        browser = nil
    }

    private func report(_ results: Set<NWBrowser.Result>) {
        var byID: [String: NearbyHost] = [:]
        for r in results {
            guard case let .bonjour(txt) = r.metadata else { continue }
            let d = txt.dictionary
            guard let id = d["id"], !id.isEmpty, let port = d["port"], !port.isEmpty else { continue }
            let addrs = (d["addrs"] ?? "").split(separator: ",").map(String.init).filter { !$0.isEmpty }
            guard !addrs.isEmpty else { continue }
            var name = d["name"] ?? ""
            if name.isEmpty, case let .service(service, _, _, _) = r.endpoint { name = service }
            let eps = addrs.map { $0.contains(":") ? "[\($0)]:\(port)" : "\($0):\(port)" }
            byID[id] = NearbyHost(hostID: id, name: name, endpoint: eps.joined(separator: ","),
                                  source: "lan", hasGUI: d["gui"] != "0")
        }
        let list = byID.values.sorted { $0.name < $1.name }
        DispatchQueue.main.async { self.onChange?(list) }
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
