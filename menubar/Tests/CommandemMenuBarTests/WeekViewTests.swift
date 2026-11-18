import XCTest
@testable import CommandemMenuBar

final class WeekViewTests: XCTestCase {
    func testSnapshotDecodesBackendContract() throws {
        let json = #"""
        {
          "schema_version":1,"week":"2026-W38","generated_at":"2026-09-19T12:00:00Z",
          "needs_you":[],
          "committed":[{"ref":"Commandem#505","project":"Commandem","mission":505,"title":"Week","status":"now","committed_at":"2026-09-19T12:00:00Z"}],
          "carryover":[{"ref":"Commandem#506","project":"Commandem","mission":506,"title":"Carry","status":"next","committed_at":"2026-09-12T12:00:00Z"}],
          "review":[{"ref":"Commandem#505","project":"Commandem","mission":505,"title":"Week","status":"verified","receipt":{"project":"Commandem","task":"Build Week","kind":"autopilot","agent":"codex","account":"work","reason":"completed","run_id":"run-week-1","session_id":"session-week-1","finished_at":"2026-09-19T11:00:00Z"}}],
          "candidates":[{"project":"Pathem","working_dir":"/tmp/p","id":"m-12abcdef","index":12,"title":"Ship","status":"next"}],
          "finished":[{"project":"Commandem","task":"Build Week","kind":"autopilot","agent":"codex","account":"work","reason":"completed","run_id":"run-week-1","session_id":"session-week-1","branch":"agent/codex","roadmap_refs":["Commandem#505"],"finished_at":"2026-09-19T11:00:00Z"}],
          "reminders":[],
          "usage":{"demotions":0,"escalations":0,"schema_version":1,"rows":[{"provider":"openai","kind":"api","window":"7d","used_pct":null,"amount_usd":2.5,"freshness":3,"source":"receipts"}]},
          "digest":{"period":"7d","since":"2026-09-12T12:00:00Z","until":"2026-09-19T12:00:00Z","projects":[],"total_commits":21,"active_count":4},
          "source_ms":{"inbox":100}
        }
        """#.data(using: .utf8)!
        let snapshot = try JSONDecoder().decode(CommandemWeek.Snapshot.self, from: json)
        XCTAssertEqual(snapshot.week, "2026-W38")
        XCTAssertEqual(snapshot.committed.first?.ref, "Commandem#505")
        XCTAssertEqual(snapshot.candidates.first?.id, "Pathem\tm-12abcdef")
        XCTAssertEqual(snapshot.candidates.first?.ref, "Pathem@m-12abcdef")
        XCTAssertEqual(snapshot.finished.first?.reason, "completed")
        XCTAssertEqual(snapshot.finished.first?.run_id, "run-week-1")
        XCTAssertEqual(snapshot.finished.first?.session_id, "session-week-1")
        XCTAssertEqual(snapshot.finished.first?.agent, "codex")
        XCTAssertEqual(snapshot.finished.first?.account, "work")
        XCTAssertEqual(snapshot.finished.first?.branch, "agent/codex")
        XCTAssertEqual(snapshot.finished.first?.roadmap_refs, ["Commandem#505"])
        XCTAssertEqual(snapshot.carryover?.first?.ref, "Commandem#506")
        XCTAssertEqual(snapshot.review?.first?.status, "verified")
        XCTAssertEqual(snapshot.review?.first?.receipt?.run_id, "run-week-1")
        XCTAssertEqual(snapshot.usage.rows.first?.amount_usd, 2.5)
        XCTAssertEqual(snapshot.digest.total_commits, 21)
        // This fixture has no "theater_progress" key at all -- the same
        // absent-field case testSnapshotTheaterProgressAbsentWhenKeyOmitted
        // exercises directly, asserted here too since this is the fixture
        // every other Week field is already proven against.
        XCTAssertEqual(snapshot.theaterProgress, [])
    }

    // A Week call whose usage and digest sections timed out must still decode
    // (the pane must degrade, not say "Week unavailable") and must report those
    // sections as unavailable rather than as zeros.
    func testTimedOutSnapshotStillDecodesAndNamesUnavailableSections() throws {
        let data = Data(#"""
        {
          "schema_version":1,"week":"2026-W45","generated_at":"2026-11-03T12:00:00Z",
          "needs_you":[],"committed":[],"candidates":[],"finished":[],"reminders":[],
          "usage":{"demotions":0,"escalations":0,"schema_version":0,"rows":null},
          "digest":{},
          "review":[{"ref":"P@m-11111111","project":"P","mission":1,"title":"T","status":"not_checked"}],
          "source_ms":{"usage":22000},
          "source_errors":{"usage":"timed out after 22s; section unavailable, not fresh data",
                           "digest":"timed out after 22s; section unavailable, not fresh data",
                           "inbox":"PR review items incomplete: gh did not finish within the budget"}
        }
        """#.utf8)
        let snapshot = try JSONDecoder().decode(CommandemWeek.Snapshot.self, from: data)
        XCTAssertEqual(snapshot.usage.rows, [])
        XCTAssertEqual(snapshot.digest.projects, [])
        XCTAssertTrue(snapshot.isUnavailable("usage"))
        XCTAssertTrue(snapshot.isUnavailable("digest"))
        XCTAssertFalse(snapshot.isUnavailable("inbox"), "a partial source is not an unavailable one")
        XCTAssertEqual(snapshot.review?.first?.status, "not_checked")
    }

    // One malformed row must drop only itself, and say so; a timed-out
    // `committed` source must withhold candidates rather than re-offer
    // already-committed Missions.
    func testLossyRowsAndCommittedUnavailableGuard() throws {
        let data = Data(#"""
        {
          "schema_version":1,"week":"2026-W45","generated_at":"2026-11-03T12:00:00Z",
          "needs_you":[],"committed":[],"finished":[],"reminders":[],
          "candidates":[{"project":"P","working_dir":"/tmp/p","id":"m-12abcdef","index":1,"title":"Ship","status":"next"}],
          "usage":{"rows":[{"provider":"a","kind":"api","window":"7d","source":"r"},{"provider":7},{"provider":"b","kind":"api","window":"7d","source":"r"}]},
          "digest":{"projects":[{"name":"X","commits":2},{"name":3}]},
          "source_ms":{},
          "source_errors":{"committed":"timed out after 22s; section unavailable, not fresh data"}
        }
        """#.utf8)
        let snapshot = try JSONDecoder().decode(CommandemWeek.Snapshot.self, from: data)
        XCTAssertEqual(snapshot.usage.rows.count, 2)
        XCTAssertEqual(snapshot.usage.dropped, 1)
        XCTAssertEqual(snapshot.digest.projects.count, 1)
        XCTAssertEqual(snapshot.digest.dropped, 1)
        XCTAssertNil(snapshot.agentReadyCandidates(), "committed unavailable: candidates must be withheld")
    }

    // A committed source that FAILS (corrupt Week state) carries no timeout
    // marker but must still withhold candidates; carryover/receipts errors also
    // count as unavailable; a partial inbox/digest does not. A digest with no
    // totals is not "0 commits".
    func testAnySourceErrorOnGatingSourcesIsUnavailable() throws {
        let data = Data(#"""
        {
          "schema_version":1,"week":"2026-W45","generated_at":"2026-11-03T12:00:00Z",
          "needs_you":[],"committed":[],"finished":[],"reminders":[],
          "candidates":[{"project":"P","working_dir":"/tmp/p","id":"m-12abcdef","index":1,"title":"Ship","status":"next"}],
          "usage":{"rows":[]},"digest":{"projects":[]},"source_ms":{},
          "source_errors":{"committed":"decode Week state: invalid character",
                           "carryover":"read failed","receipts":"read failed",
                           "inbox":"PR review items incomplete: gh did not finish within the budget",
                           "digest":"diffstat incomplete (lower bound) for: Big"}
        }
        """#.utf8)
        let snapshot = try JSONDecoder().decode(CommandemWeek.Snapshot.self, from: data)
        XCTAssertNil(snapshot.agentReadyCandidates())
        XCTAssertTrue(snapshot.isUnavailable("carryover"))
        XCTAssertTrue(snapshot.isUnavailable("receipts"))
        XCTAssertFalse(snapshot.isUnavailable("inbox"))
        XCTAssertFalse(snapshot.isUnavailable("digest"), "lower bound is partial, not unavailable")
        XCTAssertNil(snapshot.digest.total_commits)
        XCTAssertNil(snapshot.digest.active_count)
    }

    private func baseSnapshot(extra: String, errors: String = "{}") throws -> CommandemWeek.Snapshot {
        let json = #"""
        {"schema_version":1,"week":"2026-W45","generated_at":"2026-11-04T12:00:00Z",
         "needs_you":[],"committed":[],"candidates":[],"finished":[],"reminders":[],
         "usage":{"rows":[]},"digest":{"projects":[]},"source_ms":{},"source_errors":\#(errors)\#(extra)}
        """#
        return try JSONDecoder().decode(CommandemWeek.Snapshot.self, from: Data(json.utf8))
    }

    // Week serves PRs from a cache; the Needs-you count is partial (shown with a
    // "+") whenever that cache is missing or old, and a malformed status block
    // never breaks the decode.
    func testPRStatusMakesNeedsYouPartialAndNeverBreaksDecode() throws {
        let notChecked = try baseSnapshot(extra: #","pr_reviews":{"state":"not_checked","note":"PR reviews not checked yet","checked_projects":0}"#)
        XCTAssertTrue(notChecked.needsYouPartial)
        XCTAssertEqual(notChecked.prStatus?.note, "PR reviews not checked yet")
        let stale = try baseSnapshot(extra: #","pr_reviews":{"state":"stale","note":"PR reviews as of 2h ago","failed_projects":["Exampleapp"]}"#)
        XCTAssertTrue(stale.needsYouPartial)
        XCTAssertEqual(stale.prStatus?.failedProjects, ["Exampleapp"])
        let current = try baseSnapshot(extra: #","pr_reviews":{"state":"current","note":"PR reviews checked just now"}"#)
        XCTAssertFalse(current.needsYouPartial)
        let problem = try baseSnapshot(extra: #","pr_reviews":{"state":"current","note":"PR lookup keeps failing for Exampleapp","problem_projects":["Exampleapp"]}"#)
        XCTAssertFalse(problem.needsYouPartial, "one broken project must not keep the count marked partial")
        XCTAssertEqual(problem.prStatus?.problemProjects, ["Exampleapp"])
        XCTAssertTrue(problem.prStatus?.hasProblem == true)
        let newer = try baseSnapshot(extra: #","pr_reviews":{"state":"newer_cache","note":"x","refresh":"newer_cache"}"#)
        XCTAssertTrue(newer.needsYouPartial)
        XCTAssertFalse(try baseSnapshot(extra: "").needsYouPartial, "an older core has no PR status; not partial")
        let garbled = try baseSnapshot(extra: #","pr_reviews":"nonsense""#)
        XCTAssertNil(garbled.prStatus, "an unreadable status is absent, not a failed decode")
    }

    // One malformed checkpoint drops only itself, and is counted.
    func testCheckpointsDecodeLossily() throws {
        let s = try baseSnapshot(extra: #","checkpoints":[{"ref":"P@m-11111111","project":"P","mission":1,"title":"A","due":"2026-11-05","state":"upcoming","days":1},{"ref":7},{"ref":"P@m-22222222","project":"P","mission":2,"title":"B","due":"2026-11-06","state":"upcoming","days":2}]"#)
        XCTAssertEqual(s.checkpointList.count, 2)
        XCTAssertEqual(s.checkpointsDropped, 1)
    }

    // The unavailable line names a plain noun and says whether the source ran
    // out of time or failed to load; a checkpoints failure has its own line.
    func testUnavailableWordingDistinguishesTimeoutFromLoadFailure() throws {
        let s = try baseSnapshot(extra: "", errors: #"{"usage":"timed out after 22s; section unavailable, not fresh data","committed":"decode Week state: invalid character","checkpoints":"committed did not load; checkpoints section unavailable"}"#)
        XCTAssertEqual(s.unavailability("usage"), .timedOut)
        XCTAssertEqual(s.unavailability("committed"), .failed)
        XCTAssertEqual(s.unavailability("checkpoints"), .timedOut)
        XCTAssertTrue(s.isUnavailable("checkpoints"))
        let timeout = CommandemWeek.unavailableText("usage", s.unavailability("usage"))
        XCTAssertEqual(timeout, "Capacity did not finish in time. This is not an empty result.")
        let failed = CommandemWeek.unavailableText("committed", s.unavailability("committed"))
        XCTAssertEqual(failed, "Committed Missions could not be read. This is not an empty result.")
        XCTAssertTrue(CommandemWeek.unavailableText("checkpoints", nil).hasPrefix("Checkpoints "))
        for key in ["inbox", "roadmap", "receipts", "digest", "carryover"] {
            XCTAssertFalse(CommandemWeek.unavailableText(key, .failed).contains(key), "raw key leaked for \(key)")
        }
    }

    // Theater synergy #2's Swift half (task claude-th-progress-ui): three
    // decode cases per the design -- present, absent, and a malformed row
    // dropped rather than failing the whole Week decode.

    func testSnapshotTheaterProgressPresent() throws {
        let data = Data(#"""
        {
          "schema_version":1,"week":"2026-W44","generated_at":"2026-10-29T12:00:00Z",
          "needs_you":[],"committed":[],"candidates":[],"finished":[],"reminders":[],
          "usage":{"rows":[]},"digest":{"projects":[]},"source_ms":{},
          "theater_progress":[
            {"theater":"products","projects":["Commandem","Pathem"],"missions_done":42,"missions_total":61,"campaigns_done":3,"campaigns_total":5},
            {"theater":"public-launches","projects":["Pathem","scarcrux-landscape-and-design"],"missions_done":8,"missions_total":20,"campaigns_done":1,"campaigns_total":4},
            {"theater":"web-presence","projects":["scarcrux-landscape-and-design"],"missions_done":15,"missions_total":15,"campaigns_done":2,"campaigns_total":2}
          ]
        }
        """#.utf8)
        let snapshot = try JSONDecoder().decode(CommandemWeek.Snapshot.self, from: data)
        XCTAssertEqual(snapshot.theaterProgress.count, 3)
        XCTAssertEqual(snapshot.theaterProgress.map(\.theater), ["products", "public-launches", "web-presence"])
        XCTAssertEqual(snapshot.theaterProgress.first?.projects, ["Commandem", "Pathem"])
        XCTAssertEqual(snapshot.theaterProgress.last?.missions_done, 15)
        XCTAssertEqual(snapshot.theaterProgress.last?.missions_total, 15)
        XCTAssertEqual(snapshot.theaterProgress.last?.campaigns_done, 2)
    }

    func testSnapshotTheaterProgressAbsentWhenKeyOmitted() throws {
        let data = Data(#"""
        {
          "schema_version":1,"week":"2026-W44","generated_at":"2026-10-29T12:00:00Z",
          "needs_you":[],"committed":[],"candidates":[],"finished":[],"reminders":[],
          "usage":{"rows":[]},"digest":{"projects":[]},"source_ms":{}
        }
        """#.utf8)
        let snapshot = try JSONDecoder().decode(CommandemWeek.Snapshot.self, from: data)
        XCTAssertEqual(snapshot.theaterProgress, [])
    }

    // A malformed row (missions_done sent as a string, not a number) must
    // drop ONE theater row, not fail the whole Week decode -- the same
    // decodeLossyArray discipline CommandemProject's stream array proves
    // elsewhere (CommandemStreamTests).
    func testSnapshotTheaterProgressDropsMalformedEntry() throws {
        let data = Data(#"""
        {
          "schema_version":1,"week":"2026-W44","generated_at":"2026-10-29T12:00:00Z",
          "needs_you":[],"committed":[],"candidates":[],"finished":[],"reminders":[],
          "usage":{"rows":[]},"digest":{"projects":[]},"source_ms":{},
          "theater_progress":[
            {"theater":"products","projects":["Commandem"],"missions_done":10,"missions_total":20,"campaigns_done":1,"campaigns_total":2},
            {"theater":"broken","projects":["X"],"missions_done":"not-a-number","missions_total":5,"campaigns_done":0,"campaigns_total":1}
          ]
        }
        """#.utf8)
        let snapshot = try JSONDecoder().decode(CommandemWeek.Snapshot.self, from: data)
        XCTAssertEqual(snapshot.theaterProgress.count, 1)
        XCTAssertEqual(snapshot.theaterProgress.first?.theater, "products")
    }

    // Model test: TheaterProgressRow.fraction guards the zero-total case
    // (no divide-by-zero NaN reaching ProgressView), and its hand-rolled
    // `==` ignores the `onOpen` closure per the render-performance
    // doctrine's equatable-child-struct rule (ChatMessageRow/
    // MissionStageRow/AgentRunRow/ReceiptRow pattern).
    func testTheaterProgressDecodesGoScopeLabelsAndToleratesTheirAbsence() throws {
        let data = Data(#"""
        {"schema_version":1,"week":"2026-W44","generated_at":"2026-10-29T12:00:00Z",
         "needs_you":[],"committed":[],"candidates":[],"finished":[],"reminders":[],
         "usage":{"rows":[]},"digest":{"projects":[]},"source_ms":{},
         "theater_progress":[
          {"theater":"a","projects":["X"],"missions_done":1,"missions_total":2,"campaigns_done":0,"campaigns_total":1,
           "mission_scope":"every Mission","campaign_scope":"only declaring","project_scope":"all"},
          {"theater":"b","projects":["Y"],"missions_done":1,"missions_total":2,"campaigns_done":0,"campaigns_total":1}]}
        """#.utf8)
        let rows = try JSONDecoder().decode(CommandemWeek.Snapshot.self, from: data).theaterProgress
        XCTAssertEqual(rows.first?.mission_scope, "every Mission")
        XCTAssertEqual(rows.first?.project_scope, "all")
        XCTAssertNil(rows.last?.mission_scope)
    }

    func testTheaterProgressRowFractionGuardsZeroTotal() {
        let zero = CommandemWeek.TheaterProgress(theater: "empty", projects: [],
                                                   missions_done: 0, missions_total: 0,
                                                   campaigns_done: 0, campaigns_total: 0)
        XCTAssertEqual(TheaterProgressRow(theater: zero, onOpen: { _ in }).fraction, 0)

        let partial = CommandemWeek.TheaterProgress(theater: "products", projects: ["A"],
                                                      missions_done: 3, missions_total: 4,
                                                      campaigns_done: 1, campaigns_total: 2)
        XCTAssertEqual(TheaterProgressRow(theater: partial, onOpen: { _ in }).fraction, 0.75, accuracy: 0.0001)
    }

    func testTheaterProgressRowEqualityIgnoresClosure() {
        let row = CommandemWeek.TheaterProgress(theater: "products", projects: ["A"],
                                                  missions_done: 1, missions_total: 2,
                                                  campaigns_done: 0, campaigns_total: 1)
        let a = TheaterProgressRow(theater: row, onOpen: { _ in })
        let b = TheaterProgressRow(theater: row, onOpen: { tapped in _ = tapped })
        XCTAssertEqual(a, b)

        let different = CommandemWeek.TheaterProgress(theater: "other", projects: ["A"],
                                                        missions_done: 1, missions_total: 2,
                                                        campaigns_done: 0, campaigns_total: 1)
        XCTAssertNotEqual(a, TheaterProgressRow(theater: different, onOpen: { _ in }))
    }

    func testMutationArgsToggleFromCurrentState() {
        XCTAssertEqual(CommandemWeek.mutationArgs(ref: "Commandem#505", committed: false),
                       ["week", "--commit", "Commandem#505", "--json"])
        XCTAssertEqual(CommandemWeek.mutationArgs(ref: "Commandem#505", committed: true),
                       ["week", "--uncommit", "Commandem#505", "--json"])
        XCTAssertEqual(CommandemWeek.rolloverArgs, ["week", "--rollover", "--json"])
    }

    func testLegacyPhaseCommitmentStillDecodes() throws {
        let data = Data(#"{"ref":"Commandem#505","project":"Commandem","phase":505,"title":"Week","committed_at":"2026-09-19T12:00:00Z"}"#.utf8)
        let commitment = try JSONDecoder().decode(CommandemWeek.Commitment.self, from: data)
        XCTAssertEqual(commitment.mission, 505)
    }

    func testWorkDraftCarriesCanonicalMissionIdentity() {
        XCTAssertEqual(CommandemWeek.workDraft(project: "Commandem", mission: 505,
                                               title: "Power-worker planning"),
                       "Let's work on roadmap mission Commandem#505: Power-worker planning.")
        XCTAssertEqual(CommandemWeek.workRef(in:
            "Let's work on roadmap mission Commandem#505: Power-worker planning."), "Commandem#505")
        XCTAssertEqual(CommandemWeek.workRef(in:
            "Please work on roadmap phase API Server#12: Device flow."), "API Server#12")
        XCTAssertNil(CommandemWeek.workRef(in: "Let's work on roadmap phase Commandem#0: nope."))
        XCTAssertNil(CommandemWeek.workRef(in: "Let's work on roadmap phase Commandem#05: ambiguous."))
        XCTAssertNil(CommandemWeek.workRef(in: "No roadmap reference here."))
    }

    func testMissionIdentityAcceptsOnlyCanonicalRefs() {
        let parsed = CommandemWeek.missionIdentity("API Server#12")
        XCTAssertEqual(parsed?.project, "API Server")
        XCTAssertEqual(parsed?.mission, 12)
        XCTAssertNil(CommandemWeek.missionIdentity("Commandem#0"))
        XCTAssertNil(CommandemWeek.missionIdentity("Commandem#05"))
        XCTAssertNil(CommandemWeek.missionIdentity("#5"))
    }

    // Mission m-fed79cd3: workRef must ALSO recognize the durable
    // "Project@m-xxxxxxxx" form (internal/roadmap.ParseRef's modern branch,
    // reached via sessiongraph.NormalizeMissionRef), not just the legacy
    // ordinal -- so a draft anchored via CommandemWeek.ref(stableID:) still
    // round-trips through workRef at Send time.
    func testWorkRefParsesDurableMissionIDAlongsideLegacy() {
        XCTAssertEqual(CommandemWeek.ref(project: "Commandem", stableID: "m-fed79cd3", ordinal: 7),
                       "Commandem@m-fed79cd3")
        XCTAssertEqual(CommandemWeek.ref(project: "Commandem", stableID: nil, ordinal: 7),
                       "Commandem#7")

        XCTAssertEqual(CommandemWeek.workRef(in:
            "Let's work on roadmap mission Commandem@m-fed79cd3: Mission phase track."),
                       "Commandem@m-fed79cd3")
        // Still recognizes the pre-existing legacy ordinal form unchanged.
        XCTAssertEqual(CommandemWeek.workRef(in:
            "Let's work on roadmap mission Commandem#505: Power-worker planning."),
                       "Commandem#505")

        // Malformed durable ids are rejected the same way a malformed
        // ordinal already was: wrong length, uppercase hex, missing "m-",
        // and an empty project all fail -- mirroring validMissionID /
        // ParseRef in internal/roadmap/mission_ref.go.
        XCTAssertNil(CommandemWeek.workRef(in:
            "Let's work on roadmap mission Commandem@m-fed79cd: too short."))
        XCTAssertNil(CommandemWeek.workRef(in:
            "Let's work on roadmap mission Commandem@m-FED79CD3: uppercase."))
        XCTAssertNil(CommandemWeek.workRef(in:
            "Let's work on roadmap mission Commandem@fed79cd3: missing m- prefix."))
        XCTAssertNil(CommandemWeek.workRef(in:
            "Let's work on roadmap mission @m-fed79cd3: empty project."))
    }
}
