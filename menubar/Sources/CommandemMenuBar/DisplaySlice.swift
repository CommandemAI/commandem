import Foundation

// DisplaySlice: the shared LAYOUT-budget slicer for the unbounded-render
// worklist (docs/unbounded-render-audit.md). Every freeze in the app's
// history came from one pattern -- variable-sized content laid out in one
// pass -- and every fix is one of two slices: HEAD (files, sources, docs:
// the reader starts at the top) or TAIL (command/exec/log output: the end
// is what matters). Line-boundary snapped, hidden count reported so the
// UI can say what it cut. Pure, unit-tested, and deliberately dumb.
enum DisplaySlice {
    /// The default one-pass layout budget for monospaced/plain text sinks.
    static let cap = 48 * 1024
    /// The budget for per-row content inside lazy lists (the chat fold size).
    static let rowCap = 6000

    static func head(_ s: String, cap: Int = cap) -> (shown: Substring, hidden: Int) {
        guard s.count > cap else { return (Substring(s), 0) }
        var slice = s.prefix(cap)
        if let nl = slice.lastIndex(of: "\n") { slice = slice[..<nl] }
        return (slice, s.count - slice.count)
    }

    static func tail(_ s: String, cap: Int = cap) -> (shown: Substring, hidden: Int) {
        guard s.count > cap else { return (Substring(s), 0) }
        var slice = s.suffix(cap)
        if let nl = slice.firstIndex(of: "\n"), slice.index(after: nl) < slice.endIndex {
            slice = slice[slice.index(after: nl)...]
        }
        return (slice, s.count - slice.count)
    }
}
