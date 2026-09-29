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
}
