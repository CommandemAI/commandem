import XCTest
@testable import CommandemMenuBar

// The "New" divider boundary contract + the last-read store round-trip.
final class ChatFollowTests: XCTestCase {
    private func msg(_ t: TimeInterval) -> CommandemChat.ChatMessage {
        CommandemChat.ChatMessage(role: "assistant", text: "m",
                                  timestamp: Date(timeIntervalSince1970: t))
    }

    func testDividerLandsAtTheReadBoundary() {
        let msgs = [msg(100), msg(200), msg(300)]
        let marker = Date(timeIntervalSince1970: 200)
        XCTAssertFalse(ChatTranscriptView.isNewBoundary(msgs, 0, marker: marker))
        XCTAssertFalse(ChatTranscriptView.isNewBoundary(msgs, 1, marker: marker),
                       "message AT the marker is read")
        XCTAssertTrue(ChatTranscriptView.isNewBoundary(msgs, 2, marker: marker))
    }

    func testNoMarkerOrAllReadMeansNoDivider() {
        let msgs = [msg(100), msg(200)]
        for i in msgs.indices {
            XCTAssertFalse(ChatTranscriptView.isNewBoundary(msgs, i, marker: nil))
            XCTAssertFalse(ChatTranscriptView.isNewBoundary(msgs, i,
                marker: Date(timeIntervalSince1970: 999)))
        }
    }

    func testEverythingNewShowsNoTopDivider() {
        // A divider above row 0 marks nothing findable -- suppressed.
        let msgs = [msg(100), msg(200)]
        XCTAssertFalse(ChatTranscriptView.isNewBoundary(msgs, 0,
            marker: Date(timeIntervalSince1970: 50)))
    }

    func testLastReadRoundTrip() {
        // ISOLATION: ChatLastRead has no injectable `defaults` parameter, and
        // the prior fixed project name ("...hermetic") was a real cross-process
        // collision risk under parallel/concurrent `swift test` runs -- a UUID
        // suite + a UUID-unique project removes both the on-disk and the
        // in-memory (pending/lastWrite) collision surface.
        let suiteName = "commandem-chat-lastread-test-\(UUID().uuidString)"
        let defaults = ScratchDefaults(suiteName: suiteName)!
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = nil
            defaults.removePersistentDomain(forName: suiteName)
        }
        let proj = "commandem-test-lastread-\(UUID().uuidString)"
        XCTAssertNil(ChatLastRead.get(proj))
        let d = Date(timeIntervalSince1970: 1_753_500_000)
        ChatLastRead.set(proj, d)
        XCTAssertEqual(ChatLastRead.get(proj)?.timeIntervalSince1970, d.timeIntervalSince1970)
    }
}

// LiveTextCap: the streaming/thinking LAYOUT budget (the 2026-07-26T23:20
// freeze class). Wrong slicing here re-opens a wedge-the-app hole.
extension ChatFollowTests {
    func testLiveTextCapUnderCapUntouched() {
        let (shown, hidden) = LiveTextCap.tail("hello", cap: 10)
        XCTAssertEqual(String(shown), "hello")
        XCTAssertEqual(hidden, 0)
    }

    func testLiveTextCapSlicesTailOnLineBoundary() {
        let s = String(repeating: "x", count: 50) + "\nline2\nline3"
        let (shown, hidden) = LiveTextCap.tail(s, cap: 12)
        XCTAssertEqual(String(shown), "line2\nline3",
                       "slice starts on a whole line (partial head line dropped)")
        XCTAssertEqual(hidden, s.count - shown.count)
    }

    func testLiveTextCapNoNewlineFallsBackToRawTail() {
        let s = String(repeating: "a", count: 100)
        let (shown, hidden) = LiveTextCap.tail(s, cap: 10)
        XCTAssertEqual(shown.count, 10)
        XCTAssertEqual(hidden, 90)
    }
}

// Tab-layout ordering contract (TabLayoutPrefs.ordered is pure).
extension ChatFollowTests {
    func testTabGroupOrdering() {
        let g = ["Chat", "Code", "Activity", "Roadmap"]
        XCTAssertEqual(TabLayoutPrefs.ordered(g, titles: { $0 }, orderRaw: ""), g,
                       "no pref = default order")
        XCTAssertEqual(TabLayoutPrefs.ordered(g, titles: { $0 }, orderRaw: "Roadmap\nChat"),
                       ["Roadmap", "Chat", "Code", "Activity"],
                       "named titles lead; unnamed keep relative default order")
        XCTAssertEqual(TabLayoutPrefs.ordered(g, titles: { $0 }, orderRaw: "Ghost\nCode"),
                       ["Code", "Chat", "Activity", "Roadmap"],
                       "unknown titles in the pref are ignored")
    }
}

// Single-divider contract: non-monotonic timestamps (tool rows, replay
// interleavings) fire the crossing predicate more than once; exactly ONE
// divider (the first crossing) may render.
extension ChatFollowTests {
    func testSingleDividerUnderNonMonotonicTimestamps() {
        let msgs = [msg(100), msg(300), msg(150), msg(400)]
        let marker = Date(timeIntervalSince1970: 200)
        XCTAssertEqual(ChatTranscriptView.firstNewBoundary(msgs, marker: marker), 1)
        XCTAssertNil(ChatTranscriptView.firstNewBoundary(msgs, marker: nil))
    }
}

// DisplaySlice: the shared layout-budget slicer behind the 20-site
// unbounded-render worklist. Head keeps whole leading lines; tail keeps
// whole trailing lines; under-cap passes through untouched.
extension ChatFollowTests {
    func testDisplaySliceHeadAndTail() {
        let s = "line1\nline2\nline3"
        XCTAssertEqual(String(DisplaySlice.head(s, cap: 100).shown), s)
        let h = DisplaySlice.head(s, cap: 8)
        XCTAssertEqual(String(h.shown), "line1", "head snaps back to a whole line")
        XCTAssertEqual(h.hidden, s.count - 5)
        let t = DisplaySlice.tail(s, cap: 8)
        XCTAssertEqual(String(t.shown), "line3", "tail snaps forward to a whole line")
    }
}

// Quick-open ranking: transparent + predictable (basename hits and
// contiguous runs win), and a non-subsequence never matches.
extension ChatFollowTests {
    func testQuickOpenScoring() {
        XCTAssertNil(QuickOpenSheet.score(path: "internal/rules/rules.go", query: "zzz"))
        let base = QuickOpenSheet.score(path: "internal/rules/rules.go", query: "rules")
        let deep = QuickOpenSheet.score(path: "rules/internal/x.go", query: "rules")
        XCTAssertNotNil(base)
        XCTAssertNotNil(deep)
        XCTAssertGreaterThan(base!, deep!, "basename hits must outrank directory hits")
        // Subsequence, not substring: "rgo" matches "rules.go".
        XCTAssertNotNil(QuickOpenSheet.score(path: "internal/rules.go", query: "rgo"))
    }
}

// OpenBuffers MRU contract: newest first, no duplicates, bounded, and
// dirty state follows a buffer out of the list when it's evicted/closed.
@MainActor
extension ChatFollowTests {
    func testOpenBuffersMRU() {
        let s = OpenBuffers.shared
        for b in s.buffers { s.close(b) }
        s.touch(project: "a", path: "one.go")
        s.touch(project: "a", path: "two.go")
        s.touch(project: "a", path: "one.go")   // re-touch moves to front
        XCTAssertEqual(s.buffers.first?.path, "one.go")
        XCTAssertEqual(s.buffers.count, 2, "re-touch must not duplicate")
        s.setDirty(project: "a", path: "one.go", true)
        XCTAssertTrue(s.isDirty(OpenBuffers.Buffer(project: "a", path: "one.go")))
        // Bounded eviction.
        for i in 0..<OpenBuffers.maxBuffers + 3 { s.touch(project: "a", path: "f\(i).go") }
        XCTAssertEqual(s.buffers.count, OpenBuffers.maxBuffers)
        XCTAssertFalse(s.isDirty(OpenBuffers.Buffer(project: "a", path: "one.go")),
                       "evicted buffer's dirty flag must not linger")
        for b in s.buffers { s.close(b) }
    }
}

// CheckFinding parses the near-universal path:line[:col]: message shape and
// keeps only failures naming the open file.
extension ChatFollowTests {
    func testCheckFindingParse() {
        let out = """
        internal/rules/rules.go:42:5: undefined: foo
        internal/other.go:9:1: unused variable
        rules.go:7: missing return
        not a finding line
        """
        let f = CheckFinding.parse(out, forFile: "internal/rules/rules.go")
        XCTAssertEqual(f.count, 2, "both the full path and the basename form match")
        XCTAssertEqual(f.first?.line, 42)
        XCTAssertTrue(f.first?.message.contains("undefined") ?? false,
                      "column must not leak into the message: \(f.first?.message ?? "")")
        XCTAssertTrue(CheckFinding.parse(out, forFile: "nothing/here.go").isEmpty)
    }
}
