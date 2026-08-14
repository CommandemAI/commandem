import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

// THE COMPOSER LAYOUT PROBE (field wedge 42, 2026-08-14 12:20Z -- the leaf
// the sub-beacons named). Every prior fixture in this campaign measured
// TRANSCRIPTS and priced the field in milliseconds; this one measures the
// COMPOSER, which the field evidence convicted:
//
//   sub=[tail:0@15.1s doc:0@16.4s composer:0@1.3s card:0@-]
//   -> composer's age advanced 1.3s -> 5.7s in LOCKSTEP with the content
//      graph (1.4s -> 5.8s) while tail/doc stayed frozen at mount ticks.
//
// The sample also says WHICH cost it is NOT: boundingRect/NSStringDrawing
// appear ZERO times (the memo + the at-cap fast path hold, so the 2026-07-15
// "sizeThatFits per keystroke" text-measure cost is genuinely fixed), while
// explicitAlignment appears 1352 times against ~1270 samples. So the wedge
// is ALIGNMENT-GUIDE resolution recursing THROUGH the composer's
// representable (PlatformViewLayoutEngine 133), not text measurement.
//
// What this probe counts is therefore the right thing: how many times the
// composer's sizeThatFits is entered for ONE settle at the owner's
// composition, and how that scales with the width negotiation above it.
@MainActor
final class ComposerLayoutProbeTests: XCTestCase {

    /// The owner's real shape: the composer inside the composer box's VStack,
    /// inside the pane's split (a GeometryReader-driven width), with a
    /// realistic multi-line draft.
    private struct Harness: View {
        let draft: Binding<String>
        @State var fraction = 0.55
        var body: some View {
            DraggableSplit(axis: .horizontal, fraction: $fraction) {
                VStack(spacing: 0) {
                    Spacer(minLength: 0)
                    Divider()
                    VStack(spacing: 0) {
                        ComposerField(text: draft, placeholder: "What's next?",
                                      isEnabled: true, slashCommands: [],
                                      workingDir: "", onSend: {}, onRecall: {},
                                      focusKey: "probe")
                            .padding(.horizontal, 10)
                            .padding(.top, 8)
                            .padding(.bottom, 4)
                        Divider().opacity(0.6)
                        HStack(spacing: 6) {
                            Text("+"); Text("mic"); Spacer(); Text("Send")
                        }
                        .padding(.horizontal, 10)
                        .padding(.vertical, 6)
                    }
                }
            } second: {
                Text("companion")
            }
        }
    }

    private func settle(_ host: NSView, seconds: TimeInterval = 0.25) {
        RunLoop.main.run(until: Date().addingTimeInterval(seconds))
        host.layoutSubtreeIfNeeded()
    }

    func testComposerMeasureCountAtOwnerComposition() throws {
        // A realistic multi-line draft (the owner types tasks, not words).
        var text = ""
        for i in 0..<8 {
            text += "Line \(i): investigate the wedge and record what the sample actually shows, then fix only what it convicts.\n"
        }
        let draft = Binding.constant(text)

        let hosting = NSHostingView(rootView: Harness(draft: draft))
        hosting.frame = NSRect(x: 0, y: 0, width: 1100, height: 700)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.contentView = hosting
        hosting.layoutSubtreeIfNeeded()
        settle(hosting, seconds: 0.4)

        // MOUNT cost.
        let mount = RenderWatch.SubBeacons.counts[2]
        // A width change -- the split/window resize the field negotiates under.
        let t0 = Date()
        hosting.setFrameSize(NSSize(width: 1040, height: 700))
        hosting.layoutSubtreeIfNeeded()
        settle(hosting, seconds: 0.3)
        let afterWidth = RenderWatch.SubBeacons.counts[2]
        let widthMs = Int(Date().timeIntervalSince(t0) * 1000)

        // A second width change of the SAME magnitude: a converging layout
        // costs about the same again; a non-converging one escalates.
        let t1 = Date()
        hosting.setFrameSize(NSSize(width: 980, height: 700))
        hosting.layoutSubtreeIfNeeded()
        settle(hosting, seconds: 0.3)
        let afterSecond = RenderWatch.SubBeacons.counts[2]
        let secondMs = Int(Date().timeIntervalSince(t1) * 1000)

        print("composer-probe: mount=\(mount) widthPass=\(afterWidth - mount) (\(widthMs)ms) "
              + "secondWidthPass=\(afterSecond - afterWidth) (\(secondMs)ms) "
              + "slowMeasures=\(ComposerField.perfMeasures)")

        // The probe's own contract: it must actually exercise the field.
        XCTAssertGreaterThan(afterSecond, 0,
                             "composer never measured; the probe is blind and its numbers mean nothing")
        // A converging layout does not explode per width change. This bound is
        // deliberately generous (the point is catching an ESCALATION, not
        // pinning an exact count on one machine).
        XCTAssertLessThan(afterSecond - afterWidth, 400, """
            the composer was measured \(afterSecond - afterWidth) times for ONE width \
            change -- that is the non-converging alignment/measurement fan-out \
            the field wedge shows, not a settled layout
            """)
    }
}
