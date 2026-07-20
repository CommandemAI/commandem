import Foundation

/// RenderWatch is an opt-in SwiftUI render-storm detector, gated by
/// `POLARIS_TRACE_RENDERS=1` (the render-perf analog of `POLARIS_CHAT_TIMING`
/// for chat latency). It exists because a release build inlines SwiftUI view
/// bodies, so a sample of a 100%-CPU freeze shows only AttributeGraph
/// internals and never *which* view is churning -- the blindness that made the
/// recurring menubar freeze take hours to root-cause. This names the culprit.
///
/// Zero cost when off: `enabled` is read once and `tick()` returns immediately.
///
/// Each instrumented view calls `RenderWatch.tick("Name")` at the top of its
/// body via the `let _ = RenderWatch.tick(...)` idiom -- the same shape as
/// SwiftUI's own `let _ = Self._printChanges()`. A background sampler wakes
/// every second and, when a view's body ran more than the storm threshold in
/// that second, it (a) logs a `commandem-renderwatch:` line to stderr (visible
/// in Console) and (b) fires a macOS notification naming the view + rate.
///
/// The sampler runs OFF the main thread ON PURPOSE: a render storm pegs the
/// MAIN thread at 100% (the exact freeze this catches), so a main-thread timer
/// or an in-app SwiftUI banner would itself be frozen and never fire. A
/// background queue + an `osascript` notification still alert you in real time
/// while the UI is wedged. The optional `onStorm` callback (hopped to main)
/// drives the in-app flash, which naturally shows once the main thread frees.
enum RenderWatch {
    // On via POLARIS_TRACE_RENDERS=1 OR the perf tracer marker (so a
    // normally-launched app captures render storms alongside the
    // subprocess/composer trace, writing to the same ~/.commandem-perf.log).
    static let enabled: Bool = ProcessInfo.processInfo.commandemEnv("TRACE_RENDERS") == "1"
        || CommandemExec.perfEnabled

    /// Renders/sec above which a view is a "storm". Default 120: a healthy
    /// view re-renders single digits/sec even under active chat streaming
    /// (the 2ms coalescing floor caps that well below this), while the freeze
    /// ran thousands/sec. Override with POLARIS_RENDER_STORM_THRESHOLD.
    private static let threshold: Int = {
        if let s = ProcessInfo.processInfo.commandemEnv("RENDER_STORM_THRESHOLD"),
           let n = Int(s), n > 0 { return n }
        return 120
    }()

    /// Don't re-notify for the same view more than once per cooldown.
    private static let notifyCooldown: TimeInterval = 30

    private static let lock = NSLock()
    private static var counts: [String: Int] = [:]
    private static var lastNotified: [String: Date] = [:]
    private static var started = false
    private static var onStorm: (@MainActor (String, Int) -> Void)?

    /// tick records one body evaluation of `view`. Cheap (a locked dict bump);
    /// a no-op when disabled.
    static func tick(_ view: String) {
        guard enabled else { return }
        lock.lock()
        counts[view, default: 0] += 1
        lock.unlock()
    }

    /// start begins the background sampler (idempotent). `onStorm`, if given,
    /// is invoked on the main actor with (view, rate) for the in-app surface.
    static func start(onStorm: (@MainActor (String, Int) -> Void)? = nil) {
        guard enabled else { return }
        lock.lock()
        if started { lock.unlock(); return }
        started = true
        self.onStorm = onStorm
        lock.unlock()
        log("on (storm threshold \(threshold)/s)")
        schedule(on: DispatchQueue(label: "commandem.renderwatch", qos: .utility))
    }

    private static func schedule(on q: DispatchQueue) {
        q.asyncAfter(deadline: .now() + 1) {
            sample()
            schedule(on: q)
        }
    }

    private static func sample() {
        lock.lock()
        let snapshot = counts
        counts.removeAll(keepingCapacity: true)
        lock.unlock()

        var worst: (view: String, rate: Int)?
        for (view, n) in snapshot where n >= threshold {
            log("STORM \(view) re-rendered \(n)x in 1s")
            if worst == nil || n > worst!.rate { worst = (view, n) }
        }
        guard let w = worst else { return }

        let now = Date()
        lock.lock()
        let last = lastNotified[w.view]
        let due = last == nil || now.timeIntervalSince(last!) >= notifyCooldown
        if due { lastNotified[w.view] = now }
        let cb = onStorm
        lock.unlock()

        // COMMANDEM_RENDER_NO_NOTIFY=1 keeps the stderr log but suppresses the
        // macOS notification -- so a debugging session can measure storms without
        // spamming the user with "render storm" alerts.
        let quiet = ProcessInfo.processInfo.commandemEnv("RENDER_NO_NOTIFY") == "1"
        if due && !quiet { notify(view: w.view, rate: w.rate) }
        if let cb { Task { @MainActor in cb(w.view, w.rate) } }
    }

    private static func log(_ s: String) {
        FileHandle.standardError.write(Data("commandem-renderwatch: \(s)\n".utf8))
        // Also land in the perf-trace log when the marker is armed, so a
        // normally-launched app's render storms are analyzable post-hoc.
        CommandemExec.perfWrite("RENDERWATCH \(s)")
    }

    /// notify fires a native macOS notification via `osascript` -- it spawns a
    /// subprocess, so it lands even while the app's MAIN thread is pegged by
    /// the storm (a UNUserNotificationCenter call would need to run on main).
    /// Mirrors notifyAttention in CommandemStream.
    private static func notify(view: String, rate: Int) {
        let body = "\(view) render storm (\(rate)x/s). Sample or restart the app."
        let escaped = body
            .replacingOccurrences(of: "\\", with: "\\\\")
            .replacingOccurrences(of: "\"", with: "\\\"")
        let script = "display notification \"\(escaped)\" with title \"Commandem: render storm\""
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/usr/bin/osascript")
        p.arguments = ["-e", script]
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        p.terminationHandler = { _ in }
        try? p.run()
    }
}
