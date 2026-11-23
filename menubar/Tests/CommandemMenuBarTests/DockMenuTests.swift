import XCTest

@testable import CommandemMenuBar

// DockMenuTests pins the Dock context menu's ordering: attention first
// (urgency descending), then active alphabetical, idle omitted, capped.
final class DockMenuTests: XCTestCase {

    private func proj(_ name: String, bucket: String?, urgency: Int? = nil) throws -> CommandemProject {
        var dict: [String: Any] = ["name": name, "working_dir": "/tmp/\(name)"]
        if let bucket { dict["bucket"] = bucket }
        if let urgency { dict["urgency"] = urgency }
        let data = try JSONSerialization.data(withJSONObject: dict)
        return try JSONDecoder().decode(CommandemProject.self, from: data)
    }

    func testOrderingAttentionFirstByUrgency() throws {
        let projects = [
            try proj("idle-z", bucket: "quiet"),
            try proj("active-b", bucket: "active"),
            try proj("hot-low", bucket: "attention", urgency: 10),
            try proj("active-a", bucket: "active"),
            try proj("hot-high", bucket: "attention", urgency: 90),
            try proj("no-bucket", bucket: nil),
        ]
        let entries = SnapshotDelegate.dockMenuEntries(projects)
        XCTAssertEqual(entries.map(\.name), ["hot-high", "hot-low", "active-a", "active-b"],
                       "attention by urgency desc, then active alphabetical; idle/no-bucket omitted")
        XCTAssertEqual(entries.map(\.attention), [true, true, false, false])
    }

    func testCapBounds() throws {
        var projects: [CommandemProject] = []
        for i in 0..<20 {
            projects.append(try proj(String(format: "p%02d", i), bucket: "attention", urgency: i))
        }
        XCTAssertEqual(SnapshotDelegate.dockMenuEntries(projects, cap: 12).count, 12)
    }

    func testEmptyProjects() {
        XCTAssertTrue(SnapshotDelegate.dockMenuEntries([]).isEmpty)
    }

    func testLoadoutEntriesPreserveOrderAndActiveSelection() {
        let loadouts = [
            WorkMode(id: "focus", name: "Focus"),
            WorkMode(id: "review", name: "Release Review"),
        ]
        let entries = SnapshotDelegate.dockLoadoutEntries(loadouts, activeID: "review")
        XCTAssertEqual(entries.map(\.id), ["focus", "review"])
        XCTAssertEqual(entries.map(\.name), ["Focus", "Release Review"])
        XCTAssertEqual(entries.map(\.active), [false, true])
    }

    @MainActor
    func testDockMenuExposesOperationalSwitchingAndConfiguration() throws {
        let delegate = SnapshotDelegate()
        let model = CommandemModel()
        SnapshotDelegate.dockModel = model
        defer { SnapshotDelegate.dockModel = nil }
        let menu = try XCTUnwrap(delegate.applicationDockMenu(NSApplication.shared))

        XCTAssertNotNil(menu.items.first(where: { $0.title.hasPrefix("Notifications") }))
        let profiles = try XCTUnwrap(menu.item(withTitle: "Accounts")?.submenu)
        XCTAssertEqual(profiles.items.filter { $0.submenu != nil }.map(\.title),
                       ["Claude", "Codex", "Antigravity", "Gemini", "Grok Build (experimental)", "Copilot CLI (ACP, preview)"])
        // The new default order must keep Gemini available and preserve both providers' routing.
        let antigravity = try XCTUnwrap(profiles.item(withTitle: "Antigravity")?.submenu?.items.first)
        let gemini = try XCTUnwrap(profiles.item(withTitle: "Gemini")?.submenu?.items.first)
        XCTAssertEqual((antigravity.representedObject as? [String])?.first, "antigravity")
        XCTAssertEqual((gemini.representedObject as? [String])?.first, "gemini")
        XCTAssertNotNil(profiles.item(withTitle: "Manage accounts…"))

        let loadouts = try XCTUnwrap(menu.item(withTitle: "Loadouts")?.submenu)
        for builtIn in WorkModeStore.builtIns {
            XCTAssertNotNil(loadouts.item(withTitle: builtIn.name))
        }
        XCTAssertNotNil(loadouts.item(withTitle: "Manage Loadouts…"))
        let privacy = try XCTUnwrap(menu.item(withTitle: "Privacy Mode")?.submenu)
        XCTAssertNotNil(privacy.item(withTitle: "Standard"))
        XCTAssertNotNil(privacy.item(withTitle: "Incognito"))
        XCTAssertNotNil(privacy.item(withTitle: "Strict Privacy"))
        XCTAssertNotNil(privacy.item(withTitle: "Privacy Settings…"))
        XCTAssertNotNil(menu.item(withTitle: "Open Commandem Window"))
    }
}
