import XCTest
@testable import Commandem

// The Bridge root tab: GET /api/bridge decoded exactly as the Go handler
// writes it, and the screen model that never draws unknown as zero (the same
// rules as web/src/format/bridge.ts).
final class MobileBridgeTests: XCTestCase {
    // Real output of buildBridge (cmd/commandem/web_bridge.go).
    private static let okJSON = #"""
{
  "generated_at": "2026-11-24T12:00:00Z",
  "tiles": [
    {
      "id": "waiting",
      "label": "Decisions",
      "state": "ok",
      "value": 2,
      "detail": "2 decisions",
      "help": "Approvals, plans, blocked runs and failed runs that are waiting on you. Quiet sessions are not counted here."
    },
    {
      "id": "running",
      "label": "Running",
      "state": "ok",
      "value": 1,
      "detail": "Planning or executing",
      "help": "Agent runs planning or executing now, from the run queue."
    },
    {
      "id": "queued",
      "label": "Queued",
      "state": "ok",
      "value": 1,
      "detail": "Waiting for the runner",
      "help": "Runs waiting in the queue for the runner."
    },
    {
      "id": "failed",
      "label": "Failed, last 24h",
      "state": "ok",
      "value": 1,
      "detail": "Failed or stopped",
      "help": "Runs that ended failed, stopped or rejected by their check in the last 24 hours, from the run receipts."
    }
  ],
  "cards": [
    {
      "project": "alpha",
      "waiting": 1,
      "running": 1,
      "queued": 0,
      "failed": 1,
      "rows": [
        {
          "kind": "waiting",
          "item_kind": "approval",
          "title": "waiting on your approval: Bash",
          "detail": "rm build",
          "age": "5m"
        },
        {
          "kind": "running",
          "title": "build",
          "detail": "executing",
          "run_id": "r1"
        },
        {
          "kind": "failed",
          "title": "lint",
          "detail": "error",
          "age": "2h 0m",
          "run_id": "x1"
        }
      ],
      "rows_total": 3
    },
    {
      "project": "beta",
      "waiting": 1,
      "running": 0,
      "queued": 1,
      "failed": 0,
      "rows": [
        {
          "kind": "waiting",
          "item_kind": "blocked",
          "title": "agent stopped and asked for you",
          "run_id": "r3"
        },
        {
          "kind": "queued",
          "title": "later",
          "detail": "queued",
          "run_id": "r7"
        }
      ],
      "rows_total": 2
    }
  ],
  "cards_total": 2,
  "card_cap": 6,
  "row_cap": 3,
  "sources": {
    "receipts": {
      "status": "ok"
    },
    "runs": {
      "status": "ok"
    },
    "waiting": {
      "status": "ok"
    }
  }
}
"""#

    // Real output of buildBridge (cmd/commandem/web_bridge.go).
    private static let unknownJSON = #"""
{
  "generated_at": "2026-11-24T12:00:00Z",
  "tiles": [
    {
      "id": "waiting",
      "label": "Decisions",
      "state": "ok",
      "value": 2,
      "detail": "2 decisions",
      "help": "Approvals, plans, blocked runs and failed runs that are waiting on you. Quiet sessions are not counted here."
    },
    {
      "id": "running",
      "label": "Running",
      "state": "unknown",
      "value": null,
      "detail": "Could not be read",
      "help": "Agent runs planning or executing now, from the run queue. The source could not be read, so the count is unknown, not zero.",
      "reason": "run store unreadable"
    },
    {
      "id": "queued",
      "label": "Queued",
      "state": "unknown",
      "value": null,
      "detail": "Could not be read",
      "help": "Runs waiting in the queue for the runner. The source could not be read, so the count is unknown, not zero.",
      "reason": "run store unreadable"
    },
    {
      "id": "failed",
      "label": "Failed, last 24h",
      "state": "unknown",
      "value": null,
      "detail": "Could not be read",
      "help": "Runs that ended failed, stopped or rejected by their check in the last 24 hours, from the run receipts. The source could not be read, so the count is unknown, not zero.",
      "reason": "receipts unreadable"
    }
  ],
  "cards": [
    {
      "project": "alpha",
      "waiting": 1,
      "running": null,
      "queued": null,
      "failed": null,
      "rows": [
        {
          "kind": "waiting",
          "item_kind": "approval",
          "title": "waiting on your approval: Bash",
          "detail": "rm build",
          "age": "5m"
        }
      ],
      "rows_total": 1
    },
    {
      "project": "beta",
      "waiting": 1,
      "running": null,
      "queued": null,
      "failed": null,
      "rows": [
        {
          "kind": "waiting",
          "item_kind": "blocked",
          "title": "agent stopped and asked for you",
          "run_id": "r3"
        }
      ],
      "rows_total": 1
    }
  ],
  "cards_total": 2,
  "card_cap": 6,
  "row_cap": 3,
  "sources": {
    "receipts": {
      "status": "error",
      "error": "receipts unreadable"
    },
    "runs": {
      "status": "error",
      "error": "run store unreadable"
    },
    "waiting": {
      "status": "ok"
    }
  }
}
"""#

    private func decode(_ json: String) throws -> BridgeResponse {
        try JSONDecoder().decode(BridgeResponse.self, from: Data(json.utf8))
    }

    // MARK: decoding

    func testDecisionsTileLabelAndDemoCountMatchTheInbox() {
        XCTAssertEqual(MobileBridgeScreen.tileDefs.first?.label, "Decisions")
        let waiting = DemoData.bridge.tiles.first { $0.id == "waiting" }
        XCTAssertEqual(waiting?.label, "Decisions")
        let decisions = DemoData.inbox.filter { $0.kind == "approval" || $0.kind == "plan" }.count
        XCTAssertEqual(waiting?.value, decisions, "demo tile must equal approvals plus plans on the demo inbox")
    }

    func testDecodesTheHandlerShape() throws {
        let r = try decode(Self.okJSON)
        XCTAssertEqual(r.tiles.map(\.id), ["waiting", "running", "queued", "failed"])
        XCTAssertEqual(r.tiles.map(\.value), [2, 1, 1, 1])
        XCTAssertEqual(r.tiles[0].label, "Decisions")
        XCTAssertEqual(r.cards.map(\.project), ["alpha", "beta"])
        XCTAssertEqual(r.cards[0].waiting, 1)
        XCTAssertEqual(r.cards[0].rows.map(\.kind), ["waiting", "running", "failed"])
        XCTAssertEqual(r.cards[0].rows[0].itemKind, "approval")
        XCTAssertEqual(r.cards[0].rows[1].runID, "r1")
        XCTAssertEqual(r.cardsTotal, 2)
        XCTAssertEqual(r.cardCap, 6)
        XCTAssertEqual(r.sources["runs"]?.status, "ok")
        XCTAssertNil(r.stale)
    }

    func testNullCountsDecodeAsNilNotZero() throws {
        let r = try decode(Self.unknownJSON)
        XCTAssertNil(r.tiles[1].value)
        XCTAssertEqual(r.tiles[1].state, "unknown")
        XCTAssertEqual(r.tiles[1].reason, "run store unreadable")
        XCTAssertEqual(r.cards[0].waiting, 1)
        XCTAssertNil(r.cards[0].running)
        XCTAssertEqual(r.sources["receipts"]?.error, "receipts unreadable")
    }

    func testUnknownFieldsAndMissingOptionalsDoNotBreakDecoding() throws {
        let r = try decode(#"{"generated_at":"x","tiles":[{"id":"waiting","label":"W","state":"ok","value":0,"detail":"","help":"","future":1}],"cards":[],"cards_total":0,"card_cap":6,"row_cap":3,"sources":{},"stale":true}"#)
        XCTAssertEqual(r.tiles[0].value, 0)
        XCTAssertEqual(r.stale, true)
    }

    // MARK: screen model

    func testTilesAreTheFixedFourInOrder() throws {
        let m = MobileBridgeScreen(data: try decode(Self.okJSON), phase: .ok, error: nil, filter: "")
        XCTAssertEqual(m.tiles.map(\.id), ["waiting", "running", "queued", "failed"])
        XCTAssertEqual(m.tiles.map(\.value), ["2", "1", "1", "1"])
        XCTAssertEqual(m.tiles.map(\.tone), [.needs, .neutral, .neutral, .failed])
    }

    func testLoadingShowsPlaceholdersNotZero() {
        let m = MobileBridgeScreen(data: nil, phase: .loading, error: nil, filter: "")
        XCTAssertEqual(m.tiles.map(\.value), ["...", "...", "...", "..."])
        XCTAssertTrue(m.tiles.allSatisfy { $0.tone == .loading })
    }

    func testFailedReadIsUnknownNotZero() {
        let m = MobileBridgeScreen(data: nil, phase: .failed, error: "offline", filter: "")
        XCTAssertEqual(m.tiles.map(\.value), ["Unknown", "Unknown", "Unknown", "Unknown"])
        XCTAssertTrue(m.tiles.allSatisfy { $0.tone == .unknown })
        XCTAssertTrue(m.tiles[0].help.contains("offline"))
        XCTAssertTrue(m.failureMessage?.contains("unknown, not zero") ?? false)
    }

    func testUnknownTileFromServerIsUnknownAndExplained() throws {
        let m = MobileBridgeScreen(data: try decode(Self.unknownJSON), phase: .ok, error: nil, filter: "")
        XCTAssertEqual(m.tiles.map(\.value), ["2", "Unknown", "Unknown", "Unknown"])
        XCTAssertEqual(m.notes, [
            "Running and Queued are unknown, not zero. run store unreadable",
            "Failed, last 24h is unknown, not zero. receipts unreadable",
        ])
        XCTAssertNil(m.cards[0].chips.first { $0.text.hasPrefix("running") && !$0.text.hasSuffix("unknown") })
        XCTAssertTrue(m.cards[0].chips.contains { $0.text == "running: unknown" })
    }

    func testPartialTileShowsLowerBound() throws {
        var r = try decode(Self.okJSON)
        r.tiles[3] = BridgeTile(id: "failed", label: "Failed, last 24h", state: "partial", value: 3,
                                detail: "At least 3; a source failed", help: "h", reason: "cut off")
        let m = MobileBridgeScreen(data: r, phase: .ok, error: nil, filter: "")
        XCTAssertEqual(m.tiles[3].value, "3+")
        XCTAssertEqual(m.notes, ["Failed, last 24h may be incomplete. cut off"])
    }

    func testStaleReadKeepsLastCounts() throws {
        let m = MobileBridgeScreen(data: try decode(Self.okJSON), phase: .stale, error: "timeout", filter: "")
        XCTAssertEqual(m.tiles[0].value, "2")
        XCTAssertEqual(m.staleMessage, "The last read failed (timeout). Showing the last counts that were read.")
    }

    func testZeroOnAReadSourceIsQuiet() throws {
        var r = try decode(Self.okJSON)
        r.tiles[1] = BridgeTile(id: "running", label: "Running", state: "ok", value: 0,
                                detail: "No run in flight", help: "", reason: nil)
        let m = MobileBridgeScreen(data: r, phase: .ok, error: nil, filter: "")
        XCTAssertEqual(m.tiles[1].value, "0")
        XCTAssertEqual(m.tiles[1].tone, .quiet)
    }

    func testCardChipsOmitZerosAndRowsCarryMeta() throws {
        let m = MobileBridgeScreen(data: try decode(Self.okJSON), phase: .ok, error: nil, filter: "")
        XCTAssertEqual(m.cards[0].chips.map(\.text), ["1 decision", "1 running", "1 failed in 24h"])
        XCTAssertEqual(m.cards[1].chips.map(\.text), ["1 decision", "1 queued"])
        XCTAssertEqual(m.cards[0].rows[0].kindLabel, "Decisions")
        XCTAssertEqual(m.cards[0].rows[0].meta, "rm build \u{00B7} 5m")
        XCTAssertEqual(m.cards[0].hiddenRows, 0)
    }

    func testDecisionChipPluralizes() {
        XCTAssertEqual(MobileBridgeScreen.chip("decisions", 2, singular: "decision", tone: .needs)?.text, "2 decisions")
        XCTAssertEqual(MobileBridgeScreen.chip("decisions", 1, singular: "decision", tone: .needs)?.text, "1 decision")
    }

    func testFilterNarrowsCardsCaseInsensitively() throws {
        let m = MobileBridgeScreen(data: try decode(Self.okJSON), phase: .ok, error: nil, filter: " BET ")
        XCTAssertEqual(m.cards.map(\.project), ["beta"])
        XCTAssertEqual(m.emptyMessage, nil)
        let none = MobileBridgeScreen(data: try decode(Self.okJSON), phase: .ok, error: nil, filter: "zzz")
        XCTAssertEqual(none.emptyMessage, "No active project matches \"zzz\".")
    }

    func testEmptyAndHiddenCardMessages() throws {
        var r = try decode(Self.okJSON)
        r.cards = []; r.cardsTotal = 0
        XCTAssertEqual(MobileBridgeScreen(data: r, phase: .ok, error: nil, filter: "").emptyMessage,
                       "Nothing is running or waiting.")
        r = try decode(Self.okJSON)
        r.cardsTotal = 9
        XCTAssertEqual(MobileBridgeScreen(data: r, phase: .ok, error: nil, filter: "").moreMessage,
                       "Showing 2 of 9 active projects.")
    }

    func testPhaseFromState() throws {
        let r = try decode(Self.okJSON)
        XCTAssertEqual(MobileBridgeReadPhase(hasData: false, hasError: false), .loading)
        XCTAssertEqual(MobileBridgeReadPhase(hasData: false, hasError: true), .failed)
        XCTAssertEqual(MobileBridgeReadPhase(hasData: true, hasError: true), .stale)
        XCTAssertEqual(MobileBridgeReadPhase(hasData: true, hasError: false), .ok)
        _ = r
    }

    func testDemoBridgeDecodesAndHasCards() {
        XCTAssertEqual(DemoData.bridge.tiles.count, 4)
        XCTAssertFalse(DemoData.bridge.cards.isEmpty)
    }
}
