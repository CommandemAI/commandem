import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// What does the full roadmap cost IN THE SLOT IT ACTUALLY OCCUPIES?
///
/// WHY THIS EXISTS. The full pane was defaulted on twice and froze the owner
/// twice, both times argued from `TickCostProbeTests`, which hosts RoadmapView
/// ALONE in one NSHostingView. That probe was not wrong -- DocMemo really did
/// make per-tick cost flat with phase count (2427us at 0, 2685us at 120) --
/// it was answering a different question. The companion never lives alone: it
/// is `second()` inside DraggableSplit, which is
///
///     GeometryReader { HStack { first().frame(width:).frame(maxHeight:)
///                               divider
///                               second().frame(width:).frame(maxHeight:) } }
///
/// and SwiftUI's layout negotiation multiplies with depth x children. The
/// auto-captured field samples say exactly that: with the glance companion the
/// wedge sample held ZERO StackLayout and ZERO explicitAlignment frames; with
/// the full companion, 213 and 196, sample capped at 1MB.
///
/// So this probe puts RoadmapView where it really sits and measures a
/// published change there. It is the harness the default decision needed and
/// never had, and it is deliberately fast (no 90s soak) so a fix can be
/// iterated against it.
@MainActor
final class CompanionSlotProbeTests: XCTestCase {

    /// The companion slot, reproduced with the REAL split rather than an
    /// approximation of it -- an approximated container is how a probe ends up
    /// measuring something no user runs.
    private struct Slot<Companion: View>: View {
        @State private var fraction = 0.62
        let companion: () -> Companion
        var body: some View {
            DraggableSplit(fraction: $fraction) {
                // Stand-in for the chat primary: a plain filled pane, so the
                // arms differ ONLY in the companion.
                Color.clear.frame(maxWidth: .infinity, maxHeight: .infinity)
            } second: {
                companion()
            }
        }
    }

    private func tickPass<V: View>(_ make: @escaping (Int) -> V, ticks: Int) -> TimeInterval {
        let hosting = NSHostingView(rootView: AnyView(make(0)))
        hosting.frame = NSRect(x: 0, y: 0, width: 1400, height: 900)
        let win = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                           backing: .buffered, defer: false)
        win.contentView = hosting
        defer { win.contentView = nil }
        hosting.layoutSubtreeIfNeeded()
        var total: TimeInterval = 0
        for i in 1...ticks {
            hosting.rootView = AnyView(make(i))
            let t0 = CFAbsoluteTimeGetCurrent()
            hosting.needsLayout = true
            hosting.layoutSubtreeIfNeeded()
            total += CFAbsoluteTimeGetCurrent() - t0
        }
        return total / Double(ticks)
    }

    private func us(_ t: TimeInterval) -> Int { Int(t * 1e6) }

    /// The field composition: a big roadmap with many INTERACTIVE rows. Only
    /// `done` phases go through the cheap document; now/next/later rows lay
    /// out for real, which is the load the soak's own seeder calls out.
    static func fixture(phases: Int) -> RoadmapPreview {
        RoadmapGlanceProbeTests.fixture(phaseCount: phases)
    }

    /// WHICH section costs it. One arm per section, each with that section
    /// alone, so the numbers add up to something interpretable instead of
    /// leaving the fix to intuition.
    func testWhichSectionCostsTheCompanion() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the companion-slot probe")
        let m = CommandemModel()
        let fx = Self.fixture(phases: 180)
        let all = ["pulse", "banner", "health", "suggest", "milestones", "doc",
                   // `phases` dominates, so it is bisected too: the header
                   // (title + the segmented Picker) against the open-phase
                   // segment (documents + the one live row).
                   "phases", "phases+phases.header",
                   "phases+phases.open+phases.open.docs",
                   "phases+phases.open+phases.open.row"]
        defer { RoadmapView.sectionMaskForTesting = nil }

        var rows: [(String, Int)] = []
        for name in all {
            RoadmapView.sectionMaskForTesting = Set(name.split(separator: "+").map(String.init))
            var reps: [TimeInterval] = []
            for _ in 0..<3 {
                reps.append(tickPass({ i in
                    Slot { RoadmapView(project: "probe", model: m, onClose: {}, preview: fx)
                            .opacity(i % 2 == 0 ? 1.0 : 0.999) }
                }, ticks: 12))
            }
            rows.append((name, us(reps.min() ?? 0)))
        }
        RoadmapView.sectionMaskForTesting = []
        var bare: [TimeInterval] = []
        for _ in 0..<3 {
            bare.append(tickPass({ i in
                Slot { RoadmapView(project: "probe", model: m, onClose: {}, preview: fx)
                        .opacity(i % 2 == 0 ? 1.0 : 0.999) }
            }, ticks: 12))
        }
        let floor = us(bare.min() ?? 0)
        print("companion-section: (none)=\(floor)us")
        for (n, v) in rows.sorted(by: { $0.1 > $1.1 }) {
            print("companion-section: \(n)=\(v)us  (+\(v - floor)us over floor)")
        }
        XCTAssertGreaterThan(floor, 0, "probe measured nothing")
    }

    /// Does the harness preserve view IDENTITY across ticks?
    ///
    /// If it does not, every AppKit-backed document rebuilds its NSView and
    /// its height cache each pass, and the doc arms measure a cost no user
    /// pays. This is the knob check that has to pass before any number in this
    /// file about document cost means anything.
    func testHarnessPreservesDocumentIdentityAcrossTicks() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the companion-slot probe")
        let m = CommandemModel()
        let fx = Self.fixture(phases: 180)
        DecoratedDocInlineView.makeCountForTesting = 0
        DecoratedDocInlineView.sizeHitsForTesting = 0
        DecoratedDocInlineView.sizeMissesForTesting = 0
        _ = tickPass({ i in
            Slot { RoadmapView(project: "probe", model: m, onClose: {}, preview: fx)
                    .opacity(i % 2 == 0 ? 1.0 : 0.999) }
        }, ticks: 12)
        let makes = DecoratedDocInlineView.makeCountForTesting
        print("harness-identity: doc makeNSView calls over 12 ticks = \(makes)")
        print("harness-identity: sizeThatFits hits=\(DecoratedDocInlineView.sizeHitsForTesting) "
              + "misses=\(DecoratedDocInlineView.sizeMissesForTesting)")
        XCTAssertLessThan(makes, 12,
                          "the harness rebuilt a document view \(makes) times over 12 ticks, so it "
                          + "is destroying view identity and the doc-cost arms are measuring a "
                          + "harness artifact rather than anything a user pays for")
    }

    func testFullCompanionCostInTheRealSlot() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the companion-slot probe")
        let m = CommandemModel()
        let fx = Self.fixture(phases: 180)
        let ticks = 12

        var full: [TimeInterval] = [], glance: [TimeInterval] = []
        for _ in 0..<3 {                      // interleaved, never batched
            full.append(tickPass({ i in
                Slot { RoadmapView(project: "probe", model: m, onClose: {}, preview: fx)
                        .opacity(i % 2 == 0 ? 1.0 : 0.999) }
            }, ticks: ticks))
            glance.append(tickPass({ i in
                Slot { RoadmapGlanceView(project: "probe", model: m, onClose: {},
                                         onOpenFull: {}, preview: fx)
                        .opacity(i % 2 == 0 ? 1.0 : 0.999) }
            }, ticks: ticks))
        }
        let f = full.min() ?? 0, g = glance.min() ?? 0
        print("companion-slot: full=\(us(f))us glance=\(us(g))us ratio=\(String(format: "%.1f", f / max(g, 1e-9)))x")

        XCTAssertGreaterThan(us(g), 0, "probe measured nothing")

        // AN ABSOLUTE BOUND, NOT A RATIO AGAINST THE GLANCE. The first version
        // of this gate demanded full < 3x glance, and that was the wrong shape
        // of question: the glance is ONE document, while the full pane draws a
        // pulse strip, a next-action banner, a health strip, milestones and an
        // editor. It will never be within 3x and does not need to be -- a
        // ratio against a deliberately minimal surface measures how much MORE
        // the pane draws, not whether it wedges.
        //
        // What wedges is absolute cost per published change in this slot. 2500us
        // is ~1.7x the measured 1463us: loose enough not to flake on a busy
        // box, tight enough that anything approaching the 3238us this pane cost
        // before the Picker and workflowSplit fixes fails here.
        //
        // The gate that actually licensed the default is the SOAK
        // (COMMANDEM_SOAK_SECOND=roadmap COMMANDEM_COMPANION_FULL=1), 3/3 clean
        // on the assembled window under real load. This probe is the fast loop
        // that keeps it there.
        XCTAssertLessThan(us(f), 2500,
                          "full companion costs \(us(f))us per published change in the REAL slot "
                          + "(glance \(us(g))us, ratio \(String(format: "%.1f", f / max(g, 1e-9)))x). "
                          + "Over budget: this pane mounts beside every chat, and it is the surface "
                          + "that froze the owner twice when it was argued from an isolated probe.")
    }
}
