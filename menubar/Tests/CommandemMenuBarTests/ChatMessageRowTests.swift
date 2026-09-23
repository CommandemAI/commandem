import SwiftUI
import XCTest
@testable import CommandemMenuBar

// Tests for the chat transcript's Equatable invalidation boundaries
// (ChatMessageRow / ChatThinkingIndicator / ChatStreamingBubble /
// ChatTranscriptView). The load-bearing property: a row whose VALUE data
// didn't change must compare equal even though its action closures are
// freshly-built on every parent body eval -- that equality is what lets
// SwiftUI skip the row's body when the composer draft (or any other
// pane-level state) changes. Closures are excluded from == by design;
// these tests pin that contract so a future field addition that breaks
// row-skipping (or starts comparing closures) fails loudly.
final class ChatMessageRowTests: XCTestCase {

    // Distinct, tagged closures: proves == ignores closure identity.
    static func actions(tag: String) -> ChatRowActions {
        ChatRowActions(
            copy: { _ in _ = tag },
            reply: { _ in _ = tag },
            editRewind: { _ in _ = tag },
            copyToComposer: { _ in _ = tag },
            resend: { _ in _ = tag },
            retry: { _ = tag },
            toggleTool: { _ in _ = tag },
            openFile: { _ in _ = tag })
    }

    private func row(message: CommandemChat.ChatMessage,
                     bubbleColorName: String = "Blue",
                     fontDesignName: String = "System",
                     fontSizeName: String = "100",
                     densityName: String = "regular",
                     busy: Bool = false,
                     toolExpanded: Bool = false,
                     userIndex: Int? = nil,
                     contextTurn: Int? = nil,
                     actionsTag: String = "a") -> ChatMessageRow {
        ChatMessageRow(message: message,
                       bubbleColorName: bubbleColorName,
                       fontDesignName: fontDesignName,
                       fontSizeName: fontSizeName,
                       densityName: densityName,
                       busy: busy,
                       toolExpanded: toolExpanded,
                       userIndex: userIndex,
                       contextTurn: contextTurn,
                       actions: Self.actions(tag: actionsTag))
    }

    // MARK: - ChatMessageRow ==

    func testEqualWithIdenticalDataButDifferentClosures() {
        let m = CommandemChat.ChatMessage(role: "user", text: "ship it")
        let a = row(message: m, userIndex: 3, actionsTag: "first")
        let b = row(message: m, userIndex: 3, actionsTag: "second")
        XCTAssertEqual(a, b,
                       "identical value data must compare equal even with different closures; otherwise every parent re-render re-runs every row body")
    }

    func testNotEqualWhenContextTurnChanges() {
        let m = CommandemChat.ChatMessage(role: "user", text: "ship it")
        XCTAssertNotEqual(row(message: m, contextTurn: 1), row(message: m, contextTurn: 2))
    }

    func testNotEqualWhenMessageDiffers() {
        let a = row(message: CommandemChat.ChatMessage(role: "user", text: "one"))
        let b = row(message: CommandemChat.ChatMessage(role: "user", text: "two"))
        XCTAssertNotEqual(a, b)
    }

    func testNotEqualWhenMessageMutatesInPlace() {
        // The proxy fills toolResult / clears queued on the SAME message id;
        // the row must see that as a data change.
        var m = CommandemChat.ChatMessage(role: "tool", text: "",
                                        toolID: "t1", toolName: "Bash")
        let before = row(message: m)
        m.toolResult = "ok"
        XCTAssertNotEqual(before, row(message: m),
                          "a tool result landing on the same message must re-render the row")

        var imageResult = m
        let beforeImage = row(message: imageResult)
        imageResult.toolImages = [ChatImageReference(
            id: "img", path: "/tmp/image.png", mediaType: "image/png", sizeBytes: 42)]
        XCTAssertNotEqual(beforeImage, row(message: imageResult),
            "an image reference landing on the same tool row must re-render it")

        var q = CommandemChat.ChatMessage(role: "user", text: "held", queued: true)
        let queued = row(message: q)
        q.queued = false
        XCTAssertNotEqual(queued, row(message: q),
                          "a queued turn being released must re-render the row")
    }

    func testToolResultDisplayTextReplacesOnlyStandaloneImageMarkers() {
        let mixed = "scan ready\n[image]\nliteral [image] mention"
        XCTAssertEqual(ChatMessageRow.toolResultDisplayText(mixed, hasImages: true),
            "scan ready\nliteral [image] mention")
        XCTAssertEqual(ChatMessageRow.toolResultDisplayText(mixed, hasImages: false), mixed,
            "old clients and missing references retain the compatibility marker")
    }

    func testNotEqualWhenPerRowFlagsDiffer() {
        let m = CommandemChat.ChatMessage(role: "assistant", text: "answer")
        let base = row(message: m)
        XCTAssertNotEqual(base, row(message: m, busy: true))
        XCTAssertNotEqual(base, row(message: m, toolExpanded: true))
        XCTAssertNotEqual(base, row(message: m, userIndex: 2))
        // A fourth flag (canRegenerate) was asserted here until 2026-09-06.
        // Regenerate was removed, so ChatMessageRow no longer carries it and
        // the assertion would compare `base` to itself -- a test that passes
        // by construction and checks nothing. Dropped rather than left green.
    }

    func testNotEqualWhenAppearancePrefsDiffer() {
        let m = CommandemChat.ChatMessage(role: "assistant", text: "styled")
        let base = row(message: m)
        XCTAssertNotEqual(base, row(message: m, bubbleColorName: "Green"))
        XCTAssertNotEqual(base, row(message: m, fontDesignName: "Serif"))
        XCTAssertNotEqual(base, row(message: m, fontSizeName: "120"))
    }

    // MARK: - Phase 29/30: steering + sidecar row ==-contract

    // The steering ("delivered mid-turn") flag lives ON the message value so
    // ChatMessageRow's == picks it up (storm-safe: no shared cross-row state).
    // A queued->steering flip on the SAME id must therefore re-render the row.
    func testNotEqualWhenSteeringFlips() {
        var m = CommandemChat.ChatMessage(role: "user", text: "steer me", queued: true)
        let queued = row(message: m)
        m.queued = false
        m.steering = true
        XCTAssertNotEqual(queued, row(message: m),
                          "a queued->steering (delivered mid-turn) flip must re-render the bubble")
    }

    // A sidecar bubble carries its lifecycle (started/answer/error) on the
    // message value; each transition must be seen by ==, or the pending
    // spinner would never resolve to the answer.
    func testNotEqualAcrossSidecarLifecycle() {
        var m = CommandemChat.ChatMessage(role: "sidecar", text: "why did it fail?")
        m.sidecarID = "s1"
        let pending = row(message: m)

        var started = m
        started.sidecarStarted = true
        XCTAssertNotEqual(pending, row(message: started),
                          "sidecar_start (spinner on) must re-render")

        var answered = started
        answered.sidecarAnswer = "TestFoo is flaky."
        XCTAssertNotEqual(row(message: started), row(message: answered),
                          "sidecar_result (answer filled) must re-render")

        var errored = started
        errored.sidecarAnswer = "busy"
        errored.sidecarError = true
        XCTAssertNotEqual(row(message: answered), row(message: errored),
                          "an inline sidecar error must render distinctly from a success")
    }

    // Two sidecar bubbles with identical value data compare equal despite
    // distinct closures -- the same skip contract as every other row.
    func testSidecarRowEqualIgnoresClosures() {
        var m = CommandemChat.ChatMessage(role: "sidecar", text: "q")
        m.sidecarID = "s1"
        m.sidecarStarted = true
        XCTAssertEqual(row(message: m, actionsTag: "first"),
                       row(message: m, actionsTag: "second"),
                       "identical sidecar value data must compare equal despite different closures")
    }

    // MARK: - Streaming / thinking bubbles

    func testStreamingBubbleEquality() {
        XCTAssertEqual(
            ChatStreamingBubble(text: "tok", fontDesignName: "System", fontSizeName: "100"),
            ChatStreamingBubble(text: "tok", fontDesignName: "System", fontSizeName: "100"))
        XCTAssertNotEqual(
            ChatStreamingBubble(text: "tok", fontDesignName: "System", fontSizeName: "100"),
            ChatStreamingBubble(text: "tok2", fontDesignName: "System", fontSizeName: "100"))
        XCTAssertNotEqual(
            ChatStreamingBubble(text: "tok", fontDesignName: "System", fontSizeName: "100"),
            ChatStreamingBubble(text: "tok", fontDesignName: "Serif", fontSizeName: "100"))
    }

    func testThinkingIndicatorEquality() {
        XCTAssertEqual(ChatThinkingIndicator(text: "hmm", provider: "claude"),
                       ChatThinkingIndicator(text: "hmm", provider: "claude"))
        XCTAssertNotEqual(ChatThinkingIndicator(text: "hmm", provider: "claude"),
                          ChatThinkingIndicator(text: "hmm...", provider: "claude"))
        XCTAssertNotEqual(ChatThinkingIndicator(text: "hmm", provider: "claude"),
                          ChatThinkingIndicator(text: "hmm", provider: "codex"))
    }

    // MARK: - ChatTranscriptView ==

    @MainActor
    private func transcript(chat: CommandemChat,
                            project: String = "demo",
                            bubbleColorName: String = "Blue",
                            fontDesignName: String = "System",
                            fontSizeName: String = "100",
                            densityName: String = "regular",
                            showAllHistory: Bool = false,
                            expandedTools: Set<UUID> = [],
                            findScrollTarget: UUID? = nil,
                            isResume: Bool = false,
                            actionsTag: String = "a") -> ChatTranscriptView {
        ChatTranscriptView(project: project,
                           chat: chat,
                           bubbleColorName: bubbleColorName,
                           fontDesignName: fontDesignName,
                           fontSizeName: fontSizeName,
                           densityName: densityName,
                           showAllHistory: showAllHistory,
                           expandedTools: expandedTools,
                           findScrollTarget: findScrollTarget,
                           isResume: isResume,
                           onShowAllHistory: { _ = actionsTag },
                           actions: Self.actions(tag: actionsTag))
    }

    @MainActor
    func testTranscriptEqualIgnoresClosures() {
        let chat = CommandemChat()
        XCTAssertEqual(transcript(chat: chat, actionsTag: "x"),
                       transcript(chat: chat, actionsTag: "y"),
                       "a composer keystroke rebuilds the closures but no value data; the transcript must compare equal so the whole subtree is skipped")
    }

    @MainActor
    func testTranscriptNotEqualOnParentOwnedChanges() {
        let chat = CommandemChat()
        let base = transcript(chat: chat)
        XCTAssertNotEqual(base, transcript(chat: CommandemChat()),
                          "a registry swap to a fresh CommandemChat must re-install the view (fresh subscription + closures)")
        XCTAssertNotEqual(base, transcript(chat: chat, project: "other"))
        XCTAssertNotEqual(base, transcript(chat: chat, showAllHistory: true))
        XCTAssertNotEqual(base, transcript(chat: chat, expandedTools: [UUID()]))
        XCTAssertNotEqual(base, transcript(chat: chat, findScrollTarget: UUID()))
        XCTAssertNotEqual(base, transcript(chat: chat, isResume: true))
        XCTAssertNotEqual(base, transcript(chat: chat, bubbleColorName: "Teal"))
        XCTAssertNotEqual(base, transcript(chat: chat, fontDesignName: "Rounded"))
        XCTAssertNotEqual(base, transcript(chat: chat, fontSizeName: "80"))
        XCTAssertNotEqual(base, transcript(chat: chat, densityName: "large"),
                          "a control-density change must flow through the transcript as a data change (the rows size their action bars from it)")
    }

    func testNotEqualWhenDensityDiffers() {
        // The pref flows in as a VALUE (the Equatable-clean pattern): a
        // density change must re-render settled rows, or the action bars
        // would keep their old hit targets until an unrelated data change.
        let m = CommandemChat.ChatMessage(role: "assistant", text: "hi")
        XCTAssertNotEqual(row(message: m, densityName: "compact"),
                          row(message: m, densityName: "large"))
    }

    // MARK: - Shared history-clamp + user-index helpers

    private func history(_ n: Int) -> [CommandemChat.ChatMessage] {
        (0..<n).map { CommandemChat.ChatMessage(role: "assistant", text: "h\($0)",
                                              historical: true) }
    }

    func testHiddenHistoryCountClampsTotalCount() {
        // A big session (historical prefix + a couple live) clamps to the last
        // maxVisibleCount TOTAL -- live no longer renders uncapped, which was
        // the "long active session still lags" gap.
        var msgs = history(80)
        msgs.append(CommandemChat.ChatMessage(role: "user", text: "live1"))
        msgs.append(CommandemChat.ChatMessage(role: "assistant", text: "live2"))

        XCTAssertEqual(ChatTranscriptView.hiddenHistoryCount(messages: msgs, showAll: false),
                       82 - ChatTranscriptView.maxVisibleCount)
        XCTAssertEqual(ChatTranscriptView.hiddenHistoryCount(messages: msgs, showAll: true), 0)

        let displayed = ChatTranscriptView.displayedMessages(messages: msgs, showAll: false)
        XCTAssertEqual(displayed.count, ChatTranscriptView.maxVisibleCount,
                       "the transcript paints at most maxVisibleCount messages")
        XCTAssertEqual(displayed.last?.text, "live2", "the newest messages are kept")

        // Under the cap: nothing hidden, the original array is returned.
        let few = history(5)
        XCTAssertEqual(ChatTranscriptView.hiddenHistoryCount(messages: few, showAll: false), 0)
        XCTAssertEqual(ChatTranscriptView.displayedMessages(messages: few, showAll: false).count, 5)
    }

    func testChatTranscriptCacheRoundTripAndGuards() {
        let sid = "test-sid-\(UUID().uuidString)" // unique so the process-wide cache can't collide
        XCTAssertNil(ChatTranscriptCache.get(sid))

        let msgs = [CommandemChat.ChatMessage(role: "user", text: "hi"),
                    CommandemChat.ChatMessage(role: "assistant", text: "hello")]
        ChatTranscriptCache.set(sid, msgs)
        XCTAssertEqual(ChatTranscriptCache.get(sid)?.count, 2, "round-trips the transcript")

        // Guards: an empty sid is ignored, and an empty transcript must NOT
        // clobber an existing cached entry (a mid-load wipe can't erase it).
        ChatTranscriptCache.set("", msgs)
        XCTAssertNil(ChatTranscriptCache.get(""))
        ChatTranscriptCache.set(sid, [])
        XCTAssertEqual(ChatTranscriptCache.get(sid)?.count, 2, "empty set must not clear the entry")
    }

    func testCommandemCacheRoundTripFreshnessAndEviction() {
        let c = CommandemCache<Int>(freshWindow: 60, limit: 2)
        XCTAssertNil(c.cached("a"))
        c.set("a", 1)
        let hit = c.cached("a")
        XCTAssertEqual(hit?.value, 1)
        XCTAssertTrue(hit?.fresh ?? false, "a just-set entry is within the fresh window")

        // FIFO eviction at the limit (a evicted when c is inserted).
        c.set("b", 2)
        c.set("c", 3)
        XCTAssertNil(c.cached("a"), "oldest key evicted at the limit")
        XCTAssertEqual(c.cached("b")?.value, 2)
        XCTAssertEqual(c.cached("c")?.value, 3)

        // A 0-second window: the entry still SERVES (stale-while-revalidate) but
        // reports fresh=false so the caller refetches.
        let s = CommandemCache<Int>(freshWindow: 0, limit: 4)
        s.set("x", 9)
        XCTAssertEqual(s.cached("x")?.value, 9, "stale entries still serve")
        XCTAssertFalse(s.cached("x")?.fresh ?? true, "a 0s window is never fresh")
    }

    func testFoldedPreviewClampsHugeContent() {
        let short = "a normal message"
        XCTAssertEqual(ChatMessageRow.foldedPreview(short), short, "short content is never folded")

        let huge = String(repeating: "line of content\n", count: 2000) // well over the threshold
        let preview = ChatMessageRow.foldedPreview(huge)
        XCTAssertLessThan(preview.count, huge.count, "huge content is clipped to a preview")
        XCTAssertLessThanOrEqual(preview.count, ChatMessageRow.contentFoldThreshold,
                                 "the preview is bounded at the fold threshold")
    }

    func testUserIndexByIDMatchesRewindSemantics() {
        let u1 = CommandemChat.ChatMessage(role: "user", text: "first")
        let a1 = CommandemChat.ChatMessage(role: "assistant", text: "re: first")
        let t1 = CommandemChat.ChatMessage(role: "tool", text: "", toolName: "Bash")
        let u2 = CommandemChat.ChatMessage(role: "user", text: "second")
        let idx = ChatTranscriptView.userIndexByID([u1, a1, t1, u2])
        XCTAssertEqual(idx[u1.id], 1)
        XCTAssertEqual(idx[u2.id], 2)
        XCTAssertNil(idx[a1.id], "non-user rows have no rewind anchor")
        XCTAssertNil(idx[t1.id])
    }
}

// Hosts a real SwiftUI hierarchy and counts ChatMessageRow body
// evaluations, proving the .equatable() boundary HOLDS at runtime: an
// unrelated parent state change (the analog of a composer keystroke) must
// not re-run a settled row's body, while a genuine row-input change must.
@MainActor
final class ChatMessageRowBodyEvalTests: XCTestCase {

    final class Driver: ObservableObject {
        @Published var unrelated = 0
        @Published var toolExpanded = false
    }

    struct Host: View {
        @ObservedObject var driver: Driver
        let message: CommandemChat.ChatMessage
        let actions: ChatRowActions
        var body: some View {
            VStack {
                // The keystroke stand-in: text that changes with `unrelated`,
                // forcing this parent body to re-evaluate.
                Text("unrelated \(driver.unrelated)")
                ChatMessageRow(message: message,
                               bubbleColorName: "Blue",
                               fontDesignName: "System",
                               fontSizeName: "100",
                               busy: false,
                               toolExpanded: driver.toolExpanded,
                               userIndex: 1,
                               actions: actions)
                    .equatable()
            }
        }
    }

    private func pump(_ seconds: TimeInterval = 0.05) {
        RunLoop.main.run(until: Date().addingTimeInterval(seconds))
    }

    func testEquatableBoundarySkipsRowBodyAtRuntime() throws {
        // Live SwiftUI body-evaluation counts vary across SDK/runtime builds.
        // Keep the pure Equatable contract tests in the default gate and run
        // this hosted diagnostic alongside the other opt-in layout probes.
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the row body-evaluation probe")
        let msg = CommandemChat.ChatMessage(role: "user", text: "boundary probe")
        var evals = 0
        ChatMessageRow.bodyEvalProbe = { m in
            if m.id == msg.id { evals += 1 }
        }
        defer { ChatMessageRow.bodyEvalProbe = nil }

        let driver = Driver()
        let hosting = NSHostingView(rootView: Host(
            driver: driver, message: msg,
            actions: ChatMessageRowTests.actions(tag: "host")))
        hosting.frame = NSRect(x: 0, y: 0, width: 480, height: 240)
        // Off-screen window, NEVER ordered front (no focus steal -- the
        // same discipline as the snapshot harness).
        let window = NSWindow(contentRect: hosting.frame,
                              styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.contentView = hosting
        hosting.layoutSubtreeIfNeeded()
        pump()

        let initial = evals
        guard initial > 0 else {
            // The Equatable tests above still pin the boundary's contract;
            // this runtime proof needs a host that actually evaluates
            // SwiftUI bodies under xctest.
            throw XCTSkip("NSHostingView did not evaluate SwiftUI bodies in this environment")
        }

        // Unrelated parent change: parent body re-runs, row data unchanged
        // -> the row's == must let SwiftUI skip its body.
        driver.unrelated += 1
        hosting.layoutSubtreeIfNeeded()
        pump()
        XCTAssertEqual(evals, initial,
                       "row body re-ran on an unrelated parent change; the .equatable() boundary is broken")

        // A genuine row-input change must still re-render.
        driver.toolExpanded = true
        hosting.layoutSubtreeIfNeeded()
        pump()
        XCTAssertGreaterThan(evals, initial,
                             "row body must re-evaluate when its own value data changes")
    }
}
