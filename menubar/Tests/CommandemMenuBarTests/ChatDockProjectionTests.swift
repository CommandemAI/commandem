import SwiftUI
import XCTest
@testable import CommandemMenuBar

#if DEBUG
/// The dock projection lists every live alert; nothing masks another.
@MainActor final class ChatDockProjectionTests: XCTestCase {
    private func status(_ title: String) -> ChatLimitDockStatus {
        .init(symbol: "hourglass", title: title, line: "Resets at 5:00 PM", details: [])
    }

    func testUsageHoldAndGenericErrorAreTwoItems() {
        let items = ChatDockProjection.items(.init(
            quotaHold: status("Claude · usage limit"), lastError: "send failed: broken pipe"))
        XCTAssertEqual(items.map(\.source), [.quotaHold, .lastError])
        XCTAssertEqual(items.map(\.cls), [.limit, .turnFailed])
        XCTAssertEqual(items[1].message, "send failed: broken pipe", "the error shows its actual text")
        XCTAssertEqual(items[1].action, .init(kind: .retry, title: "Retry"))
    }

    func testReconnectDoesNotMaskLimitOrError() {
        let items = ChatDockProjection.items(.init(
            limitResume: status("t"), reconnectReason: "network", lastError: "boom"))
        XCTAssertEqual(items.map(\.source), [.limitResume, .reconnect, .lastError])
        XCTAssertEqual(items[0].action?.kind, .cancelResume)
        XCTAssertEqual(items[1].action, .init(kind: .retryNow, title: "Retry now"))
    }

    func testResumeAndHoldBothListed() {
        let items = ChatDockProjection.items(.init(limitResume: status("a"), quotaHold: status("b")))
        XCTAssertEqual(items.map(\.source), [.limitResume, .quotaHold])
    }

    func testHoldActionFollowsAccountSwitchOffer() {
        let plain = ChatDockProjection.items(.init(quotaHold: status("t")))
        XCTAssertEqual(plain[0].action, .init(kind: .openUsage, title: "Open Usage"))
        let offer = ChatDockProjection.items(.init(quotaHold: status("t"), switchAccount: "spare"))
        XCTAssertEqual(offer[0].action, .init(kind: .switchAccount("spare"), title: "Switch account"))
    }

    func testErrorIsClassifiedOnce() {
        let limited = ChatDockProjection.items(.init(
            modelLimit: .init(title: "Fable limit reached", actionTitle: "Review", detail: "d"),
            lastError: "You've reached your Fable limit"))
        XCTAssertEqual(limited.map(\.source), [.modelLimit], "a model limit owns its error text")
        XCTAssertEqual(limited[0].cls, .limit)

        let capacity = ChatDockProjection.items(.init(lastError: "Selected model is at capacity. Please try a different model."))
        XCTAssertEqual(capacity.map(\.source), [.capacity])
        XCTAssertEqual(capacity[0].title, "Model temporarily at capacity")
        XCTAssertEqual(capacity[0].cls, .limit)

        let launch = ChatDockProjection.items(.init(
            lastError: "Codex disconnected before turn completion: EOF", agent: "codex"))
        XCTAssertEqual(launch.map(\.source), [.launchFailure])
        XCTAssertEqual(launch[0].title, "Codex disconnected")
        XCTAssertEqual(launch[0].cls, .connection)
    }

    func testNothingLiveYieldsNoItems() {
        XCTAssertTrue(ChatDockProjection.items(.init()).isEmpty)
    }

    func testWordingHasNoEmDash() {
        let items = ChatDockProjection.items(.init(reconnectReason: "x", lastError: "y"))
        for item in items { XCTAssertFalse((item.title + item.message + (item.action?.title ?? "")).contains("\u{2014}")) }
    }

    func testApprovalFirstRecoveryLast() {
        let items = ChatDockProjection.items(.init(
            quotaHold: status("t"), lastError: "boom", planReady: true,
            flaggedRefusal: "Codex declined this turn", restoredUnsentCount: 2, interrupted: true, peerNote: true))
        XCTAssertEqual(items.map(\.source),
            [.planReady, .quotaHold, .lastError, .flaggedRefusal, .restoredUnsent, .interrupted, .peerNote])
        XCTAssertEqual(items.map(\.cls),
            [.approval, .limit, .turnFailed, .turnFailed, .recovery, .recovery, .recovery])
        XCTAssertEqual(items[0].action, .init(kind: .approve, title: "Approve & proceed"))
    }

    func testActionFailureIsABlockedSendWithDismiss() {
        let items = ChatDockProjection.items(.init(actionFailure: "Couldn't rewind; sent as a new message instead"))
        XCTAssertEqual(items.map(\.source), [.actionFailure])
        XCTAssertEqual(items[0].cls, .blockedSend)
        XCTAssertEqual(items[0].message, "Couldn't rewind; sent as a new message instead")
        XCTAssertEqual(items[0].action, .init(kind: .dismiss, title: "Dismiss"))
    }

    private func errorEvent(_ message: String, errorClass: String?) throws -> Data {
        var obj: [String: Any] = ["event": "error", "message": message]
        if let errorClass { obj["error_class"] = errorClass }
        return try JSONSerialization.data(withJSONObject: obj)
    }

    func testSignInClassYieldsSignInActionOnEveryAgent() throws {
        for agent in ["claude", "codex", "gemini", "antigravity"] {
            let chat = CommandemChat()
            chat.setLastStartArgsForTesting(project: "p", agent: agent, account: "default")
            // Wording no string matcher would know: only the class can say sign-in.
            chat.handle(try errorEvent("provider said no 7731", errorClass: "sign_in"))
            XCTAssertEqual(chat.lastErrorClass, .signIn, agent)
            let items = ChatDockProjection.items(
                ChatAlertDockLeaf<EmptyView>.input(chat: chat, agent: agent, now: Date()))
            XCTAssertEqual(items.map(\.source), [.signIn], agent)
            XCTAssertEqual(items.first?.cls, .signIn, agent)
            XCTAssertEqual(items.first?.action, .init(kind: .signIn, title: "Sign in"), agent)
            XCTAssertEqual(items.first?.message, "provider said no 7731", agent)
        }
    }

    func testAbsentClassFallsBackToMessageMatching() throws {
        let chat = CommandemChat()
        chat.setLastStartArgsForTesting(project: "p", agent: "codex", account: "default")
        chat.handle(try errorEvent("Codex disconnected before turn completion: EOF", errorClass: nil))
        XCTAssertNil(chat.lastErrorClass)
        let items = ChatDockProjection.items(ChatAlertDockLeaf<EmptyView>.input(chat: chat, agent: "codex", now: Date()))
        XCTAssertEqual(items.map(\.source), [.launchFailure])
    }

    func testClassPicksTheDockClassForAnUnmatchedError() {
        func cls(_ c: ChatErrorClassVocab) -> ChatDockItem? {
            ChatDockProjection.items(.init(lastError: "odd wording 1180", errorClass: c)).first
        }
        XCTAssertEqual(cls(.connection)?.cls, .connection)
        XCTAssertEqual(cls(.connection)?.action?.title, "Reconnect")
        XCTAssertEqual(cls(.limit)?.cls, .limit)
        XCTAssertEqual(cls(.blockedSend)?.cls, .blockedSend)
        XCTAssertEqual(cls(.turnFailed)?.cls, .turnFailed)
        XCTAssertEqual(cls(.unknown)?.cls, .turnFailed, "unknown keeps the generic failure")
    }

    func testUnknownClassValueIsIgnored() throws {
        let chat = CommandemChat()
        chat.handle(try errorEvent("x", errorClass: "from_a_newer_proxy"))
        XCTAssertNil(chat.lastErrorClass)
    }
}
#endif
