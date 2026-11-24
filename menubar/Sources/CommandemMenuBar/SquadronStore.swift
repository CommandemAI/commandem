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
    @ObservationIgnored private var loadedSquadrons = false

    private struct ChatSubscription {
        weak var chat: CommandemChat?
        let identity: SquadronChatIdentity
        var previous: [String: SquadronJSON]
        var baselined: Bool
    }

    @ObservationIgnored private var chatSubscriptions: [ObjectIdentifier: ChatSubscription] = [:]

    func watchChat(_ chat: CommandemChat, identity: SquadronChatIdentity) {
        let key = ObjectIdentifier(chat)
        guard SquadronChatUpdates.enabled(tab: chat.registryPreferenceKey) else {
            chatSubscriptions.removeValue(forKey: key)
            return
        }
        if let existing = chatSubscriptions[key], existing.chat === chat, existing.identity == identity { return }
        chatSubscriptions[key] = ChatSubscription(chat: chat, identity: identity,
                                                 previous: chatMatches(identity, in: openSquadrons),
                                                 baselined: loadedSquadrons)
    }

    private func chatMatches(_ identity: SquadronChatIdentity, in rows: [SquadronJSON]) -> [String: SquadronJSON] {
        Dictionary(uniqueKeysWithValues: SquadronChatMatch.resolveAll(identity, in: rows)
            .filter { $0.source != .workbench }
            .map { ($0.squadron.id, $0.squadron) })
    }

    private func postChatUpdates(_ next: [SquadronJSON], commandemPath: String?) async {
        let stillOpen = Set(next.map(\.id))
        let previous = chatSubscriptions.values.flatMap { $0.previous.values }
        var closed: [String: SquadronJSON] = [:]
        var checked = Set<String>()
        for record in previous where !stillOpen.contains(record.id) {
            guard checked.insert(record.id).inserted else { continue }
            if let detail = await Self.loadDetail(commandemPath: commandemPath, project: record.project,
                                                  id: record.id, includeClosed: true), detail.open == false {
                closed[record.id] = detail
            }
        }
        guard !Task.isCancelled else { return }
        for key in Array(chatSubscriptions.keys) {
            guard var subscription = chatSubscriptions[key], let chat = subscription.chat,
                  SquadronChatUpdates.enabled(tab: chat.registryPreferenceKey) else {
                chatSubscriptions.removeValue(forKey: key)
                continue
            }
            let matched = chatMatches(subscription.identity, in: next)
            let previous = subscription.previous
            subscription.previous = matched
            let baselined = subscription.baselined
            subscription.baselined = true
            chatSubscriptions[key] = subscription
            guard baselined else { continue }
            var lines = matched.values.sorted(by: { $0.id < $1.id }).flatMap {
                SquadronChatUpdates.notices(previous: previous[$0.id], current: $0)
            }
            for id in previous.keys.sorted() {
                if let current = closed[id] {
                    lines += SquadronChatUpdates.notices(previous: previous[id], current: current)
                }
            }
            if !lines.isEmpty {
                chat.messages.append(contentsOf: lines.map { CommandemChat.ChatMessage(role: "system", text: $0) })
            }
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
        guard let next = await Self.load(commandemPath: commandemPath, brief: true), !Task.isCancelled else { return }
        await postChatUpdates(next, commandemPath: commandemPath)
        guard !Task.isCancelled else { return }
        loadedSquadrons = true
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

    nonisolated static func load(commandemPath: String?, brief: Bool) async -> [SquadronJSON]? {
        let args = ["squadron", "ls", "--json"] + (brief ? ["--brief"] : [])
        let result = await CommandemExec.capture(commandemPath: commandemPath, args, timeout: brief ? 10 : 30)
        return result.ok ? BridgeLive.decodeSquadrons(result.output) : nil
    }
}
