import AppKit
import XCTest
@testable import CommandemMenuBar

/// Mission 658 task 1 ("stuck mid-transcript"): isolates the MECHANISM behind
/// the fallback transcript's automatic follow landing short of the true
/// document bottom, and proves the fix.
///
/// An attempt to reproduce the bug end-to-end at ChatTranscriptView/LazyVStack
/// scale inside a plain `xctest` process (no full app, no window-server
/// contention) was NOT reliable: the SwiftUI lazy-realization timing this bug
/// depends on appears to need real contention/frame-budget pressure that an
/// idle, isolated test process doesn't have -- consistent with the project's
/// own history of intermittent reproduction for this exact bug (design doc:
/// "the original Always failure remains intermittent and unreproduced in this
/// batch", receipt `KLJ0Ft`). The bug WAS reproduced, with real quantified
/// numbers, via the project's sanctioned real-window acceptance script:
///
///   COMMANDEM_AUTOSCROLL_RENDERERS=fallback COMMANDEM_AUTOSCROLL_TRACE_FOLLOW=1 \
///     scripts/verify-chat-autoscroll.sh
///
/// against the pre-fix tree: reading-before origin=1904 bottom=4215 (distance
/// ~2311pt), reading-append origin=2365 bottom=4660 (distance ~2295pt) -- i.e.
/// after the real reassertBottom Task+main-queue pair fired AND a full 0.8s
/// settle, the reader's distance from the true bottom was essentially
/// UNCHANGED. The oracle also threw `TranscriptReaderOracle.Invalid.
/// missingAnchor`: the newest message's row was not realized/tracked at all
/// at that checkpoint. Evidence retained in
/// /tmp/commandem-autoscroll.bz6FqO/captures/autoscroll-verification.json.
///
/// So this file tests the MECHANISM that fix is built on, deterministically:
/// a real NSScrollView + NSView document, with the document's height change
/// scheduled at a controlled real delay (simulating the lazy container's
/// "true height arrives a beat after the first estimate" race). No SwiftUI,
/// no flakiness -- it proves WHY two near-simultaneous reasserts (today's
/// `reassertBottom`) can miss a growth that lands right after them, and that
/// `FallbackScrollConverge`'s bounded, time-spaced schedule does not.
@MainActor
final class FallbackScrollConvergeTests: XCTestCase {

    private func makeScroll(width: CGFloat = 400, height: CGFloat = 300,
                            docHeight: CGFloat = 400) -> (scroll: NSScrollView, doc: NSView) {
        let scroll = NSScrollView(frame: NSRect(x: 0, y: 0, width: width, height: height))
        scroll.hasVerticalScroller = true
        scroll.drawsBackground = false
        let doc = NSView(frame: NSRect(x: 0, y: 0, width: width, height: docHeight))
        scroll.documentView = doc
        return (scroll, doc)
    }

    private func settle(_ seconds: Double) async {
        try? await Task.sleep(nanoseconds: UInt64(seconds * 1_000_000_000))
    }

    /// RED by construction: the pre-fix shape. Two reassert passes fire
    /// immediately (mirroring reassertBottom's Task + main-queue pair, both
    /// essentially synchronous), BEFORE the document grows -- and nothing
    /// re-asserts afterward. This is the structural gap: acting only before a
    /// delayed-but-real growth leaves the reader behind it, by construction.
    func testTwoImmediateReassertsNeverSeeAGrowthThatArrivesAfterThem() async throws {
        let (scroll, doc) = makeScroll(docHeight: 400)
        scroll.contentView.scroll(to: NSPoint(x: 0, y: 0))
        scroll.reflectScrolledClipView(scroll.contentView)

        FallbackScrollConverge.reassertPass(scroll)
        FallbackScrollConverge.reassertPass(scroll)
        XCTAssertTrue(FallbackScrollConverge.isAtBottom(scroll),
            "Sanity: with no growth yet, two reasserts against a short document should already " +
            "reach its (short) bottom.")

        // The document grows AFTER both calls -- the real race (a settled
        // lazy region reports its true height a beat later than the first
        // follow request).
        doc.frame.size.height = 2000

        XCTAssertFalse(FallbackScrollConverge.isAtBottom(scroll),
            "After the document grows with no further reassert, the reader is short of the " +
            "new true bottom -- the 'stuck mid-transcript' gap two early-fired calls cannot close.")
    }

    /// GREEN: the fix. The SAME delayed growth, but driven through the
    /// bounded, time-spaced schedule -- a later pass lands after the growth
    /// and corrects the position.
    func testBoundedScheduleConvergesAfterADelayedGrowth() async throws {
        let (scroll, doc) = makeScroll(docHeight: 400)
        scroll.contentView.scroll(to: NSPoint(x: 0, y: 0))
        scroll.reflectScrolledClipView(scroll.contentView)
        let handle = FallbackScrollHandle()
        handle.scroll = scroll

        // The document grows 80ms after the trigger -- inside the schedule's
        // window (reassertDelays reaches 400ms), so a later scheduled pass
        // sees the grown height.
        DispatchQueue.main.asyncAfter(deadline: .now() + 0.08) {
            doc.frame.size.height = 2000
        }
        FallbackScrollConverge.schedule(handle) { true }

        await settle(0.6)
        XCTAssertTrue(FallbackScrollConverge.isAtBottom(scroll),
            "The bounded re-assert schedule must converge on the true bottom even when the " +
            "document grows mid-schedule -- Mission 658 task 1's fix.")
    }

    /// The schedule must still honor the SAME delivery-time contract
    /// `DeferredChatFollow` already holds (task 2): a preference that reads
    /// as not-deliverable (e.g. Never, switched mid-flight) must leave the
    /// scroll position untouched at every pass, not just the first.
    func testScheduleNeverMovesScrollWhenNotDeliverable() async throws {
        let (scroll, _) = makeScroll(docHeight: 2000)
        scroll.contentView.scroll(to: NSPoint(x: 0, y: 0))
        scroll.reflectScrolledClipView(scroll.contentView)
        let handle = FallbackScrollHandle()
        handle.scroll = scroll
        let before = scroll.contentView.bounds.origin

        FallbackScrollConverge.schedule(handle) { false }

        await settle(0.6)
        XCTAssertEqual(scroll.contentView.bounds.origin, before,
            "A schedule gated by isDeliverable=false must never move the scroll position -- " +
            "the Never-switch contract carried over to the new mechanism.")
    }

    /// A handle that never resolves a scroll view (e.g. the probe hasn't
    /// mounted yet) must not crash and must simply do nothing.
    func testScheduleToleratesAnUnresolvedHandle() async {
        let handle = FallbackScrollHandle()
        FallbackScrollConverge.schedule(handle) { true }
        await settle(0.5)
        // No assertion beyond "did not crash" -- the handle's scroll is nil
        // throughout, so every pass's guard should simply no-op.
    }

    func testReassertPassReachesExactBottomWithinSlack() {
        let (scroll, _) = makeScroll(height: 300, docHeight: 1300)
        XCTAssertFalse(FallbackScrollConverge.isAtBottom(scroll))
        FallbackScrollConverge.reassertPass(scroll)
        XCTAssertTrue(FallbackScrollConverge.isAtBottom(scroll))
        XCTAssertEqual(scroll.contentView.bounds.minY, 1000, accuracy: 0.5)
    }

    func testIsAtBottomHonorsSlack() {
        let (scroll, _) = makeScroll(height: 300, docHeight: 320)
        XCTAssertTrue(FallbackScrollConverge.isAtBottom(scroll),
            "A document only slightly taller than the viewport is within the default 24pt slack.")
    }
}
