import Foundation
import Observation

/// The composer needs identity and status only, so its app-lifetime poll skips
/// git observation. Bridge requests the richer list on its existing cadence.
@MainActor @Observable
final class SquadronStore {
    static let shared = SquadronStore()

    private(set) var openSquadrons: [SquadronJSON] = []
    private(set) var revision = 0
    private(set) var presentation: Presentation?

    struct Presentation: Equatable {
        let nonce = UUID()
        let chat: ObjectIdentifier
        let squadron: SquadronJSON
    }

    func present(_ id: String, for chat: CommandemChat) -> Bool {
        guard let squadron = openSquadrons.first(where: { $0.id == id }) else { return false }
        presentation = Presentation(chat: ObjectIdentifier(chat), squadron: squadron)
        return true
    }
    @ObservationIgnored private var loop: Task<Void, Never>?
    @ObservationIgnored private var refreshing = false
    @ObservationIgnored private var noticeCursors: SquadronNoticeCursorFile.Cursors?
    @ObservationIgnored private let cursorFile: SquadronNoticeCursorFile

    init(cursorFile: SquadronNoticeCursorFile = SquadronNoticeCursorFile()) {
        self.cursorFile = cursorFile
    }

    private struct ChatSubscription {
        weak var chat: CommandemChat?
        let identity: SquadronChatIdentity
        var previous: [String: SquadronJSON]
        var catchingUp = true
    }

    @ObservationIgnored private var chatSubscriptions: [ObjectIdentifier: ChatSubscription] = [:]

    func watchChat(_ chat: CommandemChat, identity: SquadronChatIdentity) {
        let key = ObjectIdentifier(chat)
        guard SquadronChatUpdates.enabled(tab: chat.registryPreferenceKey) else {
            chatSubscriptions.removeValue(forKey: key)
            return
        }
        if let existing = chatSubscriptions[key], existing.chat === chat,
           existing.identity.address == identity.address, existing.identity.tab == identity.tab { return }
        chatSubscriptions[key] = ChatSubscription(
            chat: chat, identity: identity, previous: SquadronChatUpdates.matches(identity, in: openSquadrons)
        )
    }

    func unwatchChat(_ chat: CommandemChat) {
        chatSubscriptions.removeValue(forKey: ObjectIdentifier(chat))
    }

    private func postChatUpdates(_ next: [SquadronJSON], commandemPath: String?) async {
        guard !chatSubscriptions.isEmpty else { return }
        let returned = Set(next.map(\.id))
        let previous = chatSubscriptions.values.flatMap { $0.previous.values }
        var details: [SquadronJSON] = []
        var checked = Set<String>()
        for record in previous where !returned.contains(record.id) {
            guard checked.insert(record.id).inserted else { continue }
            if let detail = await Self.loadDetail(commandemPath: commandemPath, project: record.project,
                                                  id: record.id, includeClosed: true), detail.open == false {
                details.append(detail)
            }
        }
        let loaded = noticeCursors ?? [:]
        var cursors = noticeCursors == nil ? await cursorFile.load() : loaded
        guard !Task.isCancelled else { return }
        let priorCursors = cursors
        let rows = (next + details).sorted { $0.id < $1.id }
        for key in Array(chatSubscriptions.keys) {
            guard var subscription = chatSubscriptions[key], let chat = subscription.chat,
                  SquadronChatUpdates.enabled(tab: chat.registryPreferenceKey) else {
                chatSubscriptions.removeValue(forKey: key)
                continue
            }
            let matched = SquadronChatUpdates.matches(subscription.identity, in: rows)
            let previous = subscription.previous
            subscription.previous = matched.filter { $0.value.open != false }
            for (id, record) in previous where !returned.contains(id) && matched[id] == nil {
                // Retry slow or failed detail reads on the next poll.
                subscription.previous[id] = record
            }
            let catchingUp = subscription.catchingUp
            subscription.catchingUp = false
            chatSubscriptions[key] = subscription
            var lines: [String] = []
            for row in rows where SquadronChatUpdates.receives(subscription.identity, row: row) {
                let recipient = SquadronChatUpdates.cursorKey(subscription.identity, for: row)
                let previous = cursors[recipient] ?? SquadronChatUpdates.Cursor()
                var cursor = previous
                lines += SquadronChatUpdates.queueNotices(current: row, identity: subscription.identity,
                                                          catchingUp: catchingUp, cursor: &cursor)
                if cursor != previous {
                    cursor.touchedAt = Date().timeIntervalSince1970
                    cursors[recipient] = cursor
                }
            }
            if !lines.isEmpty {
                chat.messages.append(CommandemChat.ChatMessage(role: "system", text: lines.joined(separator: catchingUp ? " | " : "\n")))
            }
        }
        let bounded = SquadronNoticeCursorFile.bounded(cursors)
        noticeCursors = bounded
        if priorCursors != bounded {
            await cursorFile.save(bounded)
        }
    }

    func start(commandemPath: @escaping () -> String?) {
        guard loop == nil else { return }
        loop = Task { [weak self] in
            while !Task.isCancelled {
                guard let self else { return }
                await self.refresh(commandemPath: commandemPath())
                do { try await Task.sleep(for: .seconds(60)) }
                catch { return }
            }
        }
    }

    func refresh(commandemPath: String?) async {
        guard !ClickWindowCapture.active, commandemPath != nil, !refreshing else { return }
        refreshing = true
        defer { refreshing = false }
        let replay = !chatSubscriptions.isEmpty
        guard let next = await Self.load(commandemPath: commandemPath, brief: true, replay: replay),
              !Task.isCancelled else { return }
        await postChatUpdates(next, commandemPath: commandemPath)
        guard !Task.isCancelled else { return }
        apply(next)
    }

    func installClickWindowSquadron(_ squadron: SquadronJSON) {
        guard ClickWindowCapture.active else { return }
        apply([squadron])
    }

    private func apply(_ next: [SquadronJSON]) {
        let open = next.filter { $0.open != false }
        guard open != openSquadrons else { return }
        openSquadrons = open
        revision += 1
    }

    private struct DetailReply: Decodable { let squadron: SquadronJSON }

    nonisolated static func loadDetail(commandemPath: String?, project: String, id: String, includeClosed: Bool = false) async -> SquadronJSON? {
        let result = await CommandemExec.capture(commandemPath: commandemPath,
                                                 ["squadron", "show", project, id, "--json"], timeout: 30)
        return result.ok ? decodeDetail(result.output, project: project, id: id, includeClosed: includeClosed) : nil
    }

    nonisolated static func decodeDetail(_ output: String, project: String, id: String, includeClosed: Bool = false) -> SquadronJSON? {
        guard let reply = try? JSONDecoder().decode(DetailReply.self, from: Data(output.utf8)),
              reply.squadron.project == project, reply.squadron.id == id, includeClosed || reply.squadron.open != false else { return nil }
        return reply.squadron
    }

    nonisolated static func load(commandemPath: String?, brief: Bool, replay: Bool = false,
                                project: String? = nil, closedLimit: Int = 64) async -> [SquadronJSON]? {
        let args = ["squadron", "ls"] + (project.map { [$0] } ?? []) + ["--json"] + (brief ? ["--brief"] : [])
        if replay {
            let result = await CommandemExec.capture(commandemPath: commandemPath,
                                                     args + ["--all", "--closed-limit", String(closedLimit)], timeout: 10)
            if result.ok { return BridgeLive.decodeSquadrons(result.output) }
            guard result.combined.contains("unknown flag: --closed-limit") else { return nil }
        }
        let result = await CommandemExec.capture(commandemPath: commandemPath, args, timeout: brief ? 10 : 30)
        return result.ok ? BridgeLive.decodeSquadrons(result.output) : nil
    }
}
