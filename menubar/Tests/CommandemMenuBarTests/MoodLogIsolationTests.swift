import XCTest
@testable import CommandemMenuBar

/// Proves `MoodLog` never writes into the OWNER'S REAL mood_updates.log from
/// a diagnostic harness process -- this XCTest run IS one.
///
/// Trigger (coordinator finding, 2026-10-28): the real, owner-facing
/// mood_updates.log contained the exact fixture project name "broken"
/// (MascotMoodUpdateTests' `projWithAgentPhase` helper) and a repeating
/// ~52s quiet->offline cadence matching a live-snapshots launch-then-quit
/// cycle. Every "live evidence" claim an earlier commit this session made
/// from that log ("the pipeline fires correctly throughout the session")
/// was reading test/harness noise, not the owner's real app, because
/// nothing routed a harness process's writes away from the real support
/// dir -- the SAME bug class as `ChatTrace`'s 2026-09-24 fix for the
/// identical contamination of chat_events.log (CommandemChat.swift).
///
/// RED before the fix (verified manually, since a failing pre-commit hook
/// refuses the commit outright -- so RED could not itself be a landed
/// commit): against the unconditional `ThemeStore.supportDir` path, this
/// suite failed 2/3 -- `testMoodLogNeverResolvesToTheOwnersRealSupportDir
/// UnderThisHarness` found both paths identical, and `testARealWriteNever
/// AppendsToTheOwnersRealLogFromThisHarness` found the owner's REAL
/// mood_updates.log grew by exactly the written line's bytes, tagged
/// `kind=harness` by the prior commit's own instrumentation (the line is
/// still in that file -- this test is deliberately non-destructive, never
/// cleans up what it writes). GREEN after wiring `MoodLog.log` to redirect
/// under `isDiagnosticHarness` (same commit as this test file, per the
/// above constraint).
final class MoodLogIsolationTests: XCTestCase {
    private var realLogPath: String {
        ThemeStore.supportDir.appendingPathComponent("mood_updates.log").path
    }

    func testThisProcessIsClassifiedAsADiagnosticHarness() {
        // Sanity: an XCTest bundle must ALWAYS classify as a harness, or
        // every other assertion in this file is vacuously true.
        XCTAssertTrue(MoodLog.isDiagnosticHarness,
                      "an XCTest process must be detected as a diagnostic harness")
    }

    func testMoodLogNeverResolvesToTheOwnersRealSupportDirUnderThisHarness() {
        XCTAssertNotEqual(MoodLog.resolvedLogPathForTesting, realLogPath,
                          "a diagnostic harness (this XCTest run) must never resolve to the " +
                          "owner's real mood_updates.log -- it did, which is the exact " +
                          "contamination the coordinator found live in the field")
    }

    func testARealWriteNeverAppendsToTheOwnersRealLogFromThisHarness() throws {
        // Non-destructive: read the real file's current bytes (it may not
        // exist, or may hold the owner's genuine history -- never written
        // to here), write a uniquely marked line through the real MoodLog
        // API, then assert the marker is absent from the real file and
        // present in MoodLog's own resolved (harness) file.
        let fm = FileManager.default
        let before = fm.contents(atPath: realLogPath)
        let marker = "isolation-probe-\(UUID().uuidString)"
        MoodLog.dockOutcome(marker)

        let after = fm.contents(atPath: realLogPath)
        if let before {
            XCTAssertEqual(after, before,
                           "a harness write must never append to the owner's real log")
        } else {
            XCTAssertNil(after,
                         "a harness write must never CREATE the owner's real log")
        }

        let harnessContents = (try? String(contentsOfFile: MoodLog.resolvedLogPathForTesting,
                                           encoding: .utf8)) ?? ""
        XCTAssertTrue(harnessContents.contains(marker),
                     "the write must land in MoodLog's own resolved (harness) file, " +
                     "not be silently dropped")
    }
}
