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
    var counter: Counter = .content

    final class ProbeView: NSView {}
    func makeNSView(context: Context) -> ProbeView { ProbeView() }
    func updateNSView(_ v: ProbeView, context: Context) {}
    func sizeThatFits(_ proposal: ProposedViewSize, nsView: ProbeView,
                      context: Context) -> CGSize? {
        RenderWatch.GraphBeacons.tick(counter)
        return .zero
    }
}
