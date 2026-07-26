import Foundation

// SwitchProbe: the per-switch LATENCY instrument (perf deep-pass round 4).
//
// Why it exists: the round-3 A/B proved frame-count sampling structurally
// blind to first-frame latency -- a 12s census counts work deferred off the
// critical frame identically to work on it, so a fix that redistributes
// layout (the two-phase transcript paint) measures as "flat" even if the
// switch FEELS faster. This probe measures the felt thing directly: the
// wall-clock gap from "selection changed to project X" to "the first frame
// containing X's transcript COMMITTED".
//
// Mechanics: begin(X) stamps when the window's selection lands on X (sidebar
// click, dock menu, commandem:// open, and the launch restore all funnel
// through that one onChange). The transcript's body calls markBody(X) on
// every eval (one locked dict lookup, RenderWatch-tick cheap); the FIRST
// eval for a pending X consumes the stamp and schedules the delta on the
// next main-queue turn -- i.e. AFTER the current render transaction commits
// (body -> layout -> draw), so the number includes the layout cost that
// dominated the hang history, not just body eval.
//
// One-shot + self-cleaning: begin overwrites a stale pending stamp; consume
// removes it; a stamp older than staleWindow is discarded unlogged (a switch
// that lands on a non-chat tab never evals the transcript -- its stamp must
// not pollute a chat visit minutes later). Results go to stderr AND a
// size-capped durable log under the support dir (the render_storms.log
// pattern) so a scripted A/B can drive switches and read the numbers back
// from a normally-launched app.
enum SwitchProbe {
    private static let lock = NSLock()
    private static var pending: [String: CFAbsoluteTime] = [:]
    /// A pending stamp older than this is stale: the switch landed somewhere
    /// that never painted a transcript. Generous enough to survive a slow
    /// cold resume, small enough that a later visit reads as a new event.
    static let staleWindow: CFAbsoluteTime = 10

    static func begin(_ project: String, at now: CFAbsoluteTime = CFAbsoluteTimeGetCurrent()) {
        lock.lock()
        pending[project] = now
        lock.unlock()
    }

    /// Pure consume half, the test seam: returns the START stamp if a fresh
    /// one was pending for this project, else nil. Always removes the stamp
    /// (stale ones die here rather than lingering into a later visit).
    static func consumeStart(_ project: String, at now: CFAbsoluteTime = CFAbsoluteTimeGetCurrent()) -> CFAbsoluteTime? {
        lock.lock()
        let t0 = pending.removeValue(forKey: project)
        lock.unlock()
        guard let t0, now - t0 < staleWindow else { return nil }
        return t0
    }

    /// Called from ChatTranscriptView.body on every eval. Cheap on the
    /// non-pending path (one locked lookup). On the first eval after a
    /// switch it schedules the delta for AFTER this render transaction
    /// commits, so layout is inside the measurement.
    static func markBody(_ project: String) {
        guard let t0 = consumeStart(project) else { return }
        DispatchQueue.main.async {
            let ms = (CFAbsoluteTimeGetCurrent() - t0) * 1000
            record(project: project, ms: ms)
        }
    }

    // MARK: - Recording (render_storms.log pattern: stderr + durable capped file)

    private static let timingLog: URL = ThemeStore.supportDir
        .appendingPathComponent("switch_timings.log")
    private static let timingLogMaxBytes = 64 * 1024

    private static func record(project: String, ms: Double) {
        let line = String(format: "switch-to-first-frame %.0fms project=%@", ms, project)
        FileHandle.standardError.write(Data("commandem-switch: \(line)\n".utf8))
        let stamp = ISO8601DateFormatter().string(from: Date())
        guard let data = "\(stamp) \(line)\n".data(using: .utf8) else { return }
        let fm = FileManager.default
        try? fm.createDirectory(at: ThemeStore.supportDir, withIntermediateDirectories: true)
        // Rotate by truncation when oversized -- a diagnostic log, not an
        // audit trail; the recent tail is what matters.
        if let attrs = try? fm.attributesOfItem(atPath: timingLog.path),
           let size = attrs[.size] as? Int, size > timingLogMaxBytes {
            try? fm.removeItem(at: timingLog)
        }
        if let h = try? FileHandle(forWritingTo: timingLog) {
            defer { try? h.close() }
            h.seekToEndOfFile()
            h.write(data)
        } else {
            try? data.write(to: timingLog)
        }
    }
}
