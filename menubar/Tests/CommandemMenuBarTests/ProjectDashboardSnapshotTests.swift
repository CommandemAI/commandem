import Foundation
import XCTest
@testable import CommandemMenuBar

/// Source-only draft-wire fixtures. Real CLI/model correspondence and native
/// execution are separate gates; no registry/preferences/provider is used here.
final class ProjectDashboardSnapshotTests: XCTestCase {
    private static let draft = Data(#"""
{
  "schema_version": 1,
  "project": {
    "name": "Fixture",
    "working_dir": "/fixture/project"
  },
  "observed_at": "2026-11-03T00:00:00Z",
  "tracker": {
    "status": "available",
    "as_of": null,
    "reason": "Stored lane/run observations; liveness and delivery are not verified.",
    "rows": [
      {
        "kind": "lane",
        "id": "codex@fixture",
        "agent": "codex",
        "model": null,
        "account": null,
        "state": "busy",
        "live_verified": false,
        "current_task": null,
        "run_id": null,
        "session_id": "fixture-session",
        "last_completed": null,
        "actions": {
          "open": {
            "available": false,
            "reason": "Exact native route must be resolved by the client."
          },
          "steer": {
            "available": false,
            "reason": "Delivery authority not established."
          },
          "stop": {
            "available": false,
            "reason": "Exact live target not verified."
          }
        }
      }
    ],
    "has_more": false
  },
  "account_slots": {
    "status": "unavailable",
    "reason": "Account-bound lane capacity is not delivered.",
    "used": null,
    "limit": null
  },
  "missions": {
    "status": "available",
    "as_of": null,
    "reason": "Saved project manifest, not executing task evidence.",
    "rows": [
      {
        "id": "m-fixture",
        "title": "Example work",
        "status": "now",
        "done": 1,
        "total": 3
      }
    ],
    "has_more": false
  },
  "news": {
    "status": "unavailable",
    "as_of": null,
    "reason": "No saved exact-project activity observation available.",
    "rows": [],
    "has_more": false
  },
  "needs_you": {
    "status": "unavailable",
    "as_of": null,
    "reason": "No safely bounded canonical project Inbox reader; open Inbox for authoritative review.",
    "rows": [],
    "has_more": false
  },
  "health": {
    "status": "unavailable",
    "as_of": null,
    "reason": "No saved project snapshot available.",
    "project": null
  },
  "usage": {
    "status": "unavailable",
    "as_of": null,
    "reason": "No account-bound saved usage evidence; no provider probe was made.",
    "rows": [],
    "has_more": false
  },
  "limits": [
    "Saved observations do not verify process liveness, delivery, or account capacity."
  ],
  "sources": {
    "lanes": {
      "status": "available",
      "as_of": null,
      "reason": "Synthetic saved source observation"
    },
    "runs": {
      "status": "available",
      "as_of": null,
      "reason": "Synthetic saved source observation"
    },
    "receipts": {
      "status": "missing",
      "as_of": null,
      "reason": "Synthetic saved source observation"
    },
    "snapshot": {
      "status": "unavailable",
      "as_of": null,
      "reason": "Synthetic saved source observation"
    }
  }
}
"""#.utf8)

    private func payload(_ edit: (inout [String: Any]) -> Void = { _ in }) throws -> Data {
        var object = try XCTUnwrap(JSONSerialization.jsonObject(with: Self.draft) as? [String: Any])
        edit(&object)
        return try JSONSerialization.data(withJSONObject: object, options: [.sortedKeys])
    }

    func testRecordedQueuedTaskRemainsSeparateFromCurrentExecution() throws {
        let body = try payload {
            var section = $0["tracker"] as! [String: Any]
            var rows = section["rows"] as! [[String: Any]]
            rows[0]["state"] = "queued"
            rows[0]["current_task"] = NSNull()
            rows[0]["recorded_task"] = "Stored task label"
            section["rows"] = rows; $0["tracker"] = section
        }
        let value = try ProjectDashboardSnapshot.decode(body, expectedProject: "Fixture")
        XCTAssertEqual(value.tracker.rows[0].recordedTask, "Stored task label")
        XCTAssertNil(value.tracker.rows[0].currentTask)
        XCTAssertEqual(value.tracker.rows[0].state, "queued")
    }

    func testMissingOrNullRecordedTaskIsUnknownAndWrongTypeRefuses() throws {
        let absent = try ProjectDashboardSnapshot.decode(Self.draft, expectedProject: "Fixture")
        XCTAssertNil(absent.tracker.rows[0].recordedTask)
        for replacement in [NSNull(), "Separate stored label"] as [Any] {
            let body = try payload {
                var section = $0["tracker"] as! [String: Any]
                var rows = section["rows"] as! [[String: Any]]
                rows[0]["recorded_task"] = replacement
                section["rows"] = rows; $0["tracker"] = section
            }
            let value = try ProjectDashboardSnapshot.decode(body, expectedProject: "Fixture")
            XCTAssertEqual(value.tracker.rows[0].recordedTask, replacement as? String)
        }
        let wrong = try payload {
            var section = $0["tracker"] as! [String: Any]
            var rows = section["rows"] as! [[String: Any]]
            rows[0]["recorded_task"] = 7
            section["rows"] = rows; $0["tracker"] = section
        }
        XCTAssertThrowsError(try ProjectDashboardSnapshot.decode(wrong, expectedProject: "Fixture"))
    }

    func testDraftNullableUnknownsAndUnavailableSourcesRemainDistinct() throws {
        let v = try ProjectDashboardSnapshot.decode(Self.draft, expectedProject: "Fixture")
        XCTAssertNil(v.accountSlots.used); XCTAssertNil(v.accountSlots.limit)
        XCTAssertFalse(v.accountSlots.status.isAvailable)
        XCTAssertNil(v.tracker.rows.first?.model); XCTAssertNil(v.tracker.rows.first?.account)
        XCTAssertNil(v.tracker.rows.first?.currentTask); XCTAssertNil(v.tracker.rows.first?.lastCompleted)
        XCTAssertEqual(v.news.status.rawValue, "unavailable"); XCTAssertTrue(v.news.rows.isEmpty)
        XCTAssertFalse(v.news.reason.isEmpty); XCTAssertNil(v.news.asOf)
        XCTAssertFalse(v.health.status.isAvailable); XCTAssertNil(v.health.project)
        XCTAssertEqual(v.observedAt, "2026-11-03T00:00:00Z")
    }

    func testExactProjectAndOptionalDirectoryScopeRefuseDifferentTargets() throws {
        XCTAssertThrowsError(try ProjectDashboardSnapshot.decode(Self.draft, expectedProject: "fixture"))
        XCTAssertThrowsError(try ProjectDashboardSnapshot.decode(Self.draft, expectedProject: "Other"))
        XCTAssertThrowsError(try ProjectDashboardSnapshot.decode(Self.draft, expectedProject: "Fixture",
                                                                expectedWorkingDirectory: "/fixture/other"))
        let value = try ProjectDashboardSnapshot.decode(Self.draft, expectedProject: "Fixture",
                                                        expectedWorkingDirectory: "/fixture/project")
        XCTAssertEqual(value.project.name, "Fixture")
    }

    func testCanonicallyEquivalentButByteDifferentProjectIsNotTheRequestedScope() throws {
        let composed = "caf\u{00E9}", decomposed = "cafe\u{0301}"
        XCTAssertEqual(composed, decomposed, "healthy Swift canonical-equivalence calibration")
        XCTAssertFalse(composed.utf8.elementsEqual(decomposed.utf8))
        let body = try payload { $0["project"] = ["name": composed, "working_dir": "/fixture/project"] }
        let healthy = try ProjectDashboardSnapshot.decode(body, expectedProject: composed)
        XCTAssertTrue(healthy.project.name.utf8.elementsEqual(composed.utf8), "exact treatment reached decoder")
        XCTAssertThrowsError(try ProjectDashboardSnapshot.decode(body, expectedProject: decomposed))
    }

    func testFutureSourceStateAndUnspecifiedRowsAreRetainedWithoutEmptySuccess() throws {
        let body = try payload {
            var section = $0["usage"] as! [String: Any]
            section["status"] = "future-source-state"
            section["reason"] = "Future observation requires its own presentation"
            section["rows"] = [["id": "synthetic-opaque", "kind": "future"]]
            section["has_more"] = true
            $0["usage"] = section
        }
        let value = try ProjectDashboardSnapshot.decode(body, expectedProject: "Fixture")
        XCTAssertEqual(value.usage.status.rawValue, "future-source-state")
        XCTAssertFalse(value.usage.status.isAvailable)
        XCTAssertEqual(value.usage.rows.count, 1); XCTAssertTrue(value.usage.hasMore)
        guard case .object(let row) = value.usage.rows[0] else { return XCTFail("opaque row was discarded") }
        XCTAssertEqual(row["id"], .string("synthetic-opaque"))
    }

    func testUnsupportedSchemaAndMissingMandatorySectionsRefuse() throws {
        for version in [0, 2] {
            let body = try payload { $0["schema_version"] = version }
            XCTAssertThrowsError(try ProjectDashboardSnapshot.decode(body, expectedProject: "Fixture"))
        }
        let body = try payload { $0.removeValue(forKey: "tracker") }
        XCTAssertThrowsError(try ProjectDashboardSnapshot.decode(body, expectedProject: "Fixture"))
        XCTAssertThrowsError(try ProjectDashboardSnapshot.decode(Data("{invalid".utf8), expectedProject: "Fixture"))
    }

    func testWrongScalarTypesRefuseInsteadOfCoercingUnknownToZero() throws {
        let bad = try payload {
            var slots = $0["account_slots"] as! [String: Any]
            slots["used"] = "0"; $0["account_slots"] = slots
        }
        XCTAssertThrowsError(try ProjectDashboardSnapshot.decode(bad, expectedProject: "Fixture"))
        let explicit = try payload {
            var slots = $0["account_slots"] as! [String: Any]
            slots["used"] = 0; $0["account_slots"] = slots
        }
        XCTAssertEqual(try ProjectDashboardSnapshot.decode(explicit, expectedProject: "Fixture").accountSlots.used, 0)
        XCTAssertNil(try ProjectDashboardSnapshot.decode(Self.draft, expectedProject: "Fixture").accountSlots.used)
    }

    func testKnownCollectionTimeDoesNotFillMissingSourceObservationTime() throws {
        let value = try ProjectDashboardSnapshot.decode(Self.draft, expectedProject: "Fixture")
        XCTAssertFalse(value.observedAt.isEmpty)
        XCTAssertNil(value.tracker.asOf); XCTAssertNil(value.missions.asOf)
        XCTAssertNil(value.news.asOf); XCTAssertNil(value.usage.asOf)
        XCTAssertEqual(value.tracker.rows.first?.liveVerified, false)
    }

    func testAdditiveUnknownFieldsDoNotBreakKnownDraftProjection() throws {
        let body = try payload { $0["future_additive"] = ["sample": true] }
        XCTAssertEqual(try ProjectDashboardSnapshot.decode(body, expectedProject: "Fixture"),
                       try ProjectDashboardSnapshot.decode(Self.draft, expectedProject: "Fixture"))
    }
    func testNullableAgentAndKnownLastWorkAreNotInventedCurrentWork() throws {
        let body = try payload {
            var tracker = $0["tracker"] as! [String: Any]
            var rows = tracker["rows"] as! [[String: Any]]
            rows[0]["agent"] = NSNull()
            rows[0]["last_completed"] = ["run_id": "fixture-run", "task": "Prior completed work",
                "reason": "completed", "finished_at": "2026-11-02T23:00:00Z"]
            tracker["rows"] = rows; $0["tracker"] = tracker
        }
        let row = try XCTUnwrap(ProjectDashboardSnapshot.decode(body, expectedProject: "Fixture").tracker.rows.first)
        XCTAssertNil(row.agent); XCTAssertNil(row.currentTask)
        XCTAssertEqual(row.lastCompleted?.runID, "fixture-run")
        XCTAssertEqual(row.lastCompleted?.task, "Prior completed work")
    }

    func testNarrowSavedHealthFactsAndIndependentSourcesArePreserved() throws {
        let body = try payload {
            var health = $0["health"] as! [String: Any]
            health["status"] = "stale"
            health["reason"] = "Saved Git/monitor facts; engineering health not audited"
            health["project"] = ["git": NSNull(), "monitor": ["url": "https://example.invalid", "status": "unknown"],
                "last_action": "Saved action", "last_action_time": NSNull(), "workbench_count": 2]
            $0["health"] = health
        }
        let v = try ProjectDashboardSnapshot.decode(body, expectedProject: "Fixture")
        XCTAssertEqual(v.health.status.rawValue, "stale")
        XCTAssertFalse(v.health.status.isAvailable)
        XCTAssertNil(v.health.project?.git)
        XCTAssertEqual(v.health.project?.monitor?.status, "unknown")
        XCTAssertNil(v.health.project?.lastActionTime)
        XCTAssertEqual(v.health.project?.workbenchCount, 2)
        XCTAssertEqual(v.sources["receipts"]?.status.rawValue, "missing")
        XCTAssertNil(v.sources["lanes"]?.asOf)
    }

    func testDuplicateNewsIDsStayDistinctWithoutSeenOrOccurrenceInference() throws {
        let body = try payload {
            var news = $0["news"] as! [String: Any]
            news["status"] = "available"
            news["rows"] = [
                ["id": "same", "kind": "commit", "project": "Fixture", "ts": "2026-11-02T22:00:00Z", "title": "First"],
                ["id": "same", "kind": "commit", "project": "Fixture", "ts": "2026-11-02T22:00:00Z", "title": "Second"]]
            $0["news"] = news
        }
        let rows = try ProjectDashboardSnapshot.decode(body, expectedProject: "Fixture").news.rows
        XCTAssertEqual(rows.count, 2)
        XCTAssertEqual(rows.map(\.title), ["First", "Second"])
        XCTAssertEqual(rows.map(\.id), ["same", "same"])
    }

}
