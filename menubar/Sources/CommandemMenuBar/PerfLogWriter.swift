import Foundation

/// Bounded append-only writer for the perf trace log. One open handle, a
/// running size count, and one rotation to `<path>.1` when the cap is hit.
/// Trigger: ~/.commandem-perf.log reached 191 MB because every line opened,
/// seeked and closed the file and nothing ever trimmed it. All work happens on
/// the private serial queue, so callers (including the main thread) only
/// enqueue.
final class PerfLogWriter {
    static let defaultMaxBytes = 20 * 1024 * 1024

    private let path: String
    private let maxBytes: Int
    let queue = DispatchQueue(label: "commandem.perf.writer")
    private var handle: FileHandle?
    private var size = 0

    init(path: String, maxBytes: Int = PerfLogWriter.defaultMaxBytes) {
        self.path = path
        self.maxBytes = maxBytes
    }

    /// Non-blocking for the caller.
    func append(_ line: String) {
        queue.async { self.write(line) }
    }

    /// Blocks until queued appends are written (tests only).
    func flush() { queue.sync {} }

    private func write(_ s: String) {
        guard let data = (s.hasSuffix("\n") ? s : s + "\n").data(using: .utf8) else { return }
        if handle == nil { open() }
        if size > 0, size + data.count > maxBytes { rotate() }
        guard let h = handle else { return }
        do {
            try h.write(contentsOf: data)
            size += data.count
        } catch {
            // The file may have been deleted or truncated under us: reopen once.
            try? h.close()
            handle = nil
            open()
            if let h2 = handle, (try? h2.write(contentsOf: data)) != nil { size += data.count }
        }
    }

    private func open() {
        let fm = FileManager.default
        if !fm.fileExists(atPath: path) { fm.createFile(atPath: path, contents: nil) }
        guard let h = FileHandle(forWritingAtPath: path) else { return }
        size = Int((try? h.seekToEnd()) ?? 0)
        handle = h
    }

    private func rotate() {
        try? handle?.close()
        handle = nil
        let old = path + ".1"
        let fm = FileManager.default
        try? fm.removeItem(atPath: old)
        try? fm.moveItem(atPath: path, toPath: old)
        open()
    }
}
