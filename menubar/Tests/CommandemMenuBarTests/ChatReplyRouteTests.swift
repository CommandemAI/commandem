import AppKit
import XCTest
@testable import CommandemMenuBar

final class ChatReplyRouteTests: XCTestCase {
    private var style: TranscriptDoc.Style { .init(bodySize: 13, designName: "System") }

    // MARK: reply route (item 3)
    private let routeText = "Status check please.\n\n(To reply to @lane-a only: commandem announce --to @lane-a --yes -- 'Proj' \"<your reply>\"; its current lane address is codex@1)\n\nLane instructions: ~/Library/Application Support/commandem/orchestration/lane-rules.md"

    func testReplyRouteSplitsTrailingPlumbingOnly() {
        let s = ReplyRoute.split(routeText)
        XCTAssertEqual(s.body, "Status check please.")
        XCTAssertTrue(s.route?.contains("commandem announce --to @lane-a") == true)
        XCTAssertTrue(s.route?.contains("Lane instructions:") == true)
        XCTAssertNil(ReplyRoute.split("Just a normal message\n\nwith paragraphs").route)
        // Plumbing mentioned mid-message is conversation, not a trailer.
        XCTAssertNil(ReplyRoute.split("(To reply to x)\n\nand then more prose").route)
    }

    func testTranscriptFoldsReplyRouteButAgentTextIsIntact() {
        var m = CommandemChat.ChatMessage(role: "user", text: "[operator from @lane-a] " + routeText)
        m.automaticReason = nil
        XCTAssertTrue(m.text.contains("commandem announce --to @lane-a"), "agent still receives the full text")
        let folded = TranscriptDoc.fragment(m, style: style).string
        XCTAssertFalse(folded.contains("commandem announce --to"), "route hidden by default")
        XCTAssertFalse(folded.contains("Lane instructions"))
        XCTAssertTrue(folded.contains("Reply route"))
        XCTAssertTrue(folded.contains("Status check please."))
        let policy = TranscriptDoc.ActionPolicy(canRetry: false, expanded: [], expandedTools: [m.id])
        let open = TranscriptDoc.buildWithRanges([m], style: style, newMarker: nil, policy: policy).text.string
        XCTAssertTrue(open.contains("commandem announce --to @lane-a"), "expanding shows the route")
    }


    func testReplyRouteDisclosureSitsOnTheBubblesTrailingSide() {
        let m = CommandemChat.ChatMessage(role: "user", text: "[operator from @lane-a] " + routeText)
        let frag = TranscriptDoc.fragment(m, style: style)
        let r = (frag.string as NSString).range(of: "Reply route")
        XCTAssertNotEqual(r.location, NSNotFound)
        let ps = frag.attribute(.paragraphStyle, at: r.location, effectiveRange: nil) as? NSParagraphStyle
        XCTAssertEqual(ps?.alignment, .right, "right-side bubble: disclosure aligns under it, like the You label")
        XCTAssertLessThanOrEqual(ps?.tailIndent ?? 0, -12)
    }
}
