import Foundation
import XCTest
@testable import CommandemMenuBar

/// A startup history read that yields no page must name its cause, so
/// HISTORY-STARTUP-FAILED reason=local_page_unavailable is self-describing.
final class ChatStartupHistoryCauseTests: XCTestCase {
    private func candidate() -> ChatStartupHistory.Candidate {
        .init(project: "Keystone", namespace: "Keystone", provider: "codex", account: "default",
              session: "019a-fixture", workbench: false)
    }
    /// A throwaway executable that prints `stdout` and exits with `code`.
    private func fake(stdout: String, code: Int32, in dir: URL) throws -> String {
        let out = dir.appendingPathComponent("out.json")
        try stdout.write(to: out, atomically: true, encoding: .utf8)
        let script = dir.appendingPathComponent("commandem")
        try "#!/bin/sh\n/bin/cat '\(out.path)'\nexit \(code)\n".write(to: script, atomically: true, encoding: .utf8)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: script.path)
        return script.path
    }
    private func privateDir() throws -> URL {
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("startup-cause-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: false, attributes: [.posixPermissions: 0o700])
        return dir
    }

    func testServerErrorNamesItsCode() async throws {
        let dir = try privateDir(); defer { try? FileManager.default.removeItem(at: dir) }
        let exe = try fake(stdout: #"{"schema_version":1,"error":{"code":"session_not_found","reason":"No saved Codex session matches."}}"#, code: 1, in: dir)
        let result = await ChatStartupHistory.readDetailed(candidate(), executable: exe)
        XCTAssertNil(result.prepared)
        XCTAssertEqual(result.cause, "server_error:session_not_found")
    }

    func testNonZeroExitWithoutEnvelopeNamesExit() async throws {
        let dir = try privateDir(); defer { try? FileManager.default.removeItem(at: dir) }
        let exe = try fake(stdout: "", code: 7, in: dir)
        let result = await ChatStartupHistory.readDetailed(candidate(), executable: exe)
        XCTAssertNil(result.prepared)
        XCTAssertEqual(result.cause, "exit_7")
    }

    func testUnreadableOutputNamesDecode() async throws {
        let dir = try privateDir(); defer { try? FileManager.default.removeItem(at: dir) }
        let exe = try fake(stdout: "not json", code: 0, in: dir)
        let result = await ChatStartupHistory.readDetailed(candidate(), executable: exe)
        XCTAssertNil(result.prepared)
        XCTAssertEqual(result.cause, "output_unreadable")
    }

    func testMissingExecutableNamesLaunch() async throws {
        let result = await ChatStartupHistory.readDetailed(candidate(), executable: "/nonexistent/commandem")
        XCTAssertNil(result.prepared)
        XCTAssertTrue(result.cause.hasPrefix("capture_"), result.cause)
    }
}
