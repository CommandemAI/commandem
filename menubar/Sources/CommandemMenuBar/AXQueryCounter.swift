import AppKit
import SwiftUI

// MEASURE WHAT WE ARE SLOW *AT*, not merely that we are slow (phase 170).
//
// The reframing this instrument serves, and it is the best one the campaign has
// had: every refuted lever attacked "we have too much stuff". This attacks "we
// are pathologically expensive to ANSWER". A client like a deck tracker is
// almost certainly just enumerating apps to find its game -- a question a lean
// app answers in microseconds and ours answers in 280-450ms.
//
// So the counter is per-METHOD and TIMED. That distinguishes:
//   * client CLASS -- hit-test heavy = pointer tracking; children/role heavy =
//     tree scan; frame heavy = window-geometry polling (the deck-tracker
//     pattern);
//   * and far more usefully, WHICH OF OUR RESPONSES IS THE SLOW ONE.
//
// COST DISCIPLINE unchanged: a counter bump plus two clock reads per call. At
// the observed peak (316 requests/s) that is noise against a response measured
// in milliseconds -- and the timings prove it rather than assuming it.
//
// ATTRIBUTION: macOS passes NO caller identity into these callbacks, so this
// counts VOLUME and COST only. Naming the caller is done by sampling blocked
// clients at wedge time (RenderWatch.sampleAXCallers), never guessed here.
enum AXMethod: Int, CaseIterable {
    case children, frame, value, label, title, role, hitTest, isElement

    /// Short tag for the compact wedge-line breakdown.
    var tag: String {
        switch self {
        case .children: return "chil"
        case .frame: return "frame"
        case .value: return "val"
        case .label: return "lbl"
        case .title: return "titl"
        case .role: return "role"
        case .hitTest: return "hit"
        case .isElement: return "isel"
        }
    }
}

enum AXQueryCounter {
    private static let lock = NSLock()

    private static var counts = [UInt64](repeating: 0, count: AXMethod.allCases.count)
    private static var nanos = [UInt64](repeating: 0, count: AXMethod.allCases.count)
    /// Small per-method ring of recent durations, for p90. Bounded so the
    /// instrument's own memory is O(1).
    private static var samples = [[UInt32]](repeating: [], count: AXMethod.allCases.count)
    private static let sampleDepth = 128

    private static var total: UInt64 = 0
    private static var lastSampleTotal: UInt64 = 0
    private static var lastSampleCounts = [UInt64](repeating: 0, count: AXMethod.allCases.count)
    /// Per-method rate published each sampler tick (the breakdown a wedge line
    /// reports), plus the aggregate rate and its recent history.
    private static var rateByMethod = [UInt64](repeating: 0, count: AXMethod.allCases.count)
    private static var rate: UInt64 = 0
    private static var history: [UInt64] = []
    private static let historyDepth = 15
    /// The per-method mix at the BUSIEST second seen. A wedge line's
    /// instantaneous breakdown is empty by construction (a blocked client
    /// completes nothing), so the mix that matters is the one from just before
    /// main went down.
    private static var peakRateEver: UInt64 = 0
    private static var peakBreakdown = ""

    /// Record one serviced request and how long WE took to answer it.
    @inline(__always)
    static func record(_ m: AXMethod, nanos ns: UInt64) {
        lock.lock()
        counts[m.rawValue] &+= 1
        nanos[m.rawValue] &+= ns
        total &+= 1
        if samples[m.rawValue].count >= sampleDepth { samples[m.rawValue].removeFirst() }
        samples[m.rawValue].append(UInt32(min(ns / 1000, UInt64(UInt32.max)))) // microseconds
        lock.unlock()
    }

    static var lifetime: UInt64 {
        lock.lock(); defer { lock.unlock() }
        return total
    }

    /// Sampler tick: publish aggregate + per-method rates over the last second.
    static func sampleTick() {
        lock.lock()
        rate = total &- lastSampleTotal
        lastSampleTotal = total
        for i in counts.indices {
            rateByMethod[i] = counts[i] &- lastSampleCounts[i]
            lastSampleCounts[i] = counts[i]
        }
        history.append(rate)
        if history.count > historyDepth { history.removeFirst(history.count - historyDepth) }
        if rate > peakRateEver {
            peakRateEver = rate
            let parts = AXMethod.allCases.compactMap { m -> String? in
                let r = rateByMethod[m.rawValue]
                return r > 0 ? "\(m.tag):\(r)" : nil
            }
            peakBreakdown = parts.joined(separator: " ")
        }
        lock.unlock()
    }

    static var currentRate: UInt64 {
        lock.lock(); defer { lock.unlock() }
        return rate
    }

    /// Peak per-second rate over the last `historyDepth` seconds.
    ///
    /// LOAD-BEARING, and the first live run is why: during a wedge the
    /// instantaneous rate collapses to 0 BY CONSTRUCTION, because requests are
    /// serviced on the main thread that is stuck, so a blocked client completes
    /// nothing. Reading `+0/s` at a wedge as "nothing was traversing us" is
    /// exactly backwards -- it is the signature of a client BLOCKED on us. The
    /// informative number is what was arriving just before main went down.
    static var recentPeakRate: UInt64 {
        lock.lock(); defer { lock.unlock() }
        return history.max() ?? 0
    }

    /// The per-method mix at the busiest second, and the slowest responder by
    /// mean -- the two facts that aim a fix. Reported on wedge lines because the
    /// live breakdown there is empty by construction.
    static func peakMixNote() -> String {
        lock.lock(); defer { lock.unlock() }
        var slowest = ""
        var worst: UInt64 = 0
        for m in AXMethod.allCases where counts[m.rawValue] > 0 {
            let mean = nanos[m.rawValue] / counts[m.rawValue] / 1000
            if mean > worst { worst = mean; slowest = m.tag }
        }
        // TOTAL time we have spent answering, across all methods. THE decisive
        // number for whether caching our responses can help at all: if our own
        // answers account for a few ms against 280-450ms traversals, then the
        // cost lives in SwiftUI's element tree BENEATH this host -- which this
        // subclass never intercepts and a cache here cannot touch.
        var totalMs: UInt64 = 0
        for m in AXMethod.allCases { totalMs &+= nanos[m.rawValue] / 1_000_000 }
        let mix = peakBreakdown.isEmpty ? "" : " mix[\(peakBreakdown)]"
        let slow = slowest.isEmpty ? "" : " slowest=\(slowest)@\(worst)us"
        return mix + slow + " ourTotal=\(totalMs)ms"
    }

    /// Compact per-method rate breakdown for a wedge line: "[frame:88 hit:203]".
    /// Zero-rate methods are omitted so the line stays readable.
    static func rateBreakdown() -> String {
        lock.lock(); defer { lock.unlock() }
        let parts = AXMethod.allCases.compactMap { m -> String? in
            let r = rateByMethod[m.rawValue]
            return r > 0 ? "\(m.tag):\(r)" : nil
        }
        return parts.isEmpty ? "" : "[" + parts.joined(separator: " ") + "]"
    }

    /// Full per-method report for the census: count, mean and p90 response time.
    /// This is the line that names WHICH RESPONSE is expensive.
    static func methodReport() -> String {
        lock.lock(); defer { lock.unlock() }
        let parts = AXMethod.allCases.compactMap { m -> String? in
            let c = counts[m.rawValue]
            guard c > 0 else { return nil }
            let meanUs = nanos[m.rawValue] / c / 1000
            let s = samples[m.rawValue].sorted()
            let p90 = s.isEmpty ? 0 : s[min(s.count - 1, s.count * 90 / 100)]
            return "\(m.tag) n=\(c) mean=\(meanUs)us p90=\(p90)us"
        }
        return parts.isEmpty ? "none" : parts.joined(separator: ", ")
    }
}

/// An NSHostingView that measures the accessibility requests arriving at it.
///
/// Our panes are already hosted in per-pane `NSHostingView`s (IsolatedHost),
/// which is exactly where a client's traversal enters our view tree -- so
/// subclassing puts the instrument on the real path with no new plumbing.
///
/// Every override times `super` and defers to it, so BEHAVIOR IS UNCHANGED.
final class CountingHostingView<Content: View>: NSHostingView<Content> {

    /// THE CONSTRAINT-QUIET CUT (2026-08-21). The launch wedge's loop, from
    /// the 08:04/08:19 mid-wedge samples + the 04:04 crash stack:
    ///
    ///   inner graph invalidation (chat replay, ~100+/s at launch)
    ///     -> NSHostingView.setNeedsUpdate -> needsUpdateConstraints = true
    ///     -> propagates to the WINDOW (the exact chain that crashed at 04:04)
    ///     -> window constraint+layout cycle -> outer pass re-sizes the panes
    ///     -> AppKitPlatformViewHost.coreLayoutTraits -> a FULL Auto Layout
    ///        sweep over both hosted subtrees (NSButton metrics, autoresizing
    ///        constraint rebuilds -- all in the sample)
    ///
    /// Cheap with the glance companion (one NSTextView), ~10ms with the full
    /// roadmap's constraint-heavy subtree -- at replay rate, main saturates.
    ///
    /// A fill-only host (sizingOptions == []) has NOTHING to tell the window's
    /// constraint system: it publishes no intrinsic size, so its own
    /// updateConstraints pass is contractually empty. Swallowing the flag
    /// breaks the loop at the boundary. Subview-driven constraint updates
    /// (an NSViewRepresentable INSIDE the hosted tree) propagate through the
    /// subviews' OWN flags and are untouched; inner RENDERING still runs via
    /// needsLayout. Kill switch: COMMANDEM_HOST_CONSTRAINT_QUIET=0.
    ///
    /// Counted, not assumed: RenderWatch prints swallowed/passed rates in the
    /// wedge line, so the owner's next launch VERIFIES the mechanism -- if a
    /// wedge still fires with sets swallowed at replay rate, the mechanism
    /// was wrong and the counter says what to chase next.
    /// The mount handshake needs the real path: the host lives at
    /// translatesAutoresizingMaskIntoConstraints = false, so its FRAME comes
    /// from the container's constraints, and the first constraint pass is
    /// what establishes it. Swallowing from birth rendered the panes BLANK
    /// (caught by the assembled-window harness, twice). The cut therefore
    /// arms only after the first real constraint pass has run in a window --
    /// the storm it exists to stop is a steady-state phenomenon, well after
    /// mount.
    private var constraintPassCount = 0

    override func updateConstraints() {
        constraintPassCount += 1
        super.updateConstraints()
    }

    override var needsUpdateConstraints: Bool {
        get { super.needsUpdateConstraints }
        set {
            if newValue && HostConstraintStats.quiet && sizingOptions.isEmpty
                && window != nil && constraintPassCount > 0 {
                // Swallow the WALK, keep the UPDATE. The first version of this
                // cut returned bare, and the assembled-window harness caught
                // the panes rendering BLANK: NSHostingView schedules its graph
                // flush through this very path, so severing it severed
                // rendering. needsLayout reaches the same layout() ->
                // flushTransactions render pass through the display cycle --
                // but as a per-frame boolean, so replay-rate invalidations
                // coalesce to one inner layout per frame, and the window's
                // constraint machinery (the sweep that saturated main) never
                // hears about any of it.
                HostConstraintStats.swallowed()
                super.needsLayout = true
                return
            }
            if newValue { HostConstraintStats.passed() }
            super.needsUpdateConstraints = newValue
        }
    }

    @inline(__always)
    private func measured<T>(_ m: AXMethod, _ body: () -> T) -> T {
        let t0 = DispatchTime.now().uptimeNanoseconds
        let out = body()
        AXQueryCounter.record(m, nanos: DispatchTime.now().uptimeNanoseconds &- t0)
        return out
    }

    override func accessibilityChildren() -> [Any]? {
        measured(.children) { super.accessibilityChildren() }
    }
    override func accessibilityFrame() -> NSRect {
        measured(.frame) { super.accessibilityFrame() }
    }
    override func accessibilityValue() -> Any? {
        measured(.value) { super.accessibilityValue() }
    }
    override func accessibilityLabel() -> String? {
        measured(.label) { super.accessibilityLabel() }
    }
    override func accessibilityTitle() -> String? {
        measured(.title) { super.accessibilityTitle() }
    }
    override func accessibilityRole() -> NSAccessibility.Role? {
        measured(.role) { super.accessibilityRole() }
    }
    override func accessibilityHitTest(_ point: NSPoint) -> Any? {
        measured(.hitTest) { super.accessibilityHitTest(point) }
    }
    override func isAccessibilityElement() -> Bool {
        measured(.isElement) { super.isAccessibilityElement() }
    }
}


/// Rates for the constraint-quiet cut, read by RenderWatch's wedge lines.
enum HostConstraintStats {
    /// READ ONCE. This is a `let`, and that is load-bearing.
    ///
    /// It shipped as a COMPUTED static on CountingHostingView reading
    /// ProcessInfo.environment, and the 2026-08-21 15:30Z wedge sample shows
    /// what that cost: 248 samples in the getter -> commandemEnv ->
    /// `_NSSwiftProcessInfo.environment.getter`, which MATERIALISES THE WHOLE
    /// ENVIRONMENT DICTIONARY -- on every needsUpdateConstraints set, a path
    /// measured at ~480/s. The fix for a hot-path storm had itself put an
    /// allocation on the hot path: the render doctrine's own rule ("a render
    /// path must never block... a single stat() is tolerated; anything heavier
    /// moves to a cache") broken by the person who wrote it down.
    ///
    /// It also could not live on CountingHostingView at all -- that type is
    /// generic, and Swift has no static stored properties on generics, which
    /// is exactly how it ended up computed in the first place.
    static let quiet: Bool =
        ProcessInfo.processInfo.commandemEnv("HOST_CONSTRAINT_QUIET") != "0"

    nonisolated(unsafe) private static var _swallowed: UInt64 = 0
    nonisolated(unsafe) private static var _passed: UInt64 = 0
    private static let lock = NSLock()
    static func swallowed() { lock.lock(); _swallowed &+= 1; lock.unlock() }
    static func passed() { lock.lock(); _passed &+= 1; lock.unlock() }
    static func snapshot() -> (swallowed: UInt64, passed: UInt64) {
        lock.lock(); defer { lock.unlock() }
        return (_swallowed, _passed)
    }
}
