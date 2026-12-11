import AppKit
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

    /// COMMANDEM_TRACE_CHANGES=1: make SwiftUI print WHICH property
    /// invalidated an instrumented body (`Self._printChanges()`). A render
    /// COUNT says a body ran; this says what ran it, which is what separates
    /// a named fix from the unnamed kind. Off by default -- _printChanges is
    /// expensive enough to distort the thing it measures.
    static let traceChanges: Bool =
        ProcessInfo.processInfo.commandemEnv("TRACE_CHANGES") == "1"

    /// Under COMMANDEM_TRACE_CHANGES, name the UserDefaults KEYS that changed.
    ///
    /// @AppStorage observes UserDefaults' GLOBAL change notification, so every
    /// @AppStorage property in a view invalidates together on ANY defaults
    /// write -- which is why the window body's change log names all eighteen
    /// of them at once and never says which one moved. This diffs the suite
    /// across notifications so the actual writer can be named and stopped.
    static func startDefaultsTrace() {
        guard traceChanges else { return }
        var prev = UserDefaults.standard.dictionaryRepresentation()
        NotificationCenter.default.addObserver(
            forName: UserDefaults.didChangeNotification,
            object: nil, queue: .main) { _ in
            let now = UserDefaults.standard.dictionaryRepresentation()
            var changed: [String] = []
            for (k, v) in now where !k.hasPrefix("Apple") && !k.hasPrefix("NS") {
                let before = prev[k]
                if before == nil || String(describing: before!) != String(describing: v) {
                    changed.append(k)
                }
            }
            prev = now
            if !changed.isEmpty {
                FileHandle.standardError.write(
                    ("commandem-defaults-change: " + changed.sorted().joined(separator: ",") + "\n")
                        .data(using: .utf8)!)
            }
        }
    }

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

    /// Seconds of main-thread wedge that counts as a STALL -- the sub-HANG
    /// tier. The 2026-07-26 switch-probe session exposed the gap: every
    /// 1-4.9s lag the user actually felt was structurally invisible (HANG
    /// fires at 5s), and by the time a stall is over there is nothing left
    /// to sample. So: (a) the heartbeat's SERVICE side logs any wedge that
    /// lasted >= this threshold with its TRUE duration (measured
    /// enqueue -> service, so a healthy main -- which services in
    /// microseconds -- can never false-positive); (b) the sampler side
    /// mid-captures a stall it catches still in flight, cooldown-gated so a
    /// recurring stall can't spam hang_samples/. Logged only, never
    /// notified (warn-tier philosophy: wasted time that isn't a freeze).
    /// COMMANDEM_STALL_THRESHOLD_SECONDS overrides; 0 disables the tier.
    private static let stallThreshold: TimeInterval = {
        if let s = ProcessInfo.processInfo.commandemEnv("STALL_THRESHOLD_SECONDS"),
           let n = TimeInterval(s), n >= 0 { return n }
        return 1
    }()

    /// Minimum gap between stall-triggered self-samples. A pre-fix beacon
    /// switch stalled 3-6s EVERY time; without a cooldown each one would
    /// burn a capture slot and churn disk.
    private static let stallSampleCooldown: TimeInterval = 180
    /// One capture request per outstanding heartbeat, shared by both tiers.
    /// A request is best-effort; it does not prove a sample file exists.
    private static var sampleBudget = SampleBudget()

    /// Seconds of CONTINUOUS main-thread wedge after which the app auto-restarts
    /// itself onto the current build, instead of leaving you staring at a frozen
    /// window with no way to act.
    ///
    /// A frozen Commandem locks you out entirely -- the menu, every button, the
    /// relaunch item all live on the wedged main thread -- so the escape today
    /// is to leave for VS Code / kill it from a terminal. This closes that: at
    /// 30s (6x the report threshold, far past any legitimate main-thread work,
    /// which is milliseconds) the wedge is unambiguously a hang, and a restart
    /// is strictly better than a permanent lockout. Durable state (registry,
    /// settings) survives; the only loss is the in-flight chat stream, which the
    /// freeze already took. The recovery runs from the BACKGROUND sampler and
    /// hard-exits (main can't be asked to terminate cleanly -- it's wedged),
    /// after spawning a detached relauncher. COMMANDEM_HANG_RECOVER_SECONDS
    /// overrides; 0 disables (report-only, the old behavior).
    private static let recoverThreshold: TimeInterval = {
        if let s = ProcessInfo.processInfo.commandemEnv("HANG_RECOVER_SECONDS"),
           let n = TimeInterval(s), n >= 0 { return n }
        return 30
    }()

    private static let lock = NSLock()
    private static var counts: [Recorder: Int] = [:]
    private static var lastNotified: [Recorder: Date] = [:]
    /// Consecutive over-threshold samples for each view in its host.
    private static var streak: [Recorder: Int] = [:]
    private static var started = false
    private static var onStorm: (@MainActor (Recorder, Int) -> Void)?

    /// Legacy screen breadcrumbs for exception reports.
    private static var lastContext = "?"

    /// mark records a screen breadcrumb for the exception logger. Call from a pane
    /// body via `let _ = RenderWatch.mark("chat")`. No-op when disabled.
    @discardableResult
    static func mark(_ context: String) -> Int {
        guard enabled else { return 0 }
        lock.lock()
        lastContext = context
        lock.unlock()
        return 0
    }

    /// The Work pane (plan, monitor, ...) on screen over the detail tab, "" when none.
    /// The detail tab keeps rendering behind an open Work pane, so a stall in the Plan
    /// board read "detail:Chat" (fable audit 2026-11-29). Reports name both.
    private static var lastPane = ""

    @discardableResult
    static func markPane(_ pane: String) -> Int {
        guard enabled else { return 0 }
        lock.lock()
        lastPane = pane
        lock.unlock()
        return 0
    }

    struct Context: Hashable, Sendable {
        var window: String = "?"
        var pane: String = "?"

        static let unknown = Self()

        /// Retain only the labels shared by every observation in the interval.
        func merging(_ other: Self) -> Self {
            Self(window: window == other.window ? window : "?",
                 pane: window == other.window && pane == other.pane ? pane : "?")
        }
    }

    struct Recorder: Hashable, Sendable {
        let view: String
        let context: Context
    }

    // Scoped to one outstanding heartbeat. A label describes activity observed
    // while main was busy. The stack capture is separate evidence about the cause.
    private static var beatActivity: Context?
    private static var activeLayout: Context?

    private static func recordActivityLocked(_ context: Context) {
        guard beatSentAt != nil else { return }
        beatActivity = beatActivity?.merging(context) ?? context
    }

    static func recordLayout(_ context: Context) {
        guard enabled, Thread.isMainThread else { return }
        lock.withLock { recordActivityLocked(context) }
    }

    struct LayoutScope {
        fileprivate let previous: Context?
    }

    /// Some measured layout calls can still be in flight when the beat starts.
    /// Keep their context until they return, including through nested layout.
    static func beginLayout(_ context: Context) -> LayoutScope? {
        guard enabled, Thread.isMainThread else { return nil }
        return lock.withLock {
            let scope = LayoutScope(previous: activeLayout)
            activeLayout = context
            recordActivityLocked(context)
            return scope
        }
    }

    static func endLayout(_ scope: LayoutScope?) {
        guard let scope else { return }
        lock.withLock { activeLayout = scope.previous }
    }

    static func windowTaggedLine(_ line: String, window: () -> String? = { nil }) -> String {
        // Include the stderr counterparts that predate the durable event names.
        guard line.hasPrefix("STORM ") || line.hasPrefix("STALL ") || line.hasPrefix("HANG ")
                || line.hasPrefix("main thread recovered after ") || line.hasPrefix("RECOVER ")
                || line.hasPrefix("restart WITHHELD ") || line.hasPrefix("restart DEFERRED ")
        else { return line }
        return line + " window=" + (window() ?? "?")
    }

    /// "detail:Chat" alone, or "detail:Chat+pane:plan" when a Work pane is open. Pure.
    static func composeContext(detail: String, pane: String) -> String {
        pane.isEmpty ? detail : "\(detail)+pane:\(pane)"
    }

    /// Must be called with `lock` held.
    private static var contextLabelLocked: String { composeContext(detail: lastContext, pane: lastPane) }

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

    /// Our CPU seconds when the outstanding beat was armed, so the wedge-vs
    /// -starvation question can be answered with our OWN consumption rather
    /// than a machine-wide loadavg proxy.
    private static var beatCPUAt: Double = 0
    /// True once the CURRENT hang episode has been reported (report once per
    /// episode, then again on recovery -- not every second for a 10-minute freeze).
    private static var hangReported = false
    /// One deferral log line per wedge episode (reset when main services the
    /// beat, alongside hangReported).
    private static var restartDeferLogged = false
    /// Main-thread reading at the previous tick (for the per-tick CPU delta),
    /// the live verdict from the latest tick, and the verdict of this
    /// episode's stack sample (set when its report lands, cleared when main
    /// services the beat).
    private static var lastMainReading: (at: Date, cpu: Double)?
    private static var liveMainVerdict = MainThreadVerdict.unknown
    private static var sampleMainVerdict = MainThreadVerdict.unknown
    private static var withheldLogged = false
    /// Whether THIS wedge episode has been saturated at any tick (seeded when
    /// the beat is armed, OR-ed each tick while it is outstanding). The
    /// restart bar keys on this, never on the instantaneous read: the 08:10Z
    /// field wedge BEGAN saturated but load dipped by the 30s decision, so
    /// the instantaneous test skipped the deferral and destroyed the owner's
    /// session at the exact moment starvation was lifting. A wedge that
    /// started (or ever ran) saturated gets the elevated bar, period.
    private static var episodeSaturated = false
    /// Sticky per wedge episode: main's run loop was seen in an event-tracking
    /// or modal mode (an NSMenu / panel tracking loop). Such a stretch is main
    /// WAITING for the user, not wedged, and must not count as a STALL.
    private static var episodeModal = false
    /// True once auto-recovery has fired for the current wedge (fire once; the
    /// process is exiting anyway, but this guards a double-spawn if two sampler
    /// ticks race the threshold).
    private static var recovering = false
    /// Set at start() when this launch followed a recent auto-restart -- the
    /// loop-breaker that turns auto-restart off for a session that keeps freezing.
    private static var recoveryDisabledThisSession = false

    /// The window within which a fresh launch is treated as "just auto-restarted"
    /// (so a freeze recurring inside it disables further auto-restarts).
    private static let loopGuardWindow: TimeInterval = 90
    private static let restartMarker: URL = ThemeStore.supportDir
        .appendingPathComponent("last_auto_restart")

    /// recentlyAutoRestarted reports whether an auto-restart wrote its marker
    /// within loopGuardWindow -- i.e. we are likely in a freeze/restart loop.
    private static func recentlyAutoRestarted() -> Bool {
        guard let raw = try? String(contentsOf: restartMarker, encoding: .utf8),
              let secs = TimeInterval(raw.trimmingCharacters(in: .whitespacesAndNewlines))
        else { return false }
        let age = Date().timeIntervalSince1970 - secs
        return age >= 0 && age < loopGuardWindow
    }

    /// shouldReportHang is the pure decision behind the heartbeat, split out so
    /// the policy is unit-testable without dispatch or wall-clock timing.
    static func shouldReportHang(since: TimeInterval, threshold: TimeInterval,
                                 alreadyReported: Bool) -> Bool {
        threshold > 0 && since >= threshold && !alreadyReported
    }

    /// shouldRecover is the escalation decision: a wedge outstanding past the
    /// (larger) recover threshold triggers an auto-restart, once. Pure, so the
    /// policy is unit-testable without a real freeze.
    static func shouldRecover(since: TimeInterval, threshold: TimeInterval,
                              alreadyRecovering: Bool) -> Bool {
        shouldRecover(since: since, threshold: threshold,
                      alreadyRecovering: alreadyRecovering, saturated: false)
    }

    /// How much the restart bar RISES while the machine is saturated. The
    /// 2026-08-14 A/B convicted default-priority contention as the wedge
    /// amplifier: under a pegged machine the app's own work measures in
    /// milliseconds (probes) with layout=+0/s -- main is STARVED, not stuck
    /// -- and auto-restarting destroys session state for a cause the restart
    /// cannot fix (it also fed the freeze-restart loop: each restart emptied
    /// the ChatRegistry). So saturation DEFERS the restart (4x the bar,
    /// 30s -> 120s by default) rather than suppressing it: an app genuinely
    /// wedged under load still recovers, later, and the deferral is logged.
    static let saturatedRecoverMultiplier: Double = 4

    static func shouldRecover(since: TimeInterval, threshold: TimeInterval,
                              alreadyRecovering: Bool, saturated: Bool) -> Bool {
        shouldRecover(since: since, threshold: threshold,
                      alreadyRecovering: alreadyRecovering, saturated: saturated,
                      starved: false)
    }

    /// Optional starvation suppression, exercised by the pure policy tests.
    /// Production calls the saturation-only overload above, so this suppressor
    /// does not control actual auto-restarts. That omission dates to its
    /// introduction in 5b955524c, despite the original documentation claiming
    /// otherwise. Preserve bounded recovery until the discriminator can tell
    /// blocking under load from descheduling: both can have low process CPU,
    /// and the whole-episode average does not immediately track resumption.
    static func shouldRecover(since: TimeInterval, threshold: TimeInterval,
                              alreadyRecovering: Bool, saturated: Bool,
                              starved: Bool) -> Bool {
        guard threshold > 0, !alreadyRecovering else { return false }
        if starved { return false }
        let bar = saturated ? threshold * saturatedRecoverMultiplier : threshold
        return since >= bar
    }

    /// How long a saturated episode whose main thread is DESCHEDULED (runnable
    /// but starved, per `MainThreadVerdict`) is allowed to run before the
    /// restart is permitted anyway. 2026-11-25: a restart at 126 s could not
    /// give the app CPU, cost 14 chats, and failed to relaunch; two earlier
    /// hangs in the same episode (8 s, 18 s) recovered on their own. The 15
    /// minute value is a judgment, not a measurement.
    static let descheduledRestartCeiling: TimeInterval = 900

    /// The production decision: the saturation-deferral policy plus the
    /// main-thread verdict. A saturated episode whose main is descheduled is
    /// not restarted until `ceiling`; every other verdict (blocked, running,
    /// unknown) keeps today's bounded restart.
    static func shouldRecover(since: TimeInterval, threshold: TimeInterval,
                              alreadyRecovering: Bool, saturated: Bool,
                              mainVerdict: MainThreadVerdict,
                              ceiling: TimeInterval = descheduledRestartCeiling) -> Bool {
        guard shouldRecover(since: since, threshold: threshold,
                            alreadyRecovering: alreadyRecovering, saturated: saturated) else { return false }
        if saturated, mainVerdict == .descheduled, since < ceiling { return false }
        return true
    }

    /// Observe the actual restart decision, rather than treating the low-CPU
    /// heuristic as proof that main was descheduled. Production uses bounded
    /// saturation deferral: the starvation suppressor is not applied there.
    /// CPU is for the whole process since heartbeat enqueue, not main-thread
    /// CPU or the latest sampler interval. Keep this disclosure with any
    /// future recovery-policy change (see docs/hang-recovery-audit.md).
    struct RecoveryObservation {
        let wallSeconds: TimeInterval
        let cpuSeconds: Double?
        let liveSaturated: Bool
        let episodeSaturated: Bool
        let lowCPUHeuristic: Bool
        let threshold: TimeInterval
        let enabled: Bool
        let alreadyRecovering: Bool
        let restart: Bool

        var note: String {
            let validCPU = cpuSeconds.flatMap { $0.isFinite && $0 >= 0 ? $0 : nil }
            let cpu = validCPU.map { String(format: "%.3fs", $0) } ?? "unavailable"
            let ratio = validCPU.flatMap { value -> String? in
                guard wallSeconds.isFinite, wallSeconds > 0 else { return nil }
                return String(format: "%.3f", value / wallSeconds)
            } ?? "unavailable"
            let bar = episodeSaturated ? threshold * saturatedRecoverMultiplier : threshold
            return "recovery[policy=saturation-deferral starvationSuppression=0"
                + " enabled=\(enabled ? 1 : 0) alreadyRecovering=\(alreadyRecovering ? 1 : 0)"
                + " restart=\(restart ? 1 : 0) threshold=\(String(format: "%.1fs", threshold))"
                + " bar=\(String(format: "%.1fs", bar))"
                + " liveSaturated=\(liveSaturated ? 1 : 0) episodeSaturated=\(episodeSaturated ? 1 : 0)"
                + " lowCPUHeuristic=\(lowCPUHeuristic ? 1 : 0)"
                + " cpuScope=process cpuWindow=episode cpu=\(cpu)"
                + " wall=\(String(format: "%.3fs", wallSeconds)) ratio=\(ratio)]"
        }
    }

    /// Pure episode-saturation fold (the 08:10Z defect's specification,
    /// test-pinned): a new episode seeds with the ENTRY saturation; while the
    /// beat is outstanding, any saturated tick marks the episode and a later
    /// dip never unmarks it -- the restart bar keys on the episode, not the
    /// instantaneous read at decision time.
    static func foldEpisodeSaturation(current: Bool, armingNow: Bool,
                                      beatOutstanding: Bool, tickSaturated: Bool) -> Bool {
        if armingNow { return tickSaturated }
        if beatOutstanding { return current || tickSaturated }
        return current
    }

    /// OUR OWN CPU consumption, in seconds (user + system, whole process).
    ///
    /// This includes background threads; it is not main-thread CPU. Low CPU
    /// can reflect blocking or contention, while background work can mask a
    /// starved main. The reading is an input to a heuristic, not attribution.
    static func processCPUSeconds() -> Double {
        var u = rusage()
        guard getrusage(RUSAGE_SELF, &u) == 0 else { return 0 }
        func secs(_ t: timeval) -> Double { Double(t.tv_sec) + Double(t.tv_usec) / 1e6 }
        return secs(u.ru_utime) + secs(u.ru_stime)
    }

    /// Low process CPU during an unresponsive heartbeat on a loaded host?
    ///
    /// Pure, so the policy is testable without a real freeze or a loaded box.
    /// Below this ratio the whole process consumed little CPU. Four field
    /// captures on 2026-08-21 showed main idle in mach_msg (~900KB total),
    /// motivating the sampling guard. Those examples do not make this a
    /// discriminator for every future hang; blocking can also consume little.
    ///
    /// 0.20 is deliberately generous. A real wedge on one core reads ~1.0; a
    /// starved process reads near 0. Anything in between is treated as a
    /// genuine wedge, because the cost of a wrong SKIP (missing a real freeze
    /// capture) is much higher than the cost of a wrong capture.
    static let starvedCPURatio: Double = 0.20

    static func isStarved(cpuDelta: Double, wallDelta: Double) -> Bool {
        isStarved(cpuDelta: cpuDelta, wallDelta: wallDelta, saturated: true)
    }

    /// STARVED needs BOTH: no CPU consumed AND a machine with none to give.
    ///
    /// The first version tested CPU alone, and that was wrong in a way that
    /// cost real evidence. A main thread BLOCKED on IPC -- an XPC round-trip
    /// to the open/save panel service, a lock, a synchronous read -- burns no
    /// CPU either, so it is indistinguishable from descheduling on that
    /// signal. On 2026-08-21 the owner hit a multi-second hang clicking
    /// "Choose…" in Add Project at load 4.7/16c (29%), and this returned true
    /// and SKIPPED THE SAMPLE: the one capture that would have named the
    /// blocking call was suppressed by the guard meant to avoid useless ones.
    ///
    /// The load guard avoids that quiet-host false positive. It does not
    /// distinguish a blocked main on a loaded host from scheduler contention.
    /// The caller also supplies sticky episode saturation and a CPU average
    /// since heartbeat enqueue, so neither input describes only this tick.
    static func isStarved(cpuDelta: Double, wallDelta: Double, saturated: Bool) -> Bool {
        guard wallDelta > 0.5 else { return false }   // too short to judge
        guard saturated else { return false }         // idle machine => blocked, not starved
        return cpuDelta / wallDelta < starvedCPURatio
    }

    /// True when 1-minute loadavg exceeds 0.6/core (calibrated from the
    /// 2026-07-17 incident; the same threshold `commandem pressure` uses).
    /// This governs the restart-deferral rule only. The log label SATURATED
    /// uses the stricter `loadLabelSaturatedPerCore`, because 0.6 is the
    /// ordinary state of this machine and labelled every line.
    static func machineSaturated() -> Bool {
        var la = [Double](repeating: 0, count: 3)
        guard getloadavg(&la, 3) == 3 else { return false }
        let cores = ProcessInfo.processInfo.activeProcessorCount
        return la[0] / Double(max(cores, 1)) > 0.6
    }

    /// Whole milliseconds of a measured wedge, for the `ms=` field on STALL lines
    /// (the `%.1f` seconds field cannot show a 150-400 ms stall).
    static func stallMillis(_ seconds: TimeInterval) -> Int { Int((seconds * 1000).rounded()) }

    /// shouldLogStall: the service-side decision -- a completed wedge of
    /// `duration` logs as a STALL when the tier is on, it met the threshold,
    /// and the HANG tier didn't already own the episode (a >=5s wedge logs
    /// as HANG + recovery, not twice). Pure for tests.
    static func shouldLogStall(duration: TimeInterval, threshold: TimeInterval,
                               hangReported: Bool) -> Bool {
        threshold > 0 && duration >= threshold && !hangReported
    }

    /// shouldSampleStall: the sampler-side decision -- mid-capture a stall
    /// still in flight, once per episode, cooldown-gated across episodes.
    /// Pure for tests.
    static func shouldSampleStall(since: TimeInterval, threshold: TimeInterval,
                                  alreadySampled: Bool,
                                  lastSample: Date?, cooldown: TimeInterval,
                                  now: Date) -> Bool {
        guard threshold > 0, since >= threshold, !alreadySampled else { return false }
        if let last = lastSample, now.timeIntervalSince(last) < cooldown { return false }
        return true
    }

    enum SampleTier: Equatable { case stall, hang }

    enum SampleRequest: Equatable {
        case requested, alreadyRequested, skippedLowCPU, captureBusy, ineligible, episodeEnded

        var notificationNote: String {
            switch self {
            case .requested: return " Stack capture requested (hang_samples/)."
            case .alreadyRequested: return " Stack capture already requested for this episode."
            case .captureBusy: return " Stack capture deferred while another diagnostic capture is active."
            case .skippedLowCPU: return " Stack capture skipped by the low-CPU/load heuristic; cause unresolved."
            case .ineligible: return " Stack capture not eligible at request time."
            case .episodeEnded: return " Heartbeat episode ended before the stack capture request."
            }
        }
    }

    /// Production budget transition, evaluated under `lock` at each request
    /// site. Low CPU/load remains context, not a reason to discard the stack
    /// that can distinguish blocked work from scheduler contention. Recovery
    /// decisions are separate and retain their existing policy.
    /// Expected/current beat identity also rejects a stale sampler snapshot
    /// after main services the beat or another heartbeat is armed.
    struct SampleBudget {
        var episodeSampled = false
        var lastStallSampleAt: Date?
        private(set) var captureActive = false

        var lastOnsetAt: Date?
        /// Harness onset claim: one capture at a time, and not within 5 s of the last onset one.
        /// Storm-tripwire claim: one capture at a time; skipped when busy.
        mutating func claimStorm() -> Bool {
            guard !captureActive else { return false }
            captureActive = true
            return true
        }

        mutating func claimOnset(now: Date) -> Bool {
            guard !captureActive else { return false }
            if let last = lastOnsetAt, now.timeIntervalSince(last) < 5 { return false }
            captureActive = true; lastOnsetAt = now
            return true
        }
        mutating func completeEpisode() { episodeSampled = false }
        mutating func completeCapture() { captureActive = false }

        mutating func claimRequest(tier: SampleTier, expectedBeat: Date?,
                                   currentBeat: Date?, starved: Bool,
                                   threshold: TimeInterval, cooldown: TimeInterval,
                                   now: Date) -> SampleRequest {
            guard let expectedBeat, currentBeat == expectedBeat else { return .episodeEnded }
            guard !episodeSampled else { return .alreadyRequested }
            guard !captureActive else { return .captureBusy }
            let since = now.timeIntervalSince(expectedBeat)
            let eligible = tier == .stall
                ? RenderWatch.shouldSampleStall(since: since, threshold: threshold,
                                               alreadySampled: false, lastSample: lastStallSampleAt,
                                               cooldown: cooldown, now: now)
                : RenderWatch.shouldReportHang(since: since, threshold: threshold, alreadyReported: false)
            guard eligible else { return .ineligible }
            episodeSampled = true; captureActive = true
            if tier == .stall { lastStallSampleAt = now }
            return .requested
        }
    }

    private static func requestSelfSample(tier: SampleTier, expectedBeat: Date?,
                                          starved: Bool, context: String) -> SampleRequest {
        lock.lock()
        let request = sampleBudget.claimRequest(tier: tier, expectedBeat: expectedBeat,
                                               currentBeat: beatSentAt, starved: starved,
                                               threshold: tier == .stall ? stallThreshold : hangThreshold,
                                               cooldown: stallSampleCooldown, now: Date())
        lock.unlock()
        if request == .requested { captureSelfSample(context: context) }
        return request
    }

    #if DEBUG
    /// Harness-only (HarnessStallOnset): stack-sample a stall `sinceSeconds` after it began.
    static func requestOnsetSample(sinceSeconds: Double) {
        lock.lock()
        let activity = beatActivity ?? .unknown
        let ctx = activity.pane
        let claimed = sampleBudget.claimOnset(now: Date())
        lock.unlock()
        let line = String(format: "STALL onset %.2fs pane=%@ sample=%@ phases=[%@]", sinceSeconds, ctx,
                          claimed ? "requested" : "skipped(busy or <5s since last)", HarnessPhase.summary())
        log(line, window: activity.window); persist(line, window: activity.window)
        if claimed { captureSelfSample(context: "onset-" + ctx) }
    }
    #endif

    /// tick records one body evaluation of `view`. Cheap (a locked dict bump);
    /// a no-op when disabled.
    static func tick(_ view: String, context: Context = .unknown) {
        guard enabled else { return }
        lock.lock()
        counts[Recorder(view: view, context: context), default: 0] += 1
        if beatSentAt != nil, Thread.isMainThread { recordActivityLocked(context) }
        cumulative[view, default: 0] += 1
        cumulativeByPane[context.pane, default: [:]][view, default: 0] += 1
        lock.unlock()
    }

    /// Lifetime body-eval totals (never reset by the sampler window). The
    /// per-second `counts` answer "is a storm happening NOW"; these answer the
    /// question that ran the 2026-08 freeze campaign in circles -- "which view
    /// evaluates HOW OFTEN over a whole run" -- which no per-window snapshot
    /// can, because a steady 8/s driver never crosses any storm threshold.
    /// The soak logs this table at run end (evalReport), turning every soak
    /// into a rate census for free.
    private static var cumulative: [String: Int] = [:]

    static func cumulativeSnapshot() -> [String: Int] {
        lock.withLock { cumulative }
    }

    /// The same lifetime totals split by the HOSTING PANE tag the recorder
    /// already carries ("bridge", "plan", "detail:chat", "admiral", "sidebar",
    /// "?" for an unscoped view): pane -> view -> count. `cumulative` sums
    /// these across panes, so per-screen render rates need no view-to-screen
    /// table (Mission m-e1c2f028, Admiral coupling study).
    private static var cumulativeByPane: [String: [String: Int]] = [:]

    static func cumulativePaneSnapshot() -> [String: [String: Int]] {
        lock.withLock { cumulativeByPane }
    }

    /// The work pane on screen over the detail tab ("" when none), as last marked.
    static var shownWorkPane: String { lock.withLock { lastPane } }

    /// The lifetime totals, sorted busiest-first, formatted "Name xN".
    static func evalReport(top n: Int = 12) -> String {
        cumulativeSnapshot().sorted { a, b in a.value == b.value ? a.key < b.key : a.value > b.value }
            .prefix(n).map { "\($0.key) x\($0.value)" }.joined(separator: ", ")
    }

    /// Exact lifetime count for deterministic layout probes. Callers take a
    /// before/after delta, so production counters never need to be reset.
    static func evaluationCount(for view: String) -> Int {
        lock.lock(); defer { lock.unlock() }
        return cumulative[view, default: 0]
    }

    /// start begins the background sampler (idempotent). `onStorm`, if given,
    /// is invoked on the main actor with (view, rate) for the in-app surface.
    /// Record an ObjC exception before AppKit kills us for it.
    ///
    /// THE GAP THIS CLOSES. On 2026-08-21 04:04 the app died with
    /// EXC_BREAKPOINT via `+[NSApplication _crashOnException:]`: AppKit raised
    /// inside `-[NSWindow _postWindowNeedsUpdateConstraints]`, reached from
    /// `GraphHost.graphInvalidation -> NSHostingView.requestUpdate ->
    /// setNeedsUpdateConstraints`, i.e. a SwiftUI graph invalidation fired
    /// DURING the window's constraint-update pass. The .ips report names the
    /// AppKit frames and nothing of ours -- no pane, no mode, no idea which
    /// surface was on screen -- which is the same blindness the hang pipeline
    /// was built to remove, still open for crashes.
    ///
    /// So the crash now writes one line to the SAME durable log the wedges use,
    /// carrying the context the report lacks: exception name, reason, and our
    /// pane/mode. The handler runs on the crashing thread with the process
    /// already doomed, so it does the least possible work -- format a string,
    /// append it -- and never allocates a sample or touches main.
    ///
    /// This does NOT stop the crash, deliberately. Suppressing AppKit's
    /// reentrancy exception (via NSApplicationCrashOnExceptions) would leave
    /// the view tree in the inconsistent state the guard exists to catch. The
    /// aim is a diagnosable crash, not a hidden one.
    static func installExceptionLogger() {
        NSSetUncaughtExceptionHandler { ex in
            RenderWatch.persistExceptionSynchronously(ex, kind: "CRASH", via: "uncaught")
        }
        // Both 2026-12-10 .ips files trap in +[NSApplication
        // _crashOnException:] from the display cycle (_NSViewLayout,
        // _NSViewUpdateConstraints); the uncaught handler above never ran,
        // so no CRASH line and no reason. Hook that class method to write
        // the reason first. reportException: is hooked too, but only as an
        // "EXCEPTION reported" line: a reported exception is not a crash,
        // and render_storms.log feeds the release bar.
        // UNVERIFIED until seen firing in the VM.
        ExceptionHooks.install()
    }

    /// One line with the exception reason, written with write(2) and fsync
    /// before returning, because on the crash path the next step is the trap.
    /// Takes no blocking lock: recent reassigns are read with a try-lock.
    static func persistExceptionSynchronously(_ ex: NSException, kind: String, via: String,
                                              to dest: URL? = nil) {
        let ctx = contextForCrash()
        let reason = (ex.reason ?? "").prefix(600).replacingOccurrences(of: "\n", with: " ")
        let stack = ex.callStackSymbols.prefix(12).joined(separator: " | ")
        let recent = HostReassignLog.tryRecentWithin(seconds: 2)
            .map { $0.suffix(6).joined(separator: ";") } ?? "unknown(lock held)"
        let line = "\(stampFormatter.string(from: Date())) \(processTag) \(kind) exception(\(via)) "
            + "\(ex.name.rawValue): \(reason) pane=\(ctx) reassigns=\(recent) stack=\(stack)\n"
        let target = dest ?? stormLog
        let fd = open(target.path, O_WRONLY | O_APPEND | O_CREAT, 0o600)
        guard fd >= 0 else { return }
        line.utf8CString.withUnsafeBufferPointer { buf in
            _ = write(fd, buf.baseAddress, buf.count - 1)
        }
        fsync(fd)
        close(fd)
    }

    /// The chatgen storm tripwire fired (HostReassignLog). Only once the
    /// watch is running (tests never touch the real log); the line, the
    /// file IO and the sample request all run on eventLogQueue, never main;
    /// the sample is skipped while another capture is in flight.
    static func reportChatGenStorm(_ desc: String) {
        lock.lock(); let armed = started; lock.unlock()
        guard armed else { return }
        let occurredAt = Date()
        eventLogQueue.async {
            let recent = HostReassignLog.recentWithin(seconds: 5).count
            lock.lock(); let claimed = sampleBudget.claimStorm(); lock.unlock()
            let line = "STORM chatgen >20 remounts in 5s last=\(desc) recent=\(recent) "
                + "sample=\(claimed ? "requested" : "skipped(capture busy)")"
            log(line); persist(line + loadNote(), occurredAt: occurredAt)
            if claimed { captureSelfSample(context: "storm-chatgen") }
        }
    }

    /// The on-screen context, read without blocking: a crash handler that
    /// deadlocks on a held lock reports nothing at all.
    static func contextForCrash() -> String {
        guard lock.try() else { return "unknown(lock held)" }
        defer { lock.unlock() }
        return lastContext.isEmpty ? "unknown" : contextLabelLocked
    }

    /// persist() is private and main-agnostic; the crash path needs the same
    /// file from an arbitrary thread.
    static func persistFromAnyThread(_ line: String) { persist(line) }

    #if DEBUG
    /// Test seam: persist to an EXPLICIT file instead of the process-global
    /// stormLog. Exists because the crash-logger test used to write its probe
    /// line into the OWNER'S REAL render_storms.log (41 "CRASH ... probe
    /// pane=unit-test" lines accumulated) -- the exact file the release bar's
    /// quiet-week evidence reads. stormLog is a once-resolved static let, so
    /// env redirection inside a test is unreliable; injection is the honest
    /// seam. Production paths never call this.
    static func persistForTesting(_ line: String, to url: URL, window: String? = nil) {
        persist(line, to: url, window: window)
    }
    #endif

    #if DEBUG
    static var stallThresholdForTesting: TimeInterval { stallThreshold }
    static var stormLogURLForTesting: URL { stormLog }
    #endif

    #if DEBUG
    /// Test seam: hold the same lock the crash path contends on.
    static func withLockHeldForTesting(_ body: () -> Void) {
        lock.lock(); defer { lock.unlock() }
        body()
    }
    #endif

    static func start(onStorm: (@MainActor (Recorder, Int) -> Void)? = nil) {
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
        var rt = recoverThreshold > 0 ? "\(recoverThreshold)s" : "off"
        // Loop-breaker: if THIS launch came right after an auto-restart, a freeze
        // is happening at/near launch and restarting again would loop forever.
        // Disable auto-restart for this session (report-only) so a genuinely
        // broken build fails loudly instead of thrashing. AppUpdateWatch's
        // "Relaunch to update" still lets the user move to a fixed build.
        if recoverThreshold > 0, recentlyAutoRestarted() {
            recoveryDisabledThisSession = true
            rt = "off (loop guard: restarted <\(Int(loopGuardWindow))s ago)"
            if ProcessInfo.processInfo.commandemEnv("RENDER_NO_NOTIFY") != "1" {
                postNotification(title: "Commandem: auto-restart paused",
                                 body: "A freeze recurred right after restarting. Auto-restart is off this session.")
            }
        }
        #if DEBUG
        HarnessStallOnset.startIfHarness()
        HarnessRunLoopSpans.startIfHarness()
        #endif
        let st = stallThreshold > 0 ? "\(stallThreshold)s" : "off"
        log("on (storm threshold \(threshold)/s, stall threshold \(st), hang threshold \(ht), auto-restart \(rt))")
        #if DEBUG
        // The debug-symbol FIELD DAY marker (owner-approved, 2026-08-13):
        // when a DEBUG build runs as the installed app, say so loudly and
        // durably -- (a) any slow-feeling moment is attributable to the
        // diagnostic build, and (b) the release bar's quiet-week clock must
        // NOT count days run on it. One line at startup; the WATCH beacon
        // carries the same tag every 15 minutes so a log excerpt can never
        // be mistaken for release evidence.
        log("DIAGNOSTIC BUILD: debug symbols; wedge samples self-name; quiet-week clock paused")
        persist("DIAGNOSTIC debug build running -- field-day instrumentation; quiet-week clock does NOT run on this build")
        #endif
        MainThreadVerdict.captureMainThreadPort()
        // Report how the previous auto-restart's relaunch ended, once, after the
        // helper had time to finish writing its receipt.
        DispatchQueue.global(qos: .utility).asyncAfter(deadline: .now() + 10) {
            if let line = RecoveryRelaunch.consumeReceipt() { persist("RELAUNCH-RECEIPT " + line) }
        }
        let samplerQueue = DispatchQueue(label: "commandem.renderwatch", qos: .utility)
        lock.lock()
        samplerGeneration += 1
        let generation = samplerGeneration
        sampler = samplerQueue
        lock.unlock()
        schedule(on: samplerQueue, generation: generation)
        #if DEBUG
        debugFreezeIfRequested()
        #endif
    }

    #if DEBUG
    /// TEST-ONLY (never compiled into a release build): when
    /// COMMANDEM_DEBUG_FREEZE_MS is set, wedge the MAIN thread once, a few
    /// seconds after launch, so the hang tier + auto-recovery can be verified
    /// end to end without waiting for a real freeze. Debug-gated so a deliberate
    /// main-thread block can never ship.
    private static func debugFreezeIfRequested() {
        guard let s = ProcessInfo.processInfo.commandemEnv("DEBUG_FREEZE_MS"),
              let ms = Int(s), ms > 0 else { return }
        DispatchQueue.main.asyncAfter(deadline: .now() + 4) {
            FileHandle.standardError.write(Data("commandem-renderwatch: DEBUG freezing main for \(ms)ms\n".utf8))
            Thread.sleep(forTimeInterval: Double(ms) / 1000.0)
        }
    }
    #endif

    /// The sampler loop. A generation counter lets a debug test stop it; in a
    /// release build the generation never changes, so the loop is unchanged.
    private static var samplerGeneration = 0
    private static var sampler: DispatchQueue?

    private static func schedule(on q: DispatchQueue, generation: Int) {
        q.asyncAfter(deadline: .now() + 1) {
            guard lock.withLock({ samplerGeneration == generation }) else { return }
            sample()
            schedule(on: q, generation: generation)
        }
    }

    #if DEBUG
    /// Test seam: stop the 1 s sampler a test started (or inherited) so its
    /// drain of the recorder counts cannot race a test that reads them, and
    /// let `start()` run again later. Waits (bounded) for a sample already
    /// in flight, so nothing drains after this returns.
    static func stopSamplerForTesting() {
        let q: DispatchQueue? = lock.withLock {
            samplerGeneration += 1
            started = false
            let q = sampler
            sampler = nil
            return q
        }
        guard let q else { return }
        let done = DispatchSemaphore(value: 0)
        q.async { done.signal() }
        _ = done.wait(timeout: .now() + 3)
    }

    static var samplerRunningForTesting: Bool { lock.withLock { sampler != nil && started } }
    #endif

    static func drainSampleCounts() -> [String: Int] {
        countsByView(drainRecorderCounts())
    }

    private static func countsByView(_ snapshot: [Recorder: Int]) -> [String: Int] {
        var totals: [String: Int] = [:]
        for (recorder, count) in snapshot { totals[recorder.view, default: 0] += count }
        return totals
    }

    static func drainRecorderCounts() -> [Recorder: Int] {
        lock.withLock {
            let snapshot = counts
            counts.removeAll(keepingCapacity: true)
            return snapshot
        }
    }

    static func stormLine(_ line: String, recorder: Recorder) -> String {
        windowTaggedLine(line + " pane=" + recorder.context.pane, window: { recorder.context.window })
    }

    private struct CountsExport: Encodable {
        let schema = 1
        let since: String
        let counts: [String: Int]
        /// Additive (schema stays 1): lifetime totals per hosting pane, and
        /// per pane per view. `counts` keeps summing across panes.
        let countsByPane: [String: Int]
        let countsByPaneView: [String: [String: Int]]
    }

    private static let processStart = RelaunchReceipt.currentProcessStart()

    // Called by the serial background sampler. Resolve the same support root
    // as the event log, including isolation for harnesses with no override.
    static func exportCumulativeCounts(environment: [String: String]? = nil) throws {
        guard let processStart else { return }
        let fm = FileManager.default
        let root = environment.map {
            diagnosticsRoot(env: $0, resolved: CommandemSupportDir.resolve(environment: $0),
                            temp: fm.temporaryDirectory, pid: ProcessInfo.processInfo.processIdentifier)
        } ?? diagnosticsRoot
        let directory = root.appendingPathComponent("diagnostics", isDirectory: true)
        let byPaneView = cumulativePaneSnapshot()
        let snapshot = CountsExport(since: stampFormatter.string(from: processStart), counts: cumulativeSnapshot(),
                                    countsByPane: byPaneView.mapValues { $0.values.reduce(0, +) },
                                    countsByPaneView: byPaneView)
        let data = try JSONEncoder().encode(snapshot)
        try fm.createDirectory(at: directory, withIntermediateDirectories: true)
        try data.write(to: directory.appendingPathComponent("renderwatch-counts.json"), options: .atomic)
    }

    // Accessed only on the sampler queue. Use monotonic time for the write cap.
    private static var nextCountsExport: DispatchTime = .now()

    private static func sample() {
        #if DEBUG
        // Admiral coupling study control: queue the planted stall BEFORE the
        // heartbeat so the beat waits behind it (enqueue-to-service = the stall).
        PlantedStall.sampleTick()
        #endif
        // AX REQUEST RATE (phase 170): how many accessibility requests actually
        // arrived in the last second. This is the measurement that replaced an
        // inference -- a TCC grant cannot distinguish an input-event monitor
        // (CGEventTap, e.g. keystroke counters) from a TREE TRAVERSER, and only
        // the latter costs us main-thread time. Sampled here because this timer
        // already runs at exactly the cadence a rate needs.
        AXQueryCounter.sampleTick()
        // Heartbeat first: it must run even in the windows where no view ticked
        // at all -- which is exactly what a layout wedge looks like.
        checkMainThread()

        let snapshot = drainRecorderCounts()
        let uptime = DispatchTime.now()
        if uptime >= nextCountsExport {
            nextCountsExport = uptime + 5
            try? exportCumulativeCounts()
        }

        // Update per-view streaks first: a view only earns "STORM" once it has
        // stayed over threshold for stormConsecutive windows in a row.
        var runs: [Recorder: Int] = [:]
        for (recorder, n) in snapshot where n >= threshold {
            runs[recorder] = (streak[recorder] ?? 0) + 1
        }
        // The sampler owns streaks. Keep only recorders above threshold.
        streak = runs

        var worst: (recorder: Recorder, rate: Int)?
        for (recorder, n) in snapshot {
            if n >= threshold {
                let run = runs[recorder] ?? 1
                if run >= stormConsecutive {
                    log("STORM \(recorder.view) re-rendered \(n)x in 1s (\(run)s sustained)", recorder: recorder)
                    persist("STORM \(recorder.view) \(n)/s (\(run)s)", recorder: recorder)
                    if worst == nil || n > worst!.rate { worst = (recorder, n) }
                } else {
                    // One-off burst (initial paint / a big list appearing).
                    // Logged for context, never alerted or persisted.
                    log("burst \(recorder.view) \(n)x in 1s (not yet sustained)", recorder: recorder)
                }
            } else if warnThreshold > 0 && n >= warnThreshold {
                // Log-only: visible in Console, no alert. Not persisted -- the
                // durable log is for sustained pathology, not routine churn.
                log("warn \(recorder.view) re-rendered \(n)x in 1s")
            }
        }
        guard let w = worst else { return }

        let now = Date()
        lock.lock()
        let last = lastNotified[w.recorder]
        let due = last == nil || now.timeIntervalSince(last!) >= notifyCooldown
        if due { lastNotified[w.recorder] = now }
        let cb = onStorm
        lock.unlock()

        // COMMANDEM_RENDER_NO_NOTIFY=1 keeps the stderr log but suppresses the
        // macOS notification -- so a debugging session can measure storms without
        // spamming the user with "render storm" alerts.
        let quiet = ProcessInfo.processInfo.commandemEnv("RENDER_NO_NOTIFY") == "1"
        if due && !quiet { notify(recorder: w.recorder, rate: w.rate) }
        if let cb { Task { @MainActor in cb(w.recorder, w.rate) } }
    }

    /// checkMainThread posts a heartbeat to the main queue and reports when it
    /// goes unserviced past `hangThreshold`.
    ///
    /// Exactly ONE heartbeat is ever outstanding: while main is wedged the
    /// queued block stays pending, so we never pile up hundreds of blocks that
    /// would all fire (and thrash) the instant it frees. Recovery is reported
    /// from the block itself, which by definition runs the moment main is free
    /// again -- giving the true wedge duration.
    // LIVENESS BEACON (2026-08-02): a silent log is ambiguous -- it means
    // either "healthy" or "the watchdog is dead", and a user reporting a
    // freeze against an empty log could not tell which. The sampler now
    // stamps a heartbeat every 15 minutes, so silence WITHOUT beacons is
    // instrument failure and silence WITH beacons is genuine health. It
    // also records that the tiers are armed with their thresholds.
    private static var lastBeacon = Date.distantPast
    private static let beaconInterval: TimeInterval = 900

    /// A ~5s-fresh snapshot of the displayed chats' content shape, cached so
    /// the DETECTION side (background thread, main wedged) can persist what
    /// was on screen ENTERING the wedge. The recovery-side dump alone missed
    /// its first real event: a 31s wedge auto-restarts before main ever
    /// services the beat, so the recovery block never runs. Refreshed from
    /// the heartbeat's main-side service block (cheap, O(painted-window));
    /// read under `lock` anywhere.
    private static var lastShape = ""
    private static var lastShapeAt = Date.distantPast
    static let shapeRefreshInterval: TimeInterval = 5

    /// The machine's 1-minute loadavg per active core, formatted for the
    /// wedge lines (field wedges 23/24, 2026-08-13 12:56/12:57Z: two
    /// light-content wedges a minute apart at system loadavg 8.48 -- the
    /// saturation hypothesis needs every wedge to self-report machine
    /// state, not only app state). One getloadavg syscall; the 0.6/core
    /// threshold matches `commandem pressure`'s calibration.
    static func loadNote() -> String {
        var la = [Double](repeating: 0, count: 3)
        guard getloadavg(&la, 3) == 3 else { return "" }
        return loadNote(load: la[0], cores: ProcessInfo.processInfo.activeProcessorCount)
    }

    /// Load per core above which a log line is labelled SATURATED. This is
    /// deliberately NOT the 0.6 that `commandem pressure` and
    /// `machineSaturated()` (the restart-deferral rule) use: on the owner's
    /// 16-core Mac the ordinary working load is 15-16 (about 1.0/core, with
    /// hours at several times that), so 0.6 labelled essentially every line
    /// of a 1448-line day SATURATED and discriminated nothing (2026-11-12).
    /// 1.5 means more than one and a half runnable tasks per core, i.e. real
    /// queueing for CPU; the raw load=X/Nc is still printed on every line, so
    /// nothing is lost to the label.
    static let loadLabelSaturatedPerCore = 1.5

    static func loadNote(load: Double, cores: Int) -> String {
        let perCore = load / Double(max(cores, 1))
        return String(format: " load=%.2f/%dc%@", load, cores,
                      perCore > loadLabelSaturatedPerCore ? " SATURATED" : "")
    }

    private static func beacon(_ now: Date) {
        guard now.timeIntervalSince(lastBeacon) >= beaconInterval else { return }
        lastBeacon = now
        #if DEBUG
        let tag = " DIAGNOSTIC-DEBUG-BUILD"
        #else
        let tag = ""
        #endif
        // hostconstraints rides the heartbeat too, not only wedge lines: a
        // HEALTHY launch after the constraint-quiet cut must still report the
        // swallow rate, or a fixed wedge leaves no evidence it was the cut
        // that fixed it.
        let line = String(format: "WATCH alive (stall %.0fs, hang %.0fs, restart %.0fs) hostconstraints=%@%@%@",
                          stallThreshold, hangThreshold, recoverThreshold,
                          formatHostConstraints(), loadNote(), tag)
        // Do not pause the watchdog for the one-second probe deadline.
        Thread.detachNewThread {
            let liveness = InputDiagnosticsIO.liveness()
            persist(line + " " + liveness, occurredAt: now)
            // Name the cause when the Swift pool is dead, at most every 10 min.
            if liveness.contains("task:timed-out"), shouldNotePoolStarved(now) {
                persist(PipeReaderCensus.poolStarvedLine(), occurredAt: now)
            }
        }
    }

    nonisolated(unsafe) private static var lastPoolStarvedNote = Date.distantPast
    private static let poolNoteLock = NSLock()
    private static func shouldNotePoolStarved(_ now: Date) -> Bool {
        poolNoteLock.withLock {
            guard now.timeIntervalSince(lastPoolStarvedNote) >= 600 else { return false }
            lastPoolStarvedNote = now
            return true
        }
    }

    /// The busiest instrumented views in the CURRENT 1s window, formatted
    /// "Name x4211, Other x980". Caller must hold `lock`.
    ///
    /// This exists because a release build INLINES our view bodies, so the
    /// auto-captured `sample` stack names only AttributeGraph internals and
    /// never which view is churning -- the blindness that made three separate
    /// freezes take hours each to root-cause. RenderWatch has always counted
    /// every body eval; it simply never said so at the one moment it mattered.
    ///
    /// An EMPTY result is itself a finding, not a failure: a wedge with no
    /// body evals is a layout or blocking stall, a genuinely different class
    /// than a render storm. Reporting which of the two actually happened --
    /// measured, per episode -- beats the old line, which ASSERTED the layout
    /// case unconditionally and was wrong for the 2026-08-11 storms.
    private static func topViewsLocked(_ n: Int) -> String {
        countsByView(counts).sorted { a, b in a.value == b.value ? a.key < b.key : a.value > b.value }
            .prefix(n)
            .map { "\($0.key) x\($0.value)" }
            .joined(separator: ", ")
    }

    /// Layout passes observed in the last completed 1s sampler window.
    /// Sampler-thread-owned (written only by checkMainThread).
    private static var layoutPassAtLastTick: UInt64 = 0
    private static var lastLayoutPassDelta: UInt64 = 0
    private static var windowLayoutAtLastTick: UInt64 = 0
    private static var lastWindowLayoutDelta: UInt64 = 0
    /// Per-graph counters at the last tick + this window's deltas (see
    /// GraphBeacons): the field that names WHICH graph a wedge is in.
    private static var graphsAtLastTick: [UInt64] = [0, 0, 0, 0, 0]
    private static var lastGraphDeltas: [UInt64] = [0, 0, 0, 0, 0]
    private static var subAtLastTick: [UInt64] = [0, 0, 0, 0, 0, 0, 0]
    private static var lastSubDeltas: [UInt64] = [0, 0, 0, 0, 0, 0, 0]

    private static func checkMainThread() {
        let now = Date()
        beacon(now)
        // Layout-pass delta for this window (see LayoutPassBeacon): body-eval
        // counters (views=) are structurally blind to pure-layout wedges
        // (views=none on every field HANG), and the 18:57Z sample showed the
        // wedge flush re-enqueueing work mid-drain -- but the convergence
        // probe could not reproduce iteration at fixture scale. This field
        // counter decides it: a wedge line with layout=+hundreds/s is an
        // ITERATING flush (the cycle); layout=+0/s means the wedge never
        // touches the doc/composer content layout at all.
        let lp = LayoutPassBeacon.passes
        lastLayoutPassDelta = lp &- layoutPassAtLastTick
        layoutPassAtLastTick = lp
        let wl = WindowLayoutBeacon.passes
        lastWindowLayoutDelta = wl &- windowLayoutAtLastTick
        windowLayoutAtLastTick = wl
        let g = GraphBeacons.snapshot()
        lastGraphDeltas = zip(g, graphsAtLastTick).map { $0 &- $1 }
        graphsAtLastTick = g
        let sb = SubBeacons.snapshot()
        lastSubDeltas = zip(sb, subAtLastTick).map { $0 &- $1 }
        subAtLastTick = sb
        guard hangThreshold > 0 else { return }

        // Live main-thread state: run state plus CPU spent this tick. A runnable
        // main that used almost no CPU is DESCHEDULED (starved), not stuck.
        let mainReading = MainThreadVerdict.readMainThread()
        let modalNow = mainRunLoopIsTracking()
        lock.lock()
        if let reading = mainReading {
            if let prev = lastMainReading {
                liveMainVerdict = MainThreadVerdict.live(
                    runState: reading.runState, cpuDelta: reading.cpuSeconds - prev.cpu,
                    wallDelta: now.timeIntervalSince(prev.at))
            }
            lastMainReading = (now, reading.cpuSeconds)
        } else {
            liveMainVerdict = .unknown
        }
        if modalNow && beatSentAt != nil { episodeModal = true }
        // A stall exists only while a beat is still outstanding. No pending
        // beat => main serviced the last one => zero stall.
        let samplingBeat = beatSentAt
        let since = samplingBeat.map { now.timeIntervalSince($0) } ?? 0
        let report = shouldReportHang(since: since, threshold: hangThreshold,
                                      alreadyReported: hangReported)
        if report { hangReported = true }
        // STALL mid-capture: a wedge the sampler catches in flight below the
        // HANG bar still gets its stack recorded -- the stall is unsampleable
        // once it's over. One capture per episode (shared with HANG).
        let stallSample = !episodeModal && shouldSampleStall(
            since: since, threshold: stallThreshold,
            alreadySampled: sampleBudget.episodeSampled,
            lastSample: sampleBudget.lastStallSampleAt,
            cooldown: stallSampleCooldown, now: now)
        // Any saturated tick raises this episode's restart bar (see
        // saturatedRecoverMultiplier). The sticky flag records pressure
        // during the episode; it does not prove continuous host saturation
        // or that contention caused the pending heartbeat. Log the deferral
        // once per episode so the policy decision remains visible.
        let tickSaturated = machineSaturated()
        episodeSaturated = foldEpisodeSaturation(current: episodeSaturated,
                                                 armingNow: false,
                                                 beatOutstanding: beatSentAt != nil,
                                                 tickSaturated: tickSaturated)
        let saturated = episodeSaturated
        // Low-process-CPU heuristic, with blocking/contention unresolved.
        let cpuDelta = beatSentAt.map { _ in processCPUSeconds() - beatCPUAt }
        let starved = cpuDelta.map {
            isStarved(cpuDelta: $0, wallDelta: since,
                      saturated: episodeSaturated || tickSaturated)
        } ?? false
        let wasRecovering = recovering
        // Budget/cooldown are claimed only at the request site, with this
        // outstanding beat revalidated. The confirmed pre-fix bug consumed
        // both before a heuristic skip without ever calling the sampler;
        // it does not establish the cause of any particular field freeze.
        let mainVerdict = MainThreadVerdict.combine(live: liveMainVerdict, sample: sampleMainVerdict)
        let recover = !recoveryDisabledThisSession &&
            shouldRecover(since: since, threshold: recoverThreshold,
                          alreadyRecovering: recovering, saturated: saturated,
                          mainVerdict: mainVerdict)
        // The restart bar was crossed but the verdict withholds it: say so once
        // per episode (and again as the ceiling approaches via the HANG lines).
        let withheld = !recover && !recoveryDisabledThisSession && !recovering && !withheldLogged &&
            shouldRecover(since: since, threshold: recoverThreshold,
                          alreadyRecovering: false, saturated: saturated)
        if withheld { withheldLogged = true }
        let deferRestart = !recover && saturated && !restartDeferLogged &&
            !recoveryDisabledThisSession &&
            shouldRecover(since: since, threshold: recoverThreshold,
                          alreadyRecovering: recovering, saturated: false,
                          starved: starved)
        if deferRestart { restartDeferLogged = true }
        if recover { recovering = true }
        let activity = beatActivity ?? .unknown
        let liveVerdictForLog = liveMainVerdict
        let sampleVerdictForLog = sampleMainVerdict
        let episodeStarved = starved
        let arm = beatSentAt == nil
        if arm {
            beatSentAt = now
            beatActivity = activeLayout
            beatCPUAt = processCPUSeconds()
            // New episode: seed with the ENTRY load state, so a wedge that
            // starts saturated carries the elevated bar from its first tick.
            episodeSaturated = foldEpisodeSaturation(current: episodeSaturated,
                                                     armingNow: true,
                                                     beatOutstanding: false,
                                                     tickSaturated: tickSaturated)
        }
        lock.unlock()

        let recoveryObservation = RecoveryObservation(
            wallSeconds: since, cpuSeconds: cpuDelta,
            liveSaturated: tickSaturated, episodeSaturated: saturated,
            lowCPUHeuristic: starved, threshold: recoverThreshold,
            enabled: !recoveryDisabledThisSession && recoverThreshold > 0,
            alreadyRecovering: wasRecovering, restart: recover)

        let ctx = activity.pane
        if stallSample {
            lock.lock(); let top = topViewsLocked(3); lock.unlock()
            let s = String(format: "%.1f", since)
            log("STALL main thread busy \(s)s with observed pane '\(ctx)' -- evaluating stack capture request", window: activity.window)
            // PERSIST AT DETECTION, not only on recovery. The recovery-side
            // STALL line runs from a block on MAIN, so it exists only if main
            // eventually frees -- and a user staring at a beachball force-quits
            // instead of waiting. That erased the durable record of the
            // 2026-08-11 07:01 wedge entirely: macOS wrote a .hang report and
            // Commandem wrote nothing, so its own instrument was blind to the
            // one episode bad enough to kill the app. Detection-side is written
            // from the BACKGROUND sampler while main is still wedged, so it
            // survives a force-quit, a SIGKILL, and a power cycle.
            // lastReassign: was a pane remount the transaction this wedge is
            // stuck in? The 2026-08-13 freeze-restart loop was exactly that
            // (the chatID creation echo), diagnosable only by hand-correlating
            // switch_timings against launches; this puts the answer IN the line.
            persist("STALL detected \(s)s ax=\(axRateNote()) pane=\(ctx) views=\(top.isEmpty ? "none" : top)"
                + " graphs=[\(formatGraphDeltas(lastGraphDeltas))]"
                + " hostconstraints=\(formatHostConstraints())"
                + " sub=[\(formatSubDeltas(lastSubDeltas))] follow=[\(FollowChurn.line())] mode=\(layoutMode)"
                + " lastReassign=\(HostReassignLog.describeRecent()) (mid-wedge)" + loadNote()
                + " " + recoveryObservation.note, window: activity.window)
            // What was on screen ENTERING the wedge (the <=5s-stale cached
            // shape; safe to read here -- the fresh read needs main, which is
            // the thing that's wedged). Survives the auto-restart.
            lock.lock(); let shape = lastShape; lock.unlock()
            if !shape.isEmpty { persist("WEDGE shape(pre): " + shape) }
            // Both tiers share one active diagnostic request. Low CPU/load
            // does not distinguish blocking from starvation; retain its stack.
            let request = requestSelfSample(tier: .stall, expectedBeat: samplingBeat,
                                            starved: episodeStarved, context: "stall-" + ctx)
            if request == .requested {
                log("STALL stack capture requested", window: activity.window)
            } else if request == .captureBusy {
                persist("STALL capture deferred: another diagnostic request is still active", window: activity.window)
            }
        }

        if report {
            let s = String(format: "%.1f", since)
            lock.lock(); let top = topViewsLocked(3); lock.unlock()
            let why = top.isEmpty
                ? "no body evals recorded this window; layout, blocking or contention remain possible"
                : "busiest views this window: " + top
            log("HANG main thread unresponsive for \(s)s with observed pane '\(ctx)' (\(why))", window: activity.window)
            persist("HANG main unresponsive \(s)s ax=\(axRateNote()) pane=\(ctx) views=\(top.isEmpty ? "none" : top)"
                + " graphs=[\(formatGraphDeltas(lastGraphDeltas))]"
                + " hostconstraints=\(formatHostConstraints())"
                + " sub=[\(formatSubDeltas(lastSubDeltas))] follow=[\(FollowChurn.line())] mode=\(layoutMode)"
                + " lastReassign=\(HostReassignLog.describeRecent())" + loadNote()
                + " mainVerdict=\(mainVerdict.rawValue) mainLive=\(liveVerdictForLog.rawValue)"
                + " " + HostPressureNote.line()
                + " " + recoveryObservation.note, window: activity.window)
            // Request the unresponsive main-thread stack automatically. The whole
            // reason a layout freeze took hours to diagnose (twice) is that the
            // stack had to be sampled by hand, after the fact, while it happened
            // to still be frozen. `sample` runs in a SEPARATE process reading
            // OUR threads, so it works precisely because our main thread is
            // wedged -- and it names the SwiftUI layout machinery
            // (GeometryReader / StackLayout / _FlexFrameLayout) even in a
            // release build where our own view frames are inlined away. The
            // request is best-effort; it does not establish file completion.
            // Both tiers share the existing episode/cooldown budget plus a
            // single active diagnostic slot. Recovery policy is unchanged.
            let request = requestSelfSample(tier: .hang, expectedBeat: samplingBeat,
                                            starved: episodeStarved, context: ctx)
            if request == .requested {
                log("HANG stack capture requested", window: activity.window)
            } else if request == .captureBusy {
                persist("HANG capture deferred: another diagnostic request is still active", window: activity.window)
            }
            // Attribute the CALLER while we are still wedged -- a client waiting
            // on us is parked in its own AX call right now, and that window
            // closes the moment main frees. Deliberately NOT gated on
            // the stack request budget: the STALL tier usually requests first, which
            // silently skipped attribution on every wedge that stalled before it
            // hung (i.e. nearly all of them). Own episode flag instead.
            if !axCallersSampledThisEpisode {
                axCallersSampledThisEpisode = true
                Thread.detachNewThread { sampleAXCallers() }
            }
            // REPEATED wedges get the environmental answer, not just another
            // stack. See noteWedgeForAXReport.
            let culprits = noteWedgeForAXReport(now: now)
            if ProcessInfo.processInfo.commandemEnv("RENDER_NO_NOTIFY") != "1" {
                // A request can no-op or fail; completion/file verification
                // belongs to captureSelfSample's separate async follow-up.
                var body = "Main thread unresponsive for \(s)s." + request.notificationNote
                if let culprits { body += " \(culprits)" }
                postNotification(title: "Commandem: app frozen", body: body)
            }
        }

        // Deferral disclosure: the restart bar was crossed, but the episode
        // had a saturated tick, so the restart waits. Logged once
        // per episode; the elevated bar still fires if the wedge outlives it.
        if withheld {
            let s = String(format: "%.0f", since)
            let ceiling = Int(descheduledRestartCeiling)
            log("restart WITHHELD at \(s)s: host saturated and main thread \(mainVerdict.rawValue); ceiling \(ceiling)s", window: activity.window)
            persist("HANG restart withheld \(s)s pane=\(ctx) mainVerdict=\(mainVerdict.rawValue)"
                    + " live=\(liveVerdictForLog.rawValue) sample=\(sampleVerdictForLog.rawValue) ceiling=\(ceiling)s "
                    + HostPressureNote.line() + loadNote() + " " + recoveryObservation.note, window: activity.window)
        }
        if deferRestart {
            let s = String(format: "%.0f", since)
            let bar = Int(recoverThreshold * saturatedRecoverMultiplier)
            log("restart DEFERRED at \(s)s: episode had load pressure; elevated bar \(bar)s", window: activity.window)
            persist("HANG restart deferred \(s)s pane=\(ctx) (episode-saturated; elevated bar \(bar)s)"
                    + loadNote() + " " + recoveryObservation.note, window: activity.window)
        }

        // Escalation: a wedge this long is unrecoverable-in-place, so restart
        // rather than leave the user locked out. Runs on THIS background thread
        // (main is wedged) and does not return -- it hard-exits.
        if recover {
            recoverFromFreeze(since: since, activity: activity,
                              recoveryNote: recoveryObservation.note)
            return
        }

        guard arm else { return }
        DispatchQueue.main.async {
            let t = Date()
            lock.lock()
            // True wedge duration: enqueue -> service.
            let stalled = beatSentAt.map { t.timeIntervalSince($0) } ?? 0
            let wasReported = hangReported
            let wasModal = episodeModal
            episodeModal = false
            let activity = beatActivity ?? .unknown
            let ctx = activity.pane
            beatActivity = nil
            beatSentAt = nil
            hangReported = false
            recovering = false
            sampleBudget.completeEpisode()
            axCallersSampledThisEpisode = false
            restartDeferLogged = false
            withheldLogged = false
            sampleMainVerdict = .unknown
            episodeSaturated = false
            lock.unlock()
            // Structured stall journal (>= 250 ms; modal loops excluded). Hops to
            // a background queue; nothing is written on main.
            if !wasModal {
                StallJournal.record(duration: stalled, pane: ctx, window: activity.window, hang: wasReported)
            }
            // Refresh the cached content shape while healthy (every ~5s):
            // the detection path persists THIS when a wedge starts, so the
            // record exists even when a 31s wedge auto-restarts before this
            // block ever runs again (its first real event proved that gap).
            let refreshShape = { () -> Bool in
                lock.lock(); defer { lock.unlock() }
                return t.timeIntervalSince(lastShapeAt) >= shapeRefreshInterval
            }()
            if refreshShape {
                let shape = MainActor.assumeIsolated {
                    ChatRegistry.shared.wedgeShapeSummary()
                }
                lock.lock(); lastShape = shape; lastShapeAt = t; lock.unlock()
            }
            // THE CONTROL for the remount probe (phase 170), and the reason
            // that probe can be falsified rather than merely illustrated. This
            // heartbeat measures the SAME enqueue->service gap, but anchored to
            // an ARBITRARY 1s tick instead of to a remount. Recording it
            // unconditionally under the probe env gives two distributions over
            // the identical quantity, so "remounts are expensive" has to beat a
            // baseline instead of just looking big on its own.
            if remountProbeAll {
                let ms = String(format: "%.0f", stalled * 1000)
                let occurredAt = Date()
                eventLogQueue.async {
                    persist("HEARTBEAT-CONTROL mainBusy=\(ms)ms", occurredAt: occurredAt)
                }
            }
            if wasReported {
                let s = String(format: "%.1f", stalled)
                log("main thread recovered after \(s)s", window: activity.window)
                persist("HANG recovered after \(s)s" + loadNote(), window: activity.window)
                // The CONTENT SHAPE of what was on screen, logged post-recovery
                // (this block runs on main the moment it frees, so reading
                // main-actor chat state here is safe and the data still
                // reflects the wedge). Field wedge 22's post-mortem burned a
                // session on fixtures that underpriced the field by 1000x;
                // this line turns the next wedge into its own repro recipe.
                MainActor.assumeIsolated {
                    persist("WEDGE shape: " + ChatRegistry.shared.wedgeShapeSummary())
                }
            } else if !wasModal && shouldLogStall(duration: stalled, threshold: stallThreshold,
                                                  hangReported: wasReported) {
                // Sub-HANG wedge, logged with its TRUE duration now that it
                // is knowable (the block runs the moment main frees). This
                // is the tier that makes 1-4.9s "why did that click lag"
                // moments self-documenting instead of invisible.
                let s = String(format: "%.1f", stalled)
                let topS = { () -> String in lock.lock(); defer { lock.unlock() }; return topViewsLocked(3) }()
                log("STALL main busy \(s)s pane=\(ctx) views=\(topS.isEmpty ? "none" : topS) ms=\(stallMillis(stalled))", window: activity.window)
                persist("STALL main busy \(s)s pane=\(ctx) views=\(topS.isEmpty ? "none" : topS) ms=\(stallMillis(stalled))" + loadNote(), window: activity.window)
                // Same content-shape record as the HANG path: every felt lag
                // becomes a repro recipe, not only the full freezes.
                MainActor.assumeIsolated {
                    persist("WEDGE shape: " + ChatRegistry.shared.wedgeShapeSummary())
                }
            }
        }
    }

    /// recoverFromFreeze restarts the app after an unrecoverable main-thread
    /// wedge. It MUST run off-main (it's called from the sampler) and cannot ask
    /// main to terminate cleanly -- main is the thing that's stuck -- so it
    /// spawns a detached relauncher and hard-exits this process. `open` after a
    /// 1s sleep relaunches once we're gone (avoiding the singleton-lock reject).
    /// The bundle path is an argv element ($1), never script text, so a path
    /// with shell metacharacters can't execute.
    private static func recoverFromFreeze(since: TimeInterval, activity: Context,
                                          recoveryNote: String) {
        let s = String(format: "%.0f", since)
        let context = activity.pane
        log("RECOVER main wedged \(s)s with observed pane '\(context)' -- auto-restarting the app", window: activity.window)
        persist("HANG auto-restart after \(s)s pane=\(context)" + loadNote() + " " + recoveryNote, window: activity.window)
        // The pre-wedge content shape, unconditionally on the restart path
        // (the stall-side line is cooldown-gated and the recovery-side one
        // never runs when we hard-exit here).
        lock.lock(); let shape = lastShape; lock.unlock()
        if !shape.isEmpty { persist("WEDGE shape(pre): " + shape) }
        if ProcessInfo.processInfo.commandemEnv("RENDER_NO_NOTIFY") != "1" {
            postNotification(title: "Commandem was frozen",
                             body: "Unresponsive \(s)s -- restarting to recover.")
        }
        // Drop a marker so the NEXT launch can detect a freeze/restart loop and
        // stop auto-restarting (recentlyAutoRestarted / the start() loop guard).
        try? String(Date().timeIntervalSince1970).write(to: restartMarker, atomically: true, encoding: .utf8)
        // Reap our chat proxies BEFORE the hard exit. exit() orphans them,
        // and an orphaned proxy keeps its claude session LIVE-HELD -- which
        // makes the relaunched app's resume fail ("No conversation found";
        // claude cannot --resume a held session). Field report 2026-07-27:
        // Reconnect after an auto-restart didn't resume. TERM to the
        // proxies; each tears down its claude child on the way out.
        //
        // OWNER-SCOPED, not a blind `pkill -f "commandem chat"` (source-
        // confirmed scope defect, docs/hang-recovery-audit.md: that
        // command matches by argv across the WHOLE machine -- any other
        // app instance's live chats, any standalone CLI `commandem chat`
        // session, reachable regardless of which one actually needed
        // cleanup. The broad scope is proven from source; which, if any,
        // specific session a past invocation reaped is NOT independently
        // established -- no matched kill/ownership receipt exists, so
        // don't attribute a particular loss to it without one).
        // `ChatProcessLedger.reapOwnChatProxies` selects only proxies
        // whose recorded OWNER is this exact running process (pid+start
        // time), re-verifies each immediately before signaling, and
        // signals individually by pid -- a foreign proxy is never even
        // considered. INTERIM, SCOPE-ONLY: this still ends this
        // instance's own chats on a freeze-recovery restart; it does not
        // keep any of them alive. True adoption (keeping a chat live
        // across THIS restart, not just not killing someone else's) needs
        // a reconnect transport this code does not have; see
        // docs/design-chat-proxy-adoption.md. This off-main helper reads
        // the ledger, runs bounded ps identity lookups and sends signals.
        // Each lookup has its own timeout; the shared post-signal polling
        // window is separate, so total cleanup time scales with targets.
        ChatProcessLedger.reapOwnChatProxies()
        // The relauncher WAITS for this process to be gone (a starved exit took
        // 8+ s on 2026-11-25, and a fixed `sleep 1; open` ran while this pid was
        // still alive, so LaunchServices refused it), then opens the bundle,
        // verifies a new instance appeared, retries once with `open -n`, and
        // writes a receipt the next launch logs.
        let helper = RecoveryRelaunch.launch(bundle: Bundle.main.bundleURL.path,
                                             parentPid: getpid(), receipt: RecoveryRelaunch.receiptURL)
        persist("RELAUNCH helper \(helper) parent=\(getpid()) receipt=\(RecoveryRelaunch.receiptURL.lastPathComponent)")
        // Give the log/notify subprocesses a beat to flush, then hard-exit.
        // exit() from a background thread tears the whole process down even
        // though main is wedged -- a clean NSApp.terminate would need main.
        Thread.sleep(forTimeInterval: 0.3)
        exit(EXIT_SUCCESS)
    }

    private static func log(_ s: String, window: String? = nil, recorder: Recorder? = nil) {
        let line = recorder.map { stormLine(s, recorder: $0) } ?? windowTaggedLine(s, window: { window })
        FileHandle.standardError.write(Data("commandem-renderwatch: \(line)\n".utf8))
        // Also land in the perf-trace log when the marker is armed, so a
        // normally-launched app's render storms are analyzable post-hoc.
        CommandemExec.perfWrite("RENDERWATCH \(line)")
    }

    /// Durable record of a pane-host rootView reassign (a full pane REMOUNT;
    /// see HostReassignLog). Called from the render path, so the file write is
    /// deferred off-main; reassigns are rare by the keyed-host contract, and a
    /// flood would rotate the size-capped log while being exactly the storm
    /// this record exists to expose.
    /// Cross-pane layout-PASS beacon: ticked from the O(1)-per-pass
    /// NSViewRepresentable sizeThatFits sites that live INSIDE the hot
    /// compositions (TranscriptDoc in the chat scroll content, DiffDoc in the
    /// diff pane, ComposerField below every transcript). One non-atomic
    /// increment per layout proposal -- nanoseconds against the pass it
    /// counts; tearing-free on arm64 (aligned 64-bit store). The sampler
    /// reads it once per second and stamps the delta into every STALL/HANG
    /// line, so a pure-layout wedge (views=none, the whole field class)
    /// self-reports whether the flush is ITERATING content layout.
    enum LayoutPassBeacon {
        nonisolated(unsafe) static var passes: UInt64 = 0
        @inline(__always) static func tick() { passes &+= 1 }
    }

    /// The WINDOW-graph twin of LayoutPassBeacon (field wedge 38, 2026-08-14
    /// 08:45Z): an unsaturated scroll wedge read layout=+0/s while its sample
    /// showed a 1100-sample stack re-layout -- because the recursion lives in
    /// the WINDOW's own graph (sidebar/chrome/split), which the per-pane
    /// IsolatedHost split deliberately isolates from the pane-content beacon
    /// sites. Two counters, two wedge-line fields (layout= / winlayout=), so
    /// the next wedge names WHICH graph is working -- the localization this
    /// class lacked for weeks.
    enum WindowLayoutBeacon {
        nonisolated(unsafe) static var passes: UInt64 = 0
        @inline(__always) static func tick() { passes &+= 1 }
    }

    /// The detail area's composition at wedge time: "full" (split +
    /// companion) or "simple" (flattened single pane, phase 169). Stamped
    /// into every STALL/HANG line so a wedge is never ambiguous about which
    /// composition produced it -- the field bisect depends on it.
    nonisolated(unsafe) static var layoutMode = "full"

    /// PER-GRAPH layout-pass counters (field wedge 39, 2026-08-14 10:27Z --
    /// the double negative: layout=+0/s AND winlayout=+0/s during a
    /// 1000-sample StackLayout storm, unsaturated). Two zeros EXCLUDED both
    /// instrumented graphs and proved the process runs more SwiftUI graphs
    /// than the campaign was counting: the three NSTitlebarAccessory hosts
    /// (own graph each), the MenuBarExtra, and the sidebar subtree the
    /// split-background window probe never reaches. Every graph now has a
    /// site, so an all-zero wedge line is no longer possible -- the next
    /// wedge NAMES its graph. Non-atomic increments (aligned 64-bit stores,
    /// arm64) on the layout path: nanoseconds against the pass they count.
    enum GraphBeacons {
        nonisolated(unsafe) static var content: UInt64 = 0
        nonisolated(unsafe) static var window: UInt64 = 0
        nonisolated(unsafe) static var titlebar: UInt64 = 0
        nonisolated(unsafe) static var sidebar: UInt64 = 0
        nonisolated(unsafe) static var tray: UInt64 = 0
        /// Wall-clock of each graph's LAST tick. The count alone cannot tell
        /// "this graph is idle" from "this graph entered one enormous layout
        /// pass and is still inside it" -- both read a delta of 0 (a pass
        /// that began before the sampler window and is still recursing
        /// increments nothing DURING it). That ambiguity is how a counter
        /// falsely EXONERATES a graph, which is worse than having no counter
        /// at all. The AGE of the last tick disambiguates: a graph that
        /// ticked at the wedge's onset and has been silent since is the
        /// graph that went into layout and never came out.
        nonisolated(unsafe) static var lastTick: [Double] = [0, 0, 0, 0, 0]

        @inline(__always) static func tick(_ c: LayoutBeaconProbe.Counter) {
            let now = CFAbsoluteTimeGetCurrent()
            switch c {
            case .content: content &+= 1; LayoutPassBeacon.tick(); lastTick[0] = now
            case .window: window &+= 1; WindowLayoutBeacon.tick(); lastTick[1] = now
            case .titlebar: titlebar &+= 1; lastTick[2] = now
            case .sidebar: sidebar &+= 1; lastTick[3] = now
            case .tray: tray &+= 1; lastTick[4] = now
            }
        }

        static func snapshot() -> [UInt64] { [content, window, titlebar, sidebar, tray] }
        static let names = ["content", "win", "title", "side", "tray"]
    }

    /// SUB-REGION counters inside the convicted content graph (wedge 41):
    /// same count@age semantics one level down, so the next wedge names the
    /// chat pane's hot leaf (tail rows / settled doc / composer / review
    /// card) instead of only the graph. Fed by LayoutBeaconProbe(sub:) and
    /// by the two real representables that already sit in those regions.
    enum SubBeacons {
        nonisolated(unsafe) static var counts: [UInt64] = [0, 0, 0, 0, 0, 0, 0, 0, 0, 0]
        nonisolated(unsafe) static var lastTick: [Double] = [0, 0, 0, 0, 0, 0, 0, 0, 0, 0]
        static let names = ["tail", "doc", "composer", "card", "split", "paneRoot", "scroll",
                            "sidebar", "home", "companion"]

        /// EXIT counts, paired with `counts` (entries). The composer probe
        /// (ComposerLayoutProbeTests) proved why this is needed: a fresh age
        /// on a LEAF means only "most recently ENTERED", not "stuck inside".
        /// A leaf that enters and returns cheaply -- which the composer
        /// measurably does (3 measures per width change at the owner's
        /// composition) -- still shows the freshest age simply by being last.
        /// entries > exits is the unambiguous "inside a pass right now"
        /// signal; the age rule stays valid for GRAPH roots (whose tick IS
        /// the pass) and is now disambiguated for leaves.
        nonisolated(unsafe) static var exits: [UInt64] = [0, 0, 0, 0, 0, 0, 0, 0, 0, 0]

        @inline(__always) static func index(_ r: LayoutBeaconProbe.SubRegion) -> Int {
            switch r {
            case .tail: return 0
            case .doc: return 1
            case .composer: return 2
            case .card: return 3
            case .split: return 4
            case .paneRoot: return 5
            case .scroll: return 6
            case .sidebar: return 7
            case .home: return 8
            case .companion: return 9
            }
        }

        @inline(__always) static func tick(_ r: LayoutBeaconProbe.SubRegion) {
            let i = index(r)
            counts[i] &+= 1
            lastTick[i] = CFAbsoluteTimeGetCurrent()
        }

        /// Paired with tick(): call on RETURN from the region's measurement.
        @inline(__always) static func done(_ r: LayoutBeaconProbe.SubRegion) {
            exits[index(r)] &+= 1
        }

        /// Regions currently INSIDE a measurement (entries > exits), by name.
        static func inFlight() -> [String] {
            zip(names.indices, names).compactMap { i, n in counts[i] > exits[i] ? n : nil }
        }

        static func snapshot() -> [UInt64] { counts }
    }

    /// FOLLOW-MODE CHURN: how often the transcript's bottom sentinel enters and
    /// leaves the lazy realized window, and how many of those become @State
    /// writes.
    ///
    /// WHY THIS COUNTER EXISTS (phase 171). The atBottom sentinel was the
    /// strongest surviving wedge suspect on mechanism -- scroll-driven and
    /// content-independent, the two properties required after the
    /// windowCost=0 wedge closed the entire content class. A layout-pass probe
    /// measured the @State write at +8.7%, but engaged the sentinel only FOUR
    /// times across 400 scroll steps, because `layoutSubtreeIfNeeded` does not
    /// run the full appearance cycle. So the probe's percentage was
    /// uninterpretable: at 4 calls a pass it is irrelevant, at 400 it is a
    /// serious mechanism, and nothing in the probe could distinguish those.
    ///
    /// This answers it with a FACT instead of an inference, and it costs one
    /// increment per event. It also stays SHIPPED: a field wedge on the
    /// owner's machine now reports its own atBottom churn next to every other
    /// beacon, one more self-describing dimension for free.
    ///
    /// `accepted` vs `debounced` is the third sub-mechanism made visible: the
    /// 0.25s debounce rate-limits the OBSERVABLE, it does not remove the
    /// underlying oscillation, so a high `debounced` count with a low
    /// `accepted` count is precisely the churn-still-running-underneath case.
    enum FollowChurn {
        nonisolated(unsafe) static var appear: UInt64 = 0
        nonisolated(unsafe) static var disappear: UInt64 = 0
        nonisolated(unsafe) static var accepted: UInt64 = 0
        nonisolated(unsafe) static var debounced: UInt64 = 0

        @inline(__always) static func noteAppear() { appear &+= 1 }
        @inline(__always) static func noteDisappear() { disappear &+= 1 }
        @inline(__always) static func noteAccepted() { accepted &+= 1 }
        @inline(__always) static func noteDebounced() { debounced &+= 1 }

        static func line() -> String {
            "app:\(appear) dis:\(disappear) set:\(accepted) deb:\(debounced)"
        }
        static func reset() { appear = 0; disappear = 0; accepted = 0; debounced = 0 }
    }

    /// "tail:0@0.9s doc:0@18s composer:4@0.0s card:0@-" -- read exactly like
    /// graphs= (see formatGraphDeltas): a fresh age with a zero count is the
    /// sub-region that entered a layout pass and never came out.
    static func formatSubDeltas(_ deltas: [UInt64], ages: [Double]? = nil,
                                inFlight: [String]? = nil) -> String {
        let stuck = inFlight ?? SubBeacons.inFlight()
        let suffix = stuck.isEmpty ? "" : " INSIDE:\(stuck.joined(separator: ","))"
        return formatSubDeltasBase(deltas, ages: ages) + suffix
    }

    private static func formatSubDeltasBase(_ deltas: [UInt64], ages: [Double]? = nil) -> String {
        let ages = ages ?? SubBeacons.lastTick.map { $0 == 0 ? -1 : CFAbsoluteTimeGetCurrent() - $0 }
        return zip(zip(SubBeacons.names, deltas), ages).map { pair, age in
            let (name, d) = pair
            return "\(name):\(d)@\(age < 0 ? "-" : String(format: "%.1fs", age))"
        }.joined(separator: " ")
    }

    /// "content:2@0.4s win:0@12s title:0@- ..." -- per-graph passes THIS
    /// window plus the age of each graph's last layout tick. Reading it:
    /// a nonzero count = that graph is actively laying out; a zero count
    /// with a FRESH age (< the wedge duration) = that graph entered a pass
    /// and is still inside it (the wedging graph); a zero count with a stale
    /// or absent age = genuinely idle, the only case where zero exonerates.
    /// Cumulative swallowed/passed needsUpdateConstraints sets on the pane
    /// hosts (the constraint-quiet cut). Cumulative, not a rate: the wedge
    /// line is emitted seconds apart and what matters is whether swallowed is
    /// CLIMBING at replay rate while a wedge fires.
    private static func formatHostConstraints() -> String {
        let s = HostConstraintStats.snapshot()
        return "swallowed:\(s.swallowed) passed:\(s.passed)"
    }

    static func formatGraphDeltas(_ deltas: [UInt64],
                                  ages: [Double]? = nil) -> String {
        let ages = ages ?? GraphBeacons.lastTick.map { t -> Double in
            t == 0 ? -1 : CFAbsoluteTimeGetCurrent() - t
        }
        return zip(zip(GraphBeacons.names, deltas), ages).map { pair, age in
            let (name, d) = pair
            let a = age < 0 ? "-" : String(format: "%.1fs", age)
            return "\(name):\(d)@\(a)"
        }.joined(separator: " ")
    }

    static func noteHostReassign(_ desc: String) {
        // Only once the watch is running: unit tests drive IsolatedHost
        // without starting RenderWatch, and a test must never append to the
        // user's real render_storms.log (HostReassignLog still records
        // in-memory for the tests' own assertions).
        lock.lock(); let armed = started; lock.unlock()
        guard armed else { return }
        let occurredAt = Date()
        probeRemountRender(desc)
        eventLogQueue.async {
            log("HOST reassign \(desc)")
            persist("HOST reassign \(desc)" + loadNote(), occurredAt: occurredAt)
        }
    }

    /// Chat-identity replacements behind a `chatgen` remount (2026-12-10 crash
    /// storms: ~18 remounts/s with nothing naming the cause). At most 20 lines
    /// per second, then one summary of how many were dropped, so the trace
    /// cannot itself feed the storm.
    private static var chatGenWindow = Date.distantPast
    private static var chatGenCount = 0
    private static var chatGenDropped = 0

    /// Registry-side half of the CHATGEN trace: every write or removal of a
    /// secondary-pane entry in ChatRegistry.chats, with a short caller stack.
    /// At most 10 lines per second; drops are counted in one summary line.
    private static var regWriteWindow = Date.distantPast
    private static var regWriteCount = 0
    private static var regWriteDropped = 0

    static func noteRegistryWrite(_ desc: String, stack: [String]) {
        lock.lock()
        let armed = started
        let now = Date()
        if now.timeIntervalSince(regWriteWindow) >= 1 {
            let dropped = regWriteDropped
            regWriteWindow = now; regWriteCount = 0; regWriteDropped = 0
            if dropped > 0, armed {
                eventLogQueue.async { persist("CHATREG dropped=\(dropped) in the last second" + loadNote(), occurredAt: now) }
            }
        }
        regWriteCount += 1
        let keep = regWriteCount <= 10
        if !keep { regWriteDropped += 1 }
        lock.unlock()
        guard armed, keep else { return }
        let line = "CHATREG \(desc) stack=[\(stack.joined(separator: " <- "))]"
        eventLogQueue.async { persist(line + loadNote(), occurredAt: now) }
    }

    static func noteChatGen(_ desc: @autoclosure () -> String) {
        lock.lock()
        let armed = started
        let now = Date()
        if now.timeIntervalSince(chatGenWindow) >= 1 {
            let dropped = chatGenDropped
            chatGenWindow = now; chatGenCount = 0; chatGenDropped = 0
            if dropped > 0, armed {
                eventLogQueue.async { persist("CHATGEN dropped=\(dropped) in the last second" + loadNote(), occurredAt: now) }
            }
        }
        chatGenCount += 1
        let keep = chatGenCount <= 20
        if !keep { chatGenDropped += 1 }
        lock.unlock()
        guard armed, keep else { return }
        let text = desc()
        eventLogQueue.async {
            log("CHATGEN \(text)")
            persist("CHATGEN \(text)" + loadNote(), occurredAt: now)
        }
    }

    /// Last time a chat send was observed, for the BLANK detector's "did a
    /// send just happen" context field. Written from `ChatPaneView.submit()`
    /// (a user-initiated action, not a hot per-frame path -- one Date() +
    /// lock, the same cost class as `mark`).
    private static var lastSendAt: Date?

    static func noteSend() {
        lock.lock(); lastSendAt = Date(); lock.unlock()
    }

    private static func sentSince(now: Date, seconds: TimeInterval) -> Bool {
        lock.lock(); let at = lastSendAt; lock.unlock()
        return sentWithin(lastSendAt: at, now: now, seconds: seconds)
    }

    /// Pure: was the last observed send within `seconds` of `now`? Split out
    /// of `sentSince` the same way `shouldReportHang`/`shouldRecover` above
    /// are split from their call sites, so the "within 2s" policy is
    /// testable without touching the lock.
    static func sentWithin(lastSendAt: Date?, now: Date, seconds: TimeInterval) -> Bool {
        guard let lastSendAt else { return false }
        return now.timeIntervalSince(lastSendAt) <= seconds
    }

    /// Rate limit for `noteBlankTranscript`, guarded by `lock` like every
    /// other RenderWatch timestamp. A sustained blank window (the body still
    /// re-evaluating every stream tick while it stays empty) must fire this
    /// once, not once per re-evaluation -- the exact spam the HOST-reassign
    /// log already had to guard `tally` against growing unbounded for.
    private static var lastBlankFire: Date?
    static let blankFireMinInterval: TimeInterval = 5

    /// Pure decision: should the BLANK-transcript detector fire for this
    /// frame? Extracted the same way `shouldReportHang`/`shouldRecover`
    /// above are, so the policy (the data shape that counts as "blank", plus
    /// the rate limit) is directly testable with no lock/dispatch/file-
    /// system machinery -- `ComposerBlankDetectorTests` drives this, not the
    /// live watcher.
    static func shouldFireBlank(sessionHasMessages: Bool, renderedCount: Int,
                                lastFireAt: Date?, now: Date,
                                minInterval: TimeInterval = blankFireMinInterval) -> Bool {
        guard sessionHasMessages, renderedCount == 0 else { return false }
        guard let lastFireAt else { return true }
        return now.timeIntervalSince(lastFireAt) >= minInterval
    }

    /// The log line's content, also pure: a test can pin the exact text
    /// without starting RenderWatch or touching the filesystem.
    static func blankTranscriptLine(pane: String, recentHosts: [String], sentRecently: Bool) -> String {
        let hostsDesc = recentHosts.isEmpty ? "none" : recentHosts.joined(separator: ",")
        return "BLANK pane=\(pane) recentHosts=\(hostsDesc) sentRecently=\(sentRecently ? "yes" : "no")"
    }

    /// BLANK TRANSCRIPT DETECTOR (owner report 2026-10-29: "the chat pane
    /// sometimes goes blank briefly and then comes back", intermittent, not
    /// on every send). The mechanism was never named because nothing
    /// recorded WHICH frame went blank or what was happening around it --
    /// this instrument exists per the causal-design directive ("if you
    /// cannot name the mechanism, ship the instrument that will name it
    /// instead of a guess").
    ///
    /// Call from a transcript pane's `body` (a hot render path) with a cheap
    /// precomputed `sessionHasMessages`/`renderedCount` pair -- see
    /// `ChatTranscriptView.body`'s call site, which already computes both
    /// (`chat.messages.isEmpty` and `displayed.count`) for other reasons, so
    /// this adds no new traversal. The function itself does only a lock
    /// probe + the pure `shouldFireBlank` compare on the caller's thread (the
    /// same cost class as `tick`/`mark`); the actual log line is built and
    /// persisted off the render thread, rate-limited to once per
    /// `blankFireMinInterval` so a stuck-blank window cannot spam the
    /// size-capped log.
    ///
    /// Fires when the session backing this pane HAS messages but the frame
    /// about to be committed renders none -- the data-level shape of "blank
    /// flash" (as opposed to a pure paint/compositing stall, which this
    /// cannot see and does not claim to).
    static func noteBlankTranscript(pane: String, sessionHasMessages: Bool, renderedCount: Int) {
        guard enabled else { return }
        lock.lock()
        let now = Date()
        let fire = shouldFireBlank(sessionHasMessages: sessionHasMessages, renderedCount: renderedCount,
                                   lastFireAt: lastBlankFire, now: now)
        if fire { lastBlankFire = now }
        let armed = started
        lock.unlock()
        guard fire, armed else { return }
        eventLogQueue.async {
            let hosts = HostReassignLog.recentWithin(seconds: 0.5)
            let sent = sentSince(now: Date(), seconds: 2)
            let line = blankTranscriptLine(pane: pane, recentHosts: hosts, sentRecently: sent)
            log(line)
            persist(line + loadNote(), occurredAt: now)
        }
    }

    /// "+N/s(total M)" -- the accessibility request rate for a wedge line.
    ///
    /// `+0/s` on a wedge is as informative as a high number: it says NOTHING was
    /// traversing us when main went down, which would move suspicion off the
    /// accessibility path for that episode entirely. That is why the field is
    /// stamped unconditionally rather than only when non-zero.
    static func axRateNote() -> String {
        "+\(AXQueryCounter.currentRate)/s\(AXQueryCounter.rateBreakdown())"
            + "(peak15s \(AXQueryCounter.recentPeakRate), total \(AXQueryCounter.lifetime))"
            + AXQueryCounter.peakMixNote()
    }

    /// Sample the GRANTED+RUNNING accessibility clients while WE are wedged, to
    /// name who was actually querying us (owner's question: "can we see which
    /// queried before the app froze?").
    ///
    /// THE MECHANISM, and why it works precisely BECAUSE we are stuck: an AX
    /// request is serviced on our main thread, so a client waiting on a wedged
    /// app is parked inside its OWN accessibility call
    /// (AXUIElementCopyAttributeValue -> mach_msg wait). Its stack therefore
    /// names it. `sample` runs out of process, so a wedged main thread does not
    /// impede this at all.
    ///
    /// This is the attribution the counter structurally cannot provide (macOS
    /// passes no caller identity into our callbacks), obtained by measurement
    /// rather than by guessing from a permission list.
    ///
    /// BOUNDED HARD: at most axCallerSampleMax processes, 1s each, in parallel,
    /// only from the granted+running list (never the owner's unrelated apps),
    /// and only while the wedge is still in flight -- sampling a recovered app
    /// would prove nothing.
    ///
    /// HONESTY: appearing here blocked in an AX call IS evidence that client
    /// queried us. NOT appearing is WEAK evidence only -- a client may query
    /// intermittently and simply not be mid-call at this instant. The log line
    /// states the fact ("blocked in an AX call at wedge time"), never a cause.
    private static let axCallerSampleMax = 6
    private static var axCallersSampledThisEpisode = false
    private static func sampleAXCallers() {
        guard let bin = commandemBinaryPath() else { return }
        let p = Process()
        p.executableURL = URL(fileURLWithPath: bin)
        p.arguments = ["pressure", "--json"]
        let pipe = Pipe()
        p.standardOutput = pipe
        p.standardError = FileHandle.nullDevice
        guard (try? p.run()) != nil else { return }
        let data = pipe.fileHandleForReading.readDataToEndOfFile()
        p.waitUntilExit()
        struct Payload: Decodable {
            struct AX: Decodable {
                struct Client: Decodable {
                    let name: String; let running: Bool; let pids: [Int]?
                }
                let granted: [Client]?
            }
            let accessibility_clients: AX?
        }
        guard let clients = (try? JSONDecoder().decode(Payload.self, from: data))?
            .accessibility_clients?.granted else { return }

        // Highest suspicion first: known TREE READERS (window managers,
        // automation) before input-only tools, since the grant cannot tell them
        // apart and we can only afford a few samples.
        let treeReaderHints = ["magnet", "rectangle", "moom", "hammerspoon",
                               "voiceover", "obs", "ghub", "logi"]
        let running = clients.filter { $0.running && !($0.pids ?? []).isEmpty }
        let ranked = running.sorted { a, b in
            let aHint = treeReaderHints.contains { a.name.lowercased().contains($0) }
            let bHint = treeReaderHints.contains { b.name.lowercased().contains($0) }
            if aHint != bHint { return aHint }
            return a.name < b.name
        }.prefix(axCallerSampleMax)
        guard !ranked.isEmpty else { return }

        let dir = NSTemporaryDirectory()
        let group = DispatchGroup()
        let resLock = NSLock()
        var verdicts: [String] = []
        for c in ranked {
            guard let pid = c.pids?.first else { continue }
            group.enter()
            Thread.detachNewThread {
                defer { group.leave() }
                let out = dir + "axcaller-\(pid).txt"
                let sp = Process()
                sp.executableURL = URL(fileURLWithPath: "/usr/bin/sample")
                sp.arguments = [String(pid), "1", "-file", out]
                sp.standardOutput = FileHandle.nullDevice
                sp.standardError = FileHandle.nullDevice
                guard (try? sp.run()) != nil else { return }
                sp.waitUntilExit()
                let text = (try? String(contentsOfFile: out, encoding: .utf8)) ?? ""
                try? FileManager.default.removeItem(atPath: out)
                // The signature of a client parked in an accessibility call.
                let blocked = text.contains("AXUIElementCopyAttributeValue")
                    || text.contains("AXUIElementGetAttributeValue")
                    || text.contains("_AXUIElementGetAttributeValue")
                    || text.contains("AXUIElementCopyElementAtPosition")
                resLock.lock()
                verdicts.append("\(c.name)(\(blocked ? "BLOCKED in an AX call" : "no AX frames"))")
                resLock.unlock()
            }
        }
        group.wait()
        guard !verdicts.isEmpty else { return }
        persist("WEDGE-AXCALLERS " + verdicts.sorted().joined(separator: ", ")
            + " -- blocked-in-an-AX-call is evidence that client queried us at wedge time;"
            + " absence is weak evidence only (a client may query intermittently)")
    }

    // MARK: repeated-wedge -> name the accessibility clients

    /// Wedge timestamps kept for the repeated-wedge window.
    private static var recentWedges: [Date] = []
    /// How many HANGs inside axReportWindow before we go looking for a cause
    /// OUTSIDE our own code. One freeze is an incident; three in ten minutes is
    /// an environment.
    private static let axReportCount = 3
    private static let axReportWindow: TimeInterval = 600
    /// One report per cooldown -- a repeated-wedge episode must not spawn a
    /// subprocess per hang.
    private static let axReportCooldown: TimeInterval = 1800
    private static var lastAXReportAt = Date.distantPast

    /// Record a wedge and, once they repeat, name the accessibility clients that
    /// COULD be taxing us.
    ///
    /// THIS IS THE POINT OF THE WHOLE DIAGNOSTIC. The 2026-07/08 campaign spent
    /// five weeks bisecting view code; the variable that actually moved the
    /// wedge rate was an attached accessibility client (5/6 arms vs 1/6,
    /// p=0.04), and a traversal of this app measures 280-450ms serviced on OUR
    /// main thread. A user cannot act on that without knowing WHO holds the
    /// grant -- so when wedges repeat, the log line and the notification say so.
    ///
    /// Runs on the BACKGROUND sampler (main is wedged, by definition), shells
    /// the CLI rather than duplicating the logic Swift-side (the shell-owns-no-
    /// business-logic contract), and is bounded: only after `axReportCount`
    /// wedges in `axReportWindow`, at most once per `axReportCooldown`.
    ///
    /// Returns a SHORT phrase for the notification, or nil when nothing to say.
    /// Wording is capability, never accusation -- see internal/sysmon.
    @discardableResult
    private static func noteWedgeForAXReport(now: Date) -> String? {
        lock.lock()
        recentWedges.append(now)
        recentWedges.removeAll { now.timeIntervalSince($0) > axReportWindow }
        let n = recentWedges.count
        let due = n >= axReportCount && now.timeIntervalSince(lastAXReportAt) >= axReportCooldown
        if due { lastAXReportAt = now }
        lock.unlock()
        guard due else { return nil }

        guard let bin = commandemBinaryPath() else {
            persist("WEDGE-ENV \(n) wedges in \(Int(axReportWindow / 60))m; commandem binary not found, can't list accessibility clients")
            return nil
        }
        let p = Process()
        p.executableURL = URL(fileURLWithPath: bin)
        p.arguments = ["pressure", "--json"]
        let pipe = Pipe()
        p.standardOutput = pipe
        p.standardError = FileHandle.nullDevice
        guard (try? p.run()) != nil else { return nil }
        let data = pipe.fileHandleForReading.readDataToEndOfFile()
        p.waitUntilExit()

        struct Payload: Decodable {
            struct AX: Decodable {
                struct Client: Decodable { let name: String; let running: Bool }
                let skip_reason: String?
                let granted: [Client]?
            }
            let accessibility_clients: AX?
        }
        guard let ax = (try? JSONDecoder().decode(Payload.self, from: data))?.accessibility_clients
        else { return nil }
        if let reason = ax.skip_reason, (ax.granted ?? []).isEmpty {
            // Disclosed skip, never a silent nothing.
            persist("WEDGE-ENV \(n) wedges in \(Int(axReportWindow / 60))m; accessibility clients unavailable (\(reason))")
            return nil
        }
        let running = (ax.granted ?? []).filter(\.running).map(\.name)
        guard !running.isEmpty else {
            persist("WEDGE-ENV \(n) wedges in \(Int(axReportWindow / 60))m; no accessibility clients running")
            return nil
        }
        let names = running.prefix(4).joined(separator: ", ")
        persist("WEDGE-ENV \(n) wedges in \(Int(axReportWindow / 60))m; accessibility clients running and ABLE to read this app's UI: "
            + running.joined(separator: ", ")
            + " -- holding the grant is not proof any of them is reading us, but a traversal costs this app 280-450ms on the main thread; quitting them one at a time is the fastest test")
        return "\(names) can read this app's UI and may be adding to it."
    }

    /// Use the same bundled-first lookup as the stream and launch path. The
    /// canonical resolver does not read model or main-actor state.
    private static func commandemBinaryPath() -> String? {
        CommandemExec.commandemBinaryPath()
    }

    /// Threshold above which a post-remount main-thread gap is persisted.
    /// COMMANDEM_REMOUNT_PROBE=1 records EVERY remount (the measurement mode);
    /// otherwise only gaps at/over this are kept, matching the STALL tier's
    /// "log what a user could feel" philosophy.
    private static let remountProbeThreshold: TimeInterval = {
        if let s = ProcessInfo.processInfo.commandemEnv("REMOUNT_PROBE_MS"),
           let n = Double(s), n >= 0 { return n / 1000.0 }
        return 1.0
    }()
    private static let remountProbeAll: Bool =
        ProcessInfo.processInfo.commandemEnv("REMOUNT_PROBE") == "1"

    /// MEASURE the remount -> render question directly (phase 170).
    ///
    /// The campaign's surviving finding is that a wedge follows a PANE REMOUNT
    /// and the render it triggers. Every instrument so far could only show
    /// CORRELATION after the fact: `lastReassign` names the most recent remount
    /// whenever a wedge is reported, but remounts happen every ~5s anyway, so
    /// "a remount preceded it" is nearly guaranteed at any instant and proves
    /// nothing on its own.
    ///
    /// This anchors the measurement TO the remount instead. `note` runs on main
    /// inside the render path, so a block enqueued right here cannot be
    /// serviced until main finishes the CURRENT transaction -- the very
    /// transaction the remount is part of, including the render it triggers.
    /// The enqueue->service gap is therefore "how long main stayed busy after
    /// this remount", measured the same way the HANG tier measures a wedge
    /// (from ENQUEUE, never from "last seen responsive" -- the distinction that
    /// once reported a 1.1s hang against a healthy app).
    ///
    /// The CONTROL is already shipped and needs no new code: the 1s heartbeat
    /// samples the identical enqueue->service gap at ARBITRARY instants. So the
    /// question becomes falsifiable -- if remount-anchored gaps are
    /// systematically larger than heartbeat-anchored ones, the remount is
    /// implicated; if the two distributions match, remounts are innocent and
    /// the campaign's last surviving lead dies like the others.
    ///
    /// Cost: one Date() plus one async enqueue per remount (~14 per 75s arm).
    private static func probeRemountRender(_ desc: String) {
        let t0 = Date()
        DispatchQueue.main.async {
            let gap = Date().timeIntervalSince(t0)
            guard remountProbeAll || gap >= remountProbeThreshold else { return }
            let ms = String(format: "%.0f", gap * 1000)
            let occurredAt = Date()
            eventLogQueue.async {
                persist("REMOUNT-RENDER \(desc) mainBusy=\(ms)ms" + loadNote(), occurredAt: occurredAt)
            }
        }
    }

    /// persist appends to a DURABLE log under the support dir. stderr only helps
    /// if someone happens to be watching Console; this is what makes an
    /// always-on watch actually useful -- a storm that happened at 2am is still
    /// there to read. Size-capped so it can never grow without bound.
    private static let stormLog: URL = diagnosticsRoot.appendingPathComponent("render_storms.log")
    private static let stormLogMaxBytes = 256 * 1024

    /// True for the snapshot / live-snapshot / soak harness processes.
    static func isHarnessProcess(_ env: [String: String]) -> Bool {
        ["SNAPSHOT", "LIVE_SNAPSHOT", "SOAK"].contains { name in
            ["COMMANDEM_", "POLARIS_"].contains { env[$0 + name] != nil }
        }
    }

    /// Where render_storms.log and hang_samples/ live. A harness process (debug
    /// build launched from a workbench by `make live-snapshots` etc.) used to
    /// write its STALL lines and hang samples into the REAL support dir, where
    /// they evicted real captures and read as the owner's app (2026-11-12:
    /// two of five kept samples were a live-snapshot harness). So a harness
    /// gets its own per-process temp dir, unless the harness was already given
    /// an explicit support-dir override (`make soak` does, and reads its own
    /// render_storms.log for the pass/fail verdict), which is already isolated.
    static func diagnosticsRoot(env: [String: String], resolved: URL, temp: URL, pid: Int32) -> URL {
        guard isHarnessProcess(env) else { return resolved }
        let overridden = ["COMMANDEM_SUPPORT_DIR", "POLARIS_SUPPORT_DIR", "COMMANDEM_HOME", "POLARIS_HOME"].contains {
            !(env[$0]?.trimmingCharacters(in: .whitespacesAndNewlines) ?? "").isEmpty
        }
        if overridden { return resolved }
        return temp.appendingPathComponent("commandem-harness-renderwatch-\(pid)", isDirectory: true)
    }

    private static let diagnosticsRoot: URL = diagnosticsRoot(
        env: ProcessInfo.processInfo.environment, resolved: ThemeStore.supportDir,
        temp: FileManager.default.temporaryDirectory, pid: ProcessInfo.processInfo.processIdentifier)

    /// Run loop modes in which main is waiting inside a tracking loop (menu
    /// pop-up, event tracking, modal panel) rather than computing.
    static func isTrackingRunLoopMode(_ mode: String?) -> Bool {
        guard let mode else { return false }
        return mode == "NSEventTrackingRunLoopMode" || mode == "NSModalPanelRunLoopMode"
            || mode == "kCFRunLoopEventTracking"
    }

    /// Read from the background sampler: CFRunLoopCopyCurrentMode is the
    /// cheapest signal (one call, no main-thread hop, which would be blocked).
    private static func mainRunLoopIsTracking() -> Bool {
        isTrackingRunLoopMode(CFRunLoopCopyCurrentMode(CFRunLoopGetMain())?.rawValue as String?)
    }

    /// Shared: ISO8601DateFormatter is thread-safe, and persist is on the hot-ish path of every wedge line.
    private static let stampFormatter = ISO8601DateFormatter()

    /// "[pid=7141 build=1a2b3c4d]" (+debug on a debug build). render_storms.log is
    /// shared by every process that resolves the same support dir (the owner's
    /// app, harness runs, other lanes' debug builds) and lines carried no origin,
    /// so a log excerpt could not be attributed (2026-11-12 investigation).
    static func lineTag(pid: Int32, commit: String?, debug: Bool) -> String {
        let c = (commit?.isEmpty == false ? commit! : "unknown")
        return "[pid=\(pid) build=\(c)\(debug ? "+debug" : "")]"
    }

    /// The commit this process was built from: the bundle's CommandemGitCommit, else the
    /// COMMANDEM_BUILD_COMMIT the VM gate stamps in (a SwiftPM debug binary has no
    /// Info.plist, so every harness log line read build=unknown+debug). Pure.
    static func buildCommit(info: [String: Any]?, env: [String: String]) -> String? {
        for raw in [info?["CommandemGitCommit"] as? String, env["COMMANDEM_BUILD_COMMIT"]] {
            if let v = raw?.trimmingCharacters(in: .whitespacesAndNewlines), !v.isEmpty { return v }
        }
        return nil
    }

    private static let processTag: String = {
        #if DEBUG
        let debug = true
        #else
        let debug = false
        #endif
        return lineTag(pid: ProcessInfo.processInfo.processIdentifier,
                       commit: buildCommit(info: Bundle.main.infoDictionary, env: ProcessInfo.processInfo.environment),
                       debug: debug)
    }()

    private static let eventLogQueue = DispatchQueue(label: "commandem.renderwatch.events", qos: .utility)
    private static let rotationLock = NSLock()

    private static func persist(_ line: String, to dest: URL? = nil, occurredAt: Date = Date(),
                                window: String? = nil, recorder: Recorder? = nil) {
        let target = dest ?? stormLog
        let stamp = stampFormatter.string(from: occurredAt)
        let tagged = recorder.map { stormLine(line, recorder: $0) } ?? windowTaggedLine(line, window: { window })
        guard let data = "\(stamp) \(processTag) \(tagged)\n".data(using: .utf8) else { return }
        let fm = FileManager.default
        try? fm.createDirectory(at: target.deletingLastPathComponent(),
                                withIntermediateDirectories: true)
        rotateIfNeeded(target, maxBytes: stormLogMaxBytes)
        appendAtomically(data, to: target)
    }

    static func rotateIfNeeded(_ target: URL, maxBytes: Int) {
        rotationLock.withLock {
            guard let attrs = try? FileManager.default.attributesOfItem(atPath: target.path),
                  let size = attrs[.size] as? Int, size > maxBytes else { return }
            let previous = target.appendingPathExtension("previous")
            // A same-directory rename replaces the previous generation atomically.
            _ = rename(target.path, previous.path)
        }
    }

    /// ONE write(2) of the whole line on an O_APPEND descriptor. The previous
    /// FileHandle open + seekToEndOfFile + write was three steps with no lock:
    /// concurrent appends (the global-queue HOST reassign blocks, the sampler,
    /// main's recovery path, other processes) overwrote each other's offsets,
    /// leaving 47 blank lines and ~70 fragments in one day's log (2026-11-12).
    /// With O_APPEND the kernel positions every write atomically at the end of
    /// file, so a complete line is never interleaved with another.
    static func appendAtomically(_ data: Data, to target: URL) {
        let fd = open(target.path, O_WRONLY | O_APPEND | O_CREAT | O_CLOEXEC, 0o600)
        guard fd >= 0 else { return }
        defer { close(fd) }
        data.withUnsafeBytes { raw in
            guard let base = raw.baseAddress, raw.count > 0 else { return }
            while true {
                let n = write(fd, base, raw.count)
                if n < 0 && errno == EINTR { continue }
                break   // a short write on a regular file is not retried: a retry would split the line
            }
        }
    }

    /// Directory holding auto-captured freeze stacks. Kept small: only the most
    /// recent few matter, and each `sample` is tens of KB.
    private static let hangSampleDir: URL = diagnosticsRoot
        .appendingPathComponent("hang_samples", isDirectory: true)
    private static let hangSampleKeep = 5

    /// captureSelfSample spawns `/usr/bin/sample <ourpid>` to record the current
    /// main-thread stack to a timestamped file. It runs detached and reads our
    /// OWN process (no root needed), so it succeeds even while main is pegged --
    /// the one moment we most need the stack and cannot get it from inside.
    ///
    /// Opt out with COMMANDEM_HANG_NO_SAMPLE=1 (the stderr/persist log still
    /// fires). Best-effort throughout: a missing `sample` binary or a spawn
    /// failure must never itself wedge or crash the watchdog.
    private static func captureSelfSample(context: String) {
        let requestID = UUID()
        let completion = HangPressureSnapshot.Completion {
            lock.lock(); sampleBudget.completeCapture(); lock.unlock()
        }
        let disabled = ProcessInfo.processInfo.commandemEnv("HANG_NO_SAMPLE") == "1"
        HangPressureSnapshot.request(disabled: disabled, deadlineObserved: { event in
            let line = "pressure request=\(requestID.uuidString) " + event.note
            log(line); persist(line)
        }) { outcome in
            let line = "pressure request=\(requestID.uuidString) " + outcome.note
            log(line); persist(line); completion.finish("top")
        }
        HangSampleCapture.request(
            context: context, targetPID: ProcessInfo.processInfo.processIdentifier,
            outputDirectory: hangSampleDir,
            disabled: disabled,
            requestID: requestID,
            deadlineObserved: { event in
                let line = "sample request=\(requestID.uuidString) " + event.note
                log(line); persist(line)
            },
            prune: { pruneHangSamples(FileManager.default) },
            trailer: {
            // SYMBOLICATION TRAILER (the atos fallback for release builds,
            // 2026-08-13): the sample's own Binary Images section already
            // carries the app's load address + UUID + path, but turning a
            // release capture into named frames still required assembling
            // the atos invocation by hand. Append the paste-ready command +
            // the build identity, so any capture -- release or debug -- is
            // one copy/paste from symbol names. Best-effort, post-write.
            let exe = Bundle.main.executablePath ?? "/Applications/Commandem.app/Contents/MacOS/Commandem"
            let build = (Bundle.main.infoDictionary?["CFBundleVersion"] as? String) ?? "?"
            #if DEBUG
            let cfg = "debug (frames self-name in the sample)"
            #else
            let cfg = "release (inlined; use atos below for leaf addresses)"
            #endif
            return """

            --- commandem symbolication trailer ---
            build: \(build)  config: \(cfg)
            binary: \(exe)
            To resolve an address from the call graph above:
              atos -o "\(exe)" -l <LOAD_ADDRESS_FROM_BINARY_IMAGES_LINE> <ADDRESS>
            (the load address is the first hex on the +com.scarcrux.commandem
            line in Binary Images at the end of this file)
            """
            }, report: { outcome in
                let line = "sample request=\(requestID.uuidString) " + outcome.logLine
                log(line)
                persist(line)
                if case let .verifiedOutput(artifact, _) = outcome {
                    let wait = HangPressureSnapshot.mainWait(in: artifact)
                    let verdict = HangPressureSnapshot.mainVerdict(in: artifact)
                    lock.lock(); if beatSentAt != nil { sampleMainVerdict = verdict }; lock.unlock()
                    persist("sample request=\(requestID.uuidString) observed-main-wait=\(wait.rawValue) cause=unresolved"
                            + " main-verdict=\(verdict.rawValue)")
                }
                completion.finish("sample")
            })
    }

    /// pruneHangSamples keeps only the newest `hangSampleKeep` capture files.
    private static func pruneHangSamples(_ fm: FileManager) {
        guard let files = try? fm.contentsOfDirectory(
            at: hangSampleDir, includingPropertiesForKeys: [.contentModificationDateKey]) else { return }
        let sorted = files.filter { $0.pathExtension == "txt" }.sorted {
            let a = (try? $0.resourceValues(forKeys: [.contentModificationDateKey]))?.contentModificationDate ?? .distantPast
            let b = (try? $1.resourceValues(forKeys: [.contentModificationDateKey]))?.contentModificationDate ?? .distantPast
            return a > b
        }
        for stale in sorted.dropFirst(hangSampleKeep - 1) {
            try? fm.removeItem(at: stale)
        }
    }

    private static func notify(recorder: Recorder, rate: Int) {
        postNotification(
            title: "Commandem: render storm",
            body: "\(recorder.view) render storm (\(rate)x/s). Pane: \(recorder.context.pane), window: \(recorder.context.window). Sample or restart the app.")
    }

    /// postNotification is the shared alert path for both tiers (storm + hang).
    ///
    /// Routed through NotificationManager so a CLICK activates Commandem instead
    /// of opening a broken Script Editor document -- the same fix the attention
    /// notifications got. `UNUserNotificationCenter.add` is delivered by
    /// usernotificationd out of process, so it does NOT need the main thread and
    /// works fine from this background sampler even while main is wedged. When
    /// the app isn't authorized (or isn't a real bundle) NotificationManager
    /// falls back to osascript on its own, so we never go silent.
    private static func postNotification(title: String, body: String) {
        NotificationManager.shared.post(kind: .system, title: title, body: body)
    }
}

/// Exception hooks for the crash-reason line. +[NSApplication
/// _crashOnException:] is private: hooked on the METACLASS only when it
/// responds, with the original IMP read before it is replaced. The original
/// always runs.
enum ExceptionHooks {
    private static var installed = false
    private static var originalCrash: IMP?
    private static var originalReport: IMP?
    typealias Fn = @convention(c) (AnyObject, Selector, NSException) -> Void

    static func install() {
        guard !installed else { return }
        installed = true
        let crashSel = NSSelectorFromString("_crashOnException:")
        if NSApplication.responds(to: crashSel),
           let method = class_getClassMethod(NSApplication.self, crashSel) {
            originalCrash = method_getImplementation(method)
            let block: @convention(block) (AnyObject, NSException) -> Void = { cls, ex in
                RenderWatch.persistExceptionSynchronously(ex, kind: "CRASH", via: "crashOnException")
                if let imp = ExceptionHooks.originalCrash { unsafeBitCast(imp, to: Fn.self)(cls, crashSel, ex) }
            }
            method_setImplementation(method, imp_implementationWithBlock(block))
        }
        let reportSel = #selector(NSApplication.reportException(_:))
        if let method = class_getInstanceMethod(NSApplication.self, reportSel) {
            originalReport = method_getImplementation(method)
            let block: @convention(block) (AnyObject, NSException) -> Void = { app, ex in
                RenderWatch.persistExceptionSynchronously(ex, kind: "EXCEPTION reported", via: "reportException")
                if let imp = ExceptionHooks.originalReport { unsafeBitCast(imp, to: Fn.self)(app, reportSel, ex) }
            }
            method_setImplementation(method, imp_implementationWithBlock(block))
        }
    }
}
