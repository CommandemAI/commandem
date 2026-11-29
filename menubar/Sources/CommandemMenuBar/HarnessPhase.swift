import SwiftUI

// Harness-only instrumentation for the VM live-snapshot gate (Mission m-03f8638e, fable audit
// 2026-11-29). Two questions the first main VM run could not answer: WHEN did the stall start
// (the sampler declared it only after the first second was gone), and WHICH phase of the Plan
// pane spent the time (recomputeColumns, tableContent, the planHeader ViewThatFits). Everything
// real is behind `#if DEBUG` and `RenderWatch.isHarnessProcess`; the Release build gets empty
// stand-ins that only call the closure, so nothing here runs in Release.

#if DEBUG
enum HarnessPhase {
    private static let envActive: Bool = RenderWatch.isHarnessProcess(ProcessInfo.processInfo.environment)
    /// Offscreen unit tests (Mission m-aa38f554) switch recording on without a harness env.
    nonisolated(unsafe) static var forced = false
    /// True only in a harness process (live snapshots, snapshots, soak) or when a test forces it.
    static var active: Bool { forced || envActive }
    private static let lock = NSLock()
    private static var stats: [String: (n: Int, total: Double, max: Double)] = [:]

    static func record(_ name: String, seconds: Double) {
        lock.lock()
        var s = stats[name] ?? (0, 0, 0)
        s.n += 1; s.total += seconds; s.max = Swift.max(s.max, seconds)
        stats[name] = s
        lock.unlock()
    }

    /// A pure event count (body evaluations, memo hits): no wall time.
    static func count(_ name: String) {
        guard active else { return }
        record(name, seconds: 0)
    }

    /// Frozen copy for tests: name -> (n, total seconds).
    static func snapshot() -> [String: (n: Int, total: Double)] {
        lock.lock(); defer { lock.unlock() }
        return stats.mapValues { ($0.n, $0.total) }
    }

    static func time<T>(_ name: String, _ body: () -> T) -> T {
        guard active else { return body() }
        let t0 = ProcessInfo.processInfo.systemUptime
        defer { record(name, seconds: ProcessInfo.processInfo.systemUptime - t0) }
        return body()
    }

    /// "recomputeColumns n=12 total=0.640s max=0.210s; ..." sorted by total, "" when nothing ran.
    static func summary() -> String {
        lock.lock(); defer { lock.unlock() }
        return stats.sorted { $0.value.total > $1.value.total }.map {
            "\($0.key) n=\($0.value.n) total=\(String(format: "%.3f", $0.value.total))s max=\(String(format: "%.3f", $0.value.max))s"
        }.joined(separator: "; ")
    }
    static func reset() { lock.lock(); stats = [:]; lock.unlock() }
}

/// Pass-through layout that times its one subview's size negotiation, which for a ViewThatFits
/// is where its candidate measuring happens (a view-body timer cannot see layout).
struct HarnessTimedLayout: Layout {
    let name: String
    func sizeThatFits(proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) -> CGSize {
        HarnessPhase.time(name) { subviews.first?.sizeThatFits(proposal) ?? .zero }
    }
    func placeSubviews(in bounds: CGRect, proposal: ProposedViewSize, subviews: Subviews, cache: inout ()) {
        subviews.first?.place(at: bounds.origin, proposal: ProposedViewSize(bounds.size))
    }
}

extension View {
    @ViewBuilder func harnessPhase(_ name: String) -> some View {
        if HarnessPhase.active { HarnessTimedLayout(name: name) { self } } else { self }
    }
}

/// Run-loop span attribution (Mission m-aa38f554). The phase timers above only see code that
/// calls them; a Plan mount of ~1 s whose named phases sum to ~0.1 s has its time somewhere
/// they do not reach. Each main run-loop turn is split in two: DISPATCH (after the loop wakes,
/// up to the first before-waiting observer: blocks, timers, sources, so view-body evaluation
/// and state changes) and COMMIT (from there to the last before-waiting observer: the
/// CoreAnimation/SwiftUI transaction commit, so layout and display). Recorded only for turns of
/// at least 5 ms, under rl.dispatch and rl.commit, plus the *.long rows for turns of 100 ms+.
enum HarnessRunLoopSpans {
    private static var started = false
    private static var afterWaiting = 0.0
    private static var dispatchEnd = 0.0
    private static var armed = false

    static func startIfHarness() {
        guard HarnessPhase.active, !started else { return }
        started = true
        func now() -> Double { ProcessInfo.processInfo.systemUptime }
        func observer(_ activity: CFRunLoopActivity, order: CFIndex, _ handler: @escaping () -> Void) {
            let o = CFRunLoopObserverCreateWithHandler(kCFAllocatorDefault, activity.rawValue, true, order) { _, _ in handler() }
            CFRunLoopAddObserver(CFRunLoopGetMain(), o, .commonModes)
        }
        observer(.afterWaiting, order: CFIndex.min) { afterWaiting = now(); armed = true }
        // A nested or freshly entered loop works before it ever sleeps: no afterWaiting yet.
        observer(.beforeTimers, order: CFIndex.min) { if !armed { afterWaiting = now(); armed = true } }
        observer(.beforeWaiting, order: CFIndex.min) { dispatchEnd = now() }
        observer(.beforeWaiting, order: CFIndex.max) {
            guard armed, HarnessPhase.active else { return }
            armed = false
            let end = now()
            let dispatch = dispatchEnd - afterWaiting, commit = end - dispatchEnd
            if dispatch >= 0.005 { HarnessPhase.record("rl.dispatch(turns>=5ms)", seconds: dispatch) }
            if commit >= 0.005 { HarnessPhase.record("rl.commit(turns>=5ms)", seconds: commit) }
            if dispatch >= 0.1 { HarnessPhase.record("rl.dispatch.long(turns>=100ms)", seconds: dispatch) }
            if commit >= 0.1 { HarnessPhase.record("rl.commit.long(turns>=100ms)", seconds: commit) }
        }
    }
}

/// Stall ONSET sampler. RenderWatch's sampler runs once a second and declares a stall only
/// after the first second is gone, so the stack sample started after most of a ~1 s Plan mount
/// had passed. This watches main every 50 ms and requests the sample 250 ms into the stall.
enum HarnessStallOnset {
    static let onsetSeconds = 0.25
    private static let lock = NSLock()
    private static var sentAt: Date?
    private static var sampled = false
    private static var started = false

    static func startIfHarness() {
        guard HarnessPhase.active else { return }
        lock.lock(); if started { lock.unlock(); return }; started = true; lock.unlock()
        let t = Thread {
            while true {
                Thread.sleep(forTimeInterval: 0.05)
                tick(now: Date())
            }
        }
        t.qualityOfService = .utility
        t.name = "commandem.harness.stall-onset"
        t.start()
    }

    /// Pure-ish: a ping is outstanding at least `onsetSeconds` and not yet sampled -> request once.
    static func tick(now: Date) {
        lock.lock()
        if let sent = sentAt {
            let since = now.timeIntervalSince(sent)
            let fire = since >= onsetSeconds && !sampled
            if fire { sampled = true }
            lock.unlock()
            if fire { RenderWatch.requestOnsetSample(sinceSeconds: since) }
            return
        }
        sentAt = now
        lock.unlock()
        DispatchQueue.main.async {
            lock.lock(); sentAt = nil; sampled = false; lock.unlock()
        }
    }
}
#else
enum HarnessPhase {
    @inline(__always) static func time<T>(_ name: String, _ body: () -> T) -> T { body() }
    @inline(__always) static func count(_ name: String) {}
    static func summary() -> String { "" }
    static func reset() {}
}
extension View {
    @inline(__always) func harnessPhase(_ name: String) -> Self { self }
}
#endif
