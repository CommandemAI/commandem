import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Contracts for the live-value bridge (the field-day wedge fix): the pane
/// gets the box's value only once it matches the pane's identity, and the
/// identity-only key really does ignore every volatile field.
final class PaneLiveValueTests: XCTestCase {

    private func project(_ name: String, checkOK: Bool = true) -> CommandemProject {
        let obj: [String: Any] = ["name": name, "working_dir": "/tmp/\(name)",
                                  "check_ok": checkOK, "bucket": "active"]
        let data = try! JSONSerialization.data(withJSONObject: obj)
        return try! JSONDecoder().decode(CommandemProject.self, from: data)
    }

    func testLiveValuePrefersBoxOnceIdentityMatches() {
        let initial = project("alpha")
        let fresher = project("alpha", checkOK: false)
        XCTAssertEqual(PaneRoot<Text>.liveValue(boxed: fresher, initial: initial).checkOK,
                       false, "a caught-up box delivers the live value")
    }

    func testLiveValueFallsBackAcrossAProjectSwitch() {
        let initial = project("beta")
        let stale = project("alpha")
        XCTAssertEqual(PaneRoot<Text>.liveValue(boxed: stale, initial: initial).name,
                       "beta", "a box still holding the PREVIOUS project must not leak into the new pane")
        let unseeded: CommandemProject? = nil
        XCTAssertEqual(PaneRoot<Text>.liveValue(boxed: unseeded, initial: initial).name,
                       "beta", "an unseeded box falls back to the captured initial")
    }
    // The write gate: the box updates exactly when the OLD volatile key would
    // have remounted -- and never on tick-only churn (the census regression
    // the first version of this fix shipped and caught).
    func testDisplayDeltaIgnoresTickChurn() {
        let a = project("alpha")
        var obj: [String: Any] = ["name": "alpha", "working_dir": "/tmp/alpha",
                                  "check_ok": true, "bucket": "active",
                                  "running_elapsed": "42s",
                                  "last_action_summary": "edited a file"]
        let data = try! JSONSerialization.data(withJSONObject: obj)
        let ticked = try! JSONDecoder().decode(CommandemProject.self, from: data)
        XCTAssertFalse(CommandemWindowView.paneDisplayDelta(a, ticked),
                       "elapsed/summary churn must not write the box")
        XCTAssertTrue(CommandemWindowView.paneDisplayDelta(a, project("alpha", checkOK: false)),
                      "a check flip must write the box (the pane displays it)")
        let none: CommandemProject? = nil
        XCTAssertTrue(CommandemWindowView.paneDisplayDelta(none, a))
        XCTAssertFalse(CommandemWindowView.paneDisplayDelta(none, none))
    }

    func testResolutionMemoRemountsOnlyOnFirstResolution() {
        let memo = PaneResolutionMemo()
        XCTAssertFalse(memo.component(project: "alpha", isResolved: false),
                       "a restored selection before the first snapshot starts unresolved")
        XCTAssertTrue(memo.component(project: "alpha", isResolved: true),
                      "the first project snapshot must replace the frozen placeholder")
        XCTAssertTrue(memo.component(project: "alpha", isResolved: false),
                      "a later transient omission must not remount or blank the pane")
        XCTAssertFalse(memo.component(project: "beta", isResolved: false),
                       "resolution state is scoped to the declared project")
        XCTAssertFalse(memo.component(project: nil, isResolved: true))
    }

    // ChatIdentityMemo: the creation-echo de-remount (field wedges 27+,
    // 2026-08-13). The key component must NOT change when the pane's first
    // visit creates the chat (nil -> instance) -- that flip remounted the
    // freshly populated pane seconds after every switch and drove the
    // freeze-restart loop -- while a genuine instance REPLACEMENT (the
    // 2026-08-09 blank-transcript backstop) must still change it, even
    // through an intervening eviction.

    private final class Dummy {}

    func testChatMemoCreationEchoDoesNotBump() {
        let memo = ChatIdentityMemo()
        let id1 = ObjectIdentifier(Dummy())
        let g0 = memo.component(project: "alpha", id: nil) // switch: no chat yet
        XCTAssertEqual(memo.component(project: "alpha", id: id1), g0, """
            the nil -> instance CREATION echo bumped the generation: the pane \
            would remount seconds after every first-visit switch (the \
            2026-08-13 freeze-restart loop)
            """)
        XCTAssertEqual(memo.component(project: "alpha", id: id1), g0,
                       "a stable instance must keep the generation stable")
    }

    func testChatMemoReplacementBumps() {
        let memo = ChatIdentityMemo()
        let a = Dummy(), b = Dummy()
        let g0 = memo.component(project: "alpha", id: ObjectIdentifier(a))
        let g1 = memo.component(project: "alpha", id: ObjectIdentifier(b))
        XCTAssertGreaterThan(g1, g0, """
            a live instance REPLACEMENT must bump: without it the hosted pane \
            observes a dead object forever (blank transcript under a \
            populated session badge, 2026-08-09)
            """)
    }

    func testChatMemoReplacementThroughEvictionBumps() {
        let memo = ChatIdentityMemo()
        let a = Dummy(), b = Dummy()
        let g0 = memo.component(project: "alpha", id: ObjectIdentifier(a))
        _ = memo.component(project: "alpha", id: nil) // eviction while selected
        let g1 = memo.component(project: "alpha", id: ObjectIdentifier(b))
        XCTAssertGreaterThan(g1, g0,
                             "eviction then recreation IS a replacement; it must remount")
    }

    func testChatMemoTenureRestartIsFresh() {
        let memo = ChatIdentityMemo()
        let a = Dummy(), b = Dummy()
        let g0 = memo.component(project: "alpha", id: ObjectIdentifier(a))
        _ = memo.component(project: "beta", id: nil)  // switch away
        // Back to alpha, whose chat was reaped meanwhile and re-created: the
        // selection component already flips the key for the switch itself; a
        // generation bump here would re-introduce the delayed double remount.
        _ = memo.component(project: "alpha", id: nil)
        XCTAssertEqual(memo.component(project: "alpha", id: ObjectIdentifier(b)), g0, """
            re-creation after switching away and back must read as a fresh \
            tenure (no bump): the switch already remounted
            """)
    }

    // CompanionResolutionMemo: owner report 2026-10-29, "the resizable
    // sections like project news -- i drag to resize, then release and it
    // snaps back." CommandemStream's snapshot decode is deliberately LOSSY
    // per project, so a single tick can genuinely omit an otherwise-still-
    // registered project from `model.projects` (CommandemStream.swift's
    // StreamSnapshot init, "the good projects still render"). Without a
    // memo, roadmapCompanionProject's `model.projects.first(where:)` lookup
    // flips to nil on exactly that tick -- which remounts the companion
    // (a brand-new ResizableSectionsNativeView starting at its 50/50
    // default) until the next snapshot resolves again.

    func testCompanionMemoRetainsLastKnownProjectAcrossATransientMiss() {
        let alpha = project("alpha")
        XCTAssertEqual(CompanionResolutionMemo.resolve(
            selection: "alpha", projects: [alpha, project("beta")], retained: nil)?.name, "alpha",
            "sanity: a normal lookup resolves without retention")
        // The SAME tick the owner can hit: a lossy decode drops "alpha" from
        // THIS snapshot (e.g. its check/git fields hit a transient decode
        // issue) while "alpha" was the last project actually resolved.
        XCTAssertEqual(CompanionResolutionMemo.resolve(
            selection: "alpha", projects: [project("beta")], retained: alpha)?.name, "alpha",
            "a single-tick lossy-decode omission must not drop the companion -- "
            + "the bug mechanism this memo exists to close")
    }

    func testCompanionMemoNeverLeaksARetainedProjectAcrossARealSelectionChange() {
        let alpha = project("alpha")
        // Switched to "beta", which genuinely is not (yet, or ever) resolved,
        // while a stale "alpha" snapshot is still retained from before the
        // switch. The retained value must never leak across projects.
        XCTAssertNil(CompanionResolutionMemo.resolve(
            selection: "beta", projects: [], retained: alpha),
            "a retained snapshot for a DIFFERENT project must never surface here")
    }

    func testCompanionMemoFreshResolutionAlwaysWinsOverRetained() {
        let staleAlpha = project("alpha", checkOK: true)
        let freshAlpha = project("alpha", checkOK: false)
        XCTAssertEqual(CompanionResolutionMemo.resolve(
            selection: "alpha", projects: [freshAlpha], retained: staleAlpha)?.checkOK, false,
            "a tick that DOES resolve the project must use its current data, never the retained snapshot")
    }

    func testCompanionMemoStatefulWrapperTracksSelectionAndClearsOnNil() {
        let memo = CompanionResolutionMemo()
        let alpha = project("alpha")
        XCTAssertEqual(memo.project(selection: "alpha", projects: [alpha])?.name, "alpha")
        // The transient miss, driven through the stateful wrapper exactly as
        // roadmapCompanionProject calls it every render.
        XCTAssertEqual(memo.project(selection: "alpha", projects: [])?.name, "alpha",
                       "the wrapper must retain across its OWN prior successful resolution")
        XCTAssertNil(memo.project(selection: nil, projects: [alpha]),
                    "no selection at all must clear retention outright")
        XCTAssertNil(memo.project(selection: "alpha", projects: []),
                    "retention cleared by a nil selection must not resurrect on the next call")
    }

    // CompanionResolutionDiagnostics: the content-free instrument the
    // coordinator asked for (2026-10-29) to convict or refute the
    // lossy-decode hypothesis above with real counts rather than resting on
    // a plausible-but-unreproduced mechanism.
    func testCompanionDiagnosticsCountsFreshAndRetainedFallbackSeparately() {
        CompanionResolutionDiagnostics.resetForTesting()
        let memo = CompanionResolutionMemo()
        let alpha = project("alpha")
        _ = memo.project(selection: "alpha", projects: [alpha])
        XCTAssertEqual(CompanionResolutionDiagnostics.countsForTesting.fresh, 1)
        XCTAssertEqual(CompanionResolutionDiagnostics.countsForTesting.retainedFallback, 0)
        // The exact transient-miss tick the memo exists to paper over.
        _ = memo.project(selection: "alpha", projects: [])
        XCTAssertEqual(CompanionResolutionDiagnostics.countsForTesting.fresh, 1,
                       "a miss must not also count as a fresh resolution")
        XCTAssertEqual(CompanionResolutionDiagnostics.countsForTesting.retainedFallback, 1)
        // A genuine absence (no selection, or no retained match) must count
        // as neither -- it is not a fallback delivering a value.
        _ = memo.project(selection: nil, projects: [alpha])
        XCTAssertEqual(CompanionResolutionDiagnostics.countsForTesting.fresh, 1)
        XCTAssertEqual(CompanionResolutionDiagnostics.countsForTesting.retainedFallback, 1)
    }

}
