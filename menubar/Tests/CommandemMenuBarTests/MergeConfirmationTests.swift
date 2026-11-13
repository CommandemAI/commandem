import XCTest
@testable import CommandemMenuBar

/// Review & Merge asks before merging unless the owner chose "Don't ask again".
/// Every test uses its own throwaway UserDefaults suite; nothing touches the
/// real app preferences.
@MainActor
final class MergeConfirmationTests: XCTestCase {
    private func freshDefaults() -> UserDefaults {
        let name = "merge-confirm-tests-\(UUID().uuidString)"
        let d = ScratchDefaults(suiteName: name)!
        addTeardownBlock { d.removePersistentDomain(forName: name) }
        return d
    }

    func testAsksByDefault() {
        let flow = BranchMergeConfirmation(defaults: freshDefaults())
        XCTAssertFalse(flow.runsWithoutAsking)
        flow.ask(project: "Commandem", branch: "agent/x", target: "main", dir: "/tmp/r")
        XCTAssertEqual(flow.pending?.question, "Merge agent/x into main in Commandem?")
    }

    func testCancelNeitherMergesNorRemembers() {
        let d = freshDefaults()
        let flow = BranchMergeConfirmation(defaults: d)
        flow.ask(project: "P", branch: "b", target: "main", dir: "/tmp/r")
        flow.cancel()
        XCTAssertNil(flow.pending)
        XCTAssertFalse(flow.runsWithoutAsking, "Cancel must never set the preference")
        XCTAssertNil(d.object(forKey: BranchMergePrefs.skipConfirmKey))
    }

    func testMergeWithoutTheToggleMergesOnceAndDoesNotRemember() throws {
        let flow = BranchMergeConfirmation(defaults: freshDefaults())
        flow.ask(project: "P", branch: "b", target: "main", dir: "/tmp/r")
        let p = try XCTUnwrap(flow.confirm(remember: false))
        XCTAssertEqual(p.branch, "b")
        XCTAssertNil(flow.pending)
        XCTAssertFalse(flow.runsWithoutAsking, "a plain Merge asks again next time")
    }

    func testMergeWithTheToggleRemembersAndTheNextMergeRunsWithoutPrompting() throws {
        let d = freshDefaults()
        let flow = BranchMergeConfirmation(defaults: d)
        flow.ask(project: "P", branch: "b", target: "main", dir: "/tmp/r")
        _ = try XCTUnwrap(flow.confirm(remember: true))
        XCTAssertTrue(flow.runsWithoutAsking)
        // A new flow object (a new pane open) reads the stored preference.
        XCTAssertTrue(BranchMergeConfirmation(defaults: d).runsWithoutAsking)
    }

    func testMergeRunsExactlyTheSameArgvAsBefore() {
        XCTAssertEqual(BranchReviewView.mergeArguments(branch: "agent/x"), ["merge", "--no-edit", "agent/x"])
    }

    func testSettingsRowReEnablesTheConfirmation() {
        let d = freshDefaults()
        BranchMergePrefs.rememberSkip(d)
        XCTAssertTrue(BranchMergePrefs.skipsConfirmation(d))
        BranchMergePrefs.askAgain(d)        // what the Settings toggle does when switched on
        XCTAssertFalse(BranchMergePrefs.skipsConfirmation(d))
        XCTAssertFalse(BranchMergeConfirmation(defaults: d).runsWithoutAsking)
    }

    func testSettingsResetClearsTheRememberedChoice() throws {
        XCTAssertTrue(SettingsWindowView.resettableKeys.contains(BranchMergePrefs.skipConfirmKey))
        XCTAssertFalse(SettingsWindowView.resetKeepKeys.contains(BranchMergePrefs.skipConfirmKey))
        // Reset removes every resettable key from defaults; do the same to a suite.
        let d = freshDefaults()
        BranchMergePrefs.rememberSkip(d)
        for key in SettingsWindowView.resettableKeys { d.removeObject(forKey: key) }
        XCTAssertFalse(BranchMergePrefs.skipsConfirmation(d))
    }

    func testSettingsHasTheRowAndRowsDoNotSubscribeToDefaults() throws {
        func read(_ n: String) throws -> String {
            let url = URL(fileURLWithPath: #filePath)
                .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
                .appendingPathComponent("Sources/CommandemMenuBar/\(n)")
            return try String(contentsOf: url, encoding: .utf8)
        }
        XCTAssertTrue(try read("SettingsWindow.swift").contains("Ask before merging an agent branch"))
        let review = try read("BranchReviewDialog.swift")
        XCTAssertFalse(review.contains("@AppStorage"), "the pane and its rows read the pref at click time")
    }
}
