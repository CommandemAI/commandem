import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// The CONVERGENCE probe (field wedge 35, 2026-08-13 18:57Z -- the first
/// wedge AFTER the creation-echo fix, whose lastReassign instrument proved
/// the wedging transaction contains NO remount).
///
/// Every prior fixture measured WORK (wall time of a mount/flush) and priced
/// the field's 5.5-31s wedges at milliseconds -- a 40-500x gap no fixture
/// closed. The 18:57Z sample suggests why: the flush's drain phase was caught
/// scheduling NEW transactions mid-flush (LazyLayoutViewCache.signalPrefetch
/// -> asyncTransaction -> beginTransaction; AppKitPlatformViewHost.
/// enqueueLayoutInvalidation -> LayoutInvalidator.invalidate ->
/// beginTransaction) and applying LazyLayoutCacheItem.AllItemsPhaseMutation
/// -> propagate_dirty between transactions -- work scheduling more work. If
/// the wedge is a slow-converging (or cycling) flush, the amplifier is
/// ITERATIONS x per-pass cost, and iteration count is SCALE-INDEPENDENT --
/// measurable in a fixture that counts layout passes instead of pricing them.
///
/// So this probe hosts the REAL transcript (real ChatTranscriptView, real
/// CommandemChat.handle replay, the wedge's own captured rows) inside the
/// field's width context (DraggableSplit + a lazy/selectable companion pane +
/// .tint at the host root, per the wedged composition), and counts LAYOUT
/// PROPOSALS reaching a zero-cost platform leaf per runloop slice. Quiescence
/// (consecutive zero-proposal slices) within a few slices = the flush
/// converges at probe scale; sustained proposals = the cycle, reproduced
/// deterministically.
@MainActor
final class ConvergenceProbeTests: XCTestCase {

    // A zero-cost platform leaf: counts the width/height PROPOSALS SwiftUI
    // sends it (one-ish per layout pass of the subtree it backgrounds) and
    // its value updates. Quiescence of `proposals` is the convergence signal.
    final class ProbeNSView: NSView {}
    struct ProposalProbe: NSViewRepresentable {
        nonisolated(unsafe) static var proposals = 0
        nonisolated(unsafe) static var updates = 0
        static func reset() { proposals = 0; updates = 0 }
        func makeNSView(context: Context) -> ProbeNSView { ProbeNSView() }
        func updateNSView(_ v: ProbeNSView, context: Context) { Self.updates += 1 }
        func sizeThatFits(_ proposal: ProposedViewSize, nsView: ProbeNSView,
                          context: Context) -> CGSize? {
            Self.proposals += 1
            return .zero
        }
    }

    // The companion stand-in: lazy container + selectable multiline texts (the
    // two ingredients the samples name -- LazyLayoutViewCache phases and
    // SelectionOverlay/NSTextField invalidations) without RoadmapView's data
    // dependencies.
    @ViewBuilder static func companionPane() -> some View {
        ScrollView {
            LazyVStack(alignment: .leading, spacing: 8) {
                ForEach(0..<30, id: \.self) { i in
                    Text("Phase \(i): a wrapped multi-line title that goes on long enough to wrap at pane width, with detail prose after it to give the row a text body that reflows per width proposal.")
                        .font(.caption)
                        .textSelection(.enabled)
                        .frame(maxWidth: .infinity, alignment: .leading)
                }
            }
            .padding(8)
        }
    }

    /// Runs `slices` runloop slices of `sliceSeconds`, returning per-slice
    /// IN-CONTENT layout-pass counts (TranscriptDocView proposal deltas --
    /// see its sizeThatFits note: the scroll container's outer frame is
    /// constant, so only a counter INSIDE the scroll content sees content
    /// layout passes; an outer .background probe stays silent, which is
    /// exactly how this harness's first version went blind).
    private func measureSlices(_ hosting: NSView, slices: Int = 12,
                               sliceSeconds: TimeInterval = 0.1) -> [Int] {
        var out: [Int] = []
        for _ in 0..<slices {
            let before = TranscriptDocView.proposalCountForTesting
            RunLoop.main.run(until: Date().addingTimeInterval(sliceSeconds))
            hosting.layoutSubtreeIfNeeded()
            out.append(TranscriptDocView.proposalCountForTesting - before)
        }
        return out
    }

    /// Slices from the first mutation until the tail shows `quietRun`
    /// consecutive zero-proposal slices; -1 if it never quiesces.
    static func slicesToQuiescence(_ perSlice: [Int], quietRun: Int = 2) -> Int {
        var zeros = 0
        for (i, p) in perSlice.enumerated() {
            if p == 0 {
                zeros += 1
                if zeros >= quietRun { return i + 1 - quietRun }
            } else {
                zeros = 0
            }
        }
        return -1
    }

    func testFlushConvergenceUnderFieldComposition() throws {
        ProposalProbe.reset()
        let chat = CommandemChat()
        let actions = ChatMessageRowTests.actions(tag: "convergence")
        let transcript = ChatTranscriptView(project: "probe-convergence",
                                            chat: chat,
                                            bubbleColorName: "Blue",
                                            fontDesignName: "System",
                                            fontSizeName: "100",
                                            showAllHistory: false,
                                            expandedTools: [],
                                            findScrollTarget: nil,
                                            isResume: true,
                                            onShowAllHistory: {},
                                            actions: actions)
        // The field composition: transcript | companion behind a DraggableSplit
        // (the pane fan-out context), tinted at the root like the IsolatedHost
        // boundary (arms the NSAppearance-adoption path the samples show).
        struct SplitHost: View {
            let transcript: AnyView
            @State var fraction = 0.55
            var body: some View {
                DraggableSplit(axis: .horizontal, fraction: $fraction) {
                    transcript.background(ProposalProbe())
                } second: {
                    ConvergenceProbeTests.companionPane()
                }
                .tint(Color.blue)
            }
        }
        let hosting = NSHostingView(rootView: SplitHost(transcript: AnyView(transcript)))
        hosting.frame = NSRect(x: 0, y: 0, width: 1100, height: 780)
        let window = NSWindow(contentRect: hosting.frame, styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.contentView = hosting
        hosting.layoutSubtreeIfNeeded()
        RunLoop.main.run(until: Date().addingTimeInterval(0.4))

        func emit(_ obj: [String: Any]) {
            chat.handle(try! JSONSerialization.data(withJSONObject: obj))
        }
        emit(["event": "hello", "schema_version": 1])
        emit(["event": "session", "session_id": "probe-\(UUID().uuidString)"])
        var texts: [String] = []
        for i in 0..<80 { texts.append(Wedge26Rows.light[i % Wedge26Rows.light.count]) }
        texts.append(Wedge26Rows.top724)
        texts.append(Wedge26Rows.top483)
        texts.append(Wedge26Rows.top457)
        texts.append("final user turn before the wedge window")
        texts.append("ack")
        for (i, t) in texts.enumerated() {
            emit(["event": "message", "role": i % 2 == 0 ? "user" : "assistant",
                  "historical": true, "text": t])
        }

        // PHASE A: the replay flush (the transaction the 18:57Z wedge sat in
        // starts this way -- the switch's mount completed, data lands after).
        TranscriptDocView.proposalCountForTesting = 0
        emit(["event": "ready"])
        hosting.layoutSubtreeIfNeeded()
        let flushProposals = TranscriptDocView.proposalCountForTesting
        let a = measureSlices(hosting)
        let aQ = Self.slicesToQuiescence(a)

        // PHASE B: one live message append onto the settled window.
        TranscriptDocView.proposalCountForTesting = 0
        emit(["event": "message", "role": "assistant",
              "text": "one appended live message after settle"])
        hosting.layoutSubtreeIfNeeded()
        let bFlush = TranscriptDocView.proposalCountForTesting
        let b = measureSlices(hosting)
        let bQ = Self.slicesToQuiescence(b)

        // PHASE C: a 1pt width change (the split/scroller reflow trigger).
        TranscriptDocView.proposalCountForTesting = 0
        hosting.setFrameSize(NSSize(width: 1099, height: 780))
        hosting.layoutSubtreeIfNeeded()
        let cFlush = TranscriptDocView.proposalCountForTesting
        let c = measureSlices(hosting)
        let cQ = Self.slicesToQuiescence(c)

        print("layout-probe-convergence: A(replay) flush=\(flushProposals) slices=\(a) q=\(aQ)  " +
              "B(append) flush=\(bFlush) slices=\(b) q=\(bQ)  " +
              "C(width) flush=\(cFlush) slices=\(c) q=\(cQ)")

        // The probe's own contract: the harness must produce SOME in-content
        // layout passes (an all-zero run means the doc never mounted and every
        // conclusion would be vacuous).
        XCTAssertGreaterThan(flushProposals + bFlush + cFlush
                             + a.reduce(0, +) + b.reduce(0, +) + c.reduce(0, +), 0,
                             "doc counter never moved; harness is blind")
        // Deliberately NO pass/fail on quiescence: this probe's output is
        // evidence (printed), interpreted by the campaign record. A -1
        // (never-quiesced) phase is the cycle reproduced; small q values are
        // an honest negative at probe scale.
    }
}
