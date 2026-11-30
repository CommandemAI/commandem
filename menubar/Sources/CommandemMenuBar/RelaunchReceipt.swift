import Darwin
import Foundation

// Where scripts look for the running app (read before writing a relaunch or
// "is it up" script): macOS `pgrep` skips its own ancestors, so a script run
// from inside the app's own process tree (a chat tab) can miss the app. Match
// the full executable path with `ps -axo pid,lstart,command`, not pgrep.

/// `commandem://relaunch`: the scriptable twin of the in-app Relaunch button.
enum RelaunchRoute {
    static func isRelaunch(_ url: URL) -> Bool {
        url.scheme == "commandem"
            && url.host == "relaunch"
            && url.pathComponents.filter { $0 != "/" }.isEmpty
    }
}

/// A file that proves a requested relaunch happened. The old process writes the
/// request half (old pid, request time, requester); the new process completes
/// it with its own pid and start time. A receipt with no new pid means the
/// relaunch was requested but no new process has claimed it yet.
struct RelaunchReceipt: Codable, Equatable {
    var oldPid: Int32
    var requestedAt: String
    var requester: String
    var newPid: Int32?
    var newStartedAt: String?
    var completedAt: String?

    static func fileURL(supportDir: URL) -> URL {
        supportDir.appendingPathComponent("diagnostics", isDirectory: true)
            .appendingPathComponent("relaunch-receipt.json")
    }

    static func iso(_ date: Date) -> String {
        let f = ISO8601DateFormatter()
        f.formatOptions = [.withInternetDateTime, .withFractionalSeconds]
        return f.string(from: date)
    }

    static func request(supportDir: URL, pid: Int32, requester: RelaunchRequester, now: Date = Date()) {
        let receipt = RelaunchReceipt(oldPid: pid, requestedAt: iso(now), requester: requester.rawValue)
        write(receipt, supportDir: supportDir)
    }

    /// Removes this process's own still-pending request (a relaunch that never started).
    /// A completed receipt, or one written by another process, is left alone.
    static func clearPending(supportDir: URL, pid: Int32) {
        let url = fileURL(supportDir: supportDir)
        guard let data = try? Data(contentsOf: url),
              let receipt = try? JSONDecoder().decode(RelaunchReceipt.self, from: data),
              receipt.newPid == nil, receipt.oldPid == pid else { return }
        try? FileManager.default.removeItem(at: url)
    }

    /// Called once at launch. Completes a pending receipt (no new pid yet, and
    /// written by a different process); returns the completed receipt.
    @discardableResult
    static func completeIfPending(supportDir: URL, pid: Int32, startedAt: Date, now: Date = Date()) -> RelaunchReceipt? {
        let url = fileURL(supportDir: supportDir)
        guard let data = try? Data(contentsOf: url),
              var receipt = try? JSONDecoder().decode(RelaunchReceipt.self, from: data),
              receipt.newPid == nil, receipt.oldPid != pid else { return nil }
        receipt.newPid = pid
        receipt.newStartedAt = iso(startedAt)
        receipt.completedAt = iso(now)
        write(receipt, supportDir: supportDir)
        return receipt
    }

    private static func write(_ receipt: RelaunchReceipt, supportDir: URL) {
        let url = fileURL(supportDir: supportDir)
        try? FileManager.default.createDirectory(at: url.deletingLastPathComponent(), withIntermediateDirectories: true)
        let encoder = JSONEncoder()
        encoder.outputFormatting = [.prettyPrinted, .sortedKeys]
        if let data = try? encoder.encode(receipt) { try? data.write(to: url, options: .atomic) }
    }

    /// This process's start time from the kernel, or nil if it cannot be read.
    static func currentProcessStart() -> Date? {
        var info = kinfo_proc()
        var size = MemoryLayout<kinfo_proc>.stride
        var mib: [Int32] = [CTL_KERN, KERN_PROC, KERN_PROC_PID, getpid()]
        guard sysctl(&mib, 4, &info, &size, nil, 0) == 0 else { return nil }
        let t = info.kp_proc.p_un.__p_starttime
        return Date(timeIntervalSince1970: TimeInterval(t.tv_sec) + TimeInterval(t.tv_usec) / 1_000_000)
    }
}

/// Plain-quit breadcrumbs. A quit that logged only "should-terminate-entered"
/// looked like a 35-minute hang when it was a clean 0.85 s exit. Each step
/// writes `QUIT-STEP <name> +<ms>ms <detail>` with ms since the first step.
enum QuitTrace {
    enum Step: String {
        case decision, reply, willTerminate = "will-terminate", lastLine = "last-line"
    }
    nonisolated(unsafe) private static var origin: DispatchTime?

    static func line(_ step: Step, elapsedMs: Int, detail: String = "") -> String {
        "QUIT-STEP \(step.rawValue) +\(elapsedMs)ms" + (detail.isEmpty ? "" : " \(detail)")
    }

    static func note(_ step: Step, detail: String = "", now: DispatchTime = .now()) {
        if origin == nil || step == .decision { origin = now }
        let ns = now.uptimeNanoseconds &- (origin ?? now).uptimeNanoseconds
        ChatTrace.note(line(step, elapsedMs: Int(ns / 1_000_000), detail: detail))
    }
}
