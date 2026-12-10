import AppKit

/// An explicit rendered load witness. Missing AX controls are never an empty registry.
enum LiveSnapshotOperationCatalog: Equatable {
    case loading, failed, ready(Int)

    init?(value: String) {
        if value == "loading" { self = .loading }
        else if value == "failed" { self = .failed }
        else if value.hasPrefix("ready:"), let count = Int(value.dropFirst(6)),
                count >= 0, String(count) == value.dropFirst(6) { self = .ready(count) }
        else { return nil }
    }
    /// The rendered witness exists for the live-snapshot harness only. The
    /// product view never shows it (it counted only Missions with an id and so
    /// contradicted a list full of Missions).
    static func witnessEnabled(_ env: [String: String] = ProcessInfo.processInfo.environment) -> Bool {
        env["COMMANDEM_LIVE_SNAPSHOT"] != nil || env["POLARIS_LIVE_SNAPSHOT"] != nil
    }
    var value: String {
        switch self {
        case .loading: return "loading"
        case .failed: return "failed"
        case .ready(let count): return "ready:\(count)"
        }
    }
    var label: String {
        switch self {
        case .loading: return "Loading Missions for Operation selection…"
        case .failed: return "Mission selection is unavailable. Refresh Plan and review its load error."
        case .ready(0): return "No selectable Missions in this Plan scope."
        case .ready(let count): return "\(count) Mission\(count == 1 ? "" : "s") available for Operation selection."
        }
    }
}

/// SwiftUI ScrollView children can be absent from ordinary AX traversal.
/// Query only this window's visible content, then walk the real returned nodes.
@MainActor
enum LiveSnapshotOperationAX {
    enum Failure: Error { case unavailable(String) }
    static func isCheckbox(_ node: NSObject) -> Bool {
        let role = (node as? any NSAccessibilityProtocol)?.accessibilityRole()
            ?? (node as AnyObject).accessibilityRole?()
        return role == .checkBox
    }
    static func uniqueControl(_ matches: [NSObject]) throws -> NSObject? {
        guard matches.count <= 1 else { throw Failure.unavailable("duplicate-control") }
        return matches.first
    }
    static func press(_ node: NSObject) -> Bool {
        if let ax = node as? any NSAccessibilityProtocol { return ax.accessibilityPerformPress() }
        return (node as AnyObject).accessibilityPerformPress?() ?? false
    }
    /// `budget` bounds the whole query in wall-clock seconds. The live harness
    /// keeps the 2 s default; an in-process test under machine load passes a
    /// longer one, because the hit-test grid alone can outlast 2 s there and
    /// every retry then fails the same way (operation-observer-time-or-host).
    static func nodes(_ root: NSView, hitTesting: Bool = true, budget: TimeInterval = 2) throws -> [NSObject] {
        guard let owner = root.window, owner.isVisible,
              root.bounds.width.isFinite, root.bounds.height.isFinite,
              root.bounds.width > 0, root.bounds.height > 0,
              root.bounds.width <= 6144, root.bounds.height <= 5120 else {
            throw Failure.unavailable("operation-observer-host")
        }
        let columns = Int(ceil(root.bounds.width / 12)), rows = Int(ceil(root.bounds.height / 10))
        guard columns > 0, rows > 0, columns <= 512, rows <= 512,
              columns * rows <= 32768 else { throw Failure.unavailable("operation-query-bound") }
        let deadline = ProcessInfo.processInfo.systemUptime + budget
        var pending: [NSObject] = [root], result: [NSObject] = []
        var seen = Set<ObjectIdentifier>(), edges = 0
        func check() throws {
            guard root.window === owner, owner.isVisible,
                  ProcessInfo.processInfo.systemUptime < deadline else {
                throw Failure.unavailable("operation-observer-time-or-host")
            }
        }
        func append(_ children: [NSObject]) throws {
            try check()
            edges += children.count
            guard edges <= 32768, pending.count + children.count <= 32768 else {
                throw Failure.unavailable("operation-edge-bound")
            }
            pending.append(contentsOf: children)
        }
        func walk() throws {
            while let node = pending.popLast() {
                try check()
                guard seen.insert(ObjectIdentifier(node)).inserted else { continue }
                guard seen.count <= 4096 else { throw Failure.unavailable("operation-node-bound") }
                if let view = node as? NSView, let window = view.window, window !== owner {
                    throw Failure.unavailable("operation-foreign-window")
                }
                result.append(node)
                if NSStringFromClass(type(of: node)).contains("NSAccessibilityTextLink") { continue }
                if let ax = node as? any NSAccessibilityProtocol {
                    try append((ax.accessibilityChildren() ?? []).compactMap { $0 as? NSObject })
                    try append((ax.accessibilityContents() ?? []).compactMap { $0 as? NSObject })
                }
                try append((node.accessibilityAttributeValue(.children) as? [NSObject]) ?? [])
                if let view = node as? NSView { try append(view.subviews) }
            }
        }
        try walk()
        guard hitTesting else { return result }
        for y in 0..<rows {
            for x in 0..<columns {
                try check()
                let point = NSPoint(x: root.bounds.minX + min(root.bounds.width - 0.5, CGFloat(x) * 12 + 6),
                                    y: root.bounds.minY + min(root.bounds.height - 0.5, CGFloat(y) * 10 + 5))
                let screen = NSAccessibility.screenPoint(fromView: root, point: point)
                if let hit = root.accessibilityHitTest(screen) as? NSObject,
                   !seen.contains(ObjectIdentifier(hit)) {
                    try append([hit]); try walk()
                }
            }
        }
        try check()
        return result
    }
}

/// The same bounded wait used by the live probe; an unfinished load never passes.
@MainActor
enum LiveSnapshotOperationWait {
    enum Failure: Error { case deadline }
    static func until(timeout: TimeInterval, _ predicate: () throws -> Bool) async throws {
        let deadline = ProcessInfo.processInfo.systemUptime + timeout
        repeat {
            try Task.checkCancellation()
            if try predicate() { return }
            try await Task.sleep(nanoseconds: 50_000_000)
        } while ProcessInfo.processInfo.systemUptime < deadline
        throw Failure.deadline
    }
}
