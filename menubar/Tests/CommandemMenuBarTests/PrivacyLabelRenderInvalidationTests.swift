import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

private final class PrivacyStorageEditCounter: @unchecked Sendable {
    private let lock = NSLock()
    private var edits = 0
    func increment() { lock.lock(); edits += 1; lock.unlock() }
    var count: Int { lock.lock(); defer { lock.unlock() }; return edits }
}

/// The outer native hosts must install a late privacy label, not only invalidate
/// the builder's inner per-message fragment cache.
@MainActor
final class PrivacyLabelRenderInvalidationTests: XCTestCase {
    private let marker = "Synthetic message for privacy cache admission"
    private var style: TranscriptDoc.Style { .init(bodySize: 13, designName: "System") }
    private func label(_ kinds: [String] = ["email_address"]) -> ChatPrivacyLabel {
        .init(kinds: kinds, insertedContent: false, ruleID: .logOnlyDefault,
              ruleSource: .default, authorship: .ownerComposed)
    }
    private func rows() -> [CommandemChat.ChatMessage] {
        [CommandemChat.ChatMessage(role: "user", text: marker)]
    }

    func testResultAddsOnlyFinalMessageInfoWithoutChangingSettledFragmentKeys() throws {
        let chat = CommandemChat()
        chat.setLastStartArgsForTesting(agent: "codex", account: "work")
        chat.busy = true
        chat.handle(Data(#"{"event":"message","role":"assistant","text":"First answer"}"#.utf8))
        chat.handle(Data(#"{"event":"message","role":"assistant","text":"Final answer"}"#.utf8))
        let current = chat.messages.filter { $0.role == "assistant" }
        XCTAssertEqual(current.count, 2)
        let final = try XCTUnwrap(current.last)
        let before = TranscriptDoc.fragmentKey(final, style: style)
        let docBefore = TranscriptDoc.docKey(chat.messages, style: style, newMarker: nil)
        chat.handle(Data(#"{"event":"result","usage_reported":true,"prompt_tokens":123,"output_tokens":42,"context_window":300}"#.utf8))
        XCTAssertNil(chat.recordedMessageInfo(for: try XCTUnwrap(current.first).id))
        let meta = try XCTUnwrap(chat.recordedMessageInfo(for: final.id), "MESSAGE_INFO_RESULT_IS_BOUND_TO_FINAL_REPLY")
        XCTAssertEqual(meta.agent, "Codex")
        XCTAssertEqual(meta.account, "work")
        XCTAssertEqual(meta.promptTokens, 123)
        XCTAssertEqual(meta.outputTokens, 42)
        XCTAssertEqual(meta.contextPercent, 41)
        XCTAssertEqual(TranscriptDoc.fragmentKey(final, style: style), before)
        XCTAssertEqual(TranscriptDoc.docKey(chat.messages, style: style, newMarker: nil), docBefore)
        chat.handle(Data(#"{"event":"result","usage_reported":true,"prompt_tokens":999}"#.utf8))
        XCTAssertEqual(chat.recordedMessageInfo(for: final.id), meta, "a duplicate result cannot replace the recorded turn")
    }

    func testSettledOwnerKeyTracksTheLateLabelAndKeepsUnchangedInputsStable() {
        let original = rows()
        var changed = original
        changed[0].privacyLabel = label()
        XCTAssertEqual(original[0].recordRevision, changed[0].recordRevision)
        XCTAssertEqual(original[0].text, changed[0].text)
        XCTAssertNotEqual(TranscriptDoc.docKey(original, style: style, newMarker: nil),
                          TranscriptDoc.docKey(changed, style: style, newMarker: nil))
        XCTAssertEqual(TranscriptDoc.docKey(changed, style: style, newMarker: nil),
                       TranscriptDoc.docKey(changed, style: style, newMarker: nil))
        XCTAssertTrue(TranscriptDoc.build(changed, style: style, newMarker: nil).string.contains("Personal data: email"))
    }

    func testTailOwnerKeyTracksTheLateLabelAndKeepsUnchangedInputsStable() {
        let original = rows()
        var changed = original
        changed[0].privacyLabel = label()
        let single = TranscriptFragmentHost.Single()
        XCTAssertNotEqual(TranscriptFragmentHost.key(original, style: style, expanded: [], expandedRuns: [], single: single),
                          TranscriptFragmentHost.key(changed, style: style, expanded: [], expandedRuns: [], single: single))
        XCTAssertEqual(TranscriptFragmentHost.key(changed, style: style, expanded: [], expandedRuns: [], single: single),
                       TranscriptFragmentHost.key(changed, style: style, expanded: [], expandedRuns: [], single: single))
        XCTAssertTrue(TranscriptFragmentHost.fragment(changed, style: style, expanded: [], expandedRuns: [], single: single)
            .string.contains("Personal data: email"))
    }

    @MainActor private final class Rows: ObservableObject {
        @Published var value: [CommandemChat.ChatMessage]
        init(_ value: [CommandemChat.ChatMessage]) { self.value = value }
    }
    private struct NativeRoot: View {
        @ObservedObject var rows: Rows
        let tail: Bool
        var body: some View {
            ScrollView {
                if tail {
                    TranscriptFragmentHost(messages: rows.value, fontSizeName: "100", fontDesignName: "System", single: .init())
                } else {
                    TranscriptDocView(messages: rows.value, fontSizeName: "100", fontDesignName: "System",
                                      newMarker: nil, onToggleFold: nil)
                }
            }
        }
    }
    private func textViews(_ root: NSView) -> [NSTextView] {
        (root as? NSTextView).map { [$0] } ?? root.subviews.flatMap(textViews)
    }
    private func settle(_ host: NSView, until predicate: () -> Bool) async throws {
        let deadline = Date().addingTimeInterval(5)
        repeat {
            host.layoutSubtreeIfNeeded()
            if predicate() { return }
            try await Task.sleep(nanoseconds: 10_000_000)
        } while Date() < deadline
    }
    private func receivesLateLabel(tail: Bool) async throws {
        let suite = "commandem.privacy-label-render." + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let prior = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = prior; defaults.removePersistentDomain(forName: suite) }
        _ = NSApplication.shared
        let chat = CommandemChat()
        chat.messages = rows()
        let source = Rows(chat.messages)
        let host = NSHostingView(rootView: AnyView(NativeRoot(rows: source, tail: tail).defaultAppStorage(defaults)))
        host.frame = NSRect(x: 0, y: 0, width: 700, height: 400)
        let window = NSWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        window.contentView = host
        window.setIsVisible(true)
        defer { host.rootView = AnyView(EmptyView()); window.orderOut(nil); window.contentView = nil; window.close() }
        try await settle(host) { self.textViews(host).contains { $0.string.contains(self.marker) } }
        let original = try XCTUnwrap(textViews(host).first { $0.string.contains(marker) },
                                    "INSTRUMENT_INVALID: initial native transcript text must be delivered")
        XCTAssertFalse(original.string.contains("Personal data:"))
        let id = try XCTUnwrap(chat.messages.first?.id)
        let event = Data(#"{"event":"notice","user_message_id":"\#(id.uuidString)","privacy_label":{"message_id":"\#(id.uuidString)","categories":["email_address"],"rule_id":"log_only_default","rule_source":"default","authorship":"owner_composed"}}"#.utf8)
        let before = chat.messages[0]
        chat.handle(event)
        XCTAssertEqual(chat.messages[0].privacyLabel?.kinds, ["email_address"], "the actual decoder delivered the label")
        XCTAssertEqual(chat.messages[0].id, before.id)
        XCTAssertEqual(chat.messages[0].recordRevision, before.recordRevision)
        XCTAssertEqual(chat.messages[0].text, before.text)
        source.value = chat.messages
        try await settle(host) { original.string.contains("Personal data: email") }
        XCTAssertTrue(textViews(host).contains { $0 === original }, "retain the actual native owner across the label event")
        XCTAssertTrue(original.string.contains("Personal data: email"),
                      "the late label must repaint the already mounted \(tail ? "tail" : "settled") native storage")
        XCTAssertEqual(original.string.components(separatedBy: "Personal data: email").count - 1, 1)
        let storage = try XCTUnwrap(original.textStorage)
        let edits = PrivacyStorageEditCounter()
        let observer = NotificationCenter.default.addObserver(forName: NSTextStorage.didProcessEditingNotification,
                                                               object: storage, queue: nil) { _ in edits.increment() }
        defer { NotificationCenter.default.removeObserver(observer) }
        let installed = NSAttributedString(attributedString: storage)
        chat.handle(event) // the exact same event merges to the same label
        source.value = chat.messages
        let repeatDeadline = Date().addingTimeInterval(0.25)
        repeat {
            host.layoutSubtreeIfNeeded()
            try await Task.sleep(nanoseconds: 10_000_000)
        } while Date() < repeatDeadline
        XCTAssertEqual(edits.count, 0, "an identical label event must not rewrite installed native storage")
        XCTAssertTrue(storage.isEqual(to: installed))
        var next = chat.messages
        next[0].privacyLabel = nil
        source.value = next
        try await settle(host) { !original.string.contains("Personal data:") }
        XCTAssertFalse(original.string.contains("Personal data:"), "removing a label must invalidate the same outer owner")
        XCTAssertTrue(original.string.contains(marker), "the update never loses the message body")
    }
    func testMountedSettledDocumentInstallsAndRemovesLatePrivacyLabel() async throws {
        try await receivesLateLabel(tail: false)
    }
    func testMountedTailInstallsAndRemovesLatePrivacyLabel() async throws {
        try await receivesLateLabel(tail: true)
    }
}
