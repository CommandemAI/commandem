import Darwin
import Foundation
import XCTest

final class SnapshotChildLifetimeTests: XCTestCase {
    private func repository() throws -> URL {
        var current = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
        while current.path != "/" {
            if FileManager.default.fileExists(atPath: current.appendingPathComponent("Makefile").path) { return current }
            current.deleteLastPathComponent()
        }
        throw SnapshotChildLifetime.Failure.invalidConfiguration
    }

    private func renderer(_ script: String, timeout: TimeInterval) throws -> SnapshotChildLifetime.Result {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("snapshot-child-native-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: root) }
        let executable = root.appendingPathComponent("synthetic-renderer")
        try Data(("#!/bin/sh\n" + script + "\n").utf8).write(to: executable, options: [.withoutOverwriting])
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
        let result = try SnapshotChildLifetime.run(executable: executable,
            environment: ["PATH": "/usr/bin:/bin", "HOME": root.path,
                          "SNAPSHOT_CONTROL_READY": root.appendingPathComponent("ignore-term-installed").path], repository: repository(),
            receiptURL: root.appendingPathComponent("receipt.json"), timeout: timeout)
        XCTAssertTrue(result.receipt.renderer_reaped)
        XCTAssertTrue(result.receipt.guardian_reaped)
        XCTAssertTrue(result.receipt.owned_group_absent)
        XCTAssertEqual(result.receipt.cleanup_status, "closed")
        XCTAssertEqual(Darwin.kill(result.receipt.renderer_pid, 0), -1)
        XCTAssertEqual(errno, ESRCH, "The actual owned renderer must be absent, not only a timed-out waiter")
        if script.contains("SIG_IGN") {
            XCTAssertTrue(FileManager.default.fileExists(atPath: root.appendingPathComponent("ignore-term-installed").path),
                          "The fake renderer must actually install ignoring-TERM treatment before timeout")
        }
        return result
    }

    func testHealthyRendererAndNonzeroOppositeReachActualChildBoundary() throws {
        let healthy = try renderer("exit 0", timeout: 2)
        XCTAssertEqual(healthy.watchdogStatus, 0)
        XCTAssertEqual(healthy.receipt.outcome, "child_exit")
        let failed = try renderer("exit 7", timeout: 2)
        XCTAssertEqual(failed.watchdogStatus, 7)
        XCTAssertEqual(failed.receipt.renderer_returncode, 7)
    }

    func testHungRendererIsActuallyKilledAndReaped() throws {
        let hung = try renderer("exec /usr/bin/python3 -I -c 'import os,signal,time; from pathlib import Path; signal.signal(signal.SIGTERM,signal.SIG_IGN); Path(os.environ[\"SNAPSHOT_CONTROL_READY\"]).write_text(\"ready\"); time.sleep(60)'", timeout: 2)
        XCTAssertEqual(hung.watchdogStatus, 124)
        XCTAssertEqual(hung.receipt.outcome, "renderer_timeout")
        XCTAssertEqual(hung.receipt.renderer_returncode, -SIGKILL)
        XCTAssertLessThan(hung.receipt.wall_seconds, 4)
    }

    func testReceivingTimeoutClosesLifetimePipeAndStillGradesRendererClosureUnknown() throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("snapshot-receiver-control-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: root) }
        let watchdog = root.appendingPathComponent("owned-fake-watchdog.py")
        let marker = root.appendingPathComponent("lifetime-eof")
        try Data("import os,sys\nfrom pathlib import Path\nsys.stdin.buffer.read()\nPath(os.environ['RECEIVER_CONTROL_MARKER']).write_text('eof delivered')\n".utf8).write(to: watchdog)
        let receipt = root.appendingPathComponent("must-not-invent-renderer-receipt.json")
        do {
            _ = try SnapshotChildLifetime.run(executable: URL(fileURLWithPath: "/usr/bin/true"),
                environment: ["PATH": "/usr/bin:/bin", "HOME": root.path, "RECEIVER_CONTROL_MARKER": marker.path],
                repository: repository(), receiptURL: receipt, timeout: 2, watchdogURL: watchdog,
                receivingTimeout: 0.3, cleanupReceivingTimeout: 2)
            XCTFail("A receiving timeout cannot turn into successful renderer cleanup")
        } catch SnapshotChildLifetime.Failure.watchdogReceivingTimeoutClosureUnknown(let pid, let exited) {
            XCTAssertTrue(exited, "Bounded opposite: fake watchdog observes actual lifetime EOF and exits")
            XCTAssertEqual(try String(contentsOf: marker), "eof delivered")
            XCTAssertEqual(Darwin.kill(pid, 0), -1); XCTAssertEqual(errno, ESRCH)
            XCTAssertFalse(FileManager.default.fileExists(atPath: receipt.path), "Receiver must not fabricate child reaping evidence")
        }
    }

    func testReceiverReturnsUnknownWithinBothBudgetsWhenWatchdogDoesNotRespondToPipe() throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("snapshot-unresponsive-control-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: root) }
        let watchdog = root.appendingPathComponent("owned-finite-unresponsive-watchdog.py")
        let marker = root.appendingPathComponent("self-exited")
        try Data("import os,time\nfrom pathlib import Path\ntime.sleep(0.5)\nPath(os.environ['RECEIVER_CONTROL_MARKER']).write_text('finite self exit')\n".utf8).write(to: watchdog)
        do {
            _ = try SnapshotChildLifetime.run(executable: URL(fileURLWithPath: "/usr/bin/true"),
                environment: ["PATH": "/usr/bin:/bin", "HOME": root.path, "RECEIVER_CONTROL_MARKER": marker.path],
                repository: repository(), receiptURL: root.appendingPathComponent("absent.json"), timeout: 2,
                watchdogURL: watchdog, receivingTimeout: 0.01, cleanupReceivingTimeout: 0.01)
            XCTFail("Unresponsive watchdog must be named UNKNOWN")
        } catch SnapshotChildLifetime.Failure.watchdogReceivingTimeoutClosureUnknown(let pid, let exited) {
            XCTAssertFalse(exited)
            // The owned fake has its own finite lifetime; retain its fixture
            // until it actually exits. No PID signal or reaping claim is used.
            let end = Date().addingTimeInterval(2)
            while Date() < end {
                if FileManager.default.fileExists(atPath: marker.path), Darwin.kill(pid, 0) == -1, errno == ESRCH { return }
                Thread.sleep(forTimeInterval: 0.01)
            }
            XCTFail("Finite fake watchdog did not close; retain UNKNOWN result")
        }
    }

    // Guest batch 2026-12-08 rendered no PNGs and the log held no renderer
    // output at all. The renderer's own stdout and stderr must reach the test.
    func testRendererOutputTailReachesTheTest() throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent("snapshot-child-output-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: root) }
        let executable = root.appendingPathComponent("talking-renderer")
        try Data("#!/bin/sh\necho renderer-said-out\necho renderer-said-err >&2\nexit 0\n".utf8).write(to: executable)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
        let result = try SnapshotChildLifetime.run(executable: executable,
            environment: ["PATH": "/usr/bin:/bin", "HOME": root.path], repository: repository(),
            receiptURL: root.appendingPathComponent("receipt.json"), timeout: 5,
            outputURL: root.appendingPathComponent("renderer.log"))
        XCTAssertTrue(result.rendererOutputTail.contains("renderer-said-out"), result.rendererOutputTail)
        XCTAssertTrue(result.rendererOutputTail.contains("renderer-said-err"), result.rendererOutputTail)
    }

    /// Guest 2026-12-08: the loaded framework sat under the Xcode share while
    /// xcode-select named the /Applications symlink; children got the share
    /// path and the python3 shim refused it. Same directory: selected spelling.
    func testDeveloperDirectoryPrefersTheSelectedSpellingOfTheSameXcode() throws {
        let fm = FileManager.default
        let root = fm.temporaryDirectory.appendingPathComponent("devdir-" + UUID().uuidString)
        defer { try? fm.removeItem(at: root) }
        let share = root.appendingPathComponent("My Shared Files/xcode")
        try fm.createDirectory(at: share.appendingPathComponent("Contents/Developer/Library/Frameworks/XCTest.framework"),
                               withIntermediateDirectories: true)
        let app = root.appendingPathComponent("Xcode.app")
        try fm.createSymbolicLink(at: app, withDestinationURL: share)
        let link = root.appendingPathComponent("xcode_select_link")
        try fm.createSymbolicLink(atPath: link.path, withDestinationPath: app.path + "/Contents/Developer")
        let framework = share.path + "/Contents/Developer/Library/Frameworks/XCTest.framework"
        XCTAssertEqual(SnapshotChildLifetime.developerDirectory(loadedFramework: framework, selectedLink: link.path),
                       app.path + "/Contents/Developer")
        // A different selected Xcode is not substituted.
        let other = root.appendingPathComponent("Other.app/Contents/Developer")
        try fm.createDirectory(at: other, withIntermediateDirectories: true)
        let otherLink = root.appendingPathComponent("other_link")
        try fm.createSymbolicLink(atPath: otherLink.path, withDestinationPath: other.path)
        XCTAssertEqual(SnapshotChildLifetime.developerDirectory(loadedFramework: framework, selectedLink: otherLink.path),
                       share.path + "/Contents/Developer")
    }
}
