import SwiftUI

/// AX-REDUCE: opt the HOT PANES' CONTENT out of the accessibility tree, keeping
/// exactly one named, findable element per pane (phase 170, experiment A).
///
/// WHY THIS EXISTS, and what it is testing. The campaign's one surviving
/// finding is that the wedge reproduces ONLY while an accessibility client is
/// attached (11/12 with, 0/3 without). Element COUNT is already refuted (the
/// whole window is 208 elements; `.combine` on rows measured 3/3 vs 3/3). The
/// surviving mechanism is that in accessibility-enabled mode SwiftUI can no
/// longer SKIP exact geometry resolution -- it must be able to report a true
/// frame for every exposed element -- which is why `explicitAlignment` /
/// `sizeThatFits` dominate every sample while content and renderer knobs were
/// all inert. So the lever under test is reducing WHAT MUST BE RESOLVED, not
/// how many elements exist or which widget draws them.
///
/// `.accessibilityElement(children: .ignore)` is the strongest available form
/// of that: the subtree stops being individually exposed, so its per-child
/// geometry no longer has to be resolvable.
///
/// DIAGNOSTIC FIRST, PRODUCT SECOND -- deliberately env-gated and OFF by
/// default. If wedges stop, the mechanism is confirmed beyond argument and the
/// shippable form is a DISCLOSED preference with the trade stated in the UI. If
/// wedges do NOT stop, accessibility is off the hook as a field driver and this
/// file should be deleted rather than shipped. It must never become a silent
/// default: a screen-reader user losing per-row navigation is a real cost that
/// has to be chosen, not inflicted.
///
/// THE FLOOR THIS KEEPS, in every case: each pane stays FINDABLE and NAMED.
/// `children: .ignore` without a label would make a surface anonymous, which is
/// strictly worse than slow -- so `axReduced` requires one.
enum AXReduce {
    /// COMMANDEM_AX_REDUCE=1. Read once; this is consulted from render paths.
    static let enabled: Bool =
        ProcessInfo.processInfo.commandemEnv("AX_REDUCE") == "1"
}

extension View {
    /// Collapse this subtree to ONE labelled accessibility element when
    /// AX-reduce is armed; otherwise return the view completely unchanged, so
    /// the default build has no behavior change at all (not even a wrapper).
    ///
    /// `label` is required by design -- see the floor note on `AXReduce`.
    @ViewBuilder
    func axReduced(_ label: String) -> some View {
        if AXReduce.enabled {
            self.accessibilityElement(children: .ignore)
                .accessibilityLabel(label)
        } else {
            self
        }
    }
}
