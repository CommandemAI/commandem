import Foundation

// Lag and memory INSTRUMENTS (Mission m-25de40da, "App lag and memory:
// instruments before fixes"). They record; they never change app behavior.
//
//  - MemoryJournal: one sample every 5 minutes to <support>/diagnostics/memory.jsonl
//    so `commandem diag memory` can say whether footprint rises over hours.
//  - StallJournal: every main-thread stall of 250 ms or more, with the pane label,
//    to <support>/diagnostics/stalls.jsonl. RenderWatch's existing STALL tier
//    logs from 1 s and lives in a text log; this is the finer, structured one.
//
// Both write from a background queue only, never from a render path, and never
// write a preference. DEV MODE ONLY: nothing here starts, and the menu item is
// absent, unless DevMode is on (COMMANDEM_DEV=1 or `prefs dev_mode true`).

/// Dev mode, resolved ONCE at launch (same rule as support.DevMode in Go).
/// Off by default and not for normal use; relaunch after changing the pref.
enum DevMode {
    static let env = "COMMANDEM_DEV"
    private static let lock = NSLock()
    nonisolated(unsafe) private static var value = false

    static var enabled: Bool { lock.withLock { value } }

    /// The pure rule: env "1" wins, otherwise the `prefs dev_mode` output.
    static func resolve(env environment: [String: String], prefOutput: String?) -> Bool {
        if environment[env] == "1" { return true }
        return prefOutput?.trimmingCharacters(in: .whitespacesAndNewlines) == "true"
    }

    /// Reads the pref once through the existing prefs path (off main) and stores
    /// the answer. Never writes a preference.
    @discardableResult
    static func configureAtLaunch(commandemPath: String?) async -> Bool {
        let environment = ProcessInfo.processInfo.environment
        var pref: String?
        if environment[env] != "1" {
            let r = await CommandemExec.capture(commandemPath: commandemPath, ["prefs", "dev_mode"], timeout: 15)
            pref = r.ok ? r.output : nil
        }
        let on = resolve(env: environment, prefOutput: pref)
        lock.withLock { value = on }
        return on
    }

    static func setForTesting(_ on: Bool) { lock.withLock { value = on } }
}

/// Bounded append-only JSONL. Appends with O_APPEND; when the file passes
/// `maxBytes` it is rewritten (atomically) to its last `keepLines` lines.
enum DiagnosticsJSONL {
    static func append(_ line: String, to url: URL, keepLines: Int, maxBytes: Int) {
        let fm = FileManager.default
        try? fm.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
        if !fm.fileExists(atPath: url.path) {
            fm.createFile(atPath: url.path, contents: nil, attributes: [.posixPermissions: 0o600])
        }
        guard let handle = try? FileHandle(forWritingTo: url) else { return }
        _ = try? handle.seekToEnd()
        try? handle.write(contentsOf: Data((line + "\n").utf8))
        try? handle.close()
        let size = (try? fm.attributesOfItem(atPath: url.path)[.size] as? Int) ?? 0
        guard size > maxBytes, let data = try? Data(contentsOf: url) else { return }
        let lines = String(decoding: data, as: UTF8.self).split(separator: "\n", omittingEmptySubsequences: true)
        guard lines.count > keepLines else { return }
        let kept = lines.suffix(keepLines).joined(separator: "\n") + "\n"
        try? kept.write(to: url, atomically: true, encoding: .utf8)
    }
}

enum MemoryJournal {
    static let interval: TimeInterval = 300
    static let keepLines = 2000
    static let maxBytes = 512 * 1024
    private static let queue = DispatchQueue(label: "commandem.memory-journal", qos: .utility)
    nonisolated(unsafe) private static var timer: DispatchSourceTimer?

    /// One JSON line. Field names are the contract with `commandem diag memory`
    /// (internal/diag.Sample).
    static func line(now: Date, uptime: TimeInterval, resident: Int64, footprint: Int64) -> String {
        let ts = ISO8601DateFormatter().string(from: now)
        return "{\"ts\":\"\(ts)\",\"uptime_sec\":\(Int(uptime)),\"resident_bytes\":\(resident),\"footprint_bytes\":\(footprint)}"
    }

    /// (resident, footprint) of this process from task_vm_info. Footprint is the
    /// number Activity Monitor calls Memory; it is what grows in a leak.
    static func currentBytes() -> (resident: Int64, footprint: Int64) {
        var info = task_vm_info_data_t()
        var count = mach_msg_type_number_t(MemoryLayout<task_vm_info_data_t>.size / MemoryLayout<integer_t>.size)
        let kr = withUnsafeMutablePointer(to: &info) {
            $0.withMemoryRebound(to: integer_t.self, capacity: Int(count)) {
                task_info(mach_task_self_, task_flavor_t(TASK_VM_INFO), $0, &count)
            }
        }
        guard kr == KERN_SUCCESS else { return (0, 0) }
        return (Int64(info.resident_size), Int64(info.phys_footprint))
    }

    static var isRunning: Bool { queue.sync { timer != nil } }

    static func stopForTesting() {
        queue.sync { timer?.cancel(); timer = nil }
    }

    /// Starts the 5-minute timer (first sample after 30 s). Idempotent. The
    /// handler runs on the journal queue, never on main.
    static func start(diagnosticsDir: URL) {
        queue.sync {
            guard timer == nil else { return }
            let url = diagnosticsDir.appendingPathComponent("memory.jsonl")
            let t = DispatchSource.makeTimerSource(queue: queue)
            t.schedule(deadline: .now() + 30, repeating: interval)
            let started = ProcessInfo.processInfo.systemUptime
            t.setEventHandler {
                let bytes = currentBytes()
                let text = line(now: Date(), uptime: ProcessInfo.processInfo.systemUptime - started,
                                resident: bytes.resident, footprint: bytes.footprint)
                DiagnosticsJSONL.append(text, to: url, keepLines: keepLines, maxBytes: maxBytes)
            }
            timer = t
            t.resume()
        }
    }
}

enum StallJournal {
    /// A main-thread wedge this long is recorded. 250 ms is the point where a
    /// click or keystroke starts to feel late.
    static let threshold: TimeInterval = 0.25
    static let keepLines = 1000
    static let maxBytes = 256 * 1024
    private static let queue = DispatchQueue(label: "commandem.stall-journal", qos: .utility)
    nonisolated(unsafe) private static var url: URL?

    /// The JSON line for one stall, or nil when it is under the threshold.
    /// Pure: the caller supplies the clock reading.
    static func entry(duration: TimeInterval, pane: String, window: String, hang: Bool,
                      now: Date, threshold: TimeInterval = StallJournal.threshold) -> String? {
        guard duration >= threshold else { return nil }
        let obj: [String: Any] = [
            "ts": ISO8601DateFormatter().string(from: now),
            "ms": Int((duration * 1000).rounded()),
            "pane": pane, "window": window,
            "kind": hang ? "hang" : "stall",
        ]
        guard let data = try? JSONSerialization.data(withJSONObject: obj, options: [.sortedKeys]) else { return nil }
        return String(decoding: data, as: UTF8.self)
    }

    static func start(diagnosticsDir: URL) {
        queue.sync { url = diagnosticsDir.appendingPathComponent("stalls.jsonl") }
    }

    /// Called from RenderWatch's heartbeat service block, which runs on MAIN the
    /// moment it frees. It only hops to the journal queue; the string build and
    /// the file write happen off main. No-op until start(diagnosticsDir:).
    static func record(duration: TimeInterval, pane: String, window: String, hang: Bool) {
        guard duration >= threshold else { return }
        let now = Date()
        queue.async {
            guard let url, let line = entry(duration: duration, pane: pane, window: window, hang: hang, now: now) else { return }
            DiagnosticsJSONL.append(line, to: url, keepLines: keepLines, maxBytes: maxBytes)
        }
    }
}

/// Menu action behind "Capture Lag Sample": runs `commandem diag lag` off main.
enum LagCapture {
    /// The tray item's title, or nil (item absent) outside dev mode.
    static var menuItemTitle: String? { DevMode.enabled ? "Capture Lag Sample" : nil }

    /// Starts the loggers only in dev mode. Called once after configureAtLaunch.
    static func startLoggersIfDevMode(diagnosticsDir: URL) {
        guard DevMode.enabled else { return }
        MemoryJournal.start(diagnosticsDir: diagnosticsDir)
        StallJournal.start(diagnosticsDir: diagnosticsDir)
    }

    static func run(commandemPath: String?) async -> String {
        let r = await CommandemExec.capture(commandemPath: commandemPath, ["diag", "lag", "--json"], timeout: 60)
        return r.ok ? "Lag sample saved under diagnostics/lag." : "Lag sample failed. Run `commandem diag lag` for the reason."
    }
}
