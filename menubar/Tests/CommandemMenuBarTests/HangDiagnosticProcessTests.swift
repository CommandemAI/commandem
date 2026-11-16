import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

final class HangDiagnosticProcessTests: XCTestCase {
    func testRealOwnedChildOutputIsBoundedAndNaturalExitIsAcknowledged() async throws {
        let done = expectation(description: "owned diagnostic exit")
        var result: (HangDiagnosticProcess.Exit, Data)?
        try HangDiagnosticProcess.launch(executable: URL(fileURLWithPath: "/bin/sh"),
            arguments: ["-c", "printf owned-output"], timeout: 2, outputLimit: 128) { exit, data in
                result = (exit, data); done.fulfill()
            }
        await fulfillment(of: [done], timeout: 4)
        let receipt = try XCTUnwrap(result)
        XCTAssertEqual(receipt.0, .init(status: 0, wasSignaled: false, timedOut: false))
        XCTAssertEqual(String(data: receipt.1, encoding: .utf8), "owned-output")
    }
    func testDeadlineTerminatesAndAcknowledgesOnlyItsOwnedDirectChild() async throws {
        let done = expectation(description: "owned diagnostic deadline")
        var result: HangDiagnosticProcess.Exit?
        var child: Process?
        // One direct child is the treatment control; no shell descendants,
        // polling loop or real sample/top/provider command is involved.
        try HangDiagnosticProcess.launch(executable: URL(fileURLWithPath: "/bin/sleep"),
            arguments: ["30"], timeout: 0.02, processStarted: { child = $0 }) { exit, _ in
                result = exit; done.fulfill()
            }
        let owned = try XCTUnwrap(child)
        addTeardownBlock { if owned.isRunning { kill(owned.processIdentifier, SIGKILL) } }
        await fulfillment(of: [done], timeout: 4)
        XCTAssertTrue(try XCTUnwrap(result).timedOut)
        XCTAssertTrue(try XCTUnwrap(result).wasSignaled)
        XCTAssertFalse(owned.isRunning)
    }

    func testRealChildCannotReturnMoreThanTheOutputLimit() async throws {
        let done = expectation(description: "owned output cap")
        var count: Int?
        let payload = String(repeating: "x", count: 512)
        try HangDiagnosticProcess.launch(executable: URL(fileURLWithPath: "/bin/sh"),
            arguments: ["-c", "printf '%s' '" + payload + "'"], timeout: 2, outputLimit: 64) { exit, data in
                XCTAssertEqual(exit.status, 0)
                count = data.count; done.fulfill()
            }
        await fulfillment(of: [done], timeout: 4)
        XCTAssertEqual(count, 64)
    }
}
