import AppKit
import XCTest
@testable import CommandemMenuBar

/// Owner report 2026-11-24: every image an agent read showed "Preview timed
/// out: the file did not answer". The files were present and small.
///
/// Mechanism (measured; see the commit that added this file): each file step
/// of a load ran on `DispatchQueue.global(qos: .utility)`. With as many Swift
/// tasks parked in a blocking read as the Mac has cores (the app holds one per
/// live chat), that queue runs nothing, so only the time limit ever fired.
final class TranscriptMediaStarvedQueueTests: XCTestCase {
    private var base: URL!
    private var priorLimit: TimeInterval = 0

    override func setUpWithError() throws {
        base = try MediaFixture.project()
        TranscriptMedia.resetForTesting()
        priorLimit = TranscriptMedia.loadTimeLimit
        try MediaFixtureProcessHandshake.requireIfRequested()
    }

    override func tearDown() {
        TranscriptMedia.loadTimeLimit = priorLimit
        TranscriptMedia.resetForTesting()
        try? FileManager.default.removeItem(at: base)
    }

    /// The convicted condition, reproduced: one Swift task per core parked in a
    /// blocking read(2), as the app's chat readers are. A present, small file
    /// must still load. Before the fix this returned `.failed(.timedOut)`.
    func testAPresentFileLoadsWhileEveryCoreHasATaskParkedInABlockingRead() throws {
        let url = try MediaFixture.png(base.appendingPathComponent("outside/e730dc1b1a8ef012fbfa26f2.png"))
        let bytes = try XCTUnwrap(url.resourceValues(forKeys: [.fileSizeKey]).fileSize)
        var writeEnds: [Int32] = []
        defer { for fd in writeEnds { close(fd) } } // read returns 0; the tasks end
        for _ in 0..<ProcessInfo.processInfo.activeProcessorCount {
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
        RunLoop.current.run(until: Date().addingTimeInterval(0.5)) // let them park

        TranscriptMedia.loadTimeLimit = 3
        let file = TranscriptMedia.LocalFile(url: url, size: bytes, mtime: 0, kind: .image)
        let done = expectation(description: "the load answered")
        final class Result: @unchecked Sendable { var outcome: TranscriptMedia.Outcome? }
        let result = Result()
        let began = Date()
        Task.detached(priority: .utility) {
            result.outcome = await TranscriptMedia.boundedLoad(file)
            done.fulfill()
        }
        wait(for: [done], timeout: 20)
        let took = Date().timeIntervalSince(began)
        guard case .loaded = result.outcome else {
            return XCTFail("a present \(bytes) byte file did not load with the pool parked: \(String(describing: result.outcome)) after \(took)s")
        }
        XCTAssertLessThan(took, 2, "and it loaded promptly, not at the edge of the limit")
    }
}
