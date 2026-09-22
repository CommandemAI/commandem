import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// What does the full roadmap cost IN THE SLOT IT ACTUALLY OCCUPIES?
///
/// WHY THIS EXISTS. The full pane was defaulted on twice and froze the owner
/// twice, both times argued from `TickCostProbeTests`, which hosts RoadmapView
/// ALONE in one NSHostingView. That probe was not wrong -- DocMemo really did
/// make per-tick cost flat with mission count (2427us at 0, 2685us at 120) --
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

    /// Load is REPORTED, not waited for. A number measured at 0.4/core and one
    /// measured at 0.1/core are both real; printing it keeps a reader from
    /// comparing two runs that were not comparable.
    static func loadPerCore() -> Double {
        var avg = [Double](repeating: 0, count: 3)
        guard getloadavg(&avg, 3) > 0 else { return 0 }
        return avg[0] / Double(max(ProcessInfo.processInfo.activeProcessorCount, 1))
    }

    /// The field composition: a big roadmap with many INTERACTIVE rows. Only
    /// `done` missions go through the cheap document; now/next/later rows lay
    /// out for real, which is the load the soak's own seeder calls out.
    static func fixture(missions: Int) -> RoadmapPreview {
        RoadmapGlanceProbeTests.fixture(phaseCount: missions)
    }

    /// WHICH section costs it. One arm per section, each with that section
    /// alone, so the numbers add up to something interpretable instead of
    /// leaving the fix to intuition.
    func testWhichSectionCostsTheCompanion() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the companion-slot probe")
        let m = CommandemModel()
        let fx = Self.fixture(missions: 180)
        let all = ["pulse", "banner", "health", "suggest", "campaigns", "doc",
                   // `missions` dominates, so it is bisected too: the header
                   // (title + the segmented Picker) against the open-mission
                   // segment (documents + the one live row).
                   "missions", "missions+missions.header",
                   "missions+missions.open+missions.open.docs",
                   "missions+missions.open+missions.open.row"]
        defer { RoadmapView.sectionMaskForTesting = nil }

        // INTERLEAVED, not batched. Running each arm's three reps back to back
        // lets machine load drift map onto the arm boundary, which is how this
        // project once threw away a whole session of soak rates. Rotating
        // through every arm each rep spreads drift across all of them.
        var samples: [String: [TimeInterval]] = [:]
        for _ in 0..<3 {
            for name in all {
                RoadmapView.sectionMaskForTesting = Set(name.split(separator: "+").map(String.init))
                samples[name, default: []].append(tickPass({ i in
                    Slot { RoadmapView(project: "probe", model: m, onClose: {}, preview: fx)
                            .opacity(i % 2 == 0 ? 1.0 : 0.999) }
                }, ticks: 12))
            }
        }
        let rows: [(String, Int)] = all.map { ($0, us(samples[$0]?.min() ?? 0)) }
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
        let fx = Self.fixture(missions: 180)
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

    /// Does the document cost scale with DOCUMENT SIZE?
    ///
    /// The height cache measurably works (26 hits, 2 misses over 12 ticks) and
    /// identity is preserved, so sizeThatFits is a dictionary lookup and not a
    /// TextKit pass. If cost is nonetheless proportional to the document, then
    /// something IS re-laying out the text every pass -- most likely the
    /// NSTextView participating in AppKit layout when the host lays out -- and
    /// the fix is structural. If it is FLAT, the cost is fixed
    /// SwiftUI<->AppKit bridging per representable and the fix is to have
    /// FEWER of them, not smaller ones. Two different fixes, so measure first.
    func testDocumentCostVersusDocumentSize() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the companion-slot probe")
        let m = CommandemModel()
        defer { RoadmapView.sectionMaskForTesting = nil }
        RoadmapView.sectionMaskForTesting = ["missions", "missions.open", "missions.open.docs"]

        var out: [(Int, Int)] = []
        for n in [20, 180] {
            let fx = Self.fixture(missions: n)
            var reps: [TimeInterval] = []
            for _ in 0..<3 {
                reps.append(tickPass({ i in
                    Slot { RoadmapView(project: "probe", model: m, onClose: {}, preview: fx)
                            .opacity(i % 2 == 0 ? 1.0 : 0.999) }
                }, ticks: 12))
            }
            out.append((n, us(reps.min() ?? 0)))
        }
        let small = out[0].1, big = out[1].1
        print("doc-scaling: 20 missions=\(small)us  180 missions=\(big)us  "
              + "ratio=\(String(format: "%.2f", Double(big) / Double(max(small, 1))))x")
        XCTAssertGreaterThan(small, 0, "probe measured nothing")
    }

    /// Is the bridging cost PER REPRESENTABLE?
    ///
    /// The size arm says doc cost is ~flat with document length (1.26x for 9x
    /// the content), which points at fixed per-view overhead rather than
    /// TextKit. If that is right, cost rises with the NUMBER of document views
    /// in the slot, and merging documents is the lever. If it is flat in count
    /// too, the overhead is somewhere else entirely and merging would be
    /// pointless churn -- which is exactly the kind of unmeasured "fix" this
    /// campaign keeps having to undo.
    func testBridgingCostVersusDocumentCount() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the companion-slot probe")
        // One realistic document, repeated N times in the same slot.
        let doc = DocMemo.doc("probe.count", key: 1) {
            let s = NSMutableAttributedString()
            for i in 0..<120 {
                s.append(NSAttributedString(
                    string: "mission \(i): a line of roadmap text that wraps at pane width\n",
                    attributes: [.font: NSFont.systemFont(ofSize: 12)]))
            }
            return s
        }
        var out: [(Int, Int)] = []
        for n in [1, 2, 4] {
            var reps: [TimeInterval] = []
            for _ in 0..<3 {
                reps.append(tickPass({ i in
                    Slot {
                        ScrollView {
                            LazyVStack(alignment: .leading, spacing: 8) {
                                ForEach(0..<n, id: \.self) { _ in
                                    DecoratedDocInlineView(text: doc, onLink: { _ in false })
                                }
                            }
                        }
                        .opacity(i % 2 == 0 ? 1.0 : 0.999)
                    }
                }, ticks: 12))
            }
            out.append((n, us(reps.min() ?? 0)))
        }
        for (n, v) in out { print("doc-count: n=\(n) cost=\(v)us") }
        let one = out[0].1, four = out[2].1
        print("doc-count: marginal per extra document = \((four - one) / 3)us")
        XCTAssertGreaterThan(one, 0, "probe measured nothing")
    }

    /// Did making the sections Equatable actually help?
    ///
    /// Measured as a PAIRED A/B in one process, because the machine this app
    /// runs on is never idle and absolute timings drift between runs. Both
    /// arms alternate rep by rep, so load hits each equally; the reported
    /// number is the median paired ratio, and the raw medians are printed so a
    /// reader can see the scale as well as the relationship.
    func testEquatableSectionsPairedAB() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the companion-slot probe")
        let m = CommandemModel()
        let fx = Self.fixture(missions: 180)
        defer { RoadmapView.equatableSectionsForTesting = true }

        var on: [TimeInterval] = [], off: [TimeInterval] = []
        for _ in 0..<7 {
            for equatable in [true, false] {
                RoadmapView.equatableSectionsForTesting = equatable
                let t = tickPass({ i in
                    Slot { RoadmapView(project: "probe", model: m, onClose: {}, preview: fx)
                            .opacity(i % 2 == 0 ? 1.0 : 0.999) }
                }, ticks: 12)
                if equatable { on.append(t) } else { off.append(t) }
            }
        }
        let onMed = on.sorted()[on.count / 2], offMed = off.sorted()[off.count / 2]
        print("equatable-ab: on=\(us(onMed))us off=\(us(offMed))us "
              + "delta=\(us(offMed - onMed))us "
              + "load=\(String(format: "%.2f", Self.loadPerCore()))/core")
        XCTAssertGreaterThan(us(onMed), 0, "probe measured nothing")
    }

    /// The expanding-frame fix, paired A/B.
    ///
    /// The 08:19:50Z field sample walks StackLayout.prioritize asking the
    /// roadmap ScrollView for its ideal length, which forces measureEstimates
    /// over the entire lazy content per layout pass. An expanding frame
    /// answers with the proposal itself, so the ask never reaches the content.
    /// Both arms in one process, alternating, per the loaded-machine method.
    func testExpandingFramePairedAB() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the companion-slot probe")
        let m = CommandemModel()
        let fx = Self.fixture(missions: 180)
        defer { RoadmapView.expandScrollForTesting = true }

        var fixed: [TimeInterval] = [], bare: [TimeInterval] = []
        var fixedMount: [TimeInterval] = [], bareMount: [TimeInterval] = []
        for _ in 0..<7 {
            for expand in [true, false] {
                RoadmapView.expandScrollForTesting = expand
                // MOUNT: fresh host, first layout -- the field wedge follows
                // the companion mount, so mount is measured alongside ticks.
                let t0 = CFAbsoluteTimeGetCurrent()
                let h = NSHostingView(rootView: AnyView(
                    Slot { RoadmapView(project: "probe", model: m, onClose: {}, preview: fx) }))
                h.frame = NSRect(x: 0, y: 0, width: 1400, height: 900)
                h.layoutSubtreeIfNeeded()
                let mount = CFAbsoluteTimeGetCurrent() - t0
                let t = tickPass({ i in
                    Slot { RoadmapView(project: "probe", model: m, onClose: {}, preview: fx)
                            .opacity(i % 2 == 0 ? 1.0 : 0.999) }
                }, ticks: 12)
                if expand { fixed.append(t); fixedMount.append(mount) }
                else { bare.append(t); bareMount.append(mount) }
            }
        }
        // KNOB VALIDATION: does either arm actually measure the lazy content
        // per tick? The doc views inside it count their sizeThatFits calls.
        // If both arms show the same near-zero rate, the probe is NOT
        // reproducing the field's measureEstimates chain and a null here is
        // evidence about the probe, not the fix.
        for expand in [true, false] {
            RoadmapView.expandScrollForTesting = expand
            DecoratedDocInlineView.sizeHitsForTesting = 0
            DecoratedDocInlineView.sizeMissesForTesting = 0
            _ = tickPass({ i in
                Slot { RoadmapView(project: "probe", model: m, onClose: {}, preview: fx)
                        .opacity(i % 2 == 0 ? 1.0 : 0.999) }
            }, ticks: 12)
            print("expand-ab knob: expand=\(expand) docSizeCalls="
                  + "\(DecoratedDocInlineView.sizeHitsForTesting + DecoratedDocInlineView.sizeMissesForTesting) over 12 ticks")
        }

        func med(_ a: [TimeInterval]) -> Int { us(a.sorted()[a.count / 2]) }
        print("expand-ab: tick fixed=\(med(fixed))us bare=\(med(bare))us | "
              + "mount fixed=\(med(fixedMount))us bare=\(med(bareMount))us "
              + "load=\(String(format: "%.2f", Self.loadPerCore()))/core")
        XCTAssertGreaterThan(med(fixed), 0, "probe measured nothing")
    }

    /// The FIELD-CENSUS fixture: the shape of the roadmap the owner actually
    /// freezes on, not the shape the harnesses had been seeding.
    ///
    /// Every prior fixture was ~180 missions with 130+ done -- and `done` missions
    /// render as ONE cheap document, so those fixtures exercised the pane's
    /// cheapest path at scale while the field runs its most expensive path at
    /// small scale. program the study (census 2026-08-21, the roadmap on screen in
    /// every wedge): 19 missions of which SEVENTEEN are interactive (3 now,
    /// 8 next, 6 later, 2 done), 71 tasks across the now/next checklists,
    /// 7 campaigns, fat notes (max 1127 chars, ~5.9KB total), a 137-char
    /// next-action, and a 28KB ROADMAP.md (inert while collapsed).
    static func fieldFixture() -> RoadmapPreview {
        var missions: [RoadmapMission] = []
        let note = String(repeating: "a clause of decision history and incident references; ", count: 20) // ~1.1KB
        let statuses = Array(repeating: "now", count: 3) + Array(repeating: "next", count: 8)
                     + Array(repeating: "later", count: 6) + Array(repeating: "done", count: 2)
        var taskLeft = 71
        for (i, st) in statuses.enumerated() {
            let tn = (st == "now" || st == "next") ? min(7, taskLeft) : 0
            taskLeft -= tn
            missions.append(RoadmapMission(
                title: "Mission \(i): a realistically wordy title naming the deliverable and its gate",
                status: st,
                note: i < 5 ? note : String(note.prefix(300)),
                campaign: "Campaign \(i % 7 + 1) with a real title",
                tasks: tn > 0 ? (0..<tn).map { RoadmapTask(title: "task \($0) with a wrapping clause", done: $0 % 3 == 0, state: nil) } : nil,
                due: i % 4 == 0 ? "2026-09-0\(i % 9 + 1)" : nil))
        }
        let ms = (1...7).map { RoadmapCampaign(title: "Campaign \($0) with a real title",
                                                why: "because it gates the release",
                                                status: $0 <= 2 ? "done" : ($0 == 3 ? "now" : "next"),
                                                due: $0 == 3 ? "2026-09-08" : nil,
                                                missions_done: 1, missions_total: 3) }
        return RoadmapPreview(missions: missions, passed: 7, total: 9,
                              failing: [.init(name: "trunk_based", label: "trunk based",
                                              message: "long-lived branch detected", warn: true),
                                        .init(name: "coverage", label: "coverage",
                                              message: "no coverage config", warn: true)],
                              docContent: String(repeating: "## a heading\nroadmap prose that never renders while collapsed\n", count: 470),
                              campaigns: ms,
                              next: "Finish \"Editable per-project roadmaps\" (supports \"Ship publicly\") and verify the app-first sync gate")
    }

    /// The probe, re-run on the field shape. If THIS explodes where the
    /// 180-mission fixture idles, the harness gap is named: composition, not
    /// scale.
    func testFieldShapeCostInTheRealSlot() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the companion-slot probe")
        let m = CommandemModel()
        let fx = Self.fieldFixture()
        let old = Self.fixture(missions: 180)

        var field: [TimeInterval] = [], synth: [TimeInterval] = []
        for _ in 0..<5 {
            field.append(tickPass({ i in
                Slot { RoadmapView(project: "probe", model: m, onClose: {}, preview: fx)
                        .opacity(i % 2 == 0 ? 1.0 : 0.999) }
            }, ticks: 12))
            synth.append(tickPass({ i in
                Slot { RoadmapView(project: "probe", model: m, onClose: {}, preview: old)
                        .opacity(i % 2 == 0 ? 1.0 : 0.999) }
            }, ticks: 12))
        }
        let f = us(field.sorted()[field.count / 2]), sy = us(synth.sorted()[synth.count / 2])
        print("field-shape: field-census=\(f)us  180-mission-synth=\(sy)us  "
              + "ratio=\(String(format: "%.1f", Double(f) / Double(max(sy, 1))))x "
              + "load=\(String(format: "%.2f", Self.loadPerCore()))/core")
        XCTAssertGreaterThan(f, 0)
    }

    /// Find the pane's scroll clip view (the roadmap's own ScrollView).
    private func clip(_ v: NSView) -> NSClipView? {
        if let s = v as? NSScrollView { return s.contentView }
        for sub in v.subviews { if let c = clip(sub) { return c } }
        return nil
    }

    /// A matched SCROLL pass over the companion.
    ///
    /// WHY THIS EXISTS, and why the earlier tick probe could not answer the
    /// question it was pointed at: the 2026-08-22 21:54Z field wedge is full
    /// of `LazySubviewPlacements.placeSubviews(... nearestVisibleRect:
    /// containingVisibleRect:)` -- SCROLL-DRIVEN placement, from the owner
    /// browsing the pane. A probe that toggles opacity never scrolls, so it
    /// structurally cannot see that work, and a null result from it says
    /// nothing about the wedge. Same lesson the transcript probe learned:
    /// measure the motion you are asking about.
    ///
    /// Distance is MATCHED and reported, because an arm that scrolled further
    /// is not comparable, and this campaign has already thrown away one A/B
    /// that was confounded 11x on distance.
    private func scrollPass<V: View>(_ view: V, steps: Int, delta: CGFloat)
        -> (total: TimeInterval, moved: CGFloat) {
        let hosting = NSHostingView(rootView: AnyView(view))
        hosting.frame = NSRect(x: 0, y: 0, width: 1400, height: 900)
        let win = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                           backing: .buffered, defer: false)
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
            total += Date().timeIntervalSince(t)
            let d = abs(cv.bounds.origin.y - before)
            moved += d
            if d < delta * 0.25 { dir *= -1 }
        }
        return (total, moved)
    }

    /// The OUTER body stack, asked under scroll.
    func testOuterBodyStackUnderScroll() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the companion-slot probe")
        let m = CommandemModel()
        let fx = Self.fieldFixture()
        defer { RoadmapView.lazyBodyStackForTesting = false }

        var plain: [TimeInterval] = [], lazyArm: [TimeInterval] = []
        var pMoved: CGFloat = 0, lMoved: CGFloat = 0
        for _ in 0..<5 {
            for useLazy in [false, true] {
                RoadmapView.lazyBodyStackForTesting = useLazy
                let r = scrollPass(
                    Slot { RoadmapView(project: "probe", model: m, onClose: {}, preview: fx) },
                    steps: 80, delta: 60)
                if useLazy { lazyArm.append(r.total); lMoved += r.moved }
                else { plain.append(r.total); pMoved += r.moved }
            }
        }
        XCTAssertGreaterThan(pMoved, 0, "plain arm never scrolled")
        XCTAssertGreaterThan(lMoved, 0, "lazy arm never scrolled")
        XCTAssertEqual(pMoved / max(lMoved, 1), 1.0, accuracy: 0.15,
                       "arms must scroll the SAME distance")
        func med(_ a: [TimeInterval]) -> Int { us(a.sorted()[a.count / 2]) }
        let p = med(plain), l = med(lazyArm)
        print("outer-stack-ab: plain=\(p)us lazy=\(l)us "
              + "moved=\(Int(pMoved))/\(Int(lMoved))pt "
              + "load=\(String(format: "%.2f", Self.loadPerCore()))/core")
        // Same 1.4x bar as the inner stack, and the same reason: a LazyVStack
        // of SEVEN sections inside a ScrollView is laziness the ScrollView
        // pays for and never benefits from.
        XCTAssertLessThan(Double(p), Double(l) / 1.4,
                          "the lazy body stack costs \(l)us to scroll against the flat stack's "
                          + "\(p)us; seven section children do not need virtualising")
    }

    /// The nested-lazy question, asked UNDER SCROLL.
    func testNestedLazyStackUnderScroll() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the companion-slot probe")
        let m = CommandemModel()
        let fx = Self.fieldFixture()
        defer { RoadmapView.lazyMissionStackForTesting = false }

        var plain: [TimeInterval] = [], lazyArm: [TimeInterval] = []
        var pMoved: CGFloat = 0, lMoved: CGFloat = 0
        for _ in 0..<5 {
            for useLazy in [false, true] {
                RoadmapView.lazyMissionStackForTesting = useLazy
                let r = scrollPass(
                    Slot { RoadmapView(project: "probe", model: m, onClose: {}, preview: fx) },
                    steps: 80, delta: 60)
                if useLazy { lazyArm.append(r.total); lMoved += r.moved }
                else { plain.append(r.total); pMoved += r.moved }
            }
        }
        // KNOB VALIDATION FIRST: an arm that did not actually scroll, or that
        // scrolled a different distance, has nothing comparable to report.
        XCTAssertGreaterThan(pMoved, 0, "plain arm never scrolled -- timing is meaningless")
        XCTAssertGreaterThan(lMoved, 0, "lazy arm never scrolled -- timing is meaningless")
        let ratio = pMoved / max(lMoved, 1)
        XCTAssertEqual(ratio, 1.0, accuracy: 0.15,
                       "arms must scroll the SAME distance (plain \(Int(pMoved))pt vs lazy "
                       + "\(Int(lMoved))pt); an 11x distance confound already invalidated one "
                       + "A/B in this campaign")

        func med(_ a: [TimeInterval]) -> Int { us(a.sorted()[a.count / 2]) }
        let p = med(plain), l = med(lazyArm)
        print("scroll-ab: plain=\(p)us lazy=\(l)us "
              + "moved=\(Int(pMoved))/\(Int(lMoved))pt "
              + "load=\(String(format: "%.2f", Self.loadPerCore()))/core")

        // THE GATE. Measured 2.0-2.2x across three runs (5654/12601,
        // 5167/10229, 5414/10777). 1.4x is loose enough not to flake on a
        // busy box and tight enough that re-nesting the lazy stack fails
        // here -- which is what would otherwise be an invisible regression,
        // since the TICK probe reports the nested arm as slightly BETTER.
        XCTAssertLessThan(Double(p), Double(l) / 1.4,
                          "the nested LazyVStack costs \(l)us to scroll against the flat "
                          + "stack's \(p)us. A LazyVStack inside a LazyVStack inside a "
                          + "ScrollView makes the outer measure the inner in full -- the "
                          + "recursion in the 2026-08-22 21:54Z wedge.")
    }

    /// Does flattening the NESTED lazy stack help?
    ///
    /// The 2026-08-22 21:54Z field wedge (load 5.68/16c -- the app's own
    /// fault) shows measureEstimates recursing into measureEstimates under
    /// ScrollViewLayoutComputer: a LazyVStack inside a LazyVStack inside a
    /// ScrollView, where the outer cannot estimate the lazy child cheaply and
    /// measures it in full. Paired A/B in one process, alternating rep by rep,
    /// under whatever load the machine has.
    func testNestedLazyStackPairedAB() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the companion-slot probe")
        let m = CommandemModel()
        let fx = Self.fieldFixture()
        defer { RoadmapView.lazyMissionStackForTesting = false }

        var plain: [TimeInterval] = [], lazyArm: [TimeInterval] = []
        var plainMount: [TimeInterval] = [], lazyMount: [TimeInterval] = []
        for _ in 0..<7 {
            for useLazy in [false, true] {
                RoadmapView.lazyMissionStackForTesting = useLazy
                let t0 = CFAbsoluteTimeGetCurrent()
                let h = NSHostingView(rootView: AnyView(
                    Slot { RoadmapView(project: "probe", model: m, onClose: {}, preview: fx) }))
                h.frame = NSRect(x: 0, y: 0, width: 1400, height: 900)
                h.layoutSubtreeIfNeeded()
                let mount = CFAbsoluteTimeGetCurrent() - t0
                let t = tickPass({ i in
                    Slot { RoadmapView(project: "probe", model: m, onClose: {}, preview: fx)
                            .opacity(i % 2 == 0 ? 1.0 : 0.999) }
                }, ticks: 12)
                if useLazy { lazyArm.append(t); lazyMount.append(mount) }
                else { plain.append(t); plainMount.append(mount) }
            }
        }
        func med(_ a: [TimeInterval]) -> Int { us(a.sorted()[a.count / 2]) }
        print("nested-lazy-ab: tick plain=\(med(plain))us lazy=\(med(lazyArm))us | "
              + "mount plain=\(med(plainMount))us lazy=\(med(lazyMount))us "
              + "load=\(String(format: "%.2f", Self.loadPerCore()))/core")
        XCTAssertGreaterThan(med(plain), 0, "probe measured nothing")
    }

    func testFullCompanionCostInTheRealSlot() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the companion-slot probe")
        let m = CommandemModel()
        let fx = Self.fixture(missions: 180)
        let ticks = 12

        // PAIRED reps, and deliberately NOT waiting for a quiet machine.
        //
        // The owner's point, and it is the right one: the app runs on a loaded
        // machine, that is when it freezes, and macOS has no benchmark mode to
        // wait for. So measure under whatever load exists and make the METHOD
        // robust instead -- both arms inside the same rep, so drift hits both
        // and cancels in the comparison, and medians over reps rather than a
        // single reading. Absolute numbers still move with load; the paired
        // relationship does not.
        RoadmapNextActionRow.eqCallsForTesting = 0
        RoadmapPulseStrip.eqCallsForTesting = 0
        var full: [TimeInterval] = [], glance: [TimeInterval] = []
        for _ in 0..<5 {                      // paired, never batched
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
        let f = full.sorted()[full.count / 2], g = glance.sorted()[glance.count / 2]
        let spread = (full.max() ?? 0) - (full.min() ?? 0)
        print("companion-slot: full=\(us(f))us glance=\(us(g))us "
              + "ratio=\(String(format: "%.1f", f / max(g, 1e-9)))x "
              + "spread=\(us(spread))us load=\(String(format: "%.2f", Self.loadPerCore()))/core")
        print("companion-slot: equatable == calls: banner=\(RoadmapNextActionRow.eqCallsForTesting) "
              + "pulse=\(RoadmapPulseStrip.eqCallsForTesting)")

        XCTAssertGreaterThan(us(g), 0, "probe measured nothing")

        // AN ABSOLUTE BOUND, NOT A RATIO AGAINST THE GLANCE. The first version
        // of this gate demanded full < 3x glance, and that was the wrong shape
        // of question: the glance is ONE document, while the full pane draws a
        // pulse strip, a next-action banner, a health strip, campaigns and an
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
