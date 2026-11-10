import Foundation
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatHistoryEmptyContinuationTests: XCTestCase {
    private func scope() -> HistoryPageStore.Scope {
        .init(chatObject: UUID(), commandemIdentity: "owned-cli", project: "owned-project", workbench: false,
              provider: "claude", account: "default", session: "owned-session", chatGeneration: 1, presentationGeneration: 1)
    }
    nonisolated private static func object(rows: [[String: Any]] = [], next: String? = "initial", limits: [String] = []) -> [String: Any] {
        var page: [String: Any] = ["schema_version": 1, "provider": "claude", "account": "default", "session": "owned-session",
            "representation": "claude_jsonl", "source_current": true, "rows": rows, "has_more": next != nil,
            "body_preview_limited": false, "limits": limits.map { ["code": $0, "offset": 1] },
            "accounting": ["lookup_unbounded": true, "lookup_microseconds": 0, "source_bytes": 1,
                "metadata_bytes": 1, "witness_bytes": 1, "discovery_bytes": 1, "decoded_records": rows.count]]
        if let next { page["next_cursor"] = next }
        return page
    }
    private func metadata(next: String? = "initial", limits: [String] = []) throws -> ChatHistoryPageMetadata {
        try JSONDecoder().decode(ChatHistoryPageMetadata.self, from: JSONSerialization.data(withJSONObject: Self.object(next: next, limits: limits)))
    }
    private func page(before: String, rows: [[String: Any]] = [], next: String?, limits: [String] = []) throws -> HistoryPageWire.Page {
        let bytes = try JSONSerialization.data(withJSONObject: ["schema_version": 1, "history_page": Self.object(rows: rows, next: next, limits: limits)])
        guard case .page(let page) = try HistoryPageWire.decode(bytes, exitCode: 0,
            expected: .init(account: "default", session: "owned-session", representation: "claude_jsonl", before: before, provider: "claude")) else {
            throw NSError(domain: "FixturePage", code: 1)
        }
        return page
    }
    nonisolated private static func row(_ source: String, text: String = "Owned older source row") -> [String: Any] {
        ["event": "message", "role": "assistant", "text": text, "historical": true,
         "source_id": source, "record_revision": "revision-" + source]
    }
    func testKnownClaudeSourceOmissionsRetainAnExplicitCursor() throws {
        for code in ["scan_budget_exhausted", "record_budget_exhausted", "oversized_record", "malformed_record", "incomplete_record"] {
            let bound = scope()
            let metadata = try metadata(limits: [code]).validated(account: bound.account, session: bound.session, provider: bound.provider)
            var store = HistoryPageStore()
            try store.bind(bound, latest: [], metadata: metadata)
            XCTAssertNotNil(metadata.limitation, "Omission disclosure must remain present")
            XCTAssertEqual(store.availability, .ready, "CLAUDE_ADVANCING_LIMIT_STALLED: " + code)
            XCTAssertNotNil(store.begin(), "CLAUDE_LIMIT_CURSOR_UNREACHABLE: " + code)
        }
    }
    func testQuietEmptyPageAdvancesWithoutInventingEOF() throws {
        let bound = scope(); var store = HistoryPageStore()
        try store.bind(bound, latest: [], metadata: try metadata().validated(account: bound.account, session: bound.session, provider: bound.provider))
        let request = try XCTUnwrap(store.begin())
        let response = try page(before: "initial", next: "next", limits: ["oversized_record"])
        guard case .adopted = store.complete(request, currentScope: bound, page: response.storePage, anchorID: nil) else { return XCTFail("Empty source page was not adopted") }
        XCTAssertTrue(store.rows.isEmpty)
        XCTAssertEqual(store.nextCursor, "next")
        XCTAssertEqual(store.availability, .ready, "CLAUDE_EMPTY_LIMIT_BECAME_HARD_STOP")
        XCTAssertNotNil(store.begin(), "CLAUDE_EMPTY_LIMIT_DROPPED_CONTINUATION")
    }
    func testUnknownMixedMissingAndUnchangedCursorsRemainHard() throws {
        for (next, limits) in [("next" as String?, ["future_limit"]), ("next", ["oversized_record", "future_limit"]), (nil, ["record_budget_exhausted"])] {
            let bound = scope(); var store = HistoryPageStore()
            try store.bind(bound, latest: [], metadata: try metadata(next: next, limits: limits).validated(account: bound.account, session: bound.session, provider: bound.provider))
            // A has_more=false source EOF is distinct from missing-cursor has_more=true;
            // construct the latter explicitly for the nil-cursor opposite below.
            if next != nil { XCTAssertNil(store.begin()) }
        }
        var noCursor = Self.object(next: nil, limits: ["oversized_record"])
        noCursor["has_more"] = true
        let m = try JSONDecoder().decode(ChatHistoryPageMetadata.self, from: JSONSerialization.data(withJSONObject: noCursor))
        let bound = scope(); var store = HistoryPageStore()
        try store.bind(bound, latest: [], metadata: m.validated(account: bound.account, session: bound.session, provider: bound.provider))
        XCTAssertNil(store.begin(), "No cursor must not become retryable")
        XCTAssertThrowsError(try page(before: "same", next: "same", limits: ["oversized_record"]))
    }
    func testTrueSourceEOFStaysDistinctFromAnOmissionWarning() throws {
        let bound = scope(); var store = HistoryPageStore()
        let m = try metadata(next: nil, limits: ["oversized_record"]).validated(account: bound.account, session: bound.session, provider: bound.provider)
        try store.bind(bound, latest: [], metadata: m)
        XCTAssertNotNil(m.limitation)
        XCTAssertEqual(store.availability, .end, "CLAUDE_REAL_EOF_HIDDEN_BY_SOFT_LIMIT")
        XCTAssertNil(store.begin())
    }
    func testAnchorlessFirstRowsAreAllowedOnlyForATrulyEmptyStore() throws {
        let bound = scope(); let m = try metadata().validated(account: bound.account, session: bound.session, provider: bound.provider)
        let response = try page(before: "initial", rows: [Self.row("first")], next: nil)
        var empty = HistoryPageStore(); try empty.bind(bound, latest: [], metadata: m)
        let first = try XCTUnwrap(empty.begin())
        if case .adopted = empty.complete(first, currentScope: bound, page: response.storePage, anchorID: nil) {} else {
            XCTFail("CLAUDE_EMPTY_BOOTSTRAP_REQUIRES_INVENTED_ANCHOR")
        }
        var populated = HistoryPageStore()
        let existing = HistoryPageStore.Row(id: UUID(), source: .init(sourceID: "visible", revision: "r", payload: Data(), bodyTruncated: false))
        try populated.bind(bound, latest: [existing], metadata: m)
        let request = try XCTUnwrap(populated.begin())
        XCTAssertEqual(populated.complete(request, currentScope: bound, page: response.storePage, anchorID: nil), .rejected(.anchorRequired))
    }
    private actor Probe {
        private(set) var cursors: [String] = []
        func read(_ input: HistoryPageFetch.Input) -> HistoryPageFetch.Fetched {
            cursors.append(input.request.before)
            let first = cursors.count == 1
            do {
                let bytes = try JSONSerialization.data(withJSONObject: ["schema_version": 1, "history_page": ChatHistoryEmptyContinuationTests.object(
                    rows: first ? [] : [ChatHistoryEmptyContinuationTests.row("first")], next: first ? "second" : nil,
                    limits: first ? ["oversized_record"] : [])])
                let decoded = try HistoryPageWire.decode(bytes, exitCode: 0, expected: .init(account: input.request.scope.account,
                    session: input.request.scope.session, representation: input.representation, before: input.request.before, provider: input.request.scope.provider))
                return .init(input: input, capture: .init(output: bytes, exitCode: 0, failure: nil, trigger: nil,
                    launched: false, childTerminated: false, descriptorsClosed: true), decoded: decoded, decodeRejected: false, originCancelled: Task.isCancelled)
            } catch {
                return .init(input: input, capture: .refused(.read), decoded: nil, decodeRejected: true, originCancelled: Task.isCancelled)
            }
        }
    }
    func testExplicitEmptyBootstrapReadsOnePageThenRequiresNativeEvidence() async throws {
        let bound = scope(); let probe = Probe(); var viewportQueries = 0, publications = 0
        let value = ChatHistoryPaging(currentScope: { bound }, currentViewport: { viewportQueries += 1; return nil },
            currentViewportToken: { nil }, rowCost: { _ in 20 }, preparePublication: { _,_,_ in publications += 1; return false },
            finishIntent: {}, invalidateNavigation: {}, reader: { await probe.read($0) })
        defer { value.retire() }
        try value.install(scope: bound, canonicalWireRows: [], exactSourceIDexistingMessages: [:], metadata: metadata(), executable: "/owned/never-run")
        do { try value.beginBrowsing(currentIDs: []) } catch { return XCTFail("CLAUDE_EMPTY_READING_CANNOT_BOOTSTRAP: \(error)") }
        value.older(); await value.waitForPendingRead(); await Task.yield()
        let first = await probe.cursors
        XCTAssertEqual(first, ["initial"], "One explicit request, not a loop")
        XCTAssertTrue(value.batch.windowIDs.isEmpty)
        XCTAssertTrue(value.batch.sourceLimited)
        XCTAssertEqual(value.batch.availability, .ready)
        XCTAssertEqual(viewportQueries, 0, "No fabricated viewport can qualify empty content")
        XCTAssertEqual(publications, 0, "No fabricated preservation transaction")
        value.older(); await value.waitForPendingRead(); await Task.yield()
        let second = await probe.cursors
        XCTAssertEqual(second, ["initial", "second"])
        XCTAssertEqual(value.batch.windowIDs.count, 1)
        XCTAssertNil(value.batch.anchorID)
        XCTAssertEqual(value.batch.availability, .end)
        XCTAssertTrue(value.batch.sourceLimited, "Earlier omission remains visible")
        value.older(); await value.waitForPendingRead()
        let afterNativeRefusal = await probe.cursors
        XCTAssertEqual(afterNativeRefusal, second)
        XCTAssertGreaterThan(viewportQueries, 0, "After first rows the ordinary measured path must resume")
        XCTAssertEqual(value.batch.status, .viewportRequired)
    }
    func testStaleEmptyBootstrapCannotPublishIntoAnotherScope() async throws {
        let bound = scope(); var current: HistoryPageStore.Scope? = bound; let probe = Probe()
        let value = ChatHistoryPaging(currentScope: { current }, currentViewport: { nil }, currentViewportToken: { nil },
            rowCost: { _ in 20 }, preparePublication: { _,_,_ in XCTFail("No native proof exists"); return false },
            finishIntent: {}, invalidateNavigation: {}, reader: { await probe.read($0) })
        defer { value.retire() }
        try value.install(scope: bound, canonicalWireRows: [], exactSourceIDexistingMessages: [:], metadata: metadata(), executable: "/owned/never-run")
        do { try value.beginBrowsing(currentIDs: []) } catch { return XCTFail("CLAUDE_EMPTY_READING_CANNOT_BOOTSTRAP") }
        value.older(); current = nil; await value.waitForPendingRead()
        XCTAssertTrue(value.batch.windowIDs.isEmpty)
        XCTAssertFalse(value.batch.browsing)
    }
}

@MainActor
final class ChatHistoryLargeSourceDisplayTests: XCTestCase {
    private func row(_ text: String) throws -> HistoryPageWire.Row {
        try JSONDecoder().decode(HistoryPageWire.Row.self, from: JSONSerialization.data(withJSONObject: [
            "event": "message", "role": "assistant", "text": text, "historical": true,
            "source_id": "owned-large", "record_revision": "owned-large-revision"]))
    }
    func testBoundedSixteenThousandCharacterSourceCanEnterReadingBudget() throws {
        let source = try row(String(repeating: "x", count: 16000))
        let id = UUID(); let displayed = try ChatHistoryRows.message(source, preserving: id)
        XCTAssertLessThanOrEqual(ChatHistoryReadingCost.cost(displayed), HistoryReadingWindow.maximumPaintedCost, "CLAUDE_FIRST_BOUNDED_ROW_DEAD_END")
        XCTAssertTrue(displayed.messageBodyTruncated, "Clipping must be disclosed")
        XCTAssertLessThan(displayed.text.utf8.count, 16000)
        XCTAssertEqual(displayed.id, id); XCTAssertEqual(displayed.sourceID, source.sourceID); XCTAssertEqual(displayed.recordRevision, source.recordRevision)
        XCTAssertEqual(source.text, String(repeating: "x", count: 16000), "Raw source preview stays immutable")
        let token = HistoryReadingWindow.Token(presentation: UUID(), publication: 0, interaction: 0)
        let evidence = HistoryReadingWindow.Evidence(token: token, currentIDs: [id], anchorID: id, visibleIDs: [id],
            requiredCoverageIDs: [id], protectedIDs: [], provenAboveViewport: [], provenBelowViewport: [], coverageComplete: true)
        let result = HistoryReadingWindow.select(ordered: [.init(id: id, cost: ChatHistoryReadingCost.cost(displayed))], direction: .older,
            evidence: evidence, currentToken: token, hasUnloadedBefore: true, hasUnloadedAfter: false)
        if case .failure(.protectedBudget) = result { XCTFail("CLAUDE_FIRST_SOURCE_ROW_REJECTED_BY_SELECTOR") }
        // The Evidence above is a pure selector input, never native qualification.
    }
    func testShortAndUnknownUnboundedBodiesAreNotSilentlyRewritten() throws {
        let short = try row("Owned short source")
        let shortDisplay = try ChatHistoryRows.message(short)
        XCTAssertEqual(shortDisplay.text, short.text); XCTAssertFalse(shortDisplay.messageBodyTruncated)
        let unknown = try row(String(repeating: "z", count: 64001))
        let unknownDisplay = try ChatHistoryRows.message(unknown)
        XCTAssertEqual(unknownDisplay.text, unknown.text)
        XCTAssertGreaterThan(ChatHistoryReadingCost.cost(unknownDisplay), HistoryReadingWindow.maximumPaintedCost)
    }
}
