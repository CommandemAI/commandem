import AppKit
import SwiftTerm
import XCTest
@testable import CommandemMenuBar

@MainActor
final class TerminalAuthInputTests: XCTestCase {
    func testSignInGuidanceAndConnectionFailure() {
        XCTAssertTrue(ProviderAccountView.instructions("antigravity").contains("press Enter"))
        XCTAssertTrue(ProviderAccountView.instructions("antigravity").contains("press Space"))
        XCTAssertTrue(ProviderAccountView.instructions("antigravity").contains("opt out"))
        XCTAssertTrue(ProviderAccountView.instructions("antigravity").contains("Select & Continue"))
        XCTAssertTrue(ProviderAccountView.instructions("antigravity").contains("Down Arrow or Tab"))
        XCTAssertEqual(ProviderAccountView.connectionFailure("Antigravity model check failed: not logged in\n"), "Antigravity model check failed: not logged in")
        XCTAssertTrue(ProviderAccountView.connectionFailure("").contains("Could not confirm"))
    }

    func testConsentSpaceAndEnterReachWaitingPTY() async throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let ready = root.appendingPathComponent("ready")
        let result = root.appendingPathComponent("result")
        let terminal = LocalProcessTerminalView(frame: NSRect(x: 0, y: 0, width: 640, height: 420))
        terminal.startProcess(executable: "/bin/sh", args: ["-c",
            "stty -echo -icanon min 1 time 0; touch \"$1\"; input=$(dd bs=1 count=2 2>/dev/null | od -An -tx1 | tr -d ' \\n'); if [ \"$input\" = 200a ] || [ \"$input\" = 200d ]; then printf accepted > \"$2\"; fi", "probe", ready.path, result.path])
        defer { terminal.terminate() }
        for _ in 0..<100 {
            if FileManager.default.fileExists(atPath: ready.path) { break }
            try await Task.sleep(nanoseconds: 20_000_000)
        }
        XCTAssertTrue(FileManager.default.fileExists(atPath: ready.path))
        terminal.send(txt: " ")
        terminal.send(txt: "\r")
        for _ in 0..<100 {
            if FileManager.default.fileExists(atPath: result.path) { break }
            try await Task.sleep(nanoseconds: 20_000_000)
        }
        XCTAssertEqual(try String(contentsOf: result), "accepted")
    }
    func testInsertedCodeAndEnterReachWaitingPTY() async throws {
        let root = FileManager.default.temporaryDirectory.appendingPathComponent(UUID().uuidString)
        try FileManager.default.createDirectory(at: root, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: root) }
        let ready = root.appendingPathComponent("ready")
        let result = root.appendingPathComponent("result")
        let terminal = LocalProcessTerminalView(frame: NSRect(x: 0, y: 0, width: 640, height: 300))
        terminal.startProcess(executable: "/bin/sh", args: ["-c",
            "stty -echo; touch \"$1\"; IFS= read -r code; if [ \"$code\" = fixture-auth-code ]; then printf accepted > \"$2\"; fi", "probe", ready.path, result.path])
        defer { terminal.terminate() }
        for _ in 0..<100 {
            if FileManager.default.fileExists(atPath: ready.path) { break }
            try await Task.sleep(nanoseconds: 20_000_000)
        }
        XCTAssertTrue(FileManager.default.fileExists(atPath: ready.path))
        // Test text insertion and submission without accessing the user's clipboard.
        // Native clipboard routing and bracketed-paste handling remain separate.
        terminal.insertText("fixture-auth-code", replacementRange: NSRange(location: 0, length: 0))
        terminal.send(txt: "\r")
        for _ in 0..<100 {
            if FileManager.default.fileExists(atPath: result.path) { break }
            try await Task.sleep(nanoseconds: 20_000_000)
        }
        XCTAssertEqual(try String(contentsOf: result), "accepted")
    }
}
