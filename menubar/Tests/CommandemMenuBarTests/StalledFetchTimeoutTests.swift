import XCTest
@testable import CommandemMenuBar

final class StalledFetchTimeoutTests: XCTestCase {
    func testCaptureTimeoutEndsSlowProcess() async {
        let start = Date()
        let result = await CommandemExec.captureRaw(binary: "/bin/sleep", args: ["30"], cwd: nil, timeout: 0.1)
        XCTAssertFalse(result.ok)
        XCTAssertLessThan(Date().timeIntervalSince(start), 5)
    }

    func testFastCaptureWithTimeoutKeepsOutput() async {
        let result = await CommandemExec.captureRaw(binary: "/bin/echo", args: ["ready"], cwd: nil, timeout: 10)
        XCTAssertTrue(result.ok)
        XCTAssertEqual(result.output, "ready")
    }
}
