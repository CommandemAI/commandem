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

    nonisolated static func loadDetail(commandemPath: String?, project: String, id: String) async -> SquadronJSON? {
        let result = await CommandemExec.capture(commandemPath: commandemPath,
                                                 ["squadron", "show", project, id, "--json"], timeout: 30)
        return result.ok ? decodeDetail(result.output, project: project, id: id) : nil
    }

    nonisolated static func decodeDetail(_ output: String, project: String, id: String) -> SquadronJSON? {
        guard let reply = try? JSONDecoder().decode(DetailReply.self, from: Data(output.utf8)),
              reply.squadron.project == project, reply.squadron.id == id, reply.squadron.open != false else { return nil }
        return reply.squadron
    }

    nonisolated static func load(commandemPath: String?, brief: Bool) async -> [SquadronJSON]? {
        let args = ["squadron", "ls", "--json"] + (brief ? ["--brief"] : [])
        let result = await CommandemExec.capture(commandemPath: commandemPath, args, timeout: brief ? 10 : 30)
        return result.ok ? BridgeLive.decodeSquadrons(result.output) : nil
    }
}
