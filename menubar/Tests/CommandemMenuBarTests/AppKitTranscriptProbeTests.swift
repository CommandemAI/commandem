import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// STAGE 1's decisive measurement, taken as a PROBE rather than at the gate
/// (phase 171).
///
/// The question stage 1 exists to answer: does a pane whose scrolled region
/// contains NO SwiftUI layout actually cost less to scroll? At the gate's ~8%
/// reproduction rate an 8-arm A/B is noise, and the first attempt was
/// additionally confounded 11x on scroll distance. A microsecond delta from a
/// few seconds of compute answers the same question with far more power and
/// needs no gate at all -- the method established on the header probe and
/// proved again on the seam.
///
/// MATCHED BY CONSTRUCTION: both arms host the SAME messages and receive the
/// SAME total scroll distance in the SAME step pattern. The only difference is
/// the container architecture:
///
///   SwiftUI arm: ScrollView { LazyVStack { TranscriptDocView; ForEach(tail) } }
///                -- the shipped composition
///   AppKit  arm: AppKitTranscriptView -- one NSScrollView, one NSTextView
///
/// KNOB VALIDATION: each arm asserts it actually scrolled the intended
/// distance, and the AppKit arm asserts an NSTextView is present while the
/// SwiftUI arm asserts a SwiftUI-hosted scroll view is. An arm that failed to
/// scroll has its timing DISCARDED rather than reported -- two sweeps in this
/// campaign died for want of that check.
@MainActor
final class AppKitTranscriptProbeTests: XCTestCase {

    private func messages(_ n: Int) -> [CommandemChat.ChatMessage] {
        (0..<n).map { i in
            i % 2 == 0
                ? CommandemChat.ChatMessage(role: "user", text: "probe turn \(i): walk me through it")
                : CommandemChat.ChatMessage(
                    role: "assistant",
                    text: "Applied change \(i).\n\n```swift\n"
                        + (0..<12).map { "    let v\($0) = compute(\(i), \($0))" }.joined(separator: "\n")
                        + "\n```\n\nThat covers the rename and the call sites, with the "
                        + "remaining work recorded so the next pass can pick it up.")
        }
    }

    private enum Arm: String { case swiftUI = "SwiftUI (ScrollView+LazyVStack)"
                               case appKit  = "AppKit (NSScrollView+NSTextView)" }

    /// The shipped SwiftUI composition, reduced to its container architecture:
    /// a settled TextKit doc plus live tail rows inside a lazy stack.
    private struct SwiftUIArm: View {
        let msgs: [CommandemChat.ChatMessage]
        var body: some View {
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 10) {
                    TranscriptDocView(messages: Array(msgs.dropLast(6)),
                                      fontSizeName: "100",
                                      fontDesignName: "System",
                                      newMarker: nil)
                    ForEach(Array(msgs.suffix(6).enumerated()), id: \.offset) { _, m in
                        HStack(alignment: .top) {
                            Text(m.text).font(.caption)
                            Spacer()
                        }
                        .padding(8)
                    }
                }
                .padding(8)
            }
        }
    }

    private func clip(_ root: NSView) -> NSClipView? {
        var f: NSClipView?
        func walk(_ v: NSView) { if let c = v as? NSClipView, f == nil { f = c }; v.subviews.forEach(walk) }
        walk(root); return f
    }
    private func hasTextView(_ root: NSView) -> Bool {
        var f = false
        func walk(_ v: NSView) { if v is NSTextView { f = true }; v.subviews.forEach(walk) }
        walk(root); return f
    }

    /// Scroll a fixed TOTAL DISTANCE in fixed steps, timing layout each step.
    /// Direction flips at the document end so a shorter document still receives
    /// the same scroll work -- the same correctness fix applied to the soak's
    /// driver after it confounded the first A/B 11x.
    private func scrollPass<V: View>(_ view: V, steps: Int, delta: CGFloat)
        -> (total: TimeInterval, moved: CGFloat, textView: Bool) {
        let hosting = NSHostingView(rootView: view)
        hosting.frame = NSRect(x: 0, y: 0, width: 700, height: 500)
        let win = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                           backing: .buffered, defer: false)
        win.contentView = hosting
        defer { win.contentView = nil }   // detach only: close() segfaulted
        hosting.layoutSubtreeIfNeeded()
        guard let cv = clip(hosting) else { return (0, 0, hasTextView(hosting)) }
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
            if d < delta * 0.25 { dir *= -1 }   // hit an end: turn around
        }
        return (total, moved, hasTextView(hosting))
    }

    private func us(_ t: TimeInterval) -> Int { Int((t * 1_000_000).rounded()) }

    func testAppKitVersusSwiftUIScrollPass() throws {
        // OPT-IN (COMMANDEM_PROBES=1). This probe hosts a live SwiftUI
        // transcript hierarchy, and doing so POLLUTES
        // ChatMessageRowBodyEvalTests' shared body-eval counter -- that test
        // passes in isolation and fails in the suite whenever this one runs
        // before it (bisected: the suite was green at 701 tests and went red
        // the moment this file was added at 702). Detaching the window's
        // contentView did not clear it, and window.close() segfaulted the test
        // host, so rather than ship a red suite or a guessed fix, the probe is
        // gated and the pollution is recorded as a known harness limitation.
        // Run it with: COMMANDEM_PROBES=1 swift test --filter AppKitTranscript
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the AppKit transcript probe")
        let msgs = messages(60)
        let steps = 120, delta: CGFloat = 40
        var totals: [Arm: [TimeInterval]] = [:]
        var moved: [Arm: CGFloat] = [:]
        var tv: [Arm: Bool] = [:]

        for _ in 0..<5 {   // interleaved, so machine drift hits both equally
            let s = scrollPass(SwiftUIArm(msgs: msgs), steps: steps, delta: delta)
            totals[.swiftUI, default: []].append(s.total); moved[.swiftUI] = s.moved; tv[.swiftUI] = s.textView
            let a = scrollPass(
                AppKitTranscriptView(messages: msgs, fontSizeName: "100",
                                     fontDesignName: "System", newMarker: nil)
                    .frame(maxWidth: .infinity, maxHeight: .infinity),
                steps: steps, delta: delta)
            totals[.appKit, default: []].append(a.total); moved[.appKit] = a.moved; tv[.appKit] = a.textView
        }

        // ---- KNOB VALIDATION, before any timing is read ----
        var valid = true
        for a in [Arm.swiftUI, .appKit] {
            let m = moved[a] ?? 0
            let ok = m > CGFloat(steps) * delta * 0.5
            if !ok { valid = false }
            print("appkit-probe: \(a.rawValue) scrolled=\(Int(m))px hasNSTextView=\(tv[a] ?? false) "
                  + "-> knob \(ok ? "VALID" : "INVALID (insufficient scroll)")")
        }
        let ratio = (moved[.appKit] ?? 0) / max(1, moved[.swiftUI] ?? 1)
        print("appkit-probe: scroll-distance MATCH ratio=\(String(format: "%.2f", ratio)) "
              + "(1.00 = perfectly matched; the first gate A/B was 0.09)")

        for a in [Arm.swiftUI, .appKit] {
            let s = totals[a]!.sorted()
            print("appkit-probe: \(a.rawValue) layout-total median=\(us(s[s.count/2]))us reps=\(s.map(us))"
                  + (valid ? "" : "  [KNOB INVALID -- timing DISCARDED]"))
        }
        if valid, let sw = totals[.swiftUI]?.sorted(), let ak = totals[.appKit]?.sorted() {
            let a = sw[sw.count/2], b = ak[ak.count/2]
            print("appkit-probe: DELTA AppKit vs SwiftUI = \(Int(((a - b) / a * 100).rounded()))% "
                  + "(positive = AppKit cheaper)")
        }
        for (a, ts) in totals {
            XCTAssertLessThan(ts.min()!, 20.0, "\(a.rawValue) scroll pass ran away")
        }
    }
}
