import AppKit
import SwiftUI

/// Mission 658 task 1 ("stuck mid-transcript"): bounded, real-NSScrollView
/// re-assertion for the fallback transcript's (ChatTranscriptViews.swift)
/// automatic follow.
///
/// WHY: `ScrollViewProxy.scrollTo` resolves its target against SwiftUI's OWN
/// (sometimes stale) notion of where an id sits. The real-window harness
/// (`scripts/verify-chat-autoscroll.sh`) proved that the two `scrollTo` calls
/// fired in the same runloop tick (reassertBottom's Task + main-queue pair,
/// and StreamScrollDriver's onChange(messages) pair) can leave the reader's
/// distance from the TRUE bottom essentially unchanged after an append while
/// reading, even after a full settle (receipts `commandem-autoscroll.AxtFYv`
/// / `.RwMgET`; reproduced at unit scale in FallbackFollowConvergenceTests --
/// origin moved only by the same amount the content grew, so the gap from the
/// true bottom never closed).
///
/// The document renderer (`AppKitTranscript.swift`'s `scrollToLatest`) never
/// hits this: it owns its NSScrollView directly and drives the REAL clip view
/// to the REAL document height. This gives the fallback the same mechanism --
/// resolve its enclosing NSScrollView once (`EnclosingScrollViewReader`), then
/// on each follow request drive the clip view across a BOUNDED, time-spaced
/// schedule, so a later pass lands once SwiftUI has actually re-measured the
/// grown lazy content. Bounded and self-terminating by construction: never an
/// unbounded or busy loop, and each pass stops early once within slack of the
/// true bottom.
enum FallbackScrollConverge {
    /// Re-assert delays (seconds from the trigger). Each tick gives the lazy
    /// container another chance to realize/re-measure before the next pass,
    /// so the clip view walks the rest of the way to the true bottom instead
    /// of latching wherever the first estimate landed. The longest reaches
    /// 400ms -- well under a user-perceived delay, and far below the
    /// composer's typing-perf budgets.
    static let reassertDelays: [TimeInterval] = [0, 0.016, 0.05, 0.12, 0.25, 0.4]

    // Passive, content-free observation of the EXISTING bounded schedule. The
    // receiver is installed only by an owned native test; no timers or layout.
    #if DEBUG
    nonisolated(unsafe) static var observerForTesting: (([String: Any]) -> Void)?
    #endif

    static func observationID() -> String? {
        #if DEBUG
        return observerForTesting == nil ? nil : UUID().uuidString
        #else
        return nil
        #endif
    }

    static func observe(_ phase: String, id: String?, handle: FallbackScrollHandle,
                        permitted: Bool? = nil, delay: TimeInterval? = nil) {
        #if DEBUG
        guard let id, let receiver = observerForTesting else { return }
        func rect(_ r: NSRect) -> [String: Double] {
            ["x": Double(r.minX), "y": Double(r.minY),
             "w": Double(r.width), "h": Double(r.height)]
        }
        var event: [String: Any] = ["phase": phase, "route": id,
            "uptime": ProcessInfo.processInfo.systemUptime]
        if let permitted { event["permitted"] = permitted }
        if let delay { event["delay"] = delay }
        event["scroll_resolved"] = handle.scroll != nil
        if let scroll = handle.scroll {
            event["scroll_identity"] = String(describing: ObjectIdentifier(scroll))
            event["clip"] = rect(scroll.contentView.bounds)
            event["scroll_attached"] = scroll.window != nil
            event["backing_scale"] = Double(scroll.window?.backingScaleFactor ?? 0)
            if let doc = scroll.documentView {
                event["document_identity"] = String(describing: ObjectIdentifier(doc))
                event["document_bounds"] = rect(doc.bounds)
                event["document_frame"] = rect(doc.frame)
            }
        }
        receiver(event)
        #endif
    }

    static func isAtBottom(_ scroll: NSScrollView, slack: CGFloat = 24) -> Bool {
        guard let doc = scroll.documentView else { return true }
        return scroll.contentView.bounds.maxY >= doc.bounds.height - slack
    }

    /// Drives the clip view directly to the document's CURRENT bottom edge --
    /// the same `contentView.scroll(to:)` + `reflectScrolledClipView` pairing
    /// `AppKitTranscript.swift`'s `scrollToLatest` already uses. Returns
    /// whether the scroll view is now at the bottom, so a caller can stop
    /// scheduling further passes early.
    @discardableResult
    static func reassertPass(_ scroll: NSScrollView, slack: CGFloat = 24) -> Bool {
        guard let doc = scroll.documentView else { return true }
        let clip = scroll.contentView
        let y = max(0, doc.bounds.height - clip.bounds.height)
        clip.scroll(to: NSPoint(x: clip.bounds.origin.x, y: y))
        scroll.reflectScrolledClipView(clip)
        return isAtBottom(scroll, slack: slack)
    }

    /// Schedules the bounded re-assert sequence against a (possibly not yet
    /// resolved) scroll handle. `isDeliverable` is re-checked at EACH pass's
    /// delivery time, not just when the schedule was built, so a preference
    /// switched to Never mid-flight cancels the remaining passes instead of
    /// forcing a follow after the switch (the task 2 delivery-time contract
    /// `DeferredChatFollow` already holds for the plain scrollTo calls).
    static func schedule(_ handle: FallbackScrollHandle, observationID: String? = nil,
                         isDeliverable: @escaping () -> Bool) {
        observe("schedule", id: observationID, handle: handle)
        for delay in reassertDelays {
            let fire = {
                let permitted = isDeliverable()
                observe("pass_before", id: observationID, handle: handle, permitted: permitted, delay: delay)
                guard permitted, let scroll = handle.scroll else { return }
                reassertPass(scroll)
                observe("pass_after", id: observationID, handle: handle, permitted: true, delay: delay)
            }
            if delay == 0 {
                fire()
            } else {
                DispatchQueue.main.asyncAfter(deadline: .now() + delay) { fire() }
            }
        }
    }
}

/// Resolves the SwiftUI-hosted content's enclosing NSScrollView and reports
/// it to a sink -- the only way the fallback transcript (a plain SwiftUI
/// `ScrollView`, not an owned `NSViewRepresentable` like the document
/// renderer) can reach its own real scroll view. Placed inside the
/// LazyVStack, on the chatBottom sentinel, where `enclosingScrollView`
/// resolves to SwiftUI's internal scroll view. Zero-size: reporting never
/// mutates display state.
struct EnclosingScrollViewReader: NSViewRepresentable {
    let onResolve: (NSScrollView?) -> Void

    final class Probe: NSView {
        var onResolve: ((NSScrollView?) -> Void)?
        override func viewDidMoveToWindow() {
            super.viewDidMoveToWindow()
            onResolve?(enclosingScrollView)
        }
    }

    func makeNSView(context: Context) -> Probe {
        let v = Probe()
        v.onResolve = onResolve
        return v
    }

    func updateNSView(_ view: Probe, context: Context) {
        view.onResolve = onResolve
        // The scroll view can be installed a beat after this probe first
        // mounts; resolve again once that settles.
        let resolve = onResolve
        DispatchQueue.main.async { [weak view] in resolve(view?.enclosingScrollView) }
    }

    func sizeThatFits(_ proposal: ProposedViewSize, nsView: Probe, context: Context) -> CGSize? {
        .zero
    }
}

/// Holds a WEAK handle to the fallback transcript's enclosing NSScrollView. A
/// reference type so capturing it in deferred follow closures never
/// invalidates the hosting view -- it is bookkeeping, not display state.
final class FallbackScrollHandle {
    weak var scroll: NSScrollView?
}
