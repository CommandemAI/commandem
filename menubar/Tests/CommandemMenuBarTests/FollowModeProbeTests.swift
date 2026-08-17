import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The FOLLOW-MODE / atBottom-sentinel probe (phase 171).
///
/// WHY THIS SUSPECT. The content class is closed: the wedge reproduced at
/// `painted=7 windowCost=0` with the field's frame profile, which kills every
/// content-shaped hypothesis at once. What survives must be
/// CONTENT-INDEPENDENT and SCROLL-DRIVEN. The `atBottom` sentinel is exactly
/// that -- `Color.clear.frame(height: 12).id("chatBottom")` with
/// `.onAppear`/`.onDisappear` driving `setAtBottom` -> `@State atBottom`
/// (ChatTranscriptViews 1295-1298), fired by the sentinel entering and leaving
/// the LAZY REALIZED WINDOW, i.e. by scrolling. It also has priors: the 0.25s
/// `atBottomDebounce` exists because a sentinel/button visibility loop once
/// made `atBottom` oscillate, and a 1pt sentinel once silently killed follow
/// mode.
///
/// WHAT THIS PROBE MEASURES: layout TIMING of a scroll pass, not eval counts.
/// (The transcript body does not re-evaluate per scroll tick -- measured at 75
/// vs 51 evals over 45s against ~1900 scroll events -- and the field wedge
/// carries `views=none`, so the cost, if any, is layout-side.)
///
/// THREE SEPARABLE SUB-MECHANISMS, probed separately because their fixes are
/// completely different:
///   (a) the `.onAppear`/`.onDisappear` -> `@State` WRITE itself
///   (b) the sentinel's mere PARTICIPATION in the lazy realized window
///   (c) the DEBOUNCE -- rate-limiting an observable does not remove the
///       underlying oscillation, so churn may still drive layout
///
/// HONEST SCOPE: this is a STRUCTURAL REPRODUCTION of the transcript's
/// scroll container (ScrollView > LazyVStack > rows + bottom sentinel), not
/// the real `ChatTranscriptView`, which cannot be instantiated in a unit test
/// without its whole chat/model graph. Conclusions transfer only insofar as
/// the reproduction is faithful; that limitation is stated rather than
/// smoothed over, and any candidate this produces must still be confirmed at
/// the gate.
@MainActor
final class FollowModeProbeTests: XCTestCase {

    /// Counts sentinel-driven state writes, so the knob can be VALIDATED
    /// before any outcome is read (the campaign's standing rule, after two
    /// invalid sweeps from skipping it).
    final class Counter: ObservableObject {
        var appearCalls = 0
        var stateWrites = 0
    }

    private enum Mode: String, CaseIterable {
        /// SHIPPED: sentinel present, appear/disappear writes @State.
        case followOn = "A follow ON (sentinel + @State write)"
        /// (a) isolated: sentinel still realizes, but the write is suppressed.
        case writeSuppressed = "B sentinel present, NO @State write"
        /// (b) isolated: no sentinel in the lazy container at all.
        case noSentinel = "C no sentinel at all"
    }

    /// A transcript-shaped scroll container. Row content is deliberately CHEAP
    /// and uniform -- the content class is closed, so this probe must not
    /// re-introduce a content variable it is not testing.
    private struct Harness: View {
        let mode: Mode
        let counter: Counter
        let rows: Int
        @State private var atBottom = true

        var body: some View {
            ScrollView {
                LazyVStack(alignment: .leading, spacing: 10) {
                    ForEach(0..<rows, id: \.self) { i in
                        HStack {
                            Text("row \(i) transcript line participating in placement")
                                .font(.caption)
                            Spacer()
                        }
                        .padding(.horizontal, 8)
                    }
                    if mode != .noSentinel {
                        Color.clear.frame(height: 12)
                            .id("chatBottom")
                            .onAppear {
                                counter.appearCalls += 1
                                if mode == .followOn {
                                    counter.stateWrites += 1
                                    atBottom = true
                                }
                            }
                            .onDisappear {
                                counter.appearCalls += 1
                                if mode == .followOn {
                                    counter.stateWrites += 1
                                    atBottom = false
                                }
                            }
                    }
                }
                .padding(8)
            }
            // Mirrors the real transcript: a jump affordance whose visibility
            // is driven by atBottom. This is the OTHER half of the documented
            // oscillation loop (button visibility changes the realized window,
            // which flips atBottom, which toggles the button).
            .overlay(alignment: .bottomTrailing) {
                if !atBottom {
                    Image(systemName: "arrow.down.circle.fill")
                        .padding(8)
                }
            }
        }
    }

    /// Drive a real programmatic scroll over the hosted container and time the
    /// layout each step. Programmatic clip-view scrolling is what the soak
    /// uses (SwiftUI's ScrollView refuses synthesized wheel events), so this
    /// matches the reproducer's drive.
    private func scrollPass(_ mode: Mode, rows: Int, steps: Int)
        -> (total: TimeInterval, counter: Counter, moved: CGFloat) {
        let counter = Counter()
        let hosting = NSHostingView(rootView: Harness(mode: mode, counter: counter, rows: rows))
        hosting.frame = NSRect(x: 0, y: 0, width: 700, height: 500)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.contentView = hosting
        // Detach on exit: a leaked live hierarchy keeps rendering into later
        // tests and corrupted the shared body-eval counter once. close() is
        // NOT used -- it segfaulted (signal 11) in the test host.
        defer { window.contentView = nil }
        hosting.layoutSubtreeIfNeeded()

        func clip() -> NSClipView? {
            var found: NSClipView?
            func walk(_ v: NSView) {
                if let c = v as? NSClipView, found == nil { found = c }
                for s in v.subviews { walk(s) }
            }
            walk(hosting)
            return found
        }
        guard let cv = clip() else { return (0, counter, 0) }

        var total: TimeInterval = 0
        var moved: CGFloat = 0
        for i in 0..<steps {
            // Sweep down then back up, so the sentinel crosses the realized
            // boundary repeatedly -- the operation under test.
            let docH = cv.documentView?.bounds.height ?? 0
            let span = max(0, docH - cv.bounds.height)
            let frac = Double(i % 20) / 19.0
            let y = CGFloat(i / 20 % 2 == 0 ? frac : 1 - frac) * span
            let before = cv.bounds.origin.y
            cv.scroll(to: NSPoint(x: 0, y: y))
            (cv.superview as? NSScrollView)?.reflectScrolledClipView(cv)
            let t = Date()
            hosting.layoutSubtreeIfNeeded()
            total += Date().timeIntervalSince(t)
            moved += abs(cv.bounds.origin.y - before)
        }
        return (total, counter, moved)
    }

    private func us(_ t: TimeInterval) -> Int { Int((t * 1_000_000).rounded()) }

    /// Interleaved A/B across the three modes. Reports timing AND the knob's
    /// own validation counters, so a flat result can be distinguished from a
    /// knob that never engaged.
    func testFollowModeScrollPassCost() throws {
        let rows = 60, steps = 80
        var totals: [Mode: [TimeInterval]] = [:]
        var counters: [Mode: Counter] = [:]
        var moved: [Mode: CGFloat] = [:]
        for _ in 0..<5 {
            for m in Mode.allCases {
                let r = scrollPass(m, rows: rows, steps: steps)
                totals[m, default: []].append(r.total)
                counters[m] = r.counter
                moved[m] = r.moved
            }
        }
        for m in Mode.allCases {
            let s = totals[m]!.sorted()
            let c = counters[m]!
            print("follow-probe: \(m.rawValue) layout-total median=\(us(s[s.count/2]))us "
                  + "reps=\(s.map(us)) appearCalls=\(c.appearCalls) stateWrites=\(c.stateWrites) "
                  + "scrolled=\(Int(moved[m] ?? 0))px")
        }
        // KNOB VALIDATION, reported so a reader can see whether the probe
        // engaged the mechanism at all. A zero appearCalls in mode A means the
        // sentinel never realized under programmatic layout, in which case the
        // timing numbers say NOTHING about follow mode and must not be quoted.
        let a = counters[.followOn]!
        print("follow-probe: KNOB \(a.appearCalls > 0 ? "ENGAGED" : "DID NOT ENGAGE") "
              + "(mode A appearCalls=\(a.appearCalls), stateWrites=\(a.stateWrites))")
        for (m, ts) in totals {
            XCTAssertLessThan(ts.min()!, 10.0, "\(m.rawValue) scroll pass ran away")
        }
    }
}
