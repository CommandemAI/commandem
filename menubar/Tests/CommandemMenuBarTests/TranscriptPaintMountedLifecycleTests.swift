import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Real production join/timer lifecycle, with only offscreen visibility policy
/// replaced for ONE exact owned window. This proves no onscreen/compositor pixels.
@MainActor
final class TranscriptPaintMountedLifecycleTests: XCTestCase {
    private final class OwnedWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ frame: NSRect, to screen: NSScreen?) -> NSRect { frame }
    }
    private func wait(_ description: String, seconds: TimeInterval = 4, _ condition: () -> Bool) throws {
        let deadline = ProcessInfo.processInfo.systemUptime + seconds
        while ProcessInfo.processInfo.systemUptime < deadline {
            let value = condition()
            let observedAt = ProcessInfo.processInfo.systemUptime
            if value, observedAt <= deadline { return }
            if observedAt >= deadline { break }
            RunLoop.main.run(until: Date(timeIntervalSinceNow: min(0.01, deadline - observedAt)))
        }
        XCTFail("INSTRUMENT_INVALID: " + description)
        throw NSError(domain: "TranscriptPaintLifecycle", code: 1)
    }
    private func markers(_ root: NSView) -> [TranscriptPaintProbe.NativeReceiptViewForTesting] {
        var queue = [root], index = 0
        var found: [TranscriptPaintProbe.NativeReceiptViewForTesting] = []
        while index < queue.count, index < 512 {
            let view = queue[index]; index += 1
            if let marker = view as? TranscriptPaintProbe.NativeReceiptViewForTesting { found.append(marker) }
            queue.append(contentsOf: view.subviews.prefix(max(0, 512 - queue.count)))
        }
        return found
    }
    func testActualProductionJoinRunsOneTimerSkipsHiddenReadsAndDismantles() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        let chat = CommandemChat()
        chat.messages = [.init(role: "assistant", text: "Owned native lifecycle source.")]
        let actions = ChatRowActions(copy: { _ in }, reply: { _ in }, editRewind: { _ in },
            copyToComposer: { _ in }, resend: { _ in }, retry: {}, toggleTool: { _ in }, openFile: { _ in })
        let content = ChatTranscriptView(project: "owned-paint-lifecycle", chat: chat,
            bubbleColorName: "Blue", fontDesignName: "System", fontSizeName: "Default",
            showAllHistory: true, expandedTools: [], findScrollTarget: nil, isResume: false,
            onShowAllHistory: {}, actions: actions)
            .frame(width: 700, height: 620)
            .environment(\.transcriptLook, Snapshot.chatLook(for: .conversation, colour: .vivid))
            .environment(\.colorScheme, .dark).defaultAppStorage(TestPrefsOverride.defaults)
        let host = NSHostingView<AnyView>(rootView: AnyView(content))
        host.frame = NSRect(x: 0, y: 0, width: 700, height: 620)
        let window = OwnedWindow(contentRect: NSRect(x: -30000, y: -30000, width: 700, height: 620),
            styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.appearance = NSAppearance(named: .darkAqua)
        window.contentView = host; window.orderBack(nil)
        defer {
            host.rootView = AnyView(EmptyView())
            host.layoutSubtreeIfNeeded()
            RunLoop.main.run(until: Date(timeIntervalSinceNow: 0.05))
            XCTAssertFalse(window.isKeyWindow); XCTAssertFalse(window.isMainWindow)
            window.orderOut(nil); window.contentView = nil; window.close()
        }
        XCTAssertLessThan(window.frame.maxX, -10000, "The fixture must really stay offscreen")
        try wait("exactly one real production probe must mount") {
            host.layoutSubtreeIfNeeded()
            return self.markers(host).count == 1 && self.markers(host).first?.coordinatorForTesting != nil
        }
        let marker = try XCTUnwrap(markers(host).first)
        let coordinator = try XCTUnwrap(marker.coordinatorForTesting)
        let timer = try XCTUnwrap(coordinator.timer, "The actual production update must install its timer")
        XCTAssertTrue(timer.isValid)
        XCTAssertEqual(timer.timeInterval, 0.5, accuracy: 0.001)
        try wait("actual existing inside-scroll resolver") { coordinator.resolve?() != nil }
        let scroll = try XCTUnwrap(coordinator.resolve?())
        XCTAssertTrue(scroll.window === window)
        XCTAssertGreaterThan(coordinator.renderedCount, 0)
        XCTAssertEqual(coordinator.modelCountHint, 1)
        XCTAssertEqual(TranscriptPaintNativeSampler.admission(scroll: scroll), .windowNotVisible,
                       "The real production onscreen policy still refuses this owned offscreen window")
        XCTAssertEqual(coordinator.contextReadsForTesting, 0, "Real offscreen admission precedes all context/census reads")
        var edges: [TranscriptPaintDiagnostics.Event] = []
        coordinator.sink = { edges.append($0) } // no diagnostic file output from this test
        coordinator.admissionForTesting = { [weak expectedScroll = scroll, weak expectedWindow = window] candidate, observed in
            guard let candidate, let expectedScroll, let expectedWindow,
                  candidate === expectedScroll, candidate.window === expectedWindow,
                  expectedWindow.frame.maxX < -10000,
                  expectedWindow.isVisible, !expectedWindow.isMiniaturized,
                  observed == .windowNotVisible else { return observed }
            // Real policy checks ancestor visibility before window occlusion, but
            // checks this visible rect AFTER it. Preserve that latter predicate too.
            let visible = candidate.visibleRect.intersection(candidate.bounds)
            guard !visible.isEmpty, visible.width.isFinite, visible.height.isFinite else { return .emptyVisibleRect }
            return .eligible // ONLY the known fixture's offscreen occlusion is relaxed
        }
        let before = coordinator.ticksForTesting
        try wait("real timer must invoke actual production model/context and native census") {
            host.layoutSubtreeIfNeeded()
            return coordinator.ticksForTesting > before
                && coordinator.contextReadsForTesting > 0
                && coordinator.lastReadForTesting?.context.modelMessages == 1
                && (coordinator.lastReadForTesting?.geometry.observedSourceValues ?? 0) > 0
        }
        XCTAssertGreaterThan(coordinator.lastReadForTesting?.geometry.visitedViews ?? 0, 0)
        XCTAssertTrue(coordinator.timer === timer, "The admitted mount keeps one real timer")
        scroll.isHidden = true
        let hiddenTick = coordinator.ticksForTesting
        let hiddenReads = coordinator.contextReadsForTesting
        XCTAssertEqual(TranscriptPaintNativeSampler.admission(scroll: scroll), .hiddenOrTransparent)
        try wait("retained hidden probe must actually receive two timer callbacks") {
            coordinator.ticksForTesting >= hiddenTick + 2
        }
        XCTAssertEqual(coordinator.contextReadsForTesting, hiddenReads,
                       "Hidden retained callbacks must do zero actual model/context/census reads")
        scroll.isHidden = false
        try wait("same mounted timer resumes context reads after showing owned scroll") {
            coordinator.contextReadsForTesting > hiddenReads
        }
        XCTAssertTrue(coordinator.timer === timer)
        // Remove the ACTUAL ChatTranscriptView join. Never call stop()/dismantle manually.
        host.rootView = AnyView(EmptyView())
        try wait("real SwiftUI dismantle invalidates timer and clears read/resolver/policy") {
            host.layoutSubtreeIfNeeded()
            return coordinator.timer == nil && !timer.isValid && coordinator.read == nil
                && coordinator.resolve == nil && coordinator.admissionForTesting == nil
        }
        let stoppedTicks = coordinator.ticksForTesting
        let stoppedReads = coordinator.contextReadsForTesting
        RunLoop.main.run(until: Date(timeIntervalSinceNow: 0.7))
        XCTAssertEqual(coordinator.ticksForTesting, stoppedTicks)
        XCTAssertEqual(coordinator.contextReadsForTesting, stoppedReads)
        for episode in Dictionary(grouping: edges, by: \.episode).values {
            XCTAssertEqual(episode.filter { $0.phase == "began" }.count, 1,
                           "One contiguous episode emits one beginning, never a per-tick log")
            XCTAssertLessThanOrEqual(episode.filter { $0.phase != "began" }.count, 1)
        }
        // Evidence remains offscreen lifecycle only; no pixels, source text or preset name claim.
    }
}
