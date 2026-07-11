import XCTest
@testable import CommandemMenuBar

final class CommandemExecTests: XCTestCase {
    func testCaptureWithNilPath() async {
        let r = await CommandemExec.capture(commandemPath: nil, ["status"])
        XCTAssertFalse(r.ok)
        XCTAssertEqual(r.exitCode, -1)
        XCTAssertTrue(r.output.contains("not resolved"))
    }

    func testCaptureRawEcho() async {
        let r = await CommandemExec.captureRaw(
            binary: "/bin/echo", args: ["hello", "world"], cwd: nil)
        XCTAssertTrue(r.ok)
        XCTAssertEqual(r.exitCode, 0)
        XCTAssertEqual(r.output, "hello world")
    }

    func testCaptureRawExitCode() async {
        let r = await CommandemExec.captureRaw(
            binary: "/bin/sh", args: ["-c", "exit 42"], cwd: nil)
        XCTAssertFalse(r.ok)
        XCTAssertEqual(r.exitCode, 42)
    }

    func testCaptureRawWithCwd() async {
        let r = await CommandemExec.captureRaw(
            binary: "/bin/pwd", args: [], cwd: "/tmp")
        XCTAssertTrue(r.ok)
        XCTAssertTrue(r.output.hasSuffix("/tmp") || r.output.contains("/private/tmp"))
    }

    func testCaptureRawBadBinary() async {
        let r = await CommandemExec.captureRaw(
            binary: "/nonexistent/binary", args: [], cwd: nil)
        XCTAssertFalse(r.ok)
        XCTAssertEqual(r.exitCode, -1)
        XCTAssertTrue(r.output.contains("spawn failed"))
    }

    // stdout and stderr arrive on separate pipes: .output is stdout ONLY
    // (so JSON consumers can't be corrupted by a stderr warning), .stderr
    // carries the diagnostic, .combined concatenates for display.
    func testCaptureRawSeparatesStdoutFromStderr() async {
        let r = await CommandemExec.captureRaw(
            binary: "/bin/sh",
            args: ["-c", "echo real-payload; echo warning-noise 1>&2"],
            cwd: nil)
        XCTAssertTrue(r.ok)
        XCTAssertEqual(r.output, "real-payload")
        XCTAssertEqual(r.stderr, "warning-noise")
        XCTAssertEqual(r.combined, "real-payload\nwarning-noise")
    }

    // The regression this guards: a `--json` payload on stdout must decode
    // even when the child prints a warning to stderr (the old single merged
    // pipe silently no-op'd every such poll tick).
    func testJSONOnStdoutSurvivesStderrNoise() async {
        let r = await CommandemExec.captureRaw(
            binary: "/bin/sh",
            args: ["-c", #"echo 'commandem: reconcile warning' 1>&2; echo '{"ok":true}'"#],
            cwd: nil)
        XCTAssertTrue(r.ok)
        struct Payload: Decodable { let ok: Bool }
        let decoded = r.output.data(using: .utf8)
            .flatMap { try? JSONDecoder().decode(Payload.self, from: $0) }
        XCTAssertEqual(decoded?.ok, true)
        XCTAssertTrue(r.stderr.contains("reconcile warning"))
    }

    func testCombinedFallsBackWhenOneSideEmpty() async {
        let outOnly = await CommandemExec.captureRaw(
            binary: "/bin/echo", args: ["just-stdout"], cwd: nil)
        XCTAssertEqual(outOnly.combined, "just-stdout")
        let errOnly = await CommandemExec.captureRaw(
            binary: "/bin/sh", args: ["-c", "echo just-stderr 1>&2; exit 3"], cwd: nil)
        XCTAssertFalse(errOnly.ok)
        XCTAssertEqual(errOnly.output, "")
        XCTAssertEqual(errOnly.combined, "just-stderr")
    }

    // A child that writes far more than a pipe buffer (64 KiB) to BOTH
    // streams must not deadlock now that the two are read separately.
    func testLargeOutputOnBothPipesDoesNotDeadlock() async {
        let r = await CommandemExec.captureRaw(
            binary: "/bin/sh",
            args: ["-c", "yes A | head -c 200000; yes B | head -c 200000 1>&2"],
            cwd: nil)
        XCTAssertTrue(r.ok)
        XCTAssertGreaterThan(r.output.count, 100_000)
        XCTAssertGreaterThan(r.stderr.count, 100_000)
        XCTAssertTrue(r.output.hasPrefix("A"))
        XCTAssertTrue(r.stderr.hasPrefix("B"))
    }

    func testResultOkMatchesExitCode() async {
        let success = await CommandemExec.captureRaw(
            binary: "/usr/bin/true", args: [], cwd: nil)
        XCTAssertTrue(success.ok)
        XCTAssertEqual(success.exitCode, 0)

        let failure = await CommandemExec.captureRaw(
            binary: "/usr/bin/false", args: [], cwd: nil)
        XCTAssertFalse(failure.ok)
        XCTAssertNotEqual(failure.exitCode, 0)
    }
}
