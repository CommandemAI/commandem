import AppKit
import XCTest
@testable import CommandemMenuBar

/// Review of the media branch (2026-11-17): background path checks were
/// unbounded and a header read could hang a worker. Both are bounded now.
@MainActor
final class TranscriptMediaBoundedChecksTests: XCTestCase {
    private var fixture: URL!
    private var root: URL!

    override func setUpWithError() throws {
        TranscriptMedia.resetForTesting()
        fixture = try MediaFixture.project()
        root = fixture.appendingPathComponent("proj")
    }

    override func tearDownWithError() throws {
        TranscriptMedia.fileSystemProbe = nil
        try? FileManager.default.removeItem(at: fixture)
        TranscriptMedia.resetForTesting()
    }

    private final class Gauge: @unchecked Sendable {
        private let lock = NSLock()
        private var running = 0
        private(set) var peak = 0
        private(set) var started = 0
        func enter() { lock.lock(); running += 1; started += 1; peak = max(peak, running); lock.unlock() }
        func leave() { lock.lock(); running -= 1; lock.unlock() }
        var startedCount: Int { lock.lock(); defer { lock.unlock() }; return started }
    }

    func testConcurrentBackgroundChecksAreBounded() {
        let gauge = Gauge()
        TranscriptMedia.fileSystemProbe = { _ in
            gauge.enter()
            Thread.sleep(forTimeInterval: 0.15) // a slow volume
            gauge.leave()
        }
        for i in 0..<24 { _ = TranscriptMedia.resolveForBuild("docs/missing-\(i).png", root: root.path) }
        let deadline = Date().addingTimeInterval(20)
        while TranscriptMedia.pendingResolutionCount > 0, Date() < deadline {
            RunLoop.current.run(until: Date().addingTimeInterval(0.02))
        }
        XCTAssertEqual(gauge.startedCount, 24, "control: every path was checked")
        XCTAssertLessThanOrEqual(gauge.peak, TranscriptMedia.maximumConcurrentResolutions,
                                 "peak concurrency \(gauge.peak) exceeded the bound")
    }

    func testAHungHeaderReadDoesNotHoldTheCheck() throws {
        let png = root.appendingPathComponent("docs/slow.png")
        try MediaFixture.png(png)
        let saved = TranscriptMedia.headerReadTimeLimit
        TranscriptMedia.headerReadTimeLimit = 0.3
        let savedLoader = TranscriptMedia.loader
        var slow = savedLoader
        slow.imagePixels = { _ in Thread.sleep(forTimeInterval: 3); return NSSize(width: 10, height: 10) }
        TranscriptMedia.loader = slow
        defer { TranscriptMedia.headerReadTimeLimit = saved; TranscriptMedia.loader = savedLoader }
        let began = Date()
        let file = TranscriptMedia.confined(png.path, root: root.path)
        XCTAssertNotNil(file, "the file is still a picture")
        XCTAssertNil(file?.pixels, "a header that did not answer in time reserves the default box")
        XCTAssertLessThan(Date().timeIntervalSince(began), 1.5, "the check waited out the hung read")
    }
}
