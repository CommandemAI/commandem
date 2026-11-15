import XCTest
@testable import CommandemMenuBar

/// Pre-merge audit item 6: a settings sentence must not claim more than the
/// code does, and the live tail's saved-activity rows must sit in the look's
/// column like every other row. Source scans, in the ResetCompleteness style.
final class ChatCopyAccuracyTests: XCTestCase {
    private func source(_ name: String) throws -> String {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/\(name)")
        return try String(contentsOf: url, encoding: .utf8)
    }

    func testSettingsDoesNotClaimEveryColourIsChecked() throws {
        let s = try source("SettingsWindow.swift")
        XCTAssertFalse(s.contains("Every colour is checked against the background"),
                       "text and accent colours are checked; tinted, soft and solid FILLS are not")
        XCTAssertTrue(s.contains("Text and accent colours are checked"))
    }

    func testSavedActivityRowsAreConfinedToTheColumn() throws {
        let s = try source("ChatTranscriptViews.swift")
        let start = try XCTUnwrap(s.range(of: "if message.role == \"history_activity\" {"))
        let tail = String(s[start.lowerBound...].prefix(900))
        XCTAssertTrue(tail.contains("TranscriptLaneLayout"),
                      "a saved tool call/output row ran full width beside a centred column")
    }

    func testRememberedPermissionHelpDoesNotClaimCrossAgentScope() throws {
        let s = try source("CommandemChatPane.swift")
        let start = try XCTUnwrap(s.range(of: "if !permissionScope.isEmpty, !pc.pattern.isEmpty {"))
        let end = try XCTUnwrap(s.range(of: "\n            }", range: start.upperBound..<s.endIndex))
        let rememberedPattern = String(s[start.lowerBound..<end.lowerBound])
        XCTAssertTrue(rememberedPattern.contains(#".help("Remember this permission at the selected scope. Sandbox restrictions and explicit deny rules still apply.")"#),
                      "remembered-pattern help must describe the selected scope without a cross-agent promise")
        XCTAssertFalse(rememberedPattern.contains("across agents"),
                       "current provider and scope enforcement does not support that general claim")
    }
}
