import XCTest
@testable import PolarisMenuBar

final class PolarisExecTests: XCTestCase {
    func testCaptureWithNilPath() async {
        let r = await PolarisExec.capture(polarisPath: nil, ["status"])
        XCTAssertFalse(r.ok)
        XCTAssertEqual(r.exitCode, -1)
        XCTAssertTrue(r.output.contains("not resolved"))
    }

    func testCaptureRawEcho() async {
        let r = await PolarisExec.captureRaw(
            binary: "/bin/echo", args: ["hello", "world"], cwd: nil)
        XCTAssertTrue(r.ok)
        XCTAssertEqual(r.exitCode, 0)
        XCTAssertEqual(r.output, "hello world")
    }

    func testCaptureRawExitCode() async {
        let r = await PolarisExec.captureRaw(
            binary: "/bin/sh", args: ["-c", "exit 42"], cwd: nil)
        XCTAssertFalse(r.ok)
        XCTAssertEqual(r.exitCode, 42)
    }

    func testCaptureRawWithCwd() async {
        let r = await PolarisExec.captureRaw(
            binary: "/bin/pwd", args: [], cwd: "/tmp")
        XCTAssertTrue(r.ok)
        XCTAssertTrue(r.output.hasSuffix("/tmp") || r.output.contains("/private/tmp"))
    }

    func testCaptureRawBadBinary() async {
        let r = await PolarisExec.captureRaw(
            binary: "/nonexistent/binary", args: [], cwd: nil)
        XCTAssertFalse(r.ok)
        XCTAssertEqual(r.exitCode, -1)
        XCTAssertTrue(r.output.contains("spawn failed"))
    }

    func testResultOkMatchesExitCode() async {
        let success = await PolarisExec.captureRaw(
            binary: "/usr/bin/true", args: [], cwd: nil)
        XCTAssertTrue(success.ok)
        XCTAssertEqual(success.exitCode, 0)

        let failure = await PolarisExec.captureRaw(
            binary: "/usr/bin/false", args: [], cwd: nil)
        XCTAssertFalse(failure.ok)
        XCTAssertNotEqual(failure.exitCode, 0)
    }
}
