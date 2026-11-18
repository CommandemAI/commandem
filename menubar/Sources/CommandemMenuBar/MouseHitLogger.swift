import AppKit

/// Field instrument for "all buttons stop responding": when a mouse-down lands
/// in a Commandem window, log (rate-limited) which view the hit test returned,
/// its ancestors and frames, and the window state. A transparent overlay or a
/// stuck capture shows up as a hit view that is not the control that was
/// clicked. Observation only: the event is passed through untouched.
enum MouseHitLogger {
    /// At most one line per `minInterval`, plus one whenever the hit view's
    /// class chain differs from the previous line's (a changed picture is news).
    struct Limiter {
        var minInterval: TimeInterval
        private var lastAt: Date?
        private var lastChain: String?

        init(minInterval: TimeInterval = 2) { self.minInterval = minInterval }

        mutating func shouldLog(chain: String, now: Date) -> Bool {
            defer { lastAt = now; lastChain = chain }
            guard let lastAt, let lastChain else { return true }
            return chain != lastChain || now.timeIntervalSince(lastAt) >= minInterval
        }
    }

    /// "ClassName(WxH@x,y) < Parent(...) < ..." for up to `limit` ancestors.
    static func describe(_ view: NSView?, limit: Int = 6) -> String {
        guard var current = view else { return "none" }
        var parts: [String] = []
        for _ in 0..<limit {
            let f = current.frame
            parts.append("\(String(describing: type(of: current)))(\(Int(f.width))x\(Int(f.height))@\(Int(f.minX)),\(Int(f.minY)))")
            guard let next = current.superview else { break }
            current = next
        }
        return parts.joined(separator: " < ")
    }

    @MainActor private static var limiter = Limiter()
    @MainActor private static var monitor: Any?
    @MainActor private static var heartbeat: Timer?
    @MainActor private static var lastBeat = Date()

    private static func count(_ type: AnyClass, in view: NSView?) -> (total: Int, visible: Int) {
        guard let view else { return (0, 0) }
        var total = 0, visible = 0
        var queue = [view]
        var i = 0
        while i < queue.count {
            let v = queue[i]; i += 1
            if v.isKind(of: type) {
                total += 1
                if !v.isHiddenOrHasHiddenAncestor && v.window != nil { visible += 1 }
            }
            queue.append(contentsOf: v.subviews)
        }
        return (total, visible)
    }

    /// Every visible app window: class, level, frame, whether it ignores the
    /// mouse. An overlay window swallowing clicks shows up here.
    private static func windowCensus() -> String {
        NSApp.windows.filter { $0.isVisible }.prefix(8).map { w in
            "\(String(describing: type(of: w)))(lvl=\(w.level.rawValue) \(Int(w.frame.width))x\(Int(w.frame.height))"
                + " a=\(String(format: "%.1f", w.alphaValue)) ignoresMouse=\(w.ignoresMouseEvents))"
        }.joined(separator: ",")
    }

    /// Installed once at launch; never under the snapshot, live-snapshot or
    /// soak harnesses. A default-mode heartbeat shows whether the main run loop
    /// is stuck in a nested tracking mode (menu, drag, resize): then default
    /// mode work, such as SwiftUI updates, stops while events still arrive.
    @MainActor static func install() {
        guard monitor == nil else { return }
        let timer = Timer(timeInterval: 0.5, repeats: true) { _ in
            MainActor.assumeIsolated { lastBeat = Date() }
        }
        RunLoop.main.add(timer, forMode: .default)
        heartbeat = timer
        MenuTrackingObserver.install()
        monitor = NSEvent.addLocalMonitorForEvents(matching: [.leftMouseDown, .rightMouseDown]) { event in
            MainActor.assumeIsolated {
                HoverCardPolicy.hideAll()
                guard let window = event.window else { return }
                let hit = window.contentView?.superview?.hitTest(event.locationInWindow)
                let chain = describe(hit)
                guard limiter.shouldLog(chain: chain, now: Date()) else { return }
                let button = event.type == .rightMouseDown ? "right" : "left"
                let main = NSApp.windows.first { $0.canBecomeMain && $0.isVisible }
                let transcripts = count(TranscriptScrollView.self, in: main?.contentView)
                let beat = String(format: "%.1f", Date().timeIntervalSince(lastBeat))
                ChatTrace.note("MOUSE-HIT \(button) win=\(String(describing: type(of: window))) key=\(window.isKeyWindow) "
                    + "sheet=\(window.attachedSheet != nil) modal=\(NSApp.modalWindow != nil) "
                    + "mode=\(RunLoop.main.currentMode?.rawValue ?? "none") beatAge=\(beat)s "
                    + "transcripts=\(transcripts.total)/visible=\(transcripts.visible) "
                    + "responder=\(window.firstResponder.map { String(describing: type(of: $0)) } ?? "none") "
                    + "hit=\(chain) windows=[\(windowCensus())]")
            }
            return event
        }
    }
}
