import Foundation

enum SquadronChatUpdates {
    static let mutedTabsKey = "commandem.squadron.chatUpdates.mutedTabs"

    static func enabled(tab: String, defaults: UserDefaults = .standard) -> Bool {
        !tab.isEmpty && !(defaults.stringArray(forKey: mutedTabsKey) ?? []).contains(tab)
    }

    static func setEnabled(_ enabled: Bool, tab: String, defaults: UserDefaults = .standard) {
        guard !tab.isEmpty else { return }
        var muted = Set(defaults.stringArray(forKey: mutedTabsKey) ?? [])
        if enabled { muted.remove(tab) } else { muted.insert(tab) }
        defaults.set(muted.sorted(), forKey: mutedTabsKey)
    }

    static func notices(previous: SquadronJSON?, current: SquadronJSON) -> [String] {
        let prefix = "Squadron \(current.title) · "
        if complete(current) && previous.map(complete) != true {
            let workers = current.members.filter { $0.id != current.coordinator && $0.dismissed != true }
            let done = workers.filter { $0.status == "done" }.count
            let stopped = workers.filter { $0.status == "stopped" }.count
            let unresolved = workers.count - done - stopped
            let remaining = unresolved == 0 ? "" : ", \(unresolved) without a final report"
            return [prefix + "\(done) finished, \(stopped) stopped\(remaining)."]
        }
        guard current.open != false else { return [] }
        return current.members.compactMap { member in
            guard member.isLive, member.status == "blocked" || member.status == "waiting_owner" else { return nil }
            let old = previous?.members.first { $0.id == member.id }
            guard old?.status != member.status || old?.blocked_reason != member.blocked_reason else { return nil }
            let status = member.status == "blocked" ? "blocked" : "waiting for you"
            let reason = member.blocked_reason.map { " · " + String($0.prefix(240)) } ?? ""
            return prefix + "\(member.id) is \(status)" + reason
        }
    }

    private static func complete(_ squadron: SquadronJSON) -> Bool {
        if squadron.open == false { return true }
        let workers = squadron.members.filter { $0.id != squadron.coordinator && $0.dismissed != true }
        return !workers.isEmpty && workers.allSatisfy { !$0.isLive && ($0.status == "done" || $0.status == "stopped") }
    }
}
