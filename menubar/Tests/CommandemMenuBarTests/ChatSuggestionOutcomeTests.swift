import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Mission 600/602 suggestion funnel, the send-path half: an inserted chip
/// leaves a SuggestionSeed on the chat, and the send (or the lack of one)
/// resolves it into sent / edited / abandoned. Drives the real send() through
/// a held turn (no process needed) against a temp journal, and reads back
/// only the suggestion-family rows.
@MainActor
final class ChatSuggestionOutcomeTests: XCTestCase {
    private var journal: URL!

    override func setUp() {
        super.setUp()
        journal = FileManager.default.temporaryDirectory
            .appendingPathComponent("suggestion-outcome-\(UUID().uuidString).jsonl")
        InteractionEventJournal.pathOverride = journal
        InteractionEventJournal.resetForTesting()
    }
    override func tearDown() {
        InteractionEventJournal.flushForTesting()
        InteractionEventJournal.pathOverride = nil
        try? FileManager.default.removeItem(at: journal)
        super.tearDown()
    }

    private func suggestionRows() -> [[String: Any]] {
        InteractionEventJournal.flushForTesting()
        let text = (try? String(contentsOf: journal, encoding: .utf8)) ?? ""
        return text.split(separator: "\n").compactMap {
            (try? JSONSerialization.jsonObject(with: Data($0.utf8))) as? [String: Any]
        }.filter { $0["family"] as? String == "suggestion" }
    }
    private func stages() -> [String] { suggestionRows().map { $0["stage"] as? String ?? "" } }

    private func heldChat() -> CommandemChat {
        let c = CommandemChat()
        c.registryProject = "outcome-proj"
        c.registryPreferenceKey = "outcome-proj"
        c.setLastStartArgsForTesting(commandemPath: nil, project: "outcome-proj", agent: "claude")
        c.handle(Data(#"{"event":"error","message":"You've hit your session limit · resets 1am (America/New_York)"}"#.utf8))
        return c
    }
    private func seed(_ text: String, id: String = "sug-1", impression: String = "imp-1",
                      privacy: PrivacyMode = .standard) -> SuggestionSeed {
        SuggestionSeed(impressionID: impression, suggestionID: id, family: "starter",
                       generationPath: "history_retrieval", source: "conversation_inventory",
                       project: "outcome-proj", provider: "claude", account: "",
                       model: "sonnet", privacyMode: privacy, rank: 2, text: text)
    }

    func testEditBucketBoundaries() {
        XCTAssertEqual(ChatSuggestionEvidence.editBucket(original: "abc", sent: "abc"), "none")
        let base = String(repeating: "a", count: 100)
        XCTAssertEqual(ChatSuggestionEvidence.editBucket(original: base, sent: base + "bbbbb"), "tiny")      // 5%
        XCTAssertEqual(ChatSuggestionEvidence.editBucket(original: base, sent: base + String(repeating: "b", count: 20)), "small")   // 20%
        XCTAssertEqual(ChatSuggestionEvidence.editBucket(original: base, sent: base + String(repeating: "b", count: 50)), "medium")  // 50%
        XCTAssertEqual(ChatSuggestionEvidence.editBucket(original: base, sent: "zz"), "large")
        XCTAssertEqual(ChatSuggestionEvidence.editBucket(original: "", sent: "anything"), "large")
    }

    func testAnUneditedSendRecordsSentOnlyAndCarriesNoText() {
        let c = heldChat()
        c.bindSuggestionSeed(seed("Add the regression test first"))
        c.send("Add the regression test first")
        let r = suggestionRows()
        XCTAssertEqual(r.map { $0["stage"] as? String ?? "" }, ["sent"])
        XCTAssertEqual(r.first?["suggestion_id"] as? String, "sug-1")
        XCTAssertEqual(r.first?["impression_id"] as? String, "imp-1")
        XCTAssertEqual(r.first?["rank"] as? Int, 2)
        XCTAssertEqual(r.first?["suggestion_family"] as? String, "starter")
        XCTAssertEqual(r.first?["redaction"] as? String, "content-free")
        for row in r { XCTAssertNil(row["text"]); XCTAssertNil(row["message"]) }
        let raw = (try? String(contentsOf: journal, encoding: .utf8)) ?? ""
        XCTAssertFalse(raw.contains("regression test"), "suggestion or sent text must never reach the journal")
    }

    func testAnEditedSendRecordsEditedWithABucketThenSent() {
        let c = heldChat()
        c.bindSuggestionSeed(seed("Add the regression test first"))
        c.send("Add the regression test first, then refactor the tokenizer")
        let r = suggestionRows()
        XCTAssertEqual(r.map { $0["stage"] as? String ?? "" }, ["edited", "sent"])
        XCTAssertEqual(r.first?["edit_distance_bucket"] as? String, "large")
        XCTAssertNil(r.last?["edit_distance_bucket"], "only the edited row carries a bucket")
    }

    func testTheSeedIsConsumedSoALaterSendIsNotAttributed() {
        let c = heldChat()
        c.bindSuggestionSeed(seed("hello"))
        c.send("hello")
        c.send("an unrelated second message")
        XCTAssertEqual(stages(), ["sent"])
    }

    func testSentSuggestionCanBeRatedOnceWithoutRetainingText() {
        let c = heldChat()
        c.bindSuggestionSeed(seed("sensitive suggested text"))
        c.send("sensitive suggested text")

        XCTAssertEqual(c.suggestionRatingSeed?.text, "",
                       "the observed post-send state must retain correlation only")
        c.rateLastSuggestion("useful")
        c.rateLastSuggestion("distracting")

        let rows = suggestionRows()
        XCTAssertEqual(rows.map { $0["stage"] as? String ?? "" }, ["sent", "rated"])
        XCTAssertEqual(rows.last?["rating"] as? String, "useful")
        XCTAssertNil(c.suggestionRatingSeed)
        let raw = (try? String(contentsOf: journal, encoding: .utf8)) ?? ""
        XCTAssertFalse(raw.contains("sensitive suggested text"))
    }

    func testDismissingSuggestionRatingWritesNoRating() {
        let c = heldChat()
        c.bindSuggestionSeed(seed("dismiss me"))
        c.send("dismiss me")
        c.dismissSuggestionRating()

        XCTAssertEqual(stages(), ["sent"])
        XCTAssertNil(c.suggestionRatingSeed)
    }

    func testLaterManualSendRetiresAnUnansweredRating() {
        let c = heldChat()
        c.bindSuggestionSeed(seed("first"))
        c.send("first")
        XCTAssertNotNil(c.suggestionRatingSeed)

        c.send("a later hand-written message")

        XCTAssertNil(c.suggestionRatingSeed)
        XCTAssertEqual(stages(), ["sent"])
    }

    func testPickingAgainBeforeSendingAbandonsTheFirstSuggestion() {
        let c = heldChat()
        c.bindSuggestionSeed(seed("first", id: "sug-1", impression: "imp-1"))
        c.bindSuggestionSeed(seed("second", id: "sug-2", impression: "imp-2"))
        c.send("second")
        let r = suggestionRows()
        XCTAssertEqual(r.map { $0["stage"] as? String ?? "" }, ["abandoned", "sent"])
        XCTAssertEqual(r.first?["suggestion_id"] as? String, "sug-1")
        XCTAssertEqual(r.last?["suggestion_id"] as? String, "sug-2")
    }

    func testAnAutoContinueSendDoesNotResolveTheHumansSeed() {
        let c = heldChat()
        c.bindSuggestionSeed(seed("mine"))
        c.send("continue", auto: true)
        XCTAssertEqual(stages(), [], "an auto-continue is not the human sending the suggestion")
        c.send("mine")
        XCTAssertEqual(stages(), ["sent"])
    }

    func testTearingDownTheChatWithAPendingSeedRecordsAbandoned() {
        do {
            let c = heldChat()
            c.bindSuggestionSeed(seed("never sent"))
        }
        XCTAssertEqual(stages(), ["abandoned"])
    }

    func testIncognitoSeedsWriteNothing() {
        let c = heldChat()
        c.bindSuggestionSeed(seed("private", privacy: .incognito))
        c.send("private, edited")
        XCTAssertEqual(stages(), [])
    }

    func testNativeManualClearAbandonsBeforeAnotherPickOrSend() async throws {
        let c = heldChat()
        c.bindSuggestionSeed(seed("clear this suggested draft"))
        var draft = "clear this suggested draft"
        let field = ComposerField(
            text: Binding(get: { draft }, set: { draft = $0 }),
            placeholder: "Fixture", isEnabled: true, onSend: {},
            onManualClear: c.abandonSuggestionOnManualDraftClear)
        let host = NSHostingView(rootView: field)
        host.frame = NSRect(x: 0, y: 0, width: 500, height: 120)
        let window = NSWindow(contentRect: host.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        window.contentView = host
        window.setIsVisible(true)
        defer { window.orderOut(nil); window.contentView = nil }
        func findEditor(_ view: NSView) -> ComposerTextView? {
            if let editor = view as? ComposerTextView { return editor }
            return view.subviews.lazy.compactMap(findEditor).first
        }
        var mounted: ComposerTextView?
        for _ in 0..<30 {
            host.layoutSubtreeIfNeeded()
            mounted = findEditor(host)
            if mounted != nil { break }
            try await Task.sleep(for: .milliseconds(10))
        }
        let editor = try XCTUnwrap(mounted, "production editor must mount")
        XCTAssertEqual(editor.string, draft)
        editor.insertText("", replacementRange: NSRange(location: 0, length: editor.string.utf16.count))
        XCTAssertEqual(editor.string, "", "the native clear treatment must be delivered")
        XCTAssertEqual(stages(), ["abandoned"], "clear must resolve before the debounced binding or another send")
        XCTAssertEqual(suggestionRows().first?["suggestion_id"] as? String, "sug-1")
        XCTAssertEqual(suggestionRows().first?["impression_id"] as? String, "imp-1")
        c.send("later unrelated manual turn")
        XCTAssertEqual(stages(), ["abandoned"], "cleared seed must never attribute a later send")
        let raw = (try? String(contentsOf: journal, encoding: .utf8)) ?? ""
        XCTAssertFalse(raw.contains("clear this suggested draft"))
        XCTAssertFalse(raw.contains("later unrelated manual turn"))
    }

    private func editor(chat: CommandemChat, draft: String) -> (ComposerField.Coordinator, ComposerTextView) {
        let coordinator = ComposerField.Coordinator(text: .constant(draft))
        coordinator.onManualClear = chat.abandonSuggestionOnManualDraftClear
        let view = ComposerTextView()
        view.string = draft
        view.delegate = coordinator
        return (coordinator, view)
    }

    func testNativeNonemptyEditDoesNotAbandonAndRepeatedClearDoesNotDuplicate() {
        let c = heldChat()
        c.bindSuggestionSeed(seed("original"))
        let (coordinator, view) = editor(chat: c, draft: "original")
        view.insertText("edited", replacementRange: NSRange(location: 0, length: view.string.utf16.count))
        XCTAssertEqual(stages(), [])
        view.insertText("", replacementRange: NSRange(location: 0, length: view.string.utf16.count))
        view.insertText("", replacementRange: NSRange(location: 0, length: 0))
        coordinator.flush(view)
        XCTAssertEqual(stages(), ["abandoned"])
        c.send("another manual turn")
        XCTAssertEqual(stages(), ["abandoned"])
    }

    func testManualClearCannotEmitAnotherAbandonmentAtChatTeardown() {
        do {
            let c = heldChat()
            c.bindSuggestionSeed(seed("clear before close"))
            let (coordinator, view) = editor(chat: c, draft: "clear before close")
            view.insertText("", replacementRange: NSRange(location: 0, length: view.string.utf16.count))
            coordinator.flush(view)
            coordinator.onManualClear = nil
        }
        XCTAssertEqual(stages(), ["abandoned"])
    }

    func testProgrammaticClearAndFlushPreserveDeferredSendAttribution() {
        let c = heldChat()
        c.bindSuggestionSeed(seed("queued suggestion"))
        c.pendingResend = "queued suggestion"
        let (coordinator, view) = editor(chat: c, draft: "queued suggestion")
        view.string = ""
        coordinator.flush(view)
        XCTAssertEqual(stages(), [], "programmatic clear/flush is not an editing event")
        view.insertText("", replacementRange: NSRange(location: 0, length: 0))
        coordinator.flush(view)
        XCTAssertEqual(stages(), [], "a committed queued send must keep its seed")
        c.pendingResend = nil
        c.send("queued suggestion")
        XCTAssertEqual(stages(), ["sent"])
    }

    func testIncoherentNativeScopeCannotAbandonAnotherChatsSeed() {
        let c = heldChat()
        c.bindSuggestionSeed(seed("original scope"))
        let (coordinator, view) = editor(chat: c, draft: "original scope")
        coordinator.mirrorScopeIsCoherent = false
        view.insertText("", replacementRange: NSRange(location: 0, length: view.string.utf16.count))
        coordinator.flush(view)
        XCTAssertEqual(stages(), [])
        c.send("original scope")
        XCTAssertEqual(stages(), ["sent"])
    }

    func testAllThreeExplicitRatingChoicesAreContentFreeAndSingleUse() {
        for rating in ["useful", "distracting", "stale"] {
            let c = heldChat()
            c.bindSuggestionSeed(seed("private suggestion canary", id: "sug-" + rating,
                                      impression: "imp-" + rating))
            c.send("private suggestion canary, edited send canary")
            XCTAssertEqual(c.suggestionRatingSeed?.text, "")
            c.rateLastSuggestion(rating)
            c.rateLastSuggestion(rating)
        }
        let rated = suggestionRows().filter { $0["stage"] as? String == "rated" }
        XCTAssertEqual(rated.compactMap { $0["rating"] as? String }, ["useful", "distracting", "stale"])
        for row in rated {
            let rating = row["rating"] as? String ?? ""
            XCTAssertEqual(row["suggestion_id"] as? String, "sug-" + rating)
            XCTAssertEqual(row["impression_id"] as? String, "imp-" + rating)
            XCTAssertNil(row["text"])
        }
        let raw = (try? String(contentsOf: journal, encoding: .utf8)) ?? ""
        XCTAssertFalse(raw.contains("private suggestion canary"))
        XCTAssertFalse(raw.contains("edited send canary"))
    }

    func testManualAbandonmentAndRatingsRemainEphemeralForBothPrivateModes() {
        for privacy in [PrivacyMode.strict, .incognito] {
            let c = heldChat()
            c.bindSuggestionSeed(seed("private clear", privacy: privacy))
            let (coordinator, view) = editor(chat: c, draft: "private clear")
            view.insertText("", replacementRange: NSRange(location: 0, length: view.string.utf16.count))
            coordinator.flush(view)
            c.bindSuggestionSeed(seed("private rate", privacy: privacy))
            c.send("private rate")
            c.rateLastSuggestion("useful")
        }
        XCTAssertEqual(stages(), [])
    }
}
