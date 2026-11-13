import XCTest
@testable import CommandemMenuBar

/// Explicitly recorded fixture ownership, checked only AFTER that fixture's ordinary cleanup. Retained
/// application controllers are not leaks and must not be stopped or forgotten to make a test pass.
/// Only creator paths record ownership; a late unrelated registration is never blamed on this test.
/// This covers the three registry-owning fixture families wired to it, not all XCTest or callbacks.
@MainActor
struct ChatRegistryFixtureOwnership {
    private let registry: ChatRegistry
    // Strong references prevent an evicted controller identity being reused during this fixture.
    private let before: [ObjectIdentifier: CommandemChat]
    private let owner: String
    private var owned: [ObjectIdentifier: CommandemChat] = [:]

    init(owner: String, registry: ChatRegistry? = nil) {
        let registry = registry ?? ChatRegistry.shared
        self.registry = registry
        self.owner = owner
        before = Dictionary(uniqueKeysWithValues: registry.allChats().map { (ObjectIdentifier($0.chat), $0.chat) })
    }

    mutating func record(_ chat: CommandemChat) {
        let identity = ObjectIdentifier(chat)
        guard before[identity] == nil else { return }
        owned[identity] = chat
    }

    func failureDescription() -> String? {
        let remaining = registry.allChats().filter { owned[ObjectIdentifier($0.chat)] === $0.chat }
        guard !remaining.isEmpty else { return nil }
        // The method's XCTest name is static fixture metadata; no project, caption, namespace, PID or
        // transcript text is emitted. Report at its owner rather than a later relaunch consumer.
        return "REGISTRY_FIXTURE_LEAK test=\(owner) new_controllers_remaining=\(remaining.count)"
    }

    func assertReleased(file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertNil(failureDescription(), file: file, line: line)
    }
}
