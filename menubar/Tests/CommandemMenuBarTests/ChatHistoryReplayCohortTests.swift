import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatHistoryReplayCohortTests: XCTestCase {
    private var context: ChatHistoryReplayCohort.Context {
        .init(project: "synthetic-project", provider: "codex", account: "default")
    }
    private var scope: ChatHistoryReplayCohort.Scope { .init(context: context, session: "session-a") }
    private func bound(_ messages: [CommandemChat.ChatMessage]) -> ChatHistoryReplayCohort.BoundMessages {
        .init(scope: scope, messages: messages)
    }
    private func row(_ source: String, revision: String = "r1", text: String = "same") throws -> HistoryPageWire.Row {
        let data = try JSONSerialization.data(withJSONObject: [
            "event": "message", "role": "assistant", "text": text, "historical": true,
            "source_id": source, "record_revision": revision
        ])
        return try JSONDecoder().decode(HistoryPageWire.Row.self, from: data)
    }
    private func metadata(account: String = "default", session: String = "session-a", provider: String = "codex") throws -> ChatHistoryPageMetadataEnvelope {
        let data = try JSONSerialization.data(withJSONObject: [
            "schema_version": 1, "provider": provider, "account": account, "session": session,
            "representation": "response_item", "source_current": true, "rows": [],
            "has_more": true, "next_cursor": "opaque", "body_preview_limited": false, "limits": [],
            "accounting": ["lookup_unbounded": true, "lookup_microseconds": 0,
                "source_bytes": 1, "metadata_bytes": 0, "witness_bytes": 1,
                "discovery_bytes": 1, "decoded_records": 1]
        ])
        return try JSONDecoder().decode(ChatHistoryPageMetadataEnvelope.self, from: data)
    }
    private func finish(_ cohort: ChatHistoryReplayCohort) throws -> ChatHistoryReplayCohort.Projection {
        try cohort.finish(generation: 1, scope: scope)
    }

    func testExactSourceIdentityPreservesUUIDAndRevisionWithoutTextDedupe() throws {
        let old = try ChatHistoryRows.message(row("source-a"))
        let cohort = ChatHistoryReplayCohort()
        cohort.begin(generation: 1, context: context, priorMessages: [old])
        let updated = try cohort.record(row("source-a", revision: "r2"), generation: 1, scope: scope, existing: bound([old]))
        let equalOther = try cohort.record(row("source-b"), generation: 1, scope: scope, existing: bound([old]))
        cohort.recordMetadata(try metadata(), generation: 1)
        let result = try finish(cohort)
        XCTAssertEqual(updated.id, old.id)
        XCTAssertEqual(updated.recordRevision, "r2")
        XCTAssertNotEqual(equalOther.id, old.id)
        XCTAssertEqual(result.messages.map(\.id), [old.id, equalOther.id])
        XCTAssertEqual(old.recordRevision, "r1", "Live transcript payload must remain unchanged")
    }

    func testReplaySurvivesAnEarlyFlushWithoutRewritingLiveTranscript() throws {
        let cohort = ChatHistoryReplayCohort()
        cohort.begin(generation: 1, context: context, priorMessages: [])
        let replayed = try cohort.record(row("source-a"), generation: 1, scope: scope)
        let live = CommandemChat.ChatMessage(role: "assistant", text: "new live answer")
        let alreadyFlushed = [replayed, live]
        cohort.recordMetadata(try metadata(), generation: 1)
        let result = try finish(cohort)
        XCTAssertEqual(result.messages.map(\.id), [replayed.id])
        XCTAssertEqual(result.localMessages(currentMessages: alreadyFlushed, protectedLocalIDs: []).map(\.id), [live.id])
        XCTAssertEqual(alreadyFlushed.map(\.id), [replayed.id, live.id])
    }

    func testUnknownLegacyCacheExcludedFromProjectionAndOwnedHeldRetained() throws {
        let cached = CommandemChat.ChatMessage(role: "assistant", text: "same", historical: false)
        let held = CommandemChat.ChatMessage(role: "user", text: "still queued", queued: true)
        let cohort = ChatHistoryReplayCohort()
        cohort.begin(generation: 1, context: context, priorMessages: [cached, held])
        let source = try cohort.record(row("source-a"), generation: 1, scope: scope, existing: bound([cached, held]))
        let live = CommandemChat.ChatMessage(role: "assistant", text: "current generation")
        let original = [cached, held, source, live]
        cohort.recordMetadata(try metadata(), generation: 1)
        let result = try finish(cohort)
        XCTAssertEqual(result.localMessages(currentMessages: original, protectedLocalIDs: [held.id]).map(\.id), [held.id, live.id])
        XCTAssertFalse(result.sourceIDs.values.contains(cached.id))
        XCTAssertEqual(original.map(\.id), [cached.id, held.id, source.id, live.id])
    }

    func testMissingAndMalformedMetadataRefuseInsteadOfBecomingEOF() throws {
        let missing = ChatHistoryReplayCohort()
        missing.begin(generation: 1, context: context, priorMessages: [])
        XCTAssertThrowsError(try finish(missing))
        let malformed = ChatHistoryReplayCohort()
        malformed.begin(generation: 1, context: context, priorMessages: [])
        malformed.recordMetadata(try JSONDecoder().decode(ChatHistoryPageMetadataEnvelope.self,
            from: Data("{\"rows\":null}".utf8)), generation: 1)
        XCTAssertThrowsError(try finish(malformed))
    }

    func testDuplicateMetadataAndDuplicateSourceRefuse() throws {
        let metadataTwice = ChatHistoryReplayCohort()
        metadataTwice.begin(generation: 1, context: context, priorMessages: [])
        metadataTwice.recordMetadata(try metadata(), generation: 1)
        metadataTwice.recordMetadata(try metadata(), generation: 1)
        XCTAssertThrowsError(try finish(metadataTwice))
        let duplicate = ChatHistoryReplayCohort()
        duplicate.begin(generation: 1, context: context, priorMessages: [])
        _ = try duplicate.record(row("source-a"), generation: 1, scope: scope)
        XCTAssertThrowsError(try duplicate.record(row("source-a"), generation: 1, scope: scope))
        duplicate.recordMetadata(try metadata(), generation: 1)
        XCTAssertThrowsError(try finish(duplicate))
    }

    func testStaleAndPostReadyRowsCannotReopenSealedProjection() throws {
        let cohort = ChatHistoryReplayCohort()
        cohort.begin(generation: 1, context: context, priorMessages: [])
        XCTAssertThrowsError(try cohort.record(row("stale"), generation: 0, scope: scope))
        cohort.recordMetadata(try metadata(), generation: 1)
        let result = try finish(cohort)
        XCTAssertTrue(result.rows.isEmpty)
        XCTAssertTrue(result.metadata.hasMore)
        XCTAssertThrowsError(try cohort.record(row("late"), generation: 1, scope: scope))
        XCTAssertThrowsError(try finish(cohort))
    }

    func testWrongProfileOrSessionMetadataCannotBind() throws {
        for envelope in [try metadata(account: "other"), try metadata(session: "session-b"), try metadata(provider: "other")] {
            let cohort = ChatHistoryReplayCohort()
            cohort.begin(generation: 1, context: context, priorMessages: [])
            cohort.recordMetadata(envelope, generation: 1)
            XCTAssertThrowsError(try finish(cohort))
        }
    }

    func testRetireDropsPayloadAndRejectsLateGeneration() throws {
        let cohort = ChatHistoryReplayCohort()
        cohort.begin(generation: 1, context: context, priorMessages: [])
        _ = try cohort.record(row("source-a"), generation: 1, scope: scope)
        cohort.retire()
        XCTAssertNil(cohort.generation)
        XCTAssertThrowsError(try cohort.record(row("late"), generation: 1, scope: scope))
        XCTAssertThrowsError(try finish(cohort))
    }

    func testSameSourceAcrossEveryForeignScopeCannotReuseUUID() throws {
        let old = try ChatHistoryRows.message(row("source-a"))
        let foreignScopes: [ChatHistoryReplayCohort.Scope] = [
            .init(context: .init(project: "other-project", provider: "codex", account: "default"), session: "session-a"),
            .init(context: .init(project: "synthetic-project", provider: "other-provider", account: "default"), session: "session-a"),
            .init(context: .init(project: "synthetic-project", provider: "codex", account: "other-account"), session: "session-a"),
            .init(context: context, session: "other-session")
        ]
        for foreign in foreignScopes {
            let cohort = ChatHistoryReplayCohort()
            cohort.begin(generation: 1, context: context, priorMessages: [old])
            let fresh = try cohort.record(row("source-a"), generation: 1, scope: scope,
                existing: .init(scope: foreign, messages: [old]))
            cohort.recordMetadata(try metadata(), generation: 1)
            let projection = try finish(cohort)
            XCTAssertNotEqual(fresh.id, old.id)
            XCTAssertEqual(projection.messages.map(\.id), [fresh.id])
            XCTAssertEqual(old.sourceID, "source-a")
        }
    }

    func testBarePriorMessagesWithoutReuseBindingGetFreshUUID() throws {
        let old = try ChatHistoryRows.message(row("source-a"))
        let cohort = ChatHistoryReplayCohort()
        cohort.begin(generation: 1, context: context, priorMessages: [old])
        let fresh = try cohort.record(row("source-a"), generation: 1, scope: scope)
        XCTAssertNotEqual(fresh.id, old.id)
        cohort.recordMetadata(try metadata(), generation: 1)
        XCTAssertEqual(try finish(cohort).messages.map(\.id), [fresh.id])
    }

    func testActualRecordAndFinishScopeMustMatchExpectedContextAndEachOther() throws {
        for foreign in [
            ChatHistoryReplayCohort.Scope(context: .init(project: "other-project", provider: "codex", account: "default"), session: "session-a"),
            .init(context: .init(project: "synthetic-project", provider: "codex", account: "other-account"), session: "session-a"),
            .init(context: .init(project: "synthetic-project", provider: "other-provider", account: "default"), session: "session-a"),
            .init(context: context, session: "@latest")
        ] {
            let cohort = ChatHistoryReplayCohort()
            cohort.begin(generation: 1, context: context, priorMessages: [])
            XCTAssertThrowsError(try cohort.record(row("source-a"), generation: 1, scope: foreign))
            cohort.recordMetadata(try metadata(), generation: 1)
            XCTAssertThrowsError(try finish(cohort))
        }
        let changedSession = ChatHistoryReplayCohort()
        changedSession.begin(generation: 1, context: context, priorMessages: [])
        _ = try changedSession.record(row("source-a"), generation: 1, scope: scope)
        changedSession.recordMetadata(try metadata(session: "session-b"), generation: 1)
        XCTAssertThrowsError(try changedSession.finish(generation: 1, scope: .init(context: context, session: "session-b")))
    }

    func testUntypedHistoricalArrivalPoisonsProjectionInsteadOfBecomingLocal() throws {
        let cohort = ChatHistoryReplayCohort()
        cohort.begin(generation: 1, context: context, priorMessages: [])
        _ = try cohort.record(row("source-a"), generation: 1, scope: scope)
        // Owner observes a source-less replay event BEFORE legacy handling.
        cohort.observeUntypedHistorical(generation: 1)
        let legacy = CommandemChat.ChatMessage(role: "thinking", text: "legacy replay", historical: true)
        let legacyTranscript = [legacy]
        cohort.recordMetadata(try metadata(), generation: 1)
        XCTAssertThrowsError(try finish(cohort)) { error in
            guard let rejection = error as? ChatHistoryReplayCohort.Rejection,
                  case .untypedHistory = rejection else {
                return XCTFail("Expected explicit untyped-history rejection")
            }
        }
        XCTAssertEqual(legacyTranscript.map(\.id), [legacy.id], "Legacy transcript remains owned and intact")
    }

    func testStaleUntypedEventCannotPoisonCurrentCaptureAndLiveNewUUIDRemainsLocal() throws {
        let cohort = ChatHistoryReplayCohort()
        cohort.begin(generation: 1, context: context, priorMessages: [])
        cohort.observeUntypedHistorical(generation: 0)
        let replay = try cohort.record(row("source-a"), generation: 1, scope: scope)
        let live = CommandemChat.ChatMessage(role: "assistant", text: "new live answer")
        cohort.recordMetadata(try metadata(), generation: 1)
        let projection = try finish(cohort)
        XCTAssertNil(cohort.rejection)
        cohort.observeUntypedHistorical(generation: 0)
        XCTAssertTrue(cohort.isAdmitted(projection))
        XCTAssertEqual(projection.localMessages(currentMessages: [replay, live], protectedLocalIDs: []).map(\.id), [live.id])
    }

    func testReadyDrainsAndLaterLiveContentAreDerivedAfterFinishWithoutChangingOrder() throws {
        let cached = CommandemChat.ChatMessage(role: "assistant", text: "unknown cached row")
        let held = CommandemChat.ChatMessage(role: "user", text: "owned held row", queued: true)
        let cohort = ChatHistoryReplayCohort()
        cohort.begin(generation: 1, context: context, priorMessages: [cached, held])
        let replay = try cohort.record(row("source-a"), generation: 1, scope: scope)
        cohort.recordMetadata(try metadata(), generation: 1)
        let projection = try finish(cohort)
        // Existing ready drain removes/re-appends held sends with a new UUID.
        let drained = CommandemChat.ChatMessage(role: "user", text: "owned held row")
        let later = CommandemChat.ChatMessage(role: "assistant", text: "later live row")
        let current = [cached, replay, drained, later]
        XCTAssertEqual(projection.localMessages(currentMessages: current, protectedLocalIDs: []).map(\.id), [drained.id, later.id])
        XCTAssertEqual(projection.localMessages(currentMessages: [cached, held, replay], protectedLocalIDs: [held.id]).map(\.id), [held.id])
        XCTAssertEqual(current.map(\.id), [cached.id, replay.id, drained.id, later.id])
    }

    func testEmptyPageStillRequiresExpectedOuterProjectAndProviderContext() throws {
        let cohort = ChatHistoryReplayCohort()
        cohort.begin(generation: 1, context: context, priorMessages: [])
        cohort.recordMetadata(try metadata(), generation: 1)
        let foreign = ChatHistoryReplayCohort.Scope(
            context: .init(project: "other-project", provider: "codex", account: "default"), session: "session-a")
        XCTAssertThrowsError(try cohort.finish(generation: 1, scope: foreign))
    }

    func testPostReadyUntypedHistoricalRevokesProjectionWhileLiveTranscriptRemainsIntact() throws {
        let cohort = ChatHistoryReplayCohort()
        cohort.begin(generation: 1, context: context, priorMessages: [])
        let replay = try cohort.record(row("source-a"), generation: 1, scope: scope)
        cohort.recordMetadata(try metadata(), generation: 1)
        let projection = try finish(cohort)
        XCTAssertTrue(cohort.isAdmitted(projection))
        // A late legacy replay gets a new UUID even though finish already ran.
        cohort.observeUntypedHistorical(generation: 1)
        let late = CommandemChat.ChatMessage(role: "thinking", text: "late legacy", historical: true)
        let current = [replay, late]
        XCTAssertFalse(cohort.isAdmitted(projection))
        XCTAssertEqual(current.map(\.id), [replay.id, late.id])
        XCTAssertThrowsError(try finish(cohort), "Revocation cannot reopen the sealed capture")
    }
}
