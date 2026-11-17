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
    private var lastAgent: [Data: String] = [:]
    func ensure(_ target: OpenChatTabName) async -> ChatTabNameLookup {
        await reader.ensureName(target)
    }

    /// True only when a tab seen before now reports a different agent; the
    /// first sighting of a tab only records its agent.
    func agentChanged(_ target: OpenChatTabName) -> Bool {
        let key = Data((target.project + "\u{0}" + target.preferenceKey).utf8)
        defer { lastAgent[key] = target.agent }
        guard let previous = lastAgent[key] else { return false }
        return previous != target.agent
    }

    /// Records the agent of every tab seen for the first time, without
    /// reporting anything, so a switch inside the debounce window is not
    /// mistaken for a first sighting.
    func observe(_ targets: [OpenChatTabName]) {
        for target in targets {
            let key = Data((target.project + "\u{0}" + target.preferenceKey).utf8)
            if lastAgent[key] == nil { lastAgent[key] = target.agent }
        }
    }

    /// Reports an agent switch to Go once per change; never on first sight.
    func switchIfChanged(_ target: OpenChatTabName) async {
        guard agentChanged(target) else { return }
        await reader.switchName(target)
    }
}

/// Mounted with the project pane, including while another project section is
/// selected. Changes in open ids, moved namespaces, agents or CLI source rerun
/// registration. Go preserves any existing binding, including manual aliases.
struct OpenChatTabNameRegistration: View {
    let targets: [OpenChatTabName]
    var register: ((OpenChatTabName) async -> ChatTabNameLookup)? = nil
    // Owned fixtures can observe mount lifetime without touching the global
    // registry, preferences, publisher or a provider process.
    var mountStore: OpenChatTabMounts? = nil
    var describeMount: ((OpenChatTabName) -> OpenChatTabMount)? = nil
    // Explicit owned-fixture interval; production uses ten seconds.
    var heartbeatInterval: Duration? = nil
    @State private var mountLease: OpenChatTabMounts.Lease?

    private var productionAllowed: Bool {
        guard register == nil else { return false }
        let env = ProcessInfo.processInfo.environment
        return NSClassFromString("XCTestCase") == nil
            && env["XCTestConfigurationFilePath"] == nil
            && !["COMMANDEM_SNAPSHOT", "POLARIS_SNAPSHOT", "COMMANDEM_LIVE_SNAPSHOT",
                 "POLARIS_LIVE_SNAPSHOT", "COMMANDEM_SOAK", "POLARIS_SOAK"].contains { env[$0] != nil }
    }

    private var mounts: OpenChatTabMounts? { mountStore ?? (productionAllowed ? .shared : nil) }

    private func refreshMounts() {
        guard let mounts else { return }
        let lease = mountLease ?? OpenChatTabMounts.Lease()
        mountLease = lease
        let frame = targets.map { target in
            if let describeMount { return describeMount(target) }
            let existing = ChatRegistry.shared.existingChat(project: target.project,
                key: target.preferenceKey, agent: target.agent)
            return OpenChatTabMount(project: target.project, preferenceKey: target.preferenceKey,
                agent: target.agent, chatStarted: existing?.everStarted ?? false,
                ephemeral: PrivacyModePrefs.effective(project: target.project,
                    paneKey: target.preferenceKey).usesEphemeralRetention, fileTab: false,
                commandemPath: target.commandemPath)
        }
        mounts.update(lease, tabs: frame)
        if productionAllowed {
            let report = mounts.reportedIdleTabs
            Task { await OpenChatTabPresence.shared.submit(report) }
        }
    }

    private func retireMounts() {
        guard let mounts, let lease = mountLease else { return }
        mounts.remove(lease)
        mountLease = nil
        if productionAllowed {
            let report = mounts.reportedIdleTabs
            Task { await OpenChatTabPresence.shared.submit(report) }
        }
    }

    var body: some View {
        Color.clear.frame(width: 0, height: 0)
            .onAppear { refreshMounts() }
            .onDisappear { retireMounts() }
            .task(id: targets.map(\.identity)) {
                guard !Task.isCancelled else { return }
                refreshMounts()
                guard mounts != nil, productionAllowed || heartbeatInterval != nil else { return }
                let interval = heartbeatInterval ?? .seconds(10)
                guard interval >= .milliseconds(10) else { return }
                // Separate from allocation: a blocked name command must not
                // leave mount/process/privacy reports stale. Cancellation is
                // still scoped to this view and this exact target image.
                while !Task.isCancelled {
                    do { try await Task.sleep(for: interval) } catch { return }
                    guard !Task.isCancelled else { return }
                    refreshMounts()
                }
            }
            .task(id: targets.map(\.identity)) {
                guard !Task.isCancelled else { return }
                guard register != nil || productionAllowed else { return }
                refreshMounts()
                for target in targets {
                    guard !Task.isCancelled else { return }
                    if let register { _ = await register(target) }
                    else { _ = await ChatTabNameRegistrar.shared.ensure(target) }
                }
                // An agent switch changes this task's identity, which cancels it,
                // so a quick series of switches only reports the final agent.
                if register == nil, productionAllowed {
                    await ChatTabNameRegistrar.shared.observe(targets)
                    do { try await Task.sleep(for: .seconds(2)) } catch { return }
                    for target in targets {
                        guard !Task.isCancelled else { return }
                        await ChatTabNameRegistrar.shared.switchIfChanged(target)
                    }
                }
                // Feed the composer's @ list: current names for these open tabs,
                // read off the main thread through the cached directory.
                if register == nil, productionAllowed { await MentionDirectory.shared.refresh(targets: targets) }
            }
    }
}
