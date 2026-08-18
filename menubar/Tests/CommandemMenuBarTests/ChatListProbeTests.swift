import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The REAL renderers, head to head: `ChatTranscriptView` (ships) vs
/// `ChatListView` (the virtualized list built from ChatRowHostProbeTests'
/// 6.6x). The earlier probe measured a faithful REPRODUCTION; this one
/// measures the actual views, which is the only number allowed to justify a
/// default change.
@MainActor
final class ChatListProbeTests: XCTestCase {

    private static func chat(_ n: Int) -> CommandemChat {
        let c = CommandemChat()
        c.messages = (0..<n).map { i in
            let heavy = i % 4 == 0
            var t = "turn \(i): "
            if heavy {
                t += "what changed and why\n\n"
                for b in 0..<6 { t += "- bullet \(b) with a clause that wraps at a normal pane width\n" }
                t += "\n```swift\nlet x = compute(\(i))\n```\n"
            } else {
                t += "a shorter reply of the length most turns actually are."
            }
            return CommandemChat.ChatMessage(role: i % 2 == 0 ? "user" : "assistant", text: t)
        }
        return c
    }

    private func clip(_ root: NSView) -> NSClipView? {
        var f: NSClipView?
        func walk(_ v: NSView) { if let c = v as? NSClipView, f == nil { f = c }; v.subviews.forEach(walk) }
        walk(root); return f
    }

    private func scrollPass<V: View>(_ view: V, steps: Int, delta: CGFloat)
        -> (total: TimeInterval, moved: CGFloat) {
        let hosting = NSHostingView(rootView: view)
        hosting.frame = NSRect(x: 0, y: 0, width: 760, height: 560)
        let win = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                           backing: .buffered, defer: false)
        win.contentView = hosting
        defer { win.contentView = nil }
        hosting.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.2))   // let the list flow
        hosting.layoutSubtreeIfNeeded()
        guard let cv = clip(hosting) else { return (0, 0) }
        var total: TimeInterval = 0, moved: CGFloat = 0, dir: CGFloat = 1
        for _ in 0..<steps {
            let before = cv.bounds.origin.y
            cv.scroll(to: NSPoint(x: 0, y: before + delta * dir))
            (cv.superview as? NSScrollView)?.reflectScrolledClipView(cv)
            let t = Date()
            hosting.layoutSubtreeIfNeeded()
            total += Date().timeIntervalSince(t)
            let d = abs(cv.bounds.origin.y - before)
            moved += d
            if d < delta * 0.25 { dir *= -1 }
        }
        return (total, moved)
    }

    private func us(_ t: TimeInterval) -> Int { Int((t * 1_000_000).rounded()) }

    func testRealTranscriptVersusRealList() throws {
        // OPT-IN (COMMANDEM_PROBES=1), the AppKitTranscriptProbeTests gate and
        // for the same recorded reason: this probe hosts LIVE SwiftUI views,
        // which bumps the global row body-eval counter that
        // ChatMessageRowBodyEvalTests asserts on. Ungated it fails an unrelated
        // guard test, which is a harness limitation, not a render regression --
        // and a guard that cries wolf is worse than no guard.
        // Run it with: COMMANDEM_PROBES=1 swift test --filter ChatListProbe
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the chat list probe")
        let c = Self.chat(40)
        let actions = ChatMessageRowTests.actions(tag: "listprobe")
        let swiftUI = ChatTranscriptView(project: "list-probe", chat: c,
                                         bubbleColorName: "Blue", fontDesignName: "System",
                                         fontSizeName: "100", showAllHistory: true,
                                         expandedTools: [], findScrollTarget: nil,
                                         isResume: false, onShowAllHistory: {}, actions: actions)
        let list = ChatListView(project: "list-probe",
                                messages: c.messages,
                                historyTruncated: false,
                                userIndex: c.userIndexByID,
                                style: ChatListStyle(bubbleColorName: "Blue",
                                                     fontDesignName: "System",
                                                     fontSizeName: "100",
                                                     densityName: "regular",
                                                     busy: false, canRegenerate: false),
                                expandedTools: [], showAllHistory: true,
                                findScrollTarget: nil, onShowAllHistory: {}, actions: actions)

        let steps = 120, delta: CGFloat = 40
        var a: [TimeInterval] = [], b: [TimeInterval] = []
        var aMoved: CGFloat = 0, bMoved: CGFloat = 0
        for _ in 0..<5 {
            let r = scrollPass(swiftUI, steps: steps, delta: delta)
            a.append(r.total); aMoved = r.moved
            let s = scrollPass(list, steps: steps, delta: delta)
            b.append(s.total); bMoved = s.moved
        }
        let valid = aMoved > CGFloat(steps) * delta * 0.5 && bMoved > CGFloat(steps) * delta * 0.5
        print("chatlist-probe: swiftui scrolled=\(Int(aMoved))px list scrolled=\(Int(bMoved))px "
              + "match=\(String(format: "%.2f", bMoved / max(1, aMoved))) -> knob \(valid ? "VALID" : "INVALID")")
        let am = a.sorted()[a.count / 2], bm = b.sorted()[b.count / 2]
        print("chatlist-probe: REAL ChatTranscriptView median=\(us(am))us reps=\(a.sorted().map(us))")
        print("chatlist-probe: REAL ChatListView       median=\(us(bm))us reps=\(b.sorted().map(us))")
        if valid, am > 0 {
            print("chatlist-probe: DELTA list vs transcript = \(Int(((am - bm) / am * 100).rounded()))% "
                  + "(positive = list cheaper), \(String(format: "%.1f", Double(us(am)) / Double(max(1, us(bm)))))x")
        }
        XCTAssertLessThan(a.min()!, 30.0, "transcript scroll pass ran away")
    }

    /// The list must show the same messages the SwiftUI transcript would --
    /// the clamp/budget/banner is POLICY and must not fork between renderers.
    func testItemsMirrorTheTranscriptsDisplayedWindow() {
        let c = Self.chat(200)
        let items = ChatListView.items(messages: c.messages, showAll: false,
                                       historyTruncated: false, newMarker: nil)
        let displayed = ChatTranscriptView.displayedMessages(messages: c.messages, showAll: false)
        let msgIDs = items.compactMap { if case .message(let m) = $0 { return m.id } else { return nil } }
        XCTAssertEqual(msgIDs, displayed.map(\.id), "same window, same order, one source of truth")
        let hidden = ChatTranscriptView.hiddenHistoryCount(messages: c.messages, showAll: false)
        if hidden > 0 {
            XCTAssertTrue(items.contains { if case .earlierBanner = $0 { return true } else { return false } },
                          "the escape to earlier history is not lost in the new renderer")
        }
    }
}
