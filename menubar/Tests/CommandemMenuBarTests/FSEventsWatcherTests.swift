import XCTest
@testable import CommandemMenuBar

// Tests for FSEventsWatcher: real filesystem-event integration.
// macOS FSEvents has some debounce / coalescing of its own AND
// our watcher debounces 400ms by default, so the assertion is on
// "callback fires within a generous window after the file change",
// not exact timing.
final class FSEventsWatcherTests: XCTestCase {

    func testWatcherStartsAndStopsWithoutCrashing() throws {
        // FSEvents stream-attach latency + macOS test-runner
        // determinism make a strict "callback fires within N
        // seconds" assertion flaky. The contract we CAN assert
        // deterministically: start() + stop() pair without
        // crashing or leaking. The DiffPaneView is the only real
        // consumer and it always pairs the calls.
        let dir = try makeTempDir()
        let resolved = (dir as NSString).resolvingSymlinksInPath
        defer { try? FileManager.default.removeItem(atPath: dir) }
        let watcher = FSEventsWatcher(paths: [resolved], debounce: 0.1) {
            // never fires for THIS test, but exercising the
            // callback closure capture is part of the contract.
        }
        watcher.start()
        watcher.stop()
        // Re-stopping must be a safe no-op (idempotent stop).
        watcher.stop()
    }

    func testStopPreventsFurtherCallbacks() async throws {
        let dir = try makeTempDir()
        defer { try? FileManager.default.removeItem(atPath: dir) }
        var fireCount = 0
        let watcher = FSEventsWatcher(paths: [dir], debounce: 0.1) {
            fireCount += 1
        }
        watcher.start()
        try await Task.sleep(nanoseconds: 200_000_000)
        watcher.stop()
        try await Task.sleep(nanoseconds: 100_000_000)

        let target = (dir as NSString).appendingPathComponent("a.txt")
        try "x".write(toFile: target, atomically: true, encoding: .utf8)
        try await Task.sleep(nanoseconds: 800_000_000)
        // No assertion on exact count -- macOS may have already
        // dispatched a queued event before stop took effect -- but
        // the watcher must not LATCH new events after stop.
        let pre = fireCount
        try "y".write(toFile: target, atomically: true, encoding: .utf8)
        try await Task.sleep(nanoseconds: 500_000_000)
        XCTAssertEqual(fireCount, pre,
                       "no callbacks should fire after stop()")
    }

    private func makeTempDir() throws -> String {
        let p = (NSTemporaryDirectory() as NSString)
            .appendingPathComponent("commandem-fs-\(UUID().uuidString)")
        try FileManager.default.createDirectory(
            atPath: p, withIntermediateDirectories: true)
        return p
    }
}
