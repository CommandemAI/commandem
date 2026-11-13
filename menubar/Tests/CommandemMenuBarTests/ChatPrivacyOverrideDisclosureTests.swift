import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

/// Receiving controls compile against the untreated native model. Their oracle
/// is existing transcript/notice state, never a newly introduced payload type.
/// No executable, provider, process or UI is started by this fixture.
@MainActor
final class ChatPrivacyOverrideDisclosureTests: XCTestCase {
    private let rawCanary = "SYNTHETIC_PRIVATE_OVERRIDE_DIAGNOSTIC"
    private let authorizedPrefix = "Project privacy override authorized this attempt"
    private let invalidPrefix = "Privacy override disclosure could not be verified"
    private var root: URL!
    private var suite: String!
    private var defaults: UserDefaults!
    private var priorDefaults: UserDefaults?
    private var environment: [String: String?] = [:]

    private typealias Fixture = (chat: CommandemChat,
                                messages: [CommandemChat.ChatMessage],
                                held: [CommandemChat.HeldSend])

    override func setUpWithError() throws {
        try super.setUpWithError()
        if let expected = ProcessInfo.processInfo.environment["COMMANDEM_PRIVACY_EXPECT_HOME"],
           NSHomeDirectory() != expected {
            throw NSError(domain: "PrivacyDisclosureFixture", code: 1,
                          userInfo: [NSLocalizedDescriptionKey: "Private Foundation home was not delivered"])
        }
        root = FileManager.default.temporaryDirectory
            .appendingPathComponent("privacy-disclosure-" + UUID().uuidString, isDirectory: true)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        suite = "commandem-privacy-disclosure-" + UUID().uuidString
        defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        priorDefaults = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        environment = Dictionary(uniqueKeysWithValues: ["COMMANDEM_HOME", "COMMANDEM_SUPPORT_DIR"].map { key in
            (key, getenv(key).map { String(cString: $0) })
        })
        for key in environment.keys { setenv(key, root.path, 1) }
    }

    override func tearDownWithError() throws {
        TestPrefsOverride.active = priorDefaults
        defaults?.removePersistentDomain(forName: suite)
        for (key, value) in environment {
            if let value { setenv(key, value, 1) } else { unsetenv(key) }
        }
        if let root { try FileManager.default.removeItem(at: root) }
        try super.tearDownWithError()
    }

    private func fixture() -> Fixture {
        let chat = CommandemChat()
        let original = CommandemChat.ChatMessage(role: "user", text: "synthetic accepted request",
                                                originalPlainText: "synthetic accepted request")
        let queued = CommandemChat.ChatMessage(role: "user", text: "synthetic queued request", queued: true)
        let held = CommandemChat.HeldSend(id: UUID(), text: "synthetic held request",
                                         images: ["synthetic held image"], wire: "synthetic held wire", roadmapRef: nil)
        chat.messages = [original, queued]
        chat.testSetHeldSends([held])
        chat.busy = true
        chat.loading = true
        chat.connected = true
        chat.pendingDraft = "synthetic editable draft"
        chat.pendingResend = "synthetic pending resend"
        chat.pendingResendRoadmapRef = "synthetic-project@m-synthetic"
        chat.pendingImages = ["synthetic pending image"]
        chat.pendingPlan = "synthetic pending plan"
        chat.lastError = "synthetic prior error"
        chat.autoContinue = false
        return (chat, [original, queued], [held])
    }

    private func payload(id: String = String(repeating: "a", count: 64),
                         route: String = "ordinary_sensitive_review", classification: String = "internal",
                         phase: String = "turn", messageIDs: [String] = ["synthetic-owner:1"]) -> [String: Any] {
        ["occurrence_id": id, "route": route, "classification": classification,
         "phase": phase, "message_ids": messageIDs]
    }

    private func receive(_ chat: CommandemChat, payload: Any, historical: Bool = false) throws {
        let data = try JSONSerialization.data(withJSONObject: [
            "event": "notice", "text": rawCanary, "privacy_override": payload, "historical": historical
        ])
        XCTAssertEqual(try JSONDecoder().decode(ChatEvent.self, from: data).event, "notice",
                       "INSTRUMENT_INVALID: existing notice envelope did not decode")
        chat.handle(data)
    }

    private func rows(_ chat: CommandemChat, prefix: String) -> [CommandemChat.ChatMessage] {
        chat.messages.filter { $0.role == "system" && $0.text.hasPrefix(prefix) }
    }

    private func assertUnchanged(_ value: Fixture, file: StaticString = #filePath, line: UInt = #line) {
        let chat = value.chat
        XCTAssertEqual(Array(chat.messages.prefix(value.messages.count)), value.messages, file: file, line: line)
        XCTAssertEqual(chat.messages.filter { $0.role == "user" }, value.messages, file: file, line: line)
        XCTAssertEqual(chat.heldSends, value.held, file: file, line: line)
        XCTAssertTrue(chat.busy, file: file, line: line)
        XCTAssertTrue(chat.loading, file: file, line: line)
        XCTAssertTrue(chat.connected, file: file, line: line)
        XCTAssertEqual(chat.pendingDraft, "synthetic editable draft", file: file, line: line)
        XCTAssertEqual(chat.pendingResend, "synthetic pending resend", file: file, line: line)
        XCTAssertEqual(chat.pendingResendRoadmapRef, "synthetic-project@m-synthetic", file: file, line: line)
        XCTAssertEqual(chat.pendingImages, ["synthetic pending image"], file: file, line: line)
        XCTAssertEqual(chat.pendingPlan, "synthetic pending plan", file: file, line: line)
        XCTAssertEqual(chat.lastError, "synthetic prior error", file: file, line: line)
        XCTAssertFalse(chat.autoContinue, file: file, line: line)
        XCTAssertNil(chat.processIdentifierForTesting, file: file, line: line)
        XCTAssertFalse(chat.notice?.contains(rawCanary) == true, file: file, line: line)
        XCTAssertFalse(chat.messages.contains { $0.text.contains(rawCanary) }, file: file, line: line)
    }

    func testValidDisclosureUsesFixedAttemptRowsAndPreservesPendingState() throws {
        let routes = [("ordinary_sensitive_review", "internal", "sensitive-content review"),
                      ("ordinary_sensitive_review", "confidential", "sensitive-content review"),
                      ("classified_posture", "confidential", "Confidential"),
                      ("classified_posture", "restricted", "Restricted")]
        for (route, classification, label) in routes {
            for phase in ["startup", "turn", "steer"] {
                let value = fixture()
                try receive(value.chat, payload: payload(route: route, classification: classification, phase: phase,
                                                        messageIDs: phase == "startup" ? [] : [value.messages[0].id.uuidString]))
                let authorized = rows(value.chat, prefix: authorizedPrefix)
                XCTAssertEqual(authorized.count, 1, "DISCLOSURE_MISSING: typed attempt needs a fixed local system row")
                XCTAssertTrue(authorized.first?.text.contains(label) == true)
                XCTAssertEqual(rows(value.chat, prefix: invalidPrefix).count, 0)
                assertUnchanged(value)
            }
        }
    }

    func testDistinctOccurrencesRenderSeparatelyAndExactReplayDoesNotDuplicate() throws {
        let value = fixture()
        let first = payload()
        let second = payload(id: String(repeating: "b", count: 64))
        try receive(value.chat, payload: first)
        try receive(value.chat, payload: first)
        XCTAssertEqual(rows(value.chat, prefix: authorizedPrefix).count, 1,
                       "DISCLOSURE_REPLAY: replay cannot manufacture another authorized attempt")
        try receive(value.chat, payload: second)
        try receive(value.chat, payload: first)
        XCTAssertEqual(rows(value.chat, prefix: authorizedPrefix).count, 2)
        XCTAssertEqual(rows(value.chat, prefix: invalidPrefix).count, 0)
        assertUnchanged(value)
    }

    func testConflictingOccurrenceReuseWarnsWithoutCreatingAnotherAuthorization() throws {
        let conflicts: [[String: Any]] = [
            payload(route: "classified_posture", classification: "restricted"),
            payload(phase: "steer"),
            payload(messageIDs: ["different-owner:2"])
        ]
        for conflict in conflicts {
            let value = fixture()
            try receive(value.chat, payload: payload())
            try receive(value.chat, payload: conflict)
            XCTAssertEqual(rows(value.chat, prefix: authorizedPrefix).count, 1)
            XCTAssertEqual(rows(value.chat, prefix: invalidPrefix).count, 1,
                           "DISCLOSURE_CONFLICT: reused occurrence cannot assert a different authorized attempt")
            assertUnchanged(value)
        }
    }

    func testMalformedAndFuturePayloadsWarnWithoutAuthorizationOrRawFallback() throws {
        var missingID = payload(); missingID.removeValue(forKey: "occurrence_id")
        var missingRoute = payload(); missingRoute.removeValue(forKey: "route")
        var missingClassification = payload(); missingClassification.removeValue(forKey: "classification")
        var missingPhase = payload(); missingPhase.removeValue(forKey: "phase")
        var wrongID = payload(); wrongID["occurrence_id"] = 7
        var wrongMessages = payload(); wrongMessages["message_ids"] = [7]
        let invalid: [Any] = [
            NSNull(), "malformed", [], [:], missingID, missingRoute, missingClassification, missingPhase,
            wrongID, wrongMessages,
            payload(id: ""), payload(id: String(repeating: "a", count: 63)),
            payload(id: String(repeating: "a", count: 65)), payload(id: String(repeating: "A", count: 64)),
            payload(id: String(repeating: "g", count: 64)),
            payload(route: "future_route"), payload(classification: "future_classification"),
            payload(phase: "future_phase"), payload(phase: ""),
            payload(route: "classified_posture", classification: "internal"),
            payload(messageIDs: ["invalid identity"]), payload(messageIDs: [String(repeating: "x", count: 129)])
        ]
        for (index, invalidPayload) in invalid.enumerated() {
            let value = fixture()
            try receive(value.chat, payload: invalidPayload)
            XCTAssertEqual(rows(value.chat, prefix: authorizedPrefix).count, 0, "invalid case \(index)")
            XCTAssertEqual(rows(value.chat, prefix: invalidPrefix).count, 1,
                           "DISCLOSURE_INVALID: invalid case \(index) needs a fixed warning")
            assertUnchanged(value)
        }
    }

    func testHistoricalDisclosureCannotCreateCurrentUseOrBindLiveMessage() throws {
        let value = fixture()
        try receive(value.chat, payload: payload(messageIDs: [value.messages[0].id.uuidString]), historical: true)
        XCTAssertEqual(rows(value.chat, prefix: authorizedPrefix).count, 0,
                       "DISCLOSURE_HISTORICAL: replayed history is not a new current authorized attempt")
        assertUnchanged(value)
    }

    func testOrdinaryNoticeRetainsLegacyTextAndDoesNotCreateAuthorization() throws {
        let value = fixture()
        let text = "synthetic ordinary informational notice"
        value.chat.handle(try JSONSerialization.data(withJSONObject: ["event": "notice", "text": text]))
        XCTAssertEqual(value.chat.notice, text)
        XCTAssertEqual(value.chat.messages, value.messages)
        XCTAssertEqual(rows(value.chat, prefix: authorizedPrefix).count, 0)
        XCTAssertEqual(rows(value.chat, prefix: invalidPrefix).count, 0)
        assertUnchanged(value)
    }
}
