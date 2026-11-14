import AppKit
import SwiftUI

/// One mounted-pane sampler. It never requests TextKit layout, reads preferences,
/// installs notifications, traverses source strings, or activates a window.
@MainActor
enum TranscriptPaintNativeSampler {
    typealias D = TranscriptPaintDiagnostics
    enum Admission: String {
        case eligible, missingHandle, hiddenOrTransparent, windowNotVisible, emptyVisibleRect, unknownHierarchy
    }
    /// Shallow admission BEFORE hot chat reads or a subtree census. Retained hidden
    /// tabs get only this bounded check. Offscreen owned receiving tests exercise
    /// the native geometry primitive directly, not claim onscreen admission.
    static func admission(scroll: NSScrollView?) -> Admission {
        guard let scroll, let window = scroll.window else { return .missingHandle }
        var ancestor: NSView? = scroll, count = 0
        while let view = ancestor, count < 64 {
            if view.isHidden || view.alphaValue <= 0 { return .hiddenOrTransparent }
            ancestor = view.superview; count += 1
        }
        guard ancestor == nil else { return .unknownHierarchy }
        guard window.isVisible, !window.isMiniaturized, window.occlusionState.contains(.visible) else {
            return .windowNotVisible
        }
        let visible = scroll.visibleRect.intersection(scroll.bounds)
        guard !visible.isEmpty, visible.width.isFinite, visible.height.isFinite else { return .emptyVisibleRect }
        return .eligible
    }

    static func sample(scroll: NSScrollView?, context: D.Context, at now: Double) -> D.Sample {
        var g = D.Geometry()
        guard context.renderedMessages > 0 || context.modelMessages > 0 else {
            return .init(evidence: .inactive, reason: "no_model_or_displayed_messages", context: context, geometry: g)
        }
        guard let scroll, let document = scroll.documentView else {
            return .init(evidence: .unknown, reason: "native_scroll_handle_missing", context: context, geometry: g)
        }
        let clip = scroll.contentView.bounds
        g.paneWidth = Double(scroll.bounds.width); g.paneHeight = Double(scroll.bounds.height)
        g.documentWidth = Double(document.bounds.width); g.documentHeight = Double(document.bounds.height)
        g.clipX = Double(clip.minX); g.clipY = Double(clip.minY)
        g.clipWidth = Double(clip.width); g.clipHeight = Double(clip.height)
        guard let window = scroll.window, window.isVisible, !window.isMiniaturized, !scroll.isHiddenOrHasHiddenAncestor,
              clip.width > 0, clip.height > 0 else {
            return .init(evidence: .inactive, reason: "pane_not_presented", context: context, geometry: g)
        }
        var queue = [document], index = 0, glyphDraw = false, nativeCount = 0
        while index < queue.count, index < 512 {
            let view = queue[index]; index += 1
            // Bound allocation as well as traversal, even for an invalid giant tree.
            if queue.count + view.subviews.count > 512 { g.censusOverflow = true }
            queue.append(contentsOf: view.subviews.prefix(max(0, 512 - queue.count)))
            guard let text = view as? NSTextView, let lm = text.layoutManager as? BubbleLayoutManager,
                  let role = lm.transcriptPaintRole else { continue }
            nativeCount += 1
            guard nativeCount <= 64 else { g.censusOverflow = true; break }
            let width = Double(text.bounds.width), height = Double(text.bounds.height)
            if role == "body" {
                g.instantiatedBodies += 1; g.bodyWidth = max(g.bodyWidth, width); g.bodyHeight += height
            } else {
                g.instantiatedTails += 1; g.tailWidth = max(g.tailWidth, width); g.tailHeight += height
            }
            g.observedSourceValues += lm.transcriptPaintSourceCount
            if let container = text.textContainer {
                g.containerWidth = max(g.containerWidth, Double(container.size.width))
                // TextKit uses greatestFiniteMagnitude for unbounded height. Keep JSON finite and useful.
                g.containerHeight = max(g.containerHeight, min(1_000_000_000, Double(container.size.height)))
            }
            if let stamp = lm.transcriptPaintLayoutAt {
                let age = max(0, now - stamp)
                g.layoutAgeSeconds = min(g.layoutAgeSeconds ?? age, age)
            }
            let visible = text.visibleRect.intersection(text.bounds)
            guard !text.isHiddenOrHasHiddenAncestor, !visible.isEmpty else { continue }
            g.visibleNativeViews += 1
            if let receipt = lm.transcriptPaintGlyphReceipt,
               receipt.revision == lm.transcriptPaintRevision,
               receipt.containerSize == text.textContainer?.size,
               receipt.origin == text.textContainerOrigin,
               receipt.rects.contains(where: { !$0.intersection(visible).isEmpty }) {
                glyphDraw = true
                let age = max(0, now - receipt.at)
                g.drawAgeSeconds = min(g.drawAgeSeconds ?? age, age)
                g.latestNativeDrawAt = max(g.latestNativeDrawAt ?? receipt.at, receipt.at)
            }
        }
        g.visitedViews = index
        // Positive draw evidence remains positive even when other content is not native.
        if glyphDraw {
            return .init(evidence: .visibleNativeGlyphDraw, reason: "native_draw_receipt_intersects_current_visible_rect",
                context: context, geometry: g)
        }
        // Streaming is SwiftUI, and missing lazy owners are not proof of blank paint.
        let exactObservedCount = context.renderedMessages > 0 && g.observedSourceValues == context.renderedMessages
        if !g.censusOverflow, nativeCount > 0, g.visibleNativeViews == 0,
           exactObservedCount, !context.streaming, !context.thinking {
            return .init(evidence: .observedNativeGeometryEmpty,
                reason: "all_observed_native_text_geometry_empty", context: context, geometry: g)
        }
        return .init(evidence: .unknown,
            reason: g.censusOverflow ? "bounded_native_census_overflow"
                : (context.renderedMessages == 0 ? "nonempty_model_zero_displayed_projection" : "native_draw_unobserved_coverage_not_proven"),
            context: context, geometry: g)
    }
}

/// Callback reads are outside SwiftUI body observation. The parent supplies only
/// existing structural values and the same persistent weak scroll handle.
struct TranscriptPaintProbe: NSViewRepresentable {
    @Environment(\.colorScheme) private var scheme
    let chat: CommandemChat
    let renderedCount: Int
    let modelCountHint: Int
    let reading: Bool
    let look: TranscriptLookPrefs.Values
    let scroll: () -> NSScrollView?

    @MainActor final class Coordinator {
        var tracker = TranscriptPaintDiagnostics.Tracker()
        var owner: ObjectIdentifier?
        var timer: Timer?
        var renderedCount = 0
        var modelCountHint = 0
        var resolve: (() -> NSScrollView?)?
        var read: ((NSScrollView) -> TranscriptPaintDiagnostics.Sample)?
        private var lastSample: TranscriptPaintDiagnostics.Sample?
        #if DEBUG
        // Per-instance receiving seams only. Release admission, timer and reads are unchanged.
        var admissionForTesting: ((NSScrollView?, TranscriptPaintNativeSampler.Admission) -> TranscriptPaintNativeSampler.Admission)?
        private(set) var ticksForTesting = 0
        private(set) var contextReadsForTesting = 0
        private(set) var lastReadForTesting: TranscriptPaintDiagnostics.Sample?
        func noteReadForTesting(_ sample: TranscriptPaintDiagnostics.Sample) {
            contextReadsForTesting &+= 1
            lastReadForTesting = sample
        }
        #endif
        // Test code never sends diagnostic lines to the owner's support directory.
        var sink: (TranscriptPaintDiagnostics.Event) -> Void = { event in
            guard NSClassFromString("XCTestCase") == nil,
                  ProcessInfo.processInfo.environment["XCTestConfigurationFilePath"] == nil,
                  ProcessInfo.processInfo.environment["XCTestBundlePath"] == nil else { return }
            DispatchQueue.global(qos: .utility).async {
                guard let bytes = try? JSONEncoder().encode(event) else { return }
                RenderWatch.persistFromAnyThread("TRANSCRIPT_PAINT_V1 " + String(decoding: bytes, as: UTF8.self))
            }
        }
        private func withdraw(reason: String) {
            guard var sample = lastSample else { return }
            sample.evidence = .inactive; sample.reason = reason
            for event in tracker.observe(sample, at: ProcessInfo.processInfo.systemUptime) { sink(event) }
            lastSample = nil
        }
        func tick() {
            #if DEBUG
            ticksForTesting &+= 1
            #endif
            // In particular, do not dereference a retained chat for an empty/hidden tab.
            guard renderedCount > 0 || modelCountHint > 0 else { withdraw(reason: "no_model_or_displayed_messages"); return }
            let scroll = resolve?()
            let observedAdmission = TranscriptPaintNativeSampler.admission(scroll: scroll)
            #if DEBUG
            let admission = admissionForTesting?(scroll, observedAdmission) ?? observedAdmission
            #else
            let admission = observedAdmission
            #endif
            guard admission == .eligible, let scroll else {
                withdraw(reason: "pane_admission_" + admission.rawValue); return
            }
            guard let sample = read?(scroll) else { return }
            lastSample = sample
            for event in tracker.observe(sample, at: ProcessInfo.processInfo.systemUptime) { sink(event) }
        }
        func stop(reason: String = "probe_unmounted") {
            timer?.invalidate(); timer = nil
            withdraw(reason: reason)
            read = nil; resolve = nil
            #if DEBUG
            admissionForTesting = nil
            #endif
        }
        deinit { timer?.invalidate() }
    }
    /// Pure context projection from already captured values; never reads preferences.
    static func diagnosticContext(look values: TranscriptLookPrefs.Values) -> TranscriptPaintDiagnostics.Context {
        var context = TranscriptPaintDiagnostics.Context()
        // A Values slice cannot prove the owner's preset: font/size and other
        // preset fields are not available. Record only the closed structure.
        context.look = "custom_or_unresolved"
        context.userFill = values.userFill.rawValue
        context.agentFill = values.agentFill.rawValue
        context.column = values.column.rawValue
        context.measurePoints = values.measure.isFinite ? Double(max(0, min(1200, values.measure))) : 0
        context.colour = values.colour.rawValue
        return context
    }
    func makeCoordinator() -> Coordinator { Coordinator() }
    #if DEBUG
    final class NativeReceiptViewForTesting: NSView {
        weak var coordinatorForTesting: Coordinator?
    }
    #endif
    func makeNSView(context: Context) -> NSView {
        #if DEBUG
        let view = NativeReceiptViewForTesting(frame: .zero)
        view.coordinatorForTesting = context.coordinator
        return view
        #else
        return NSView(frame: .zero)
        #endif
    }
    func updateNSView(_ view: NSView, context: Context) {
        let coordinator = context.coordinator
        if coordinator.owner != ObjectIdentifier(chat) {
            coordinator.stop(reason: "probe_owner_changed")
            coordinator.tracker = .init()
            coordinator.owner = ObjectIdentifier(chat)
        }
        let count = renderedCount, browsing = reading, values = look, dark = scheme == .dark
        coordinator.renderedCount = count
        coordinator.modelCountHint = modelCountHint
        coordinator.resolve = scroll
        coordinator.read = { [weak chat] admittedScroll in
            var c = Self.diagnosticContext(look: values)
            c.renderedMessages = count; c.reading = browsing
            c.scheme = dark ? "dark" : "light"
            if let chat {
                c.modelMessages = chat.messages.count; c.streaming = !chat.streaming.isEmpty
                c.thinking = !chat.thinking.isEmpty; c.busy = chat.busy
                c.pendingResend = chat.pendingResend != nil; c.routingPending = chat.tierRoutingPending
                c.heldCount = chat.heldCount
                for message in chat.messages.suffix(6) {
                    if message.queued { c.queuedTailCount += 1 }
                    if message.steering { c.steeringTailCount += 1 }
                }
            }
            return TranscriptPaintNativeSampler.sample(scroll: admittedScroll, context: c,
                at: ProcessInfo.processInfo.systemUptime)
        }
        #if DEBUG
        // Observe the ACTUAL production context/census closure; tests do not substitute its result.
        if let productionRead = coordinator.read {
            coordinator.read = { [weak coordinator] scroll in
                let sample = productionRead(scroll)
                coordinator?.noteReadForTesting(sample)
                return sample
            }
        }
        #endif
        if coordinator.timer == nil {
            let timer = Timer(timeInterval: 0.5, repeats: true) { [weak coordinator] _ in
                MainActor.assumeIsolated { coordinator?.tick() }
            }
            timer.tolerance = 0.1
            RunLoop.main.add(timer, forMode: .common)
            coordinator.timer = timer
            coordinator.tick()
        }
    }
    static func dismantleNSView(_ view: NSView, coordinator: Coordinator) { coordinator.stop() }
}
