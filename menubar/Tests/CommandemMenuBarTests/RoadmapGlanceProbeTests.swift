import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// MOUNT cost: the full RoadmapView vs the glance, at the owner's roadmap
/// shape. The companion swap rests on a CAUSAL field readout (the deferral
/// experiment moved the launch wedge with the mount, 2026-08-19 10:55Z); this
/// probe puts the number on what the swap avoids re-paying at every launch
/// and companion remount.
@MainActor
final class RoadmapGlanceProbeTests: XCTestCase {

    /// `phaseCount` lets a probe SCALE the fixture: whether a cost grows with
    /// phase count or stays flat is the difference between a per-item fix and
    /// a fixed-chrome fix, and guessing between those is expensive.
    static func fixture(phaseCount: Int = 190) -> RoadmapPreview {
        var phases: [RoadmapPhase] = []
        for i in 0..<phaseCount {
            let f = phaseCount == 0 ? 0.0 : Double(i) / Double(phaseCount)
            let status = f < 0.74 ? "done" : (f < 0.83 ? "now" : (f < 0.97 ? "next" : "later"))
            let tasks = status == "now" || status == "next"
                ? (0..<4).map { RoadmapTask(title: "task \($0) with a clause that wraps",
                                            done: $0 % 2 == 0) } : nil
            phases.append(RoadmapPhase(
                title: "Phase \(i): a title of the length this roadmap actually carries, recording what shipped",
                status: status,
                note: "decision history: what the sample showed, which mechanism was confirmed, and what was traded away to get there",
                milestone: nil, tasks: tasks))
        }
        return RoadmapPreview(phases: phases, passed: 7, total: 9, failing: [],
                              milestones: [RoadmapMilestone(title: "Ship publicly",
                                                            why: nil, status: "now", due: nil,
                                                            phases_done: 1, phases_total: 2)],
                              next: "Finish the thing (supports Ship publicly).")
    }

    private func mountPass<V: View>(_ view: V) -> TimeInterval {
        let t = Date()
        let hosting = NSHostingView(rootView: view)
        hosting.frame = NSRect(x: 0, y: 0, width: 560, height: 700)
        let win = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                           backing: .buffered, defer: false)
        win.contentView = hosting
        defer { win.contentView = nil }
        hosting.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.05))  // .task applies preview
        hosting.layoutSubtreeIfNeeded()
        return Date().timeIntervalSince(t)
    }

    private func us(_ t: TimeInterval) -> Int { Int((t * 1_000_000).rounded()) }

    func testFullRoadmapVersusGlanceMount() throws {
        // Opt-in (COMMANDEM_PROBES=1): hosts live SwiftUI views, which pollutes
        // the global body-eval counter (the recorded harness limitation).
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the glance mount probe")
        // HONEST RESULT, recorded where the next reader looks: on a healthy
        // machine this measures full=59ms glance=55ms beyond the shared floor
        // -- it CANNOT validate the swap (the field wedge is probabilistic,
        // load- and AX-amplified, never reproducible on demand). The swap's
        // justification is the causal field readout (the deferral moved the
        // wedge with the mount) plus tree size: hundreds of views + lazy
        // scaffold down to ~10 views + one capped document. This probe's
        // real catch was the UNCAPPED glance costing MORE than the lazy full
        // view (116ms) -- the cap to 12 phases is its legacy.
        let fx = Self.fixture()
        let m = CommandemModel()
        var full: [TimeInterval] = [], glance: [TimeInterval] = []
        for _ in 0..<5 {   // interleaved
            full.append(mountPass(RoadmapView(project: "probe", model: m,
                                              onClose: {}, preview: fx)))
            glance.append(mountPass(RoadmapGlanceView(project: "probe", model: m,
                                                      onClose: {}, onOpenFull: {},
                                                      preview: fx)))
        }
        let fm = full.sorted()[full.count / 2], gm = glance.sorted()[glance.count / 2]
        // The 0.05s runloop spin is a fixed floor in both arms; subtract it so
        // the ratio reflects build+layout, not the shared sleep.
        let floorUs = 50_000
        print("glance-probe: FULL RoadmapView mount median=\(us(fm))us reps=\(full.sorted().map(us))")
        print("glance-probe: GLANCE mount           median=\(us(gm))us reps=\(glance.sorted().map(us))")
        print("glance-probe: build+layout beyond floor: full=\(us(fm) - floorUs)us glance=\(max(0, us(gm) - floorUs))us "
              + "-> \(String(format: "%.1f", Double(us(fm) - floorUs) / Double(max(1, us(gm) - floorUs))))x")
        XCTAssertLessThan(full.min()!, 30.0, "full mount ran away")
    }
}

/// Contracts for the ACTIONABLE glance (2026-08-19). The glance became a
/// control surface without mounting a single view: pills and task glyphs are
/// link runs, which are attributes and therefore free.
final class RoadmapGlanceDocTests: XCTestCase {

    private func phase(_ t: String, _ s: String, tasks: [RoadmapTask]? = nil) -> RoadmapPhase {
        RoadmapPhase(title: t, status: s, note: nil, milestone: nil, tasks: tasks)
    }

    private func links(_ a: NSAttributedString) -> [URL] {
        var out: [URL] = []
        a.enumerateAttribute(.link, in: NSRange(location: 0, length: a.length)) { v, _, _ in
            if let u = v as? URL { out.append(u) }
        }
        return out
    }

    func testEveryPhasePillAndTaskGlyphIsATapTarget() {
        let ps = [phase("first", "now", tasks: [RoadmapTask(title: "a"), RoadmapTask(title: "b")]),
                  phase("second", "next")]
        let doc = RoadmapView.glanceDoc(phases: ps, milestones: [], order: [0, 1],
                                        hiddenOpen: 0, doneCount: 0)
        let urls = links(doc).map(\.absoluteString)
        XCTAssertTrue(urls.contains("commandem://status/0"), "phase 0's pill cycles its status")
        XCTAssertTrue(urls.contains("commandem://status/1"))
        XCTAssertTrue(urls.contains("commandem://task/0/0"), "each task glyph cycles that task")
        XCTAssertTrue(urls.contains("commandem://task/0/1"))
        XCTAssertTrue(urls.contains("commandem://mission/0"), "the number still opens the editor")
    }

    func testTheTaskTITLEIsNotATargetOnlyItsGlyph() {
        // A checkbox-sized target is right for something that writes
        // commandem.toml; linking the whole line would fire on a stray click.
        let doc = RoadmapView.glanceDoc(
            phases: [phase("p", "now", tasks: [RoadmapTask(title: "findable task")])],
            milestones: [], order: [0], hiddenOpen: 0, doneCount: 0)
        var titleLinked = false
        doc.enumerateAttribute(.link, in: NSRange(location: 0, length: doc.length)) { v, r, _ in
            if v != nil, doc.attributedSubstring(from: r).string.contains("findable task") {
                titleLinked = true
            }
        }
        XCTAssertFalse(titleLinked)
    }

    func testEveryMilestoneIsRenderedNeverASilentSubset() {
        // 2026-09-17: the glance rendered milestones.prefix(3), so a roadmap
        // with nine showed three and the owner read it as data loss (twice).
        // Every milestone the manifest defines must appear in the glance.
        let ms = (1...9).map {
            RoadmapMilestone(title: "Milestone \($0) unique-title-\($0)", why: nil, status: "next",
                             due: nil, phases_done: 0, phases_total: 1)
        }
        let doc = RoadmapView.glanceDoc(phases: [phase("p", "now")], milestones: ms,
                                        order: [0], hiddenOpen: 0, doneCount: 0)
        for m in ms {
            XCTAssertTrue(doc.string.contains(m.title), "glance must show \(m.title)")
        }
    }

    func testMilestonesRenderPillsAndProgressBars() {
        let doc = RoadmapView.glanceDoc(
            phases: [phase("p", "now")],
            milestones: [RoadmapMilestone(title: "Ship publicly", why: nil, status: "now",
                                          due: nil, phases_done: 3, phases_total: 5)],
            order: [0], hiddenOpen: 2, doneCount: 7)
        var pills = 0
        var fractions: [CGFloat] = []
        doc.enumerateAttribute(DocDecor.pillAttr, in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            if v is PillDecoration { pills += 1 }
        }
        doc.enumerateAttribute(DocDecor.barAttr, in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            if let b = v as? BarDecoration { fractions.append(b.fraction) }
        }
        // The glance now LEADS with the pulse bar (shipped vs everything), so
        // the milestone bars follow it. This assertion was written when the
        // first bar was the first milestone's, and it correctly caught the
        // change rather than passing blindly -- so it is updated to keep
        // guarding the thing that matters (one bar per milestone, carrying the
        // milestone's own fraction) instead of the position it used to imply.
        XCTAssertEqual(fractions.count, 2,
                       "the leading pulse bar plus one per milestone")
        XCTAssertEqual(fractions.last ?? 0, 0.6, accuracy: 0.001,
                       "the milestone bar still carries 3/5")
        XCTAssertGreaterThanOrEqual(pills, 2, "a pill for the milestone and one per phase")
        XCTAssertTrue(doc.string.contains("+2 more open"), "the cap names what it hid")
        XCTAssertTrue(doc.string.contains("7 done"))
    }

    func testABarFractionIsAlwaysClamped() {
        XCTAssertEqual(BarDecoration(fraction: 5, tint: .systemBlue).fraction, 1)
        XCTAssertEqual(BarDecoration(fraction: -1, tint: .systemBlue).fraction, 0)
    }
}

/// Contracts for the EDITOR document -- the surface whose MOUNT caused the
/// launch freeze, so its action vocabulary must live in attributes forever.
final class RoadmapEditorDocTests: XCTestCase {

    private func phase(_ t: String, _ s: String, note: String? = nil,
                       tasks: [RoadmapTask]? = nil) -> RoadmapPhase {
        RoadmapPhase(title: t, status: s, note: note, milestone: nil, tasks: tasks)
    }
    private func links(_ a: NSAttributedString) -> [String] {
        var out: [String] = []
        a.enumerateAttribute(.link, in: NSRange(location: 0, length: a.length)) { v, _, _ in
            if let u = v as? URL { out.append(u.absoluteString) }
        }
        return out
    }

    func testEveryPerPhaseActionIsReachableFromTheDocument() {
        let doc = RoadmapView.editorDoc(
            phases: [phase("p", "now", tasks: [RoadmapTask(title: "t")])],
            order: [0], selected: nil)
        let urls = Set(links(doc))
        for expected in ["commandem://status/0", "commandem://mission/0", "commandem://up/0",
                         "commandem://down/0", "commandem://rmphase/0",
                         "commandem://task/0/0", "commandem://rmtask/0/0"] {
            XCTAssertTrue(urls.contains(expected), "missing action: \(expected)")
        }
    }

    func testTheEditorDocCapsNotesTheWayTheRowDid() {
        let fat = String(repeating: "n", count: 4000)
        let doc = RoadmapView.editorDoc(phases: [phase("p", "now", note: fat)],
                                        order: [0], selected: nil)
        XCTAssertLessThan(doc.string.count, 1000, "a read cap is not a render cap")
        XCTAssertTrue(doc.string.contains("\u{2026}"), "truncation visible, never silent")
    }

    func testTheSelectedPhaseIsMarkedButStillListed() {
        // The live row is spliced in position by the caller; the document still
        // renders the entry so the list never develops a hole.
        let ps = [phase("a", "now"), phase("b", "next")]
        let doc = RoadmapView.editorDoc(phases: ps, order: [0, 1], selected: 0)
        XCTAssertTrue(doc.string.contains("a") && doc.string.contains("b"))
    }

    func testStatusPillsCarryTheStatusColour() {
        let doc = RoadmapView.editorDoc(phases: [phase("p", "now")], order: [0], selected: nil)
        var found = false
        doc.enumerateAttribute(DocDecor.pillAttr, in: NSRange(location: 0, length: doc.length)) { v, _, _ in
            if let p = v as? PillDecoration, p.fill == NSColor.controlAccentColor { found = true }
        }
        XCTAssertTrue(found, "a 'now' phase's pill is the accent")
    }
}
