import Darwin
import Foundation

/// SystemLoad is a cheap, subprocess-free read of machine CPU pressure, used to
/// back off the app's own polling exactly when the machine is saturated.
///
/// The reported lag was "laggy with multiple agents running": several `claude`
/// processes saturate the CPU, and under that saturation every subprocess the
/// app spawns (a 42MB binary) balloons from ~17ms to ~1.8s. The app's routine
/// 5s queue poll then competes with the agents for the exact cores they need.
/// So when load is high we poll LESS -- the opposite of piling on.
///
/// `getloadavg` is a libc syscall (no fork/exec), so reading pressure costs
/// nothing and, crucially, adds no subprocess of its own. The 0.7 threshold
/// matches the load/core saturation line the Go side already calibrated
/// (internal/llm/syscap: load/core > 0.6 is the "busy" note; we use a slightly
/// higher bar before throttling UI freshness).
enum SystemLoad {
    /// 1-minute load average divided by core count, or 0 if unavailable.
    static func perCore() -> Double {
        var avg = [Double](repeating: 0, count: 3)
        guard getloadavg(&avg, 3) >= 1 else { return 0 }
        let cores = max(1, ProcessInfo.processInfo.activeProcessorCount)
        return avg[0] / Double(cores)
    }

    /// True when the machine is CPU-saturated (a load/core over the threshold),
    /// i.e. when the app should stop competing so hard with whatever is running.
    static func saturated(threshold: Double = 0.7) -> Bool {
        perCore() > threshold
    }
}
