import Darwin
import Foundation
import XCTest

/// Ordinary-suite entry points for the repository's bounded lexical audit.
/// The scanner does not compile Swift or launch a CLI/provider.
final class DispatchPrivacySourceGuardTests: XCTestCase {
    private enum GuardError: Error { case missingScanner, outputFile, timeout(String), childNotClosed }

    private func runScanner(_ arguments: [String]) async throws -> (Int32, String, Process.TerminationReason) {
        let menubar = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
        let scanner = menubar.appendingPathComponent("Tests/DispatchPrivacy/DispatchPrivacySourceTests.py")
        guard FileManager.default.fileExists(atPath: scanner.path) else { throw GuardError.missingScanner }
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("commandem-dispatch-source-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                               attributes: [.posixPermissions: 0o700])
        var childClosed = true
        defer { if childClosed { try? FileManager.default.removeItem(at: root) } }
        let output = root.appendingPathComponent("output")
        guard FileManager.default.createFile(atPath: output.path, contents: nil,
                                             attributes: [.posixPermissions: 0o600]) else { throw GuardError.outputFile }
        let handle = try FileHandle(forWritingTo: output)
        defer { try? handle.close() }
        let process = Process()
        process.executableURL = URL(fileURLWithPath: "/usr/bin/env")
        process.arguments = ["python3", scanner.path,
                             "--source-root", menubar.appendingPathComponent("Sources/CommandemMenuBar").path]
            + arguments
        process.standardInput = FileHandle.nullDevice
        process.standardOutput = handle
        process.standardError = handle
        try process.run()
        childClosed = false
        let deadline = Date().addingTimeInterval(15)
        while process.isRunning && Date() < deadline { try? await Task.sleep(nanoseconds: 10_000_000) }
        if process.isRunning {
            process.terminate()
            let termDeadline = Date().addingTimeInterval(0.5)
            while process.isRunning && Date() < termDeadline { try? await Task.sleep(nanoseconds: 10_000_000) }
            if process.isRunning { kill(process.processIdentifier, SIGKILL) }
            let killDeadline = Date().addingTimeInterval(2)
            while process.isRunning && Date() < killDeadline { try? await Task.sleep(nanoseconds: 10_000_000) }
            childClosed = !process.isRunning
            guard childClosed else { throw GuardError.childNotClosed }
            throw GuardError.timeout(try String(contentsOf: output, encoding: .utf8))
        }
        childClosed = true
        return (process.terminationStatus, try String(contentsOf: output, encoding: .utf8), process.terminationReason)
    }

    func testProductionRunCreatingInventoryHasExplicitPrivacyBoundary() async throws {
        let (status, output, reason) = try await runScanner([])
        XCTAssertEqual(reason, .exit, output)
        XCTAssertEqual(status, 0, output)
        XCTAssertTrue(output.contains("bounded dispatch audit: 0 issue(s)"), output)
    }

    func testScannerOpposingControlsDiscriminateBypassesFromGuardedCalls() async throws {
        let (status, output, reason) = try await runScanner(["--self-test"])
        XCTAssertEqual(reason, .exit, output)
        XCTAssertEqual(status, 0, output)
        XCTAssertTrue(output.contains("test_new_chat_context_bypass_is_detected_by_normal_gate"), output)
        XCTAssertTrue(output.contains("OK"), output)
    }
}
