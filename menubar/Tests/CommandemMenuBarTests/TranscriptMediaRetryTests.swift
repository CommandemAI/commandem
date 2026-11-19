import AppKit
import XCTest
@testable import CommandemMenuBar

/// Owner report on 29.1: small tool-read pictures showed "Preview timed out"
/// instead of the picture. A file that was never tried, or that answered
/// slowly once, must be tried again while its box says Loading.
final class TranscriptMediaRetryTests: XCTestCase {
    private var base: URL!
    private var root: URL { base.appendingPathComponent("proj") }
    private var priorLoader: TranscriptMedia.Loader!
    private var priorLimit: TimeInterval = 0

    private final class Hold: @unchecked Sendable {
        private let lock = NSLock()
        private var open = false
        var released: Bool { lock.lock(); defer { lock.unlock() }; return open }
        func release() { lock.lock(); open = true; lock.unlock() }
    }
    private final class Calls: @unchecked Sendable {
        private let lock = NSLock()
        private var counts: [String: Int] = [:]
        func next(_ name: String) -> Int { lock.lock(); defer { lock.unlock() }; counts[name, default: 0] += 1; return counts[name]! }
    }

    override func setUpWithError() throws {
        base = try MediaFixture.project()
        TranscriptMedia.resetForTesting()
        priorLoader = TranscriptMedia.loader
        priorLimit = TranscriptMedia.loadTimeLimit
        try MediaFixtureProcessHandshake.requireIfRequested()
    }

    override func tearDown() {
        TranscriptMedia.loader = priorLoader
        TranscriptMedia.loadTimeLimit = priorLimit
        TranscriptMedia.holdsLoadsForTesting = false
        TranscriptMedia.resetForTesting()
        try? FileManager.default.removeItem(at: base)
    }

    private func finished(_ file: URL) -> XCTestExpectation {
        let path = MediaFixture.real(file)
        return expectation(forNotification: TranscriptMedia.didFinishLoad, object: nil) { note in
            (note.object as? NSString).map { $0 as String } == path
        }
    }

    private func key(_ src: String) throws -> TranscriptImage.Key {
        guard case .local(let file) = TranscriptMedia.resolve(src, root: root.path) else {
            XCTFail("\(src) did not resolve"); throw CocoaError(.fileNoSuchFile)
        }
        return file.key
    }

    private func picture() -> TranscriptMedia.Outcome {
        .loaded(TranscriptMedia.Loaded(picture: NSImage(size: NSSize(width: 40, height: 30))))
    }

    /// Two files stall past the limit (a slow volume), so two loads are
    /// abandoned and the guard refuses the next file without trying it. That
    /// file is small and fine: it must load once the stall clears.
    func testAFileTheGuardRefusedWithoutTryingIsRetriedAndLoads() throws {
        let a = try MediaFixture.png(root.appendingPathComponent("docs/a.png"))
        let b = try MediaFixture.png(root.appendingPathComponent("docs/b.png"))
        let c = try MediaFixture.png(root.appendingPathComponent("docs/c.png"))
        let hold = Hold()
        defer { hold.release() }
        var loader = TranscriptMedia.Loader.live
        loader.image = { [self] url in
            if ["a.png", "b.png"].contains(url.lastPathComponent) {
                while !hold.released { try? await Task.sleep(nanoseconds: 20_000_000) }
            }
            return picture()
        }
        TranscriptMedia.loader = loader
        TranscriptMedia.loadTimeLimit = 0.2
        TranscriptMedia.retryBackoff = [0.5, 0.5, 1.0, 2.0]
        DispatchQueue.main.asyncAfter(deadline: .now() + 1.5) { hold.release() }

        let done = finished(c)
        let doc = MediaFixture.document("![a](docs/a.png)\n\n![b](docs/b.png)\n\n![c](docs/c.png)\n",
                                        style: MediaFixture.style(root: root))
        XCTAssertEqual(MediaFixture.media(doc).count, 3)
        wait(for: [done], timeout: 15)
        XCTAssertNil(TranscriptMedia.knownFacts(try key("docs/c.png"))?.failure, "a small file must not end as timed out")
        XCTAssertNotNil(TranscriptImage.cached(try key("docs/c.png")), "and its picture is installed")
        _ = (a, b)
    }

    /// One slow answer is not a failure.
    func testASlowFirstAnswerIsRetriedNotSettledAsTimedOut() throws {
        let d = try MediaFixture.png(root.appendingPathComponent("docs/d.png"))
        let calls = Calls()
        var loader = TranscriptMedia.Loader.live
        loader.image = { [self] url in
            if calls.next(url.lastPathComponent) == 1 {
                try? await Task.sleep(nanoseconds: 700_000_000) // ignores cancellation, past the limit
            }
            return picture()
        }
        TranscriptMedia.loader = loader
        TranscriptMedia.loadTimeLimit = 0.2
        TranscriptMedia.retryBackoff = [0.3, 0.5]
        let done = finished(d)
        _ = MediaFixture.document("![d](docs/d.png)\n", style: MediaFixture.style(root: root))
        wait(for: [done], timeout: 10)
        XCTAssertNil(TranscriptMedia.knownFacts(try key("docs/d.png"))?.failure)
        XCTAssertNotNil(TranscriptImage.cached(try key("docs/d.png")))
    }

    /// A file that never answers still ends, with its reason, after the last try.
    func testAFileThatNeverAnswersSettlesAfterTheLastTryWithItsReason() throws {
        let e = try MediaFixture.png(root.appendingPathComponent("docs/e.png"))
        let hold = Hold()
        defer { hold.release() }
        var loader = TranscriptMedia.Loader.live
        loader.image = { _ in
            while !hold.released { try? await Task.sleep(nanoseconds: 20_000_000) }
            return .failed(.undecodable)
        }
        TranscriptMedia.loader = loader
        TranscriptMedia.loadTimeLimit = 0.15
        TranscriptMedia.retryBackoff = [0.2]
        let done = finished(e)
        _ = MediaFixture.document("![e](docs/e.png)\n", style: MediaFixture.style(root: root))
        wait(for: [done], timeout: 10)
        XCTAssertEqual(TranscriptMedia.knownFacts(try key("docs/e.png"))?.failure, .timedOut)
        XCTAssertTrue(TranscriptMedia.Failure.timedOut.label.contains("did not answer"), TranscriptMedia.Failure.timedOut.label)
        _ = e
    }

    func testTheBoxSaysLoadingWhileItWaitsAndTheReasonWhenItFails() throws {
        _ = try MediaFixture.png(root.appendingPathComponent("docs/f.png"))
        TranscriptMedia.holdsLoadsForTesting = true
        let doc = MediaFixture.document("![f](docs/f.png)\n", style: MediaFixture.style(root: root))
        let waiting = try XCTUnwrap(MediaFixture.media(doc).first)
        XCTAssertEqual(waiting.statusText, "Loading")
        waiting.install(nil, facts: TranscriptMedia.Facts(failure: .tooLarge))
        XCTAssertEqual(waiting.statusText, TranscriptMedia.Failure.tooLarge.label)
        TranscriptMedia.holdsLoadsForTesting = false
    }
}
