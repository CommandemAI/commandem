import Foundation
import XCTest
@testable import CommandemMenuBar

/// Actual model receiving control. Raw Inbox truth is retained; only the
/// project navigation projection must resolve a workbench to its base.
/// NeedsYouSingleSourceTests is intentionally unchanged.
@MainActor
final class NeedsYouVisibleBaseProjectionReceivingTests: XCTestCase {
    private func withModel(_ body: (CommandemModel) throws -> Void) throws {
        let suite = "needsyou-base-receiver-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        let previousKnownProjects = TranscriptDoc.knownProjectNames
        TestPrefsOverride.active = defaults
        defer {
            TranscriptDoc.knownProjectNames = previousKnownProjects
            TestPrefsOverride.active = previous
            defaults.removePersistentDomain(forName: suite)
        }
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                                   synchronizeManifestPreferences: false)
        let rows: [[String: Any]] = [
            ["name":"Alpha", "working_dir":"/fixture/Alpha"],
            ["name":"Bravo", "working_dir":"/fixture/Bravo"],
            ["name":"Alpha-codex", "working_dir":"/fixture/worktrees/Alpha-codex", "tags":["agent-worktree"]],
            ["name":"QuietPinned", "working_dir":"/fixture/QuietPinned"],
        ]
        let bytes = try JSONSerialization.data(withJSONObject: ["event":"snapshot", "stale":false, "projects":rows])
        CommandemStream(model: model, diagnosticsSink: { _ in }).handle(line: bytes)
        guard model.projects.count == 4 else { return XCTFail("INSTRUMENT_INVALID: actual model did not receive all four registered projects") }
        model.needsYouStore.source = .next([
            .init(id:"fixture:alpha-1", source:"fixture", kind:"attention", project:"Alpha", reason:"fixture decision"),
            .init(id:"fixture:alpha-2", source:"fixture", kind:"stalled", project:"Alpha", reason:"fixture session"),
            .init(id:"fixture:bravo", source:"fixture", kind:"attention", project:"Bravo", reason:"fixture decision"),
            .init(id:"fixture:workbench", source:"fixture", kind:"attention", project:"Alpha-codex", reason:"fixture decision"),
            .init(id:"fixture:gone", source:"fixture", kind:"attention", project:"Gone", reason:"fixture decision"),
        ], failed: [], muted: 0, otherWorkspaces: 0)
        try body(model)
    }

    func testActualProjectNavigationFoldsWorkbenchIntoTheRegisteredBase() throws {
        try withModel { model in
            // Raw Inbox remains exactly five items across four original names.
            // A navigation projection must not silently delete this evidence.
            XCTAssertEqual(model.needsYou.itemCount, 5)
            XCTAssertEqual(model.needsYou.projectNames, ["Alpha", "Bravo", "Alpha-codex", "Gone"])
            let lane = try XCTUnwrap(model.projects.first { $0.name == "Alpha-codex" })
            XCTAssertEqual(SidebarTree.parent(of: lane, among: model.projects), "Alpha",
                           "INSTRUMENT_INVALID: this lane must have a proven registered base")
            XCTAssertEqual(model.needsYouProjects.map(\.name), ["Alpha", "Bravo"],
                           "Needs-you navigation must deduplicate lanes under their visible base; unregistered items remain in Inbox")
        }
    }
}
