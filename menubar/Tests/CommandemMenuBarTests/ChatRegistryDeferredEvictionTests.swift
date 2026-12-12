import XCTest
@testable import CommandemMenuBar

// 2026-12-11 eviction storm: chat(project:key:agent:) ran the count-cap
// eviction inside the lookup. On a project switch the cap evicted the
// on-screen secondary chat, the pane recreated it, and the next lookup
// evicted it again, bumping ChatIdentityMemo's generation thousands of times.
// Eviction now runs once, deferred, and spares every key looked up since the
// previous pass.
@MainActor
final class ChatRegistryDeferredEvictionTests: XCTestCase {
    private var supportDir: String!
    private var previousSupport: String?

    override func setUp() {
        super.setUp()
        supportDir = NSTemporaryDirectory() + "cm-deferred-evict-\(UUID().uuidString)"
        try? FileManager.default.createDirectory(atPath: supportDir, withIntermediateDirectories: true)
        previousSupport = ProcessInfo.processInfo.environment["COMMANDEM_SUPPORT_DIR"]
        setenv("COMMANDEM_SUPPORT_DIR", supportDir, 1)
    }

    override func tearDown() {
        if let previousSupport { setenv("COMMANDEM_SUPPORT_DIR", previousSupport, 1) }
        else { unsetenv("COMMANDEM_SUPPORT_DIR") }
        try? FileManager.default.removeItem(atPath: supportDir)
        super.tearDown()
    }

    /// Runs after any main-queue block already scheduled (the deferred pass).
    private func drainMainQueue() async {
        await withCheckedContinuation { (k: CheckedContinuation<Void, Never>) in
            DispatchQueue.main.async { k.resume() }
        }
        // Then past the delayed follow-up pass.
        try? await Task.sleep(nanoseconds: 600_000_000)
    }

    func testAlternatingPaneLookupsKeepIdentityOverTheCap() async throws {
        try await ChatRegistry.withIsolatedRegistryForTesting { r in
            let a = "Commandem|secondary|agent:claude"
            let b = "Beacon Jobs|secondary|agent:codex"
            let primary = r.chat(project: "Commandem", key: a, agent: "claude")
            let secondary = r.chat(project: "Beacon Jobs", key: b, agent: "codex")
            let idA = ObjectIdentifier(primary)
            let idB = ObjectIdentifier(secondary)
            await drainMainQueue()

            // Other projects fill the registry past the cap while the two
            // panes' chats are the oldest idle entries.
            for i in 0..<(ChatRegistry.maxRetainedChats + 12) {
                _ = r.chat(for: "fill-\(i)")
            }
            for round in 0..<10 {
                let x = r.chat(project: "Commandem", key: a, agent: "claude")
                let y = r.chat(project: "Beacon Jobs", key: b, agent: "codex")
                XCTAssertEqual(ObjectIdentifier(x), idA, "pane A chat replaced in round \(round)")
                XCTAssertEqual(ObjectIdentifier(y), idB, "pane B chat replaced in round \(round)")
            }
            // The panes keep rendering (and so re-looking-up) while the
            // deferred passes run: the first spares everything touched, the
            // delayed follow-up spares only the two pane keys, so the fillers
            // fall to the bound and the leak the cap fixes stays fixed.
            for _ in 0..<6 {
                _ = r.chat(project: "Commandem", key: a, agent: "claude")
                _ = r.chat(project: "Beacon Jobs", key: b, agent: "codex")
                try? await Task.sleep(nanoseconds: 150_000_000)
            }
            XCTAssertLessThanOrEqual(r.liveChatCountForTesting, ChatRegistry.maxRetainedChats,
                                     "deferred pass did not restore the count bound")
            XCTAssertEqual(ObjectIdentifier(r.chat(project: "Commandem", key: a, agent: "claude")), idA)
            XCTAssertEqual(ObjectIdentifier(r.chat(project: "Beacon Jobs", key: b, agent: "codex")), idB)
        }
    }
}
