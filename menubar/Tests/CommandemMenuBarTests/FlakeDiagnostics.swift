import Foundation

/// Shared words for timing-sensitive tests, so a failure says how long it
/// waited, against what deadline and how busy the machine was, instead of
/// leaving the next reader to guess whether load or a real bug did it.
enum FlakeDiagnostics {
    /// One-, five- and fifteen-minute load averages, for example "load 12.3/10.1/8.0".
    static func load() -> String {
        var values = [Double](repeating: 0, count: 3)
        guard getloadavg(&values, 3) == 3 else { return "load unknown" }
        return "load " + values.map { String(format: "%.1f", $0) }.joined(separator: "/")
    }

    /// A timeout message: what was awaited, elapsed against the deadline, and load.
    static func timeout(_ what: String, elapsed: TimeInterval, deadline: TimeInterval) -> String {
        String(format: "%@ not satisfied after %.2fs (deadline %.2fs); %@", what, elapsed, deadline, load())
    }

    /// The fastest of `runs` timed calls of `body`, in seconds. A one-off
    /// preemption on a loaded machine lengthens some calls but cannot make
    /// any call faster than the work really costs, so the minimum is the
    /// stable measure for a "stays under N ms" budget.
    static func fastest(runs: Int, _ body: () -> Void) -> TimeInterval {
        var best = TimeInterval.greatestFiniteMagnitude
        for _ in 0..<runs {
            let start = ProcessInfo.processInfo.systemUptime
            body()
            best = min(best, ProcessInfo.processInfo.systemUptime - start)
        }
        return best
    }
}
