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

    static func isOrigin(_ identity: SquadronChatIdentity, of squadron: SquadronJSON) -> Bool {
        !identity.address.isEmpty && identity.address == squadron.origin_chat
    }

    static func matches(_ identity: SquadronChatIdentity, in rows: [SquadronJSON]) -> [String: SquadronJSON] {
        let matching = rows.filter { isOrigin(identity, of: $0) }
        return Dictionary(matching.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
    }

    static func notices(previous: SquadronJSON?, current: SquadronJSON) -> [String] {
        let prefix = "Squadron \(current.title) · "
        if current.finished_at != nil && previous?.finished_at == nil {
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
}
