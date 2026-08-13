import SwiftUI

// The live-value bridge across the IsolatedHost boundary (field-day capture,
// 2026-08-13 16:39Z -- the light-shape wedge class root-caused at last).
//
// THE MECHANISM THE CAPTURE NAMED: the pane content closures freeze a
// CommandemProject VALUE at capture time, so every field the pane displays had
// to live in the IsolatedHost KEY -- and the key therefore carried VOLATILE
// per-publish fields (checkResults, agent phase, bucket, lastCompletion,
// runningPID). Any stream snapshot publish that changed one of them flipped
// the key, and a key flip is a rootView REASSIGN: a full pane REMOUNT --
// tearing down and re-laying the entire detail tree (a Roadmap tab's phase
// rows, a chat window's transcript) inside the publish's own transaction.
// The wedge sample's entry chain is exactly that: closure #2/#4 in
// CommandemStream.runOnce() (the publish) -> window body -> key flip ->
// remount -> seconds of StackLayout recursion. "Why only sometimes": only
// the ticks that changed a keyed field remounted -- agent-heavy days
// changed them constantly.
//
// THE FIX: volatile state crosses the boundary BY REFERENCE instead. The
// window keeps one PaneProjectBox per pane (@Observable, reference-stable),
// writes the freshly resolved project value into it whenever it changes, and
// the pane content reads it through PaneRoot INSIDE the host's own graph. A
// box write re-evaluates one inner body; SwiftUI diffs the tree with
// IDENTITY PRESERVED (@State, scroll positions, the persistent chat pane all
// survive), and the Equatable row boundaries skip everything unchanged. The
// IsolatedHost key then carries pane IDENTITY only (which project, which
// composition) -- it flips on real pane changes, never on a data tick.
//
// The staleness contract this replaces (the old key doc's "a stream tick
// that changes check results still reaches the banners -- as a value") is
// UPGRADED, not weakened: the banners now get every tick's value, live,
// without paying a remount for it.
@Observable
final class PaneProjectBox {
    var project: CommandemProject?
}

struct PaneRoot<Content: View>: View {
    let box: PaneProjectBox
    let initial: CommandemProject
    @ViewBuilder let content: (CommandemProject) -> Content

    /// The value handed to the pane: the box's live value once it has caught
    /// up to THIS pane's identity, the captured initial until then (the first
    /// frame after a project switch, before the window's onChange has run).
    /// Pure + unit-pinned (PaneLiveValueTests).
    static func liveValue(boxed: CommandemProject?,
                          initial: CommandemProject) -> CommandemProject {
        guard let boxed, boxed.name == initial.name else { return initial }
        return boxed
    }

    var body: some View {
        content(Self.liveValue(boxed: box.project, initial: initial))
    }
}
