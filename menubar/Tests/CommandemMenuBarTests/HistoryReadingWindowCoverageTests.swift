import XCTest
@testable import CommandemMenuBar

/// The selector keeps the rows on screen. The native publication step refuses a window that drops a visible
/// row or its coverage row, so a selection without them is fetched, "selected" and never shown: the silent
/// failure the combined notes-and-saved-turn page hit (RestoredHistoryAppKitPagingTests, 2026-11-13:
/// currentCost=11743 selectedUnits=42 gained=40, then status=publicationRefused).
@MainActor
final class HistoryReadingWindowCoverageTests: XCTestCase {
    override func tearDown() { HistoryReadingWindow.legacyCoverageOrderForTesting = false; super.tearDown() }

    private func fixture(rowCost: Int) throws -> (ordered: [HistoryReadingWindow.Entry], evidence: HistoryReadingWindow.Evidence,
                                                  visible: Set<UUID>, coverage: Set<UUID>) {
        let suite = "reading-coverage-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let priorDefaults = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = priorDefaults
            defaults.removePersistentDomain(forName: suite)
        }
        // Decode owned source rows through the same mapper as the native
        // positive, then let the actual document builder issue membership.
        // Costs/positions remain selector inputs; this is not native geometry
        // or an installed-view proof. Mounted publication checks stay separate.
        let messages = try (0..<80).map { index -> CommandemChat.ChatMessage in
            let object: [String: Any] = ["event": "message", "role": "assistant", "historical": true,
                "text": "Owned coverage source row \(index).", "source_id": "coverage-source-\(index)",
                "record_revision": "coverage-r1"]
            let row = try JSONDecoder().decode(HistoryPageWire.Row.self,
                from: JSONSerialization.data(withJSONObject: object))
            return try ChatHistoryRows.message(row)
        }
        let ordered = messages.map { HistoryReadingWindow.Entry(id: $0.id, cost: rowCost) }
        let currentMessages = Array(messages[40..<80])
        let current = currentMessages.map(\.id)
        let built = TranscriptDoc.buildWithRanges(currentMessages,
            style: .init(bodySize: 13, designName: "System"), newMarker: nil)
        let projection = built.sourceProjection
        XCTAssertEqual(projection.allSourceIDs, current)
        XCTAssertEqual(projection.orderedPaintedRepresentativeIDs, current)
        XCTAssertTrue(projection.isBoundedReadingDocument, "INSTRUMENT_INVALID: real bounded source projection required")
        _ = try XCTUnwrap(projection.canonicalRanges(matching: built.ranges),
            "INSTRUMENT_INVALID: exact renderer-issued source membership required")
        let visible = Set(current[0..<5]), coverage = visible.union([current[5]])
        let token = HistoryReadingWindow.Token(presentation: UUID(), publication: 1, interaction: 1)
        let evidence = HistoryReadingWindow.Evidence(token: token, currentIDs: current, anchorID: current[0],
            visibleIDs: visible, requiredCoverageIDs: coverage, protectedIDs: [], provenAboveViewport: [],
            provenBelowViewport: Set(current[5...]), coverageComplete: true, sourceProjection: projection)
        return (ordered, evidence, visible, coverage)
    }

    private func select(_ f: (ordered: [HistoryReadingWindow.Entry], evidence: HistoryReadingWindow.Evidence,
                              visible: Set<UUID>, coverage: Set<UUID>)) -> HistoryReadingWindow.Selection? {
        guard case .success(let selection) = HistoryReadingWindow.select(ordered: f.ordered, direction: .older,
            evidence: f.evidence, currentToken: f.evidence.token, hasUnloadedBefore: false, hasUnloadedAfter: false) else { return nil }
        return selection
    }

    /// A painted window near the budget (40 rows at 290 is 11,600 of 12,000) still pages older, and what it
    /// selects holds every row the reader is looking at.
    func testANearFullWindowPagesOlderAndKeepsTheRowsOnScreen() throws {
        let f = try fixture(rowCost: 290)
        let selection = try XCTUnwrap(select(f), "the older page must be selectable: \(HistoryReadingWindow.lastDiagnostics.summary)")
        let ids = Set(selection.ids)
        XCTAssertTrue(f.coverage.isSubset(of: ids), "the visible rows and their coverage row stay: "
            + HistoryReadingWindow.lastDiagnostics.summary)
        let older = Set(f.ordered[0..<40].map(\.id))
        XCTAssertGreaterThanOrEqual(ids.intersection(older).count, 30, "and the reader still gains most of the older page")
        XCTAssertTrue(ids.contains(f.ordered[39].id), "starting with the row just above the old top")
        XCTAssertLessThanOrEqual(selection.cost, HistoryReadingWindow.maximumPaintedCost)
        XCTAssertEqual(HistoryReadingWindow.lastDiagnostics.publicationKept, "true")
        XCTAssertEqual(HistoryReadingWindow.lastDiagnostics.outcome, "success")

        // THE CONTROL: the pre-fix order selects a window the publication step refuses (visible rows gone).
        HistoryReadingWindow.legacyCoverageOrderForTesting = true
        let legacy = try XCTUnwrap(select(f))
        XCTAssertFalse(f.coverage.isSubset(of: Set(legacy.ids)),
                       "the instrument must discriminate: the old order drops rows that are on screen")
        XCTAssertEqual(HistoryReadingWindow.lastDiagnostics.publicationKept, "false")
    }

    /// A light window was never the problem: both orders keep the rows on screen there.
    func testALightWindowKeepsItsRowsUnderEitherOrder() throws {
        let f = try fixture(rowCost: 100)
        XCTAssertTrue(f.coverage.isSubset(of: Set(try XCTUnwrap(select(f)).ids)))
        HistoryReadingWindow.legacyCoverageOrderForTesting = true
        XCTAssertTrue(f.coverage.isSubset(of: Set(try XCTUnwrap(select(f)).ids)))
    }

    /// The numbers a refusal is reported with name the rejection.
    func testDiagnosticsNameTheRejectionAndThePinnedRows() throws {
        var f = try fixture(rowCost: 300)
        // No row has a measured position: every painted row is pinned, and no older row can fit beside them.
        f.evidence = HistoryReadingWindow.Evidence(token: f.evidence.token, currentIDs: f.evidence.currentIDs,
            anchorID: f.evidence.anchorID, visibleIDs: [f.evidence.anchorID], requiredCoverageIDs: [], protectedIDs: [],
            provenAboveViewport: [], provenBelowViewport: [], coverageComplete: true,
            sourceProjection: f.evidence.sourceProjection)
        XCTAssertNil(select(f))
        let d = HistoryReadingWindow.lastDiagnostics
        XCTAssertEqual(d.outcome, "noProgress"); XCTAssertEqual(d.pinnedUnknown, 39)
        XCTAssertEqual(d.requiredCost, 12_000); XCTAssertEqual(d.nextUnitCost, 300)
        XCTAssertTrue(d.summary.contains("pinnedUnknown=39"))
    }
}
