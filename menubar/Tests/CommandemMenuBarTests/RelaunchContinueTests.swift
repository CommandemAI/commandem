import XCTest
@testable import CommandemMenuBar

/// Auto-continue after an app-initiated relaunch (owner approval 2026-12-09). Pure decisions only: which
/// lanes have work in flight, when the interrupted banner may show, and which staged notes count.
final class RelaunchContinueTests: XCTestCase {
    private func journaled(quitAt: Date? = Date(timeIntervalSince1970: 1_800_000_000),
                           work: Bool? = nil) -> LiveChatRelaunchPlan.Observed {
        .init(project: "Harbor", namespace: "Harbor\u{1}tab:1", agent: "claude", account: "default",
              sessionID: "s1", live: false, midTurn: false, privacy: "standard", quitAt: quitAt, workInFlight: work)
    }

    // MARK: - Work in flight

    func testEachSignalAloneIsWorkInFlightAndNothingIsNot() {
        typealias S = RelaunchWorkInFlight.Signals
        XCTAssertFalse(S().any)
        XCTAssertNil(S().reason)
        XCTAssertEqual(S(turnCutOff: true).reason, "turn_cut_off")
        XCTAssertEqual(S(squadronWorkRunning: true).reason, "squadron_work_running")
        XCTAssertEqual(S(undeliveredNote: true).reason, "undelivered_note")
        XCTAssertEqual(S(queuedDraft: true).reason, "queued_draft")
        for signal in [S(turnCutOff: true), S(squadronWorkRunning: true), S(undeliveredNote: true), S(queuedDraft: true)] {
            XCTAssertTrue(signal.any)
        }
    }

    // MARK: - Banner

    /// An app relaunch never shows the banner for a lane the journal knows (auto-continue is on).
    func testAppRelaunchNeverShowsTheBannerForAKnownLane() {
        let known = journaled()
        let cause = RelaunchBannerPolicy.cause(journaled: known)
        XCTAssertEqual(cause, .appRelaunch, "an orderly quit stamps quitAt on every journaled record")
        XCTAssertFalse(RelaunchBannerPolicy.showsBanner(cause: cause, laneKnown: true, autoContinueEnabled: true))
        // The idle lane (no work) and the working lane behave the same: no banner either way.
        for work in [nil, false, true] as [Bool?] {
            let lane = journaled(work: work)
            XCTAssertFalse(RelaunchBannerPolicy.showsBanner(
                cause: RelaunchBannerPolicy.cause(journaled: lane), laneKnown: true, autoContinueEnabled: true))
        }
    }

    /// A crash still shows it: no journal record with a quit stamp, so nothing recorded why the lane stopped.
    func testCrashStillShowsTheBanner() {
        XCTAssertEqual(RelaunchBannerPolicy.cause(journaled: nil), .crash)
        XCTAssertEqual(RelaunchBannerPolicy.cause(journaled: journaled(quitAt: nil)), .crash)
        for known in [true, false] {
            XCTAssertTrue(RelaunchBannerPolicy.showsBanner(cause: .crash, laneKnown: known, autoContinueEnabled: true))
            XCTAssertTrue(RelaunchBannerPolicy.showsBanner(cause: .crash, laneKnown: known, autoContinueEnabled: false))
        }
    }

    /// The owner's opt-out keeps the manual Continue on an app relaunch; a lane the journal never saw keeps it too.
    func testOptOutAndUnknownLanesKeepTheBannerOnARelaunch() {
        XCTAssertTrue(RelaunchBannerPolicy.showsBanner(cause: .appRelaunch, laneKnown: true, autoContinueEnabled: false))
        XCTAssertTrue(RelaunchBannerPolicy.showsBanner(cause: .appRelaunch, laneKnown: false, autoContinueEnabled: true))
    }

    // MARK: - Staged operator notes

    func testStagedNoteMatchesItsProjectAndAgent() {
        typealias N = RelaunchUndeliveredNotes
        let all = N.Target(project: "Harbor", to: nil)
        let claude = N.Target(project: "Harbor", to: "claude")
        let exact = N.Target(project: "Harbor", to: "claude@tab-7")
        XCTAssertTrue(N.matches(all, project: "Harbor", agent: "codex"), "no target reaches every lane of the project")
        XCTAssertTrue(N.matches(claude, project: "Harbor", agent: "claude"))
        XCTAssertFalse(N.matches(claude, project: "Harbor", agent: "codex"))
        XCTAssertTrue(N.matches(exact, project: "Harbor", agent: "claude"))
        XCTAssertFalse(N.matches(all, project: "Other", agent: "claude"), "another project's note is not this lane's work")
        XCTAssertTrue(N.pending([claude], project: "Harbor", agent: "claude"))
        XCTAssertFalse(N.pending([], project: "Harbor", agent: "claude"))
    }

    func testReadSkipsDraftsExpiredNotesAndUnreadableFiles() throws {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("staged-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        let now = Date()
        let iso = ISO8601DateFormatter()
        func write(_ name: String, id: String, draft: Bool, age: TimeInterval, to: String? = nil) throws {
            var fields: [String: Any] = ["id": id, "project": "Harbor", "message": "m", "draft": draft,
                                         "created_at": iso.string(from: now.addingTimeInterval(-age))]
            if let to { fields["to"] = to }
            try JSONSerialization.data(withJSONObject: fields).write(to: dir.appendingPathComponent(name))
        }
        try write("a.json", id: "a", draft: false, age: 60, to: "claude")
        try write("b.json", id: "b", draft: true, age: 60)
        try write("c.json", id: "c", draft: false, age: AnnounceWatch.ttl + 600)
        try Data("not json".utf8).write(to: dir.appendingPathComponent("d.json"))
        XCTAssertEqual(RelaunchUndeliveredNotes.read(directory: dir, now: now),
                       [.init(project: "Harbor", to: "claude")])
    }

    func testMergingANoteSetsTheBitOnlyWhenThereIsOne() {
        let tab = journaled()
        XCTAssertEqual(tab.merging(undeliveredNote: true).workInFlight, true)
        XCTAssertNil(tab.merging(undeliveredNote: false).workInFlight)
        XCTAssertEqual(journaled(work: true).merging(undeliveredNote: false).workInFlight, true)
    }

    // MARK: - Journal dedupe

    private func tab(_ ns: String, session: String?, agent: String = "claude", account: String = "default")
        -> LiveChatRelaunchPlan.Observed {
        .init(project: "Harbor", namespace: ns, agent: agent, account: account, sessionID: session,
              live: false, midTurn: false, privacy: "standard")
    }

    /// An idle record never shadows an observed lane or a conversation another record already holds.
    func testIdleRecordsDoNotRepeatALaneOrASession() {
        let observed = [tab("Harbor\u{1}tab:1", session: "s1")]
        let idle = [tab("Harbor\u{1}tab:1", session: "s1"),          // same lane
                    tab("Harbor\u{1}tab:2", session: "s1"),          // same conversation, other tab
                    tab("Harbor\u{1}tab:3", session: "s3"),          // new
                    tab("Harbor\u{1}tab:4", session: "s3"),          // repeat of the new one
                    tab("Harbor\u{1}tab:5", session: "s1", account: "work"), // same id, other account: distinct
                    tab("Harbor\u{1}tab:6", session: nil)]
        XCTAssertEqual(RelaunchJournalDedupe.unique(idle, excluding: observed).map(\.namespace),
                       ["Harbor\u{1}tab:3", "Harbor\u{1}tab:5", "Harbor\u{1}tab:6"])
        XCTAssertEqual(RelaunchJournalDedupe.unique(idle, excluding: []).count, 4, "control: nothing excluded")
    }
}
