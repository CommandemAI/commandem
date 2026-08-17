import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The HEADER-ALIGNMENT probe (phase 171, from the 2026-08-16 symbolized
/// forensics).
///
/// WHY THIS EXISTS, and why it is not the transcript probe next door.
/// The field wedge samples put `explicitAlignment` at the TOP of the frame
/// census -- 1409 occurrences against StackLayout's 1014 -- and the deepest
/// path ends in ~38 consecutive levels of it. The mechanism is readable
/// straight off the frames:
///
///     StackLayout.resize
///       -> ViewDimensions.subscript.getter          "give me your guide"
///       -> LayoutEngineBox/UnaryLayoutEngine/LayoutProxy.explicitAlignment
///       -> protocol witness ... in conformance _HStackLayout
///       -> StackLayout.explicitAlignment
///       -> StackLayout.UnmanagedImplementation.placeChildren(in:)
///
/// i.e. resolving ONE alignment guide on a stack child runs that stack's
/// ENTIRE placement pass, which re-queries its own children's guides. In the
/// same samples the transcript's ScrollView is consulted exactly ONCE, so the
/// dominant cost is NOT the rows the campaign spent five weeks bounding -- it
/// is the pane HEADER's nested stacks.
///
/// The shipped nesting is a CROSS-AXIS MISMATCH:
///     ProjectDetailView   VStack(alignment: .leading, spacing: 0)   (CommandemWindow:3161)
///       ChatPaneView      VStack(spacing: 0)   <- default .center   (CommandemChatPane:212)
///         header          HStack(spacing: Space.sm)                 (CommandemChatPane:218)
///
/// VERIFIED BEFORE MEASURING (the campaign's own rule): the header HStack
/// carries a `Spacer()` and ProjectDetailView's children carry Spacers, so
/// every child FILLS THE WIDTH. With full-width children a cross-axis
/// alignment is visually a no-op, which is what makes the variants below
/// candidates at all rather than appearance changes.
///
/// It prints `header-align-probe:` lines for A/B use and asserts only a loose
/// tripwire, exactly like LayoutDepthProbeTests -- machine variance must never
/// flake a local run.
@MainActor
final class HeaderAlignmentProbeTests: XCTestCase {

    /// The header's real leaf mix, reproduced: glyph + title + agent tag +
    /// a run of icon buttons + a session id + a status dot, with the Spacer
    /// that makes it full width. `labelStyle` picks the Button-label shape so
    /// the Label-vs-HStack question is measured, not argued.
    @ViewBuilder
    private func header(labelStyle: LabelShape, buttons: Int = 6) -> some View {
        HStack(spacing: 8) {
            Image(systemName: "bubble.left.and.bubble.right")
                .font(.caption).foregroundStyle(.secondary)
            Text("commandem")
                .font(.callout.weight(.semibold))
                .lineLimit(1).truncationMode(.tail)
            Text("codex").font(.caption2)
            Spacer()
            ForEach(0..<buttons, id: \.self) { i in
                Button {
                } label: {
                    switch labelStyle {
                    case .label:
                        Label("\(i)", systemImage: "doc.text.magnifyingglass")
                            .font(.caption)
                    case .hstack:
                        HStack(spacing: 8) {
                            Image(systemName: "doc.text.magnifyingglass")
                            Text("\(i)")
                        }
                        .font(.caption)
                    }
                }
            }
            Text("a1b2c3d4")
                .font(.caption.monospaced())
                .foregroundStyle(.secondary)
            Circle().fill(Color.green).frame(width: 8, height: 8)
        }
        .padding(8)
    }

    enum LabelShape { case label, hstack }

    /// Filler standing in for the transcript + composer below the header, so
    /// the outer stack has the same child count and the header is not the only
    /// thing being placed.
    @ViewBuilder private var paneBody: some View {
        VStack(spacing: 0) {
            ForEach(0..<8, id: \.self) { i in
                HStack {
                    Text("row \(i) content that participates in placement")
                        .font(.caption)
                    Spacer()
                }
                .padding(.horizontal, 8)
            }
        }
        .frame(maxWidth: .infinity, maxHeight: .infinity)
    }

    /// The four structural variants under test.
    private enum Variant: String, CaseIterable {
        /// SHIPPED: outer .leading, inner .center (the cross-axis mismatch).
        case shippedMismatch = "V0 shipped .leading>.center"
        /// Inner stack's alignment MATCHED to the outer's.
        case matchedLeading = "V1 matched .leading>.leading"
        /// One VStack level COLLAPSED -- the inner stack removed entirely.
        case collapsed = "V2 collapsed (one VStack)"
        /// Outer switched to the inner's alignment (the other way to match).
        case matchedCenter = "V3 matched .center>.center"
    }

    @ViewBuilder
    private func root(_ v: Variant, labelStyle: LabelShape, buttons: Int = 6) -> some View {
        switch v {
        case .shippedMismatch:
            VStack(alignment: .leading, spacing: 0) {
                VStack(spacing: 0) {
                    Color.clear.frame(width: 0, height: 0)
                    header(labelStyle: labelStyle, buttons: buttons)
                    paneBody
                }
            }
        case .matchedLeading:
            VStack(alignment: .leading, spacing: 0) {
                VStack(alignment: .leading, spacing: 0) {
                    Color.clear.frame(width: 0, height: 0)
                    header(labelStyle: labelStyle, buttons: buttons)
                    paneBody
                }
            }
        case .collapsed:
            VStack(alignment: .leading, spacing: 0) {
                Color.clear.frame(width: 0, height: 0)
                header(labelStyle: labelStyle, buttons: buttons)
                paneBody
            }
        case .matchedCenter:
            VStack(spacing: 0) {
                VStack(spacing: 0) {
                    Color.clear.frame(width: 0, height: 0)
                    header(labelStyle: labelStyle, buttons: buttons)
                    paneBody
                }
            }
        }
    }

    /// Lay a variant out cold, then re-propose it at a run of widths. WIDTH
    /// RE-PROPOSAL is the operation the wedge multiplies (a split drag, a
    /// window resize, a pane mount), and it is where guide resolution is paid
    /// again, so it -- not the cold pass -- is the number that matters.
    private func measure(_ v: Variant, labelStyle: LabelShape, buttons: Int = 6,
                         widths: [Int]) -> (cold: TimeInterval, relayout: [TimeInterval]) {
        let hosting = NSHostingView(rootView: AnyView(root(v, labelStyle: labelStyle, buttons: buttons)))
        hosting.frame = NSRect(x: 0, y: 0, width: 900, height: 700)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.contentView = hosting
        // Detach on exit: a leaked live hierarchy keeps rendering into later
        // tests and corrupted the shared body-eval counter once. close() is
        // NOT used -- it segfaulted (signal 11) in the test host.
        defer { window.contentView = nil }
        let t0 = Date()
        hosting.layoutSubtreeIfNeeded()
        let cold = Date().timeIntervalSince(t0)
        var rl: [TimeInterval] = []
        for w in widths {
            hosting.frame = NSRect(x: 0, y: 0, width: CGFloat(w), height: 700)
            let t = Date()
            hosting.layoutSubtreeIfNeeded()
            rl.append(Date().timeIntervalSince(t))
        }
        return (cold, rl)
    }

    private func us(_ t: TimeInterval) -> Int { Int((t * 1_000_000).rounded()) }

    /// THE STRUCTURAL A/B: does matching or collapsing the stacks change the
    /// layout cost? Variants are INTERLEAVED across reps so machine drift
    /// cannot be read as an effect -- the same discipline the wedge-rate arms
    /// use.
    func testStructuralVariants() throws {
        let widths = Array(stride(from: 600, through: 880, by: 20))
        var totals: [Variant: [TimeInterval]] = [:]
        for _ in 0..<5 {
            for v in Variant.allCases {
                let r = measure(v, labelStyle: .hstack, widths: widths)
                totals[v, default: []].append(r.relayout.reduce(0, +))
            }
        }
        for v in Variant.allCases {
            let s = totals[v]!.sorted()
            let median = s[s.count / 2]
            print("header-align-probe: \(v.rawValue) relayout-total median=\(us(median))us "
                  + "over \(widths.count) widths, reps=\(s.map(us))")
        }
        // Tripwire only: a header re-proposal run measured in whole seconds is
        // the freeze class itself.
        for (v, ts) in totals {
            XCTAssertLessThan(ts.min()!, 5.0, "\(v.rawValue) re-proposal ran away")
        }
    }

    /// THE LEAF A/B: Label-in-Button vs an explicit HStack of the same two
    /// leaves. Pins the coordinator's shipped edit with a number instead of a
    /// mechanism story.
    func testLabelVersusHStackButtonLabel() throws {
        let widths = Array(stride(from: 600, through: 880, by: 20))
        var label: [TimeInterval] = []
        var hstack: [TimeInterval] = []
        for _ in 0..<5 {
            label.append(measure(.shippedMismatch, labelStyle: .label, widths: widths)
                            .relayout.reduce(0, +))
            hstack.append(measure(.shippedMismatch, labelStyle: .hstack, widths: widths)
                            .relayout.reduce(0, +))
        }
        let lm = label.sorted()[label.count / 2]
        let hm = hstack.sorted()[hstack.count / 2]
        print("header-align-probe: BUTTON LABEL shape -- Label median=\(us(lm))us "
              + "HStack median=\(us(hm))us (6 buttons, \(widths.count) widths)")
        XCTAssertLessThan(min(lm, hm), 5.0, "button-label re-proposal ran away")
    }

    /// REAL SCALE. The probe above uses SIX Label buttons, but the shipped
    /// chat-pane header carried exactly ONE. Six exaggerates the benefit of the
    /// Label->HStack edit sixfold, so the honest number for what actually
    /// shipped is measured here separately. Reported so the edit is not
    /// oversold -- the campaign's failure mode has been confident numbers that
    /// did not survive a re-count.
    func testLabelVersusHStackAtRealHeaderScale() throws {
        let widths = Array(stride(from: 600, through: 880, by: 20))
        for n in [1, 6] {
            var label: [TimeInterval] = []
            var hstack: [TimeInterval] = []
            for _ in 0..<5 {
                label.append(measure(.shippedMismatch, labelStyle: .label, buttons: n,
                                     widths: widths).relayout.reduce(0, +))
                hstack.append(measure(.shippedMismatch, labelStyle: .hstack, buttons: n,
                                      widths: widths).relayout.reduce(0, +))
            }
            let lm = label.sorted()[label.count / 2]
            let hm = hstack.sorted()[hstack.count / 2]
            let delta = lm > 0 ? Int(((lm - hm) / lm * 100).rounded()) : 0
            print("header-align-probe: buttons=\(n) Label=\(us(lm))us HStack=\(us(hm))us delta=\(delta)%")
        }
    }

    /// APPEARANCE CHECK, because "visually identical by construction" is a
    /// claim and not a measurement. `Label` applies the system icon/title
    /// spacing and its own alignment; an explicit `HStack(spacing: 3)` does
    /// not. Render both at the header's font and compare fitting sizes, so any
    /// pixel difference is REPORTED rather than discovered by the owner.
    func testLabelVersusHStackFittingSize() throws {
        func size(_ v: some View) -> CGSize {
            let h = NSHostingView(rootView: v)
            return h.fittingSize
        }
        let labelSize = size(
            Label("3", systemImage: "doc.text.magnifyingglass").font(.caption))
        for sp in [3.0, 6.0, 7.0, 8.0] {
            let c = size(HStack(spacing: sp) {
                Image(systemName: "doc.text.magnifyingglass")
                Text("3")
            }.font(.caption))
            print("header-align-probe: SPACING \(sp) -> \(c.width)x\(c.height) (Label \(labelSize.width))")
        }
        let hstackSize = size(
            HStack(spacing: 8) {
                Image(systemName: "doc.text.magnifyingglass")
                Text("3")
            }.font(.caption))
        let dw = hstackSize.width - labelSize.width
        let dh = hstackSize.height - labelSize.height
        print("header-align-probe: FITTING Label=\(labelSize.width)x\(labelSize.height) "
              + "HStack=\(hstackSize.width)x\(hstackSize.height) delta=\(dw)x\(dh)")
        // The shipped spacing must stay pixel-identical to the Label it
        // replaced. If a future font/metric change breaks that, this fails
        // instead of silently shifting visible chrome.
        XCTAssertEqual(hstackSize.width, labelSize.width, accuracy: 0.5,
                       "the header button no longer matches the Label it replaced")
        XCTAssertEqual(hstackSize.height, labelSize.height, accuracy: 0.5)
    }
}
