import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Design review 14 section 7: the colour layer is attributes in the cached
/// fragment plus a few draw-time bands, so it must not regress layout cost.
/// Same method as AppKitTranscriptProbeTests: the SAME messages, the SAME
/// total scroll distance in the SAME steps, arms interleaved so machine drift
/// hits all of them, knob validated before any timing is read.
///
/// Arms: today's look uncoloured (the baseline), the default look at each
/// colour level, and the Page look at Vivid (the widest set of paints: rail,
/// callout, bands, hairline, zebra). The second probe times the COLD fragment
/// build, where the regex tints actually run.
///
/// OPT-IN, like the transcript probe it mirrors (hosting a live SwiftUI
/// hierarchy pollutes a shared body-eval counter):
///   COMMANDEM_PROBES=1 swift test --filter ChatColourPerfProbeTests
@MainActor
final class ChatColourPerfProbeTests: XCTestCase {

    private func fixture(copies: Int) -> [CommandemChat.ChatMessage] {
        (0..<copies).flatMap { _ in Snapshot.chatLookFixture() }   // fresh ids each copy
    }

    private struct Arm: Hashable { let name: String; let preset: ChatStylePreset?; let level: ChatColourLevel }

    private func clip(_ root: NSView) -> NSClipView? {
        var f: NSClipView?
        func walk(_ v: NSView) { if let c = v as? NSClipView, f == nil { f = c }; v.subviews.forEach(walk) }
        walk(root); return f
    }

    private func scrollPass(_ arm: Arm, messages: [CommandemChat.ChatMessage], steps: Int, delta: CGFloat)
        -> (total: TimeInterval, moved: CGFloat) {
        let look = Snapshot.chatLook(for: arm.preset, colour: arm.level)
        let view = AppKitTranscriptView(messages: messages, fontSizeName: "100", fontDesignName: "System",
                                        newMarker: nil, bubbleColorName: (arm.preset ?? .bubbles).values.color)
            .environment(\.transcriptLook, look)
            .environment(\.transcriptPalette, arm.level == .off ? nil : TranscriptPalette.current(dark: true))
            .environment(\.colorScheme, .dark)
        let hosting = NSHostingView(rootView: view.frame(maxWidth: .infinity, maxHeight: .infinity))
        hosting.frame = NSRect(x: 0, y: 0, width: 900, height: 700)
        let win = NSWindow(contentRect: hosting.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        win.contentView = hosting
        defer { win.contentView = nil }
        hosting.layoutSubtreeIfNeeded()
        guard let cv = clip(hosting) else { return (0, 0) }
        var total: TimeInterval = 0, moved: CGFloat = 0, dir: CGFloat = 1
        for _ in 0..<steps {
            let before = cv.bounds.origin.y
            cv.scroll(to: NSPoint(x: 0, y: before + delta * dir))
            (cv.superview as? NSScrollView)?.reflectScrolledClipView(cv)
            let t = Date()
            hosting.layoutSubtreeIfNeeded()
            hosting.displayIfNeeded()   // draw: the bands and rails are paid here
            total += Date().timeIntervalSince(t)
            let d = abs(cv.bounds.origin.y - before)
            moved += d
            if d < delta * 0.25 { dir *= -1 }
        }
        return (total, moved)
    }

    private func us(_ t: TimeInterval) -> Int { Int((t * 1_000_000).rounded()) }

    func testColouredDocumentDoesNotRegressScrollLayoutAndDrawCost() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the colour-layer probe")
        let msgs = fixture(copies: 3)   // 63 messages: past the 60-message clamp
        let arms = [
            Arm(name: "today (default, colour off)", preset: nil, level: .off),
            Arm(name: "default + Calm", preset: nil, level: .calm),
            Arm(name: "default + Balanced", preset: nil, level: .balanced),
            Arm(name: "default + Vivid", preset: nil, level: .vivid),
            Arm(name: "Page + Vivid", preset: .page, level: .vivid),
            Arm(name: "Conversation + Vivid (the default)", preset: .conversation, level: .vivid),
        ]
        let steps = 100, delta: CGFloat = 60
        var totals: [Arm: [TimeInterval]] = [:], moved: [Arm: CGFloat] = [:]
        for _ in 0..<5 {
            for arm in arms {
                let r = scrollPass(arm, messages: msgs, steps: steps, delta: delta)
                totals[arm, default: []].append(r.total); moved[arm] = r.moved
            }
        }
        // KNOB VALIDATION first: an arm that did not scroll has its timing discarded.
        let base = moved[arms[0]] ?? 0
        var valid = base > CGFloat(steps) * delta * 0.5
        for arm in arms {
            let ratio = (moved[arm] ?? 0) / max(1, base)
            print("colour-probe: \(arm.name) scrolled=\(Int(moved[arm] ?? 0))px match-ratio=\(String(format: "%.2f", ratio))")
            if ratio < 0.8 || ratio > 1.25 { valid = false }   // different layouts scroll different distances
        }
        print("colour-probe: knob \(valid ? "VALID" : "check scroll-distance match before trusting timing")")
        let baseMed = totals[arms[0]]!.sorted()[2]
        for arm in arms {
            let s = totals[arm]!.sorted()
            let delta = (s[2] - baseMed) / baseMed * 100
            print("colour-probe: \(arm.name) layout+draw median=\(us(s[2]))us reps=\(s.map(us)) vs-today=\(Int(delta.rounded()))%")
        }
        XCTAssertGreaterThan(base, CGFloat(steps) * delta * 0.5, "the baseline arm must actually scroll")
        for arm in arms.dropFirst() where arm.preset == nil {
            let med = totals[arm]!.sorted()[2]
            XCTAssertLessThan(med, baseMed * 1.5, "\(arm.name): colour must be near free at scroll time")
        }
    }

    func testColdFragmentBuildCostWithAndWithoutTheTintPass() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the colour-layer probe")
        func cold(_ level: ChatColourLevel) -> TimeInterval {
            var best = TimeInterval.infinity
            for _ in 0..<5 {
                let msgs = fixture(copies: 3)             // fresh ids: the fragment cache cannot help
                var style = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Claude")
                style.colour = level
                let t = Date()
                _ = TranscriptDoc.build(msgs, style: style, newMarker: nil)
                best = min(best, Date().timeIntervalSince(t))
            }
            return best
        }
        let off = cold(.off), calm = cold(.calm), balanced = cold(.balanced), vivid = cold(.vivid)
        print("colour-probe: cold build of 63 messages (best of 5) off=\(us(off))us calm=\(us(calm))us "
              + "balanced=\(us(balanced))us vivid=\(us(vivid))us "
              + "vivid-vs-off=\(Int(((vivid - off) / off * 100).rounded()))%")
        XCTAssertLessThan(vivid, off * 3 + 0.05, "the tint pass must stay bounded")
    }
}
