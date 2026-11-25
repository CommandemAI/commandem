import Foundation

/// One command run in a terminal tab, from the shell integration's marks.
/// Slice V ships the type and an empty store; slice D fills it.
struct TerminalBlock: Equatable, Identifiable {
    var id: String
    var project: String
    var tab: String
    var command: String
    var exitCode: Int?
    var startedAt: Date
    var endedAt: Date?
}

/// In-memory index of recent blocks per project. Not a render path: callers
/// read it on demand, never per keystroke.
final class TerminalBlockStore: @unchecked Sendable {
    static let shared = TerminalBlockStore()
    private let lock = NSLock()
    private var byProject: [String: [TerminalBlock]] = [:]
    private static let perProjectCap = 200

    init() {}

    func register(_ block: TerminalBlock) {
        lock.lock(); defer { lock.unlock() }
        var list = byProject[block.project, default: []]
        list.removeAll { $0.id == block.id }
        list.append(block)
        if list.count > Self.perProjectCap { list.removeFirst(list.count - Self.perProjectCap) }
        byProject[block.project] = list
    }

    func lastBlock(project: String) -> TerminalBlock? {
        lock.lock(); defer { lock.unlock() }
        return byProject[project]?.last
    }

    func lastFailed(project: String) -> TerminalBlock? {
        lock.lock(); defer { lock.unlock() }
        return byProject[project]?.last { ($0.exitCode ?? 0) != 0 }
    }
}
