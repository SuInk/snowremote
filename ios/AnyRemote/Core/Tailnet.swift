import Foundation
import Mobilecore
import SwiftUI

/// The app's own Tailscale node (mobilecore TailnetStart, Go's tsnet): no Tailscale app and no VPN
/// permission. Computers on the same tailnet are found and reached through it.
struct TailnetStatus: Codable, Equatable {
    struct Peer: Codable, Equatable, Identifiable {
        var name: String = ""
        var dnsName: String?
        var os: String?
        var ips: [String] = []
        var online: Bool = false
        /// "direct", "derp" (through a Tailscale relay) or nil before anything went to it.
        var path: String?
        var pathAddr: String?
        var id: String { ips.first ?? name }
    }

    /// off, starting, needs_login, running, error
    var state: String = "off"
    var controlURL: String?
    var authURL: String?
    var name: String?
    var dnsName: String?
    var ips: [String]?
    var tailnet: String?
    var login: String?
    /// The account's own, as Tailscale has them; the picture is an address.
    var displayName: String?
    var picture: String?
    var peers: [Peer]?
    var error: String?
    /// Every account signed in to on this phone, and the one in use (empty while another is being added).
    var accounts: [TailnetAccount]?
    var active: String?

    /// Another account is being added; the ones there are stay signed in.
    var adding: Bool { !(accounts ?? []).isEmpty && (active ?? "").isEmpty }
    var account: TailnetAccount? { accounts?.first { $0.id == active } }

    var running: Bool { state == "running" }
    var onlinePeers: [Peer] { (peers ?? []).filter(\.online) }
}

/// One Tailscale or Headscale sign-in kept on this phone (Go's tailnet.Account).
struct TailnetAccount: Codable, Hashable, Identifiable {
    var id: String
    /// Headscale's address, nil for Tailscale's own.
    var controlURL: String?
    var login: String?
    var name: String?
    var picture: String?
    var tailnet: String?

    var service: String { (controlURL ?? "").isEmpty ? "Tailscale" : "Headscale" }
    /// Headscale's address without its scheme.
    var server: String { (controlURL ?? "").components(separatedBy: "://").last ?? "" }
    var title: String { [name, login, tailnet].compactMap { $0 }.first { !$0.isEmpty } ?? service }
    /// Under the title: whose server, and who is signed in there, when the title doesn't say so.
    var detail: String { server.isEmpty ? (login == title || (login ?? "").isEmpty ? service : "\(service) · \(login ?? "")") : "\(service) · \(server)" }
}

extension AppModel {
    static let tailnetOnKey = "tailnetOn"
    static let tailnetControlKey = "tailnetControlURL"
    /// Set once the node got on a tailnet, cleared on logging out: while it starts at launch, the
    /// computers list shows rather than the welcome.
    static let tailnetLoggedInKey = "tailnetLoggedIn"

    /// On unless turned off in 设置: the tailnet is how this phone finds and reaches computers.
    var tailnetOn: Bool { UserDefaults.standard.object(forKey: Self.tailnetOnKey) as? Bool ?? true }
    var tailnetLoggedIn: Bool { UserDefaults.standard.bool(forKey: Self.tailnetLoggedInKey) }

    /// The node isn't on a tailnet, and isn't just starting up after having been on one.
    var tailnetNeedsLogin: Bool {
        // The user's own WireGuard network finds and reaches computers too: no need for Tailscale.
        if wireguardOn && !wireguardConfig.isEmpty { return false }
        if tailnet.adding { return false } // the accounts there are are a tap away
        switch tailnet.state {
        case "running": return false
        // "off" is also how it stands at launch, before the node said anything.
        case "off", "starting": return !(tailnetOn && tailnetLoggedIn)
        // Without a page to sign in at yet, it may still be starting up.
        case "needs_login": return !(tailnetOn && tailnetLoggedIn && (tailnet.authURL ?? "").isEmpty)
        default: return true
        }
    }
    var tailnetControlURL: String { UserDefaults.standard.string(forKey: Self.tailnetControlKey) ?? "" }

    func startTailnetIfOn() {
        guard tailnetOn, let core else { return }
        let url = tailnetControlURL
        Task.detached { try? core.tailnetStart(url) }
    }

    func setTailnet(on: Bool) {
        UserDefaults.standard.set(on, forKey: Self.tailnetOnKey)
        if on {
            startTailnetIfOn()
        } else {
            tailnetWantLogin = false
            tailnetWebAuth.cancel()
            let core = core
            Task.detached { core?.tailnetStop() }
        }
    }

    /// Opens Tailscale's (or the Headscale at control's) sign-in page, now or as soon as the node hands
    /// one out; turns the node on first if it was off. another: beside the account in use, not in it.
    func tailnetLogin(control: String = "", another: Bool = false) {
        guard let core else { return }
        let control = MobilecoreCleanControlURL(control)
        tailnetWantLogin = true
        tailnetWantControl = control
        tailnetOpened = ""
        UserDefaults.standard.set(true, forKey: Self.tailnetOnKey)
        // Waiting to be signed in there already, as at the first start.
        let there = tailnet.state == "off" ? tailnetControlURL : tailnet.controlURL ?? ""
        if !another, there == control {
            startTailnetIfOn()
            openTailnetLoginIfReady()
            return
        }
        tailnet.authURL = nil // the old server's page: wait for the new one's
        Task.detached { try? core.tailnetAdd(control) }
    }

    /// The account in use has to sign in again (its key ran out).
    func tailnetSignInAgain() {
        tailnetWantLogin = true
        tailnetWantControl = tailnet.controlURL ?? ""
        tailnetOpened = ""
        openTailnetLoginIfReady()
    }

    /// Back to the account used before, when adding another was given up.
    func tailnetCancelAdd() {
        tailnetWantLogin = false
        guard let core, tailnet.adding else { return }
        Task.detached { try? core.tailnetCancelAdd() }
    }

    func useTailnetAccount(_ id: String) {
        guard let core, id != tailnet.active || !tailnetOn else { return }
        tailnetWantLogin = false
        UserDefaults.standard.set(true, forKey: Self.tailnetOnKey)
        tailnetSwitching = id
        Task.detached {
            try? core.tailnetUse(id)
            await MainActor.run { if self.tailnetSwitching == id { self.tailnetSwitching = nil } }
        }
    }

    /// Signs an account out and forgets it; another one, if there is one, takes its place.
    func removeTailnetAccount(_ id: String) {
        guard let core else { return }
        tailnetWantLogin = false
        let left = (tailnet.accounts ?? []).contains { $0.id != id }
        UserDefaults.standard.set(left, forKey: Self.tailnetLoggedInKey)
        tailnetSwitching = id
        let on = tailnetOn
        Task.detached {
            try? core.tailnetRemove(id)
            if !on { core.tailnetStop() } // it runs again after signing out
            await MainActor.run { if self.tailnetSwitching == id { self.tailnetSwitching = nil } }
        }
    }

    func tailnetChanged(_ data: Data) {
        guard let st = try? JSONDecoder().decode(TailnetStatus.self, from: data) else { return }
        tailnet = st
        if st.running {
            UserDefaults.standard.set(true, forKey: Self.tailnetLoggedInKey)
            if tailnetWantLogin { tailnetWebAuth.cancel() }
            tailnetWantLogin = false
            core?.startDiscovery() // look for computers on the tailnet now
        }
        openTailnetLoginIfReady()
    }

    private func openTailnetLoginIfReady() {
        guard tailnetWantLogin, (tailnet.controlURL ?? "") == tailnetWantControl,
              let s = tailnet.authURL, !s.isEmpty, s != tailnetOpened, let url = URL(string: s) else { return }
        tailnetOpened = s
        Task {
            // The page doesn't come back to the app: the sheet closes once the node is on the tailnet.
            // Another account: not the browser's, which would sign the same one in again.
            _ = try? await tailnetWebAuth.start(url, callbackScheme: "anyremote", afresh: tailnet.adding)
            // Closed: given up, or signed in and the node not told yet. Then the account used before goes on.
            try? await Task.sleep(for: .seconds(4))
            if tailnetWantLogin, tailnetOpened == s { tailnetCancelAdd() }
        }
    }
}
