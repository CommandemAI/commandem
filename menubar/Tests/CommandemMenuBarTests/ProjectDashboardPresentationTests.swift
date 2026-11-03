import Foundation
import XCTest
@testable import CommandemMenuBar

/// Pure synthetic values. No AppKit object, window, defaults, filesystem,
/// runtime controller, product binary, provider or owner data is instantiated.
final class ProjectDashboardPresentationTests: XCTestCase {
    private typealias Doc = ProjectDashboardDocument
    private func section(_ rows: [[String: Any]] = [], status: String = "unavailable",
                         reason: String = "Synthetic source unavailable", asOf: Any = NSNull(),
                         more: Bool = false) -> [String: Any] {
        ["status": status, "as_of": asOf, "reason": reason, "rows": rows, "has_more": more]
    }
    private func row(_ id: String = "synthetic-lane", model: Any = NSNull(), account: Any = NSNull(),
                     task: Any = NSNull(), agent: Any = "synthetic-agent", state: String = "busy", last: Any = NSNull()) -> [String: Any] {
        let hint: [String: Any] = ["available": true, "reason": "Synthetic capability hint is not authority"]
        return ["kind": "lane", "id": id, "agent": agent, "model": model, "account": account,
                "state": state, "live_verified": false, "current_task": task, "run_id": NSNull(),
                "session_id": "synthetic-session", "last_completed": last,
                "actions": ["open": hint, "steer": hint, "stop": hint]]
    }
    private func raw() -> [String: Any] {
        ["schema_version": 1, "project": ["name": "synthetic-project", "working_dir": "/synthetic/project"],
         "observed_at": "synthetic-collection-time",
         "tracker": section([row()], status: "available", reason: "Stored observations, not verified live"),
         "account_slots": ["status": "unavailable", "reason": "Synthetic capacity unavailable", "used": NSNull(), "limit": NSNull()],
         "missions": section([], status: "available", reason: "Saved intent only"),
         "news": section(reason: "Synthetic News unavailable"),
         "needs_you": section(reason: "Synthetic Inbox unavailable"),
         "health": ["status": "unavailable", "as_of": NSNull(), "reason": "Synthetic health unavailable", "project": NSNull()],
         "usage": section(reason: "Synthetic usage unavailable"), "limits": ["Synthetic source limit"], "sources": [:]]
    }
    private func snapshot(_ raw: [String: Any]) throws -> ProjectDashboardSnapshot {
        try ProjectDashboardSnapshot.decode(JSONSerialization.data(withJSONObject: raw), expectedProject: "synthetic-project")
    }
    private func presentation(_ raw: [String: Any], project: String = "synthetic-owner-project",
                              navigation: [Doc.Section: Doc.Action] = [:]) throws -> Doc.Input {
        ProjectDashboardPresentation.make(try snapshot(raw), project: .init(project),
                                          publication: .init("synthetic-publication"), navigation: navigation)
    }
    private func blocks(_ input: Doc.Input, _ section: Doc.Section) throws -> [Doc.Block] {
        try XCTUnwrap(input.sections.first { $0.section == section }).blocks
    }
    private func text(_ input: Doc.Input, _ section: Doc.Section) throws -> String {
        try blocks(input, section).map(\.text).joined(separator: "\n")
    }

    func testUnknownSlotsModelAccountAndSourceTimesRemainDistinct() throws {
        var rawValue = raw()
        rawValue["tracker"] = section([row(agent: NSNull())], status: "available")
        let input = try presentation(rawValue)
        XCTAssertEqual(input.sections.map(\.section), [.needsYou, .tracker, .nowNext, .news, .health])
        let tracker = try text(input, .tracker)
        XCTAssertTrue(tracker.contains("Agent: Unknown (not supplied)"))
        XCTAssertTrue(tracker.contains("Observed model: Unknown (not supplied)"))
        XCTAssertTrue(tracker.contains("Account: Unknown (not supplied)"))
        XCTAssertTrue(tracker.contains("Account slots: used Unknown; limit Unknown"))
        XCTAssertFalse(tracker.contains("used 0")); XCTAssertFalse(tracker.contains("limit 0"))
        XCTAssertTrue(tracker.contains("Source as of: Unknown (not supplied)"))
        XCTAssertTrue(tracker.contains("Collection observed at: synthetic-collection-time (collection time only)"))
        XCTAssertTrue(tracker.contains("Synthetic usage unavailable"))
        let needs = try text(input, .needsYou), news = try text(input, .news)
        XCTAssertTrue(needs.contains("Synthetic Inbox unavailable")); XCTAssertTrue(news.contains("Synthetic News unavailable"))
        XCTAssertTrue(needs.contains("not an all-clear")); XCTAssertTrue(news.contains("Synthetic News unavailable"))
        XCTAssertTrue(input.sections.flatMap(\.blocks).allSatisfy { $0.action == nil })
    }

    func testReportedWorkAndHintsNeverBecomeExecutionOrActionAuthority() throws {
        var value = raw()
        value["tracker"] = section([row(model: "reported-model", account: "reported-profile", state: "busy"),
                                    row("synthetic-other-lane", model: "other-reported-model", account: "other-reported-profile", state: "idle")],
                                   status: "stale", reason: "Synthetic stale observation", asOf: "synthetic-source-time")
        value["account_slots"] = ["status": "available", "reason": "Synthetic explicit zeros", "used": 0, "limit": 0]
        let input = try presentation(value), tracker = try text(input, .tracker)
        XCTAssertTrue(tracker.contains("Observed model: reported-model")); XCTAssertTrue(tracker.contains("Account: reported-profile"))
        XCTAssertTrue(tracker.contains("Account: other-reported-profile"))
        XCTAssertEqual(try blocks(input, .tracker).count, 3, "Same-provider supplied rows are displayed separately, never merged")
        XCTAssertTrue(tracker.contains("Reported state: busy")); XCTAssertTrue(tracker.contains("Liveness: Unverified"))
        XCTAssertTrue(tracker.contains("Reported current task: Unknown (not supplied)"))
        XCTAssertTrue(tracker.contains("Last completed task: Unknown (not supplied)"))
        XCTAssertTrue(tracker.contains("Source status: stale")); XCTAssertTrue(tracker.contains("Source as of: synthetic-source-time"))
        XCTAssertTrue(tracker.contains("used 0; limit 0"), "Actual supplied zero remains distinct from null")
        XCTAssertTrue(tracker.contains("Steer — Unavailable: exact native route and authority are not bound"))
        XCTAssertTrue(tracker.contains("Stop — Unavailable: exact native route and authority are not bound"))
        XCTAssertTrue(try blocks(input, .tracker).allSatisfy { $0.action == nil }, "Even all-true Go capability hints are not routes")
    }

    func testMissionOrderRawProgressAndQualifiedDuplicateIdentityRemainLiteral() throws {
        var value = raw()
        value["missions"] = section([
            ["id": "synthetic-duplicate", "title": "First supplied", "status": "later", "done": -1, "total": 0],
            ["id": "synthetic-duplicate", "title": "Second supplied", "status": "now", "done": 9, "total": 2]
        ], status: "available")
        let input = try presentation(value), missionBlocks = try blocks(input, .nowNext)
        XCTAssertTrue(missionBlocks[1].text.contains("First supplied")); XCTAssertTrue(missionBlocks[2].text.contains("Second supplied"))
        XCTAssertTrue(missionBlocks[1].text.contains("Reported status: later"))
        XCTAssertTrue(missionBlocks[1].text.contains("Reported progress: -1/0"))
        XCTAssertTrue(missionBlocks[2].text.contains("Reported progress: 9/2"))
        XCTAssertEqual(missionBlocks[1].id, missionBlocks[2].id, "Duplicate source identities remain duplicate for Document refusal")
        let otherProject = try presentation(value, project: "synthetic-other-owner")
        XCTAssertNotEqual(missionBlocks[1].id, try blocks(otherProject, .nowNext)[1].id)
        let composed = try presentation(value, project: "é"), decomposed = try presentation(value, project: "e\u{301}")
        XCTAssertNotEqual(try blocks(composed, .nowNext)[1].id, try blocks(decomposed, .nowNext)[1].id,
                          "Byte-exact project identity must survive key qualification")
    }

    func testTypedSavedStaleFactsLastCompletionAndDuplicateNewsRemainSourceEvidence() throws {
        var value = raw()
        value["news"] = section([
            ["id": "duplicate-source-id", "kind": "saved-kind", "project": "synthetic-project", "ts": "saved-news-time", "title": "First saved update", "url": "file:///synthetic-never-open"],
            ["id": "duplicate-source-id", "kind": "saved-kind", "project": "synthetic-project", "ts": "saved-news-time", "title": "Second saved update"]
        ], status: "stale", reason: "Synthetic stale News", more: true)
        value["needs_you"] = section([["unexpected": "NEVER_DISPLAY_OPAQUE_INBOX"]], status: "future-status")
        value["usage"] = section([["unexpected": "NEVER_DISPLAY_OPAQUE_USAGE"]], reason: "Synthetic usage refusal")
        value["tracker"] = section([row(last: ["run_id": "supplied-completed-run", "task": "Supplied completed task", "reason": "saved-reason", "finished_at": "saved-finished-time"])], status: "stale")
        value["sources"] = ["saved_project": ["status": "stale", "as_of": "source-map-time", "reason": "saved source reason"]]
        value["health"] = ["status": "stale", "as_of": "saved-health-time", "reason": "Saved observation stale",
            "project": ["git": ["branch": "saved-branch", "dirty": true, "ahead": 2, "behind": 1],
                        "monitor": ["url": "https://synthetic.invalid/never-fetch", "status": "down", "last_checked": "saved-check-time"],
                        "last_action": "saved-check", "last_action_time": "saved-action-time", "workbench_count": 3]]
        let input = try presentation(value)
        let all = input.sections.flatMap(\.blocks).map(\.text).joined(separator: "\n")
        XCTAssertFalse(all.contains("NEVER_DISPLAY_OPAQUE")); XCTAssertFalse(all.contains("file:///")); XCTAssertFalse(all.contains("https://"))
        XCTAssertTrue(try text(input, .tracker).contains("Last completed task: Supplied completed task"))
        XCTAssertTrue(try text(input, .tracker).contains("Reported current task: Unknown (not supplied)"))
        XCTAssertTrue(try text(input, .health).contains("Saved Git branch: saved-branch"))
        XCTAssertTrue(try text(input, .health).contains("Saved monitor status: down"))
        XCTAssertTrue(try text(input, .health).contains("Source status: stale"))
        XCTAssertTrue(try text(input, .health).contains("source-map-time"))
        XCTAssertTrue(try text(input, .health).contains("does not establish current healthy status"))
        let news = try blocks(input, .news)
        XCTAssertTrue(news[1].text.contains("First saved update")); XCTAssertTrue(news[2].text.contains("Second saved update"))
        XCTAssertEqual(news[1].id, news[2].id, "Duplicate source IDs remain ambiguous, never occurrence/seen identity")
        XCTAssertTrue(news.allSatisfy { $0.action == nil })
    }

    func testLocalCapsGoHasMoreAndOnlyCallerSuppliedNavigationAreDisclosed() throws {
        var value = raw()
        value["tracker"] = section((0..<12).map { row("synthetic-lane-\($0)") }, status: "available", more: true)
        value["missions"] = section((0..<8).map { ["id": "m-synthetic-\($0)", "title": "Saved item \($0)", "status": "next", "done": 0, "total": 1] }, status: "available", more: true)
        let nav = Doc.Action(id: .init("supplied-safe-open-news"), title: "Open News", enabled: true, unavailableReason: nil)
        let input = try presentation(value, navigation: [.news: nav])
        XCTAssertEqual(try blocks(input, .tracker).count, Doc.Section.tracker.limit)
        XCTAssertEqual(try blocks(input, .nowNext).count, Doc.Section.nowNext.limit)
        XCTAssertTrue(try text(input, .tracker).contains("Displaying 7 of 12 supplied rows"))
        XCTAssertTrue(try text(input, .nowNext).contains("Displaying 3 of 8 supplied rows"))
        XCTAssertTrue(try text(input, .tracker).contains("additional rows beyond this response; total is unknown"))
        let actions = input.sections.flatMap(\.blocks).compactMap(\.action)
        XCTAssertEqual(actions.count, 1); XCTAssertEqual(actions.first?.id, nav.id)
        XCTAssertEqual(try blocks(input, .news).last?.action?.title, "Open News")
        for section in input.sections { XCTAssertLessThanOrEqual(section.blocks.count, section.section.limit) }
    }

    func testFirstNowAndFirstNextSurviveCapsWithoutPromotingStoredTask() throws {
        var value = raw()
        value["missions"] = section((0..<6).map { index in
            ["id": "m-explicit-\(index)", "title": "Supplied mission \(index)", "status": index < 3 ? "now" : "next", "done": 0, "total": 1]
        }, status: "available", more: true)
        var queued = row(state: "queued")
        queued["recorded_task"] = "Stored queued task"
        value["tracker"] = section([queued], status: "available")
        let nav = Doc.Action(id: .init("safe-open-missions"), title: "Open Missions", enabled: true, unavailableReason: nil)
        let input = try presentation(value, navigation: [.nowNext: nav])
        let missions = try text(input, .nowNext)
        XCTAssertTrue(missions.contains("Supplied mission 0")); XCTAssertTrue(missions.contains("Supplied mission 3"))
        XCTAssertFalse(missions.contains("Mission: Supplied mission 1"))
        XCTAssertTrue(missions.contains("Now summary: 1 of 3 supplied rows; Next summary: 1 of 3 supplied rows"))
        XCTAssertTrue(missions.contains("no complete Next-list claim"))
        let tracker = try text(input, .tracker)
        XCTAssertTrue(tracker.contains("Reported current task: Unknown (not supplied)"))
        XCTAssertTrue(tracker.contains("Stored task label (not execution evidence): Stored queued task"))
        XCTAssertFalse(tracker.contains("Reported current task: Stored queued task"))
    }

    func testOversizedFieldsAreBoundedAndMissingIDsAreNeverInvented() throws {
        var value = raw()
        let large = String(repeating: "e\u{301}", count: 100_000)
        var oversized = row(String(repeating: "id", count: 300), model: large, account: large, task: large, state: large,
                            last: ["run_id": large, "task": large, "reason": large, "finished_at": large])
        oversized["recorded_task"] = large
        value["tracker"] = section([row(""), oversized],
                                   status: large, reason: large, asOf: large, more: true)
        value["observed_at"] = large
        value["account_slots"] = ["status": large, "reason": large, "used": Int.max, "limit": Int.max]
        value["usage"] = section([["unknown": "opaque"]], status: large, reason: large, asOf: large, more: true)
        let input = try presentation(value), tracker = try blocks(input, .tracker)
        XCTAssertFalse(tracker[1].id.usable); XCTAssertFalse(tracker[2].id.usable)
        for (section, block) in input.sections.flatMap({ section in section.blocks.map { (section.section, $0) } }) {
            XCTAssertLessThanOrEqual(block.text.utf8.count, Doc.blockByteLimit(for: section),
                                     "Mandatory metadata/coverage must fit before the document applies its own cap")
            XCTAssertFalse(block.text.unicodeScalars.contains { $0.value == 0xFFFD })
        }
        XCTAssertTrue(tracker[0].text.contains("additional rows beyond this response; total is unknown"))
        XCTAssertTrue(tracker[0].text.contains("Usage source:"))
    }

    func testBoundedGoShapedTaskPreviewsSurviveEachFieldAndAllThreeTogether() throws {
        let full = String(repeating: "x", count: 4096)
        let suffix = " … [preview; \(full.utf8.count) UTF-8 bytes total]"
        let supplied = String(full.prefix(256)) + suffix
        XCTAssertLessThanOrEqual(supplied.utf8.count, 512)
        // Synthetic proposed Go-shaped values, not a claim that current Go emitted them.
        for field in ["current", "recorded", "completed", "all"] {
            var lane = row(state: "Executing")
            if field == "current" || field == "all" { lane["current_task"] = supplied }
            if field == "recorded" || field == "all" { lane["recorded_task"] = supplied }
            if field == "completed" || field == "all" {
                lane["last_completed"] = ["run_id": "synthetic-completed-run", "task": supplied,
                    "reason": "Synthetic saved completion", "finished_at": "synthetic-finished"]
            }
            var value = raw(); value["tracker"] = section([lane], status: "available")
            let decoded = try snapshot(value)
            let decodedRow = try XCTUnwrap(decoded.tracker.rows.first)
            var expected: [(String, String)] = []
            if field == "current" || field == "all" {
                let actual = try XCTUnwrap(decodedRow.currentTask)
                XCTAssertEqual(actual, supplied); XCTAssertTrue(actual.hasSuffix(suffix))
                expected.append(("Reported current task: ", actual))
            }
            if field == "recorded" || field == "all" {
                let actual = try XCTUnwrap(decodedRow.recordedTask)
                XCTAssertEqual(actual, supplied); XCTAssertTrue(actual.hasSuffix(suffix))
                expected.append(("Stored task label (not execution evidence): ", actual))
            }
            if field == "completed" || field == "all" {
                let actual = try XCTUnwrap(decodedRow.lastCompleted?.task)
                XCTAssertEqual(actual, supplied); XCTAssertTrue(actual.hasSuffix(suffix))
                expected.append(("Last completed task: ", actual))
            }
            let input = ProjectDashboardPresentation.make(decoded, project: .init("synthetic-owner-project"),
                publication: .init("synthetic-publication"))
            let renderedRow = try XCTUnwrap(try blocks(input, .tracker).dropFirst().first)
            XCTAssertTrue(expected.allSatisfy { renderedRow.text.contains($0.0 + $0.1) },
                          "\(field): full supplied task prefix AND exact preview suffix must survive; generic notice alone is insufficient")
        }
    }

    func testShortAndNilTaskFieldsNeverAcquireFalseExcerptDisclosure() throws {
        for short in [false, true] {
            var lane = row(state: "Executing")
            if short {
                lane["current_task"] = "Synthetic short current"
                lane["recorded_task"] = "Synthetic short stored"
                lane["last_completed"] = ["run_id": "synthetic-completed-run", "task": "Synthetic short completed",
                    "reason": "Synthetic completion", "finished_at": "synthetic-finished"]
            }
            var value = raw(); value["tracker"] = section([lane], status: "available")
            let result = try text(presentation(value), .tracker)
            XCTAssertFalse(result.contains("Task text is an excerpt; full stored descriptions are not shown."))
            XCTAssertFalse(result.contains("[preview;"))
            if short {
                XCTAssertTrue(result.contains("Reported current task: Synthetic short current"))
                XCTAssertTrue(result.contains("Stored task label (not execution evidence): Synthetic short stored"))
                XCTAssertTrue(result.contains("Last completed task: Synthetic short completed"))
            } else {
                XCTAssertTrue(result.contains("Reported current task: Unknown (not supplied)"))
                XCTAssertTrue(result.contains("Stored task label (not execution evidence): Unknown (not supplied)"))
                XCTAssertTrue(result.contains("Last completed task: Unknown (not supplied)"))
            }
        }
    }
}
