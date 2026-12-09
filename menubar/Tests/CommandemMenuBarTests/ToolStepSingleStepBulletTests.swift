import AppKit
import XCTest
@testable import CommandemMenuBar

/// Owner decision 2026-12-09: the tool-step timeline follows the Thinking block's one-step rule. A run
/// with exactly one step draws plain text (no dot, no hanging indent); 2+ steps keep their timeline dots.
@MainActor
final class ToolStepSingleStepBulletTests: XCTestCase {
    private func run(calls: Int) -> [CommandemChat.ChatMessage] {
        var out: [CommandemChat.ChatMessage] = []
        for i in 0..<calls {
            var c = CommandemChat.ChatMessage(role: "history_activity", text: "")
            c.historyActivityKind = "tool_call"; c.toolName = "exec"; c.toolInput = "go test ./pkg\(i)"
            c.toolID = "call-\(i)"
            var o = CommandemChat.ChatMessage(role: "history_activity", text: "{\"exit_code\":0,\"output\":\"ok pkg\(i)\"}")
            o.historyActivityKind = "tool_output"; o.toolID = "call-\(i)"
            out += [c, o]
        }
        return out
    }

    private func built(calls: Int) -> (NSAttributedString, NSString) {
        _ = NSApplication.shared
        var style = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Codex")
        style.apply(look: Snapshot.chatLook(for: .conversation, colour: .vivid))
        style.colour = .vivid; style.dark = true
        style.thinkLook = .timeline
        let text = TranscriptDoc.savedInline(run(calls: calls), head: UUID(), tools: true, style: style).text
        return (text, text.string as NSString)
    }

    /// The first scalar of the first paragraph after the header line, and that paragraph's head indent.
    private func firstStep(_ t: (NSAttributedString, NSString)) throws -> (Unicode.Scalar, CGFloat) {
        let header = t.1.paragraphRange(for: NSRange(location: 0, length: 0))
        let at = header.location + header.length
        XCTAssertLessThan(at, t.1.length)
        let scalar = try XCTUnwrap(t.1.substring(with: NSRange(location: at, length: 1)).unicodeScalars.first)
        let style = t.0.attribute(.paragraphStyle, at: at, effectiveRange: nil) as? NSParagraphStyle
        return (scalar, style?.headIndent ?? -1)
    }

    func testOneStepToolRunHasNoDotAndNoHangingIndent() throws {
        let t = built(calls: 1)
        XCTAssertTrue(t.1.contains("1 saved step"), "the header stays: \(t.1)")
        let (first, indent) = try firstStep(t)
        XCTAssertFalse(TranscriptDoc.timelineDotScalars.contains(first), "a lone step is plain text, no dot")
        XCTAssertEqual(indent, 0, "no hanging indent for a lone step")
    }

    func testTwoStepToolRunKeepsItsDots() throws {
        let t = built(calls: 2)
        XCTAssertTrue(t.1.contains("2 saved steps"), "\(t.1)")
        let (first, indent) = try firstStep(t)
        XCTAssertTrue(TranscriptDoc.timelineDotScalars.contains(first), "2+ steps keep their dots")
        XCTAssertGreaterThan(indent, 0)
    }
}
