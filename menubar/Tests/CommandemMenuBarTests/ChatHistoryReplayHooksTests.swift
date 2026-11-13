import Foundation
import XCTest
@testable import CommandemMenuBar

/// External existing-seam matching source, UNCOMPILED/UNRUN.
/// No start/session event/process/provider/App or new runtime seam.
@MainActor
final class ChatHistoryReplayHooksTests: XCTestCase {
    private struct Lane {
        let chat: CommandemChat
        let project: String
        let session: String
    }
    private var root: URL!
    private var rootOwned = false
    private var suite: String!
    private var defaults: UserDefaults!
    private var suiteOwned = false
    private var priorDefaults: UserDefaults?
    private var priorJournal: URL?
    private var overridesInstalled = false
    private var chats: [CommandemChat] = []

    override func setUpWithError() throws {
        try super.setUpWithError()
        guard NSClassFromString("XCTestCase") != nil, !ChatTrace.enabled else {
            throw invalid("XCTEST_TRACE_ISOLATION_REQUIRED")
        }
        root = FileManager.default.temporaryDirectory
            .appendingPathComponent("chat-history-hooks-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        rootOwned = true
        suite = "commandem-chat-history-hooks-" + UUID().uuidString
        defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        guard defaults.persistentDomain(forName: suite)?.isEmpty != false else {
            throw invalid("NAMED_SUITE_NOT_FRESH")
        }
        suiteOwned = true
        priorDefaults = TestPrefsOverride.active
        priorJournal = InteractionEventJournal.pathOverride
        InteractionEventJournal.flushForTesting()
        TestPrefsOverride.active = defaults
        InteractionEventJournal.pathOverride = root.appendingPathComponent("interaction.jsonl")
        overridesInstalled = true
        defaults.set(ChatLifecyclePrefs.ResumeUnsent.chip.rawValue,
                     forKey: ChatLifecyclePrefs.resumeUnsentKey)
        defaults.set(false, forKey: "commandem.chatSmartReplies")
    }

    override func tearDownWithError() throws {
        // All handles are nil: this retires source state and drains only this
        // fixture's content-free journal while its private overrides still own it.
        for chat in chats { chat.stop() }
        chats.removeAll()
        if overridesInstalled {
            InteractionEventJournal.flushForTesting()
            InteractionEventJournal.pathOverride = priorJournal
            TestPrefsOverride.active = priorDefaults
            overridesInstalled = false
        }
        if suiteOwned {
            defaults.removePersistentDomain(forName: suite)
            suiteOwned = false
        }
        if rootOwned {
            try FileManager.default.removeItem(at: root)
            rootOwned = false
        }
        try super.tearDownWithError()
    }

    private func invalid(_ reason: String) -> NSError {
        NSError(domain: "ChatHistoryHooksFixture", code: 1,
                userInfo: [NSLocalizedDescriptionKey: "INSTRUMENT_INVALID: " + reason])
    }

    private func makeLane(preload: [CommandemChat.ChatMessage] = [],
                          held: [CommandemChat.HeldSend] = []) throws -> Lane {
        let project = "synthetic-history-project-" + UUID().uuidString
        let session = "synthetic-history-session-" + UUID().uuidString
        guard ChatTranscriptCache.get(session) == nil else { throw invalid("SESSION_NOT_FRESH") }
        let chat = CommandemChat()
        chats.append(chat)
        chat.registryProject = project
        chat.registryPreferenceKey = project
        chat.registryAgent = "codex"
        chat.setLastStartArgsForTesting(commandemPath: nil, project: project, agent: "codex")
        if !preload.isEmpty {
            chat.testSetMessages(preload)
            chat.testSetSessionID(session)
            ChatTranscriptCache.set(session, preload) // process memory only; exact owned key
        }
        if !held.isEmpty { chat.testSetHeldSends(held) } // private suite owns persistence
        chat.testPrepareForStart(resume: session, fork: false, project: project)
        // Existing direct setter avoids the real session handler's prefs writes.
        chat.testSetSessionID(session)
        XCTAssertNil(chat.processIdentifierForTesting)
        XCTAssertFalse(chat.autoContinue)
        XCTAssertNil(chat.pendingResend)
        return Lane(chat: chat, project: project, session: session)
    }

    private func receive(_ lane: Lane, _ object: [String: Any]) throws {
        let data = try JSONSerialization.data(withJSONObject: object)
        XCTAssertEqual(try JSONDecoder().decode(ChatEvent.self, from: data).event,
                       object["event"] as? String, "INSTRUMENT_INVALID: typed envelope")
        lane.chat.handle(data)
    }
    private func hello(_ lane: Lane, changing field: String? = nil, to value: Any? = nil) throws {
        var object: [String: Any] = ["event": "hello", "provider": "codex", "account": "default",
                                   "project": lane.project, "resumed": lane.session, "incognito": false]
        if let field, let value { object[field] = value }
        try receive(lane, object)
    }
    private func source(_ lane: Lane, id: String = "source-a", text: String = "saved source answer") throws {
        try receive(lane, ["event": "message", "role": "assistant", "text": text,
            "historical": true, "source_id": id, "record_revision": "r1"])
    }
    private func metadata(_ lane: Lane, session: String? = nil) throws {
        try receive(lane, ["event": "history_page", "history_page": [
            "schema_version": 1, "provider": "codex", "account": "default",
            "session": session ?? lane.session, "representation": "response_item",
            "source_current": true, "rows": [], "has_more": false,
            "body_preview_limited": false, "limits": [],
            "accounting": ["lookup_unbounded": true, "lookup_microseconds": 0,
                "source_bytes": 1, "metadata_bytes": 0, "witness_bytes": 1,
                "discovery_bytes": 1, "decoded_records": 1]
        ]])
    }
    private func ready(_ lane: Lane) throws { try receive(lane, ["event": "ready"]) }
    private func scope(_ lane: Lane) -> HistoryPageStore.Scope? {
        lane.chat.savedHistoryScope(presentationGeneration: 1,
                                   commandemIdentity: "synthetic-test-executable-identity")
    }
    private func assertRefused(_ lane: Lane, file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertNil(lane.chat.savedHistory, file: file, line: line)
        XCTAssertNotNil(lane.chat.savedHistoryFailure, file: file, line: line)
        XCTAssertNil(scope(lane), file: file, line: line)
        XCTAssertNil(lane.chat.savedHistoryLocalMessages(), file: file, line: line)
        XCTAssertNil(lane.chat.processIdentifierForTesting, file: file, line: line)
    }

    func testValidTypedReplaySealsAtActualReadyAndKeepsTheBufferedUUID() throws {
        let lane = try makeLane()
        try hello(lane)
        try source(lane)
        XCTAssertEqual(lane.chat.testHistoryBufferCount, 1)
        XCTAssertNil(lane.chat.savedHistory)
        try metadata(lane)
        try ready(lane)
        let saved = try XCTUnwrap(lane.chat.savedHistory)
        XCTAssertEqual(saved.messages.map(\.sourceID), ["source-a"])
        XCTAssertEqual(lane.chat.messages.map(\.id), saved.messages.map(\.id))
        XCTAssertEqual(saved.metadata.hasMore, false)
        XCTAssertNotNil(scope(lane))
        XCTAssertEqual(lane.chat.savedHistoryLocalMessages()?.map(\.id), [])
        XCTAssertNil(lane.chat.savedHistoryFailure)
    }

    func testLiveMessageEarlyFlushCannotEraseTheSeparateSourceCohort() throws {
        let lane = try makeLane()
        try hello(lane)
        try source(lane)
        try receive(lane, ["event": "message", "role": "assistant", "text": "current live answer"])
        XCTAssertEqual(lane.chat.testHistoryBufferCount, 0, "Real live-message path delivered its early flush")
        let before = lane.chat.messages
        XCTAssertEqual(before.count, 2)
        XCTAssertFalse(before[1].historical)
        try metadata(lane)
        try ready(lane)
        let saved = try XCTUnwrap(lane.chat.savedHistory)
        XCTAssertEqual(saved.messages.map(\.id), [before[0].id])
        XCTAssertEqual(lane.chat.savedHistoryLocalMessages()?.map(\.id), [before[1].id])
        XCTAssertEqual(lane.chat.messages, before)
        XCTAssertNotNil(scope(lane))
    }

    func testLegacyCacheAndQueuedBubbleStayUntouchedWhileOwnedHeldAndNewLocalAreProjected() throws {
        let cached = CommandemChat.ChatMessage(role: "assistant", text: "unknown legacy cache", historical: false)
        let queued = CommandemChat.ChatMessage(role: "user", text: "owned queued text", queued: true)
        let original = [cached, queued]
        let held = CommandemChat.HeldSend(id: queued.id, text: queued.text, images: [], wire: nil, roadmapRef: nil)
        let lane = try makeLane(preload: original, held: [held])
        try hello(lane)
        try source(lane)
        try receive(lane, ["event": "message", "role": "assistant", "text": "current local answer"])
        let beforeReady = lane.chat.messages
        XCTAssertEqual(beforeReady.count, 4)
        XCTAssertEqual(Array(beforeReady.prefix(2)), original)
        try metadata(lane)
        try ready(lane)
        let saved = try XCTUnwrap(lane.chat.savedHistory)
        XCTAssertEqual(lane.chat.messages, beforeReady)
        XCTAssertEqual(ChatTranscriptCache.get(lane.session), original, "Early-flushed empty replay must not rewrite the cache")
        XCTAssertEqual(lane.chat.heldSends.map(\.id), [queued.id])
        XCTAssertEqual(lane.chat.savedHistoryLocalMessages()?.map(\.id), [queued.id, beforeReady[3].id])
        XCTAssertFalse(saved.messages.map(\.id).contains(cached.id))
        XCTAssertFalse(saved.messages.map(\.id).contains(queued.id))
        XCTAssertTrue(lane.chat.messages[1].queued)
    }

    func testMalformedTypedJSONFollowedByValidEOFMetadataCannotQualifyEmptyHistory() throws {
        let lane = try makeLane()
        try hello(lane)
        let bad = try JSONSerialization.data(withJSONObject: [
            "event": "message", "role": "assistant", "text": "malformed source answer",
            "historical": true, "source_id": "source-a", "record_revision": "r1", "tool_error": "wrong-type"])
        XCTAssertThrowsError(try JSONDecoder().decode(ChatEvent.self, from: bad), "Instrument must hit the actual typed-decode catch")
        lane.chat.handle(bad)
        XCTAssertTrue(lane.chat.lastError?.hasPrefix("chat event decode failed:") == true)
        try metadata(lane)
        try ready(lane)
        XCTAssertTrue(lane.chat.messages.isEmpty)
        assertRefused(lane)
    }

    func testUntypedHistoricalPrivacyEarlyReturnRefusesBeforeAndAfterReadyButKeepsLegacyDisposition() throws {
        for afterReady in [false, true] {
            let lane = try makeLane()
            try hello(lane)
            try source(lane)
            if afterReady {
                try metadata(lane); try ready(lane)
                XCTAssertNotNil(scope(lane), "Positive admission must precede late revocation")
            }
            let correction = CommandemChat.ChatMessage(role: "user", text: "synthetic correction", queued: true)
            lane.chat.testSetMessages(lane.chat.messages + [correction])
            try receive(lane, ["event": "steer_failed", "historical": true,
                "user_message_id": correction.id.uuidString,
                "privacy": ["kind": "blocked", "phase": "steer", "audit_failed": false]])
            XCTAssertEqual(lane.chat.privacyIssue?.kind, .blocked)
            let retained = try XCTUnwrap(lane.chat.messages.first(where: { $0.id == correction.id }))
            XCTAssertEqual(retained.text, correction.text)
            XCTAssertFalse(retained.queued, "Existing privacy early return must still hold the exact queued bubble")
            XCTAssertTrue(lane.chat.messages.contains(where: { $0.role == "system" && $0.text.contains("Privacy prevented this correction") }))
            if !afterReady { try metadata(lane) }
            try ready(lane)
            assertRefused(lane)
        }
    }

    func testWrongExactHelloAttributionCannotAdmitSourceBrowsing() throws {
        let mismatches: [(String, Any)] = [("provider", "claude"), ("project", "foreign-project"),
                                           ("account", "foreign-account"), ("incognito", true)]
        for (field, value) in mismatches {
            let lane = try makeLane()
            try hello(lane, changing: field, to: value)
            try source(lane)
            try metadata(lane)
            try ready(lane)
            assertRefused(lane)
            XCTAssertEqual(lane.chat.messages.map(\.sourceID), ["source-a"], "Optional admission refusal must not erase a valid neutral source record")
        }
    }

    func testMetadataSessionMustMatchTheActualDirectlyBoundSession() throws {
        let lane = try makeLane()
        try hello(lane)
        try source(lane)
        try metadata(lane, session: "foreign-session")
        try ready(lane)
        assertRefused(lane)
        XCTAssertEqual(lane.chat.messages.map(\.sourceID), ["source-a"])
    }

    func testLateHistoricalRowsRevokeTheRetainedProjectionWithoutRewritingTheExistingTranscript() throws {
        for typed in [false, true] {
            let lane = try makeLane()
            try hello(lane)
            try source(lane)
            try metadata(lane)
            try ready(lane)
            let before = lane.chat.messages
            XCTAssertNotNil(scope(lane))
            if typed { try source(lane, id: "source-late", text: "late typed source") }
            else { try receive(lane, ["event": "thinking", "historical": true, "text": "late legacy replay"]) }
            assertRefused(lane)
            XCTAssertEqual(lane.chat.messages, before, "A new late buffered record cannot rewrite existing messages")
            XCTAssertEqual(lane.chat.testHistoryBufferCount, 1, "Existing buffering remains independent of paging refusal")
        }
    }
}


// Existing fixture lifecycle is preserved above; these additions use only its
// admitted private defaults/journal and fake executable files, never start().
extension ChatHistoryReplayHooksTests {
    private func ownedExecutable(_ name: String = "fake-commandem") throws -> URL {
        let url = root.appendingPathComponent(name)
        try Data("#!/bin/sh\nexit 99\n".utf8).write(to: url, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: url.path)
        return url
    }
    private func admitOwnerLane(executable: URL) throws -> Lane {
        let lane = try makeLane()
        lane.chat.setLastStartArgsForTesting(commandemPath: executable.path,
                                             project: lane.project, agent: "codex")
        try hello(lane); try source(lane); try metadata(lane); try ready(lane)
        XCTAssertNotNil(scope(lane), "INSTRUMENT_INVALID: owned source admission")
        return lane
    }

    func testUnavailableSavedHistoryKeepsNormalLatestFollowUntilPaneLeaves() throws {
        let lane = try makeLane()
        let box = ChatHistoryOwnerBox()
        XCTAssertFalse(box.present(chat: lane.chat, project: lane.project))
        XCTAssertTrue(box.isPresented(chat: lane.chat, project: lane.project))
        let lease = try XCTUnwrap(box.navigation.capture(), "Legacy/no-projection panes retain normal follow")
        XCTAssertTrue(box.navigation.permits(lease))
        XCTAssertNil(box.owner())
        box.deactivate()
        XCTAssertNil(box.navigation.capture())
        XCTAssertFalse(box.navigation.permits(lease))
    }

    func testUIProjectAndProxyWorkbenchScopeStayDistinctAndWrongOwnerCannotNavigate() throws {
        let lane = try admitOwnerLane(executable: ownedExecutable())
        let box = ChatHistoryOwnerBox()
        let uiProject = "synthetic-visible-parent"
        XCTAssertTrue(box.present(chat: lane.chat, project: uiProject))
        let owner = try XCTUnwrap(box.owner())
        XCTAssertEqual(owner.project, uiProject)
        let source = try XCTUnwrap(lane.chat.savedHistoryScope(
            presentationGeneration: owner.presentationGeneration, commandemIdentity: owner.commandemIdentity))
        XCTAssertEqual(source.project, lane.project)
        XCTAssertNotEqual(source.project, owner.project)
        XCTAssertTrue(box.executableIsCurrent())
        XCTAssertFalse(box.isPresented(chat: lane.chat, project: lane.project))
        let other = try makeLane()
        XCTAssertFalse(box.isPresented(chat: other.chat, project: uiProject))
    }

    func testOwnerLookupIsMemoryOnlyButExecutableAdmissionRejectsReplacement() throws {
        let executable = try ownedExecutable()
        let lane = try admitOwnerLane(executable: executable)
        let box = ChatHistoryOwnerBox()
        XCTAssertTrue(box.present(chat: lane.chat, project: lane.project))
        let first = try XCTUnwrap(box.owner())
        XCTAssertTrue(box.executableIsCurrent())
        try FileManager.default.removeItem(at: executable)
        _ = try ownedExecutable()
        let cached = try XCTUnwrap(box.owner(), "No filesystem lookup on continuous native token reads")
        XCTAssertEqual(cached.commandemIdentity, first.commandemIdentity)
        XCTAssertFalse(box.executableIsCurrent(), "Read admission must refuse replaced executable metadata")
        XCTAssertTrue(box.present(chat: lane.chat, project: lane.project))
        let replacement = try XCTUnwrap(box.owner())
        XCTAssertNotEqual(replacement.commandemIdentity, first.commandemIdentity)
        XCTAssertGreaterThan(replacement.presentationGeneration, first.presentationGeneration)
    }

    func testSourceRevocationRetiresReadEligibilityWithoutSuppressingLegacyFollow() throws {
        let lane = try admitOwnerLane(executable: ownedExecutable())
        let box = ChatHistoryOwnerBox()
        XCTAssertTrue(box.present(chat: lane.chat, project: lane.project))
        box.navigation.enterReading()
        XCTAssertNil(box.navigation.capture())
        try receive(lane, ["event": "thinking", "historical": true, "text": "late legacy replay"])
        XCTAssertNil(lane.chat.savedHistory)
        XCTAssertNil(box.owner(), "A captured descriptor cannot admit a revoked source cohort")
        XCTAssertFalse(box.present(chat: lane.chat, project: lane.project))
        XCTAssertNotNil(box.navigation.capture(), "Ordinary live transcript follows after source browsing is unavailable")
    }
}
