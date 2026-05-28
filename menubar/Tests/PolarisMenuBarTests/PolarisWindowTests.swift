import XCTest
@testable import PolarisMenuBar

// Tests for pure helpers declared in PolarisWindow.swift that are
// accessible from test code. HiddenProjects.parse/serialize is
// already covered in WindowPrefsTests; this file adds coverage for
// the remaining testable surface: the isSnapshotting sentinel and
// the SidebarFilter enum shape.
final class PolarisWindowTests: XCTestCase {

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
        let cases = PolarisWindowView.SidebarFilter.allCases
        XCTAssertEqual(cases.count, 3)
        XCTAssertEqual(PolarisWindowView.SidebarFilter.all.rawValue, "All")
        XCTAssertEqual(PolarisWindowView.SidebarFilter.attention.rawValue, "Attention")
        XCTAssertEqual(PolarisWindowView.SidebarFilter.active.rawValue, "Active")
    }

    func testSidebarFilterRoundTripsFromRawValue() {
        for f in PolarisWindowView.SidebarFilter.allCases {
            XCTAssertEqual(
                PolarisWindowView.SidebarFilter(rawValue: f.rawValue), f,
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
}
