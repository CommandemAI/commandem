import AppKit

/// Content-free trace of the transcript auto-follow decision (off by default;
/// COMMANDEM_TRACE_AUTOSCROLL=1). Added for the intermittent "does not follow
/// although I am at the bottom" report (2026-11-03): records geometry numbers,
/// the trigger, and whether a scroll was issued -- never message text.
/// Output: stderr plus a size-capped `<support>/autoscroll_trace.log`.
enum AutoScrollTrace {
    static let enabled = ProcessInfo.processInfo.environment["COMMANDEM_TRACE_AUTOSCROLL"] == "1"
    private static let maxBytes = 128 * 1024

    static func decision(trigger: String, scroll: NSScrollView, geometricallyAtBottom: Bool,
                         followInFlight: Bool, pinned: Bool, mode: ChatAutoScrollMode) {
        guard enabled else { return }
        write("decide trigger=\(trigger) mode=\(mode.rawValue) \(geometry(scroll)) "
              + "geomAtBottom=\(geometricallyAtBottom) followInFlight=\(followInFlight) pinned=\(pinned) threshold=24")
    }

    static func follow(issued: Bool, scroll: NSScrollView, note: String) {
        guard enabled else { return }
        write("follow issued=\(issued) \(note) \(geometry(scroll))")
    }

    /// Every pin change names its reason, so a recurrence names itself.
    static func pin(_ pinned: Bool, reason: String) {
        guard enabled else { return }
        write("pin pinned=\(pinned) reason=\(reason)")
    }

    static func note(_ text: String) {
        guard enabled else { return }
        write("note \(text)")
    }

    private static func geometry(_ scroll: NSScrollView) -> String {
        let doc = scroll.documentView?.bounds.height ?? 0
        let vis = scroll.documentVisibleRect
        return "offset=\(Int(vis.minY)) viewport=\(Int(vis.height)) content=\(Int(doc)) distance=\(Int(doc - vis.maxY))"
    }

    private static func write(_ line: String) {
        FileHandle.standardError.write(Data("commandem-autoscroll: \(line)\n".utf8))
        let url = ThemeStore.supportDir.appendingPathComponent("autoscroll_trace.log")
        let fm = FileManager.default
        try? fm.createDirectory(at: ThemeStore.supportDir, withIntermediateDirectories: true)
        if let size = (try? fm.attributesOfItem(atPath: url.path))?[.size] as? Int, size > maxBytes {
            try? fm.removeItem(at: url)
        }
        let data = Data("\(ISO8601DateFormatter().string(from: Date())) \(line)\n".utf8)
        if let h = try? FileHandle(forWritingTo: url) {
            defer { try? h.close() }
            h.seekToEndOfFile()
            h.write(data)
        } else {
            try? data.write(to: url)
        }
    }
}
