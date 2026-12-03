import XCTest
@testable import Commandem

final class StatusQueueStateTests: XCTestCase {
    private func sampleQueue(runID: String) -> QueueResponse {
        QueueResponse(
            runs: [
                WebRun(
                    runID: runID,
                    project: "commandem",
                    task: "build",
                    phase: "executing",
                    kind: "conduct",
                    err: nil,
                    outTokens: nil,
                    startedAt: "2026-12-03T16:00:00Z",
                    live: "running"
                ),
            ],
            receipts: nil
        )
    }

    func testQueueFailurePreservesPreviousRunsAndSetsPlainError() {
        var state = StatusQueueState()
        state.apply(.success(sampleQueue(runID: "run-1")))
        XCTAssertEqual(state.queue?.runs?.map(\.id), ["run-1"])
        XCTAssertNil(state.error)

        state.apply(.failure(URLError(.timedOut)))
        XCTAssertEqual(state.queue?.runs?.map(\.id), ["run-1"], "A failed queue refresh must not wipe previously loaded runs.")
        XCTAssertEqual(state.error, MobileReadFailure.words["timeout"])
    }

    func testQueueRecoveryClearsErrorAndUpdatesRuns() {
        var state = StatusQueueState()
        state.apply(.failure(APIError.status(503)))
        XCTAssertNil(state.queue)
        XCTAssertEqual(state.error, MobileReadFailure.words["server"])

        state.apply(.success(sampleQueue(runID: "run-2")))
        XCTAssertEqual(state.queue?.runs?.map(\.id), ["run-2"])
        XCTAssertNil(state.error)
    }
}
