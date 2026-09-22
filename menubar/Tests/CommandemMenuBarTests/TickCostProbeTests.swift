import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// What does ONE published change cost the chat pane?
///
/// This is the probe the 2026-08-19 finding calls for, and it deliberately
/// measures something the existing ChatPaneProbe does not.
///
/// Every field freeze sample enters through GraphHost.flushTransactions ->
/// runTransaction -> Subgraph::update: a PUBLISHED state change driving a full
/// re-layout. So the freezes are tick-driven, and scrolling is merely when you
/// notice them. ChatPaneProbe measures SCROLL cost over the SwiftUI transcript
/// under a synthetic chrome of raw Pickers -- neither of which the owner runs
/// (appkitChat=1 means a TextKit document, and the real chrome already uses
/// DeferredMenu). Its numbers are true and transfer to nobody.
///
/// The question that decides the next move is therefore: when a tick lands,
/// how much layout does it cause, and does the TRANSCRIPT RENDERER change that
/// answer? If the AppKit document already makes a tick cheap, the fix is to
/// reduce what ticks invalidate. If a tick is expensive under BOTH renderers,
/// the cost is the surrounding SwiftUI layout and the AppKit chrome port is
/// justified on evidence.
@MainActor
final class TickCostProbeTests: XCTestCase {

    /// Field-shaped transcript: mostly short turns with periodic heavy
    /// markdown, the mix the soak seeds.
    private static func chat(_ n: Int) -> CommandemChat {
        let c = CommandemChat()
        c.messages = (0..<n).map { i in
            var t = "turn \(i): "
            if i % 4 == 0 {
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

    /// A tick, as the app experiences one: a published change lands, SwiftUI
    /// runs a transaction, and the host re-lays-out. Measured as the layout
    /// time attributable to the change, which is what a wedge is made of.
    private func tickPass<V: View>(_ make: @escaping (Int) -> V, ticks: Int) -> TimeInterval {
        let hosting = NSHostingView(rootView: AnyView(make(0)))
        hosting.frame = NSRect(x: 0, y: 0, width: 760, height: 560)
        let win = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                           backing: .buffered, defer: false)
        win.contentView = hosting
        defer { win.contentView = nil }
        hosting.layoutSubtreeIfNeeded()

        var total: TimeInterval = 0
        for i in 1...ticks {
            // Re-assigning rootView is the closest honest analogue of a
            // published change reaching this subtree: SwiftUI diffs and
            // re-lays-out, which is exactly the transaction the field samples
            // enter through.
            hosting.rootView = AnyView(make(i))
            let t = Date()
            hosting.layoutSubtreeIfNeeded()
            total += Date().timeIntervalSince(t)
        }
        return total
    }

    private func us(_ t: TimeInterval) -> Int { Int((t * 1_000_000).rounded()) }

    /// THE DECIDING MEASUREMENT. Same tick load, three compositions:
    /// the AppKit document alone, the SwiftUI transcript alone, and the
    /// document under the real chrome shape.
    func testWhatATickCostsUnderEachRenderer() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the tick-cost probe")
        let c = Self.chat(120)
        let ticks = 40

        // Interleaved reps, per the rule this session already paid to learn:
        // a sequential A-then-B split lets machine drift land on the arm
        // boundary.
        var doc: [TimeInterval] = [], swiftui: [TimeInterval] = [], docChrome: [TimeInterval] = []
        for _ in 0..<3 {
            doc.append(tickPass({ i in
                AppKitTranscriptView(messages: c.messages, fontSizeName: "100",
                                     fontDesignName: "System", newMarker: nil,
                                     windowBase: c.messages.count,
                                     bubbleColorName: "Blue")
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                    .opacity(i % 2 == 0 ? 1.0 : 0.999)   // force a real diff per tick
            }, ticks: ticks))

            swiftui.append(tickPass({ i in
                ChatTranscriptView(project: "tick-probe", chat: c,
                                   bubbleColorName: "Blue", fontDesignName: "System",
                                   fontSizeName: "100", showAllHistory: true,
                                   expandedTools: [], findScrollTarget: nil,
                                   isResume: false, onShowAllHistory: {},
                                   actions: ChatMessageRowTests.actions(tag: "tickprobe"))
                    .opacity(i % 2 == 0 ? 1.0 : 0.999)
            }, ticks: ticks))

            docChrome.append(tickPass({ i in
                VStack(spacing: 0) {
                    AppKitTranscriptView(messages: c.messages, fontSizeName: "100",
                                         fontDesignName: "System", newMarker: nil,
                                         windowBase: c.messages.count,
                                         bubbleColorName: "Blue")
                        .frame(maxWidth: .infinity, maxHeight: .infinity)
                    Divider()
                    HStack(spacing: 8) {
                        Text("mode").font(.caption)
                        Spacer()
                        Text("\(i) tokens").font(.caption.monospacedDigit())
                        Button("Send") {}
                    }
                    .padding(8)
                }
                .opacity(i % 2 == 0 ? 1.0 : 0.999)
            }, ticks: ticks))
        }

        let d = doc.min() ?? 0, s = swiftui.min() ?? 0, dc = docChrome.min() ?? 0
        print("tick-probe: doc=\(us(d))us swiftui=\(us(s))us doc+chrome=\(us(dc))us "
              + "over \(ticks) ticks x \(c.messages.count) msgs  "
              + "swiftui/doc=\(String(format: "%.1f", d > 0 ? s / d : 0))x "
              + "chrome-tax=\(String(format: "%.1f", d > 0 ? dc / d : 0))x")

        // No pass/fail threshold on purpose: this probe exists to DECIDE
        // between two plans, not to gate a regression. Asserting a number here
        // would invent a bar nobody measured. The one real invariant is that
        // the arms ran.
        XCTAssertGreaterThan(d, 0)
        XCTAssertGreaterThan(s, 0)
    }

    /// THE ROADMAP PANE, per published change.
    ///
    /// Apple's hang report (2026-08-20, 43.9s, main 91% BUSY -- compute-bound,
    /// not blocked) bottoms out in LazyStack.measureEstimates /
    /// placeSubviews / applyNodes over a DynamicViewList. That is lazy-stack
    /// machinery walking a ForEach list, and the roadmap pane mounted beside
    /// chat is the composition that reintroduced lazy stacks to that graph.
    ///
    /// MOUNT cost is the wrong lens for it: the hang happens on re-layout
    /// after a publish, not on first appearance, and the mount probe duly
    /// showed no improvement when the outer container was made non-lazy (that
    /// change was reverted rather than shipped on a hope). This measures what
    /// the report actually points at.
    func testWhatATickCostsForTheRoadmapPaneVersusTheGlance() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the tick-cost probe")
        let missions: [RoadmapMission] = (0..<40).map { i in
            RoadmapMission(title: "Mission \(i): a realistic roadmap title of the length these run to",
                         status: ["now", "next", "later", "done"][i % 4], note: nil,
                         campaign: i % 2 == 0 ? "Ship publicly" : nil,
                         tasks: [RoadmapTask(title: "a", done: true, state: nil),
                                 RoadmapTask(title: "b", done: false, state: nil)])
        }
        let campaigns = [RoadmapCampaign(title: "Ship publicly", why: "the growth channel",
                                           status: "now", due: nil,
                                           missions_done: 3, missions_total: 5)]
        let order = Array(missions.indices.filter { missions[$0].status != "done" })
        let ticks = 30

        var docArm: [TimeInterval] = [], glanceArm: [TimeInterval] = []
        for _ in 0..<3 {
            // The pane's own documents, which is what it now renders.
            docArm.append(tickPass({ i in
                ScrollView {
                    VStack(alignment: .leading, spacing: 8) {
                        DecoratedDocInlineView(
                            text: RoadmapView.campaignsDoc(campaigns: campaigns,
                                                            display: [0], missions: missions))
                        DecoratedDocInlineView(
                            text: RoadmapView.editorDoc(missions: missions, order: order,
                                                        selected: nil))
                    }
                }
                .opacity(i % 2 == 0 ? 1.0 : 0.999)
            }, ticks: ticks))

            glanceArm.append(tickPass({ i in
                ScrollView {
                    DecoratedDocInlineView(
                        text: RoadmapView.glanceDoc(missions: missions, campaigns: campaigns,
                                                    order: Array(order.prefix(12)),
                                                    hiddenOpen: max(0, order.count - 12),
                                                    doneCount: 10))
                }
                .opacity(i % 2 == 0 ? 1.0 : 0.999)
            }, ticks: ticks))
        }
        let d = docArm.min() ?? 0, g = glanceArm.min() ?? 0
        print("tick-probe-roadmap: pane-docs=\(us(d))us glance=\(us(g))us over \(ticks) ticks "
              + "ratio=\(String(format: "%.1f", g > 0 ? d / g : 0))x")
        XCTAssertGreaterThan(d, 0)
    }

    /// THE REAL PANE, per published change -- the decisive arm.
    ///
    /// The documents-only arm above showed the roadmap's CONTENT is cheap
    /// (303us/tick against the glance's 100us), which rules the documents out
    /// as a ~300ms transaction and leaves the pane's own SwiftUI chrome and
    /// its lazy containers as the suspects. This mounts the REAL RoadmapView
    /// and the REAL glance, so the arms include everything the app builds.
    func testWhatATickCostsForTheREALRoadmapPane() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the tick-cost probe")
        let fx = RoadmapGlanceProbeTests.fixture()
        let m = CommandemModel()
        let ticks = 20
        var full: [TimeInterval] = [], glance: [TimeInterval] = []
        for _ in 0..<3 {
            full.append(tickPass({ i in
                RoadmapView(project: "probe", model: m, onClose: {}, preview: fx)
                    .opacity(i % 2 == 0 ? 1.0 : 0.999)
            }, ticks: ticks))
            glance.append(tickPass({ i in
                RoadmapGlanceView(project: "probe", model: m, onClose: {},
                                  onOpenFull: {}, preview: fx)
                    .opacity(i % 2 == 0 ? 1.0 : 0.999)
            }, ticks: ticks))
        }
        let f = full.min() ?? 0, g = glance.min() ?? 0
        print("tick-probe-real: full=\(us(f))us glance=\(us(g))us over \(ticks) ticks "
              + "per-tick full=\(us(f) / ticks)us glance=\(us(g) / ticks)us "
              + "ratio=\(String(format: "%.1f", g > 0 ? f / g : 0))x")
        XCTAssertGreaterThan(f, 0)
    }

    /// WHERE does the pane's 17.5ms/tick go? First cut: does it SCALE with
    /// mission count (per-item work -- documents, lazy lists) or stay FLAT
    /// (fixed chrome -- the Picker, the banners, the panels)? Those are two
    /// very different fixes, and guessing between them is how this session
    /// already lost an evening to the mount probe.
    func testRoadmapTickCostVersusMissionCount() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the tick-cost probe")
        let m = CommandemModel()
        let ticks = 20
        var perTick: [Int: Double] = [:]
        for n in [0, 10, 40, 120] {
            let fx = RoadmapGlanceProbeTests.fixture(phaseCount: n)
            var reps: [TimeInterval] = []
            for _ in 0..<3 {
                reps.append(tickPass({ i in
                    RoadmapView(project: "probe", model: m, onClose: {}, preview: fx)
                        .opacity(i % 2 == 0 ? 1.0 : 0.999)
                }, ticks: ticks))
            }
            let t = reps.min() ?? 0
            perTick[n] = Double(us(t)) / Double(ticks)
            print("tick-scale: missions=\(n) per-tick=\(us(t) / ticks)us total=\(us(t))us")
        }

        // THE PROPERTY THAT MAKES THE FULL PANE THE DEFAULT, asserted rather
        // than admired. Before DocMemo the pane rebuilt its whole attributed
        // string every render: ~4.1ms fixed plus ~71us PER PHASE PER TICK, so
        // the cost grew with the roadmap and a big roadmap wedged. Memoized,
        // the per-tick cost is flat -- measured 2427us at 0 missions and 2685us
        // at 120.
        //
        // A ratio, not an absolute: this runs on whatever machine and load is
        // going, and the question is not "is it fast" but "does it SCALE".
        // A regression that reintroduces per-mission work (a new un-memoized doc
        // site, most likely) shows up here as growth even when the box is slow.
        let base = perTick[0] ?? 0, big = perTick[120] ?? 0
        XCTAssertGreaterThan(base, 0, "probe measured nothing")
        XCTAssertLessThan(big / max(base, 0.001), 2.0,
                          "roadmap per-tick cost must stay FLAT with mission count "
                          + "(0 missions \(Int(base))us -> 120 missions \(Int(big))us). Growth here "
                          + "means a doc site stopped going through DocMemo, which is what made "
                          + "the full pane cheap enough to be the default.")
    }
}
