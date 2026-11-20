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

    func start(commandemPath: @escaping () -> String?) {
        guard loop == nil else { return }
        loop = Task { [weak self] in
            while !Task.isCancelled {
                let next = await Self.load(commandemPath: commandemPath(), brief: true)
                guard !Task.isCancelled, let self else { return }
                if let next {
                    let open = next.filter { $0.open != false }
                    if open != self.openSquadrons {
                        self.openSquadrons = open
                        self.revision += 1
                    }
                }
                do { try await Task.sleep(for: .seconds(60)) }
                catch { return }
            }
        }
    }

    nonisolated static func load(commandemPath: String?, brief: Bool) async -> [SquadronJSON]? {
        let args = ["squadron", "ls", "--json"] + (brief ? ["--brief"] : [])
        let result = await CommandemExec.capture(commandemPath: commandemPath, args, timeout: brief ? 10 : 30)
        return result.ok ? BridgeLive.decodeSquadrons(result.output) : nil
    }
}
