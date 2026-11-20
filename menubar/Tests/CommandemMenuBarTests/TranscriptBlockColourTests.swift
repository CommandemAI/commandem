import AppKit
import XCTest
@testable import CommandemMenuBar

/// Block types under the chat look's colour layer (code fences, tables), and the table defects from the
/// owner's screenshot of 2026-11-13. Every test here except the `.off` control was run against the tree
/// before the change and seen red; the failure is named beside it.
@MainActor
final class TranscriptBlockColourTests: XCTestCase {
    override func tearDown() { TranscriptDoc.clearCopyResult(); super.tearDown() }

    private func style(_ preset: ChatStylePreset = .conversation, colour: ChatColourLevel = .vivid,
                       dark: Bool = true) -> TranscriptDoc.Style {
        var s = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Codex")
        s.apply(look: Snapshot.chatLook(for: preset, colour: colour))
        s.colour = colour; s.dark = dark
        return s
    }

    /// One assistant message. A fresh message per call: the fragment cache is keyed by message id.
    private func doc(_ markdown: String, _ s: TranscriptDoc.Style) -> NSAttributedString {
        TranscriptDoc.buildWithRanges([CommandemChat.ChatMessage(role: "assistant", text: markdown)],
                                      style: s, newMarker: nil).text
    }

    private func at(_ needle: String, in text: NSAttributedString) -> Int? {
        let r = (text.string as NSString).range(of: needle)
        return r.location == NSNotFound ? nil : r.location
    }

    /// The fill behind a control: a background colour, or a pill band.
    private func fill(_ needle: String, in text: NSAttributedString) -> NSColor? {
        guard let i = at(needle, in: text) else { return nil }
        if let bg = text.attribute(.backgroundColor, at: i, effectiveRange: nil) as? NSColor { return bg }
        if let band = text.attribute(TranscriptDoc.bandAttr, at: i, effectiveRange: nil) as? BandDecoration {
            return band.color.withAlphaComponent(band.alpha)
        }
        return nil
    }

    /// The hash the copy state is keyed by: the payload behind the document's own copy link.
    private func copyHash(_ text: NSAttributedString) -> Int? {
        var hash: Int?
        text.enumerateAttribute(.link, in: NSRange(location: 0, length: text.length)) { v, _, stop in
            guard let url = v as? URL, url.host == "copyblock",
                  let i = Int(url.pathComponents.filter({ $0 != "/" }).first ?? ""),
                  let payload = TranscriptDoc.copyPayload(i) else { return }
            hash = payload.hashValue; stop.pointee = true
        }
        return hash
    }

    private func ink(_ needle: String, in text: NSAttributedString) -> NSColor? {
        at(needle, in: text).flatMap { text.attribute(.foregroundColor, at: $0, effectiveRange: nil) as? NSColor }
    }

    private func sameRGB(_ a: NSColor?, _ b: NSColor?, _ message: String, file: StaticString = #filePath, line: UInt = #line) {
        guard let a, let b else { return XCTFail("missing color: " + message, file: file, line: line) }
        let x = TranscriptContrast.rgb(a), y = TranscriptContrast.rgb(b)
        XCTAssertEqual(x.r, y.r, accuracy: 0.004, message, file: file, line: line)
        XCTAssertEqual(x.g, y.g, accuracy: 0.004, message, file: file, line: line)
        XCTAssertEqual(x.b, y.b, accuracy: 0.004, message, file: file, line: line)
    }

    private let fence = "Run it:\n\n```swift\nlet answer = 42\nprint(answer)\n```\n\nAFTER-CODE"
    private let twoColumn = "| Step | Notes |\n|---|---|\n| Build | The build passes on this machine and the focused set is green as of this morning. |\n| Test | ok |\n\nAFTER-TABLE"
    private var wide: String {
        let header = "| Area | Owner | State | Evidence | Next step |\n|---|---|---|---|---|\n"
        let cell = "A long cell that names a file, a command and the reason the row exists at all"
        return header + (1...3).map { "| Area \($0) | \(cell) | \(cell) | \(cell) | \(cell) |" }.joined(separator: "\n") + "\n\nAFTER-WIDE"
    }

    // MARK: C1, colours

    /// Red before: the chip was `controlAccentColor` at 0.9 with white text (4.0:1 on the system blue) and the
    /// language label was `controlAccentColor` at 0.8, whatever the theme's accent.
    func testCodeFenceCopyChipAndLanguageLabelUseThePalette() {
        for dark in [true, false] {
            for level in ChatColourLevel.selectable {
                let s = style(colour: level, dark: dark), pal = s.palette
                let text = doc(fence, s)
                let chip = fill("Copy", in: text)
                sameRGB(chip, TranscriptContrast.blend(pal.color(.you), over: pal.codeCardFill(level), alpha: 0.20),
                        "\(level) dark=\(dark): the copy chip is a quiet twenty-percent palette tint")
                if let chip, let label = ink("Copy", in: text) {
                    let solid = NSColor(srgbRed: TranscriptContrast.rgb(chip).r, green: TranscriptContrast.rgb(chip).g,
                                        blue: TranscriptContrast.rgb(chip).b, alpha: 1)
                    XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(label, solid), 4.5,
                                                "\(level) dark=\(dark): chip text is legible on the chip")
                }
                let language = ink("SWIFT", in: text)
                sameRGB(language, legible(pal.color(.you), on: pal.codeCardFill(level)),
                        "\(level) dark=\(dark): the language label is the palette accent, legible on the card")
            }
        }
    }

    /// Red before: Copied was `systemGreen` and Failed `systemRed`.
    func testCopiedAndFailedUseTheGoodAndBadTokens() {
        let s = style(), pal = s.palette
        guard let hash = copyHash(doc(fence, s)) else { return XCTFail("INSTRUMENT_INVALID: the fence has no copy link") }
        TranscriptDoc.noteCopyResult(hash: hash, ok: true)
        sameRGB(fill("Copied", in: doc(fence, s)),
                TranscriptContrast.blend(pal.color(.good), over: pal.codeCardFill(s.colour), alpha: 0.20),
                "Copied uses a quiet good-token tint")
        TranscriptDoc.noteCopyResult(hash: hash, ok: false)
        sameRGB(fill("Failed", in: doc(fence, s)),
                TranscriptContrast.blend(pal.color(.bad), over: pal.codeCardFill(s.colour), alpha: 0.20),
                "Failed uses a quiet bad-token tint")
        TranscriptDoc.clearCopyResult()
        XCTAssertNotNil(fill("Copy", in: doc(fence, s)), "the control returns")
    }

    /// Red before: the code card carried no tint at any level.
    func testCodeCardTintFollowsTheColourLevel() {
        func card(_ level: ChatColourLevel) -> BlockDecoration? {
            let text = doc(fence, style(colour: level))
            return at("let answer", in: text).flatMap { text.attribute(TranscriptDoc.blockAttr, at: $0, effectiveRange: nil) as? BlockDecoration }
        }
        XCTAssertEqual(card(.calm)?.kind, .code)
        XCTAssertNil(card(.calm)?.tint, "Calm keeps the neutral card")
        XCTAssertNotNil(card(.balanced)?.tint, "Balanced tints the card")
        XCTAssertNotNil(card(.vivid)?.tint, "Vivid tints the card")
    }

    /// Red before: table body ink was `labelColor` and the header rule `separatorColor`.
    func testTableInkAndRuleUseThePalette() {
        for level in ChatColourLevel.selectable {
            let s = style(colour: level), pal = s.palette
            let text = doc(twoColumn, s)
            sameRGB(ink("Build", in: text), pal.color(.ink), "\(level): table body ink is the palette ink")
            var rule: NSColor?
            text.enumerateAttribute(.underlineColor, in: NSRange(location: 0, length: text.length)) { v, _, _ in
                if let c = v as? NSColor { rule = c }
            }
            XCTAssertNotNil(rule, "\(level): the header rule exists")
            XCTAssertFalse(rule?.isEqual(NSColor.separatorColor) == true, "\(level): the rule is not the fixed separator color")
            sameRGB(rule, pal.color(.meta), "\(level): the rule is the palette's meta ink")
        }
    }

    /// The control: with the colour layer off, every fixed colour stays exactly what it was. Green before and after.
    func testWithColourOffEveryFixedColourIsUnchanged() {
        let s = style(colour: .off)
        let code = doc(fence, s)
        sameRGB(fill("Copy", in: code), NSColor.controlAccentColor, "off: the chip stays the system accent")
        XCTAssertEqual(fill("Copy", in: code)?.alphaComponent ?? 0, 0.9, accuracy: 0.001)
        XCTAssertTrue(ink("Copy", in: code)?.isEqual(NSColor.white) == true, "off: white chip text")
        sameRGB(ink("SWIFT", in: code), NSColor.controlAccentColor, "off: the language label stays the system accent")
        XCTAssertEqual(ink("SWIFT", in: code)?.alphaComponent ?? 0, 0.8, accuracy: 0.001)
        let card = at("let answer", in: code).flatMap { code.attribute(TranscriptDoc.blockAttr, at: $0, effectiveRange: nil) as? BlockDecoration }
        XCTAssertNil(card?.tint, "off: no card tint")
        let table = doc(twoColumn, s)
        XCTAssertTrue(ink("Build", in: table)?.isEqual(NSColor.labelColor) == true, "off: label-color table ink")
        var rule: NSColor?
        table.enumerateAttribute(.underlineColor, in: NSRange(location: 0, length: table.length)) { v, _, _ in
            if let c = v as? NSColor { rule = c }
        }
        XCTAssertTrue(rule?.isEqual(NSColor.separatorColor) == true, "off: separator-color rule")
        var bands = 0
        table.enumerateAttribute(TranscriptDoc.bandAttr, in: NSRange(location: 0, length: table.length)) { v, _, _ in
            if let b = v as? BandDecoration, b.kind == .line { bands += 1 }
        }
        XCTAssertGreaterThanOrEqual(bands, 2, "off: the header and zebra stripes are structure, not colour")
        guard let hash = copyHash(code) else { return XCTFail("INSTRUMENT_INVALID: the fence has no copy link") }
        TranscriptDoc.noteCopyResult(hash: hash, ok: true)
        XCTAssertTrue(fill("Copied", in: doc(fence, s))?.isEqual(NSColor.systemGreen) == true, "off: system green")
    }

    // MARK: C2, table defects

    /// Red before: every column was clamped to 260 points, so the notes cell ended in an ellipsis while the
    /// look's column (680 points in Conversation) had room for all of it.
    func testCellsUseTheLookWidthBeforeTheyTruncate() {
        let text = doc(twoColumn, style()).string
        XCTAssertTrue(text.contains("The build passes on this machine and the focused set is green as of this morning."),
                      "the cell fits the look's column, so it is whole: \(text)")
        XCTAssertFalse(text.contains("\u{2026}"), "no cell is shortened while it fits the resolved text lane")
        XCTAssertTrue(text.contains("Open full table"),
                      "a width-independent document preserves the browse route for a narrower pane")
        let wideText = doc(wide, style()).string
        XCTAssertTrue(wideText.contains("\u{2026}"), "a table wider than the column still truncates")
        XCTAssertTrue(wideText.contains("Open full table"), "and offers the full table")
    }

    /// Red before: a wide table had a "Copy markdown" link beside "Open full table" AND a "Copy table" chip on
    /// its own line below.
    func testATableHasOneCopyControlOnTheOpenFullTableLine() {
        let text = doc(wide, style()).string
        XCTAssertFalse(text.contains("Copy markdown"), "one copy control, not two")
        XCTAssertEqual(text.components(separatedBy: "Copy").count - 1, 1, text)
        let line = text.components(separatedBy: "\n").first { $0.contains("Open full table") } ?? ""
        XCTAssertTrue(line.contains("Copy"), "the copy control shares the Open full table line: \(line)")
        let small = doc(twoColumn, style()).string
        XCTAssertEqual(small.components(separatedBy: "Copy").count - 1, 1, "a table that fits keeps its one copy control")
    }

    /// Top and bottom of the line holding `needle`, in a 760 point wide layout.
    private func lineEdges(_ needle: String, in text: NSAttributedString) -> (top: CGFloat, bottom: CGFloat)? {
        guard let i = at(needle, in: text) else { return nil }
        let storage = NSTextStorage(attributedString: text)
        let lm = NSLayoutManager()
        let tc = NSTextContainer(size: NSSize(width: 760, height: CGFloat.greatestFiniteMagnitude))
        tc.lineFragmentPadding = 0
        storage.addLayoutManager(lm); lm.addTextContainer(tc)
        lm.ensureLayout(for: tc)
        let rect = lm.lineFragmentRect(forGlyphAt: lm.glyphIndexForCharacter(at: i), effectiveRange: nil)
        return (rect.minY, rect.maxY)
    }

    /// Red before: after a table came a spacer line and a right-aligned chip line, so the next paragraph sat
    /// further from the table than from a code card.
    func testSpacingAfterATableEqualsSpacingAfterACodeBlock() throws {
        let s = style()
        let code = doc(fence, s), table = doc(twoColumn, s)
        let afterCode = try XCTUnwrap(lineEdges("AFTER-CODE", in: code)).top - (try XCTUnwrap(lineEdges("print(answer)", in: code))).bottom
        let afterTable = try XCTUnwrap(lineEdges("AFTER-TABLE", in: table)).top - (try XCTUnwrap(lineEdges("Test\t", in: table))).bottom
        // The table's one control line sits under its last row; what follows it is the same gap a code card gets.
        let control = try XCTUnwrap(lineEdges("Copy", in: table))
        XCTAssertEqual(afterTable - (control.bottom - (try XCTUnwrap(lineEdges("Test\t", in: table))).bottom), afterCode, accuracy: 1.5,
                       "after the table's control line: \(afterTable) vs after a code card: \(afterCode)")
        XCTAssertLessThanOrEqual(control.top - (try XCTUnwrap(lineEdges("Test\t", in: table))).bottom, 6,
                                 "the control line follows the last row directly, with no spacer line between")
    }

    // MARK: after the change (new surface, so not seen red by itself)

    // MARK: zebra stripes at every colour level (owner request 2026-11-19)

    private func longTable(rows n: Int = 20) -> String {
        var md = "| Item | Note |\n| --- | --- |\n"
        for i in 1...n { md += "| row\(i) | note \(i) |\n" }
        return md
    }

    /// Red before: stripes were Vivid only, so Off, Calm and Balanced drew a long table with no banding.
    func testLongTableStripesEveryOtherBodyRowAtEveryLevelInDarkAndLight() {
        for level in ChatColourLevel.allCases {
            for dark in [true, false] {
                let text = doc(longTable(), style(colour: level, dark: dark))
                var header = 0, striped: [Int] = []
                text.enumerateAttribute(TranscriptDoc.bandAttr, in: NSRange(location: 0, length: text.length)) { v, r, _ in
                    guard let b = v as? BandDecoration, b.kind == .line else { return }
                    if b.isHeader { header += 1; return }
                    XCTAssertGreaterThanOrEqual(b.alpha, 0.03, "\(level) dark=\(dark)")
                    XCTAssertLessThanOrEqual(b.alpha, 0.05, "\(level) dark=\(dark)")
                    let line = (text.string as NSString).substring(with: r)
                    if let n = Int(line.dropFirst(3).prefix { $0.isNumber }) { striped.append(n) }
                }
                XCTAssertEqual(header, 1, "\(level) dark=\(dark): one distinct header band")
                XCTAssertEqual(striped, Array(stride(from: 2, through: 20, by: 2)), "\(level) dark=\(dark)")
            }
        }
    }

    func testTableBandsAreOneStripTheWidthOfTheTable() {
        let text = doc(twoColumn, style())
        var spans: [CGFloat] = []
        text.enumerateAttribute(TranscriptDoc.bandAttr, in: NSRange(location: 0, length: text.length)) { v, _, _ in
            if let b = v as? BandDecoration, b.kind == .line { spans.append(b.span ?? -1) }
        }
        XCTAssertGreaterThanOrEqual(spans.count, 2, "a header band and a zebra band")
        XCTAssertEqual(Set(spans).count, 1, "every band has the same span: \(spans)")
        XCTAssertGreaterThan(spans.first ?? 0, 300)
        // A short row draws as wide as the table, a long one is never cut, nothing passes the container.
        XCTAssertEqual(BubbleLayoutManager.bandWidth(text: 60, span: 500, room: 700), 512)
        XCTAssertEqual(BubbleLayoutManager.bandWidth(text: 530, span: 500, room: 700), 530)
        XCTAssertEqual(BubbleLayoutManager.bandWidth(text: 60, span: 900, room: 700), 700)
    }

    func testCodeInksStayLegibleOnTheWashedCard() {
        for dark in [true, false] {
            for level in ChatColourLevel.selectable {
                let s = style(colour: level, dark: dark), card = s.palette.codeCardFill(level)
                let text = doc(fence, s)
                guard let start = at("let answer", in: text), let end = at("AFTER-CODE", in: text) else { return XCTFail("no code") }
                text.enumerateAttribute(.foregroundColor, in: NSRange(location: start, length: end - start)) { v, r, _ in
                    // Palette inks only: a dynamic system colour (plain code text is labelColor) resolves for
                    // the test process's appearance, not this style's.
                    guard let c = v as? NSColor, c.type == .componentBased,
                          text.attribute(.backgroundColor, at: r.location, effectiveRange: nil) == nil,
                          !text.attributedSubstring(from: r).string.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty else { return }
                    let resolved = NSColor(srgbRed: TranscriptContrast.rgb(c).r, green: TranscriptContrast.rgb(c).g, blue: TranscriptContrast.rgb(c).b, alpha: 1)
                    XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(resolved, card), 4.5,
                        "\(level) dark=\(dark): '\(text.attributedSubstring(from: r).string)'")
                }
            }
        }
    }

    func testOpenFullTableIsHandledByTheDefaultRenderer() {
        let coordinator = TranscriptDocView.Coordinator()
        var opened: [(UUID, Int)] = []
        coordinator.onOpenTable = { opened.append(($0, $1)) }
        let view = NSTextView(); view.delegate = coordinator
        let id = UUID()
        XCTAssertTrue(coordinator.textView(view, clickedOnLink: TranscriptDoc.linkURL(action: "table-2", message: id), at: 0))
        XCTAssertEqual(opened.count, 1)
        XCTAssertEqual(opened.first?.0, id); XCTAssertEqual(opened.first?.1, 2)
    }
}
