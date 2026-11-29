import SwiftUI

// Harness-only instrumentation for the VM live-snapshot gate (Mission m-03f8638e, fable audit
// 2026-11-29). Two questions the first main VM run could not answer: WHEN did the stall start
// (the sampler declared it only after the first second was gone), and WHICH phase of the Plan
// pane spent the time (recomputeColumns, tableContent, the planHeader ViewThatFits). Everything
// real is behind `#if DEBUG` and `RenderWatch.isHarnessProcess`; the Release build gets empty
// stand-ins that only call the closure, so nothing here runs in Release.

#if DEBUG
enum HarnessPhase {
    /// True only in a harness process (live snapshots, snapshots, soak).
    static let active: Bool = RenderWatch.isHarnessProcess(ProcessInfo.processInfo.environment)
    private static let lock = NSLock()
    private static var stats: [String: (n: Int, total: Double, max: Double)] = [:]

    static func record(_ name: String, seconds: Double) {
        lock.lock()
        var s = stats[name] ?? (0, 0, 0)
        s.n += 1; s.total += seconds; s.max = Swift.max(s.max, seconds)
        stats[name] = s
        lock.unlock()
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
    static func summary() -> String { "" }
    static func reset() {}
}
extension View {
    @inline(__always) func harnessPhase(_ name: String) -> Self { self }
}
#endif
