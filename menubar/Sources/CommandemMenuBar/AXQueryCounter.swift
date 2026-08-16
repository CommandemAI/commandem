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
