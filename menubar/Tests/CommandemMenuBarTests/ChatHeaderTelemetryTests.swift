import XCTest
@testable import CommandemMenuBar

/// The chat-header context meter must not lie about occupancy. `promptTokens`
/// sums tokens across every internal model call within one turn, so it can
/// exceed the context window -- an occupancy reading cannot. Above 100% the
/// meter relabels to a per-turn spend figure and drops the /compact nudge
/// (compacting the conversation cannot shrink per-turn tool-call round trips).
/// The cost figure's tooltip must carry the flat-rate caveat. (Mission 673.)
@MainActor
final class ChatHeaderTelemetryTests: XCTestCase {
    typealias Meter = ChatHeaderTelemetry.ContextMeter

    // 673.1 -- the reproducer: cumulative turn spend above the window.
    func testOverHundredPercentReadsAsCumulativeTurnSpendNotOccupancy() {
        // 250k prompt tokens against a 200k window is 125%: impossible as
        // occupancy, so it is cumulative spend across internal tool-call turns.
        let meter = Meter(promptTokens: 250_000, outputTokens: 1_200, contextWindow: 200_000)
        XCTAssertEqual(meter.pct, 125)
        XCTAssertTrue(meter.isCumulativeTurnSpend,
                      "prompt tokens above the window cannot be occupancy")

        // The compact label must stop implying occupancy: no "/window" ratio,
        // no percent sign.
        XCTAssertFalse(meter.label.contains("%"),
                       "cumulative label must not show a percentage of the window")
        XCTAssertFalse(meter.label.contains("/"),
                       "cumulative label must not show an X/window occupancy ratio")
        XCTAssertTrue(meter.label.contains("turn"),
                      "cumulative label must frame the figure as per-turn spend")
        XCTAssertTrue(meter.label.contains("250.0k"))

        // No alarming warn tint -- this is not a "context full, compact now" state.
        XCTAssertFalse(meter.isWarn)

        // The tooltip must NOT fire the /compact nudge, and must explain the
        // number is turn spend, not occupancy.
        XCTAssertFalse(meter.help.contains("/compact"),
                       "the compact nudge must not fire for cumulative turn spend")
        XCTAssertFalse(meter.help.contains("Compact conversation"),
                       "the compact menu nudge must not fire for cumulative turn spend")
        XCTAssertFalse(meter.help.contains("Context:"),
                       "the occupancy 'Context:' framing must be dropped above 100%")
        XCTAssertTrue(meter.help.contains("turn SPEND"))
        XCTAssertTrue(meter.help.lowercased().contains("will not reduce"),
                      "the tooltip must say compacting will not help here")
    }

    // 673.1 -- the ordinary case is unchanged (occupancy, nudge present).
    func testUnderHundredPercentStillReadsAsOccupancyWithCompactNudge() {
        let meter = Meter(promptTokens: 42_000, outputTokens: 1_200, contextWindow: 200_000)
        XCTAssertEqual(meter.pct, 21)
        XCTAssertFalse(meter.isCumulativeTurnSpend)
        XCTAssertEqual(meter.label, "42.0k/200.0k · 21%",
                       "occupancy label is unchanged so the existing snapshot holds")
        XCTAssertFalse(meter.isWarn)
        XCTAssertTrue(meter.help.contains("Context: 42000 of 200000 tokens used"))
        XCTAssertTrue(meter.help.contains("Compact conversation"),
                      "occupancy keeps the compact nudge")
    }

    // 673.1 -- near-full occupancy keeps the warn tint AND the compact nudge.
    func testNearFullOccupancyWarnsAndStillNudgesCompact() {
        let meter = Meter(promptTokens: 180_000, outputTokens: 900, contextWindow: 200_000)
        XCTAssertEqual(meter.pct, 90)
        XCTAssertFalse(meter.isCumulativeTurnSpend)
        XCTAssertTrue(meter.isWarn, "occupancy at/over 80% earns the warn tint")
        XCTAssertTrue(meter.help.contains("Compact conversation"))
    }

    // 673.1 -- the boundary: exactly 100% is still occupancy; just over flips.
    func testHundredPercentBoundary() {
        // Exactly at the window is valid occupancy (100% full): keep the nudge.
        let full = Meter(promptTokens: 200_000, outputTokens: 0, contextWindow: 200_000)
        XCTAssertEqual(full.pct, 100)
        XCTAssertFalse(full.isCumulativeTurnSpend, "exactly at the window is still valid occupancy")
        XCTAssertTrue(full.label.contains("100%"))
        XCTAssertTrue(full.help.contains("Compact conversation"))

        // One token over the window cannot be occupancy -> cumulative. (The
        // predicate is an exact token comparison, so a float-rounded 100% pct
        // never decides this on its own.)
        let over = Meter(promptTokens: 200_001, outputTokens: 0, contextWindow: 200_000)
        XCTAssertTrue(over.isCumulativeTurnSpend, "over the window is cumulative spend")
        XCTAssertFalse(over.help.contains("Compact conversation"))
        XCTAssertFalse(over.label.contains("%"))
    }

    // 673.2 -- the cost tooltip carries the flat-rate caveat.
    func testCostTooltipCarriesFlatRateCaveat() {
        let tip = ChatHeaderTelemetry.costTooltip
        XCTAssertTrue(tip.lowercased().contains("flat-rate"),
                      "the cost tooltip must name the flat-rate plan caveat")
        XCTAssertTrue(tip.lowercased().contains("list pricing"),
                      "it must say the estimate is vs published list pricing")
        XCTAssertTrue(tip.lowercased().contains("relative"),
                      "it must point the user at relative analysis")
        XCTAssertFalse(tip.contains("—"), "no em-dashes in user-facing strings (CLAUDE.md)")
    }

    // The session id moved off the header row onto the connection dot
    // (owner, 2026-10-08): the tooltip must carry the FULL id plus the copy
    // affordance, and say nothing about a session before one exists.
    func testConnectionHelpCarriesSessionIDAndCopyHint() {
        let help = ChatHeaderTelemetry.connectionHelp(
            connected: true, sessionID: "a7a87311-0000-4000-8000-000000000000")
        XCTAssertTrue(help.contains("a7a87311-0000-4000-8000-000000000000"))
        XCTAssertTrue(help.contains("Click to copy"))
        XCTAssertEqual(ChatHeaderTelemetry.connectionHelp(connected: false, sessionID: ""),
                       "Disconnected")
    }
}
