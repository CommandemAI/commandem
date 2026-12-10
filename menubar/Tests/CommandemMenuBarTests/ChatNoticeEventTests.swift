import XCTest
@testable import CommandemMenuBar

// The proxy's drift alarm (an unrecognized claude frame, e.g. claude
// 2.1.281's command_lifecycle) arrives as a notice. It must not end the turn:
// as an "error" it cleared busy mid-turn, and the next send's tier router then
// restarted the session under a live turn (owner screenshots 2026-09-24).
@MainActor
final class ChatNoticeEventTests: XCTestCase {
    func testNoticeKeepsTurnStateAndShowsText() {
        let chat = CommandemChat()
        chat.busy = true
        chat.loading = true
        chat.handle(Data(#"{"event":"notice","text":"claude emitted an unrecognized event type \"x\""}"#.utf8))
        XCTAssertTrue(chat.busy, "a notice must not end the turn")
        XCTAssertTrue(chat.loading)
        XCTAssertNil(chat.lastError)
        XCTAssertEqual(chat.notice, #"claude emitted an unrecognized event type "x""#)
    }

    func testAPIRetryNoticeCategoryMatchesVocab() throws {
        struct Vocab: Decodable {
            struct Retry: Decodable { let notice_category: String }
            let chat_api_retry: Retry
        }

        var url = URL(fileURLWithPath: #filePath)
        for _ in 0..<4 { url.deleteLastPathComponent() }
        url.appendPathComponent("contract/vocab.json")
        let vocab = try JSONDecoder().decode(Vocab.self, from: Data(contentsOf: url))
        XCTAssertEqual(ChatAPIRetryVocab.noticeCategory.rawValue, vocab.chat_api_retry.notice_category)
    }

    func testAPIRetryReplacesInlineNoticeAndClearsOnSuccess() {
        let chat = CommandemChat()
        chat.busy = true
        chat.handle(Data(#"{"event":"notice","notice_category":"\#(ChatAPIRetryVocab.noticeCategory.rawValue)","text":"Retry attempt 1"}"#.utf8))
        XCTAssertEqual(chat.apiRetryNotice, "Retry attempt 1")
        chat.handle(Data(#"{"event":"notice","notice_category":"\#(ChatAPIRetryVocab.noticeCategory.rawValue)","text":"Retry attempt 2"}"#.utf8))
        XCTAssertEqual(chat.apiRetryNotice, "Retry attempt 2")
        XCTAssertTrue(chat.busy)
        XCTAssertNil(chat.noticeOccurrence)
        XCTAssertTrue(chat.messages.isEmpty)

        chat.handle(Data(#"{"event":"result","text":"Recovered"}"#.utf8))
        XCTAssertNil(chat.apiRetryNotice)
    }

    func testDismissPreservesSessionAndPendingWork() throws {
        let chat = CommandemChat()
        chat.setSessionIDForTesting("synthetic-session")
        chat.connected = true
        chat.busy = true
        chat.loading = true
        chat.autoContinue = true
        chat.pendingConfirm = .init(id: "synthetic-confirm", tool: "synthetic-tool", preview: "synthetic-preview")
        chat.pendingPlan = "synthetic-plan"
        chat.pendingDraft = "synthetic-draft"
        chat.pendingResend = "synthetic-resend"
        chat.pendingImages = ["synthetic-image"]
        chat.lastError = "synthetic-error"
        chat.rateLimit = .init(status: "rejected", type: "five_hour", resetsAt: nil, overage: false)
        chat.quotaHold = .init(kind: .limit, reason: "synthetic-hold", resetsAt: nil,
                               hits: 1, startedAt: Date(timeIntervalSince1970: 10), sendAtReset: false)
        // A held send with no registry/session process cannot dispatch or persist.
        XCTAssertNil(chat.unsentStorageKey)
        chat.send("synthetic queued message", tierRouted: true)
        XCTAssertEqual(chat.heldCount, 1)
        chat.notice = "Informational synthetic notice"
        let occurrence = try XCTUnwrap(chat.noticeOccurrence)
        let messages = chat.messages, held = chat.heldSends
        let hold = chat.quotaHold, rate = chat.rateLimit
        let confirm = chat.pendingConfirm, turnStart = chat.turnStartedAt
        let autoRemaining = chat.autoContinueRemaining
        let streaming = chat.streaming, thinking = chat.thinking

        XCTAssertTrue(chat.dismissNotice(occurrence))
        XCTAssertNil(chat.notice)
        XCTAssertEqual(chat.messages, messages)
        XCTAssertEqual(chat.heldSends, held)
        XCTAssertEqual(chat.quotaHold, hold)
        XCTAssertEqual(chat.rateLimit, rate)
        XCTAssertEqual(chat.pendingConfirm, confirm)
        XCTAssertEqual(chat.pendingPlan, "synthetic-plan")
        XCTAssertEqual(chat.pendingDraft, "synthetic-draft")
        XCTAssertEqual(chat.pendingResend, "synthetic-resend")
        XCTAssertEqual(chat.pendingImages, ["synthetic-image"])
        XCTAssertEqual(chat.lastError, "synthetic-error")
        XCTAssertEqual(chat.sessionID, "synthetic-session")
        XCTAssertEqual(chat.turnStartedAt, turnStart)
        XCTAssertEqual(chat.autoContinueRemaining, autoRemaining)
        XCTAssertEqual(chat.streaming, streaming)
        XCTAssertEqual(chat.thinking, thinking)
        XCTAssertTrue(chat.connected)
        XCTAssertTrue(chat.busy)
        XCTAssertTrue(chat.loading)
        XCTAssertTrue(chat.autoContinue)
    }

    func testStaleDismissalPreservesSameAndDifferentTextReplacements() throws {
        for replacement in ["synthetic notice", "new synthetic notice"] {
            let chat = CommandemChat()
            chat.notice = "synthetic notice"
            let old = try XCTUnwrap(chat.noticeOccurrence)
            chat.notice = replacement
            let current = try XCTUnwrap(chat.noticeOccurrence)
            XCTAssertNotEqual(old.id, current.id)
            XCTAssertFalse(chat.dismissNotice(old))
            XCTAssertEqual(chat.noticeOccurrence, current)
            XCTAssertTrue(chat.dismissNotice(current))
            XCTAssertNil(chat.notice)
        }
    }

    func testDismissalCannotClearAnotherChatWithIdenticalNotice() throws {
        let source = CommandemChat(), other = CommandemChat()
        source.notice = "synthetic notice"
        other.notice = "synthetic notice"
        let sourceNotice = try XCTUnwrap(source.noticeOccurrence)
        let otherNotice = try XCTUnwrap(other.noticeOccurrence)
        XCTAssertFalse(other.dismissNotice(sourceNotice))
        XCTAssertEqual(other.noticeOccurrence, otherNotice)
        XCTAssertEqual(source.noticeOccurrence, sourceNotice)
        XCTAssertTrue(source.dismissNotice(sourceNotice))
        XCTAssertEqual(other.noticeOccurrence, otherNotice)
    }

    func testFutureNoticeEventAppearsAndOldActionCannotDismissIt() throws {
        let chat = CommandemChat()
        let event = Data(#"{"event":"notice","text":"synthetic notice"}"#.utf8)
        chat.handle(event)
        let first = try XCTUnwrap(chat.noticeOccurrence)
        XCTAssertTrue(chat.dismissNotice(first))
        XCTAssertFalse(chat.dismissNotice(first))
        chat.handle(event)
        let next = try XCTUnwrap(chat.noticeOccurrence)
        XCTAssertNotEqual(first.id, next.id)
        XCTAssertFalse(chat.dismissNotice(first))
        XCTAssertEqual(chat.noticeOccurrence, next)
    }

    func testBannerEqualityUsesOccurrenceAndExcludesCallbacks() {
        let first = ChatNoticeOccurrence(text: "synthetic notice")
        let sameTextNewOccurrence = ChatNoticeOccurrence(text: "synthetic notice")
        var invoked = 0
        let a = ChatNoticeBanner(notice: first, onDismiss: { invoked += 1 })
        let b = ChatNoticeBanner(notice: first, onDismiss: { invoked += 2 })
        let c = ChatNoticeBanner(notice: sameTextNewOccurrence, onDismiss: {})
        let d = ChatNoticeBanner(notice: .init(text: "different synthetic notice"), onDismiss: {})
        XCTAssertEqual(a, b)
        XCTAssertNotEqual(a, c)
        XCTAssertNotEqual(a, d)
        XCTAssertEqual(invoked, 0)
    }
}
