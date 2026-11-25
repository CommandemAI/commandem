import XCTest
@testable import CommandemMenuBar

/// Owner report 2026-11-25: a live chat stopped showing output for hours until
/// relaunch. The render watchdog said the Swift pool ("task") was timed out for
/// the whole run. Mechanism: each live chat parked one cooperative-pool thread
/// in a blocking read(2); with the pool full, a reader whose read returned could
/// not resume after its `await`, stopped draining, and the proxy's stdout filled.
final class ChatReaderPoolStarvationTests: XCTestCase {
    private var writeEnds: [Int32] = []

    /// Park 2x cores Swift tasks in a blocking read, as 2x cores live chats did.
    private func parkThePool() {
        for _ in 0..<(2 * ProcessInfo.processInfo.activeProcessorCount) {
            var fds: [Int32] = [0, 0]
            XCTAssertEqual(pipe(&fds), 0)
            let readEnd = fds[0]
            writeEnds.append(fds[1])
            Task.detached {
                var byte: UInt8 = 0
                _ = read(readEnd, &byte, 1)
                close(readEnd)
            }
        }
        RunLoop.current.run(until: Date().addingTimeInterval(0.5))
    }

    override func tearDown() {
        for fd in writeEnds { close(fd) }
        writeEnds = []
    }

    private final class Got: @unchecked Sendable {
        let lock = NSLock(); var lines: [String] = []
    }

    private func writeLine(_ text: String, to fd: Int32) {
        let bytes = Array((text + "\n").utf8)
        _ = bytes.withUnsafeBytes { write(fd, $0.baseAddress, $0.count) }
    }

    /// The fix: the real reader delivers while the pool is fully parked.
    func testDedicatedReaderDeliversWhileEveryPoolThreadIsParked() {
        parkThePool()
        var fds: [Int32] = [0, 0]
        XCTAssertEqual(pipe(&fds), 0)
        let got = Got()
        let delivered = expectation(description: "line reached the main actor")
        let reader = PipeReaderThread(
            fd: fds[0], kind: "chat", name: "test.reader",
            lines: { batch in
                { @MainActor in
                    got.lock.withLock { got.lines += batch.map { String(decoding: $0, as: UTF8.self) } }
                    delivered.fulfill()
                }
            },
            ended: { { @MainActor in } })
        XCTAssertGreaterThanOrEqual(PipeReaderCensus.count("chat"), 1)
        writeLine("{\"type\":\"result\"}", to: fds[1])
        wait(for: [delivered], timeout: 5)
        XCTAssertEqual(got.lock.withLock { got.lines }, ["{\"type\":\"result\"}"])
        reader.cancel()
        close(fds[1])
    }

    /// Keeps the instrument honest: the OLD reader shape (Task.detached with an
    /// `await MainActor.run` hop) must NOT deliver under the same parking, or
    /// the test above proves nothing.
    func testControlLegacyTaskReaderIsStarvedByTheSameParking() {
        parkThePool()
        var fds: [Int32] = [0, 0]
        XCTAssertEqual(pipe(&fds), 0)
        let readFD = fds[0]
        let delivered = expectation(description: "legacy line delivered")
        delivered.isInverted = true
        let task = Task.detached {
            var bytes = [UInt8](repeating: 0, count: 4096)
            let n = bytes.withUnsafeMutableBytes { read(readFD, $0.baseAddress, $0.count) }
            if n > 0 { await MainActor.run { delivered.fulfill() } }
        }
        RunLoop.current.run(until: Date().addingTimeInterval(0.3))
        writeLine("x", to: fds[1])
        wait(for: [delivered], timeout: 3)
        task.cancel()
        close(fds[1])
    }

    func testPoolStarvedLineNamesTheReaderCounts() {
        let line = PipeReaderCensus.poolStarvedLine()
        XCTAssertTrue(line.hasPrefix("POOL-STARVED task=timed-out chat_readers="), line)
        XCTAssertTrue(line.contains("stream_readers="), line)
    }
}
