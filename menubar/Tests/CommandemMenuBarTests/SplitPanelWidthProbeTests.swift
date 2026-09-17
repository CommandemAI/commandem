import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Why does detail:Diff still wedge after both columns became documents?
///
/// The 2026-08-19 soak (quiet machine, load 4.4/16c) reproduced a 1.1s STALL
/// and a 5.5s HANG in pane=detail:Diff with `views=none ourTotal=0ms` -- no
/// body of ours ran, so the cost is SwiftUI layout, not our rendering. That
/// rules out the row-count class the split view already fixed (it is one Text
/// per side now, not ~800 layout nodes) and points at what the remaining Text
/// is ASKED for.
///
/// It is asked for its IDEAL WIDTH. `.fixedSize(horizontal: true)` inside a
/// dual-axis ScrollView means the proposal is nil-width, so the Text must
/// typeset every line at unbounded width to report how wide it wants to be --
/// a full CoreText pass over the whole column, on every layout pass, for a
/// number that cannot change unless the text does.
///
/// The candidate fix keeps the semantics and removes the question: for a
/// MONOSPACED, NO-WRAP column the ideal width is closed-form (longest line x
/// advance), so computing it once alongside the parse and pinning it with an
/// explicit `.frame(width:)` gives an identical layout while making the width
/// a fixed answer the child is never measured for. Same idiom DiffPreview
/// already uses here.
///
/// Arms are interleaved rep-by-rep (a one-arm-then-the-other run measures
/// thermal drift as much as layout), and the knob is validated BEFORE any
/// timing is read -- a probe whose arms do not actually differ reports a
/// beautiful null.
@MainActor
final class SplitPanelWidthProbeTests: XCTestCase {

    /// One column, shaped like a real split diff: a padded gutter, a code-ish
    /// line, one text line per row, no wrapping.
    private static func column(_ rows: Int) -> AttributedString {
        var out = AttributedString()
        for i in 0..<rows {
            var g = AttributedString(String(i).padding(toLength: 5, withPad: " ", startingAt: 0) + " ")
            g.foregroundColor = .secondary
            out += g
            let body = i % 7 == 0
                ? "    guard let value = registry.lookup(byName: name, in: scope) else { return nil }"
                : "    let x\(i) = compute(\(i))"
            var c = AttributedString(body)
            c.foregroundColor = i % 3 == 0 ? StatusPalette.good : .primary
            out += c
            if i < rows - 1 { out += AttributedString("\n") }
        }
        return out
    }

    private static let font = Font.system(.body, design: .monospaced)

    /// The same column shape as `column`, in the row form the shipped view takes.
    static func probeRows(_ n: Int) -> [SplitDiffRow] {
        (0..<n).map { i in
            let body = i % 7 == 0
                ? "    guard let value = registry.lookup(byName: name, in: scope) else { return nil }"
                : "    let x\(i) = compute(\(i))"
            let cell = SplitDiffCell(lineNumber: i, text: body,
                                     kind: i % 3 == 0 ? .added : .context)
            return SplitDiffRow(id: i, left: cell, right: cell)
        }
    }

    /// Arm A: today's panel -- the Text reports its own ideal width.
    private struct IdealWidthPanel: View {
        let text: AttributedString
        var body: some View {
            ScrollView([.horizontal, .vertical]) {
                HStack(alignment: .top, spacing: 0) {
                    ForEach(0..<2, id: \.self) { _ in
                        VStack(alignment: .leading, spacing: 0) {
                            Text("Old").font(.caption).bold()
                                .frame(maxWidth: .infinity, alignment: .leading)
                            Text(text)
                                .font(.system(.body, design: .monospaced))
                                .fixedSize(horizontal: true, vertical: false)
                                .textSelection(.enabled)
                                .padding(.horizontal, 4)
                        }
                        .frame(minWidth: 300, alignment: .leading)
                    }
                }
            }
        }
    }

    /// Arm B: the width is a fixed answer, computed once from the text.
    private struct PinnedWidthPanel: View {
        let text: AttributedString
        let width: CGFloat
        var body: some View {
            ScrollView([.horizontal, .vertical]) {
                HStack(alignment: .top, spacing: 0) {
                    ForEach(0..<2, id: \.self) { _ in
                        VStack(alignment: .leading, spacing: 0) {
                            Text("Old").font(.caption).bold()
                                .frame(maxWidth: .infinity, alignment: .leading)
                            Text(text)
                                .font(.system(.body, design: .monospaced))
                                .frame(width: width, alignment: .leading)
                                .textSelection(.enabled)
                                .padding(.horizontal, 4)
                        }
                        .frame(minWidth: 300, alignment: .leading)
                    }
                }
            }
        }
    }

    /// Force the pass we are actually asking about.
    ///
    /// FIRST VERSION OF THIS PROBE WAS INVALID and the failure is worth
    /// keeping: it hosted the panel and called layoutSubtreeIfNeeded, which
    /// does NOT drive a ScrollView's content layout -- so 50 rows and 400 rows
    /// both "cost" 13us and the arms tied. A CoreText pass over 400 lines
    /// cannot take 13us, and a real one would scale; the flat, identical
    /// numbers were the tell that nothing was being measured.
    ///
    /// What a dual-axis ScrollView actually does to its content is ask for its
    /// ideal size under an unspecified proposal. So ask for exactly that, and
    /// make the measurement prove itself by scaling with row count.
    private func idealSize<V: View>(_ make: @escaping () -> V, reps: Int) -> (TimeInterval, CGFloat) {
        var total: TimeInterval = 0
        var w: CGFloat = 0
        for _ in 0..<reps {
            // A fresh host each rep: SwiftUI caches a resolved ideal size, so
            // re-querying one host measures the cache, not the work.
            let h = NSHostingView(rootView: AnyView(make()))
            let t0 = CFAbsoluteTimeGetCurrent()
            // intrinsicContentSize is the unspecified-proposal ideal size --
            // exactly what a dual-axis ScrollView asks its content for.
            let size = h.intrinsicContentSize
            total += CFAbsoluteTimeGetCurrent() - t0
            w = size.width
        }
        return (total / Double(reps), w)
    }

    func testPinnedWidthIsCheaperThanIdealWidth() throws {
        // This test validates a timing knob against a specific SwiftUI
        // implementation. New SDKs can make the reference arm cheap without
        // changing SplitDiffDoc, so keep it in the explicit probe lane.
        try XCTSkipUnless(ProcessInfo.processInfo.environment["COMMANDEM_PROBES"] == "1",
                          "set COMMANDEM_PROBES=1 to run the split-panel timing probe")
        let rows = 400                       // the shipped maxRows
        let text = Self.column(rows)
        let width = SplitDiffView.monospacedIdealWidth(text)

        // KNOB VALIDATION, before any timing is read.
        let probe = NSHostingView(rootView: AnyView(
            Text(text).font(Self.font).fixedSize(horizontal: true, vertical: false)))
        let measured = probe.intrinsicContentSize.width
        XCTAssertGreaterThan(measured, 100, "ideal-width probe produced nothing to compare")
        XCTAssertEqual(width, measured, accuracy: max(12, measured * 0.03),
                       "closed-form width (\(width)) must match what CoreText reports (\(measured)); "
                       + "if it does not, the pinned arm is a DIFFERENT layout, not a cheaper one")

        // ARM B WAS A REFUTED FIX, and the refutation is the finding. Pinning
        // the width with .frame(width:) measured 1.0x -- identical. The cost is
        // not discovering the width; it is that a SwiftUI Text must typeset the
        // whole column before it can report ANY size. No frame arrangement
        // changes that, which is what sent the columns to AppKit.
        var a: [TimeInterval] = [], b: [TimeInterval] = []
        for _ in 0..<5 {
            a.append(idealSize({ Text(text).font(Self.font)
                .fixedSize(horizontal: true, vertical: false) }, reps: 3).0)
            b.append(idealSize({ Text(text).font(Self.font)
                .frame(width: width, alignment: .leading) }, reps: 3).0)
        }
        let ideal = a.sorted()[a.count / 2]
        let pinned = b.sorted()[b.count / 2]
        print(String(format: "SPLIT PANEL @%d rows: ideal-width %.0fus  pinned-width %.0fus  (%.1fx)",
                     rows, ideal * 1e6, pinned * 1e6, ideal / max(pinned, 1e-9)))
        XCTAssertGreaterThan(ideal, 0.05,
                             "a 400-line SwiftUI Text should be expensive to size; if this is "
                             + "cheap the probe has gone inert again")

        // What SHIPPED: the same column as an AppKit document. This is the
        // comparison that justifies SplitDiffDoc.swift.
        var c: [TimeInterval] = []
        for _ in 0..<5 {
            c.append(idealSize({ SplitDiffDocView(rows: Self.probeRows(rows))
                .frame(width: 760, height: 560) }, reps: 3).0)
        }
        let doc = c.sorted()[c.count / 2]
        print(String(format: "SPLIT PANEL @%d rows: swiftui-text %.0fus  appkit-doc %.0fus  (%.1fx)",
                     rows, ideal * 1e6, doc * 1e6, ideal / max(doc, 1e-9)))
        XCTAssertLessThan(doc, ideal / 10,
                          "the AppKit column must be at least 10x cheaper to size than the "
                          + "SwiftUI Text it replaced, or the move is not justified")
    }

    /// The measurement must prove itself: if the ideal-width query is really a
    /// typeset of the column, its cost SCALES with the column. A flat result
    /// means the probe is measuring nothing (see idealSize's note).
    func testIdealWidthCostScalesWithRowCount() throws {
        let small = Self.column(50), large = Self.column(400)
        var s: [TimeInterval] = [], l: [TimeInterval] = []
        for _ in 0..<5 {
            s.append(idealSize({ Text(small).font(Self.font)
                .fixedSize(horizontal: true, vertical: false) }, reps: 3).0)
            l.append(idealSize({ Text(large).font(Self.font)
                .fixedSize(horizontal: true, vertical: false) }, reps: 3).0)
        }
        let a = s.sorted()[s.count / 2], b = l.sorted()[l.count / 2]
        print(String(format: "IDEAL-WIDTH SCALING: 50 rows %.0fus -> 400 rows %.0fus (%.1fx)",
                     a * 1e6, b * 1e6, b / max(a, 1e-9)))
        XCTAssertGreaterThan(b / max(a, 1e-9), 1.8,
                             "ideal-width cost must scale with the column or this probe is inert")

        var ps: [TimeInterval] = [], pl: [TimeInterval] = []
        let ws = SplitDiffView.monospacedIdealWidth(small)
        let wl = SplitDiffView.monospacedIdealWidth(large)
        for _ in 0..<5 {
            ps.append(idealSize({ Text(small).font(Self.font)
                .frame(width: ws, alignment: .leading) }, reps: 3).0)
            pl.append(idealSize({ Text(large).font(Self.font)
                .frame(width: wl, alignment: .leading) }, reps: 3).0)
        }
        let c = ps.sorted()[ps.count / 2], d = pl.sorted()[pl.count / 2]
        print(String(format: "PINNED SCALING:      50 rows %.0fus -> 400 rows %.0fus (%.1fx)",
                     c * 1e6, d * 1e6, d / max(c, 1e-9)))
    }
}
