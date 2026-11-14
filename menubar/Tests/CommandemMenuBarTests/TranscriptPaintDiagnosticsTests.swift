import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Synthetic owned native fixtures. No provider, subprocess, app activation, private
/// history, preferences writes or support-log writes. Virtual times test the same
/// production tracker, without lengthening any existing acceptance deadline.
@MainActor
final class TranscriptPaintDiagnosticsTests: XCTestCase {
    private final class OwnedWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
    }
    private struct Fixture {
        let window: OwnedWindow
        let scroll: NSScrollView
        let host: NSHostingView<AnyView>
        let initialFrontmost: pid_t?
        func close() {
            // Constrain only activation attributable to this fixture, not a Finder/user change.
            if initialFrontmost != getpid() {
                XCTAssertNotEqual(NSWorkspace.shared.frontmostApplication?.processIdentifier, getpid())
            }
            XCTAssertFalse(window.isKeyWindow); XCTAssertFalse(window.isMainWindow)
            window.orderOut(nil)
            window.contentView = nil
            window.close()
        }
    }
    private func fixture(zeroHeight: Bool) -> Fixture {
        let window = OwnedWindow(contentRect: .init(x: -30000, y: -30000, width: 700, height: 620),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        let scroll = NSScrollView(frame: .init(x: 0, y: 0, width: 700, height: 620))
        let host = NSHostingView(rootView: AnyView(
            TranscriptFragmentHost(messages: [.init(role: "assistant", text: "Owned native visible text")],
                fontSizeName: "Default", fontDesignName: "System")
                .frame(width: 700, height: zeroHeight ? 0 : 180, alignment: .topLeading)))
        host.frame = .init(x: 0, y: 0, width: 700, height: zeroHeight ? 0 : 180)
        scroll.documentView = host
        window.contentView = scroll
        let original = NSWorkspace.shared.frontmostApplication?.processIdentifier
        window.orderBack(nil)
        window.layoutIfNeeded(); host.layoutSubtreeIfNeeded()
        return .init(window: window, scroll: scroll, host: host, initialFrontmost: original)
    }
    private func native(_ view: NSView) -> NSTextView? {
        var queue = [view], index = 0
        while index < queue.count, index < 512 {
            let v = queue[index]; index += 1
            if let text = v as? NSTextView,
               (text.layoutManager as? BubbleLayoutManager)?.transcriptPaintRole == "tail" { return text }
            queue.append(contentsOf: v.subviews.prefix(max(0, 512 - queue.count)))
        }
        return nil
    }
    private func requireNative(_ fixture: Fixture) throws -> NSTextView {
        let end = Date().addingTimeInterval(1)
        while native(fixture.host) == nil, Date() < end {
            fixture.host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date().addingTimeInterval(0.01))
        }
        return try XCTUnwrap(native(fixture.host), "INSTRUMENT_INVALID actual fragment native view absent")
    }
    private func context(_ count: Int = 1) -> TranscriptPaintDiagnostics.Context {
        var result = TranscriptPaintDiagnostics.Context()
        result.modelMessages = count; result.renderedMessages = count
        return result
    }
    func testActualZeroHeightNativeSourceReportsOneEpisodeAndWithdrawsWithoutFalseRecovery() throws {
        let f = fixture(zeroHeight: true); defer { f.close() }
        let text = try requireNative(f)
        // SwiftUI's outer frame(0) did not constrain the representable's own
        // NSTextView geometry. Deliver the RECEIVING state on that actual,
        // already-populated native source, without hiding it or faking a sample.
        let receivedFrame = text.frame, receivedBounds = text.bounds
        text.isVerticallyResizable = false
        text.autoresizingMask = []
        text.setFrameSize(NSSize(width: text.frame.width, height: 0))
        text.setBoundsSize(NSSize(width: text.bounds.width, height: 0))
        print("BLANK_ZERO_NATIVE_GEOMETRY before_frame_h=\(receivedFrame.height) before_bounds_h=\(receivedBounds.height) after_frame_h=\(text.frame.height) after_bounds_h=\(text.bounds.height) visible_h=\(text.visibleRect.height) source_values=\((text.layoutManager as? BubbleLayoutManager)?.transcriptPaintSourceCount ?? -1)")
        XCTAssertGreaterThan(text.textStorage?.length ?? 0, 0, "source was actually installed")
        XCTAssertTrue(text.visibleRect.intersection(text.bounds).isEmpty,
            "INSTRUMENT_INVALID zero-height fixture still has native visible geometry")
        let at = ProcessInfo.processInfo.systemUptime
        let zero = TranscriptPaintNativeSampler.sample(scroll: f.scroll, context: context(), at: at)
        XCTAssertEqual(zero.evidence, .observedNativeGeometryEmpty)
        XCTAssertEqual(zero.geometry.instantiatedTails, 1)
        XCTAssertEqual(zero.geometry.observedSourceValues, 1)
        var tracker = TranscriptPaintDiagnostics.Tracker()
        XCTAssertTrue(tracker.observe(zero, at: at).isEmpty)
        XCTAssertTrue(tracker.observe(zero, at: at + 0.49).isEmpty)
        let began = tracker.observe(zero, at: at + 0.51)
        XCTAssertEqual(began.count, 1)
        XCTAssertEqual(began.first?.phase, "began")
        XCTAssertEqual(began.first?.sample.evidence, .observedNativeGeometryEmpty)
        for tick in 2...8 { XCTAssertTrue(tracker.observe(zero, at: at + Double(tick)).isEmpty) }
        let empty = TranscriptPaintNativeSampler.sample(scroll: f.scroll, context: context(0), at: at + 9)
        let ended = tracker.observe(empty, at: at + 9)
        XCTAssertEqual(ended.count, 1); XCTAssertEqual(ended.first?.phase, "withdrawn")
        XCTAssertEqual(ended.first?.episode, began.first?.episode)
        XCTAssertEqual(ended.first?.durationSeconds ?? -1, 9, accuracy: 0.001)
        XCTAssertLessThanOrEqual(ended.first?.lastTransitions.count ?? 99, 3)
    }
    func testActualVisibleGlyphDrawAndNormalEmptyDoNotBeginEpisodes() throws {
        let f = fixture(zeroHeight: false); defer { f.close() }
        let text = try requireNative(f)
        text.layoutSubtreeIfNeeded()
        let bitmap = try XCTUnwrap(text.bitmapImageRepForCachingDisplay(in: text.bounds))
        text.cacheDisplay(in: text.bounds, to: bitmap)
        let lm = try XCTUnwrap(text.layoutManager as? BubbleLayoutManager)
        XCTAssertNotNil(lm.transcriptPaintGlyphReceipt, "INSTRUMENT_INVALID actual drawGlyphs receipt missing")
        let at = ProcessInfo.processInfo.systemUptime
        let healthy = TranscriptPaintNativeSampler.sample(scroll: f.scroll, context: context(), at: at)
        XCTAssertEqual(healthy.evidence, .visibleNativeGlyphDraw)
        var tracker = TranscriptPaintDiagnostics.Tracker()
        for tick in 0...3 { XCTAssertTrue(tracker.observe(healthy, at: at + Double(tick)).isEmpty) }
        let empty = TranscriptPaintNativeSampler.sample(scroll: f.scroll, context: context(0), at: at + 4)
        for tick in 4...7 { XCTAssertTrue(tracker.observe(empty, at: at + Double(tick)).isEmpty) }
    }
    func testUnknownNativeHandleIsQualifiedAndActualDrawReturnsSameEpisode() throws {
        let at = ProcessInfo.processInfo.systemUptime
        var projectionMissing = context()
        projectionMissing.renderedMessages = 0 // nonempty model is the essential incident case
        let unknown = TranscriptPaintNativeSampler.sample(scroll: nil, context: projectionMissing, at: at)
        XCTAssertEqual(unknown.context.modelMessages, 1)
        XCTAssertEqual(unknown.context.renderedMessages, 0)
        XCTAssertEqual(unknown.evidence, .unknown)
        var tracker = TranscriptPaintDiagnostics.Tracker()
        XCTAssertTrue(tracker.observe(unknown, at: at).isEmpty)
        let began = tracker.observe(unknown, at: at + 0.51)
        XCTAssertEqual(began.count, 1)
        XCTAssertEqual(began.first?.sample.evidence, .unknown)
        XCTAssertEqual(began.first?.sample.reason, "native_scroll_handle_missing")
        let f = fixture(zeroHeight: false); defer { f.close() }
        let text = try requireNative(f)
        let bitmap = try XCTUnwrap(text.bitmapImageRepForCachingDisplay(in: text.bounds))
        text.cacheDisplay(in: text.bounds, to: bitmap)
        let healthy = TranscriptPaintNativeSampler.sample(scroll: f.scroll, context: context(), at: at + 1)
        XCTAssertEqual(healthy.evidence, .visibleNativeGlyphDraw)
        let returned = tracker.observe(healthy, at: at + 1)
        XCTAssertEqual(returned.count, 1); XCTAssertEqual(returned.first?.phase, "returned")
        XCTAssertEqual(returned.first?.episode, began.first?.episode)
        XCTAssertEqual(returned.first?.durationSeconds ?? -1, 1, accuracy: 0.001)
        let bytes = try JSONEncoder().encode(try XCTUnwrap(returned.first))
        let json = String(decoding: bytes, as: UTF8.self)
        XCTAssertFalse(json.contains("Owned native visible text"), "source text never enters diagnostics")
        XCTAssertTrue(json.contains("claimScope"))
    }
    func testStorageEditInvalidatesActualNativeDrawReceiptUntilDrawnAgain() throws {
        let f = fixture(zeroHeight: false); defer { f.close() }
        let text = try requireNative(f)
        let bitmap = try XCTUnwrap(text.bitmapImageRepForCachingDisplay(in: text.bounds))
        text.cacheDisplay(in: text.bounds, to: bitmap)
        let lm = try XCTUnwrap(text.layoutManager as? BubbleLayoutManager)
        XCTAssertNotNil(lm.transcriptPaintGlyphReceipt)
        let before = lm.transcriptPaintRevision
        text.textStorage?.append(NSAttributedString(string: " changed"))
        XCTAssertGreaterThan(lm.transcriptPaintRevision, before)
        XCTAssertNil(lm.transcriptPaintGlyphReceipt, "old native drawing must not certify changed storage")
        let sample = TranscriptPaintNativeSampler.sample(scroll: f.scroll, context: context(),
            at: ProcessInfo.processInfo.systemUptime)
        XCTAssertEqual(sample.evidence, .unknown)
    }

    func testProductionTickRejectsHiddenEmptyMissingAndOffscreenBeforeContextOrCensus() throws {
        let f = fixture(zeroHeight: false); defer { f.close() }
        _ = try requireNative(f)
        let coordinator = TranscriptPaintProbe.Coordinator()
        var resolutions = 0, contextReads = 0, censuses = 0, events = 0
        coordinator.resolve = { resolutions += 1; return f.scroll }
        coordinator.read = { scroll in
            contextReads += 1; censuses += 1
            return TranscriptPaintNativeSampler.sample(scroll: scroll, context: self.context(),
                at: ProcessInfo.processInfo.systemUptime)
        }
        coordinator.sink = { _ in events += 1 }
        coordinator.renderedCount = 0
        for _ in 0..<3 { coordinator.tick() }
        XCTAssertEqual(resolutions, 0, "empty pane must not even resolve/census the native subtree")
        coordinator.modelCountHint = 1 // rendered0/nonempty model must still attempt native admission
        coordinator.tick()
        XCTAssertEqual(resolutions, 1)
        XCTAssertEqual(contextReads, 0); XCTAssertEqual(censuses, 0) // offscreen admission still protects hot reads
        coordinator.renderedCount = 1
        f.scroll.isHidden = true
        XCTAssertEqual(TranscriptPaintNativeSampler.admission(scroll: f.scroll), .hiddenOrTransparent)
        for _ in 0..<3 { coordinator.tick() }
        f.scroll.isHidden = false
        XCTAssertEqual(TranscriptPaintNativeSampler.admission(scroll: f.scroll), .windowNotVisible,
            "offscreen native fixture is not a production onscreen admission")
        for _ in 0..<3 { coordinator.tick() }
        coordinator.resolve = { resolutions += 1; return nil }
        XCTAssertEqual(TranscriptPaintNativeSampler.admission(scroll: nil), .missingHandle)
        for _ in 0..<3 { coordinator.tick() }
        XCTAssertEqual(contextReads, 0); XCTAssertEqual(censuses, 0); XCTAssertEqual(events, 0)
        coordinator.stop()
    }

    func testVisibilityLossEndsQualifiedEpisodeWithoutClaimingContentReturned() throws {
        var sample = TranscriptPaintNativeSampler.sample(scroll: nil, context: context(), at: 10)
        var tracker = TranscriptPaintDiagnostics.Tracker()
        XCTAssertTrue(tracker.observe(sample, at: 10).isEmpty)
        let began = tracker.observe(sample, at: 10.51)
        XCTAssertEqual(began.count, 1)
        sample.evidence = .inactive; sample.reason = "pane_admission_windowNotVisible"
        let ended = tracker.observe(sample, at: 11)
        XCTAssertEqual(ended.count, 1); XCTAssertEqual(ended.first?.phase, "visibility_lost")
        XCTAssertEqual(ended.first?.episode, began.first?.episode)
        XCTAssertFalse(ended.contains(where: { $0.phase == "returned" }))
        XCTAssertTrue(tracker.observe(sample, at: 12).isEmpty)
    }

    func testOldMatchingNativeReceiptCannotClaimRepaintReturned() throws {
        let f = fixture(zeroHeight: false); defer { f.close() }
        let text = try requireNative(f)
        let bitmap = try XCTUnwrap(text.bitmapImageRepForCachingDisplay(in: text.bounds))
        text.cacheDisplay(in: text.bounds, to: bitmap)
        let lm = try XCTUnwrap(text.layoutManager as? BubbleLayoutManager)
        let oldReceipt = try XCTUnwrap(lm.transcriptPaintGlyphReceipt)
        let start = max(ProcessInfo.processInfo.systemUptime, oldReceipt.at.nextUp)
        XCTAssertLessThan(oldReceipt.at, start)
        let unknown = TranscriptPaintNativeSampler.sample(scroll: nil, context: context(), at: start)
        var tracker = TranscriptPaintDiagnostics.Tracker()
        XCTAssertTrue(tracker.observe(unknown, at: start).isEmpty)
        let began = tracker.observe(unknown, at: start + 0.51)
        XCTAssertEqual(began.count, 1)
        let old = TranscriptPaintNativeSampler.sample(scroll: f.scroll, context: context(), at: start + 0.7)
        XCTAssertEqual(old.evidence, .visibleNativeGlyphDraw)
        XCTAssertTrue(tracker.observe(old, at: start + 0.7).isEmpty,
            "a valid but old matching receipt must not claim that content returned")
        text.cacheDisplay(in: text.bounds, to: bitmap)
        XCTAssertGreaterThan(try XCTUnwrap(lm.transcriptPaintGlyphReceipt).at, start)
        let fresh = TranscriptPaintNativeSampler.sample(scroll: f.scroll, context: context(), at: start + 1)
        let returned = tracker.observe(fresh, at: start + 1)
        XCTAssertEqual(returned.count, 1); XCTAssertEqual(returned.first?.phase, "returned")
        XCTAssertEqual(returned.first?.episode, began.first?.episode)
    }

    func testProductionLookProjectionNeverLogsFontNamesOrGuessesAPreset() throws {
        var values = TranscriptLookPrefs.Values(family: "PRIVATE-FONT-FIXTURE-DO-NOT-LOG")
        values.userFill = .tint; values.agentFill = .soft; values.column = .centered
        values.measure = 680
        let context = TranscriptPaintProbe.diagnosticContext(look: values)
        let bytes = try JSONEncoder().encode(context)
        let text = String(decoding: bytes, as: UTF8.self)
        XCTAssertFalse(text.contains("PRIVATE-FONT-FIXTURE-DO-NOT-LOG"))
        XCTAssertEqual(context.look, "custom_or_unresolved")
        let object = try XCTUnwrap(JSONSerialization.jsonObject(with: bytes) as? [String: Any])
        XCTAssertEqual(object["userFill"] as? String, "tint")
        XCTAssertEqual(object["agentFill"] as? String, "soft")
        XCTAssertEqual(object["column"] as? String, "centered")
        XCTAssertEqual(object["measurePoints"] as? Double, 680)
        values.family = "ANOTHER-PRIVATE-FONT"
        XCTAssertEqual(TranscriptPaintProbe.diagnosticContext(look: values), context,
                       "font preference identity is outside this content-free diagnostic")
        values.measure = .infinity
        let invalid = try JSONEncoder().encode(TranscriptPaintProbe.diagnosticContext(look: values))
        let invalidObject = try XCTUnwrap(JSONSerialization.jsonObject(with: invalid) as? [String: Any])
        XCTAssertEqual(invalidObject["measurePoints"] as? Double, 0)
    }

    func testActualNativeReceiptBoundsEveryGeometryQueryForAVeryLongLine() throws {
        let f = fixture(zeroHeight: false); defer { f.close() }
        let text = try requireNative(f)
        text.textStorage?.setAttributedString(NSAttributedString(string: String(repeating: "W", count: 12_000),
            attributes: [.font: NSFont.systemFont(ofSize: 13)]))
        text.layoutSubtreeIfNeeded()
        let bitmap = try XCTUnwrap(text.bitmapImageRepForCachingDisplay(in: text.bounds))
        text.cacheDisplay(in: text.bounds, to: bitmap)
        let lm = try XCTUnwrap(text.layoutManager as? BubbleLayoutManager)
        let actualQueries = lm.transcriptPaintGeometryRangesForTesting
        XCTAssertFalse(actualQueries.isEmpty, "INSTRUMENT_INVALID: native draw must reach actual geometry queries")
        XCTAssertNotNil(lm.transcriptPaintGlyphReceipt, "healthy drawn text retains a native receipt")
        XCTAssertLessThanOrEqual(actualQueries.count, 256)
        XCTAssertTrue(actualQueries.allSatisfy { $0.length == 1 },
                      "actual native geometry ranges must never span a whole unbounded line: \(actualQueries)")
    }

}
