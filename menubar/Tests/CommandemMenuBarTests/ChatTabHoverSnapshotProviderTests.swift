import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatTabHoverSnapshotProviderTests: XCTestCase {
    private func identity(project: String = "Fixture", namespace: String = "fixture-pane",
                          agent: String = "codex", configuredModel: String = "default",
                          effort: String = "high", account: String = "fixture-account",
                          sessionID: String? = nil, chatIdentity: ObjectIdentifier? = nil)
        -> ChatTabHoverSnapshotProvider.RequestIdentity {
        .init(project: project, namespace: namespace, agent: agent,
              configuredModel: configuredModel, effort: effort, account: account,
              sessionID: sessionID, chatIdentity: chatIdentity)
    }

    func testEveryRequestIdentityFieldParticipatesInAsyncReadmission() {
        let baseline = identity()
        let chat = CommandemChat()
        let changed: [(String, ChatTabHoverSnapshotProvider.RequestIdentity)] = [
            ("project", identity(project: "Other fixture")),
            ("namespace", identity(namespace: "other-pane")),
            ("agent", identity(agent: "local")),
            ("configuredModel", identity(configuredModel: "fixture-model")),
            ("effort", identity(effort: "low")),
            ("account", identity(account: "other-account")),
            ("sessionID", identity(sessionID: "fixture-session")),
            ("chatIdentity", identity(chatIdentity: ObjectIdentifier(chat))),
        ]
        XCTAssertEqual(baseline, identity(), "An unchanged request remains admissible")
        for (field, candidate) in changed {
            XCTAssertNotEqual(baseline, candidate, "Changing \(field) must reject an in-flight snapshot")
        }
    }

    func testReplacingChatObjectRejectsSnapshotEvenWithTheSameSessionID() {
        let first = CommandemChat(), second = CommandemChat()
        XCTAssertNotEqual(identity(sessionID: "same-session", chatIdentity: ObjectIdentifier(first)),
                          identity(sessionID: "same-session", chatIdentity: ObjectIdentifier(second)))
    }

    func testCapturePrefersReportedVersionAndShowsAvailableSessionFields() {
        let chat = CommandemChat()
        chat.sessionModel = "reported-model-5.1"
        chat.connected = true
        chat.promptTokens = 50
        chat.contextWindow = 100
        let instant = Date(timeIntervalSince1970: 1000)
        chat.messages = [.init(role: "user", text: "Synthetic prompt", timestamp: instant),
                         .init(role: "assistant", text: "Synthetic reply", timestamp: instant)]
        let result = ChatTabHoverSnapshotProvider.capture(project: "Synthetic", agent: "codex",
            configuredModel: "configured-model", effort: "high", account: "fixture-profile", chat: chat)
        XCTAssertEqual(result.resolvedModelID, "reported-model-5.1")
        XCTAssertTrue(result.modelLabel.contains("5.1"))
        XCTAssertEqual(result.account, "fixture-profile")
        XCTAssertEqual(result.stateLabel, "Connected, idle")
        XCTAssertEqual(result.lastActivity, instant)
        XCTAssertEqual(result.turnCount, 1)
        XCTAssertEqual(result.pendingApprovals, 0)
        XCTAssertTrue(result.contextDetail?.contains("50%") == true)
    }

    func testMissingChatDoesNotInventActivityCountsOrVersion() {
        let result = ChatTabHoverSnapshotProvider.capture(project: "Synthetic", agent: "claude",
            configuredModel: "default", effort: "default", account: "default", chat: nil)
        XCTAssertNil(result.resolvedModelID)
        XCTAssertNil(result.account)
        XCTAssertNil(result.lastActivity)
        XCTAssertNil(result.turnCount)
        XCTAssertNil(result.pendingApprovals)
        XCTAssertNil(result.contextDetail)
        XCTAssertEqual(result.stateLabel, "Session not loaded")
    }

    func testLoadedTurnCountIsBoundedAndLabelsPartialTail() {
        let chat = CommandemChat()
        chat.messages = (0..<(ChatTabHoverSnapshotProvider.messageInspectionLimit + 1)).map {
            .init(role: "user", text: "Synthetic \($0)")
        }
        let result = ChatTabHoverSnapshotProvider.capture(project: "Synthetic", agent: "local",
            configuredModel: "fixture:7b", effort: "default", account: "default", chat: chat)
        XCTAssertEqual(result.turnCount, ChatTabHoverSnapshotProvider.messageInspectionLimit)
        XCTAssertTrue(result.turnCountIsLowerBound)
        XCTAssertNil(result.weeklyQuota)
    }

    func testCumulativeContextKeepsTelemetryFramingInHover() {
        let chat = CommandemChat()
        chat.contextWindow = 100
        chat.promptTokens = 101
        let result = ChatTabHoverSnapshotProvider.capture(project: "Synthetic", agent: "local",
            configuredModel: "fixture:7b", effort: "default", account: "default", chat: chat)
        XCTAssertTrue(result.contextDetail?.hasPrefix("turn") == true)
        XCTAssertFalse(result.contextDetail?.contains("%") == true)
    }
}
