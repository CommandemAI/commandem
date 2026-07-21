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
    // ON BY DEFAULT (2026-07-21). Opt out with COMMANDEM_TRACE_RENDERS=0.
    //
    // It shipped opt-in, and that was the mistake: a release build inlines view
    // bodies, so a storm is invisible until a human FEELS it and someone samples
    // the process by hand. Three storms shipped that way in one day, each found
    // only after the user reported lag. Always-on detection means a storm names
    // itself the moment it starts. The cost is one locked dict bump per
    // instrumented body eval (~20-50ns) -- negligible against the render it is
    // measuring, and vanishing next to the storm it catches.
    static let enabled: Bool = {
        if let v = ProcessInfo.processInfo.commandemEnv("TRACE_RENDERS") { return v != "0" }
        return true
    }() || CommandemExec.perfEnabled

    /// Renders/sec above which a view is a "storm". Default 120: a healthy
    /// view re-renders single digits/sec even under active chat streaming
    /// (the 2ms coalescing floor caps that well below this), while the freeze
    /// ran thousands/sec. Override with POLARIS_RENDER_STORM_THRESHOLD.
    private static let threshold: Int = {
        if let s = ProcessInfo.processInfo.commandemEnv("RENDER_STORM_THRESHOLD"),
           let n = Int(s), n > 0 { return n }
        return 120
    }()

    /// Below `threshold` but at/above this, LOG only (no notification): moderate
    /// churn that isn't a freeze but is still wasted work -- the band where a
    /// regression is cheap to fix, before a user ever feels it. Now that the
    /// watch is always on, this is the tier that earns its keep day to day.
    /// Override with COMMANDEM_RENDER_WARN_THRESHOLD; 0 disables the tier.
    private static let warnThreshold: Int = {
        if let s = ProcessInfo.processInfo.commandemEnv("RENDER_WARN_THRESHOLD"),
           let n = Int(s), n >= 0 { return n }
        return 30
    }()

    /// Don't re-notify for the same view more than once per cooldown.
    private static let notifyCooldown: TimeInterval = 30

    /// Consecutive 1s windows a view must stay over threshold before it counts
    /// as a storm. 1 would fire on legitimate one-off BURSTS -- painting a
    /// 60-row feed evaluates ~120 bodies in the first second, which is layout,
    /// not pathology. A real storm sustains for many seconds; an initial paint
    /// does not. This is what keeps an always-on watch trustworthy instead of
    /// crying wolf on every launch (observed on the very first probe run).
    /// Override with COMMANDEM_RENDER_STORM_SECONDS.
    private static let stormConsecutive: Int = {
        if let s = ProcessInfo.processInfo.commandemEnv("RENDER_STORM_SECONDS"),
           let n = Int(s), n > 0 { return n }
        return 2
    }()

    private static let lock = NSLock()
    private static var counts: [String: Int] = [:]
    private static var lastNotified: [String: Date] = [:]
    /// Per-view run of consecutive over-threshold windows; reset when it drops.
    private static var streak: [String: Int] = [:]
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

        // Update per-view streaks first: a view only earns "STORM" once it has
        // stayed over threshold for stormConsecutive windows in a row.
        var runs: [String: Int] = [:]
        lock.lock()
        for (view, n) in snapshot where n >= threshold {
            streak[view, default: 0] += 1
            runs[view] = streak[view]
        }
        // Any instrumented view that did NOT breach this window resets.
        for view in streak.keys where (snapshot[view] ?? 0) < threshold {
            streak[view] = 0
        }
        lock.unlock()

        var worst: (view: String, rate: Int)?
        for (view, n) in snapshot {
            if n >= threshold {
                let run = runs[view] ?? 1
                if run >= stormConsecutive {
                    log("STORM \(view) re-rendered \(n)x in 1s (\(run)s sustained)")
                    persist("STORM \(view) \(n)/s (\(run)s)")
                    if worst == nil || n > worst!.rate { worst = (view, n) }
                } else {
                    // One-off burst (initial paint / a big list appearing).
                    // Logged for context, never alerted or persisted.
                    log("burst \(view) \(n)x in 1s (not yet sustained)")
                }
            } else if warnThreshold > 0 && n >= warnThreshold {
                // Log-only: visible in Console, no alert. Not persisted -- the
                // durable log is for sustained pathology, not routine churn.
                log("warn \(view) re-rendered \(n)x in 1s")
            }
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

    /// persist appends to a DURABLE log under the support dir. stderr only helps
    /// if someone happens to be watching Console; this is what makes an
    /// always-on watch actually useful -- a storm that happened at 2am is still
    /// there to read. Size-capped so it can never grow without bound.
    private static let stormLog: URL = ThemeStore.supportDir
        .appendingPathComponent("render_storms.log")
    private static let stormLogMaxBytes = 256 * 1024

    private static func persist(_ line: String) {
        let stamp = ISO8601DateFormatter().string(from: Date())
        guard let data = "\(stamp) \(line)\n".data(using: .utf8) else { return }
        let fm = FileManager.default
        try? fm.createDirectory(at: ThemeStore.supportDir, withIntermediateDirectories: true)
        // Rotate by truncation when oversized -- a diagnostic log, not an audit
        // trail; the recent tail is what matters.
        if let attrs = try? fm.attributesOfItem(atPath: stormLog.path),
           let size = attrs[.size] as? Int, size > stormLogMaxBytes {
            try? fm.removeItem(at: stormLog)
        }
        if let h = try? FileHandle(forWritingTo: stormLog) {
            defer { try? h.close() }
            h.seekToEndOfFile()
            h.write(data)
        } else {
            try? data.write(to: stormLog)
        }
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
