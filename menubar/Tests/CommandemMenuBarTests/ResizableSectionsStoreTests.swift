import XCTest
@testable import CommandemMenuBar

/// UNRUN: source-only workbench; the native host owns execution.
@MainActor
final class ResizableSectionsStoreTests: XCTestCase {
    private final class MemoryIO: @unchecked Sendable {
        let lock = NSLock()
        var value: String?
        var writes = 0
        var readGate: DispatchSemaphore?
        var readStarted: (() -> Void)?
        func read() -> String? {
            lock.lock(); let snapshot = value; let gate = readGate; let started = readStarted
            readGate = nil; readStarted = nil; lock.unlock()
            started?(); gate?.wait()
            return snapshot
        }
        func write(_ value: String?) { lock.lock(); self.value = value; writes += 1; lock.unlock() }
        func snapshot() -> (String?, Int) { lock.lock(); defer { lock.unlock() }; return (value, writes) }
    }

    private let first = ResizableSectionsStore.Scope(component: "roadmap.full", project: "fixture-a")
    private let other = ResizableSectionsStore.Scope(component: "roadmap.full", project: "fixture-b")
    private let global = ResizableSectionsStore.Scope(component: "runner", project: nil)
    private func states(_ fraction: Double) -> [ResizableSectionState] {
        [.init(id: "first", fraction: fraction), .init(id: "second", fraction: 1 - fraction)]
    }

    func testCompletedInteractionCoalescesOneWriteAndNoOpWritesNothing() async {
        let io = MemoryIO()
        let measured = ResizableSectionsStore(read: { io.read() }, write: { io.write($0) })
        measured.commit(scope: first, states: states(0.3))
        measured.commit(scope: first, states: states(0.4))
        await measured.flushForTesting()
        XCTAssertEqual(io.snapshot().1, 1)
        measured.commit(scope: first, states: states(0.4))
        await measured.flushForTesting()
        XCTAssertEqual(io.snapshot().1, 1)
    }

    func testProjectsAndGlobalScopeSurviveReconstruction() async {
        let io = MemoryIO()
        let store = ResizableSectionsStore(read: { io.read() }, write: { io.write($0) })
        store.commit(scope: first, states: states(0.3))
        store.commit(scope: other, states: states(0.7))
        store.commit(scope: global, states: states(0.6))
        await store.flushForTesting()
        let restored = ResizableSectionsStore(read: { io.read() }, write: { io.write($0) })
        let loaded = expectation(description: "all scopes loaded"); loaded.expectedFulfillmentCount = 3
        for (scope, fraction) in [(first, 0.3), (other, 0.7), (global, 0.6)] {
            restored.load(scope: scope) { result in
                XCTAssertEqual(result?.first?.fraction, fraction); loaded.fulfill()
            }
        }
        await fulfillment(of: [loaded], timeout: 2)
        XCTAssertEqual(io.snapshot().1, 1, "reading never writes")
    }

    func testLateLoadCannotOverwriteNewInteraction() async {
        let io = MemoryIO()
        let seed = ResizableSectionsStore(read: { io.read() }, write: { io.write($0) })
        seed.commit(scope: first, states: states(0.2)); await seed.flushForTesting()
        let gate = DispatchSemaphore(value: 0)
        let readStarted = expectation(description: "physical read started")
        io.readGate = gate; io.readStarted = { readStarted.fulfill() }
        let store = ResizableSectionsStore(read: { io.read() }, write: { io.write($0) })
        let loaded = expectation(description: "late load returns newest state")
        store.load(scope: first) { result in XCTAssertEqual(result?.first?.fraction, 0.8); loaded.fulfill() }
        await fulfillment(of: [readStarted], timeout: 2)
        store.commit(scope: first, states: states(0.8))
        gate.signal()
        await fulfillment(of: [loaded], timeout: 2)
        await store.flushForTesting()
    }

    func testExactUTF8ScopeIdentityPersistsCanonicalEquivalentNamesSeparately() async {
        let composed = "\u{00e9}", decomposed = "e\u{0301}"
        XCTAssertEqual(composed, decomposed, "control: Swift canonical equality would merge these")
        let left = ResizableSectionsStore.Scope(component: "roadmap", project: composed)
        let right = ResizableSectionsStore.Scope(component: "roadmap", project: decomposed)
        XCTAssertNotEqual(left, right)
        XCTAssertEqual(Set([left, right]).count, 2)
        XCTAssertNotEqual(ResizableSectionsStore.Scope(component: composed, project: nil),
                          ResizableSectionsStore.Scope(component: decomposed, project: nil))
        XCTAssertNotEqual(global, ResizableSectionsStore.Scope(component: "runner", project: ""))
        let io = MemoryIO()
        let store = ResizableSectionsStore(read: { io.read() }, write: { io.write($0) })
        store.commit(scope: left, states: states(0.2))
        store.commit(scope: right, states: states(0.8))
        await store.flushForTesting()
        let restored = ResizableSectionsStore(read: { io.read() }, write: { io.write($0) })
        let loaded = expectation(description: "exact scopes reconstructed"); loaded.expectedFulfillmentCount = 2
        restored.load(scope: left) { result in XCTAssertEqual(result?.first?.fraction, 0.2); loaded.fulfill() }
        restored.load(scope: right) { result in XCTAssertEqual(result?.first?.fraction, 0.8); loaded.fulfill() }
        await fulfillment(of: [loaded], timeout: 2)
    }

    func testResetInvalidatesPendingLoadAndQueuedWriteAndNotifiesOnce() async {
        let io = MemoryIO(), gate = DispatchSemaphore(value: 0)
        let started = expectation(description: "read started")
        io.readGate = gate; io.readStarted = { started.fulfill() }
        let store = ResizableSectionsStore(read: { io.read() }, write: { io.write($0) })
        let loaded = expectation(description: "invalidated load completes unavailable")
        store.load(scope: first) { result in XCTAssertNil(result); loaded.fulfill() }
        await fulfillment(of: [started], timeout: 2)
        var resets = 0
        let token = store.observeReset { resets += 1 }
        store.commit(scope: first, states: states(0.8))
        store.reset()
        gate.signal()
        await fulfillment(of: [loaded], timeout: 2)
        await store.flushForTesting()
        XCTAssertEqual(resets, 1)
        XCTAssertNil(io.snapshot().0)
        XCTAssertEqual(io.snapshot().1, 1, "queued commit was cancelled; reset removes once")
        store.removeResetObserver(token)
    }

    func testMalformedDocumentAndInvalidCommitDoNotWrite() async {
        let io = MemoryIO(); io.value = "{broken"
        let store = ResizableSectionsStore(read: { io.read() }, write: { io.write($0) })
        let loaded = expectation(description: "corrupt preference unavailable")
        store.load(scope: first) { result in XCTAssertNil(result); loaded.fulfill() }
        await fulfillment(of: [loaded], timeout: 2)
        store.commit(scope: first, states: [.init(id: "first", fraction: .nan)])
        await store.flushForTesting()
        XCTAssertEqual(io.snapshot().1, 0)
    }
}
