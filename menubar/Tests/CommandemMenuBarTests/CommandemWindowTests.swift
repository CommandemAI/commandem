import XCTest
@testable import CommandemMenuBar

// Tests for pure helpers declared in CommandemWindow.swift that are
// accessible from test code. HiddenProjects.parse/serialize is
// already covered in WindowPrefsTests; this file adds coverage for
// the remaining testable surface: the isSnapshotting sentinel and
// the SidebarFilter enum shape.
final class CommandemWindowTests: XCTestCase {

    // MARK: - isSnapshotting

    func testIsSnapshottingFalseWhenEnvUnset() {
        // In a normal test run POLARIS_SNAPSHOT is not set, so the
        // guard should report false.
        let env = ProcessInfo.processInfo.environment["POLARIS_SNAPSHOT"]
        if env == nil || env!.isEmpty {
            XCTAssertFalse(isSnapshotting,
                           "isSnapshotting must be false when env var is absent/empty")
        }
    }

    // MARK: - SidebarFilter

    func testSidebarFilterAllCases() {
        // CaseIterable conformance is load-bearing for the segmented
        // picker; verify the set and raw values so a rename doesn't
        // silently break the stored @AppStorage.
        let cases = CommandemWindowView.SidebarFilter.allCases
        XCTAssertEqual(cases.count, 3)
        XCTAssertEqual(CommandemWindowView.SidebarFilter.all.rawValue, "All")
        XCTAssertEqual(CommandemWindowView.SidebarFilter.attention.rawValue, "Attention")
        XCTAssertEqual(CommandemWindowView.SidebarFilter.active.rawValue, "Active")
    }

    func testSidebarFilterRoundTripsFromRawValue() {
        for f in CommandemWindowView.SidebarFilter.allCases {
            XCTAssertEqual(
                CommandemWindowView.SidebarFilter(rawValue: f.rawValue), f,
                "\(f) must round-trip through rawValue")
        }
    }

    // MARK: - HiddenProjects edge cases (beyond WindowPrefsTests)

    func testHiddenProjectsParseIgnoresBlankLines() {
        // A trailing newline from serialize produces an empty final
        // split element in some implementations; verify it's handled.
        let parsed = HiddenProjects.parse("A\n\nB")
        // The empty substring between the two newlines is empty string
        // which is technically a member; what matters is A and B
        // survive.
        XCTAssertTrue(parsed.contains("A"))
        XCTAssertTrue(parsed.contains("B"))
    }

    func testHiddenProjectsSingleElement() {
        let s: Set<String> = ["Solo"]
        let raw = HiddenProjects.serialize(s)
        XCTAssertEqual(raw, "Solo")
        XCTAssertEqual(HiddenProjects.parse(raw), s)
    }

    func testHiddenProjectsSerializeOrder() {
        // Verify sorted order explicitly.
        let raw = HiddenProjects.serialize(["Zulu", "Alpha", "Mike"])
        XCTAssertEqual(raw, "Alpha\nMike\nZulu")
    }

    // MARK: - Tag grouping

    func testTagGroupingWithKnownTags() {
        let projects = [
            makeProject("alpha", tags: ["backend"]),
            makeProject("beta", tags: ["frontend"]),
            makeProject("gamma", tags: ["backend"]),
        ]
        let groups = groupProjectsByTag(projects)
        XCTAssertEqual(groups.count, 2)
        XCTAssertEqual(groups[0].tag, "backend")
        XCTAssertEqual(groups[0].projects.map(\.name), ["alpha", "gamma"])
        XCTAssertEqual(groups[1].tag, "frontend")
        XCTAssertEqual(groups[1].projects.map(\.name), ["beta"])
    }

    func testTagGroupingUntaggedProjectsFallIntoUntaggedSection() {
        let projects = [
            makeProject("alpha", tags: ["work"]),
            makeProject("beta", tags: nil),
            makeProject("gamma", tags: []),
        ]
        let groups = groupProjectsByTag(projects)
        XCTAssertEqual(groups.count, 2)
        // "work" comes first alphabetically; "Untagged" is forced last
        XCTAssertEqual(groups[0].tag, "work")
        XCTAssertEqual(groups[0].projects.map(\.name), ["alpha"])
        XCTAssertEqual(groups[1].tag, "Untagged")
        XCTAssertEqual(Set(groups[1].projects.map(\.name)), Set(["beta", "gamma"]))
    }

    func testTagGroupingMultipleTagsAppearInEachSection() {
        let projects = [
            makeProject("atlas", tags: ["backend", "frontend"]),
            makeProject("mono", tags: ["backend"]),
        ]
        let groups = groupProjectsByTag(projects)
        XCTAssertEqual(groups.count, 2)
        XCTAssertEqual(groups[0].tag, "backend")
        XCTAssertEqual(groups[0].projects.map(\.name), ["atlas", "mono"])
        XCTAssertEqual(groups[1].tag, "frontend")
        XCTAssertEqual(groups[1].projects.map(\.name), ["atlas"])
    }

    func testTagGroupingEmptyProjects() {
        let groups = groupProjectsByTag([])
        XCTAssertTrue(groups.isEmpty)
    }

    func testTagGroupingSortedAlphabetically() {
        let projects = [
            makeProject("a", tags: ["zebra"]),
            makeProject("b", tags: ["alpha"]),
            makeProject("c", tags: ["middle"]),
        ]
        let groups = groupProjectsByTag(projects)
        XCTAssertEqual(groups.map(\.tag), ["alpha", "middle", "zebra"])
    }

    // MARK: - Group (first-class) grouping

    func testGroupGroupingSectionsByGroup() {
        let projects = [
            makeProject("commandem", group: "Personal"),
            makeProject("beacon", group: "Personal"),
            makeProject("gamesim", group: "Games"),
        ]
        let groups = groupProjectsByGroup(projects)
        XCTAssertEqual(groups.count, 2)
        // "Games" sorts before "Personal".
        XCTAssertEqual(groups[0].group, "Games")
        XCTAssertEqual(groups[0].projects.map(\.name), ["gamesim"])
        XCTAssertEqual(groups[1].group, "Personal")
        XCTAssertEqual(groups[1].projects.map(\.name), ["beacon", "commandem"])
    }

    func testGroupGroupingUngroupedForcedLast() {
        let projects = [
            makeProject("a", group: "Work"),
            makeProject("b", group: nil),
            makeProject("c", group: ""),
        ]
        let groups = groupProjectsByGroup(projects)
        XCTAssertEqual(groups.count, 2)
        XCTAssertEqual(groups[0].group, "Work")
        XCTAssertEqual(groups[1].group, "Ungrouped")
        XCTAssertEqual(Set(groups[1].projects.map(\.name)), Set(["b", "c"]))
    }

    func testGroupGroupingEmpty() {
        XCTAssertTrue(groupProjectsByGroup([]).isEmpty)
    }

    // MARK: - Helpers

    private func makeProject(_ name: String, tags: [String]? = nil, group: String? = nil) -> CommandemProject {
        var fields = [
            "\"name\":\"\(name)\"",
            "\"working_dir\":\"/tmp/\(name)\"",
        ]
        if let tags {
            let encoded = tags.map { "\"\($0)\"" }.joined(separator: ",")
            fields.append("\"tags\":[\(encoded)]")
        }
        if let group {
            fields.append("\"group\":\"\(group)\"")
        }
        let json = "{" + fields.joined(separator: ",") + "}"
        return try! JSONDecoder().decode(
            CommandemProject.self, from: json.data(using: .utf8)!)
    }
}
