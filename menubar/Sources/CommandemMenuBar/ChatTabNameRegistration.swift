import Foundation
import SwiftUI

/// Reusable registration for a durable open tab; never starts a chat/provider.
struct OpenChatTabName: Sendable, Equatable {
    let project: String
    let preferenceKey: String
    let agent: String
    let commandemPath: String
    var identity: [Data] { [project, preferenceKey, agent, commandemPath].map { Data($0.utf8) } }
    static func == (lhs: Self, rhs: Self) -> Bool { lhs.identity == rhs.identity }

    static func targets(items: [ChatTabStrip.Item], project: String, commandemPath: String?,
                        namespace: (Int) -> String) -> [Self] {
        guard let path = commandemPath, !path.isEmpty else { return [] }
        return items.filter { $0.filePath == nil }.map {
            Self(project: project, preferenceKey: namespace($0.id), agent: $0.agent, commandemPath: path)
        }
    }
}

actor ChatTabNameRegistrar {
    static let shared = ChatTabNameRegistrar()
    private let reader: ChatTabNameReader
    init(reader: ChatTabNameReader = .shared) { self.reader = reader }
    func ensure(_ target: OpenChatTabName) async -> ChatTabNameLookup {
        await reader.ensureName(target)
    }
}

/// Mounted with the project pane, including while another project section is
/// selected. Changes in open ids, moved namespaces, agents or CLI source rerun
/// registration. Go preserves any existing binding, including manual aliases.
struct OpenChatTabNameRegistration: View {
    let targets: [OpenChatTabName]
    var register: ((OpenChatTabName) async -> ChatTabNameLookup)? = nil

    var body: some View {
        Color.clear.frame(width: 0, height: 0)
            .task(id: targets.map(\.identity)) {
                if register == nil {
                    let env = ProcessInfo.processInfo.environment
                    guard NSClassFromString("XCTestCase") == nil,
                          env["XCTestConfigurationFilePath"] == nil,
                          !["COMMANDEM_SNAPSHOT", "POLARIS_SNAPSHOT", "COMMANDEM_LIVE_SNAPSHOT",
                            "POLARIS_LIVE_SNAPSHOT", "COMMANDEM_SOAK", "POLARIS_SOAK"].contains(where: { env[$0] != nil }) else { return }
                }
                for target in targets {
                    guard !Task.isCancelled else { return }
                    if let register { _ = await register(target) }
                    else { _ = await ChatTabNameRegistrar.shared.ensure(target) }
                }
            }
    }
}
