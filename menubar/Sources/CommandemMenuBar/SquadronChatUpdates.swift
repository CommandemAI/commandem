import CryptoKit
import Foundation

enum SquadronChatUpdates {
    struct Cursor: Codable, Equatable, Sendable {
        var seq = 0
        var moveSeq = 0
        var originSeq = 0
        var finishedAt: String?
        var activeBlockers: [String] = []
        var touchedAt: Double = 0
    }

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
        matches(identity, address: squadron.origin_chat, tab: squadron.origin_chat_tab)
    }

    static func matches(_ identity: SquadronChatIdentity, in rows: [SquadronJSON]) -> [String: SquadronJSON] {
        let matching = rows.filter { isOrigin(identity, of: $0) }
        return Dictionary(matching.map { ($0.id, $0) }, uniquingKeysWith: { first, _ in first })
    }

    private static func matches(_ identity: SquadronChatIdentity, address: String?, tab: String?) -> Bool {
        if let tab, !tab.isEmpty { return identity.tab == tab }
        return address?.isEmpty == false && identity.address == address
    }

    static func cursorKey(_ identity: SquadronChatIdentity, for row: SquadronJSON) -> String {
        let tab = identity.tab.flatMap { $0.isEmpty ? nil : $0 }
        let recipient = tab.map { "tab:" + $0 } ?? "address:" + identity.address
        return digest(row.id + "\u{0}" + recipient)
    }

    private static func digest(_ text: String) -> String {
        Data(SHA256.hash(data: Data(text.utf8))).base64EncodedString()
    }

    private static func isFormerOrigin(_ identity: SquadronChatIdentity, of event: SquadronEventJSON) -> Bool {
        guard event.eventKind == .originChatMove, let move = event.origin_move else { return false }
        return matches(identity, address: move.from_address, tab: move.from_tab)
    }

    static func receives(_ identity: SquadronChatIdentity, row: SquadronJSON) -> Bool {
        isOrigin(identity, of: row) || row.events.contains { isFormerOrigin(identity, of: $0) }
    }

    static func queueNotices(current: SquadronJSON, identity: SquadronChatIdentity, catchingUp: Bool,
                             cursor: inout Cursor) -> [String] {
        let prefix = "Squadron \(current.title) · "
        let events = current.events.sorted { ($0.seq ?? 0) < ($1.seq ?? 0) }
        var lines: [String] = []
        for event in events where isFormerOrigin(identity, of: event) {
            guard let seq = event.seq, seq > cursor.moveSeq else { continue }
            cursor.moveSeq = seq
            let label = event.origin_move?.to_label.flatMap { $0.isEmpty ? nil : String($0.prefix(100)) }
            lines.append(prefix + (label.map { "Updates moved to \($0)." } ?? "Updates moved to another chat."))
        }
        guard isOrigin(identity, of: current) else { return lines }

        let transfer = events.last { event in
            event.eventKind == .originChatMove && event.origin_move?.to_tab == current.origin_chat_tab
        }?.seq ?? 0
        let movedHere = transfer > cursor.originSeq
        if movedHere {
            cursor.originSeq = transfer
            cursor.seq = max(cursor.seq, transfer)
            cursor.finishedAt = nil
            cursor.activeBlockers = []
        }
        let summarize = catchingUp || movedHere
        var updates: [String] = []
        var raised = 0
        var claims = 0
        var completions = 0
        var queueChanged = false
        for event in events {
            guard let seq = event.seq, seq > cursor.seq else { continue }
            cursor.seq = seq
            switch event.eventKind {
            case .queueClaim?: claims += 1
            case .queueCompletion?: completions += 1
            case .queueBlocked?: raised += 1
            case .queuePause?: queueChanged = true
            case .statusChanged?:
                if [.blocked, .waitingOwner].contains(SquadronMemberStatusVocab.from(event.detail)) {
                    raised += 1
                }
                continue
            default:
                continue
            }
            if !summarize, let detail = event.detail, !detail.isEmpty {
                updates.append(String(detail.prefix(400)))
            }
        }

        let finishedAt = current.queue?.finished_at ?? current.finished_at
        let newFinish = finishedAt == cursor.finishedAt ? nil : finishedAt
        if let newFinish { cursor.finishedAt = newFinish }
        let blockers = activeBlockers(current)
        let previousBlockers = Set(cursor.activeBlockers)
        let fingerprinted = blockers.map { (digest($0), $0) }
        let newBlockers = fingerprinted.filter { !previousBlockers.contains($0.0) }.map(\.1)
        cursor.activeBlockers = fingerprinted.map(\.0).sorted()
        if summarize {
            guard movedHere || raised > 0 || !newBlockers.isEmpty || newFinish != nil
                    || claims > 0 || completions > 0 || queueChanged else { return lines }
            let blockerWord = raised == 1 ? "blocker" : "blockers"
            var facts = ["\(raised) \(blockerWord) raised, \(blockers.count) still open"]
            if let newFinish {
                facts.append("finished at " + finishTime(newFinish))
            }
            if claims > 0 || completions > 0 { facts.append("\(claims) claimed, \(completions) completed") }
            if queueChanged, current.queue?.paused_at == nil { facts.append("queue settings changed") }
            if movedHere && current.open != false && current.queue != nil {
                let counts = current.planned_tasks.reduce(into: [SquadronTaskStateVocab: Int]()) {
                    $0[$1.boardState, default: 0] += 1
                }
                facts.append("board: \(counts[.pending, default: 0]) pending, \(counts[.claimed, default: 0]) claimed, \(counts[.done, default: 0]) done, \(counts[.failed, default: 0]) failed")
            }
            let heading = movedHere ? "Updates moved here: " : "While this chat was closed: "
            lines.append(prefix + heading + facts.joined(separator: " · "))
        } else {
            if let newFinish { updates.append(finishSummary(current, at: newFinish)) }
            updates.append(contentsOf: newBlockers)
            var seen = Set<String>()
            lines.append(contentsOf: updates.filter { seen.insert($0).inserted }.map { prefix + $0 })
        }
        return lines
    }

    private static func activeBlockers(_ row: SquadronJSON) -> [String] {
        guard row.open != false else { return [] }
        var lines: [String] = []
        if row.queue?.paused_at != nil {
            let reason = row.queue?.pause_reason.flatMap { $0.isEmpty ? nil : String($0.prefix(240)) }
            lines.append(reason.map { "Queue is still paused. \($0)" } ?? "Queue is still paused.")
        }
        for member in row.members where member.isLive && [.blocked, .waitingOwner].contains(member.statusVocab) {
            let reason = member.blocked_reason.flatMap { $0.isEmpty ? nil : String($0.prefix(240)) }
            let status = member.statusVocab == .blocked ? "still blocked" : "still waiting for you"
            lines.append("\(member.id) is \(status)." + (reason.map { " " + $0 } ?? ""))
        }
        for task in row.planned_tasks where task.boardState == .claimed {
            guard let holder = task.claimed_by else { continue }
            if let member = row.members.first(where: { $0.id == holder }), member.isLive,
               member.stalenessVocab != .stale, member.stalenessVocab != .dead { continue }
            lines.append("Task \(task.ref) is still claimed by \(holder), whose lane is stale or inactive.")
        }
        let pending = row.planned_tasks.filter { $0.boardState == .pending }.count
        let hasLiveWorker = row.members.contains {
            $0.id != row.effectiveCoordinator && $0.isLive && $0.stalenessVocab != .dead
        }
        if row.queue?.enabled == true && pending > 0 && !hasLiveWorker {
            lines.append("\(pending) pending, no live worker.")
        }
        return lines
    }

    private static func finishTime(_ finish: String) -> String {
        if let year = Int(finish.prefix(4)), year < GoTime.minRealYear { return "--" }
        return ISODateCache.parse(finish)?.formatted(date: .abbreviated, time: .shortened) ?? finish
    }

    private static func finishSummary(_ squadron: SquadronJSON, at finish: String) -> String {
        let end = ISODateCache.parse(finish)
        let time = finishTime(finish)
        guard squadron.queue != nil || !squadron.planned_tasks.isEmpty else {
            let workers = squadron.members.filter { $0.id != squadron.effectiveCoordinator && $0.dismissed != true }
            let done = workers.filter { $0.statusVocab == .done }.count
            let stopped = workers.filter { $0.statusVocab == .stopped }.count
            let unresolved = workers.count - done - stopped
            let remaining = unresolved == 0 ? "" : ", \(unresolved) without a final report"
            return "\(done) finished, \(stopped) stopped\(remaining). Finished at \(time)."
        }
        let tasks = squadron.planned_tasks
        let done = tasks.filter { $0.boardState == .done }
        let failed = tasks.filter { $0.boardState == .failed }
        let verified = done.filter { $0.result?.hasPrefix("verified") == true }.count
        let unclaimed = tasks.count - done.count - failed.count
        var text = "Board finished. \(done.count) done (\(verified) verified by check, \(done.count - verified) claimed), \(failed.count) failed, \(unclaimed) unclaimed."
        text += " Finished at \(time)."
        if let start = squadron.created_at.flatMap(ISODateCache.parse), let end, end >= start {
            let elapsed = Int(end.timeIntervalSince(start))
            let units = elapsed < 60 ? "\(elapsed)s" : "\(elapsed / 60)m \(elapsed % 60)s"
            text += " Elapsed \(units)."
        }
        if !failed.isEmpty {
            let titles = failed.prefix(8).map { String($0.title.prefix(100)) }
            let more = failed.count > titles.count ? " and \(failed.count - titles.count) more" : ""
            text += " Failed tasks: " + titles.joined(separator: ", ") + more + "."
        }
        return text
    }

}
