import XCTest
@testable import CommandemMenuBar

@MainActor
final class ComposerRecallHistoryTests: XCTestCase {
    private func scope(session: String = "synthetic-session") -> HistoryPageStore.Scope {
        .init(chatObject: UUID(uuidString: "00000000-0000-0000-0000-000000000001")!,
            commandemIdentity: "synthetic-cli", project: "synthetic-project", workbench: true,
            provider: "codex", account: "default", session: session,
            chatGeneration: 1, presentationGeneration: 1)
    }

    private var accounting: [String: Any] {
        ["lookup_unbounded": true, "lookup_microseconds": 0, "source_bytes": 1,
         "metadata_bytes": 0, "witness_bytes": 1, "discovery_bytes": 0, "decoded_records": 1]
    }

    private func metadata(_ scope: HistoryPageStore.Scope, cursor: String = "initial") throws
        -> ChatHistoryPageMetadata {
        let data = try JSONSerialization.data(withJSONObject: [
            "schema_version": 1, "provider": "codex", "account": scope.account,
            "session": scope.session, "representation": "response_item", "source_current": true,
            "rows": [], "has_more": true, "next_cursor": cursor,
            "body_preview_limited": false, "limits": [], "accounting": accounting
        ])
        return try JSONDecoder().decode(ChatHistoryPageMetadata.self, from: data)
    }

    private func row(_ id: String, text: String = "same input", role: String = "user",
                     truncated: Bool = false) -> [String: Any] {
        ["event": "message", "role": role, "text": text, "historical": true,
         "source_id": id, "record_revision": "r1", "message_body_truncated": truncated]
    }

    /// The injected transport returns bytes through the production decoder.
    /// It does not manufacture a prevalidated Page or start a CLI/provider.
    private func fetched(_ input: HistoryPageFetch.Input, rows: [[String: Any]], next: String?,
                         preview: Bool = false) -> HistoryPageFetch.Fetched {
        do {
            var pageAccounting = accounting
            pageAccounting["decoded_records"] = rows.count
            var object: [String: Any] = [
                "schema_version": 1, "provider": "codex", "account": input.request.scope.account,
                "session": input.request.scope.session, "representation": input.representation,
                "source_current": true, "rows": rows, "has_more": next != nil,
                "body_preview_limited": preview, "limits": [], "accounting": pageAccounting
            ]
            if let next { object["next_cursor"] = next }
            let bytes = try JSONSerialization.data(withJSONObject: [
                "schema_version": 1, "history_page": object
            ])
            let capture = HistoryPageCapture.Result(output: bytes, exitCode: 0,
                failure: nil, trigger: nil, launched: false, childTerminated: false, descriptorsClosed: true)
            let outcome: HistoryPageWire.Outcome?
            do {
                outcome = try HistoryPageWire.decode(bytes, exitCode: 0, expected: .init(
                    account: input.request.scope.account, session: input.request.scope.session,
                    representation: input.representation, before: input.request.before))
            } catch {
                return .init(input: input, capture: capture, decoded: nil,
                    decodeRejected: true, originCancelled: false)
            }
            return .init(input: input, capture: capture, decoded: outcome,
                decodeRejected: false, originCancelled: false)
        } catch {
            XCTFail("Synthetic JSON construction must succeed: \(type(of: error))")
            return .init(input: input, capture: .refused(.read), decoded: nil,
                decodeRejected: false, originCancelled: false)
        }
    }

    private func message(_ source: String = "", text: String = "current input",
                         role: String = "user", historical: Bool = false) -> CommandemChat.ChatMessage {
        var value = CommandemChat.ChatMessage(role: role, text: text, historical: historical)
        value.sourceID = source
        return value
    }

    private func load(_ history: ComposerRecallHistory, _ scope: HistoryPageStore.Scope) async -> Bool {
        await history.loadOlder(executable: "/synthetic/commandem", scope: scope,
            representation: "response_item")
    }

    func testZeroInitialUsersLoadsThreeCompleteOlderInputsNewestFirst() async throws {
        let bound = scope()
        var requests: [HistoryPageFetch.Input] = []
        let history = ComposerRecallHistory { input in
            requests.append(input)
            return self.fetched(input, rows: [self.row("older-a", text: "first"),
                self.row("older-b", text: "second"), self.row("older-c", text: "third")], next: nil)
        }
        history.bind(scope: bound, metadata: try metadata(bound))
        XCTAssertTrue(history.entries(messages: [message(role: "assistant")]).isEmpty)
        let loaded = await load(history, bound)
        XCTAssertTrue(loaded)
        XCTAssertEqual(history.entries(messages: []).map(\.text), ["first", "second", "third"])
        XCTAssertEqual(history.entries(messages: []).reversed().map(\.id), ["older-c", "older-b", "older-a"])
        XCTAssertTrue(history.entries(messages: []).allSatisfy { $0.rewindBeforeIndex == nil })
        XCTAssertEqual(requests.count, 1)
        XCTAssertEqual(requests.first?.limit, 120)
        XCTAssertEqual(requests.first?.request.before, "initial")
    }

    func testOpaqueSourceOrderAndEqualTextRemainDistinctAcrossPages() async throws {
        let bound = scope()
        var reads = 0
        let history = ComposerRecallHistory { input in
            reads += 1
            return self.fetched(input, rows: reads == 1
                ? [self.row("z-last-page"), self.row("a-last-page")]
                : [self.row("q-older-page"), self.row("z-last-page")], next: reads == 1 ? "older" : nil)
        }
        history.bind(scope: bound, metadata: try metadata(bound))
        let first = await load(history, bound)
        let second = await load(history, bound)
        XCTAssertTrue(first && second)
        let entries = history.entries(messages: [])
        XCTAssertEqual(entries.map(\.id), ["q-older-page", "z-last-page", "a-last-page"])
        XCTAssertEqual(entries.map(\.text), Array(repeating: "same input", count: 3))
    }

    func testCurrentIdentityWinsWithoutDeduplicatingEqualText() async throws {
        let bound = scope()
        let history = ComposerRecallHistory { input in
            self.fetched(input, rows: [self.row("older-only"), self.row("same-source", text: "old revision")], next: nil)
        }
        history.bind(scope: bound, metadata: try metadata(bound))
        let loaded = await load(history, bound)
        XCTAssertTrue(loaded)
        let current = message("same-source", text: "same input", historical: true)
        let other = message("current-other", text: "same input")
        let entries = history.entries(messages: [current, current, other])
        XCTAssertEqual(entries.map(\.id), ["older-only", "same-source", "current-other"])
        XCTAssertEqual(entries.map(\.text), Array(repeating: "same input", count: 3))
        XCTAssertTrue(entries.allSatisfy { $0.rewindBeforeIndex == nil })
    }

    func testUnboundCurrentUsersKeepExistingOrdinalsAndUUIDIdentities() {
        let history = ComposerRecallHistory()
        let historical = message(text: "same", historical: true)
        let live = message(text: "same")
        let entries = history.entries(messages: [historical, message(role: "assistant"), live])
        XCTAssertEqual(entries.map(\.id), [historical.id.uuidString, live.id.uuidString])
        XCTAssertEqual(entries.map(\.rewindBeforeIndex), [1, 2])
        XCTAssertEqual(entries.map(\.text), ["same", "same"])
    }

    func testUnboundTypedSourceFallbackCannotGuessAnyCurrentRewindOrdinal() {
        let history = ComposerRecallHistory()
        let typedAssistant = message("typed-source-assistant", role: "assistant", historical: true)
        let live = message(text: "live after bounded replay")
        let historical = message("typed-source-user", historical: true)
        let entries = history.entries(messages: [typedAssistant, historical, live])
        XCTAssertEqual(entries.map(\.id), ["typed-source-user", live.id.uuidString])
        XCTAssertTrue(entries.allSatisfy { $0.rewindBeforeIndex == nil },
            "Typed source identity without admitted paging metadata still cannot prove a full-session ordinal")
    }

    func testBoundPagedCurrentHistoricalAndLiveUsersNeverGuessRewindOrdinals() throws {
        let bound = scope()
        let history = ComposerRecallHistory()
        history.bind(scope: bound, metadata: try metadata(bound))
        let entries = history.entries(messages: [message("saved", historical: true), message()])
        XCTAssertEqual(entries.count, 2)
        XCTAssertTrue(entries.allSatisfy { $0.rewindBeforeIndex == nil })
        history.retire()
        XCTAssertEqual(history.entries(messages: [message()]).first?.rewindBeforeIndex, 1)
    }

    func testPreviewUserIsNeverRecalledAndCompleteInputBeyondItRemainsAvailable() async throws {
        let bound = scope()
        let history = ComposerRecallHistory { input in
            self.fetched(input, rows: [self.row("complete", text: "complete prompt"),
                self.row("preview", text: "dangerous partial prompt", truncated: true)], next: nil, preview: true)
        }
        history.bind(scope: bound, metadata: try metadata(bound))
        let loaded = await load(history, bound)
        XCTAssertTrue(loaded)
        var currentPreview = message("current-preview", text: "also partial", historical: true)
        currentPreview.messageBodyTruncated = true
        XCTAssertEqual(history.entries(messages: [currentPreview]).map(\.text), ["complete prompt"])
        XCTAssertNotNil(history.status)
    }

    func testRepeatedCursorIsRejectedByRealDecoderWithoutPublishingInputOrProgress() async throws {
        let bound = scope()
        var before: [String] = []
        var rejected = false
        let history = ComposerRecallHistory { input in
            before.append(input.request.before)
            let response = self.fetched(input, rows: [self.row("must-not-publish")],
                next: before.count == 1 ? input.request.before : nil)
            if before.count == 1 { rejected = response.decodeRejected }
            return response
        }
        history.bind(scope: bound, metadata: try metadata(bound))
        let failed = await load(history, bound)
        XCTAssertFalse(failed)
        XCTAssertTrue(rejected, "The production wire decoder must deliver the malformed-cursor negative")
        XCTAssertTrue(history.entries(messages: []).isEmpty)
        XCTAssertNotNil(history.status)
        let retried = await load(history, bound)
        XCTAssertTrue(retried)
        XCTAssertEqual(before, ["initial", "initial"])
    }

    @MainActor
    private final class SuspendedRead {
        let entered: XCTestExpectation
        var input: HistoryPageFetch.Input?
        var continuation: CheckedContinuation<HistoryPageFetch.Fetched, Never>?
        init(entered: XCTestExpectation) { self.entered = entered }
        func read(_ input: HistoryPageFetch.Input) async -> HistoryPageFetch.Fetched {
            self.input = input
            return await withCheckedContinuation { continuation in
                self.continuation = continuation
                entered.fulfill()
            }
        }
        func finish(_ result: HistoryPageFetch.Fetched) {
            let pending = continuation
            continuation = nil
            pending?.resume(returning: result)
        }
    }

    func testScopeChangeWhileAwaitingCannotPublishRetiredInputsOrStatus() async throws {
        let original = scope(), replacement = scope(session: "replacement-session")
        let gate = SuspendedRead(entered: expectation(description: "reader entered"))
        let history = ComposerRecallHistory(reader: gate.read)
        history.bind(scope: original, metadata: try metadata(original))
        let task = Task { await self.load(history, original) }
        await fulfillment(of: [gate.entered], timeout: 2)
        let input = try XCTUnwrap(gate.input)
        history.bind(scope: replacement, metadata: try metadata(replacement, cursor: "replacement-cursor"))
        gate.finish(fetched(input, rows: [row("retired-user")], next: nil))
        let adopted = await task.value
        XCTAssertFalse(adopted)
        XCTAssertTrue(history.entries(messages: []).isEmpty)
        XCTAssertNil(history.status)
    }

    func testCancellationWhileAwaitingCannotPublishAndKeepsCursorForNextAction() async throws {
        let bound = scope()
        let gate = SuspendedRead(entered: expectation(description: "reader entered"))
        var reads = 0
        var before: [String] = []
        let history = ComposerRecallHistory { input in
            reads += 1
            before.append(input.request.before)
            if reads == 1 { return await gate.read(input) }
            return self.fetched(input, rows: [self.row("healthy-retry")], next: nil)
        }
        history.bind(scope: bound, metadata: try metadata(bound))
        let task = Task { await self.load(history, bound) }
        await fulfillment(of: [gate.entered], timeout: 2)
        let input = try XCTUnwrap(gate.input)
        task.cancel()
        gate.finish(fetched(input, rows: [row("cancelled-user")], next: nil))
        let adopted = await task.value
        XCTAssertFalse(adopted)
        XCTAssertTrue(history.entries(messages: []).isEmpty)
        XCTAssertNil(history.status)
        let retried = await load(history, bound)
        XCTAssertTrue(retried)
        XCTAssertEqual(before, ["initial", "initial"])
        XCTAssertEqual(history.entries(messages: []).map(\.id), ["healthy-retry"])
    }

    func testEightNoUserPagesBoundOneActionAndNextUpContinuesAdvancedCursor() async throws {
        let bound = scope()
        var requests: [HistoryPageFetch.Input] = []
        let history = ComposerRecallHistory { input in
            requests.append(input)
            let n = requests.count
            return self.fetched(input,
                rows: [self.row("page-\(n)", role: n <= 8 ? "assistant" : "user")],
                next: n <= 8 ? "cursor-\(n)" : nil)
        }
        history.bind(scope: bound, metadata: try metadata(bound))
        let first = await load(history, bound)
        XCTAssertFalse(first)
        XCTAssertEqual(requests.count, 8)
        XCTAssertTrue(history.entries(messages: []).isEmpty)
        XCTAssertTrue(history.status?.contains("Press Up again") == true)
        let second = await load(history, bound)
        XCTAssertTrue(second)
        XCTAssertEqual(requests.count, 9)
        XCTAssertEqual(requests.last?.request.before, "cursor-8")
        XCTAssertTrue(requests.allSatisfy { $0.limit == 120 })
        XCTAssertEqual(history.entries(messages: []).map(\.id), ["page-9"])
    }

    func testUserCacheStopsAtTwoHundredWithoutFurtherReads() async throws {
        let bound = scope()
        var reads = 0
        let history = ComposerRecallHistory { input in
            reads += 1
            return self.fetched(input, rows: (0..<120).map { self.row("batch-\(reads)-\($0)") }, next: "cursor-\(reads)")
        }
        history.bind(scope: bound, metadata: try metadata(bound))
        let first = await load(history, bound), second = await load(history, bound)
        XCTAssertTrue(first && second)
        let entries = history.entries(messages: [])
        XCTAssertEqual(entries.count, 200)
        XCTAssertEqual(Set(entries.map(\.id)).count, 200)
        XCTAssertEqual(entries.last?.id, "batch-1-119", "Nearest older input must remain available")
        XCTAssertNotNil(history.status)
        let third = await load(history, bound)
        XCTAssertFalse(third)
        XCTAssertEqual(reads, 2)
    }

    func testBodyCacheRefusesAnInputThatWouldExceedFiveHundredTwelveKiB() async throws {
        let bound = scope()
        var reads = 0
        let largeInput = String(repeating: "x", count: 300_000)
        let history = ComposerRecallHistory { input in
            reads += 1
            return self.fetched(input, rows: [self.row("large-\(reads)", text: largeInput)], next: "cursor-\(reads)")
        }
        history.bind(scope: bound, metadata: try metadata(bound))
        let first = await load(history, bound), second = await load(history, bound)
        XCTAssertTrue(first)
        XCTAssertFalse(second)
        let entries = history.entries(messages: [])
        XCTAssertEqual(entries.map(\.id), ["large-1"])
        XCTAssertEqual(entries.reduce(0) { $0 + $1.text.utf8.count }, 300_000)
        XCTAssertNotNil(history.status)
        let third = await load(history, bound)
        XCTAssertFalse(third)
        XCTAssertEqual(reads, 2)
    }

    func testReaderFailureDoesNotAdvanceCursorAndSameBindingDoesNotResetCache() async throws {
        let bound = scope()
        let initial = try metadata(bound)
        var before: [String] = []
        let history = ComposerRecallHistory { input in
            before.append(input.request.before)
            if before.count == 1 {
                return .init(input: input, capture: .refused(.launch), decoded: nil,
                    decodeRejected: false, originCancelled: false)
            }
            return self.fetched(input, rows: [self.row("retained")], next: "advanced")
        }
        history.bind(scope: bound, metadata: initial)
        let failed = await load(history, bound)
        XCTAssertFalse(failed)
        XCTAssertNotNil(history.status)
        let succeeded = await load(history, bound)
        XCTAssertTrue(succeeded)
        history.bind(scope: bound, metadata: initial)
        XCTAssertEqual(history.entries(messages: []).map(\.id), ["retained"])
        let duplicateOnly = await load(history, bound)
        XCTAssertFalse(duplicateOnly)
        XCTAssertEqual(Array(before.prefix(3)), ["initial", "initial", "advanced"])
        XCTAssertEqual(history.entries(messages: []).map(\.id), ["retained"])
    }
}
