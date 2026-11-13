import Foundation
import Darwin
import XCTest
@testable import CommandemMenuBar

/// Baseline-compilable receiving controls: JSON enters the existing handle
/// seam and assertions use existing public chat state. No missing new symbol
/// or helper is used as RED evidence. No process, provider or UI is launched.
@MainActor
final class ChatPrivacyIssueTests: XCTestCase {
    private var root: URL!
    private var suite: String!
    private var defaults: UserDefaults!
    private var priorDefaults: UserDefaults?
    private var environment: [String: String?] = [:]
    private var chats: [CommandemChat] = []
    private let detail = "SYNTHETIC_PRIVATE_PATH_AND_POLICY_DETAIL"

    override func setUpWithError() throws {
        try super.setUpWithError()
        if let expected = ProcessInfo.processInfo.environment["COMMANDEM_PRIVACY_EXPECT_HOME"],
           NSHomeDirectory() != expected {
            throw NSError(domain: "PrivacyFixture", code: 1,
                          userInfo: [NSLocalizedDescriptionKey: "Private Foundation home was not delivered"])
        }
        root = FileManager.default.temporaryDirectory
            .appendingPathComponent("chat-privacy-" + UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        suite = "commandem-chat-privacy-" + UUID().uuidString
        defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        priorDefaults = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        environment = Dictionary(uniqueKeysWithValues: ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR"].map { key in
            (key, getenv(key).map { String(cString: $0) })
        })
        for key in environment.keys { setenv(key, root.path, 1) }
    }

    override func tearDownWithError() throws {
        chats.forEach { $0.stop() }
        chats = []
        TestPrefsOverride.active = priorDefaults
        defaults?.removePersistentDomain(forName: suite)
        for (key, value) in environment {
            if let value { setenv(key, value, 1) } else { unsetenv(key) }
        }
        if let root { try FileManager.default.removeItem(at: root) }
        try super.tearDownWithError()
    }

    private func makeChat() -> CommandemChat {
        let chat = CommandemChat()
        chats.append(chat)
        return chat
    }

    private func privacy(_ chat: CommandemChat, kind: String = "blocked", phase: String = "startup",
                         auditFailed: Bool = false, event: String = "error", messageID: UUID? = nil) throws {
        var json: [String: Any] = ["event": event, "message": detail,
            "privacy": ["kind": kind, "phase": phase, "audit_failed": auditFailed]]
        if let messageID { json["user_message_id"] = messageID.uuidString }
        let data = try JSONSerialization.data(withJSONObject: json)
        XCTAssertEqual(try JSONDecoder().decode(ChatEvent.self, from: data).event, event,
                       "INSTRUMENT_INVALID: existing event envelope did not decode")
        chat.handle(data)
    }

    func testContinuationRefusalKeepsAcceptedOriginalOutOfDraftAndQueue() throws {
        let chat = makeChat()
        let accepted = CommandemChat.ChatMessage(role: "user", text: "synthetic accepted original",
                                                originalPlainText: "synthetic accepted original")
        let queued = CommandemChat.ChatMessage(role: "user", text: "synthetic later queued message", queued: true)
        chat.messages = [accepted, queued]
        chat.pendingDraft = "synthetic editable draft"
        chat.pendingResend = "synthetic pending resend"
        chat.pendingImages = ["synthetic pending image"]
        chat.busy = true
        let held = CommandemChat.HeldSend(id: UUID(), text: "synthetic held message",
                                         images: ["synthetic held image"], wire: "synthetic held wire", roadmapRef: nil)
        chat.testSetHeldSends([held])
        try privacy(chat, kind: "review_required", phase: "continuation")
        XCTAssertNil(chat.lastError, "CONTINUATION_GENERIC_ERROR: use the inline privacy surface")
        XCTAssertNotNil(chat.privacyIssue, "CONTINUATION_ISSUE_MISSING: original was already accepted")
        XCTAssertFalse(chat.busy, "CONTINUATION_QUEUE_DRAIN: later queued message must not start")
        XCTAssertEqual(chat.pendingDraft, "synthetic editable draft", "never restore or resend the accepted original")
        XCTAssertEqual(chat.messages.first(where: { $0.id == queued.id })?.queued, true)
        chat.handle(Data(#"{"event":"ready"}"#.utf8))
        XCTAssertEqual(chat.pendingResend, "synthetic pending resend")
        XCTAssertEqual(chat.pendingImages, ["synthetic pending image"])
        XCTAssertEqual(chat.pendingDraft, "synthetic editable draft")
        XCTAssertEqual(chat.heldSends, [held], "privacy cannot silently consume held content")
        XCTAssertEqual(chat.messages.first(where: { $0.id == queued.id })?.text, queued.text)
        XCTAssertEqual(chat.messages.first(where: { $0.id == accepted.id })?.text, accepted.text)
        XCTAssertNil(chat.processIdentifierForTesting)
    }

    func testUnknownPrivacyPhaseUsesGenericIssueWithoutRestoringOrDraining() throws {
        let chat = makeChat()
        let original = CommandemChat.ChatMessage(role: "user", text: "synthetic ambiguous original",
                                                originalPlainText: "synthetic ambiguous original")
        let queued = CommandemChat.ChatMessage(role: "user", text: "synthetic queued message", queued: true)
        chat.messages = [original, queued]
        chat.pendingDraft = "synthetic editable draft"
        chat.pendingResend = "synthetic held text"
        chat.pendingImages = ["synthetic held image"]
        chat.busy = true
        let held = CommandemChat.HeldSend(id: UUID(), text: "synthetic held message",
                                         images: ["synthetic held image"], wire: "synthetic held wire", roadmapRef: nil)
        chat.testSetHeldSends([held])
        try privacy(chat, phase: "future_phase")
        XCTAssertNil(chat.lastError, "UNKNOWN_PHASE_GENERIC_ERROR: retain the inline privacy boundary")
        XCTAssertNotNil(chat.privacyIssue)
        XCTAssertFalse(chat.busy, "UNKNOWN_PHASE_QUEUE_DRAIN: unknown provenance cannot advance a queue")
        XCTAssertEqual(chat.pendingDraft, "synthetic editable draft", "unknown phase must never guess an unsent original")
        XCTAssertEqual(chat.messages.first(where: { $0.id == queued.id })?.queued, true)
        chat.handle(Data(#"{"event":"ready"}"#.utf8))
        XCTAssertEqual(chat.pendingResend, "synthetic held text")
        XCTAssertEqual(chat.pendingImages, ["synthetic held image"])
        XCTAssertEqual(chat.pendingDraft, "synthetic editable draft")
        XCTAssertEqual(chat.heldSends, [held], "privacy cannot silently consume held content")
        XCTAssertEqual(chat.messages.first(where: { $0.id == queued.id })?.text, queued.text)
        XCTAssertEqual(chat.messages.first(where: { $0.id == original.id })?.text, original.text)
        XCTAssertNil(chat.processIdentifierForTesting)
    }

    func testUnknownPrivacyPhaseSteeringKeepsOriginalRunningWithoutRawDetail() throws {
        let chat = makeChat()
        let correction = CommandemChat.ChatMessage(role: "user", text: "synthetic correction", queued: true,
                                                   originalPlainText: "synthetic correction")
        chat.messages = [.init(role: "user", text: "synthetic accepted original"), correction]
        chat.pendingDraft = "synthetic editable draft"
        chat.connected = true
        chat.busy = true
        let began = chat.turnStartedAt
        let reconnect = CommandemChat.ReconnectStatus(reason: "synthetic original reconnect", attempt: 1,
                                                       maxAttempts: 3, retryAt: Date())
        chat.reconnectStatus = reconnect
        try privacy(chat, phase: "future_phase", event: "steer_failed", messageID: correction.id)
        XCTAssertEqual(chat.reconnectStatus, reconnect, "unknown correction cannot reset original reconnect state")
        XCTAssertTrue(chat.busy, "unknown correction phase cannot terminate the accepted original")
        XCTAssertTrue(chat.connected)
        XCTAssertEqual(chat.turnStartedAt, began)
        XCTAssertNotNil(chat.privacyIssue)
        XCTAssertNil(chat.lastError)
        XCTAssertEqual(chat.pendingDraft, "synthetic editable draft")
        XCTAssertFalse(chat.notice?.contains(detail) == true, "unknown phase must not expose raw diagnostics")
        XCTAssertFalse(chat.messages.contains { $0.role == "system" && $0.text.contains(detail) })
        XCTAssertEqual(chat.messages.first(where: { $0.id == correction.id })?.text, correction.text)
        XCTAssertEqual(chat.messages.first(where: { $0.role == "user" })?.text, "synthetic accepted original")
        XCTAssertEqual(chat.heldCount, 0, "unknown correction cannot enter an automatic resend queue")
        XCTAssertNil(chat.processIdentifierForTesting)
    }

    func testPrivacyReadyCannotAutoRestorePersistedUnsentButHealthyReadyStillDoes() throws {
        defaults.removeObject(forKey: ChatLifecyclePrefs.resumeUnsentKey)
        XCTAssertEqual(ChatLifecyclePrefs.resumeUnsent, .autoResend, "INSTRUMENT_INVALID: auto-resend treatment missing")
        let phases: [String?] = ["startup", "turn", "continuation", "future_phase", nil]
        for phase in phases {
            let chat = makeChat()
            let project = "synthetic-privacy-persisted-" + UUID().uuidString
            chat.registryProject = project
            chat.registryPreferenceKey = project
            chat.registryAgent = "claude"
            let key = try XCTUnwrap(chat.unsentStorageKey)
            ChatUnsentPrefs.save(.init(
                pendingResend: .init(text: "synthetic persisted text", images: [], wire: nil, roadmapRef: nil),
                held: []), for: key)
            XCTAssertEqual(ChatUnsentPrefs.load(for: key)?.pendingResend?.text, "synthetic persisted text",
                           "INSTRUMENT_INVALID: isolated persisted unsent fixture missing")
            if let phase { try privacy(chat, phase: phase) }
            chat.handle(Data(#"{"event":"ready"}"#.utf8))
            if phase != nil {
                XCTAssertEqual(ChatUnsentPrefs.load(for: key)?.pendingResend?.text, "synthetic persisted text",
                               "PRIVACY_PERSISTED_DRAIN: ready cannot consume persisted text after refusal")
                XCTAssertFalse(chat.messages.contains { $0.role == "user" && $0.text == "synthetic persisted text" })
                XCTAssertFalse(chat.busy)
            } else {
                XCTAssertNil(ChatUnsentPrefs.load(for: key), "healthy ready keeps normal auto-restore behavior")
                XCTAssertNil(chat.lastError, "bare fixture has no stdin; healthy restore only witnesses record consumption")
            }
            ChatUnsentPrefs.clear(for: key)
            XCTAssertNil(chat.processIdentifierForTesting)
        }
    }

    func testRecognizedStartupPrivacyKindsAvoidGenericErrorAndKeepDrafts() throws {
        for kind in ["blocked", "review_required", "check_failed"] {
            for auditFailed in [false, true] {
                let chat = makeChat()
                chat.loading = true
                chat.pendingDraft = "synthetic composer draft"
                chat.pendingResend = "synthetic pending request"
                chat.pendingImages = ["synthetic attachment"]
                try privacy(chat, kind: kind, auditFailed: auditFailed)
                XCTAssertNil(chat.lastError, "PRIVACY_GENERIC_ERROR: typed privacy must use its dedicated issue surface")
                XCTAssertFalse(chat.loading)
                XCTAssertFalse(chat.busy)
                XCTAssertEqual(chat.pendingDraft, "synthetic composer draft")
                XCTAssertEqual(chat.pendingResend, "synthetic pending request")
                XCTAssertEqual(chat.pendingImages, ["synthetic attachment"])
                XCTAssertNil(chat.quotaHold)
                XCTAssertNil(chat.reconnectStatus)
                XCTAssertNil(chat.processIdentifierForTesting)
            }
        }
    }

    func testTypedTurnFailureDoesNotAdvanceQueuedBubbleOrDropHeldContent() throws {
        let chat = makeChat()
        let active = CommandemChat.ChatMessage(role: "user", text: "synthetic blocked turn")
        let queued = CommandemChat.ChatMessage(role: "user", text: "synthetic queued turn", queued: true)
        chat.messages = [active, queued]
        let held = CommandemChat.HeldSend(id: UUID(), text: "synthetic held request",
                                         images: ["synthetic image"], wire: "synthetic wire", roadmapRef: nil)
        chat.testSetHeldSends([held])
        chat.busy = true
        try privacy(chat, phase: "turn")
        XCTAssertNil(chat.lastError)
        XCTAssertFalse(chat.busy, "PRIVACY_QUEUE_ADVANCED: blocked turn must not mark the next queued message in flight")
        XCTAssertEqual(chat.messages.first(where: { $0.id == queued.id })?.queued, true)
        XCTAssertEqual(chat.messages.first(where: { $0.id == queued.id })?.text, queued.text)
        XCTAssertEqual(chat.heldSends, [held])
        XCTAssertNil(chat.processIdentifierForTesting)
    }

    func testReadyAfterPrivacyFailureCannotConsumePendingResendOrImages() throws {
        let chat = makeChat()
        chat.messages = [.init(role: "user", text: "synthetic retained transcript")]
        chat.pendingResend = "synthetic request requiring explicit future action"
        chat.pendingResendRoadmapRef = "synthetic-project@m-synthetic"
        chat.pendingImages = ["synthetic attachment"]
        try privacy(chat)
        chat.handle(Data(#"{"event":"ready"}"#.utf8))
        XCTAssertEqual(chat.pendingResend, "synthetic request requiring explicit future action",
                       "PRIVACY_READY_DRAIN: ready must not consume retained content after a privacy error")
        XCTAssertEqual(chat.pendingResendRoadmapRef, "synthetic-project@m-synthetic")
        XCTAssertEqual(chat.pendingImages, ["synthetic attachment"])
        XCTAssertNil(chat.lastError)
        XCTAssertNil(chat.processIdentifierForTesting)
    }

    func testTypedSteeringFailurePreservesRunningTurnAndExistingCorrectionDisposition() throws {
        let chat = makeChat()
        let correction = CommandemChat.ChatMessage(role: "user", text: "synthetic held correction", queued: true)
        chat.messages = [.init(role: "user", text: "synthetic active turn"), correction]
        chat.connected = true
        chat.busy = true
        let began = chat.turnStartedAt
        try privacy(chat, phase: "steer", event: "steer_failed", messageID: correction.id)
        XCTAssertTrue(chat.busy, "a rejected correction cannot terminate the still-running turn")
        XCTAssertTrue(chat.connected)
        XCTAssertEqual(chat.turnStartedAt, began)
        XCTAssertEqual(chat.messages.first(where: { $0.id == correction.id })?.queued, false)
        XCTAssertEqual(chat.messages.first(where: { $0.id == correction.id })?.text, correction.text)
        XCTAssertEqual(chat.heldCount, 0, "uncertain correction must not enter an automatically drained held queue")
        XCTAssertFalse(chat.notice?.contains(detail) == true,
                       "PRIVACY_RAW_DETAIL: typed steering failure must not publish raw provider text as a notice")
        XCTAssertFalse(chat.messages.contains { $0.role == "system" && $0.text.contains(detail) })
        XCTAssertNil(chat.lastError)
    }

    func testErrorWithSteeringPhaseCannotEndOrResetActiveTurn() throws {
        let chat = makeChat()
        chat.messages = [.init(role: "user", text: "synthetic active turn")]
        chat.connected = true
        chat.busy = true
        let began = chat.turnStartedAt
        try privacy(chat, kind: "check_failed", phase: "steer", auditFailed: true)
        XCTAssertTrue(chat.busy, "PRIVACY_STEER_ENDED_TURN: steering admission failed while the original turn remains active")
        XCTAssertEqual(chat.turnStartedAt, began)
        XCTAssertTrue(chat.connected)
        XCTAssertNil(chat.lastError)
    }

    func testOrdinaryLegacyErrorKeepsItsExistingGenericBehavior() throws {
        let chat = makeChat()
        chat.busy = true
        let raw = "synthetic ordinary transport problem; privacy gate words are not a typed signal"
        chat.handle(try JSONSerialization.data(withJSONObject: ["event": "error", "message": raw]))
        XCTAssertEqual(chat.lastError, raw)
        XCTAssertFalse(chat.busy)
        XCTAssertNil(chat.quotaHold)
    }

    func testUnknownOrMalformedOptionalPrivacyDoesNotBreakLegacyErrorDecoding() throws {
        let payloads: [Any] = [
            ["kind": "future_kind", "phase": "startup", "audit_failed": false],
            ["kind": "blocked", "phase": "startup", "audit_failed": "invalid-boolean"],
            ["kind": "blocked"], "invalid-object"
        ]
        for payload in payloads {
            let chat = makeChat()
            let data = try JSONSerialization.data(withJSONObject: ["event": "error", "message": detail, "privacy": payload])
            XCTAssertEqual(try JSONDecoder().decode(ChatEvent.self, from: data).event, "error")
            chat.handle(data)
            XCTAssertEqual(chat.lastError, detail, "invalid optional metadata must preserve the ordinary event envelope")
            XCTAssertFalse(chat.busy)
            XCTAssertNil(chat.processIdentifierForTesting)
        }
    }

    func testTypedTurnRefusalAppendsUnambiguousPlainTextToEditableDraft() throws {
        let chat = makeChat()
        var old = CommandemChat.ChatMessage(role: "user", text: "synthetic historical request")
        old.historical = true
        // Candidate fixture-delivery amendment: supply explicit manual text
        // provenance; baseline receiving assertions remain unchanged.
        let refused = CommandemChat.ChatMessage(role: "user", text: "synthetic refused plain text",
                                                originalPlainText: "synthetic refused plain text")
        let queued = CommandemChat.ChatMessage(role: "user", text: "synthetic later queued request", queued: true)
        chat.messages = [old, refused, queued]
        chat.pendingDraft = "synthetic existing draft"
        chat.pendingImages = ["synthetic newer attachment"]
        chat.busy = true
        try privacy(chat, phase: "turn")
        XCTAssertEqual(chat.pendingDraft, "synthetic existing draft\nsynthetic refused plain text",
                       "PRIVACY_DRAFT_NOT_RESTORED: exact refused plain text must return through the editable draft tee")
        XCTAssertEqual(chat.pendingImages, ["synthetic newer attachment"],
                       "draft restoration cannot reattach or discard images")
        XCTAssertEqual(chat.messages.first(where: { $0.id == refused.id })?.text, refused.text)
        XCTAssertNil(chat.pendingResend, "restoration is an editable draft, never an automatic resend")
        XCTAssertNil(chat.processIdentifierForTesting)
    }

    func testTypedSteerRefusalRestoresOnlyExactCorrectionUUIDAndAppendsDraft() throws {
        let chat = makeChat()
        // Candidate fixture-delivery amendment, same baseline assertions.
        let correction = CommandemChat.ChatMessage(role: "user", text: "synthetic refused correction", queued: true,
                                                   originalPlainText: "synthetic refused correction")
        let other = CommandemChat.ChatMessage(role: "user", text: "synthetic unrelated later correction", queued: true)
        chat.messages = [.init(role: "user", text: "synthetic running request"), correction, other]
        chat.pendingDraft = "synthetic existing draft"
        chat.pendingImages = ["synthetic newer attachment"]
        chat.busy = true
        try privacy(chat, phase: "steer", event: "steer_failed", messageID: correction.id)
        XCTAssertEqual(chat.pendingDraft, "synthetic existing draft\nsynthetic refused correction",
                       "PRIVACY_CORRECTION_DRAFT_NOT_RESTORED: restore the identified correction, never the last queued bubble")
        XCTAssertEqual(chat.pendingImages, ["synthetic newer attachment"])
        XCTAssertEqual(chat.messages.first(where: { $0.id == other.id })?.queued, true)
        XCTAssertTrue(chat.busy)
        XCTAssertNil(chat.pendingResend)
        XCTAssertNil(chat.processIdentifierForTesting)
    }

    func testDraftRestorationNeverGuessesAmbiguousTurnOrMissingCorrectionIdentity() throws {
        for hasMultipleCandidates in [false, true] {
            let chat = makeChat()
            chat.messages = hasMultipleCandidates
                ? [.init(role: "user", text: "synthetic first possible request"),
                   .init(role: "user", text: "synthetic second possible request")]
                : [.init(role: "assistant", text: "synthetic reply without a request identity")]
            chat.pendingDraft = "synthetic existing draft"
            chat.busy = true
            try privacy(chat, phase: "turn")
            XCTAssertEqual(chat.pendingDraft, "synthetic existing draft",
                           "ambiguous or missing request identity must leave recovery manual")
        }
        let missingOrForeignIDs: [UUID?] = [nil, UUID()]
        for messageID in missingOrForeignIDs {
            let chat = makeChat()
            chat.messages = [.init(role: "user", text: "synthetic active request"),
                             .init(role: "user", text: "synthetic queued correction", queued: true)]
            chat.pendingDraft = "synthetic existing draft"
            chat.busy = true
            try privacy(chat, phase: "steer", event: "steer_failed", messageID: messageID)
            XCTAssertEqual(chat.pendingDraft, "synthetic existing draft",
                           "missing or foreign correction UUID must never fall back to another bubble")
        }
    }

    func testTypedTurnRefusalPrefersActualActiveBubbleOverOtherLiveUserMessages() throws {
        let chat = makeChat()
        let old = CommandemChat.ChatMessage(role: "user", text: "synthetic earlier live request")
        // Candidate fixture-delivery amendment, same baseline assertions.
        let active = CommandemChat.ChatMessage(role: "user", text: "synthetic exact active request", queued: true,
                                               originalPlainText: "synthetic exact active request")
        let later = CommandemChat.ChatMessage(role: "user", text: "synthetic later queued request", queued: true)
        chat.messages = [old, active, later]
        chat.busy = true
        // Deliver the existing transition that assigns activeEvidenceBubble;
        // this is a receiving witness, not a new test-only identity seam.
        chat.handle(Data(#"{"event":"error","message":"synthetic ordinary completed turn failure"}"#.utf8))
        XCTAssertEqual(chat.lastError, "synthetic ordinary completed turn failure",
                       "INSTRUMENT_INVALID: ordinary terminal event did not take its legacy branch")
        XCTAssertTrue(chat.busy, "INSTRUMENT_INVALID: the existing queue transition did not start the next turn")
        XCTAssertEqual(chat.messages.first(where: { $0.id == active.id })?.queued, false,
                       "INSTRUMENT_INVALID: exact active bubble was not promoted")
        XCTAssertEqual(chat.messages.first(where: { $0.id == later.id })?.queued, true,
                       "INSTRUMENT_INVALID: later bubble advanced before the typed treatment")
        chat.pendingDraft = "synthetic existing draft"
        try privacy(chat, phase: "turn")
        XCTAssertEqual(chat.pendingDraft, "synthetic existing draft\nsynthetic exact active request",
                       "PRIVACY_ACTIVE_DRAFT_NOT_RESTORED: exact active identity must win over other live user messages")
        XCTAssertNil(chat.pendingResend)
        XCTAssertNil(chat.processIdentifierForTesting)
    }

    func testActualSendReceiptRestoresOriginalPlainTextWithoutReattachingImages() async throws {
        let fixtureImage = Data([0, 1, 2, 3]).base64EncodedString()
        let arms: [(text: String, images: [String])] = [
            ("synthetic original plain request", []),
            ("synthetic original image request", [fixtureImage]),
            ("", [fixtureImage])
        ]
        for arm in arms {
            let chat = makeChat()
            let input = Pipe(), output = Pipe()
            let received = expectation(description: "owned child received one actual send line")
            let exited = expectation(description: "owned finite child exited")
            let capture = ChatPrivacyPipeCapture(received)
            let child = Process()
            // One line is the entire protocol. This finite local receiver
            // echoes the bytes and exits; it cannot invoke a provider.
            child.executableURL = URL(fileURLWithPath: "/usr/bin/head")
            child.arguments = ["-n", "1"]
            child.standardInput = input
            child.standardOutput = output
            child.standardError = FileHandle.nullDevice
            child.terminationHandler = { _ in exited.fulfill() }
            output.fileHandleForReading.readabilityHandler = { handle in
                do { capture.receive(try handle.read(upToCount: 8192) ?? Data()) }
                catch { capture.failed() }
            }
            defer {
                output.fileHandleForReading.readabilityHandler = nil
                try? input.fileHandleForWriting.close()
                try? output.fileHandleForReading.close()
                if child.isRunning { child.terminate() }
            }
            try child.run()
            chat.testSeedTransportCapableProcess(child, transportDir: root.path,
                                                 stdin: input.fileHandleForWriting)
            chat.pendingDraft = "synthetic existing editable draft"
            chat.pendingImages = ["synthetic newer attachment"]
            chat.send(arm.text, images: arm.images)
            await fulfillment(of: [received], timeout: 3)
            // Close also bounds the receiver if the send failed to deliver.
            try? input.fileHandleForWriting.close()
            await fulfillment(of: [exited], timeout: 3)
            XCTAssertFalse(child.isRunning, "INSTRUMENT_INVALID: owned finite child did not exit")
            let receipt = capture.snapshot()
            XCTAssertFalse(receipt.failed, "INSTRUMENT_INVALID: bounded pipe receiver failed")
            XCTAssertTrue(receipt.bytes.contains(0x0A), "INSTRUMENT_INVALID: actual send did not reach the receiver")
            let line = receipt.bytes.prefix { $0 != 0x0A }
            let json = try XCTUnwrap(JSONSerialization.jsonObject(with: Data(line)) as? [String: Any])
            XCTAssertEqual(json["text"] as? String, arm.text,
                           "INSTRUMENT_INVALID: actual send did not serialize original plaintext")
            XCTAssertEqual(json["images"] as? [String] ?? [], arm.images,
                           "INSTRUMENT_INVALID: actual send did not serialize the fixture images")
            XCTAssertTrue(chat.busy, "INSTRUMENT_INVALID: actual send did not create an active turn")
            let displayed = try XCTUnwrap(chat.messages.last(where: { $0.role == "user" })?.text)
            if !arm.images.isEmpty {
                XCTAssertTrue(displayed.contains("🖼"), "INSTRUMENT_INVALID: image-label formatter was not delivered")
            }
            try privacy(chat, phase: "turn")
            let expected = arm.text.isEmpty ? "synthetic existing editable draft"
                : "synthetic existing editable draft\n" + arm.text
            XCTAssertEqual(chat.pendingDraft, expected,
                           "PRIVACY_ACTUAL_SEND_DRAFT: restore original plaintext, never the decorated image label")
            XCTAssertEqual(chat.pendingImages, ["synthetic newer attachment"],
                           "privacy restoration cannot reattach or discard images")
            XCTAssertNil(chat.pendingResend)
            chat.stop()
        }
    }

    func testClosedPrivacyKindsPhasesAndAuditStateCreateFreshOccurrences() throws {
        let chat = makeChat()
        var ids = Set<UUID>()
        for kind in ["blocked", "review_required", "check_failed"] {
            for phase in ["startup", "turn", "steer", "continuation"] {
                for auditFailed in [false, true] {
                    try privacy(chat, kind: kind, phase: phase, auditFailed: auditFailed)
                    let issue = try XCTUnwrap(chat.privacyIssue)
                    XCTAssertEqual(issue.kind.rawValue, kind)
                    XCTAssertEqual(issue.phase.rawValue, phase)
                    XCTAssertEqual(issue.auditFailed, auditFailed)
                    XCTAssertFalse(issue.imagesNotReattached)
                    XCTAssertTrue(ids.insert(issue.id).inserted)
                    XCTAssertNil(chat.lastError)
                }
            }
        }
    }

    func testDismissIsExactOccurrencePresentationOnlyAndCannotReleaseReadyResend() throws {
        let chat = makeChat()
        chat.pendingResend = "synthetic retained request"
        chat.pendingImages = ["synthetic retained attachment"]
        try privacy(chat)
        let first = try XCTUnwrap(chat.privacyIssue)
        try privacy(chat)
        let second = try XCTUnwrap(chat.privacyIssue)
        XCTAssertNotEqual(first.id, second.id)
        chat.dismissPrivacyIssue(id: first.id)
        XCTAssertEqual(chat.privacyIssue, second)
        chat.dismissPrivacyIssue(id: second.id)
        XCTAssertNil(chat.privacyIssue)
        chat.handle(Data(#"{"event":"ready"}"#.utf8))
        chat.handle(Data(#"{"event":"ready"}"#.utf8))
        XCTAssertEqual(chat.pendingResend, "synthetic retained request")
        XCTAssertEqual(chat.pendingImages, ["synthetic retained attachment"])
        XCTAssertNil(chat.processIdentifierForTesting)
    }

    func testNewStartClearsPresentationAndNewGenerationEndsNarrowReadySuppression() throws {
        let chat = makeChat()
        chat.pendingResend = "synthetic retained request"
        try privacy(chat)
        chat.handle(Data(#"{"event":"ready"}"#.utf8))
        XCTAssertEqual(chat.pendingResend, "synthetic retained request")
        chat.start(commandemPath: nil, project: "synthetic-privacy-project", mode: "default", resume: nil)
        XCTAssertNil(chat.privacyIssue)
        XCTAssertEqual(chat.pendingResend, "synthetic retained request")
        chat.handle(Data(#"{"event":"ready"}"#.utf8))
        XCTAssertNil(chat.pendingResend, "new generation retains the existing ready drain behavior")
        XCTAssertNil(chat.processIdentifierForTesting, "nil binary prevents any provider launch")
    }

    func testMalformedOptionalMetadataAndOrdinaryMessagesHaveNoPrivacyAuthority() throws {
        let payloads: [Any] = [NSNull(), [:], "invalid", 7,
            ["kind": "future_kind", "phase": "turn", "audit_failed": true],
            ["kind": "blocked", "phase": "turn", "audit_failed": "true"]]
        for payload in payloads {
            let chat = makeChat()
            chat.handle(try JSONSerialization.data(withJSONObject:
                ["event": "error", "message": detail, "privacy": payload]))
            XCTAssertNil(chat.privacyIssue)
            XCTAssertEqual(chat.lastError, detail)
        }
        let chat = makeChat()
        let data = try JSONSerialization.data(withJSONObject: ["event": "queued",
            "privacy": ["kind": "blocked", "phase": "turn", "audit_failed": true]])
        chat.handle(data)
        XCTAssertNil(chat.privacyIssue, "categories on an unrelated event cannot create an issue")
        chat.busy = true
        try privacy(chat, phase: "turn", event: "steer_failed")
        XCTAssertNil(chat.privacyIssue, "a contradictory steering phase retains legacy handling")
        XCTAssertTrue(chat.busy)
    }

    func testUnknownOriginNeverRestoresTextOrInfersImagesFromLegacyLabel() throws {
        for text in ["synthetic unknown plain origin", "synthetic legacy label 🖼 1", "synthetic automatic marker"] {
            let chat = makeChat()
            chat.messages = [.init(role: "user", text: text)]
            chat.busy = true
            chat.pendingDraft = "synthetic existing draft"
            chat.pendingImages = ["synthetic newer attachment"]
            try privacy(chat, phase: "turn")
            XCTAssertEqual(chat.pendingDraft, "synthetic existing draft")
            XCTAssertEqual(chat.pendingImages, ["synthetic newer attachment"])
            XCTAssertFalse(try XCTUnwrap(chat.privacyIssue).imagesNotReattached)
        }
    }

    func testMultipleKnownManualOriginsWithoutActiveIdentityNeverChooseLatest() throws {
        let chat = makeChat()
        chat.messages = [
            .init(role: "user", text: "synthetic first label", originalPlainText: "synthetic first original"),
            .init(role: "user", text: "synthetic later label", originalPlainText: "synthetic later original")
        ]
        chat.pendingDraft = "synthetic existing draft"
        chat.busy = true
        try privacy(chat, phase: "turn")
        XCTAssertEqual(chat.pendingDraft, "synthetic existing draft")
        XCTAssertNil(chat.pendingResend)
    }

    func testKnownImageOriginWarnsWithoutRestoringLabelOrChangingAttachments() throws {
        for original in ["synthetic original text", ""] {
            let chat = makeChat()
            chat.messages = [.init(role: "user", text: "synthetic decorated label 🖼 1",
                                   originalPlainText: original, hadImages: true)]
            chat.busy = true
            chat.pendingImages = ["synthetic newer attachment"]
            try privacy(chat, phase: "turn")
            XCTAssertEqual(chat.pendingDraft, original.isEmpty ? nil : original)
            XCTAssertTrue(try XCTUnwrap(chat.privacyIssue).imagesNotReattached)
            XCTAssertEqual(chat.pendingImages, ["synthetic newer attachment"])
        }
    }

    func testHeldSendProvenanceKeepsManualDisplayButNeverHiddenWireOrAutomaticPrompt() throws {
        let chat = makeChat()
        chat.quotaHold = .init(kind: .limit, reason: "synthetic hold", resetsAt: nil,
                               hits: 1, startedAt: Date(), sendAtReset: false)
        chat.send("synthetic manual display", images: ["synthetic image"], wire: "synthetic hidden wire")
        let manual = try XCTUnwrap(chat.messages.last)
        XCTAssertEqual(manual.originalPlainText, "synthetic manual display")
        XCTAssertTrue(manual.hadImages)
        chat.send("synthetic automatic prompt", auto: true, wire: "synthetic hidden continuation")
        let automatic = try XCTUnwrap(chat.messages.last)
        XCTAssertNil(automatic.originalPlainText)
        XCTAssertFalse(automatic.hadImages)
        XCTAssertNil(chat.processIdentifierForTesting)
    }

    func testPrivacySteeringFailurePreservesOriginalReplyReconnectStatusUntilOrdinaryProgress() throws {
        for event in ["error", "steer_failed"] {
            let chat = makeChat()
            chat.connected = true
            chat.busy = true
            chat.handle(Data(#"{"event":"reconnecting","message":"synthetic original reply reconnect","attempt":2,"max_attempts":4,"retry_in_seconds":30}"#.utf8))
            let original = try XCTUnwrap(chat.reconnectStatus,
                                         "INSTRUMENT_INVALID: actual reconnecting event did not create status")
            XCTAssertEqual(original.reason, "synthetic original reply reconnect",
                           "INSTRUMENT_INVALID: reconnect reason was not delivered")
            XCTAssertEqual(original.attempt, 2)
            XCTAssertEqual(original.maxAttempts, 4)
            XCTAssertTrue(chat.busy)
            let began = chat.turnStartedAt
            try privacy(chat, kind: "check_failed", phase: "steer", auditFailed: true, event: event)
            XCTAssertEqual(chat.reconnectStatus, original,
                           "PRIVACY_STEER_CLEARED_RECONNECT: a correction refusal is not progress of the original reply")
            XCTAssertTrue(chat.busy)
            XCTAssertEqual(chat.turnStartedAt, began)
            chat.handle(Data(#"{"event":"queued"}"#.utf8))
            XCTAssertNil(chat.reconnectStatus, "ordinary progress must retain its existing clearing behavior")
        }
    }
}

/// The sole background callback owns at most one 8 KiB line. The fixture
/// checks the real received bytes before making any restoration assertion.
private final class ChatPrivacyPipeCapture: @unchecked Sendable {
    private let lock = NSLock()
    private let received: XCTestExpectation
    private var bytes = Data()
    private var didFail = false
    private var signalled = false

    init(_ received: XCTestExpectation) { self.received = received }

    func receive(_ chunk: Data) {
        lock.lock(); defer { lock.unlock() }
        guard !signalled else { return }
        if bytes.count + chunk.count > 8192 {
            didFail = true
        } else {
            bytes.append(chunk)
        }
        if didFail || bytes.contains(0x0A) {
            signalled = true
            received.fulfill()
        }
    }

    func failed() {
        lock.lock(); defer { lock.unlock() }
        didFail = true
        if !signalled { signalled = true; received.fulfill() }
    }

    func snapshot() -> (bytes: Data, failed: Bool) {
        lock.lock(); defer { lock.unlock() }
        return (bytes, didFail)
    }
}
