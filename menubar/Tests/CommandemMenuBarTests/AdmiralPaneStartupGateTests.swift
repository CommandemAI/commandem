import XCTest
@testable import CommandemMenuBar

@MainActor
final class AdmiralPaneStartupGateTests: XCTestCase {
    func testPaneWaitsForExplicitAdmiralDisposition() async {
        let gate = AdmiralPaneStartupGate()
        let arrived = expectation(description: "pane arrived")
        let started = expectation(description: "pane released")
        var starts: [String] = []
        let pane = Task {
            arrived.fulfill()
            await gate.wait()
            guard !Task.isCancelled else { return }
            starts.append("pane")
            started.fulfill()
        }
        defer { pane.cancel(); gate.open() }

        await fulfillment(of: [arrived], timeout: 2)
        XCTAssertTrue(starts.isEmpty)
        starts.append("admiral")
        gate.open()
        gate.open()
        await fulfillment(of: [started], timeout: 2)
        XCTAssertEqual(starts, ["admiral", "pane"])
    }

    func testCancelledPaneReturnsWithoutOpeningTheGate() async {
        let gate = AdmiralPaneStartupGate()
        let arrived = expectation(description: "pane arrived")
        let returned = expectation(description: "cancelled pane returned")
        let pane = Task {
            arrived.fulfill()
            await gate.wait()
            XCTAssertTrue(Task.isCancelled)
            returned.fulfill()
        }
        defer { pane.cancel(); gate.open() }

        await fulfillment(of: [arrived], timeout: 2)
        pane.cancel()
        await fulfillment(of: [returned], timeout: 2)
        XCTAssertFalse(gate.isOpen)
    }

    func testUnavailableBootstrapReleasesPanesAtDeadline() async {
        let timedOut = expectation(description: "timeout is surfaced once")
        let gate = AdmiralPaneStartupGate(timeout: .milliseconds(10), onTimeout: { timedOut.fulfill() })
        let returned = expectation(description: "pane released by fallback")
        let pane = Task {
            await gate.wait()
            returned.fulfill()
        }
        defer { pane.cancel(); gate.open() }

        await fulfillment(of: [timedOut, returned], timeout: 2)
        XCTAssertTrue(gate.isOpen)
    }
}
