import Foundation
import Mobilecore
import SwiftUI

/// The app's own Tailscale node (mobilecore TailnetStart, Go's tsnet): no Tailscale app and no VPN
/// permission. Computers on the same tailnet are found and reached through it.
struct TailnetStatus: Codable, Equatable {
    struct Peer: Codable, Equatable, Identifiable {
        var nodeID: String?
        var name: String = ""
        var dnsName: String?
        var os: String?
        var ips: [String] = []
        var online: Bool = false
        /// "direct", "derp" (through a Tailscale relay) or nil before anything went to it.
        var path: String?
        var pathAddr: String?
        var id: String { nodeID.map { "ts:" + $0 } ?? ips.first ?? name }
    }

    /// off, starting, needs_login, running, error
    var state: String = "off"
    var controlURL: String?
    var authURL: String?
    var name: String?
    var dnsName: String?
    var nodeName: String?
    var ips: [String]?
    var tailnet: String?
    var login: String?
    /// The account's own, as Tailscale has them; the picture is an address.
    var displayName: String?
    var picture: String?
    var peers: [Peer]?
    var error: String?
    /// The account signed in to (a list, as the core can keep several), and the id of the one in use.
    var accounts: [TailnetAccount]?
    var active: String?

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
    /// Set on signing out, until signed in again.
    static let tailnetLeftKey = "tailnetLeft"

    /// On unless turned off in 设置: the tailnet is how this phone finds and reaches computers.
    var tailnetOn: Bool { UserDefaults.standard.object(forKey: Self.tailnetOnKey) as? Bool ?? true }
    var tailnetLoggedIn: Bool { UserDefaults.standard.bool(forKey: Self.tailnetLoggedInKey) }

    /// The node isn't on a tailnet, and isn't just starting up after having been on one.
    var tailnetNeedsLogin: Bool {
        // The user's own WireGuard network finds and reaches computers too: no need for Tailscale.
        if wireguardOn && !wireguardConfig.isEmpty { return false }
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
    /// one out; turns the node on first if it was off.
    func tailnetLogin(control: String = "") {
        guard let core else { return }
        let control = MobilecoreCleanControlURL(control)
        tailnetWantLogin = true
        tailnetWantControl = control
        tailnetOpened = ""
        UserDefaults.standard.set(true, forKey: Self.tailnetOnKey)
        // Waiting to be signed in there already, as at the first start.
        let there = tailnet.state == "off" ? tailnetControlURL : tailnet.controlURL ?? ""
        if there == control {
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

    /// Signs out of Tailscale, or Headscale. Up to 0.2.7's test versions a phone could keep several
    /// accounts: any others are signed out too, so that none takes its place.
    func tailnetSignOut() {
        guard let core, !tailnetLeaving else { return }
        tailnetWantLogin = false
        UserDefaults.standard.set(false, forKey: Self.tailnetLoggedInKey)
        UserDefaults.standard.set(true, forKey: Self.tailnetLeftKey)
        let active = tailnet.active
        let ids = (tailnet.accounts ?? []).map(\.id).filter { $0 != active } + [active].compactMap { $0 }.filter { !$0.isEmpty }
        tailnetLeaving = true
        let on = tailnetOn
        Task.detached {
            for id in ids { try? core.tailnetRemove(id) }
            if !on { core.tailnetStop() } // it runs again after signing out
            await MainActor.run { self.tailnetLeaving = false }
        }
    }

    func tailnetChanged(_ data: Data) {
        guard let st = try? JSONDecoder().decode(TailnetStatus.self, from: data) else { return }
        tailnet = st
        if st.running {
            if !tailnetLeaving { UserDefaults.standard.set(true, forKey: Self.tailnetLoggedInKey) }
            UserDefaults.standard.set(tailnetLeaving, forKey: Self.tailnetLeftKey)
            let wasWantLogin = tailnetWantLogin
            if tailnetWantLogin { tailnetWebAuth.cancel() }
            tailnetWantLogin = false
            if wasWantLogin && !tailnetLeaving && !signedIn && !tailnetRemindDismissed {
                Task { // wait for ASWebAuthenticationSession / SignInSheet to finish dismissing
                    try? await Task.sleep(for: .seconds(0.8))
                    if self.tailnet.running && !self.tailnetLeaving && !self.signedIn && !self.tailnetRemindDismissed {
                        self.tailnetRemindAnyRemote = true
                    }
                }
            }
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
            // After signing out: not the browser's account, which would sign the same one in again.
            _ = try? await tailnetWebAuth.start(url, callbackScheme: "anyremote", afresh: UserDefaults.standard.bool(forKey: Self.tailnetLeftKey))
            // Closed: given up, or signed in and the node not told yet.
            try? await Task.sleep(for: .seconds(4))
            if tailnetWantLogin, tailnetOpened == s { tailnetWantLogin = false }
        }
    }
}
