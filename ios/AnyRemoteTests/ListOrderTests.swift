import XCTest
@testable import AnyRemote

// The same cases as the Android app's ListOrderTest.kt.
final class ListOrderTests: XCTestCase {
    @MainActor func testGroupingMenuOnlyChangesWithItsVisibleOptions() {
        func menu(_ mode: WorkspaceGroupBy = .custom, urgent: Bool = true, canSelect: Bool = true) -> WorkspaceGroupingMenu {
            WorkspaceGroupingMenu(grouping: mode, showUrgent: urgent, canSelect: canSelect,
                                  setGrouping: { _ in }, setUrgent: { _ in }, arrange: {})
        }
        let shown = menu()
        // Each snapshot supplies new closures, even if the menu is still the same.
        XCTAssertEqual(shown, menu())
        XCTAssertNotEqual(shown, menu(.byComputer))
        XCTAssertNotEqual(shown, menu(urgent: false))
        XCTAssertNotEqual(shown, menu(canSelect: false))
    }

    func testWorkspaceDeleteSkipsLiveTerminalsAndKeepsHostIdentity() throws {
        let session = try JSONDecoder().decode(TermSession.self, from: Data(#"{"session_id":"s","title":"Job","running":true}"#.utf8))
        let live = WorkspaceItem.liveTerminal(session, hostID: "a", hostName: "Mac")
        let computer = Computer(id: "b", name: "PC", reach: .offline)
        let link = RemoteAppLink(hostID: "b", hostName: "PC", appID: "notes", appName: "Notes")
        let plan = WorkspaceDeletePlan([
            live, .savedTerminal(SavedTerminal(id: "s", name: "Shell"), computer: computer),
            .pinnedApp(link, computer: computer),
            .liveApp(AppEntry(id: "notes", name: "Notes"), hostID: "a", hostName: "Mac"),
        ])
        XCTAssertEqual(plan.count, 3)
        XCTAssertEqual(plan.skipped, 1)
        XCTAssertEqual(plan.apps.map(\.id), ["b/notes", "a/notes"])
        XCTAssertEqual(plan.terminals.map(\.host), ["b"])
        XCTAssertEqual(plan.terminals.map(\.id), ["s"])
        XCTAssertEqual(WorkspaceDeletePlan([live]).count, 0)
    }

    func testWorkspaceMovesAppsAndTerminalsTogetherAndUngroupsOnlyPickedItems() {
        let app = "app:a:notes", other = "app:b:notes"
        let terminal = WorkspaceLayout.terminalID("shell", host: "b")
        let before = [app: "原分组", other: "保留"]
        let moved = WorkspaceLayout.assigning([app, terminal], to: "工作", in: before)
        XCTAssertEqual(moved, [app: "工作", terminal: "工作", other: "保留"])
        XCTAssertEqual(WorkspaceLayout.assigning([terminal, app], to: nil, in: moved), [other: "保留"])
    }

    func testWorkspaceReorderingPreservesOtherSectionsAndOfflineItems() {
        let order = ["a", "other", "b", "offline", "c"]
        XCTAssertEqual(WorkspaceLayout.moving(["a", "b", "c"], from: IndexSet(integer: 2), to: 0, in: order),
                       ["c", "other", "a", "offline", "b"])
    }

    func testWorkspaceKeepsTerminalGroupAcrossConnections() {
        let key = WorkspaceLayout.terminalID("1", host: "a")
        let other = WorkspaceLayout.terminalID("1", host: "b")
        let aliases = ["term:1": key]
        XCTAssertEqual(WorkspaceLayout.groups(["term:1": "开发", other: "测试"], aliases: aliases),
                       [key: "开发", other: "测试"])
        XCTAssertEqual(WorkspaceLayout.groups(["term:1": "旧", key: "新"], aliases: aliases), [key: "新"])
    }

    func testSwipeRemovalSurvivesLastPinAndIsScopedToComputer() {
        var removed = "[]", pins = "[]"
        let a = RemoteAppLink(hostID: "a", hostName: "Mac", appID: "notes", appName: "Notes")
        let b = RemoteAppLink(hostID: "b", hostName: "PC", appID: "notes", appName: "Notes")
        PinnedApps.toggle(&pins, a)
        WorkspaceRemovedApps.set(true, a, in: &removed)
        PinnedApps.remove(&pins, a)
        XCTAssertTrue(PinnedApps.decode(pins).isEmpty)
        XCTAssertEqual(WorkspaceRemovedApps.ids(removed), [a.id])
        WorkspaceRemovedApps.set(true, b, in: &removed)
        WorkspaceRemovedApps.set(false, a, in: &removed)
        XCTAssertEqual(WorkspaceRemovedApps.ids(removed), [b.id])
    }

    func testDraggedOnesComeFirstAndTheRestAsTheyCame() {
        XCTAssertEqual(ManualOrder.apply(["a", "b", "c", "d"], ["d", "gone", "b"], id: { $0 }), ["d", "b", "a", "c"])
        XCTAssertEqual(ManualOrder.apply(["a", "b"], [], id: { $0 }), ["a", "b"])
    }

    func testKeepingAListLeavesTheOthersAndTheOnesNotShown() {
        var raw = ""
        ManualOrder.keep(&raw, list: "windows:1", shown: ["x", "y", "z"])
        ManualOrder.keep(&raw, list: "windows:2", shown: ["q"])
        ManualOrder.keep(&raw, list: "windows:1", shown: ["z", "x"]) // y is closed now
        XCTAssertEqual(ManualOrder.decode(raw), ["windows:1": ["z", "x", "y"], "windows:2": ["q"]])
    }

    func testOnlySoManyPlacesAreKept() {
        var raw = ""
        ManualOrder.keep(&raw, list: "terminals:1", shown: (0..<100).map(String.init))
        XCTAssertEqual(ManualOrder.decode(raw)["terminals:1"]?.count, ManualOrder.limit)
    }

    private func folder(_ path: String, home: String, _ entries: String = "[]") -> RemoteFolder {
        try! JSONDecoder().decode(RemoteFolder.self, from: JSONSerialization.data(withJSONObject: [
            "path": path, "home": home, "entries": JSONSerialization.jsonObject(with: Data(entries.utf8)),
        ]))
    }

    private let entries = """
    [{"name":"b.txt","size":5,"mod_time":30},{"name":"a10.txt","size":9,"mod_time":10},{"name":"a2.txt","size":1,"mod_time":20},
     {"name":"old","dir":true,"mod_time":1},{"name":"new","dir":true,"mod_time":2},{"name":".x","size":1,"mod_time":99,"hidden":true}]
    """

    func testFoldersComeFirstInEveryOrder() {
        let f = folder("/", home: "/Users/me", entries)
        func names(_ s: FileSort, hidden: Bool = false, _ q: String = "") -> [String] { f.shown(s, hidden: hidden, query: q).map(\.name) }
        XCTAssertEqual(names(.time), ["new", "old", "b.txt", "a2.txt", "a10.txt"])
        XCTAssertEqual(names(.name), ["new", "old", "a2.txt", "a10.txt", "b.txt"])
        XCTAssertEqual(names(.size), ["new", "old", "a10.txt", "b.txt", "a2.txt"])
        XCTAssertEqual(names(.time, hidden: true).dropFirst(2).first, ".x")
        XCTAssertEqual(names(.name, " A"), ["a2.txt", "a10.txt"])
    }

    func testThePathIsFoldersToGoBackTo() {
        func crumbs(_ path: String, _ home: String) -> [String] { folder(path, home: home).crumbs.map { "\($0.name)=\($0.path)" } }
        XCTAssertEqual(crumbs("/Users/me", "/Users/me"), ["主目录=/Users/me"])
        XCTAssertEqual(crumbs("/Users/me/Downloads/a", "/Users/me"), ["主目录=/Users/me", "Downloads=/Users/me/Downloads", "a=/Users/me/Downloads/a"])
        XCTAssertEqual(crumbs("/Users/mei", "/Users/me"), ["/=/", "Users=/Users", "mei=/Users/mei"])
        XCTAssertEqual(crumbs("/", "/Users/me"), ["/=/"])
        XCTAssertEqual(crumbs("C:\\Users\\me\\Desktop", "C:\\Users\\me"), ["主目录=C:\\Users\\me", "Desktop=C:\\Users\\me\\Desktop"])
        XCTAssertEqual(crumbs("D:\\work", "C:\\Users\\me"), ["D:=D:\\", "work=D:\\work"])
    }
}
