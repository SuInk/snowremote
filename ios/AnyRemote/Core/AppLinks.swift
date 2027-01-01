import AppIntents
import SwiftUI
import UIKit
import UserNotifications

/// One app on one computer, opened on its own — straight into its window, the way you'd open an
/// app on the phone. Reached from a home-screen quick action (long-press SnowRemote's icon), a
/// `snowremote://app/<app>?host=<computer>` link, or a Shortcuts action you can put on the home
/// screen as an icon of its own.
struct RemoteAppLink: Codable, Hashable, Identifiable {
    var hostID: String
    var hostName: String
    var appID: String
    var appName: String

    var id: String { hostID + "/" + appID }

    var url: URL {
        var c = URLComponents()
        c.scheme = "snowremote"
        c.host = "app"
        c.path = "/" + appID
        c.queryItems = [
            URLQueryItem(name: "host", value: hostID),
            URLQueryItem(name: "name", value: appName),
            URLQueryItem(name: "computer", value: hostName),
        ]
        return c.url!
    }

    init(hostID: String, hostName: String, appID: String, appName: String) {
        self.hostID = hostID
        self.hostName = hostName
        self.appID = appID
        self.appName = appName
    }

    init?(url: URL) {
        guard (url.scheme == "snowremote" || url.scheme == "anyremote"), url.host == "app",
              let c = URLComponents(url: url, resolvingAgainstBaseURL: false) else { return nil }
        let id = c.path.trimmingCharacters(in: CharacterSet(charactersIn: "/"))
        guard !id.isEmpty else { return nil }
        let q = { (n: String) in c.queryItems?.first(where: { $0.name == n })?.value ?? "" }
        self.init(hostID: q("host"), hostName: q("computer"), appID: id, appName: q("name").isEmpty ? id : q("name"))
    }
}

/// Apps opened lately, newest first: the quick actions and the Shortcuts action's choices.
enum RecentApps {
    private static let key = "recentRemoteApps"
    static let limit = 8

    static func load() -> [RemoteAppLink] {
        guard let data = UserDefaults.standard.data(forKey: key),
              let list = try? JSONDecoder().decode([RemoteAppLink].self, from: data) else { return [] }
        return list
    }

    static func save(_ list: [RemoteAppLink]) {
        if let data = try? JSONEncoder().encode(Array(list.prefix(limit))) {
            UserDefaults.standard.set(data, forKey: key)
        }
    }

    /// The first four become the quick actions on SnowRemote's home-screen icon.
    @MainActor
    static func publishQuickActions(_ list: [RemoteAppLink]) {
        let several = Set(list.map(\.hostID)).count > 1
        UIApplication.shared.shortcutItems = list.prefix(4).map { link in
            UIApplicationShortcutItem(
                type: "app",
                localizedTitle: link.appName,
                localizedSubtitle: several ? link.hostName : nil,
                icon: UIApplicationShortcutIcon(systemImageName: "macwindow"),
                userInfo: ["url": link.url.absoluteString as NSString]
            )
        }
    }
}

/// Where quick actions and Shortcuts hand over an app to open; the app's root view picks it up.
@MainActor
final class AppLinkInbox: ObservableObject {
    static let shared = AppLinkInbox()
    @Published var link: RemoteAppLink?
    @Published var chatHost: String?
}

// MARK: - Orientation & Quick actions

enum SystemOrientation {
    /// nil: follow system auto-rotate; true: force landscape; false: force portrait.
    static var locked: Bool?

    static var mask: UIInterfaceOrientationMask {
        switch locked {
        case true: return .landscape
        case false: return .portrait
        case nil: return UIDevice.current.userInterfaceIdiom == .pad ? .all : .allButUpsideDown
        }
    }

    @MainActor
    static func apply(_ landscape: Bool?) {
        locked = landscape
        let scenes = UIApplication.shared.connectedScenes.compactMap { $0 as? UIWindowScene }
        guard let scene = scenes.first(where: { $0.activationState == .foregroundActive }) ?? scenes.first else { return }
        for w in scene.windows {
            w.rootViewController?.setNeedsUpdateOfSupportedInterfaceOrientations()
        }
        if #available(iOS 16.0, *), let landscape {
            scene.requestGeometryUpdate(.iOS(interfaceOrientations: landscape ? .landscape : .portrait)) { _ in }
        }
    }
}

/// Catches home-screen quick actions, both when they launch the app and when it's running.
final class AppDelegate: NSObject, UIApplicationDelegate, UNUserNotificationCenterDelegate {
    func application(_ application: UIApplication, supportedInterfaceOrientationsFor window: UIWindow?) -> UIInterfaceOrientationMask {
        SystemOrientation.mask
    }
    func application(_ application: UIApplication, didFinishLaunchingWithOptions options: [UIApplication.LaunchOptionsKey: Any]? = nil) -> Bool {
        UNUserNotificationCenter.current().delegate = self
        return true
    }

    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, willPresent notification: UNNotification) async -> UNNotificationPresentationOptions {
        notification.request.identifier == ChatNotifications.connectionID ? [.banner, .sound] : []
    }

    nonisolated func userNotificationCenter(_ center: UNUserNotificationCenter, didReceive response: UNNotificationResponse) async {
        guard response.actionIdentifier == UNNotificationDefaultActionIdentifier,
              let host = response.notification.request.content.userInfo[ChatNotifications.hostKey] as? String else { return }
        await MainActor.run { AppLinkInbox.shared.chatHost = host }
    }

    func application(_ application: UIApplication, configurationForConnecting connectingSceneSession: UISceneSession,
                     options: UIScene.ConnectionOptions) -> UISceneConfiguration {
        if let item = options.shortcutItem { Self.take(item) }
        let config = UISceneConfiguration(name: nil, sessionRole: connectingSceneSession.role)
        config.delegateClass = QuickActionSceneDelegate.self
        return config
    }

    static func take(_ item: UIApplicationShortcutItem) {
        guard let s = item.userInfo?["url"] as? String, let url = URL(string: s),
              let link = RemoteAppLink(url: url) else { return }
        Task { @MainActor in AppLinkInbox.shared.link = link }
    }
}

final class QuickActionSceneDelegate: NSObject, UIWindowSceneDelegate {
    func windowScene(_ windowScene: UIWindowScene, performActionFor shortcutItem: UIApplicationShortcutItem,
                     completionHandler: @escaping (Bool) -> Void) {
        AppDelegate.take(shortcutItem)
        completionHandler(true)
    }
}

// MARK: - Shortcuts

/// An app on a computer, as the Shortcuts app lists it.
struct RemoteAppEntity: AppEntity {
    static let typeDisplayRepresentation: TypeDisplayRepresentation = "电脑上的应用"
    static let defaultQuery = RemoteAppQuery()

    var id: String
    var link: RemoteAppLink

    init(_ link: RemoteAppLink) {
        id = link.id
        self.link = link
    }

    var displayRepresentation: DisplayRepresentation {
        DisplayRepresentation(title: "\(link.appName)", subtitle: "\(link.hostName)")
    }
}

struct RemoteAppQuery: EntityQuery {
    func entities(for identifiers: [String]) async throws -> [RemoteAppEntity] {
        RecentApps.load().filter { identifiers.contains($0.id) }.map(RemoteAppEntity.init)
    }

    func suggestedEntities() async throws -> [RemoteAppEntity] {
        RecentApps.load().map(RemoteAppEntity.init)
    }
}

/// Opens one app of a computer full screen. Added to the home screen from Shortcuts, it's an icon
/// that goes straight into, say, QQ on the Mac.
struct OpenRemoteAppIntent: AppIntent {
    static let title: LocalizedStringResource = "打开电脑上的应用"
    static let description = IntentDescription("连上电脑，直接全屏打开这个应用的窗口。")
    static let openAppWhenRun = true

    @Parameter(title: "应用")
    var app: RemoteAppEntity

    @MainActor
    func perform() async throws -> some IntentResult {
        AppLinkInbox.shared.link = app.link
        return .result()
    }
}

struct AnyRemoteShortcuts: AppShortcutsProvider {
    static var appShortcuts: [AppShortcut] {
        AppShortcut(
            intent: OpenRemoteAppIntent(),
            phrases: ["用 \(.applicationName) 打开电脑上的应用", "Open a computer app in \(.applicationName)"],
            shortTitle: "打开电脑上的应用",
            systemImageName: "macwindow"
        )
    }
}
