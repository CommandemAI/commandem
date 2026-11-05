import XCTest
@testable import CommandemMenuBar

@MainActor
final class ChatTabHoverSnapshotProviderTests: XCTestCase {
    private func identity(project: String = "Fixture", namespace: String = "fixture-pane",
                          agent: String = "codex", configuredModel: String = "default",
                          effort: String = "high", account: String = "fixture-account",
                          sessionID: String? = nil, chatIdentity: ObjectIdentifier? = nil, requestedMode: String? = nil)
        -> ChatTabHoverSnapshotProvider.RequestIdentity {
        .init(project: project, namespace: namespace, agent: agent,
              configuredModel: configuredModel, effort: effort, account: account,
              sessionID: sessionID, chatIdentity: chatIdentity, requestedMode: requestedMode)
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
            ("requestedMode", identity(requestedMode: "plan")),
        ]
        XCTAssertEqual(baseline, identity(), "An unchanged request remains admissible")
        for (field, candidate) in changed {
            XCTAssertNotEqual(baseline, candidate, "Changing \(field) must reject an in-flight snapshot")
        }
    }

    func testLegacyCaptureDoesNotInventRequestedOrProviderMode() {
        let legacy = ChatTabHoverSnapshotProvider.capture(project: "Synthetic", agent: "codex",
            configuredModel: "configured", effort: "high", account: "fixture", chat: nil)
        XCTAssertNil(legacy.requestedMode)
        XCTAssertEqual(legacy.requestedModeDetail, "Requested mode: Unknown (not provided)")
        XCTAssertNil(legacy.resolvedModelID)
        XCTAssertEqual(legacy.stateLabel, "Session not loaded")
    }

    func testExplicitRequestedModeAddsDetailWithoutReplacingSessionMetadata() {
        let chat = CommandemChat()
        chat.sessionModel = "reported-model-5.1"
        chat.connected = true
        chat.promptTokens = 50
        chat.contextWindow = 100
        let instant = Date(timeIntervalSince1970: 1000)
        chat.messages = [.init(role: "user", text: "Synthetic", timestamp: instant)]
        let before = ChatTabHoverSnapshotProvider.capture(project: "Synthetic", agent: "codex",
            configuredModel: "configured", effort: "high", account: "fixture", chat: chat)
        let mode = ChatTabHoverSnapshotProvider.capture(project: "Synthetic", agent: "codex",
            configuredModel: "configured", effort: "high", account: "fixture", chat: chat, requestedMode: "plan")
        XCTAssertEqual(mode.requestedMode, "plan")
        XCTAssertEqual(mode.requestedModeDetail, "Requested mode: Plan")
        XCTAssertEqual(mode.project, before.project)
        XCTAssertEqual(mode.agentLabel, before.agentLabel)
        XCTAssertEqual(mode.modelLabel, before.modelLabel)
        XCTAssertEqual(mode.resolvedModelID, before.resolvedModelID)
        XCTAssertEqual(mode.effortLabel, before.effortLabel)
        XCTAssertEqual(mode.account, before.account)
        XCTAssertEqual(mode.stateLabel, before.stateLabel)
        XCTAssertEqual(mode.lastActivity, before.lastActivity)
        XCTAssertEqual(mode.contextDetail, before.contextDetail)
        XCTAssertEqual(mode.turnCount, before.turnCount)
        XCTAssertEqual(mode.turnCountIsLowerBound, before.turnCountIsLowerBound)
        XCTAssertEqual(mode.pendingApprovals, before.pendingApprovals)
        // Codex with no report preserves the existing explicit Unknown meter.
        // Requested mode must neither erase nor replace that quota metadata.
        XCTAssertNotNil(before.weeklyQuota)
        XCTAssertEqual(before.weeklyQuota?.tone, .unavailable)
        XCTAssertEqual(before.weeklyQuota?.percentageText, "?")
        XCTAssertEqual(before.weeklyQuota?.fillFraction, 0)
        XCTAssertEqual(before.weeklyQuota?.stale, false)
        XCTAssertNotNil(mode.weeklyQuota)
        XCTAssertEqual(mode.weeklyQuota?.tone, before.weeklyQuota?.tone)
        XCTAssertEqual(mode.weeklyQuota?.percentageText, before.weeklyQuota?.percentageText)
        XCTAssertEqual(mode.weeklyQuota?.fillFraction, before.weeklyQuota?.fillFraction)
        XCTAssertEqual(mode.weeklyQuota?.stale, before.weeklyQuota?.stale)
    }

    func testUnknownRequestedModeRemainsRequestedDataAndMissingRemainsUnknown() {
        let make: (String?) -> ChatTabHoverSnapshot = { mode in
            ChatTabHoverSnapshotProvider.capture(project: "Synthetic", agent: "local",
                configuredModel: "fixture:7b", effort: "default", account: "default", chat: nil,
                requestedMode: mode)
        }
        XCTAssertEqual(make("future-mode").requestedModeDetail, "Requested mode: future-mode")
        XCTAssertEqual(make("").requestedModeDetail, "Requested mode: Unknown (not provided)")
        XCTAssertEqual(make(nil).requestedModeDetail, "Requested mode: Unknown (not provided)")
        XCTAssertLessThanOrEqual(make(String(repeating: "x", count: 10000)).requestedModeDetail.utf8.count,
                                "Requested mode: ".utf8.count + 96)
    }

    func testRequestedModeCutoffPreservesScalarsAndIncludesEllipsisInsideValueBudget() {
        let prefix = "Requested mode: "
        let fixtures: [(String, String)] = [
            (String(repeating: "a", count: 92) + "é" + String(repeating: "z", count: 10),
             String(repeating: "a", count: 92) + "…"),
            (String(repeating: "a", count: 91) + "😀" + String(repeating: "z", count: 10),
             String(repeating: "a", count: 91) + "…"),
            (String(repeating: "a", count: 93) + "€z", String(repeating: "a", count: 93) + "…"),
            (String(repeating: "a", count: 91) + "e\u{0301}" + String(repeating: "z", count: 10),
             String(repeating: "a", count: 91) + "e…"),
            (String(repeating: "a", count: 94) + "é", String(repeating: "a", count: 94) + "é"),
        ]
        for (raw, expected) in fixtures {
            let result = ChatTabHoverSnapshotProvider.capture(project: "Synthetic", agent: "local",
                configuredModel: "fixture", effort: "default", account: "default", chat: nil,
                requestedMode: raw)
            XCTAssertEqual(result.requestedMode, raw, "The full requested value remains admission data")
            XCTAssertEqual(result.requestedModeDetail, prefix + expected)
            XCTAssertFalse(result.requestedModeDetail.unicodeScalars.contains { $0.value == 0xFFFD },
                           "Truncation must not invent a replacement scalar")
            XCTAssertLessThanOrEqual(result.requestedModeDetail.utf8.count, prefix.utf8.count + 96,
                                    "The ellipsis is inside the96-byte mode VALUE budget")
        }
    }

    func testModeOnlyChangeRejectsPriorRequestIdentityAndUnchangedModeReadmits() {
        let old = identity(requestedMode: "plan")
        XCTAssertEqual(old, identity(requestedMode: "plan"))
        XCTAssertNotEqual(old, identity(requestedMode: "default"),
                          "The existing root after-await equality must reject the old requested-mode value")
        XCTAssertNotEqual(old, identity(), "Legacy missing mode is not the same as a supplied mode")
    }

    func testNilPathLoadCarriesRequestedModeWithoutProviderReads() async throws {
        let loaded = await ChatTabHoverSnapshotProvider.load(project: "Synthetic", agent: "codex",
            configuredModel: "fixture", effort: "default", account: "fixture", chat: nil,
            commandemPath: nil, requestedMode: "acceptEdits")
        let result = try XCTUnwrap(loaded)
        XCTAssertEqual(result.requestedMode, "acceptEdits")
        XCTAssertEqual(result.requestedModeDetail, "Requested mode: Auto-edit")
        // Nil path skips readers; it does not claim Codex lacks a weekly allowance.
        XCTAssertNotNil(result.weeklyQuota)
        XCTAssertEqual(result.weeklyQuota?.tone, .unavailable)
        XCTAssertEqual(result.weeklyQuota?.percentageText, "?")
        XCTAssertEqual(result.weeklyQuota?.fillFraction, 0)
        XCTAssertEqual(result.weeklyQuota?.stale, false)
        XCTAssertNil(result.resolvedModelID)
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
