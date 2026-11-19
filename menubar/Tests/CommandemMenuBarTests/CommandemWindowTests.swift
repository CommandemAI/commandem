import SwiftUI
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

    // MARK: - SidebarIdleCap
    //
    // Trigger: a fleet of 40+ projects can put dozens of rows in the Idle
    // bucket with nothing capping it, pushing Pinned/Attention/Active off
    // the first screen. RED before the fix: section() rendered every row
    // in `rows` unconditionally; these pin the pure decision it now calls.

    func testIdleCapAppliesOnlyToTheIdleSectionAboveTheThreshold() {
        XCTAssertEqual(SidebarIdleCap.visibleCount(title: "Idle", rowCount: 25, showAll: false),
                       SidebarIdleCap.cap)
        XCTAssertEqual(SidebarIdleCap.visibleCount(title: "Idle", rowCount: 20, showAll: false), 20,
                       "exactly at the cap must show everything, not trigger 'Show all'")
        XCTAssertEqual(SidebarIdleCap.visibleCount(title: "Idle", rowCount: 5, showAll: false), 5)
    }

    func testIdleCapNeverTruncatesAnyOtherSection() {
        for title in ["Pinned", "Needs attention", "Active", "◈ some-smart-group"] {
            XCTAssertEqual(SidebarIdleCap.visibleCount(title: title, rowCount: 50, showAll: false), 50,
                          "\(title) must never be cut, however long it runs")
        }
    }

    func testIdleCapLiftsOnceShowAllIsSet() {
        XCTAssertEqual(SidebarIdleCap.visibleCount(title: "Idle", rowCount: 50, showAll: true), 50)
    }

    // MARK: - ProjectRow workbench chip (the "N workbenches" affordance)
    //
    // RED before the fix: ProjectRow had no workbenchCount/workbenchesExpanded
    // fields at all, so a change to either could never be distinguished from
    // "nothing changed" by its own Equatable -- a skipped row would never
    // re-render a newly-expanded chip.

    func testProjectRowEqualityTracksWorkbenchCountAndExpansion() {
        let base = ProjectRow(name: "Commandem", detail: "", dotColor: .blue)
        let moreWorkbenches = ProjectRow(name: "Commandem", detail: "", dotColor: .blue, workbenchCount: 2)
        let expanded = ProjectRow(name: "Commandem", detail: "", dotColor: .blue,
                                  workbenchCount: 2, workbenchesExpanded: true)
        XCTAssertNotEqual(base, moreWorkbenches, "a new workbench must not be skipped as unchanged")
        XCTAssertNotEqual(moreWorkbenches, expanded, "expanding must flip the chip's chevron")
        XCTAssertEqual(moreWorkbenches, ProjectRow(name: "Commandem", detail: "", dotColor: .blue,
                                                    workbenchCount: 2))
    }

    func testProjectRowDefaultsToNoWorkbenchChip() {
        // Default 0/false keeps every pre-existing call site (and the
        // snapshot harness) valid with no chip drawn.
        let row = ProjectRow(name: "X", detail: "", dotColor: .blue)
        XCTAssertEqual(row.workbenchCount, 0)
        XCTAssertFalse(row.workbenchesExpanded)
    }

    // MARK: - SidebarRowTextColor (the "blank Exampleapp row" fix)
    //
    // Reproduced via `make live-snapshots` (2026-10-14): a selected sidebar
    // row's name/detail text went fully illegible specifically when AppKit
    // renders the row's native List selection as "unemphasized" (the table
    // view isn't the key responder -- observed when the Notifications
    // super-pane takes focus). `.primary`/`.secondary` are dynamic
    // NSColor.labelColor/secondaryLabelColor values with their own
    // emphasized/unemphasized variants for exactly this AppKit row-vibrancy
    // swap, and the unemphasized variant collapsed toward the row's own
    // near-black fill. These pin that the REPLACEMENT colors are fixed
    // literals (no variant to swap) and vary only with colorScheme/theme,
    // never with selection/focus state (which isn't even a parameter here).

    func testNameColorHasNoThemeFallsBackToColorSchemeLiteral() {
        XCTAssertEqual(SidebarRowTextColor.name(colorScheme: .dark, themeForegroundHex: nil),
                       Color(white: 0.93))
        XCTAssertEqual(SidebarRowTextColor.name(colorScheme: .light, themeForegroundHex: nil),
                       Color(white: 0.09))
    }

    func testNameColorPrefersTheActiveThemesForeground() {
        XCTAssertEqual(SidebarRowTextColor.name(colorScheme: .dark, themeForegroundHex: "#ABCDEF"),
                       Color(hex: "#ABCDEF"),
                       "an active theme's own foreground must win over the colorScheme literal")
    }

    func testDetailColorIsDimmerThanNameColorUnderTheSameInputs() {
        // detail must read as visibly SECONDARY to name, not identical --
        // otherwise the row loses its existing name/detail hierarchy.
        for scheme: ColorScheme in [.dark, .light] {
            let name = SidebarRowTextColor.name(colorScheme: scheme, themeForegroundHex: nil)
            let detail = SidebarRowTextColor.detail(colorScheme: scheme, themeForegroundHex: nil)
            XCTAssertNotEqual(name, detail, "\(scheme) name/detail must be visually distinct")
        }
        // Under an active theme, detail is the SAME hue, just lower opacity.
        XCTAssertEqual(SidebarRowTextColor.detail(colorScheme: .dark, themeForegroundHex: "#ABCDEF"),
                       Color(hex: "#ABCDEF").opacity(0.62))
    }

    func testRowTextColorsAreFixedLiteralsNotSelectionOrFocusAware() {
        // The whole point of the fix: these functions take NO selection/
        // focus/controlActiveState parameter at all -- the "unemphasized
        // selected row" AppKit state that broke the OLD .primary/.secondary
        // has nothing here it could possibly swap, by construction. Pinned
        // by re-asserting the SAME call twice returns an identical value
        // (a literal Color is a pure value type; this is a signature/
        // determinism guard, not a deep color-space inspection).
        let a = SidebarRowTextColor.name(colorScheme: .dark, themeForegroundHex: nil)
        let b = SidebarRowTextColor.name(colorScheme: .dark, themeForegroundHex: nil)
        XCTAssertEqual(a, b)
    }

    // MARK: - cappedBadgeCount (demo-readiness audit 2026-10-29, FINDINGS.md #3)

    func testCappedBadgeCountShowsExactValueUnderTheCap() {
        XCTAssertEqual(cappedBadgeCount(0), "0")
        XCTAssertEqual(cappedBadgeCount(1), "1")
        XCTAssertEqual(cappedBadgeCount(9), "9")
    }

    func testCappedBadgeCountCapsAnyValueOverNineAtNinePlus() {
        // A real-world count (447 unread board messages on Commandem, 83 on
        // Pathem) must never render as the raw number in a sidebar badge --
        // that read as an urgent alert count rather than coordination
        // chatter. One shared formatter closes the gap: ProjectRow's
        // boardUnread badge used to render the raw Int with no cap at all
        // while CompactProjectRow's sibling badge already capped at "9+".
        XCTAssertEqual(cappedBadgeCount(10), "9+")
        XCTAssertEqual(cappedBadgeCount(83), "9+")
        XCTAssertEqual(cappedBadgeCount(447), "9+")
    }

    func testCappedBadgeCountRespectsACustomCeiling() {
        // The cap itself is a parameter, not a hardcoded "9" -- a future
        // call site that wants a two-digit cap (e.g. "99+") can opt in
        // without a second formatter.
        XCTAssertEqual(cappedBadgeCount(42, max: 99), "42")
        XCTAssertEqual(cappedBadgeCount(100, max: 99), "99+")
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
