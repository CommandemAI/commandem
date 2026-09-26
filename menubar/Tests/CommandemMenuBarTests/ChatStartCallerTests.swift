import XCTest
@testable import CommandemMenuBar

// 2026-09-25: a chat pane restarted twice 14s apart after a relaunch and the
// second restart showed 11 of 152 messages; the trace named neither restart's
// trigger. start() now records its caller (file:line via #fileID/#line default
// arguments) so every KEPT/CLEARED/REPLACED line names the path that fired.
@MainActor
final class ChatStartCallerTests: XCTestCase {
    func testStartRecordsItsCallSite() {
        let c = CommandemChat()
        // A nil binary path returns before spawning anything (no subprocess).
        c.start(commandemPath: nil, project: "start-caller-test", mode: "default", resume: nil)
        let expectedLine = #line - 1
        XCTAssertEqual(c.lastStartCaller,
                       "CommandemMenuBarTests/ChatStartCallerTests.swift:\(expectedLine)")
    }
}
