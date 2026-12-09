import AppKit
import XCTest
@testable import CommandemMenuBar

/// After a restart_requested restart the earlier conversation stays in the tab's one transcript document,
/// followed by a slim divider, and the injected RESTART BRIEF folds to one line (expandable).
@MainActor
final class RestartHistoryKeptTests: XCTestCase {
    private let style = TranscriptDoc.Style(bodySize: 13, designName: "System")

    /// Model: a restart start keeps the rows on screen; a plain fresh start still clears them.
    func testRestartCarryKeepsEarlierMessagesAndFreshStartStillClears() {
        let chat = CommandemChat()
        chat.testSetMessages(Array(Snapshot.restartHistoryFixture().prefix(4)))
        chat.restartCarryPending = true
        chat.prepareTranscriptForStart(resume: nil, fork: false, project: "P", sameProvider: true)
        XCTAssertEqual(chat.messages.count, 4, "the earlier conversation must survive the restart start")
        XCTAssertFalse(chat.restartCarryPending, "the carry is one-shot")

        chat.prepareTranscriptForStart(resume: nil, fork: false, project: "P", sameProvider: true)
        XCTAssertEqual(chat.messages.count, 0, "an ordinary fresh start still begins a new conversation")
    }

    func testDividerLineUsesRealTokenCountAndNoEmDash() {
        let line = ChatRestartRequest.dividerLine(tokens: 430_000)
        XCTAssertEqual(line, "New session from here (context was 430k tokens; earlier turns above)")
        XCTAssertFalse(line.contains("\u{2014}"))
        XCTAssertTrue(ChatRestartRequest.isDivider(line))
        XCTAssertTrue(ChatRestartRequest.isBrief("RESTART BRIEF (built by Commandem"))
    }

    /// Document: prior turns, the divider, and a one-line brief all in ONE attributed string.
    func testDocumentShowsPriorTurnsDividerAndFoldedBrief() {
        let msgs = Snapshot.restartHistoryFixture()
        let s = TranscriptDoc.build(msgs, style: style, newMarker: nil).string
        XCTAssertTrue(s.contains("Land the review fixes"), "earlier turns visible")
        XCTAssertTrue(s.contains("Two tasks are stale"))
        XCTAssertTrue(s.contains("New session from here (context was 430k tokens; earlier turns above)"))
        XCTAssertFalse(s.contains("Open item 7"), "brief body folded by default")
        XCTAssertTrue(s.contains("Show brief"), "expandable in place")
        let ns = s as NSString
        XCTAssertLessThan(ns.range(of: "Two tasks are stale").location,
                          ns.range(of: "New session from here").location,
                          "earlier turns sit above the divider")

        let policy = TranscriptDoc.ActionPolicy(canRetry: false, expanded: [msgs[5].id], expandedTools: [])
        let open = TranscriptDoc.build(msgs, style: style, newMarker: nil, policy: policy).string
        XCTAssertTrue(open.contains("Open item 7"), "expanding shows the brief")
    }

    func testSnapshotRendersHistoryAndDivider() throws {
        let dir = FileManager.default.temporaryDirectory
            .appendingPathComponent("restart-history-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        Snapshot.renderChatRestartDividerSamples(into: dir.path)
        for suffix in ["light", "dark"] {
            let url = dir.appendingPathComponent("chat-restart-history-\(suffix).png")
            let image = try XCTUnwrap(NSImage(contentsOf: url))
            XCTAssertGreaterThan(image.size.height, 200)
            if let out = ProcessInfo.processInfo.environment["HISTORY_KEEPER_OUT"] {
                try? FileManager.default.createDirectory(atPath: out, withIntermediateDirectories: true)
                try? FileManager.default.copyItem(at: url, to: URL(fileURLWithPath: out + "/" + url.lastPathComponent))
            }
        }
    }
}
