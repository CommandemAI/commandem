import AppKit
import Foundation
import XCTest
@testable import CommandemMenuBar

/// Both bugs use the actual boundedLoad and its existing race. Read-only seams
/// stop at exact transitions; there is no arbitrary settling sleep.
final class TranscriptMediaTimeoutAccountingTests: XCTestCase {
    private final class DecoderGate: @unchecked Sendable {
        private let lock = NSLock()
        private var continuation: CheckedContinuation<Void, Never>?
        private var open = false
        private(set) var safetyReleased = false
        init() {
            DispatchQueue.global(qos: .utility).asyncAfter(deadline: .now() + 3) { [weak self] in
                self?.release(safety: true)
            }
        }
        func wait() async {
            await withCheckedContinuation { continuation in
                lock.lock()
                if open { lock.unlock(); continuation.resume() }
                else { self.continuation = continuation; lock.unlock() }
            }
        }
        func release(safety: Bool = false) {
            lock.lock()
            guard !open else { lock.unlock(); return }
            open = true; safetyReleased = safety
            let waiting = continuation; continuation = nil
            lock.unlock()
            waiting?.resume()
        }
        var didUseSafety: Bool { lock.lock(); defer { lock.unlock() }; return safetyReleased }
    }

    private final class Probe: @unchecked Sendable {
        private let lock = NSLock()
        private let lost = DispatchSemaphore(value: 0)
        let gate: DecoderGate
        let timeoutFinished = XCTestExpectation(description: "timeout task finished its accounting and cancellation")
        private var beforeResume: Int?
        private var afterWorker: Int?
        private var completed: Int?
        private var barrierTimedOut = false
        init(_ gate: DecoderGate) { self.gate = gate }
        func event(_ url: URL, _ event: TranscriptMedia.BoundedLoadEventForTesting) {
            guard url.lastPathComponent == "timeout-race.mp4" else { return }
            switch event {
            case .willResume:
                // Observe before the actual continuation.resume call. Both
                // variants have already chosen the timeout as this race's winner.
                let count = TranscriptMedia.abandonedLoadCountForTesting(.video)
                lock.lock(); beforeResume = count; lock.unlock()
                gate.release()
                // Force the losing worker to account BEFORE the timeout is
                // allowed to resume its caller/return from finish. This is the
                // dangerous interleaving, not a probability under scheduler load.
                if lost.wait(timeout: .now() + 2) != .success {
                    lock.lock(); barrierTimedOut = true; lock.unlock()
                }
            case .workerAccounted:
                let count = TranscriptMedia.abandonedLoadCountForTesting(.video)
                lock.lock(); afterWorker = count; lock.unlock()
                lost.signal()
            case .timeoutFinished:
                let count = TranscriptMedia.abandonedLoadCountForTesting(.video)
                lock.lock(); completed = count; lock.unlock()
                timeoutFinished.fulfill()
            }
        }
        var counts: (before: Int?, worker: Int?, completed: Int?, invalid: Bool) {
            lock.lock(); defer { lock.unlock() }
            return (beforeResume, afterWorker, completed, barrierTimedOut)
        }
    }

    func testTimeoutPublishesAccountingBeforeResumeAndReapsWithoutPhantom() async throws {
        let base = try MediaFixture.project()
        let root = base.appendingPathComponent("proj")
        try FileManager.default.createDirectory(at: root.appendingPathComponent("recordings"), withIntermediateDirectories: true)
        let target = root.appendingPathComponent("recordings/timeout-race.mp4")
        let healthy = root.appendingPathComponent("recordings/healthy.mp4")
        try Data("owned fake video".utf8).write(to: target)
        try Data("owned healthy video".utf8).write(to: healthy)
        TranscriptMedia.resetForTesting()
        let previousLoader = TranscriptMedia.loader
        let previousLimit = TranscriptMedia.loadTimeLimit
        let previousObserver = TranscriptMedia.boundedLoadEventForTesting
        let gate = DecoderGate()
        let probe = Probe(gate)
        defer {
            gate.release()
            TranscriptMedia.loader = previousLoader
            TranscriptMedia.loadTimeLimit = previousLimit
            TranscriptMedia.boundedLoadEventForTesting = previousObserver
            try? FileManager.default.removeItem(at: base)
        }
        TranscriptMedia.boundedLoadEventForTesting = { url, event in probe.event(url, event) }
        var loader = TranscriptMedia.Loader.live
        loader.video = { url in
            if url.lastPathComponent == "timeout-race.mp4" {
                await probe.gate.wait()
                return .failed(.undecodable)
            }
            return .loaded(TranscriptMedia.Loaded(picture: NSImage(size: NSSize(width: 8, height: 8)), duration: 1))
        }
        TranscriptMedia.loader = loader
        TranscriptMedia.loadTimeLimit = 0.1
        guard case .local(let file) = TranscriptMedia.resolve(target.path, root: root.path),
              case .local(let control) = TranscriptMedia.resolve(healthy.path, root: root.path) else {
            return XCTFail("private fake controls did not resolve")
        }
        XCTAssertEqual(TranscriptMedia.maximumAbandonedLoads, 2)
        XCTAssertEqual(TranscriptMedia.abandonedLoadCountForTesting(.video), 0)
        let outcome = await TranscriptMedia.boundedLoad(file)
        if case .failed(let reason) = outcome { XCTAssertEqual(reason, .timedOut) }
        else { XCTFail("timeout did not win over the suspended fake") }
        await fulfillment(of: [probe.timeoutFinished], timeout: 2)
        let counts = probe.counts
        XCTAssertFalse(counts.invalid, "INVALID_INSTRUMENT: losing worker did not reach its accounting barrier")
        XCTAssertFalse(probe.gate.didUseSafety, "INVALID_INSTRUMENT: independent safety deadline fired before manual delivery")
        XCTAssertEqual(counts.before, 1, "TIMEOUT_UNPUBLISHED_BEFORE_RESUME: caller could observe the old count")
        XCTAssertEqual(counts.worker, 0, "the returning loser releases exactly its own published reservation")
        XCTAssertEqual(counts.completed, 0, "PHANTOM_ABANDONED_LOAD: the timeout republished a reservation after its worker returned")
        XCTAssertEqual(TranscriptMedia.abandonedLoadCountForTesting(.video), 0)
        // Healthy opposite, same real boundedLoad path after both tasks finish.
        let normal = await TranscriptMedia.boundedLoad(control)
        if case .loaded = normal {} else { XCTFail("healthy load failed after the race completed") }
        XCTAssertEqual(TranscriptMedia.abandonedLoadCountForTesting(.video), 0)
    }
}
