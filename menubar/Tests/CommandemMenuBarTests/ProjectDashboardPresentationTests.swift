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
        XCTAssertTrue(tracker.contains("unknown agent"))
        XCTAssertFalse(tracker.contains("· account "), "An unsupplied account is omitted, never invented")
        XCTAssertTrue(tracker.contains("Per-account limits and usage aren't tracked yet."))
        XCTAssertFalse(tracker.contains("used 0")); XCTAssertFalse(tracker.contains("limit 0"))
        XCTAssertFalse(tracker.contains("Source status:"), "Plain-text source plumbing is not shown")
        XCTAssertFalse(tracker.contains("Collection observed at"))
        // Usage reasons are no longer echoed: one plain line says it is not tracked.
        let needs = try text(input, .needsYou), news = try text(input, .news)
        XCTAssertTrue(needs.contains("Synthetic Inbox unavailable")); XCTAssertTrue(news.contains("Synthetic News unavailable"))
        XCTAssertTrue(needs.contains("not an all-clear")); XCTAssertTrue(news.contains("not an all-clear"))
        XCTAssertTrue(input.sections.flatMap(\.blocks).allSatisfy { $0.action == nil })
    }

    func testReportedWorkAndHintsNeverBecomeExecutionOrActionAuthority() throws {
        var value = raw()
        value["tracker"] = section([row(model: "reported-model", account: "reported-profile", state: "busy"),
                                    row("synthetic-other-lane", model: "other-reported-model", account: "other-reported-profile", state: "idle")],
                                   status: "stale", reason: "Synthetic stale observation", asOf: "synthetic-source-time")
        value["account_slots"] = ["status": "available", "reason": "Synthetic explicit zeros", "used": 0, "limit": 0]
        let input = try presentation(value), tracker = try text(input, .tracker)
        XCTAssertTrue(tracker.contains("reported-model")); XCTAssertTrue(tracker.contains("account reported-profile"))
        XCTAssertTrue(tracker.contains("account other-reported-profile"))
        XCTAssertEqual(try blocks(input, .tracker).count, 3, "Same-provider supplied rows are displayed separately, never merged")
        XCTAssertTrue(tracker.contains("· busy")); XCTAssertTrue(tracker.contains("not live status"))
        XCTAssertFalse(tracker.contains("Reported current task:"))
        XCTAssertFalse(tracker.contains("Last completed task:"))
        XCTAssertTrue(tracker.contains("no task recorded"))
        XCTAssertTrue(tracker.contains("Saved data that may be out of date")); XCTAssertTrue(tracker.contains("synthetic-source-time"))
        XCTAssertTrue(tracker.contains("used 0; limit 0"), "Actual supplied zero remains distinct from null")
        XCTAssertTrue(tracker.contains("To control a lane, open its chat."), "the limitation is stated once, at the top of the section")
        XCTAssertEqual(tracker.components(separatedBy: "not live status").count - 1, 1, "and never repeated per row")
        XCTAssertTrue(try blocks(input, .tracker).allSatisfy { $0.action == nil }, "Even all-true Go capability hints are not routes")
    }

    func testIdenticalTasklessLanesCollapseToOneHonestLine() throws {
        var value = raw()
        let identical = (0..<4).map { row("empty-\($0)", agent: "claude", state: "unknown") }
        value["tracker"] = section(identical + [row("with-task", task: "Ship the thing", agent: "claude", state: "unknown")],
                                   status: "available")
        let input = try presentation(value)
        let rows = try blocks(input, .tracker).dropFirst()
        XCTAssertEqual(rows.count, 2, "four task-less claude lanes become one line; the lane with a task stays")
        let collapsed = try XCTUnwrap(rows.first { $0.text.contains("no task recorded") })
        XCTAssertEqual(collapsed.text, "4 Claude lanes · state unknown · no task recorded")
        XCTAssertTrue(rows.contains { $0.text.hasPrefix("Ship the thing") }, "a lane with a task is never merged")
        XCTAssertTrue(collapsed.text.contains("unknown"), "unknown stays visible, never implied healthy or idle")
        XCTAssertFalse(collapsed.text.contains("idle")); XCTAssertFalse(collapsed.text.contains("healthy"))
    }

    func testSingleTasklessLaneKeepsTodaysLineAndIdentity() throws {
        var value = raw()
        value["tracker"] = section([row("only", agent: "claude", state: "unknown")], status: "available")
        let rows = try blocks(try presentation(value), .tracker).dropFirst()
        XCTAssertEqual(rows.map(\.text), ["Lane · claude · unknown · no task recorded"])
    }

    func testTasklessLanesWithDistinctAgentsOrStatesStaySeparate() throws {
        var value = raw()
        value["tracker"] = section([row("a1", agent: "claude", state: "unknown"), row("a2", agent: "claude", state: "unknown"),
                                    row("b1", agent: "codex", state: "unknown"), row("b2", agent: "codex", state: "unknown"),
                                    row("c1", agent: "claude", state: "busy"), row("d1", agent: "claude", state: "idle")],
                                   status: "available")
        let texts = try blocks(try presentation(value), .tracker).dropFirst().map(\.text)
        XCTAssertEqual(texts, ["2 Claude lanes · state unknown · no task recorded",
                               "2 Codex lanes · state unknown · no task recorded",
                               "Lane · claude · busy · no task recorded",
                               "Lane · claude · idle · no task recorded"])
    }

    func testStalledAndBlockedTasklessLanesStaySeparateFromUnknownAndGroupsWarn() throws {
        var value = raw()
        value["tracker"] = section([row("u1", agent: "claude", state: "unknown"), row("u2", agent: "claude", state: "unknown"),
                                    row("s1", agent: "claude", state: "stalled"), row("s2", agent: "claude", state: "stalled"),
                                    row("b1", agent: "claude", state: "blocked")], status: "available")
        let rows = Array(try blocks(try presentation(value), .tracker).dropFirst())
        XCTAssertEqual(rows.map(\.text), ["2 Claude lanes · state unknown · no task recorded",
                                          "2 Claude lanes · state stalled · no task recorded",
                                          "Lane · claude · blocked · no task recorded"])
        XCTAssertEqual(rows[0].role, .secondary, "unknown stays visible but is not painted as a problem")
        XCTAssertEqual(rows[1].role, .warning, "a collapsed stalled group must not look like a quiet row")
    }

    func testCollapsedRowsStillCountAgainstTheRowCapAndKeepFirstLaneAnchor() throws {
        var value = raw()
        value["tracker"] = section((0..<12).map { row("empty-\($0)", agent: "claude", state: "unknown") }, status: "available", more: true)
        let input = try presentation(value)
        let all = try blocks(input, .tracker)
        XCTAssertTrue(all.dropFirst().first?.text.hasPrefix("7 Claude lanes") == true, "only the 7 rows inside the cap are counted")
        XCTAssertTrue(all[0].text.contains("Showing 7 of 12+"), "coverage keeps counting records, not display lines")
        XCTAssertLessThanOrEqual(all.count, Doc.Section.tracker.limit)
    }

    func testMissionOrderRawProgressAndQualifiedDuplicateIdentityRemainLiteral() throws {
        var value = raw()
        value["missions"] = section([
            ["id": "synthetic-duplicate", "title": "First supplied", "status": "later", "done": -1, "total": 0],
            ["id": "synthetic-duplicate", "title": "Second supplied", "status": "now", "done": 9, "total": 2]
        ], status: "available")
        let input = try presentation(value), missionBlocks = try blocks(input, .nowNext)
        XCTAssertTrue(missionBlocks[0].text.contains("First supplied")); XCTAssertTrue(missionBlocks[1].text.contains("Second supplied"))
        XCTAssertTrue(missionBlocks[0].text.contains("Later · -1 of 0 tasks done"), "raw progress stays literal, in plain words")
        XCTAssertTrue(missionBlocks[1].text.contains("Now · 9 of 2 tasks done"))
        XCTAssertEqual(missionBlocks[0].id, missionBlocks[1].id, "Duplicate source identities remain duplicate for Document refusal")
        let otherProject = try presentation(value, project: "synthetic-other-owner")
        XCTAssertNotEqual(missionBlocks[0].id, try blocks(otherProject, .nowNext)[0].id)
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
        XCTAssertTrue(try text(input, .tracker).contains("Supplied completed task"))
        XCTAssertFalse(try text(input, .tracker).contains("Reported current task:"))
        XCTAssertTrue(try text(input, .health).contains("saved-branch · uncommitted changes · 2 ahead, 1 behind origin"))
        XCTAssertTrue(try text(input, .health).contains("Monitor: down"))
        XCTAssertTrue(try text(input, .health).contains("Saved data that may be out of date"))
        XCTAssertTrue(try text(input, .health).contains("source-map-time"))
        XCTAssertFalse(try text(input, .health).contains("Source limit"), "the header already says these are saved records")
        let news = try blocks(input, .news)
        XCTAssertTrue(news[1].text.contains("First saved update")); XCTAssertTrue(news[2].text.contains("Second saved update"))
        XCTAssertEqual(news[1].id, news[2].id, "Duplicate source IDs remain ambiguous, never occurrence/seen identity")
        XCTAssertTrue(news.allSatisfy { $0.action == nil })
    }

    func testLocalCapsGoHasMoreAndOnlyCallerSuppliedNavigationAreDisclosed() throws {
        var value = raw()
        value["tracker"] = section((0..<12).map { row("synthetic-lane-\($0)", task: "Saved task \($0)") }, status: "available", more: true)
        value["missions"] = section((0..<8).map { ["id": "m-synthetic-\($0)", "title": "Saved item \($0)", "status": "next", "done": 0, "total": 1] }, status: "available", more: true)
        let nav = Doc.Action(id: .init("supplied-safe-open-news"), title: "Open News", enabled: true, unavailableReason: nil)
        let input = try presentation(value, navigation: [.news: nav])
        XCTAssertEqual(try blocks(input, .tracker).count, Doc.Section.tracker.limit)
        XCTAssertEqual(try blocks(input, .nowNext).count, Doc.Section.nowNext.limit)
        XCTAssertTrue(try text(input, .tracker).contains("Showing 7 of 12+"))
        XCTAssertTrue(try text(input, .nowNext).contains("Showing 3 of 8+"))
        XCTAssertTrue(try text(input, .tracker).contains("Open the full lane list for all"))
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
        XCTAssertFalse(missions.contains("Supplied mission 1"))
        XCTAssertTrue(missions.contains("Showing 2 of 6+. Open Missions for all."))
        let tracker = try text(input, .tracker)
        XCTAssertFalse(tracker.contains("Reported current task:"))
        XCTAssertTrue(tracker.contains("Stored queued task"))
        XCTAssertTrue(tracker.contains("Stored task label only; not evidence this work ran."))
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
        XCTAssertTrue(tracker[0].text.contains("Showing"))
        XCTAssertTrue(tracker[0].text.contains("Account slots: used"))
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
                expected.append(("", actual))
            }
            if field == "recorded" || field == "all" {
                let actual = try XCTUnwrap(decodedRow.recordedTask)
                XCTAssertEqual(actual, supplied); XCTAssertTrue(actual.hasSuffix(suffix))
                expected.append(("", actual))
            }
            if field == "completed" || field == "all" {
                let actual = try XCTUnwrap(decodedRow.lastCompleted?.task)
                XCTAssertEqual(actual, supplied); XCTAssertTrue(actual.hasSuffix(suffix))
                expected.append(("", actual))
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
                XCTAssertTrue(result.contains("Synthetic short current\n"), "the current task is the row title")
                XCTAssertTrue(result.contains("Stored label: Synthetic short stored"))
                XCTAssertTrue(result.contains("Last completed: Synthetic short completed"))
            } else {
                XCTAssertTrue(result.contains("no task recorded"))
                XCTAssertFalse(result.contains("Reported current task:"))
                XCTAssertFalse(result.contains("Last completed task:"))
            }
        }
    }

    // MARK: Overview polish (quiet healthy sources, plain problems, real Needs-you)

    private func make(_ raw: [String: Any], now: Date) throws -> Doc.Input {
        ProjectDashboardPresentation.make(try snapshot(raw), project: .init("synthetic-owner-project"),
                                          publication: .init("synthetic-publication"), now: now)
    }

    func testHealthySourceSaysNothingBeyondCompactAgeAndProblemsStayLoud() throws {
        let now = ISO8601DateFormatter().date(from: "2026-11-03T12:00:00Z")!
        var value = raw()
        value["missions"] = section([], status: "available", reason: "Saved local observation; no live probe performed.",
                                    asOf: "2026-11-03T11:55:00Z")
        value["news"] = section([], status: "stale", reason: "Synthetic stale News", asOf: "2026-11-03T08:00:00Z")
        let input = try make(value, now: now)
        let missions = try text(input, .nowNext)
        XCTAssertFalse(missions.contains("Updated"), "a healthy section is quiet; the header carries the one Updated line")
        for plumbing in ["Source status", "Source as of", "Source reason", "Collection observed", "no live probe performed"] {
            XCTAssertFalse(missions.contains(plumbing), "healthy source must not print \(plumbing)")
        }
        let news = try text(input, .news)
        XCTAssertTrue(news.contains("may be out of date")); XCTAssertTrue(news.contains("Last updated 4h ago"))
        XCTAssertTrue(news.contains("Synthetic stale News"), "the supplied reason is kept")
        XCTAssertEqual(try blocks(input, .news)[0].role, .warning)
        XCTAssertEqual(try blocks(input, .nowNext)[0].role, .secondary)
    }

    func testAgeFormatting() {
        let now = ISO8601DateFormatter().date(from: "2026-11-03T12:00:00Z")!
        XCTAssertEqual(ProjectDashboardPresentation.age("2026-11-03T11:59:50Z", now: now), "just now")
        XCTAssertEqual(ProjectDashboardPresentation.age("2026-11-03T11:00:00Z", now: now), "1h ago")
        XCTAssertEqual(ProjectDashboardPresentation.age("2026-11-01T12:00:00Z", now: now), "2d ago")
        XCTAssertNil(ProjectDashboardPresentation.age("not-a-time", now: now))
        XCTAssertEqual(ProjectDashboardPresentation.age("2026-11-03T11:55:00.000Z", now: now), "5m ago")
    }

    func testUnknownAccountSlotsAreOneLineReasonNotAWallOfUnknown() throws {
        let tracker = try text(presentation(raw()), .tracker)
        XCTAssertTrue(tracker.contains("aren't tracked yet"))
        XCTAssertFalse(tracker.contains("used Unknown")); XCTAssertFalse(tracker.contains("limit Unknown"))
        XCTAssertEqual(tracker.components(separatedBy: "Unknown").count - 1, 0, "no wall of Unknown")
    }

    func testNeedsYouClearReadsClearAndRealItemsAreShownByTitle() throws {
        var value = raw()
        value["needs_you"] = section([], status: "available",
                                     reason: "Nothing is waiting on you from approvals, plans or runs.")
        let clear = try text(presentation(value), .needsYou)
        XCTAssertTrue(clear.contains("Nothing is waiting on you")); XCTAssertFalse(clear.contains("not an all-clear"))
        value["needs_you"] = section([["kind": "plan", "title": "Approve the migration plan", "detail": "plan awaiting your approval", "ref": "r1"]],
                                     status: "available", reason: "Saved approvals, plans and runs that need you.")
        let input = try presentation(value)
        let rows = try blocks(input, .needsYou)
        XCTAssertEqual(rows[1].text, "Approve the migration plan\nplan · plan awaiting your approval")
        XCTAssertTrue(rows[1].emphasizeFirstLine)
        value["needs_you"] = section([], status: "unavailable", reason: "Could not read saved runs.")
        let down = try text(presentation(value), .needsYou)
        XCTAssertTrue(down.contains("Could not read saved runs")); XCTAssertTrue(down.contains("not an all-clear"))
    }

    func testHealthReadsAsPlainFactsNewsHashJoinsDetailLineAndEmptyCountIsOmitted() throws {
        let now = ISO8601DateFormatter().date(from: "2026-11-03T12:00:00Z")!
        var value = raw()
        value["health"] = ["status": "available", "as_of": "2026-11-03T11:58:00Z", "reason": "x",
            "project": ["git": ["branch": "main", "dirty": true, "ahead": 0, "behind": 0, "dirty_file_count": 6,
                                "fetched_at": "2026-11-03T11:50:00Z"],
                        "monitor": NSNull(), "last_action": "check passed", "last_action_time": "2026-11-03T11:00:00Z",
                        "workbench_count": 2]]
        value["news"] = section([["id": "n1", "kind": "commit", "project": "synthetic-project", "ts": "2026-11-03T10:00:00Z",
                                  "title": "Update README.md", "detail": "af817b5f"]], status: "available")
        value["missions"] = section([["id": "m1", "title": "Define the roadmap", "status": "now", "done": 0, "total": 0]], status: "available")
        let input = try make(value, now: now)
        let health = try text(input, .health)
        XCTAssertTrue(health.contains("main · 6 uncommitted · up to date with origin · fetched 10m ago"))
        XCTAssertTrue(health.contains("Last check: check passed · 1h ago"))
        for audit in ["Saved Git branch", "dirty:", "fetched as of", "does not establish"] {
            XCTAssertFalse(health.lowercased().contains(audit.lowercased()))
        }
        XCTAssertEqual(try blocks(input, .news)[0].text, "Update README.md\ncommit · 2h ago · af817b5f")
        XCTAssertEqual(try blocks(input, .nowNext)[0].text, "Define the roadmap\nNow")
    }

    // MARK: Independent-review blockers

    func testHeaderSaysWhenTheViewReadAndSectionsSayWhenTheirSourceChangedOnlyIfOlderThanAnHour() throws {
        let now = ISO8601DateFormatter().date(from: "2026-11-03T12:00:00Z")!
        var value = raw()
        value["observed_at"] = "2026-11-03T11:57:00Z"
        value["sources"] = [
            "lanes": ["status": "available", "as_of": "2026-11-03T11:58:00Z", "reason": "x"],
            "runs": ["status": "available", "as_of": "2026-10-13T12:00:00Z", "reason": "x"],
            "snapshot": ["status": "available", "as_of": "2026-10-13T12:00:00Z", "reason": "x"]]
        value["health"] = ["status": "available", "as_of": "2026-10-13T12:00:00Z", "reason": "x", "project": NSNull()]
        value["missions"] = section([], status: "available", asOf: "2026-11-03T11:30:00Z")
        let snap = try snapshot(value)
        XCTAssertEqual(ProjectDashboardPresentation.headerLine(snap, now: now), "Read 3m ago",
                       "an old source on a quiet project does not alarm the header")
        value["observed_at"] = "2026-11-03T12:00:00Z"
        XCTAssertEqual(ProjectDashboardPresentation.headerLine(try snapshot(value), now: now), "Read just now")
        let input = try make(value, now: now)
        XCTAssertTrue(try text(input, .health).contains("Last changed 21d ago"))
        XCTAssertFalse(try text(input, .nowNext).contains("Last changed"), "30 minutes is not older than an hour")
        XCTAssertFalse(try text(input, .tracker).contains("Last changed"), "the newest tracker store changed 2 minutes ago")
        XCTAssertFalse(try text(input, .tracker).lowercased().contains("fresh"))
        value["health"] = ["status": "stale", "as_of": "2026-10-13T12:00:00Z", "reason": "x", "project": NSNull()]
        XCTAssertEqual(ProjectDashboardPresentation.headerLine(try snapshot(value), now: now), "Read just now · health may be out of date")
    }

    func testNoFetchRecordedIsNotUpToDate() throws {
        let now = Date()
        var value = raw()
        value["health"] = ["status": "available", "as_of": NSNull(), "reason": "x",
            "project": ["git": ["branch": "main", "dirty": false, "ahead": 0, "behind": 0, "dirty_file_count": 0],
                        "monitor": NSNull(), "last_action": "", "last_action_time": NSNull(), "workbench_count": 0]]
        let health = try text(try make(value, now: now), .health)
        XCTAssertTrue(health.contains("main · clean · no fetch recorded"))
        XCTAssertFalse(health.contains("up to date"))
    }

    func testPartialNeedsYouShowsItsItemsAndNeverReadsClear() throws {
        var value = raw()
        value["needs_you"] = section([["kind": "approval", "title": "Bash: rm build", "detail": "", "ref": "a1"]],
                                     status: "partial", reason: "Approvals, plans and runs, but approvals could not be fully read (1 file(s) unreadable).")
        let input = try presentation(value)
        let blocks = try blocks(input, .needsYou)
        XCTAssertEqual(blocks[0].role, .warning); XCTAssertTrue(blocks[0].text.contains("Partly available"))
        XCTAssertTrue(blocks[1].text.hasPrefix("Bash: rm build"))
        value["needs_you"] = section([], status: "partial", reason: "Nothing found, but approvals could not be fully read; this is not an all-clear.")
        let empty = try text(presentation(value), .needsYou)
        XCTAssertTrue(empty.contains("not an all-clear")); XCTAssertFalse(empty.contains("Nothing is waiting"))
    }

    func testARealTitleStartingWithGoalOrTaskWordsKeepsItsPrefix() throws {
        var value = raw()
        value["tracker"] = section([row(task: "Goal: green builds")], status: "available")
        XCTAssertTrue(try text(presentation(value), .tracker).contains("Goal: green builds"))
        value["tracker"] = section([row(task: "TASK WIN-1: make it compile")], status: "available")
        let t = try text(presentation(value), .tracker)
        XCTAssertTrue(t.contains("make it compile")); XCTAssertFalse(t.contains("TASK WIN-1"))
    }
}
