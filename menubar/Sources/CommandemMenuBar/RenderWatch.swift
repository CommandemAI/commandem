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

    /// Seconds the main thread may go unanswered before it counts as a HANG.
    ///
    /// This is the blind spot the body-counting tiers above structurally cannot
    /// see, and it is not hypothetical: on 2026-07-22 the app sat at 99.6% CPU
    /// with main pinned inside StackLayout.placeChildren/sizeThatFits -- stuck
    /// INSIDE one layout pass, evaluating no bodies at all. Every tier above
    /// stayed silent and the perf log flatlined mid-pass, so the freeze was only
    /// found by sampling the process by hand. Counting renders answers "is a
    /// view churning?"; this answers "is main still answering at all?", which
    /// catches ANY wedge -- runaway layout, a synchronous subprocess, a
    /// deadlock -- including causes we have not seen yet.
    ///
    /// 5s is far past any legitimate stall (even a heavy pane paint is ms) but
    /// short enough to name the freeze while it is still happening.
    /// Override with COMMANDEM_HANG_THRESHOLD_SECONDS; 0 disables the tier.
    private static let hangThreshold: TimeInterval = {
        if let s = ProcessInfo.processInfo.commandemEnv("HANG_THRESHOLD_SECONDS"),
           let n = TimeInterval(s), n >= 0 { return n }
        return 5
    }()

    private static let lock = NSLock()
    private static var counts: [String: Int] = [:]
    private static var lastNotified: [String: Date] = [:]
    /// Per-view run of consecutive over-threshold windows; reset when it drops.
    private static var streak: [String: Int] = [:]
    private static var started = false
    private static var onStorm: (@MainActor (String, Int) -> Void)?

    /// When the CURRENTLY-OUTSTANDING heartbeat was enqueued, or nil when main
    /// has serviced everything (i.e. it is responsive).
    ///
    /// This must be measured from ENQUEUE, not from "when main last answered".
    /// The first cut of this tracked the latter and produced a textbook false
    /// positive: heartbeats are only posted once per 1s sampler tick, so the
    /// gap since the last serviced beat grows to ~1s even when main answers in
    /// a millisecond -- which reported a "1.1s hang, recovered after 1.1s"
    /// every single second against a perfectly healthy app. A pending beat is
    /// the only honest evidence of a wedge; no pending beat means no stall.
    private static var beatSentAt: Date?
    /// True once the CURRENT hang episode has been reported (report once per
    /// episode, then again on recovery -- not every second for a 10-minute freeze).
    private static var hangReported = false

    /// shouldReportHang is the pure decision behind the heartbeat, split out so
    /// the policy is unit-testable without dispatch or wall-clock timing.
    static func shouldReportHang(since: TimeInterval, threshold: TimeInterval,
                                 alreadyReported: Bool) -> Bool {
        threshold > 0 && since >= threshold && !alreadyReported
    }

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
        // Format the hang threshold rather than truncating to Int: a sub-second
        // probe value (0.2) printed as "0s", which reads as DISABLED and is the
        // opposite of the truth.
        let ht = hangThreshold > 0 ? "\(hangThreshold)s" : "off"
        log("on (storm threshold \(threshold)/s, hang threshold \(ht))")
        schedule(on: DispatchQueue(label: "commandem.renderwatch", qos: .utility))
    }

    private static func schedule(on q: DispatchQueue) {
        q.asyncAfter(deadline: .now() + 1) {
            sample()
            schedule(on: q)
        }
    }

    private static func sample() {
        // Heartbeat first: it must run even in the windows where no view ticked
        // at all -- which is exactly what a layout wedge looks like.
        checkMainThread()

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

    /// checkMainThread posts a heartbeat to the main queue and reports when it
    /// goes unserviced past `hangThreshold`.
    ///
    /// Exactly ONE heartbeat is ever outstanding: while main is wedged the
    /// queued block stays pending, so we never pile up hundreds of blocks that
    /// would all fire (and thrash) the instant it frees. Recovery is reported
    /// from the block itself, which by definition runs the moment main is free
    /// again -- giving the true wedge duration.
    private static func checkMainThread() {
        guard hangThreshold > 0 else { return }
        let now = Date()

        lock.lock()
        // A stall exists only while a beat is still outstanding. No pending
        // beat => main serviced the last one => zero stall.
        let since = beatSentAt.map { now.timeIntervalSince($0) } ?? 0
        let report = shouldReportHang(since: since, threshold: hangThreshold,
                                      alreadyReported: hangReported)
        if report { hangReported = true }
        let arm = beatSentAt == nil
        if arm { beatSentAt = now }
        lock.unlock()

        if report {
            let s = String(format: "%.1f", since)
            log("HANG main thread unresponsive for \(s)s (no body evals => a layout/blocking wedge, not a render storm)")
            persist("HANG main unresponsive \(s)s")
            if ProcessInfo.processInfo.commandemEnv("RENDER_NO_NOTIFY") != "1" {
                postNotification(
                    title: "Commandem: app frozen",
                    body: "Main thread unresponsive for \(s)s. Sample or restart the app.")
            }
        }

        guard arm else { return }
        DispatchQueue.main.async {
            let t = Date()
            lock.lock()
            // True wedge duration: enqueue -> service.
            let stalled = beatSentAt.map { t.timeIntervalSince($0) } ?? 0
            let wasReported = hangReported
            beatSentAt = nil
            hangReported = false
            lock.unlock()
            if wasReported {
                let s = String(format: "%.1f", stalled)
                log("main thread recovered after \(s)s")
                persist("HANG recovered after \(s)s")
            }
        }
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
        postNotification(
            title: "Commandem: render storm",
            body: "\(view) render storm (\(rate)x/s). Sample or restart the app.")
    }

    /// postNotification is the shared alert path for both tiers (storm + hang).
    private static func postNotification(title: String, body: String) {
        func esc(_ s: String) -> String {
            s.replacingOccurrences(of: "\\", with: "\\\\")
                .replacingOccurrences(of: "\"", with: "\\\"")
        }
        let script = "display notification \"\(esc(body))\" with title \"\(esc(title))\""
        let p = Process()
        p.executableURL = URL(fileURLWithPath: "/usr/bin/osascript")
        p.arguments = ["-e", script]
        p.standardOutput = FileHandle.nullDevice
        p.standardError = FileHandle.nullDevice
        p.terminationHandler = { _ in }
        try? p.run()
    }
}
