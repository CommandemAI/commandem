import XCTest
import SwiftUI
import AppKit
@testable import CommandemMenuBar

// Owner report (2026-10-12, repeated): "the tray mood icons still aren't
// working" / "tray and dock icons don't update to reflect activity" -- STILL
// true after c53b8314, which fixed one narrow coalescing edge case (a mood
// that flaps away-and-back within MascotDock's 3s minGap window) but, by its
// own commit message, was "not live-reproduced" and shipped with no test on
// the actual MascotDock.apply mechanism, let alone the SwiftUI wiring that
// calls it.
//
// These tests separate the two things that have to BOTH work for the Dock
// icon to track live state:
//   1. MascotExpr.from / bearMood -- pure mood selection (not expected to
//      fail; it locks the contract the mechanism test below depends on).
//   2. MenuBarLabel's body ACTUALLY re-running and calling MascotDock.apply
//      when the live model changes -- the real end-to-end mechanism, which
//      c53b8314 never exercised. MenuBarLabel is hosted off-screen the same
//      way ActivityIndicatorSpacingTests hosts CommandemChat-backed views:
//      Snapshot.swift's own header notes that ImageRenderer renders an
//      observed-model view blank, so a REAL NSHostingView in a REAL (if
//      off-screen) window is required to get SwiftUI's actual Observation-
//      driven re-render, not a synthetic stand-in for it.
@MainActor
final class MascotMoodUpdateTests: XCTestCase {

    private func proj(_ name: String, bucket: String) throws -> CommandemProject {
        let dict: [String: Any] = ["name": name, "working_dir": "/tmp/\(name)", "bucket": bucket]
        let data = try JSONSerialization.data(withJSONObject: dict)
        return try JSONDecoder().decode(CommandemProject.self, from: data)
    }

    override func tearDown() {
        MascotDock.resetForTesting()
        super.tearDown()
    }

    // MARK: - 1. Pure mood selection

    func testMascotExprFromMoodCoversEveryCase() {
        XCTAssertEqual(MascotExpr.from(.quiet), .resting)
        XCTAssertEqual(MascotExpr.from(.working), .commanding)
        XCTAssertEqual(MascotExpr.from(.attention(3)), .alert)
        XCTAssertEqual(MascotExpr.from(.approvals(1)), .alert)
        XCTAssertEqual(MascotExpr.from(.waitingInput), .curious)
        XCTAssertEqual(MascotExpr.from(.offline), .sleepy)
        XCTAssertEqual(MascotExpr.from(.failed(2)), .worried)
        XCTAssertEqual(MascotExpr.from(.proud), .proud)
    }

    func testBearMoodPicksWorkingWhenAProjectIsActive() throws {
        let model = CommandemModel()
        model.streamConnected = true
        model.projects = [try proj("demo", bucket: "active")]
        XCTAssertEqual(bearMood(model), .working)
    }

    func testBearMoodPicksFreshFailedOverWorking() throws {
        let model = CommandemModel()
        model.streamConnected = true
        // A failed run outranks a merely-active project (model.projects
        // carries both an active-bucket row AND the failed one).
        model.projects = [
            try proj("busy", bucket: "active"),
            try projWithAgentPhase("broken", phase: "failed"),
        ]
        XCTAssertEqual(bearMood(model), .failed(1))
    }

    // MARK: - 1b. BearMoodDebouncer: offline must not flap on a brief blip
    //
    // Trigger (owner report, 2026-10-14): the real mood_updates.log showed
    // 30 `body-onchange` transitions flapping between .offline and
    // .failed(1) every 1-5 minutes, each blip lasting 1-12 real seconds
    // (e.g. "06:48:24Z mood=offline" -> "06:48:36Z mood=failed(1)", 12s) --
    // `commandem stream`'s own reconnect backoff resolving itself well
    // within a glance. RED before the fix: `bearMood` checked
    // `!model.streamConnected` FIRST and unconditionally, so EVERY one of
    // those blips repainted the face to "Reconnecting...".

    func testResolveKeepsTheStandingMoodForABriefDisconnect() {
        let since = Date()
        let mood = BearMoodDebouncer.resolve(
            standing: .failed(1), connected: false, disconnectedSince: since,
            now: since.addingTimeInterval(5)) // 5s in -- well under the debounce
        XCTAssertEqual(mood, .failed(1),
                       "a 5s blip (observed range: 1-12s) must not override the standing mood")
    }

    func testResolveOverridesToOfflineOnceDisconnectHasPersisted() {
        let since = Date()
        let mood = BearMoodDebouncer.resolve(
            standing: .failed(1), connected: false, disconnectedSince: since,
            now: since.addingTimeInterval(BearMoodDebouncer.offlineDebounceSeconds + 1))
        XCTAssertEqual(mood, .offline, "a disconnect that actually persists must still surface")
    }

    func testResolveIsExactlyAtTheDebounceBoundary() {
        let since = Date()
        // Strictly before the threshold: standing mood holds.
        XCTAssertEqual(
            BearMoodDebouncer.resolve(standing: .quiet, connected: false, disconnectedSince: since,
                                      now: since.addingTimeInterval(
                                          BearMoodDebouncer.offlineDebounceSeconds - 0.01)),
            .quiet)
        // At/after the threshold: offline wins.
        XCTAssertEqual(
            BearMoodDebouncer.resolve(standing: .quiet, connected: false, disconnectedSince: since,
                                      now: since.addingTimeInterval(
                                          BearMoodDebouncer.offlineDebounceSeconds)),
            .offline)
    }

    func testResolveNeverShowsOfflineWhileConnected() {
        // Even a stale/garbage disconnectedSince must not win once reconnected.
        let longAgo = Date().addingTimeInterval(-1000)
        XCTAssertEqual(
            BearMoodDebouncer.resolve(standing: .working, connected: true, disconnectedSince: longAgo),
            .working)
    }

    func testResolveWithNoDisconnectTimestampKeepsStandingMood() {
        // No edge recorded yet (e.g. a model that has never connected and
        // never been marked disconnected either) -- never crash into
        // offline on a nil timestamp.
        XCTAssertEqual(
            BearMoodDebouncer.resolve(standing: .quiet, connected: false, disconnectedSince: nil),
            .quiet)
    }

    func testBearMoodOnTheRealModelDebouncesAFreshDisconnect() throws {
        // End-to-end through the real CommandemModel: streamConnected's
        // didSet is what stamps streamDisconnectedAt, so this pins that
        // wiring too, not just the pure resolve() function above.
        let model = CommandemModel()
        model.streamConnected = true
        model.projects = [try projWithAgentPhase("broken", phase: "failed")]
        XCTAssertEqual(bearMood(model), .failed(1))

        model.streamConnected = false // the edge CommandemStream makes on every blip
        XCTAssertEqual(bearMood(model, now: Date()), .failed(1),
                       "immediately after the edge, the standing mood must still show")
        XCTAssertEqual(
            bearMood(model, now: Date().addingTimeInterval(BearMoodDebouncer.offlineDebounceSeconds + 1)),
            .offline, "a disconnect that persists past the debounce window must surface")

        model.streamConnected = true // reconnected before the debounce elapsed
        XCTAssertEqual(bearMood(model), .failed(1), "reconnecting clears any pending offline")
    }

    private func projWithAgentPhase(_ name: String, phase: String) throws -> CommandemProject {
        let dict: [String: Any] = [
            "name": name, "working_dir": "/tmp/\(name)",
            "agent": ["phase": phase, "updated_at": ISO8601DateFormatter().string(from: Date())],
        ]
        let data = try JSONSerialization.data(withJSONObject: dict)
        return try JSONDecoder().decode(CommandemProject.self, from: data)
    }

    // MARK: - 2. The real mechanism: does a live model change actually
    // repaint the Dock icon through MenuBarLabel's own SwiftUI body?

    /// Hosts `view` in a real (off-screen) NSWindow/NSHostingView, the same
    /// technique ActivityIndicatorSpacingTests and Snapshot.swift's `shot`
    /// use -- NOT ImageRenderer, which renders observed-model views blank.
    private func host<V: View>(_ view: V) -> NSWindow {
        let app = NSApplication.shared
        app.finishLaunching()
        let window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 200, height: 60),
                              styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = NSHostingView(rootView: view.frame(width: 200, height: 60))
        window.orderFrontRegardless()
        return window
    }

    /// Polls `MascotDock.appliedForTesting` up to `timeout` instead of a
    /// fixed sleep: MascotDock.apply coalesces to at most one assignment per
    /// its 3s minGap (by design -- NSApp.applicationIconImage is a measured
    /// main-thread cost, see MascotFace.swift), so a real transition can take
    /// up to just over 3s to land even when the mechanism is working
    /// correctly. A fixed short sleep conflates "still coalescing" with
    /// "never arrived"; polling to a generous deadline distinguishes them
    /// while staying fast when the paint lands quickly (the common case,
    /// since resetForTesting() always starts `lastApplied` at .distantPast).
    private func awaitApplied(_ expected: MascotExpr, timeout: TimeInterval = 3.6) async {
        let deadline = Date().addingTimeInterval(timeout)
        while MascotDock.appliedForTesting != expected && Date() < deadline {
            try? await Task.sleep(nanoseconds: 50_000_000)
        }
    }

    func testMoodChangeRepaintsDockIconThroughRealMenuBarLabelBody() async throws {
        // minGap: 0.05, not the production 3 -- at production minGap the
        // 3.6s awaitApplied deadline left only ~0.3-0.4s of real headroom
        // (observed: 3.20s/3.26s elapsed), making this assert the TIMER
        // under load rather than the mechanism. The coalescing-path test
        // below already shrinks minGap for the same reason.
        MascotDock.resetForTesting(minGap: 0.05)
        let model = CommandemModel()
        model.streamConnected = true
        model.projects = []

        let window = host(MenuBarLabel(model: model))
        defer { window.orderOut(nil); window.close() }
        await awaitApplied(.resting)

        XCTAssertEqual(MascotDock.appliedForTesting, .resting,
                       "launch state (no projects, no approvals) should paint the resting face")

        // Simulate exactly what CommandemStream does on every NDJSON
        // snapshot line: replace model.projects wholesale (projects.didSet).
        // This is the SAME shape of change a real agent run starting would
        // produce -- if the Dock/tray icon doesn't track THIS, it will
        // never track a real run either.
        model.projects = [try proj("demo", bucket: "active")]
        await awaitApplied(.commanding)

        XCTAssertEqual(MascotDock.appliedForTesting, .commanding,
                       "MenuBarLabel's body never re-ran (or never reached MascotDock.apply) " +
                       "when live model state changed -- this is the Dock-icon-frozen bug.")
    }

    func testMoodChangeToFailedRepaintsDockIconToWorried() async throws {
        // Same timing fix as the test above: assert the mechanism, not the
        // clock, under the real production minGap.
        MascotDock.resetForTesting(minGap: 0.05)
        let model = CommandemModel()
        model.streamConnected = true
        model.projects = []

        let window = host(MenuBarLabel(model: model))
        defer { window.orderOut(nil); window.close() }
        await awaitApplied(.resting)
        XCTAssertEqual(MascotDock.appliedForTesting, .resting)

        model.projects = [try projWithAgentPhase("broken", phase: "failed")]
        await awaitApplied(.worried)

        XCTAssertEqual(MascotDock.appliedForTesting, .worried,
                       "a failed run should flip the Dock icon to the worried face")
    }

    // MARK: - 3. Coalescing: a genuine, lasting mood change outside the
    // flap case must still land (regression guard for the mechanism
    // c53b8314 touched, now runnable without a real 3s sleep).

    func testApplyCoalescesABurstToTheLatestMoodWithoutASleep() {
        // MascotFace.image renders via NSImage's drawing-handler callback,
        // which needs AppKit's graphics stack actually initialized -- in
        // production that's always true (MascotDock.apply only ever runs
        // inside a live, running GUI app), but a bare XCTest process hasn't
        // called this yet. Without it, MascotFace.image's force-unwrapped
        // NSGraphicsContext.current crashes the test process outright.
        NSApplication.shared.finishLaunching()
        MascotDock.resetForTesting(minGap: 0.05)
        MascotDock.apply(.quiet)
        XCTAssertEqual(MascotDock.appliedForTesting, .resting)

        // A burst within minGap: two real changes in a row, ending on
        // .working. Immediately after the burst, the first assignment may
        // still be coalescing (pending), but it must settle on the LATEST
        // mood, never get stuck on the away-trip or the stale middle value.
        MascotDock.apply(.attention(1))
        MascotDock.apply(.working)
        let deadline = Date().addingTimeInterval(1.0)
        while MascotDock.appliedForTesting != .commanding && Date() < deadline {
            RunLoop.current.run(until: Date().addingTimeInterval(0.01))
        }
        XCTAssertEqual(MascotDock.appliedForTesting, .commanding,
                       "a burst ending on a new, lasting mood must eventually paint it")
    }

    func testApplyFlapBackWithinMinGapCancelsTheStalePending() {
        // Regression test for c53b8314 itself (previously untested, per its
        // own commit message): mood flaps away and back to the CURRENT
        // value within minGap. The stale pending must be cancelled, not
        // left to fire later and repaint the away-mood over the correct one.
        NSApplication.shared.finishLaunching()
        MascotDock.resetForTesting(minGap: 0.2)
        MascotDock.apply(.quiet)
        XCTAssertEqual(MascotDock.appliedForTesting, .resting)

        MascotDock.apply(.attention(1)) // away (queued; immediate assign already used)
        MascotDock.apply(.quiet)        // back to the current value within minGap

        // Give the (would-be) trailing hop a chance to fire if it were still
        // armed. It must NOT repaint .alert over the correct .resting face.
        RunLoop.current.run(until: Date().addingTimeInterval(0.4))
        XCTAssertEqual(MascotDock.appliedForTesting, .resting,
                       "a flap back to the current mood must cancel the stale pending, " +
                       "not let it repaint the away-mood later")
    }

    // MARK: - 4. moodContributors: names WHICH project(s) pin a non-quiet
    // mood, so a future "the Dock icon looks stuck" report can be diagnosed
    // from mood_updates.log alone. Mission m-7349efdf's own 2026-10-18
    // comment named the open question this closes: a `mood=failed(1)` line
    // proves the COUNT changed, but not whether that 1 is the SAME
    // never-cleared run every time (which reads as a frozen icon even
    // though the paint pipeline is firing correctly). Pure function, no
    // file IO -- MoodLog's own formatting/capping is exercised separately
    // by inspection, not by writing to the shared support-dir log in a test.

    func testMoodContributorsNamesTheFailedProject() throws {
        let model = CommandemModel()
        model.streamConnected = true
        model.projects = [try projWithAgentPhase("broken", phase: "failed")]
        XCTAssertEqual(moodContributors(.failed(1), model: model), ["broken"])
    }

    func testMoodContributorsNamesEveryApprovalProjectOnceSorted() throws {
        let model = CommandemModel()
        model.streamConnected = true
        model.pendingApprovals = [
            ApprovalItem(id: "a1", project: "zeta", tool: "bash", preview: ""),
            ApprovalItem(id: "a2", project: "alpha", tool: "bash", preview: ""),
            ApprovalItem(id: "a3", project: "alpha", tool: "bash", preview: ""),
        ]
        XCTAssertEqual(moodContributors(.approvals(3), model: model), ["alpha", "zeta"],
                       "a project with >1 pending approval must be named once, not duplicated")
    }

    func testMoodContributorsIsEmptyForMoodsWithNoProjectToName() throws {
        let model = CommandemModel()
        model.streamConnected = true
        // A failed project is present but irrelevant to these OTHER moods --
        // contributors must reflect the mood passed in, not model state at large.
        model.projects = [try projWithAgentPhase("broken", phase: "failed")]
        XCTAssertEqual(moodContributors(.quiet, model: model), [])
        XCTAssertEqual(moodContributors(.working, model: model), [])
        XCTAssertEqual(moodContributors(.offline, model: model), [])
        XCTAssertEqual(moodContributors(.proud, model: model), [])
    }
}
