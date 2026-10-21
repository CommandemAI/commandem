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
