import Foundation

/// How a relaunch restarts many chats (chat-open-lag diagnosis, 2026-11-17). Pure and ordered: the tab the
/// owner is looking at first, the rest by most recent use, and a tab selected while still pending jumps ahead.
enum RelaunchStartPolicy {
    /// Concurrent provider-readiness waits. Two serialized a relaunch of ~20 tabs into 60 to 370 second tails
    /// behind a few slow `claude --resume` starts (drafts/chat-open-lag/DIAGNOSIS.md, cause 1); four keeps the
    /// deliberate stagger against a thundering herd while letting slow starts overlap.
    static let maxConcurrentReadiness = 4
    static func slots(running: Int) -> Int { max(0, maxConcurrentReadiness - running) }
}

struct RelaunchStartItem: Equatable, Hashable {
    let namespace: String
    let lastUsed: Date?
}

struct RelaunchStartQueue: Equatable {
    private(set) var pending: [RelaunchStartItem]

    /// `selected` are the visible tabs' namespaces in pane order.
    init(items: [RelaunchStartItem], selected: [String]) {
        let indexed = items.enumerated().map { (index: $0.offset, item: $0.element) }
        let front = selected.compactMap { ns in items.first { $0.namespace == ns } }
        var seen = Set<String>()
        let head = front.filter { seen.insert($0.namespace).inserted }
        let rest = indexed.filter { !seen.contains($0.item.namespace) }.sorted { a, b in
            switch (a.item.lastUsed, b.item.lastUsed) {
            case let (x?, y?) where x != y: return x > y
            case (_?, nil): return true
            case (nil, _?): return false
            default: return a.index < b.index
            }
        }.map(\.item)
        pending = head + rest
    }

    /// The owner selected a tab that is still waiting: it goes to the front. No effect once started.
    mutating func promote(namespace: String) {
        guard let index = pending.firstIndex(where: { $0.namespace == namespace }), index > 0 else { return }
        pending.insert(pending.remove(at: index), at: 0)
    }

    mutating func next() -> RelaunchStartItem? {
        pending.isEmpty ? nil : pending.removeFirst()
    }
}

/// What a chat tab's body shows while it has no messages. Reconnecting always wins over the setup card.
enum ChatBlankState: Equatable {
    case reconnecting, setupCard, none
    static func resolve(reconnecting: Bool, setupEligible: Bool) -> ChatBlankState {
        reconnecting ? .reconnecting : (setupEligible ? .setupCard : .none)
    }
}

enum RelaunchReconnectingText {
    static func line(elapsed: TimeInterval) -> String {
        "Reconnecting\u{2026} \(max(0, Int(elapsed)))s"
    }
}

enum RelaunchLogFields {
    /// Additive field for the CHAT-RELAUNCH line: spawn to provider-ready, so slow sessions can be named by size.
    static func readySuffix(milliseconds: Int?) -> String {
        milliseconds.map { " ready_ms=\(max(0, $0))" } ?? ""
    }
}
