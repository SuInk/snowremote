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
