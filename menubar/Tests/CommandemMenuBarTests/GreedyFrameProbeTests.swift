import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Why a scrolled region must answer its parent's DEFINITE proposal instead of
/// letting the parent consult its IDEAL height.
///
/// FIELD EVIDENCE (2026-08-19T01:37:26Z, build 1211, EIGHT seconds after
/// launch): STALL 1.1s then HANG 5.5s, `views=none`, `ourTotal=0ms`, and --
/// the line that changed the investigation -- `WEDGE shape(pre): msgs=0
/// painted=0 windowCost=0`. The transcript was EMPTY. The wedge is not content.
///
/// The sample puts one `NSHostingView.beginTransaction` over all 1307 samples
/// with `IsolatedHost` copied INSIDE it, so the recursion is in the WINDOW's
/// own graph -- the one the per-pane isolation deliberately excludes -- and its
/// hot chain is
///
///   ScrollViewLayoutComputer.Engine.sizeThatFits
///     -> LazyLayoutComputer.Engine.sizeThatFits
///       -> ForEachList.applyNodes -> LazyLayoutViewCache.updateItemPhases
///
/// which is the SAME chain, frame for frame, that ChatPaneView's transcript
/// greedy frame was added to stop in 2026-08 (110 samples under RootGeometry).
/// A known class, solved once, unfixed in a second place: the home super-pane's
/// ScrollView had no greedy frame, so its parent asked what height it would
/// LIKE, and answering walks every lazy child.
///
/// This measures the mechanism, so the one-line fix is justified by a number
/// rather than by pattern-matching a stack.
@MainActor
final class GreedyFrameProbeTests: XCTestCase {

    /// A child list shaped like the home overlay's: sections of composed rows
    /// with the nesting depth that makes an ideal-height query expensive.
    private struct Child: View {
        let rows: Int
        var body: some View {
            VStack(alignment: .leading, spacing: 18) {
                ForEach(0..<rows, id: \.self) { i in
                    VStack(alignment: .leading, spacing: 6) {
                        HStack(spacing: 10) {
                            Circle().frame(width: 10, height: 10)
                            Text("project \(i)").font(.callout).bold()
                            Spacer()
                            Text("2m ago").font(.caption2).foregroundStyle(.secondary)
                        }
                        Text("a line of status the row carries, long enough to wrap at a normal width")
                            .font(.caption).foregroundStyle(.secondary)
                        HStack(spacing: 6) {
                            ForEach(0..<3, id: \.self) { t in
                                Text("tag \(t)").font(.caption2)
                                    .padding(.horizontal, 6).padding(.vertical, 2)
                                    .background(Capsule().fill(Color.secondary.opacity(0.15)))
                            }
                        }
                    }
                    .padding(10)
                    .background(RoundedRectangle(cornerRadius: 8).fill(Color.secondary.opacity(0.06)))
                }
            }
            .padding(20)
            .frame(maxWidth: .infinity, alignment: .leading)
        }
    }

    /// The shipped-until-now shape: the scroll view has no frame, so the
    /// parent's `prioritize` consults its ideal length.
    private struct Ideal: View {
        let rows: Int
        var body: some View {
            VStack(spacing: 0) {
                ScrollView { Child(rows: rows) }
                Divider()
                Text("chrome").padding(8)
            }
        }
    }

    /// The fix: a greedy frame answers the definite proposal directly.
    private struct Greedy: View {
        let rows: Int
        var body: some View {
            VStack(spacing: 0) {
                ScrollView { Child(rows: rows) }
                    .frame(maxWidth: .infinity, maxHeight: .infinity)
                Divider()
                Text("chrome").padding(8)
            }
        }
    }

    /// Mount + lay out once, fresh host each rep: the field wedge is a MOUNT
    /// wedge (eight seconds after launch, with no content at all), so the mount
    /// pass is what has to be measured.
    private func mountPass<V: View>(_ view: V) -> TimeInterval {
        let hosting = NSHostingView(rootView: view)
        hosting.frame = NSRect(x: 0, y: 0, width: 900, height: 700)
        let win = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                           backing: .buffered, defer: false)
        win.contentView = hosting
        defer { win.contentView = nil }
        let t = Date()
        hosting.layoutSubtreeIfNeeded()
        return Date().timeIntervalSince(t)
    }

    private func us(_ t: TimeInterval) -> Int { Int((t * 1_000_000).rounded()) }

    func testIdealHeightQueryVersusGreedyFrameOnMount() throws {
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the greedy-frame probe")
        for rows in [20, 60] {
            var ideal: [TimeInterval] = [], greedy: [TimeInterval] = []
            for _ in 0..<5 {   // interleaved
                ideal.append(mountPass(Ideal(rows: rows)))
                greedy.append(mountPass(Greedy(rows: rows)))
            }
            let im = ideal.sorted()[ideal.count / 2], gm = greedy.sorted()[greedy.count / 2]
            print("greedy-probe: rows=\(rows) IDEAL-height median=\(us(im))us  GREEDY median=\(us(gm))us"
                  + "  -> \(String(format: "%.1f", Double(us(im)) / Double(max(1, us(gm)))))x")
        }
    }
}
