import XCTest

@testable import CommandemMenuBar

/// Decision table for the first-frame split reservation (see
/// LaunchPaneReservation). The prediction must mirror what the restore /
/// default / companion paths will actually do once data arrives -- an
/// over-eager reservation trades the launch jump for a collapse, which is the
/// regression, not the fix.
final class LaunchPaneReservationTests: XCTestCase {
    private func expect(lastSecondaryRaw: String = "",
                        companionExpected: String = "",
                        lastSelection: String = "",
                        defaultSecondPane: String = "roadmap",
                        dualPaneDefault: Bool = true,
                        roadmapCompanionHidden: Bool = false,
                        savedSecondaryTab: String? = nil) -> Bool {
        LaunchPaneReservation.expect(lastSecondaryRaw: lastSecondaryRaw,
                                     companionExpected: companionExpected,
                                     lastSelection: lastSelection,
                                     defaultSecondPane: defaultSecondPane,
                                     dualPaneDefault: dualPaneDefault,
                                     roadmapCompanionHidden: roadmapCompanionHidden,
                                     savedSecondaryTab: savedSecondaryTab)
    }

    func testFreshDefaultsReserveNothing() {
        XCTAssertFalse(expect())
    }

    func testFreshStoredPreferencesDefaultToFullProjectPane() {
        let suite = "LaunchPaneReservationTests.\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }
        defaults.set("alpha", forKey: "commandem.lastSelection")

        XCTAssertEqual(SecondPanePreference.defaultMode, "project")
        XCTAssertTrue(LaunchPaneReservation.expect(defaults: defaults),
                      "the first frame must reserve the default full-tabbed project pane")
    }

    func testCompanionExpectedForRestoredSelectionReserves() {
        XCTAssertTrue(expect(companionExpected: "alpha", lastSelection: "alpha"))
    }

    func testCompanionExpectedForDifferentSelectionDoesNot() {
        // The companion follows the selection; a prediction recorded for a
        // project we are not restoring says nothing about this launch.
        XCTAssertFalse(expect(companionExpected: "alpha", lastSelection: "beta"))
    }

    func testHiddenCompanionCancelsTheReservation() {
        // Hiding the companion in Settings between sessions must win over the
        // stale recording.
        XCTAssertFalse(expect(companionExpected: "alpha", lastSelection: "alpha",
                              roadmapCompanionHidden: true))
    }

    func testCrossProjectPinReserves() {
        // Mirrors restoreSecondaryContent: a saved two-project split survives
        // relaunch, so the split geometry is known at frame 1.
        XCTAssertTrue(expect(lastSecondaryRaw: PaneContent.project("beta").encoded,
                             lastSelection: "alpha"))
    }

    func testSameProjectChatReservesButOtherTabsDoNot() {
        // A pane-scoped chat is deliberate and restores FOLLOWING selection;
        // roadmap/diff retain the invisible-permanent-pin protection.
        let pin = PaneContent.project("alpha").encoded
        XCTAssertFalse(expect(lastSecondaryRaw: pin, companionExpected: "",
                              lastSelection: "alpha", roadmapCompanionHidden: true))
        XCTAssertFalse(expect(lastSecondaryRaw: pin, lastSelection: "alpha",
                              savedSecondaryTab: ProjectDetailView.Tab.diff.rawValue))
        XCTAssertTrue(expect(lastSecondaryRaw: pin, lastSelection: "alpha",
                             savedSecondaryTab: ProjectDetailView.Tab.chat.rawValue))
        XCTAssertTrue(expect(lastSecondaryRaw: pin, lastSelection: "alpha",
                             defaultSecondPane: "none"))
    }

    func testDualPaneAutoDefaultReservesForDiffAndProjectModes() {
        XCTAssertTrue(expect(lastSelection: "alpha", defaultSecondPane: "diff"))
        XCTAssertTrue(expect(lastSelection: "alpha", defaultSecondPane: "project"))
        // "roadmap" mode's auto-default is the companion, which is predicted
        // by companionExpected (toml presence is unknowable from prefs), and
        // "none" never auto-opens.
        XCTAssertFalse(expect(lastSelection: "alpha", defaultSecondPane: "none",
                              dualPaneDefault: true))
        XCTAssertFalse(expect(lastSelection: "alpha", defaultSecondPane: "diff",
                              dualPaneDefault: false))
    }

    func testAutoDefaultNeedsASelectionToRestore() {
        // No last selection -> the launch lands on home/no project; nothing
        // will auto-open a split, so reserving would paint a ghost forever.
        XCTAssertFalse(expect(defaultSecondPane: "diff"))
    }

    func testDefaultsPathReadsThePaneQualifiedSecondaryChatTab() {
        let suite = "LaunchPaneReservationTests.\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: suite)!
        defer { defaults.removePersistentDomain(forName: suite) }
        let paneKey = ChatRegistry.storageKey(for: "alpha", secondary: true)
        defaults.set(PaneContent.project("alpha").encoded,
                     forKey: "commandem.lastSecondary")
        defaults.set("alpha", forKey: "commandem.lastSelection")
        defaults.set(ProjectDetailView.Tab.chat.rawValue,
                     forKey: "commandem.tab.\(paneKey)")

        XCTAssertTrue(LaunchPaneReservation.expect(defaults: defaults),
                      "the first frame must reserve the split that restore will create")
    }
}
