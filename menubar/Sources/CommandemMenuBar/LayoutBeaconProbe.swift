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
    final class ProbeView: NSView {}
    func makeNSView(context: Context) -> ProbeView { ProbeView() }
    func updateNSView(_ v: ProbeView, context: Context) {}
    func sizeThatFits(_ proposal: ProposedViewSize, nsView: ProbeView,
                      context: Context) -> CGSize? {
        RenderWatch.LayoutPassBeacon.tick()
        return .zero
    }
}
