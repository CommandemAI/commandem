import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The live path of the thinking Timeline (batch 22 audit: the default renderer is the settled document
/// plus the newest rows as SwiftUI views, and those rows used to draw thinking their own way).
@MainActor
final class LiveTailTimelineTests: XCTestCase {
    override func tearDown() {
        HarnessLookSwitch.think = .shipped; HarnessLookSwitch.note = .shipped
        super.tearDown()
    }

    private final class Window: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frameRect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: .init(x: -12000, y: -12000), size: frameRect.size)
        }
    }

    private func msg(_ role: String, _ text: String) -> CommandemChat.ChatMessage {
        CommandemChat.ChatMessage(role: role, text: text)
    }

    private func transcript() -> [CommandemChat.ChatMessage] {
        // 0 user, 1 assistant, 2-4 thinking, 5 tool, 6 assistant, 7 user, 8-9 thinking
        var tool = msg("tool", ""); tool.toolName = "Bash"; tool.toolInput = "ls"; tool.toolResult = "ok"
        return [msg("user", "q"), msg("assistant", "a"), msg("thinking", "one"), msg("thinking", "two"),
                msg("thinking", "three"), tool, msg("assistant", "b"), msg("user", "q2"),
                msg("thinking", "four"), msg("thinking", "five")]
    }

    // MARK: which view draws a thinking row

    func testAThinkingRunInTheTailDrawsOnceAtItsHead() {
        let rows = transcript()
        let at = { (i: Int, trailing: Bool) in
            ChatTranscriptView.tailThinking(rows, at: i, split: 0, boundary: nil, streamOwnsTrailing: trailing)
        }
        XCTAssertEqual(at(0, true), .none)
        XCTAssertEqual(at(2, true), .head(Array(rows[2...4])), "the head draws the whole run")
        XCTAssertEqual(at(3, true), .member)
        XCTAssertEqual(at(4, true), .member)
        XCTAssertEqual(at(5, true), .none, "a tool row keeps its own row")
        XCTAssertEqual(at(8, true), .member, "the run that ends the transcript belongs to the streaming leaf")
        XCTAssertEqual(at(9, true), .member)
        XCTAssertEqual(at(8, false), .head(Array(rows[8...9])), "with no streaming leaf the tail draws it")
        XCTAssertEqual(ChatTranscriptView.trailingThinkingCount(rows, split: 0, boundary: nil), 2)
        XCTAssertEqual(ChatTranscriptView.trailingThinkingCount(Array(rows[..<8]), split: 0, boundary: nil), 0)
        XCTAssertEqual(ChatTranscriptView.trailingThinkingCount(rows, split: rows.count, boundary: nil), 0,
                       "a window that is all settled document leaves nothing for the leaf")
    }

    func testARunNeverCrossesTheNewDivider() {
        let rows = transcript()
        XCTAssertEqual(ChatTranscriptView.tailThinking(rows, at: 2, split: 0, boundary: 3, streamOwnsTrailing: true),
                       .head([rows[2]]))
        XCTAssertEqual(ChatTranscriptView.tailThinking(rows, at: 3, split: 0, boundary: 3, streamOwnsTrailing: true),
                       .head(Array(rows[3...4])))
        XCTAssertEqual(ChatTranscriptView.trailingThinkingCount(rows, split: 0, boundary: 9), 1)
    }

    /// Seen red by construction: under the legacy look every thinking row is an ordinary row again.
    func testTheLegacyLookKeepsOneRowPerThinkingMessage() {
        HarnessLookSwitch.think = .today
        let rows = transcript()
        for i in rows.indices {
            XCTAssertEqual(ChatTranscriptView.tailThinking(rows, at: i, split: 0, boundary: nil, streamOwnsTrailing: true), .none)
        }
        XCTAssertEqual(ChatTranscriptView.trailingThinkingCount(rows, split: 0, boundary: nil), 0)
    }

    func testTheSeamNeverCutsAThinkingRun() {
        let prior = ChatTranscriptView.liveTailCount
        defer { ChatTranscriptView.liveTailCount = prior }
        ChatTranscriptView.liveTailCount = 6
        var rows = (0..<10).map { msg($0.isMultiple(of: 2) ? "user" : "assistant", "row \($0)") }
        rows += (0..<9).map { msg("thinking", "thought \($0)") }
        XCTAssertEqual(ChatTranscriptView.settledSplit(rows), 10, "the whole run moves into the tail")
        rows.append(msg("assistant", "done"))
        XCTAssertEqual(ChatTranscriptView.settledSplit(rows), 10)
        let plain = (0..<20).map { msg($0.isMultiple(of: 2) ? "user" : "assistant", "row \($0)") }
        XCTAssertEqual(ChatTranscriptView.settledSplit(plain), 14, "no thinking at the seam: the split is unchanged")
        HarnessLookSwitch.think = .today
        XCTAssertEqual(ChatTranscriptView.settledSplit(Array(rows.dropLast())), 13, "the legacy look keeps the plain split")
    }

    /// A group of saved activity is one summary line in the document; the seam must not leave part of it
    /// behind as one live row per record.
    func testTheSeamNeverCutsAGroupOfSavedActivity() {
        let prior = ChatTranscriptView.liveTailCount
        defer { ChatTranscriptView.liveTailCount = prior }
        ChatTranscriptView.liveTailCount = 6
        var rows = (0..<10).map { msg($0.isMultiple(of: 2) ? "user" : "assistant", "row \($0)") }
        rows += (0..<12).map { savedRecord($0.isMultiple(of: 2) ? "tool_call" : "tool_output", $0, text: "out", input: "cmd \($0)") }
        rows.append(msg("assistant", "done"))
        // 23 rows, plain split 17 (inside the group): the group ends at 22, so the document takes all of it.
        XCTAssertEqual(ChatTranscriptView.settledSplit(rows), 22)
        XCTAssertEqual(ChatTranscriptView.settledSplit(Array(rows.dropLast())), 22, "a group that ends the window is all document")
        HarnessLookSwitch.think = .today
        XCTAssertEqual(ChatTranscriptView.settledSplit(rows), 17, "the legacy look keeps the plain split")
    }

    /// The live tail draws the exchange hairline by the document's rule, in the looks that have one.
    func testTheTailDrawsTheExchangeHairlineByTheDocumentRule() {
        let rows = Snapshot.exchangeFixture()
        func style(_ preset: ChatStylePreset, _ colour: ChatColourLevel) -> TranscriptDoc.Style {
            var s = TranscriptDoc.Style(bodySize: 14, designName: "System")
            s.apply(look: Snapshot.chatLook(for: preset, colour: colour))
            return s
        }
        for preset in [ChatStylePreset.console, .page] {
            let s = style(preset, .balanced)
            let tail = rows.indices.filter { ChatTranscriptView.tailExchangeRule(rows, at: $0, style: s) }
            XCTAssertEqual(tail, [3, 9], "\(preset.name): only the user turns that follow a reply with prose")
            XCTAssertEqual(tail, rows.indices.filter { TranscriptDoc.exchangeRule(rows, at: $0, style: s) })
            XCTAssertEqual(rows.indices.filter { ChatTranscriptView.tailExchangeRule(rows, at: $0, style: style(preset, .calm)) }, [],
                           "\(preset.name): none below Balanced")
        }
        let conversation = style(.conversation, .vivid)
        XCTAssertEqual(rows.indices.filter { ChatTranscriptView.tailExchangeRule(rows, at: $0, style: conversation) }, [],
                       "Conversation draws no exchange hairline at all")
    }

    // MARK: what the streaming leaf draws

    func testTheThoughtInProgressIsTheLatestStepOfTheRun() {
        let settled = [msg("assistant", "a"), msg("thinking", "one"), msg("thinking", "two")]
        let run = StreamingTail.timelineRun(settled: Array(settled.suffix(2)), thinking: "three so far", provider: "claude")
        XCTAssertEqual(run.map(\.text), ["one", "two", "three so far"])
        XCTAssertEqual(run.last?.id, TranscriptDoc.streamingStepID)
        XCTAssertEqual(StreamingTail.timelineRun(settled: settled, thinking: "", provider: "claude").map(\.text), ["one", "two"],
                       "a stale count cannot pull a non-thinking row in")
        XCTAssertTrue(StreamingTail.timelineRun(settled: [], thinking: "", provider: "claude").isEmpty)

        var style = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Codex")
        style.colour = .vivid
        let text = TranscriptFragmentHost.fragment(run, style: style, expanded: [], expandedRuns: []).string
        XCTAssertTrue(text.contains("Thinking \u{00B7} 3 steps"), text)
        XCTAssertTrue(text.contains("\u{25CF}\tthree so far"), "the thought in progress carries the latest-step dot: \(text)")
        let settledText = TranscriptDoc.buildWithRanges(run, style: style, newMarker: nil).text.string
        XCTAssertEqual(text, settledText, "the live block and the settled block are one builder")
    }

    func testAStreamingThoughtShowsItsNewestLines() {
        let thought = (0..<40).map { "line \($0) of the thought" }.joined(separator: "\n")
        let run = StreamingTail.timelineRun(settled: [], thinking: thought, provider: "claude")
        var style = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Codex")
        style.colour = .vivid
        let text = TranscriptFragmentHost.fragment(run, style: style, expanded: [], expandedRuns: []).string
        XCTAssertTrue(text.contains("line 39 of the thought"), "the leading edge is what the owner watches: \(text)")
        XCTAssertFalse(text.contains("line 0 of the thought"))
        XCTAssertFalse(text.contains("Show full step"), "the step in progress has no stored text to open")
        XCTAssertLessThan(text.count, 700)
    }

    func testTheFragmentKeyFollowsTextNotLength() {
        var style = TranscriptDoc.Style(bodySize: 14, designName: "System")
        style.colour = .vivid
        let a = StreamingTail.timelineRun(settled: [], thinking: "aaaa", provider: "claude")
        let b = StreamingTail.timelineRun(settled: [], thinking: "bbbb", provider: "claude")
        XCTAssertNotEqual(TranscriptFragmentHost.key(a, style: style, expanded: [], expandedRuns: []),
                          TranscriptFragmentHost.key(b, style: style, expanded: [], expandedRuns: []),
                          "same length, different text: the block must repaint")
        XCTAssertEqual(TranscriptFragmentHost.key(a, style: style, expanded: [], expandedRuns: []),
                       TranscriptFragmentHost.key(a, style: style, expanded: [], expandedRuns: []))
    }

    // MARK: mounted

    private func textViews(_ root: NSView) -> [NSTextView] {
        ([root] + root.subviews.flatMap { textViews($0) as [NSView] }).compactMap { $0 as? NSTextView }
    }

    private func mount<V: View>(_ view: V, defaults: UserDefaults) -> (NSHostingView<AnyView>, Window) {
        let host = NSHostingView(rootView: AnyView(view.defaultAppStorage(defaults).frame(width: 700)))
        host.frame = NSRect(x: 0, y: 0, width: 700, height: 500)
        let window = Window(contentRect: NSRect(x: -12000, y: -12000, width: 700, height: 500),
                            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        window.setIsVisible(true)
        host.layoutSubtreeIfNeeded()
        return (host, window)
    }

    /// The real leaf, mounted: one text view holds the settled run and the thought in progress, and its
    /// links reach the transcript's state.
    func testTheMountedStreamingLeafDrawsOneTimelineAndRoutesItsLinks() async throws {
        let suite = "commandem.live-tail-timeline." + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        _ = NSApplication.shared
        let chat = CommandemChat()
        chat.messages = [msg("user", "q")] + (0..<5).map { msg("thinking", "settled thought \($0)") }
        chat.thinking = "thought in progress"
        var toggled: [UUID] = []
        var timeline = StreamingTail.Timeline()
        timeline.trailing = 5
        timeline.onToggleRun = { id, _ in toggled.append(id) }
        let (host, window) = mount(StreamingTail(chat: chat, fontDesignName: "System", fontSizeName: "100", timeline: timeline),
                                   defaults: defaults)
        defer { host.rootView = AnyView(EmptyView()); window.orderOut(nil); window.contentView = nil; window.close() }
        let end = Date().addingTimeInterval(5)
        var views: [NSTextView] = []
        repeat {
            views = textViews(host).filter { $0.string.contains("Thinking") }
            if !views.isEmpty { break }
            try await Task.sleep(nanoseconds: 10_000_000)
        } while Date() < end
        XCTAssertEqual(views.count, 1, "ONE document-built block, not a row per thought")
        let text = try XCTUnwrap(views.first)
        XCTAssertTrue(text.string.contains("Thinking \u{00B7} 6 steps"), text.string)
        XCTAssertTrue(text.string.contains("thought in progress"))
        XCTAssertTrue(text.string.contains("3 more"), "older steps fold into N more: \(text.string)")
        XCTAssertFalse(text.string.contains("settled thought 0"))
        let storage = try XCTUnwrap(text.textStorage)
        let at = (storage.string as NSString).range(of: "3 more").location
        let url = try XCTUnwrap(storage.attribute(.link, at: at, effectiveRange: nil) as? URL)
        XCTAssertTrue(text.delegate?.textView?(text, clickedOnLink: url, at: at) == true)
        XCTAssertEqual(toggled, [chat.messages[1].id], "N more opens the run through the transcript's own state")
    }

    // MARK: collapse anchor (default renderer)

    @MainActor private final class RunDriver: ObservableObject {
        @Published var expandedRuns: Set<UUID> = []
    }

    private struct RunRoot: View {
        @ObservedObject var driver: RunDriver
        let messages: [CommandemChat.ChatMessage]
        var body: some View {
            ScrollView {
                TranscriptDocView(messages: messages, fontSizeName: "100", fontDesignName: "System", newMarker: nil,
                    expandedRuns: driver.expandedRuns,
                    onToggleRun: { id in
                        driver.expandedRuns = TranscriptDoc.togglingRunExpansion(id, messages: messages, newMarker: nil,
                                                                                 expandedRuns: driver.expandedRuns)
                    })
                    .frame(maxWidth: .infinity)
            }
        }
    }

    private func savedRecord(_ kind: String, _ n: Int, text: String = "", input: String = "") -> CommandemChat.ChatMessage {
        var m = CommandemChat.ChatMessage(role: "history_activity", text: text)
        m.historical = true; m.historyPartial = true; m.historyActivityKind = kind
        m.toolName = kind == "tool_call" ? "exec" : ""; m.toolInput = input
        m.sourceID = "anchor-source-\(n)"; m.recordRevision = "r1"
        return m
    }

    /// Where the run's header link sits: `y` in the viewport (from the clip view's origin edge), `docY` in
    /// the scrolled document.
    private func header(_ text: NSTextView, head: UUID) -> (y: CGFloat, docY: CGFloat, link: URL, at: Int, visible: Bool)? {
        guard let storage = text.textStorage, let lm = text.layoutManager, let tc = text.textContainer,
              let scroll = text.enclosingScrollView else { return nil }
        var found: (URL, NSRange)?
        storage.enumerateAttribute(.link, in: NSRange(location: 0, length: storage.length)) { value, range, stop in
            if let url = value as? URL, let hit = TranscriptDoc.parseLink(url), hit.action == "toolrun", hit.id == head {
                found = (url, range); stop.pointee = true
            }
        }
        guard let (url, range) = found else { return nil }
        lm.ensureLayout(for: tc)
        let rect = lm.boundingRect(forGlyphRange: lm.glyphRange(forCharacterRange: range, actualCharacterRange: nil), in: tc)
        let clip = scroll.contentView
        let inClip = text.convert(rect, to: clip)
        return (inClip.minY - clip.bounds.minY, inClip.minY, url, range.location, clip.bounds.intersects(inClip))
    }

    /// Collapsing an expanded saved run must not move the line the reader just clicked: the header stays
    /// where it was in the viewport, in the default renderer (the document inside the transcript's scroller).
    func testCollapsingASavedRunLeavesItsHeaderWhereTheReaderClicked() async throws {
        let suite = "commandem.collapse-anchor." + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let previous = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer { TestPrefsOverride.active = previous; defaults.removePersistentDomain(forName: suite) }
        _ = NSApplication.shared
        func filler(_ range: Range<Int>) -> [CommandemChat.ChatMessage] {
            range.map { i in
                var m = msg(i.isMultiple(of: 2) ? "user" : "assistant", "Filler row \(i). " + String(repeating: "A paragraph of restored text. ", count: 8))
                m.historical = true
                return m
            }
        }
        var run: [CommandemChat.ChatMessage] = []
        for k in 0..<12 {
            run.append(savedRecord("tool_call", 2 * k, input: "go test ./pkg\(k)/..."))
            run.append(savedRecord("tool_output", 2 * k + 1, text: "{\"exit_code\":0,\"output\":\"ok  commandem/pkg\(k) 0.4s\"}"))
        }
        let messages = filler(0..<10) + run + filler(10..<20)
        let head = run[0].id
        let driver = RunDriver()
        driver.expandedRuns = [head]
        let (host, window) = mount(RunRoot(driver: driver, messages: messages), defaults: defaults)
        defer { host.rootView = AnyView(EmptyView()); window.orderOut(nil); window.contentView = nil; window.close() }
        func settled(_ test: () -> Bool) async throws -> Bool {
            let end = Date().addingTimeInterval(5)
            repeat { host.layoutSubtreeIfNeeded(); if test() { return true }; try await Task.sleep(nanoseconds: 10_000_000) } while Date() < end
            return test()
        }
        var text: NSTextView?
        let mounted = try await settled {
            text = self.textViews(host).first { $0.delegate is TranscriptDocView.Coordinator && $0.string.contains("Saved steps") }
            return text != nil
        }
        XCTAssertTrue(mounted, "INSTRUMENT_INVALID: the expanded document must mount")
        let view = try XCTUnwrap(text)
        let scroll = try XCTUnwrap(view.enclosingScrollView, "INSTRUMENT_INVALID: the document must sit in the scroller")
        let owner = try XCTUnwrap(view.delegate as? TranscriptDocView.Coordinator)
        // Scroll until the run header sits a little below the top of the viewport.
        let first = try XCTUnwrap(header(view, head: head))
        let origin = scroll.contentView.bounds.origin
        let clip = scroll.contentView
        let target = clip.isFlipped ? first.docY - 90 : first.docY + 90 - clip.bounds.height
        clip.scroll(to: NSPoint(x: origin.x, y: target))
        scroll.reflectScrolledClipView(scroll.contentView)
        host.layoutSubtreeIfNeeded()
        let before = try XCTUnwrap(header(view, head: head))
        XCTAssertNotEqual(scroll.contentView.bounds.origin.y, origin.y, "INSTRUMENT_INVALID: the reader must be scrolled away from where it mounted")
        XCTAssertTrue(before.visible, "INSTRUMENT_INVALID: the header must be on screen when it is clicked (y=\(before.y))")
        let tall = view.frame.height
        XCTAssertTrue(owner.textView(view, clickedOnLink: before.link, at: before.at))
        let collapsed = try await settled { !view.string.contains("Saved steps") && view.frame.height < tall - 40 }
        XCTAssertTrue(collapsed, "INSTRUMENT_INVALID: the run must fold and the document must get shorter")
        let after = try XCTUnwrap(header(view, head: head))
        XCTAssertEqual(after.y, before.y, accuracy: 1.5, "the clicked header moved by \(after.y - before.y) points")
    }
}
