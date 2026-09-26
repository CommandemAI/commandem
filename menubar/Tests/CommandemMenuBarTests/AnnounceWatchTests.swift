import Foundation
import XCTest
@testable import CommandemMenuBar

// Probe tests for AnnounceWatch: the app-side delivery of operator notes staged
// by `commandem announce`. The proxy is never spawned (zero quota) -- the pure
// routing (plan), the "[operator]" marker, the staged-record decode, and the
// non-live pendingDraft branch are all exercised without a claude turn.
@MainActor
final class AnnounceWatchTests: XCTestCase {

    private func rec(project: String = "repoA", message: String = "hold the pushes",
                     draft: Bool? = nil, createdAt: String? = nil) -> AnnounceRecord {
        AnnounceRecord(id: "1-abc", project: project, message: message,
                       draft: draft, created_at: createdAt)
    }

    // The marker is applied by the delivering app so a live send and a
    // pendingDraft tee are marked identically; the record carries the RAW text.
    func testOperatorMarker() {
        XCTAssertEqual(AnnounceWatch.marked("hold"), "[operator] hold")
    }

    // plan routes each combination correctly (pure, no side effects).
    func testPlanBranches() {
        // A live session gets the note as the next turn.
        XCTAssertEqual(AnnounceWatch.plan(rec(), live: true), .delivered)
        // Non-live + --draft tees a draft; non-live without --draft is skipped.
        XCTAssertEqual(AnnounceWatch.plan(rec(draft: true), live: false), .drafted)
        XCTAssertEqual(AnnounceWatch.plan(rec(draft: false), live: false), .skipped)
        XCTAssertEqual(AnnounceWatch.plan(rec(draft: nil), live: false), .skipped)
    }

    // A note staged long ago (app was down) is dropped rather than fired as a
    // surprise turn -- but only when the timestamp actually parses.
    func testPlanExpiry() {
        let old = ISO8601DateFormatter().string(from: Date(timeIntervalSince1970: 1000))
        XCTAssertEqual(AnnounceWatch.plan(rec(createdAt: old), live: true), .expired)
        // A missing/unparseable timestamp must NOT expire (deliver, don't drop).
        XCTAssertEqual(AnnounceWatch.plan(rec(createdAt: nil), live: true), .delivered)
        XCTAssertEqual(AnnounceWatch.plan(rec(createdAt: "not-a-date"), live: true), .delivered)
    }

    // The Swift decoder matches internal/announce.Record's JSON (additive
    // tolerant; the RAW message, no baked-in marker).
    func testDecodeStagedRecord() throws {
        let json = """
        {
          "id": "1789083231-878866537327",
          "project": "repoA",
          "message": "pausing pushes, hold",
          "draft": true,
          "created_at": "2026-09-10T23:33:51.793979Z",
          "author_pid": 71339
        }
        """.data(using: .utf8)!
        let r = try JSONDecoder().decode(AnnounceRecord.self, from: json)
        XCTAssertEqual(r.project, "repoA")
        XCTAssertEqual(r.message, "pausing pushes, hold")
        XCTAssertFalse(r.message.hasPrefix("[operator]"), "record must carry the RAW message")
        XCTAssertEqual(r.draft, true)
        XCTAssertNotNil(r.createdDate, "RFC3339 with fractional seconds must parse")
    }

    // deliver on a NON-LIVE project (no process spawned) stages the note as a
    // labeled card (pendingAnnounceNote), NOT a silent dump into the
    // free-text composer -- 2026-09-26: a --draft note previously landed in
    // pendingDraft, indistinguishable from something the owner typed. The
    // full composed() text (marker + reply hint) rides as sendText so Send
    // still delivers it verbatim; the card's own preview uses the RAW
    // message instead.
    func testDeliverNonLiveStagesAPendingAnnounceNoteNotADraft() {
        let project = "announce-probe-\(UUID().uuidString.prefix(8))"
        let outcome = AnnounceWatch.deliver(
            AnnounceRecord(id: "x", project: project, message: "review the diff",
                           draft: true, created_at: nil))
        XCTAssertEqual(outcome, .drafted)
        let chat = ChatRegistry.shared.existingChat(for: project)
        XCTAssertNil(chat?.pendingDraft, "must not silently fill the free-text composer")
        let note = chat?.pendingAnnounceNote
        XCTAssertEqual(note?.message, "review the diff", "the card previews the RAW message")
        XCTAssertEqual(note?.sendText, "[operator] review the diff", "Send still delivers the composed text")
        XCTAssertEqual(note?.from, "")
    }

    // The addressed case: from/options ride onto the card so it can name the
    // sender and show suggested replies, matching composed()'s own content.
    func testDeliverNonLiveAddressedNoteCarriesFromAndOptions() {
        let project = "announce-addr-\(UUID().uuidString.prefix(8))"
        let outcome = AnnounceWatch.deliver(
            AnnounceRecord(id: "z", project: project, message: "which mission?",
                           draft: true, created_at: nil, to: "codex", from: "claude",
                           options: ["558", "none"]))
        XCTAssertEqual(outcome, .drafted)
        let note = ChatRegistry.shared.existingChat(for: project, agent: "codex")?.pendingAnnounceNote
        XCTAssertEqual(note?.from, "claude")
        XCTAssertEqual(note?.options ?? [], ["558", "none"])
        XCTAssertTrue(note?.sendText.contains("Suggested replies: 558 | none") ?? false)
    }

    // A non-live project without --draft is dropped (no chat created, no card).
    func testDeliverNonLiveNoDraftSkips() {
        let project = "announce-skip-\(UUID().uuidString.prefix(8))"
        let outcome = AnnounceWatch.deliver(
            AnnounceRecord(id: "y", project: project, message: "fyi",
                           draft: false, created_at: nil))
        XCTAssertEqual(outcome, .skipped)
        XCTAssertNil(ChatRegistry.shared.existingChat(for: project)?.pendingDraft)
        XCTAssertNil(ChatRegistry.shared.existingChat(for: project)?.pendingAnnounceNote)
    }

    // 2026-09-25: a Claude chat and a Codex chat were both live on the same
    // project; the announce reached only the pane's preferred-agent lane.
    // Every lane of THIS project (both panes, every agent) must be selected,
    // and a sibling project sharing the name prefix must not.
    func testRunningChatKeysCoverEveryLaneOfTheProjectOnly() {
        let keys = [
            ChatRegistry.chatStorageKey(for: "Commandem", agent: "claude"),
            ChatRegistry.chatStorageKey(for: "Commandem", agent: "codex"),
            ChatRegistry.chatStorageKey(for: "Commandem", secondary: true, agent: "codex"),
            ChatRegistry.chatStorageKey(for: "Commandem-opus3", agent: "claude"),
        ]
        let got = ChatRegistry.runningChatKeys(for: "Commandem", in: keys)
        XCTAssertEqual(got.count, 3)
        XCTAssertFalse(got.contains { $0.hasPrefix("Commandem-opus3") })
    }

    // Agent-to-agent addressing (2026-09-25).
    func testAcceptsFiltersByRecipientAndSkipsTheSender() {
        XCTAssertTrue(AnnounceWatch.accepts(agent: "codex", to: "codex", from: "claude"))
        XCTAssertFalse(AnnounceWatch.accepts(agent: "claude", to: "codex", from: "claude"))
        XCTAssertFalse(AnnounceWatch.accepts(agent: "gemini", to: "codex", from: nil))
        XCTAssertFalse(AnnounceWatch.accepts(agent: "claude", to: nil, from: "Claude"),
                       "the sender's own lane never receives its note")
        XCTAssertTrue(AnnounceWatch.accepts(agent: "claude", to: nil, from: nil),
                      "an unaddressed human announce still reaches every lane")
    }

    func testComposedNoteNamesSenderOptionsAndReplyCommand() {
        let rec = AnnounceRecord(id: "a", project: "Commandem", message: "which mission?",
                                 draft: nil, created_at: nil, to: "codex", from: "claude",
                                 options: ["558", "none"])
        let text = AnnounceWatch.composed(rec)
        XCTAssertTrue(text.hasPrefix("[operator from claude] which mission?"), text)
        XCTAssertTrue(text.contains("Suggested replies: 558 | none"), text)
        XCTAssertTrue(text.contains("commandem announce Commandem --to claude --yes"), text)
    }

    func testUnaddressedNoteKeepsTheClassicMarker() {
        let rec = AnnounceRecord(id: "b", project: "P", message: "hold pushes",
                                 draft: nil, created_at: nil)
        XCTAssertEqual(AnnounceWatch.composed(rec), "[operator] hold pushes")
    }

    func testRecordDecodesAddressingFieldsAndOlderRecords() throws {
        let new = try JSONDecoder().decode(AnnounceRecord.self, from: Data(
            #"{"id":"x","project":"P","message":"m","to":"codex","from":"claude","options":["a"]}"#.utf8))
        XCTAssertEqual(new.to, "codex"); XCTAssertEqual(new.options ?? [], ["a"])
        let old = try JSONDecoder().decode(AnnounceRecord.self, from: Data(
            #"{"id":"y","project":"P","message":"m"}"#.utf8))
        XCTAssertNil(old.to); XCTAssertNil(old.from)
    }
}

