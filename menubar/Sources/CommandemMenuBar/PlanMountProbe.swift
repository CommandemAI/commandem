import Foundation

/// Pure measurement and flag parsing for the Plan-mount experiment (Mission
/// m-aa38f554). Everything here is offscreen-testable; the harness in
/// LiveSnapshot.swift only drives it.

/// Accumulates the gaps between fixed-interval main-actor ticks. A "gap" is the
/// time a tick arrived late (elapsed minus the tick interval). `max` is the
/// worst single stall; `sumOver` is the total of every gap above the
/// threshold, so a stall split into several short ones still shows up.
struct PlanMountGapStats: Equatable {
    static let tickInterval = 0.020
    static let sumThreshold = 0.050

    private(set) var maxGap = 0.0
    private(set) var sumOver = 0.0
    private(set) var ticks = 0

    mutating func record(elapsed: Double, interval: Double = PlanMountGapStats.tickInterval,
                         threshold: Double = PlanMountGapStats.sumThreshold) {
        let gap = max(0, elapsed - interval)
        ticks += 1
        maxGap = max(maxGap, gap)
        if gap > threshold { sumOver += gap }
    }
}

enum PlanMountProbe {
    /// Runs the 20 ms tick loop for `seconds` on the main actor and returns the
    /// gap statistics. Uses systemUptime (monotonic, survives guest clock jumps).
    @MainActor static func measure(seconds: Double) async -> PlanMountGapStats {
        var stats = PlanMountGapStats()
        var last = ProcessInfo.processInfo.systemUptime
        let end = last + seconds
        while last < end {
            try? await Task.sleep(nanoseconds: UInt64(PlanMountGapStats.tickInterval * 1_000_000_000))
            let now = ProcessInfo.processInfo.systemUptime
            stats.record(elapsed: now - last)
            last = now
        }
        return stats
    }

    /// COMMANDEM_LIVE_SNAPSHOT_PLANT=plan-mount-block:<seconds>[,...]: the seconds
    /// to block main inside the Plan mount, nil when absent or malformed.
    static func plantSeconds(_ raw: String?) -> Double? {
        let prefix = "plan-mount-block:"
        for item in (raw ?? "").split(separator: ",") where item.hasPrefix(prefix) {
            guard let s = Double(item.dropFirst(prefix.count)), s.isFinite, s > 0, s <= 60 else { return nil }
            return s
        }
        return nil
    }

    /// Harness-only one-shot block, armed by the harness and fired from the
    /// Plan board's body (so main blocks during the mount itself).
    @MainActor static var armedBlock: Double?
    @MainActor static var firedBlock: (seconds: Double, actual: Double)?

    @MainActor static func fireArmedBlock() {
        guard let seconds = armedBlock else { return }
        armedBlock = nil
        let start = ProcessInfo.processInfo.systemUptime
        Thread.sleep(forTimeInterval: seconds)
        firedBlock = (seconds, ProcessInfo.processInfo.systemUptime - start)
    }
}

/// Arm D (experiment, Mission m-aa38f554): COMMANDEM_DASH_STRIP_COLUMNS=N draws
/// exactly N columns in DashCompactStrip, no outer ViewThatFits. Read once.
enum DashStripDiagnostics {
    static let forcedColumns: Int? = parseColumns(ProcessInfo.processInfo.commandemEnv("DASH_STRIP_COLUMNS"))

    static func parseColumns(_ raw: String?) -> Int? {
        guard let raw, let n = Int(raw.trimmingCharacters(in: .whitespaces)) else { return nil }
        return max(1, min(n, 8))
    }

    /// Candidate layouts the outer ViewThatFits builds (1 when forced).
    static func candidates(tiles: Int, forced: Int?) -> Int {
        forced != nil ? 1 : max(1, min(tiles + 1, 8))
    }

    static func line(tiles: Int, forced: Int?) -> String {
        let mode = forced != nil ? "fixed" : "fit"
        let columns = forced.map(String.init) ?? "auto"
        return "DASH-STRIP mode=\(mode) columns=\(columns) candidates=\(candidates(tiles: tiles, forced: forced)) tiles=\(tiles)"
    }

    /// Written from onAppear (never from body); the harness reads it and logs.
    private static let lock = NSLock()
    private nonisolated(unsafe) static var mounted: String?
    static func noteMounted(tiles: Int) {
        let l = line(tiles: tiles, forced: forcedColumns)
        lock.lock(); mounted = l; lock.unlock()
    }
    static var mountedLine: String? { lock.lock(); defer { lock.unlock() }; return mounted }
}
