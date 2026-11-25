import Darwin
import Foundation

/// Why the main thread is not servicing the watchdog heartbeat: starved of CPU
/// ("descheduled"), parked in a kernel wait ("blocked"), or burning CPU
/// ("running"). The 2026-11-25 hang (a 126 s episode at load 295) was restarted
/// by a policy that could not tell these apart; the sample showed main on one
/// user-space leaf in all 1,561 samples while the process got 0.4% CPU. Only
/// `.descheduled` defers a restart; the other verdicts keep today's bounded
/// restart. Pure functions here; the live thread read is the one syscall.
enum MainThreadVerdict: String, Equatable {
    case descheduled, blocked, running, unknown

    // MARK: Live thread_info verdict

    /// Mach `thread_basic_info.run_state` values (TH_STATE_*).
    static let stateRunning: Int32 = 1
    static let stateWaiting: Int32 = 3
    static let stateUninterruptible: Int32 = 4

    /// Below this share of one core over the tick, a runnable main thread is
    /// treated as starved. A thread that is actually computing uses most of a
    /// core; one that is runnable but not scheduled uses almost none.
    static let starvedCPUShare = 0.1

    static func live(runState: Int32, cpuDelta: Double, wallDelta: Double) -> MainThreadVerdict {
        guard wallDelta.isFinite, wallDelta > 0, cpuDelta.isFinite, cpuDelta >= 0 else { return .unknown }
        switch runState {
        case stateWaiting, stateUninterruptible:
            return .blocked
        case stateRunning:
            return cpuDelta / wallDelta < starvedCPUShare ? .descheduled : .running
        default:
            return .unknown
        }
    }

    /// The live reading wins when it has an answer; the sample verdict covers
    /// a missing thread port or a tick with no usable delta.
    static func combine(live: MainThreadVerdict, sample: MainThreadVerdict) -> MainThreadVerdict {
        live == .unknown ? sample : live
    }

    // MARK: Sample-text verdict

    /// Main-thread leaf frames in these images are kernel waits; a leaf in
    /// anything else is user-space execution.
    static let kernelWaitImage = "(in libsystem_kernel.dylib)"

    /// Classifies the main thread's call graph in a `sample` report. Leaves are
    /// frames with no deeper child. Half or more of the samples on kernel-wait
    /// leaves is `blocked`; 90% or more on ONE user-space leaf is `descheduled`
    /// (a thread that was running would spread across leaves; one frozen on
    /// the same function for the whole capture was not getting the CPU).
    static func fromSample(_ text: String) -> MainThreadVerdict {
        let lines = text.components(separatedBy: "\n")
        guard let start = lines.firstIndex(where: { SampleThreadHeader.isMain($0) }) else { return .unknown }
        var frames: [(column: Int, count: Int, symbol: String)] = []
        for line in lines.dropFirst(start + 1) {
            if line.trimmingCharacters(in: .whitespaces).hasPrefix("Binary Images:")
                || line.trimmingCharacters(in: .whitespaces).hasPrefix("Total number in stack")
                || SampleThreadHeader.label(in: line) != nil { break }
            guard let frame = parseFrame(line) else { continue }
            frames.append(frame)
        }
        guard let root = frames.first, root.count > 0 else { return .unknown }
        var waitSamples = 0
        var userLeaves: [String: Int] = [:]
        for (i, frame) in frames.enumerated() {
            let next = i + 1 < frames.count ? frames[i + 1] : nil
            guard next == nil || next!.column <= frame.column else { continue }
            // A leaf's own samples are its count minus nothing: it has no children.
            if frame.symbol.contains(kernelWaitImage) { waitSamples += frame.count }
            else { userLeaves[frame.symbol, default: 0] += frame.count }
        }
        if Double(waitSamples) >= Double(root.count) * 0.5 { return .blocked }
        if let top = userLeaves.values.max(), Double(top) >= Double(root.count) * 0.9 { return .descheduled }
        return .unknown
    }

    private static func parseFrame(_ line: String) -> (column: Int, count: Int, symbol: String)? {
        var column = 0
        var rest = Substring(line)
        while let c = rest.first, c == " " || c == "+" || c == "!" || c == ":" || c == "|" {
            rest = rest.dropFirst(); column += 1
        }
        guard let space = rest.firstIndex(of: " "), let count = Int(rest[..<space]) else { return nil }
        let symbol = rest[rest.index(after: space)...].trimmingCharacters(in: .whitespaces)
        return symbol.isEmpty ? nil : (column, count, symbol)
    }

    // MARK: Live main-thread read

    /// The main thread's mach port, captured once on the main thread.
    nonisolated(unsafe) private static var mainPort: mach_port_t = 0

    static func captureMainThreadPort() {
        let grab = { mainPort = mach_thread_self() }
        if Thread.isMainThread { grab() } else { DispatchQueue.main.async(execute: grab) }
    }

    struct Reading: Equatable {
        let runState: Int32
        let cpuSeconds: Double
    }

    /// `thread_info(main, THREAD_BASIC_INFO)`: one cheap mach call, safe off-main
    /// while main is wedged. nil when the port was never captured.
    static func readMainThread() -> Reading? {
        let port = mainPort
        guard port != 0 else { return nil }
        var info = thread_basic_info()
        var count = mach_msg_type_number_t(MemoryLayout<thread_basic_info>.size / MemoryLayout<integer_t>.size)
        let kr = withUnsafeMutablePointer(to: &info) {
            $0.withMemoryRebound(to: integer_t.self, capacity: Int(count)) {
                thread_info(port, thread_flavor_t(THREAD_BASIC_INFO), $0, &count)
            }
        }
        guard kr == KERN_SUCCESS else { return nil }
        func secs(_ t: time_value_t) -> Double { Double(t.seconds) + Double(t.microseconds) / 1e6 }
        return Reading(runState: info.run_state, cpuSeconds: secs(info.user_time) + secs(info.system_time))
    }
}

/// Host pressure at hang time, in one log-friendly string. Settles whether a
/// wedge came from CPU contention or an I/O/purge storm (the 2026-11-25
/// pressure snapshot showed neither swift-frontend nor enough CPU for load
/// 295). Syscalls only: no subprocess, safe on the recovery path.
enum HostPressureNote {
    static func line() -> String {
        var level: Int32 = 0
        var size = MemoryLayout<Int32>.size
        let pressure = sysctlbyname("kern.memorystatus_vm_pressure_level", &level, &size, nil, 0) == 0
            ? String(level) : "?"
        var swap = xsw_usage()
        var swapSize = MemoryLayout<xsw_usage>.size
        let swapUsed = sysctlbyname("vm.swapusage", &swap, &swapSize, nil, 0) == 0
            ? String(swap.xsu_used / 1_048_576) + "MB" : "?"
        var fs = statfs()
        let free = statfs("/", &fs) == 0
            ? String(UInt64(fs.f_bavail) * UInt64(fs.f_bsize) / 1_073_741_824) + "GB" : "?"
        return "hostpressure[memLevel=\(pressure) swapUsed=\(swapUsed) diskFree=\(free)]"
    }
}
