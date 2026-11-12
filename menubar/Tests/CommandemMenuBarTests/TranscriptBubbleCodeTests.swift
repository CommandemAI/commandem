import AppKit
import XCTest
@testable import CommandemMenuBar

/// Owner screenshot user-bubble-code-overflow: inside a USER bubble the
/// message-level re-align forced every paragraph right-aligned (code lines
/// included) and the code card spanned the whole pane, past the bubble.
final class TranscriptBubbleCodeTests: XCTestCase {
    private var style: TranscriptDoc.Style { .init(bodySize: 13, designName: "System") }

    private let body = """
    Render it:

    ```bash
    zip -d output.docx '*/' >/dev/null || true   # drop the ZIP's folder entries
    python scripts/office/soffice.py --headless --convert-to pdf output.docx
    ```

    then `look` at it.
    """

    private func codeParagraphs(role: String) -> (frag: NSAttributedString,
                                                  paras: [(String, NSParagraphStyle)],
                                                  deco: BlockDecoration?) {
        let m = CommandemChat.ChatMessage(role: role, text: body)
        let frag = TranscriptDoc.fragment(m, style: style)
        var paras: [(String, NSParagraphStyle)] = []
        var deco: BlockDecoration?
        frag.enumerateAttribute(TranscriptDoc.blockAttr,
                                in: NSRange(location: 0, length: frag.length)) { v, r, _ in
            guard let d = v as? BlockDecoration, d.kind == .code else { return }
            deco = d
            frag.enumerateAttribute(.paragraphStyle, in: r) { pv, pr, _ in
                paras.append((frag.attributedSubstring(from: pr).string,
                              (pv as? NSParagraphStyle) ?? .default))
            }
        }
        return (frag, paras, deco)
    }

    func testUserBubbleCodeLinesAreLeftAlignedAndInsideBubbleInsets() {
        let (_, paras, deco) = codeParagraphs(role: "user")
        let lines = paras.filter { !$0.0.contains("Copy") }
        XCTAssertFalse(lines.isEmpty)
        for (text, ps) in lines {
            XCTAssertNotEqual(ps.alignment, .right, "code must not be right-aligned: \(text)")
            XCTAssertNotEqual(ps.alignment, .center)
            XCTAssertGreaterThanOrEqual(ps.firstLineHeadIndent, TranscriptDoc.bubbleInset,
                                        "code text stays inside the bubble's leading inset")
            XCTAssertGreaterThan(ps.headIndent, ps.firstLineHeadIndent,
                                 "wrapped code lines hang under the first line")
            XCTAssertLessThanOrEqual(ps.tailIndent, -12)
        }
        XCTAssertEqual(deco?.bandLead, TranscriptDoc.bubbleInset,
                       "the card fill is clipped to the bubble band, not the pane")
        XCTAssertEqual(deco?.bandTrail, 12)
    }

    func testAssistantCodeStaysLeftAligned() {
        let (_, paras, _) = codeParagraphs(role: "assistant")
        for (text, ps) in paras where !text.contains("Copy") {
            XCTAssertNotEqual(ps.alignment, .right, text)
        }
    }

    func testMultiParagraphUserProseIsLeftAlignedInsideBubble() {
        let m = CommandemChat.ChatMessage(role: "user", text: body)
        let frag = TranscriptDoc.fragment(m, style: style)
        let r = (frag.string as NSString).range(of: "then")
        let ps = frag.attribute(.paragraphStyle, at: r.location, effectiveRange: nil) as? NSParagraphStyle
        XCTAssertEqual(ps?.alignment, .natural, "multi-line text in a bubble reads left-aligned")
        XCTAssertGreaterThanOrEqual(ps?.firstLineHeadIndent ?? 0, TranscriptDoc.bubbleInset,
                                    "the bubble itself stays on the trailing side")
    }

    func testBulletedUserMessageKeepsBulletsWithTheirText() {
        let m = CommandemChat.ChatMessage(role: "user",
            text: "Please do these:\n\n- first thing to fix\n- second thing to fix\n- third")
        let frag = TranscriptDoc.fragment(m, style: style)
        for needle in ["first thing", "second thing", "Please do"] {
            let r = (frag.string as NSString).range(of: needle)
            let ps = frag.attribute(.paragraphStyle, at: r.location, effectiveRange: nil) as? NSParagraphStyle
            XCTAssertEqual(ps?.alignment, .natural, needle)
        }
    }

    func testShortUserProseReadsNaturallyInsideTrailingLane() {
        let m = CommandemChat.ChatMessage(role: "user", text: "keep cracking the 404")
        let frag = TranscriptDoc.fragment(m, style: style)
        let r = (frag.string as NSString).range(of: "keep")
        let ps = frag.attribute(.paragraphStyle, at: r.location, effectiveRange: nil) as? NSParagraphStyle
        XCTAssertEqual(ps?.alignment, .natural)
    }

    private func alignment(of needle: String, in text: String) -> NSTextAlignment? {
        let m = CommandemChat.ChatMessage(role: "user", text: text)
        let frag = TranscriptDoc.fragment(m, style: style)
        let r = (frag.string as NSString).range(of: needle)
        return (frag.attribute(.paragraphStyle, at: r.location, effectiveRange: nil) as? NSParagraphStyle)?.alignment
    }

    /// Historical 87-character regression: placement is now measured by the
    /// real pane/container snapshot; prose itself keeps natural alignment.
    func testLongerSingleLineUserProseLeavesPlacementToContainer() {
        let t = "Could we sketch the reservation expiry rule? This is a fictional saved conversation."
        XCTAssertGreaterThan(t.count, 80)
        XCTAssertEqual(alignment(of: "Could", in: t), .natural)
        let t2 = "Keep those as proposed cases until we choose to implement them, nothing else yet please."
        XCTAssertEqual(alignment(of: "Keep", in: t2), .natural)
    }

    func testGenuinelyWrappedSingleParagraphStaysNatural() {
        let t = String(repeating: "this paragraph keeps going well past any single line ", count: 8)
        XCTAssertEqual(alignment(of: "this", in: t), .natural)
    }
}
