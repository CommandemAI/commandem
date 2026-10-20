import Foundation

/// Opt-in, content-free instrumentation for the finite mounted lifecycle
/// investigation. No project, event, executable or provider payload is logged.
@MainActor
enum ProjectNewsLifecycleTrace {
    private static let enabled = ProcessInfo.processInfo.environment["COMMANDEM_NEWS_LIFECYCLE_DIAGNOSTIC"] == "1"
    private static var sequence = 0
    private static var lines: [String] = []
    private static var overflow = false

    static var isEnabled: Bool { enabled }

    static func record(_ event: String, owner: AnyObject, detail: String = "") {
        guard enabled else { return }
        sequence += 1
        guard sequence <= 256 else { overflow = true; return }
        lines.append("news_lifecycle seq=\(sequence) event=\(event) object=\(ObjectIdentifier(owner).hashValue) \(detail)")
    }

    /// No console or file I/O runs in a representable update. The finite
    /// diagnostic drains this content-free memory buffer after observation.
    static func drain() -> (lines: [String], overflow: Bool) {
        defer { lines = []; sequence = 0; overflow = false }
        return (lines, overflow)
    }
}
