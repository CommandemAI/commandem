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

    private static func fixture() -> RoadmapPreview {
        var phases: [RoadmapPhase] = []
        for i in 0..<190 {
            let status = i < 140 ? "done" : (i < 158 ? "now" : (i < 184 ? "next" : "later"))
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
