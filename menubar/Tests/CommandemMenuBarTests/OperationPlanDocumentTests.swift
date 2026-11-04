import AppKit
import CryptoKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class OperationPlanDocumentTests: XCTestCase {
    private var selected: [OperationPlanSelection.Item] {
        [OperationPlanSelection.Item(project: "Atlas", root: "/fixtures/atlas", missionID: "m-0000000a", title: "Bounded work"),
         OperationPlanSelection.Item(project: "Tide", root: "/fixtures/tide", missionID: "m-0000000b", title: "Deferred work")]
    }

    /// Actual Go key casing matters: lane fields are tagged snake_case, while
    /// planner Candidate and PlanWarning retain exported-field JSON names.
    private func fixture(staged: Bool = false, id: String = "op-1791941286-0123456789ab") -> [String: Any] {
        let lane: [String: Any] = ["id": "s0-l1", "project": "Atlas", "mission_ref": selected[0].ref,
                                  "title": "Bounded work", "task": "Make the bounded change", "state": "planned",
                                  "est_cost_usd": 0.5]
        let operation: [String: Any] = ["schema_version": 5, "id": id, "status": "draft", "name": "Review work",
                                      "stages": [["index": 0, "status": "pending", "lanes": [lane]]],
                                      "caps": ["fanout": 3], "spent_usd": 0, "auto_integrate": true]
        let budget: [String: Any] = ["account": "", "provider": "claude", "max_runs": 0,
                                   "max_cost_usd": NSNull(), "headroom_percent": 3, "source": "exact (fixture)"]
        let routing: [[String: Any]] = selected.map { item in
            ["mission_ref": item.ref, "configured_agent": "", "configured_model": "",
             "configured_account": "", "resolution": "resolved_at_dispatch", "editable": false]
        }
        let warning: [String: Any] = ["MissionRef": selected[1].ref, "Kind": "quota_deferred", "Detail": "run cap is zero"]
        return ["plan": ["operation": operation, "staged": staged, "theater": "",
                         "warnings": [warning], "excluded": NSNull(),
                         "deferred": [["Project": "Tide", "MissionRef": selected[1].ref, "Title": "Deferred work"]],
                         "sizing": ["budgets": [budget], "runs_per_week": 40,
                                    "assumed_cost_per_lane_usd": 0.5, "operation_budget_usd": 0],
                         "routing": routing]]
    }

    private func text(_ object: [String: Any]) throws -> String {
        let data = try JSONSerialization.data(withJSONObject: object, options: [.sortedKeys])
        return try XCTUnwrap(String(data: data, encoding: .utf8))
    }

    private func decode(_ object: [String: Any], staged: Bool = false) throws -> OperationPlanContract.Response {
        try OperationPlanContract.decode(text(object), expectStaged: staged, selected: selected)
    }

    private func changingPlan(_ original: [String: Any], _ change: (inout [String: Any]) -> Void) -> [String: Any] {
        var result = original, plan = result["plan"] as! [String: Any]
        change(&plan); result["plan"] = plan; return result
    }

    private func changingOperation(_ original: [String: Any], _ change: (inout [String: Any]) -> Void) -> [String: Any] {
        changingPlan(original) { plan in
            var operation = plan["operation"] as! [String: Any]
            change(&operation); plan["operation"] = operation
        }
    }

    func testDocumentRendersReturnedInputsWithoutInventedRouteOrQuota() throws {
        let result = try decode(fixture())
        XCTAssertFalse(result.staged)
        XCTAssertEqual(result.hiddenCharacters, 0)
        XCTAssertEqual(result.operationID, "op-1791941286-0123456789ab")
        let string = result.document.string
        for expected in ["Operation preview", "draft", "No work is authorized or dispatched", "USD 0.5", "runs per week: 40",
                         "headroom 3%", "source exact (fixture)", "Run cap: 0", "cost cap USD: Not supplied",
                         "model Not configured", "Profile Not configured", "resolved at dispatch", "Stage 1",
                         "Gate: none returned", "Deferred Missions", "quota_deferred", "run cap is zero"] {
            XCTAssertTrue(string.contains(expected), expected)
        }
        XCTAssertTrue(string.contains("No planning estimate set. Per-lane limits below still apply."))
        XCTAssertFalse(string.contains("Planning estimate: USD"))
        XCTAssertFalse(string.contains("operation-wide cap"), "the operation total is an estimate, not an enforced cap")
        XCTAssertFalse(string.contains("unlimited capacity available"))
        XCTAssertFalse(string.contains("authorized route"))
        result.document.enumerateAttributes(in: NSRange(location: 0, length: result.document.length)) { attributes, _, _ in
            XCTAssertNil(attributes[.link])
            XCTAssertNotNil(attributes[.font])
        }
    }

    func testSetBudgetIsLabelledAPlanningEstimateWithMoneyFormatting() throws {
        let set = try decode(changingPlan(fixture()) { plan in
            var sizing = plan["sizing"] as! [String: Any]
            sizing["operation_budget_usd"] = 12.5
            plan["sizing"] = sizing
        })
        let string = set.document.string
        XCTAssertTrue(string.contains("Planning estimate: USD 12.50, not enforced."))
        XCTAssertFalse(string.contains("No planning estimate set"))
        XCTAssertFalse(string.contains("operation-wide cap"))
    }

    func testSaveUsesFreshReturnedDraftAndRequiresActualStagedResponse() throws {
        let preview = try decode(fixture())
        let actualID = "op-1791941287-fedcba987654"
        let saved = try decode(fixture(staged: true, id: actualID), staged: true)
        XCTAssertEqual(saved.operationID, actualID)
        XCTAssertNotEqual(saved.operationID, preview.operationID)
        XCTAssertTrue(saved.document.string.contains("Saved Operation draft"))
        XCTAssertTrue(saved.document.string.contains(actualID))
        XCTAssertThrowsError(try decode(fixture(), staged: true))
        XCTAssertThrowsError(try decode(fixture(staged: true)))
    }

    func testMalformedOversizedAndMissingCurrentProjectionRefuse() throws {
        XCTAssertThrowsError(try OperationPlanContract.decode("not JSON", expectStaged: false, selected: selected))
        XCTAssertThrowsError(try OperationPlanContract.decode(String(repeating: "é", count: OperationPlanContract.maximumBytes / 2 + 1), expectStaged: false, selected: selected))
        for key in ["operation", "staged", "sizing", "routing", "warnings", "excluded", "deferred"] {
            XCTAssertThrowsError(try decode(changingPlan(fixture()) { $0.removeValue(forKey: key) }), key)
        }
    }

    func testFutureSchemaAndNonDraftAuthorityRefuse() throws {
        for schema in [0, 6] {
            XCTAssertThrowsError(try decode(changingOperation(fixture()) { $0["schema_version"] = schema }))
        }
        for status in ["scheduled", "running", "finished", "unknown"] {
            XCTAssertThrowsError(try decode(changingOperation(fixture()) { $0["status"] = status }))
        }
        XCTAssertThrowsError(try decode(changingOperation(fixture()) { $0["route_version"] = 1 }))
        XCTAssertThrowsError(try decode(changingOperation(fixture()) { $0["spent_usd"] = 0.5 }))
        for key in ["stop_requested", "kill_requested", "paused_at", "ended_at"] {
            XCTAssertThrowsError(try decode(changingOperation(fixture()) { $0[key] = "2026-10-23T00:00:00Z" }))
        }
    }

    func testMalformedOrTruncatedDraftIdentityRefuses() throws {
        for id in ["", "op-1791941286-0123", "../draft", String(repeating: "x", count: 129)] {
            XCTAssertThrowsError(try decode(fixture(id: id)), id)
        }
    }

    func testUnexpectedSubjectReferencesRefuseInEveryReturnedScope() throws {
        let unknown = "Elsewhere@m-0000000c"
        for scope in ["warnings", "deferred", "excluded", "routing"] {
            let changed = changingPlan(fixture()) { plan in
                if scope == "routing" {
                    plan[scope] = [["mission_ref": unknown, "configured_agent": "", "configured_model": "",
                                    "configured_account": "", "resolution": "resolved_at_dispatch", "editable": false]]
                } else if scope == "warnings" {
                    plan[scope] = [["MissionRef": unknown, "Kind": "cycle", "Detail": "outside selection"]]
                } else { plan[scope] = [["Project": "Elsewhere", "MissionRef": unknown, "Title": "Unexpected"]] }
            }
            XCTAssertThrowsError(try decode(changed), scope)
        }
        let lane = ["id": "s0-l1", "project": "Elsewhere", "mission_ref": unknown, "state": "planned"]
        XCTAssertThrowsError(try decode(changingOperation(fixture()) { $0["stages"] = [["index": 0, "status": "pending", "lanes": [lane]]] }))
    }

    func testDuplicateRouteLaneAndWrongStageStateRefuse() throws {
        XCTAssertThrowsError(try decode(changingPlan(fixture()) { plan in
            var routes = plan["routing"] as! [[String: Any]]; routes.append(routes[0]); plan["routing"] = routes
        }))
        for transform in ["duplicate", "dispatched", "authorized", "wrong-project", "wrong-index"] {
            let changed = changingOperation(fixture()) { operation in
                var stages = operation["stages"] as! [[String: Any]], stage = stages[0]
                var lanes = stage["lanes"] as! [[String: Any]]
                switch transform {
                case "duplicate": lanes.append(lanes[0])
                case "dispatched": lanes[0]["state"] = "dispatched"
                case "authorized": lanes[0]["authorized_route"] = ["mode": "frozen"]
                case "wrong-project": lanes[0]["project"] = "Tide"
                default: stage["index"] = 3
                }
                stage["lanes"] = lanes; stages[0] = stage; operation["stages"] = stages
            }
            XCTAssertThrowsError(try decode(changed), transform)
        }
    }

    func testNullGoArraysAndAdditiveFieldsRemainReadable() throws {
        var payload = changingPlan(fixture()) { plan in
            plan["warnings"] = NSNull(); plan["excluded"] = NSNull()
            plan["future_display_fact"] = ["value": "opaque"]
        }
        payload = changingOperation(payload) { $0["future_display_fact"] = true }
        XCTAssertNoThrow(try decode(payload))
        for disposition in ["deferred", "excluded"] {
            let noLanes = changingOperation(changingPlan(payload) { plan in
                plan[disposition] = selected.map { ["Project": $0.project, "MissionRef": $0.ref, "Title": $0.title] }
                plan[disposition == "deferred" ? "excluded" : "deferred"] = NSNull()
                plan["warnings"] = selected.map { ["MissionRef": $0.ref, "Kind": disposition == "deferred" ? "quota_deferred" : "cycle", "Detail": "Not admitted by Go"] }
            }) { $0["stages"] = NSNull() }
            let document = try decode(noLanes).document.string
            XCTAssertTrue(document.contains("No admitted lanes returned"))
            XCTAssertTrue(document.contains("Not admitted by Go"))
        }
    }

    func testSelectedSubjectsCannotDisappearFromRoutesOrDisposition() throws {
        XCTAssertThrowsError(try decode(changingPlan(fixture()) { plan in
            var routes = plan["routing"] as! [[String: Any]]; routes.removeLast(); plan["routing"] = routes
        }))
        XCTAssertThrowsError(try decode(changingPlan(fixture()) { $0["deferred"] = NSNull() }))
        // R2 previously blessed this malformed response. The actual Go exact
        // selection path emits routes and one disposition for every candidate.
        let oldMalformedEmpty = changingOperation(changingPlan(fixture()) { plan in
            for key in ["routing", "warnings", "deferred", "excluded"] { plan[key] = NSNull() }
        }) { $0["stages"] = NSNull() }
        XCTAssertThrowsError(try decode(oldMalformedEmpty))
    }

    func testDuplicateAndOverlappingDispositionSubjectsRefuse() throws {
        for kind in ["duplicate-deferred", "lane-deferred", "deferred-excluded"] {
            let changed = changingPlan(fixture()) { plan in
                let duplicate = ["Project": selected[1].project, "MissionRef": selected[1].ref, "Title": selected[1].title]
                switch kind {
                case "duplicate-deferred": plan["deferred"] = [duplicate, duplicate]
                case "lane-deferred":
                    plan["deferred"] = [duplicate, ["Project": selected[0].project, "MissionRef": selected[0].ref, "Title": selected[0].title]]
                default: plan["excluded"] = [duplicate]
                }
            }
            XCTAssertThrowsError(try decode(changed), kind)
        }
    }

    func testInvalidCandidateWarningStillRequiresExcludedDisposition() throws {
        let missing = changingPlan(fixture()) { plan in
            plan["deferred"] = NSNull()
            plan["warnings"] = [["MissionRef": selected[1].ref, "Kind": "invalid_candidate", "Detail": "Candidate gate descriptor is invalid"]]
        }
        XCTAssertThrowsError(try decode(missing), "A named warning cannot explain away a missing disposition")
        // Matches the actual Go planner's shape: its invalid_candidate arm
        // appends both a warning and an excluded candidate before continuing.
        let excluded = changingPlan(missing) { plan in
            plan["excluded"] = [["Project": selected[1].project, "MissionRef": selected[1].ref, "Title": selected[1].title]]
        }
        let document = try decode(excluded).document.string
        XCTAssertTrue(document.contains("Excluded Missions"))
        XCTAssertTrue(document.contains(selected[1].ref))
        XCTAssertTrue(document.contains("invalid_candidate"))
        XCTAssertTrue(document.contains("Candidate gate descriptor is invalid"))
        XCTAssertFalse(document.contains("Warning-only Missions"))
        let unnamed = changingPlan(missing) { plan in
            plan["warnings"] = [["MissionRef": selected[1].ref, "Kind": "some_future_warning", "Detail": "Not a disposition"]]
        }
        XCTAssertThrowsError(try decode(unnamed))
    }

    func testTypeConfusionAndUnknownRouteResolutionRefuse() throws {
        XCTAssertThrowsError(try decode(changingPlan(fixture()) { $0["staged"] = 0 }))
        XCTAssertThrowsError(try decode(changingOperation(fixture()) { $0["schema_version"] = true }))
        XCTAssertThrowsError(try decode(changingPlan(fixture()) { plan in
            var routes = plan["routing"] as! [[String: Any]]; routes[0]["resolution"] = "frozen"; plan["routing"] = routes
        }))
    }

    func testControlAndBidiTextArePassiveAndEscaped() throws {
        let changed = changingPlan(fixture()) { plan in
            plan["warnings"] = [["MissionRef": selected[0].ref, "Kind": "note", "Detail": "https://invalid.example\n\u{202e}hidden"]]
        }
        let result = try decode(changed)
        XCTAssertTrue(result.document.string.contains("https://invalid.example\\u{a}\\u{202e}hidden"))
        XCTAssertFalse(result.document.string.contains("\u{202e}"))
    }

    private func largeFixture() -> (payload: [String: Any], items: [OperationPlanSelection.Item]) {
        let items = (0..<8).map { index in
            OperationPlanSelection.Item(project: "Atlas", root: "/fixtures/atlas",
                                        missionID: String(format: "m-%08x", index), title: "Work \(index)")
        }
        let lanes: [[String: Any]] = items.enumerated().map { index, item in
            ["id": "s0-l\(index + 1)", "project": item.project, "mission_ref": item.ref,
             "title": item.title, "task": String(repeating: "bounded detail ", count: 500), "state": "planned"]
        }
        var payload = changingPlan(fixture()) { plan in
            plan["deferred"] = NSNull(); plan["warnings"] = NSNull()
            plan["routing"] = items.map { item in
                ["mission_ref": item.ref, "configured_agent": "", "configured_model": "",
                 "configured_account": "", "resolution": "resolved_at_dispatch", "editable": false]
            }
        }
        payload = changingOperation(payload) { $0["stages"] = [["index": 0, "status": "pending", "lanes": lanes]] }
        return (payload, items)
    }

    func testLargeAdmittedTasksAreClippedBeforeAttributedLayoutAndDisclosed() throws {
        let large = largeFixture(), output = try text(large.payload)
        XCTAssertLessThan(output.utf8.count, OperationPlanContract.maximumBytes)
        let result = try OperationPlanContract.decode(output, expectStaged: false, selected: large.items)
        XCTAssertGreaterThan(result.hiddenCharacters, 0)
        XCTAssertLessThanOrEqual(result.document.string.count, DisplaySlice.cap)
        XCTAssertTrue(result.document.string.contains("Preview truncated."))
        XCTAssertTrue(result.document.string.contains("Inspect the full op plan JSON before authorizing."))
        XCTAssertEqual(result.operationID, "op-1791941286-0123456789ab")
        // Existing three-argument construction remains source-compatible.
        XCTAssertEqual(OperationPlanContract.Response(staged: false, operationID: result.operationID,
                                                       document: result.document).hiddenCharacters, 0)
    }

    func testInvalidLateTailIsValidatedBeforeDocumentSlicing() throws {
        let large = largeFixture()
        let unknown = "Unexpected@m-000000ff"
        let invalid = changingPlan(large.payload) { plan in
            plan["warnings"] = [["MissionRef": unknown, "Kind": "cycle", "Detail": "Invalid late subject"]]
        }
        let output = try text(invalid)
        let range = try XCTUnwrap(output.range(of: unknown))
        XCTAssertGreaterThan(output.distance(from: output.startIndex, to: range.lowerBound), DisplaySlice.cap,
                             "Instrument must put the invalid subject beyond the display budget")
        XCTAssertThrowsError(try OperationPlanContract.decode(output, expectStaged: false, selected: large.items))
        XCTAssertThrowsError(try OperationPlanContract.decode(String(output.dropLast()), expectStaged: false, selected: large.items))
    }

    func testSixRecordedGoPreviewAndStageRepliesDecodeWithoutWireSubstitution() throws {
        // Saved by the actual Go producer2940ab09, never generated by this test.
        // test/fixtures stays outside the Swift target; no resource/dependency
        // change, subprocess, provider call or runtime filesystem discovery.
        let root = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let data = try Data(contentsOf: root.appendingPathComponent("test/fixtures/operation-plan-native.json"))
        let actualHash = SHA256.hash(data: data).map { String(format: "%02x", $0) }.joined()
        XCTAssertEqual(actualHash, "cd3c6629546ea2e8aa5233bc23da0d19cbee321ada34e492f676166090cda8f3",
                       "Fixture must remain byte-bound to the retained actual Go producer evidence")
        let cases = try XCTUnwrap(JSONSerialization.jsonObject(with: data) as? [[String: Any]])
        XCTAssertEqual(cases.count, 6)
        var seenCases = Set<String>(), seenIDs = Set<String>()
        let expectedShape = ["admitted": [1, 2, 0, 0], "deferred": [0, 0, 2, 0], "excluded": [0, 0, 0, 2]]
        for row in cases {
            let scenario = try XCTUnwrap(row["scenario"] as? String)
            let staged = try XCTUnwrap(row["staged"] as? Bool)
            XCTAssertTrue(seenCases.insert("\(scenario)/\(staged)").inserted)
            let shape = try XCTUnwrap(expectedShape[scenario])
            let itemRows = try XCTUnwrap(row["selected"] as? [[String: Any]])
            let items = try itemRows.map { item in
                OperationPlanSelection.Item(project: try XCTUnwrap(item["project"] as? String),
                                            root: try XCTUnwrap(item["root"] as? String),
                                            missionID: try XCTUnwrap(item["missionID"] as? String),
                                            title: try XCTUnwrap(item["title"] as? String))
            }
            XCTAssertEqual(items.count, 2)
            let responseObject = try XCTUnwrap(row["response"] as? [String: Any])
            let plan = try XCTUnwrap(responseObject["plan"] as? [String: Any])
            let operation = try XCTUnwrap(plan["operation"] as? [String: Any])
            let id = try XCTUnwrap(operation["id"] as? String)
            XCTAssertTrue(seenIDs.insert(id).inserted)
            XCTAssertEqual(operation["status"] as? String, "draft")
            let stages = operation["stages"] as? [[String: Any]] ?? []
            let lanes = stages.flatMap { $0["lanes"] as? [[String: Any]] ?? [] }
            let deferred = plan["deferred"] as? [Any] ?? []
            let excluded = plan["excluded"] as? [Any] ?? []
            XCTAssertEqual([stages.count, lanes.count, deferred.count, excluded.count], shape,
                           "Actual fixture must discriminate admitted, deferred and excluded responses")
            let result = try OperationPlanContract.decode(text(responseObject), expectStaged: staged, selected: items)
            XCTAssertEqual(result.staged, staged)
            XCTAssertEqual(result.operationID, id, "Retain the whole actual ID for this precise returned draft")
            XCTAssertEqual(result.hiddenCharacters, 0)
            let document = result.document.string
            XCTAssertTrue(document.contains(staged ? "Saved Operation draft" : "Operation preview"))
            XCTAssertTrue(document.contains(id))
            XCTAssertEqual(document.components(separatedBy: "\nStage ").count - 1, stages.count)
            for item in items { XCTAssertTrue(document.contains(item.ref), item.ref) }
            switch scenario {
            case "admitted":
                XCTAssertTrue(document.contains("vacuous_gate"))
                XCTAssertFalse(document.contains("No admitted lanes returned."))
            case "deferred":
                XCTAssertTrue(document.contains("No admitted lanes returned."))
                XCTAssertTrue(document.contains("unselected_dependency"))
                XCTAssertTrue(document.contains("blocked_by_dependency"))
            default:
                XCTAssertTrue(document.contains("No admitted lanes returned."))
                XCTAssertTrue(document.contains("cycle"))
            }
        }
        XCTAssertEqual(seenCases, ["admitted/false", "admitted/true", "deferred/false", "deferred/true", "excluded/false", "excluded/true"])
        XCTAssertEqual(seenIDs.count, 6)
    }
}
