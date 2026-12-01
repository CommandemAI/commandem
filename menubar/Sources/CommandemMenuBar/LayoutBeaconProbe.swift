import AppKit
import SwiftUI

// LayoutBeaconProbe: a zero-size, zero-cost platform leaf whose only job is
// to tick RenderWatch.LayoutPassBeacon once per width/height PROPOSAL -- the
// in-content layout-pass signal for surfaces that have no natural
// NSViewRepresentable of their own (TranscriptDoc/DiffDoc/ComposerField tick
// from their real sizeThatFits; a pure-SwiftUI region gets this probe as a
// `.background`).
//
// Why it must sit INSIDE the scroll content (the convergence-probe lesson,
// learned blind-first): a scroll container's OUTER frame is constant, so a
// probe outside the content is never re-proposed and reads +0 forever. The
// 08:10Z field wedge exposed exactly that as a coverage gap -- pane=
// detail:Roadmap (the split default since phase 167) had NO beacon site, so
// layout=+0/s could not distinguish pure starvation from roadmap layout
// iteration. Attach: `.background(LayoutBeaconProbe())` on the content
// inside the pane's ScrollView.
struct LayoutBeaconProbe: NSViewRepresentable {
    /// Which counter this site feeds. `.content` = a pane host's own graph
    /// (the layout= wedge-line field); `.window` = the WINDOW's graph --
    /// sidebar/chrome/split (winlayout=). Field wedge 38 (08:45Z, scroll,
    /// unsaturated) proved the two must be separate: the pane beacons read
    /// +0 while the sample showed a 1100-frame stack re-layout, because the
    /// IsolatedHost split keeps window-graph passes out of the pane graphs
    /// entirely -- the wedge was in the one graph with no site.
    /// Which GRAPH this site reports for. The process runs SEVERAL
    /// independent SwiftUI graphs, and a layout storm in any one of them
    /// wedges main while every other graph's counter reads zero -- the
    /// 10:27Z double negative (layout=+0 winlayout=+0 during a 1000-sample
    /// stack storm) is exactly that: the wedge ran in a graph with no site.
    /// The enumeration below is the whole process, so all-zeros can never
    /// happen again:
    ///   content  -- a detail pane's IsolatedHost graph (per-pane)
    ///   window   -- the main window content graph (sidebar + split)
    ///   titlebar -- the THREE NSTitlebarAccessory hosts (own graphs each;
    ///               their keyed rootViews carry stream-tick inputs)
    ///   sidebar  -- the sidebar subtree specifically (same host as window,
    ///               different subtree: a sidebar-only storm never reaches
    ///               the split-background window probe)
    ///   tray     -- the MenuBarExtra label/menu graph
    enum Counter: String { case content, window, titlebar, sidebar, tray }

    /// SUB-REGIONS of the content graph (field wedge 41 convicted the content
    /// graph by the age rule: content:0@1.7s aging in step with the wedge
    /// while every other graph sat stale at 17-22s). The graph is named; the
    /// leaf is not, because a release build inlines our view bodies and the
    /// tree is pure layout machinery (explicitAlignment 261 -- the alignment
    /// recursion class). Same count@age semantics, one level down, so the
    /// next wedge names the sub-region instead of the graph. Rolls up into
    /// `content` so the graphs= field is unchanged.
    /// Leaves plus the STRUCTURAL levels between the pane root and them
    /// (field wedge 43: content was the stuck graph, yet NO leaf showed
    /// entries>exits -- every instrumented leaf entered and RETURNED, so the
    /// ~1350-frame alignment recursion lives in the scaffolding itself).
    /// split = DraggableSplit's GeometryReader/HStack level, paneRoot = the
    /// chat pane's own VStack chain, scroll = the transcript's ScrollView
    /// container.
    /// sidebar / home added 2026-08-19. The launch wedge that day put ALL 1307
    /// samples under ONE NSHostingView transaction with `IsolatedHost` copied
    /// inside it -- i.e. the recursion was in the WINDOW's own graph, the one
    /// the per-pane isolation deliberately excludes -- and its hot chain was
    /// ScrollViewLayoutComputer -> LazyLayoutComputer -> ForEachList.applyNodes.
    /// The window graph has exactly two big scrolled row-stacks, the sidebar's
    /// project List and the home super-pane, and NOTHING in the telemetry could
    /// say which. A synthetic reproduction failed to discriminate them (the
    /// greedy-frame probe came back 1.0x), so the honest move is the one this
    /// campaign was built on: ship the instrument that names the region and let
    /// the next wedge answer, rather than guess and call it a fix.
    enum SubRegion: String, CaseIterable {
        case tail, doc, composer, card, split, paneRoot, scroll, sidebar, home, companion
    }
    @Environment(\.renderContext) private var renderContext
    var counter: Counter = .content

    final class ProbeView: NSView {}
    func makeNSView(context: Context) -> ProbeView { ProbeView() }
    func updateNSView(_ v: ProbeView, context: Context) {}
    /// Optional sub-region label; when set, the probe reports BOTH the graph
    /// counter and the content sub-region counter.
    var sub: SubRegion?

    func sizeThatFits(_ proposal: ProposedViewSize, nsView: ProbeView,
                      context: Context) -> CGSize? {
        RenderWatch.recordLayout(renderContext)
        RenderWatch.GraphBeacons.tick(counter)
        if let sub {
            RenderWatch.SubBeacons.tick(sub)
            RenderWatch.SubBeacons.done(sub) // a probe leaf returns immediately
        }
        return .zero
    }
}
