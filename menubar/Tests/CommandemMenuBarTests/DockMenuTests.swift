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
}
