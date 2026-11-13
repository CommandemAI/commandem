import AppKit
import XCTest
@testable import CommandemMenuBar

/// Group E of the 2026-11-13 re-audit: what Copy takes from a note, and the cohort's new cases.
@MainActor
final class NoteCopyAndCohortTests: XCTestCase {
    private var priorNote = HarnessLookSwitch.note
    private var priorThink = HarnessLookSwitch.think
    private var priorRuns = HarnessLookSwitch.expandAllRuns
    private var priorNotes = HarnessLookSwitch.expandAllNotes
    private var priorDefaults: UserDefaults?
    private var suite = ""
    override func setUp() {
        super.setUp()
        priorNote = HarnessLookSwitch.note; priorThink = HarnessLookSwitch.think
        priorRuns = HarnessLookSwitch.expandAllRuns; priorNotes = HarnessLookSwitch.expandAllNotes
        priorDefaults = TestPrefsOverride.active
        suite = "note-copy-cohort-" + UUID().uuidString
        TestPrefsOverride.active = ScratchDefaults(suiteName: suite)
        XCTAssertNotNil(TestPrefsOverride.active, "Private preferences are required")
        HarnessLookSwitch.note = .shipped; HarnessLookSwitch.think = .shipped
        HarnessLookSwitch.expandAllRuns = false; HarnessLookSwitch.expandAllNotes = false
    }
    override func tearDown() {
        TestPrefsOverride.active?.removePersistentDomain(forName: suite)
        TestPrefsOverride.active = priorDefaults
        HarnessLookSwitch.note = priorNote; HarnessLookSwitch.think = priorThink
        HarnessLookSwitch.expandAllRuns = priorRuns; HarnessLookSwitch.expandAllNotes = priorNotes
        super.tearDown()
    }

    private func note(_ body: String, replies: String = "") -> CommandemChat.ChatMessage {
        var text = ChatAutomaticReason.operatorNote.wirePrefix + "[operator from @coord-lane] " + body
        if !replies.isEmpty { text += "\n\nSuggested replies: " + replies }
        text += "\n\n(To reply to @coord-lane only: commandem announce --to @coord-lane --yes -- Commandem \"<your reply>\"; its current lane address is codex@8a60477f-1111-2222-3333-444455556666)"
        var m = CommandemChat.ChatMessage(role: "user", text: text)
        m.automaticReason = .operatorNote
        return m
    }

    /// Copy on a note takes the readable body, not the wire text with its envelope and reply hint.
    func testCopyOnANoteTakesTheReadableBody() {
        let m = note("The reader is merged.\n\nTwo things are left.")
        XCTAssertNotNil(OperatorNoteCard.card(for: m), "INSTRUMENT: the fixture must be a note card")
        var copied: [String] = []
        let actions = ChatRowActions(copy: { copied.append($0) }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {}, toggleTool: { _ in }, openFile: { _ in })
        ChatMessageMenu.perform(.copy, message: m, contextTurn: nil, actions: actions)
        XCTAssertEqual(copied, ["The reader is merged.\n\nTwo things are left."])
        let hover = AppKitTranscriptView.Coordinator()
        hover.messages = [m]; hover.actions = actions
        XCTAssertTrue(hover.dispatch("copy", id: m.id), "Actual hover Copy receiver handles the note")
        XCTAssertEqual(copied.last, "The reader is merged.\n\nTwo things are left.")
        XCTAssertFalse(copied.joined().contains("[operator from"), "no envelope")
        XCTAssertFalse(copied.joined().contains("commandem announce"), "no reply hint")
        // An ordinary message is copied as it is.
        let plain = CommandemChat.ChatMessage(role: "assistant", text: "An ordinary **reply**.")
        ChatMessageMenu.perform(.copy, message: plain, contextTurn: nil, actions: actions)
        XCTAssertEqual(copied.last, "An ordinary **reply**.")
        XCTAssertEqual(OperatorNoteCard.readableCopy(plain), plain.text)
    }

    /// The cohort names every case the re-audit found missing, once.
    func testTheCohortListsTheCasesTheAuditFoundMissing() {
        let names = ChatLookCohort.names
        XCTAssertEqual(Set(names).count, names.count, "no name twice")
        for slug in ["blocks-off", "blocks-live-off", "notes-off", "notes-calm", "notes-expanded",
                     "timeline-streaming-console", "timeline-streaming-page", "saved-expanded-console",
                     "saved-expanded-page", "tail-vs-document-conversation", "tail-vs-document-console",
                     "tail-vs-document-page", "tail-vs-document-notes-conversation",
                     "tail-vs-document-notes-console", "tail-vs-document-notes-page"] {
            for scheme in ["dark", "light"] {
                XCTAssertTrue(names.contains("39-chatlook-\(slug)-\(scheme).png"), slug + " " + scheme)
            }
        }
    }

    /// The harness switch that opens every note for a render opens a note in the builder and nothing else.
    func testTheExpandAllNotesSwitchOpensNotesOnly() {
        defer { HarnessLookSwitch.expandAllNotes = false }
        var style = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Codex")
        style.apply(look: Snapshot.chatLook(for: .conversation, colour: .vivid)); style.colour = .vivid
        let long = (1...14).map { "Point \($0)." }.joined(separator: "\n")
        let m = note(long)
        let closed = TranscriptDoc.messageFragment(m, style: style, grouped: false, rule: false, answerSteps: nil, policy: nil).string
        XCTAssertTrue(closed.contains("Show full note")); XCTAssertFalse(closed.contains("Point 14."))
        HarnessLookSwitch.expandAllNotes = true
        let open = TranscriptDoc.messageFragment(m, style: style, grouped: false, rule: false, answerSteps: nil, policy: nil).string
        XCTAssertTrue(open.contains("Point 14.")); XCTAssertTrue(open.contains("Show less"))
        let reply = CommandemChat.ChatMessage(role: "assistant", text: String(repeating: "A long reply line.\n", count: 400))
        XCTAssertTrue(TranscriptDoc.messageFragment(reply, style: style, grouped: false, rule: false, answerSteps: nil, policy: nil)
            .string.contains("Show full message"), "an ordinary long message stays folded")
    }
}
