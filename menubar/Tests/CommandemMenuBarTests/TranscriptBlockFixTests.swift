import AppKit
import XCTest
@testable import CommandemMenuBar

/// Group C of the 2026-11-13 re-audit: tables use the look's whole lane, a diff band stays inside its card,
/// a paragraph does not keep the blank line that closes it, the copy chip is a quiet tint, and an expanded
/// saved run counts in one unit. Each test was seen red against the pre-fix behaviour.
@MainActor
final class TranscriptBlockFixTests: XCTestCase {
    override func setUp() { super.setUp(); HarnessLookSwitch.note = .shipped; HarnessLookSwitch.think = .shipped }
    override func tearDown() { HarnessLookSwitch.note = .shipped; HarnessLookSwitch.think = .shipped; super.tearDown() }

    private func style(_ preset: ChatStylePreset, _ colour: ChatColourLevel = .vivid, dark: Bool = true) -> TranscriptDoc.Style {
        var s = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Codex")
        s.apply(look: Snapshot.chatLook(for: preset, colour: colour))
        s.colour = colour; s.dark = dark
        return s
    }

    private func markdown(_ text: String, _ s: TranscriptDoc.Style) -> NSAttributedString {
        let out = NSMutableAttributedString()
        TranscriptDoc.appendMarkdown(text, into: out, style: s, message: UUID())
        return out
    }

    private func table(_ text: String) throws -> MarkdownText.ParsedTable {
        for block in MarkdownText.parseBlocksUncapped(from: text) {
            if case .table(let t) = block { return t }
        }
        throw XCTSkip("the fixture did not parse as a table")
    }

    // MARK: C9, the gap before a list

    /// MECHANISM: a blank line after a paragraph was kept on the prose block when the next block was a list
    /// (or a fence, a table, a heading, a quote), and both renderers drew that trailing newline as an empty line.
    func testAParagraphDoesNotKeepTheBlankLineThatClosesIt() {
        for source in ["What is left:\n\n- regenerate the reference\n- rerun the soak",
                       "The reader is merged. Two things are left:\n\n1. Regenerate.\n2. Fix the check."] {
            let blocks = MarkdownText.parseBlocksUncapped(from: source)
            guard case .prose(let lead)? = blocks.first else { return XCTFail("the lead sentence is prose") }
            XCTAssertFalse(lead.hasSuffix("\n"), "the prose block ends at its last word: \(lead.debugDescription)")
            guard blocks.count == 2, case .list = blocks[1] else { return XCTFail("then the list: \(blocks)") }
        }
        let s = style(.console)
        let list = markdown("What is left:\n\n- regenerate the reference\n- rerun the soak", s).string
        XCTAssertTrue(list.contains("What is left:\n\u{2022} regenerate"), "no empty line before the list: \(list.debugDescription)")
        let numbered = markdown("Two things are left:\n\n1. Regenerate.\n2. Fix the check.", s).string
        XCTAssertTrue(numbered.contains("left:\n1. Regenerate."), numbered.debugDescription)
        let fence = markdown("Run this:\n\n```bash\nmake soak\n```", s).string
        XCTAssertFalse(fence.contains("Run this:\n\n"), "no empty line before a code card either: \(fence.debugDescription)")
        // The control: a blank line BETWEEN two paragraphs is content and stays.
        XCTAssertTrue(markdown("First paragraph.\n\nSecond paragraph.", s).string.contains("First paragraph.\n\nSecond paragraph."))
        guard case .prose(let both)? = MarkdownText.parseBlocksUncapped(from: "First.\n\nSecond.\n\n\n").first else { return XCTFail() }
        XCTAssertEqual(both, "First.\n\nSecond.")
    }

    /// Native receiving control: both edges of a list already have the
    /// surrounding prose/list paragraph's authored after-gap. A second before
    /// margin on its first item must not make only the leading edge larger.
    /// This uses the actual production document plus its native layout manager,
    /// rather than assuming newlines or paragraph attributes equal drawn space.
    func testAProseIntroducedListHasTheSameNativeGapBeforeAndAfter() throws {
        for preset in [ChatStylePreset.conversation, .console, .page] {
            for ordered in [false, true] {
                let source = ordered
                    ? "Lead phrase.\n\n1. First item.\n2. Final item.\n\nAfter phrase."
                    : "Lead phrase.\n\n- First item.\n- Final item.\n\nAfter phrase."
                let s = style(preset)
                let built = TranscriptDoc.buildWithRanges([
                    CommandemChat.ChatMessage(role: "assistant", text: source)
                ], style: s, newMarker: nil,
                   policy: .init(canRetry: false, expanded: [], expandedTools: []))
                let tv = TranscriptFragmentHost.makeTextView()
                (tv.textContainer as? TranscriptBubbleTextContainer)?.lane = s.rowLook.lane
                tv.frame = NSRect(x: 0, y: 0, width: 900, height: 1000)
                tv.textStorage?.setAttributedString(built.text)
                let tc = try XCTUnwrap(tv.textContainer)
                let lm = try XCTUnwrap(tv.layoutManager)
                tc.size = NSSize(width: 900, height: CGFloat.greatestFiniteMagnitude)
                lm.ensureLayout(for: tc)
                func baseline(_ marker: String) throws -> CGFloat {
                    let r = (built.text.string as NSString).range(of: marker)
                    let at = try XCTUnwrap(r.location == NSNotFound ? nil : r.location,
                        "INSTRUMENT_INVALID: missing synthetic source marker")
                    let glyph = lm.glyphIndexForCharacter(at: at)
                    return lm.lineFragmentRect(forGlyphAt: glyph, effectiveRange: nil).minY
                        + lm.location(forGlyphAt: glyph).y + tv.textContainerOrigin.y
                }
                let lead = try baseline("Lead phrase.")
                let first = try baseline("First item.")
                let last = try baseline("Final item.")
                let after = try baseline("After phrase.")
                let beforePitch = first - lead, afterPitch = after - last
                let itemPitch = last - first
                print("NATIVE_LIST_GAP look=\(preset) ordered=\(ordered) before=\(beforePitch) after=\(afterPitch) items=\(itemPitch)")
                XCTAssertGreaterThan(itemPitch, 0, "all source lines were actually laid out")
                XCTAssertLessThan(itemPitch, afterPitch, "healthy opposite: list rows stay tighter than block edges")
                XCTAssertEqual(beforePitch, afterPitch, accuracy: 0.01,
                    "\(preset) ordered=\(ordered): first-item before margin must not double the ordinary block gap")
            }
        }
    }

    // MARK: C8, the diff band

    func testADiffBandStaysInsideItsCard() throws {
        XCTAssertEqual(BubbleLayoutManager.clipBand(NSRect(x: 8, y: 0, width: 700, height: 16),
                                                    toCard: NSRect(x: 0, y: -3, width: 400, height: 60)),
                       NSRect(x: 8, y: 0, width: 392, height: 16))
        XCTAssertEqual(BubbleLayoutManager.clipBand(NSRect(x: -6, y: 0, width: 100, height: 16),
                                                    toCard: NSRect(x: 0, y: -3, width: 400, height: 60)).minX, 3,
                       "clear of the card's accent bar")
        // In a bubble look the card is clipped to the message bubble. Every band inside it must be too.
        let reply = CommandemChat.ChatMessage(role: "assistant", text: "Here is the change.\n\n```diff\n- let maxCol: CGFloat = 260\n- let other = 1\n+ let budget = style.measure\n```")
        for preset in [ChatStylePreset.conversation, .console, .page] {
            let s = style(preset, .vivid, dark: false)
            let doc = TranscriptDoc.buildWithRanges([CommandemChat.ChatMessage(role: "user", text: "Show the diff."), reply],
                style: s, newMarker: nil, policy: .init(canRetry: false, expanded: [], expandedTools: []))
            let tv = TranscriptFragmentHost.makeTextView()
            (tv.textContainer as? TranscriptBubbleTextContainer)?.lane = s.rowLook.lane
            tv.frame = NSRect(x: 0, y: 0, width: 900, height: 10)
            tv.textStorage?.setAttributedString(doc.text)
            let tc = try XCTUnwrap(tv.textContainer), lm = try XCTUnwrap(tv.layoutManager as? BubbleLayoutManager)
            let ts = try XCTUnwrap(tv.textStorage)
            tc.size = NSSize(width: 900, height: CGFloat.greatestFiniteMagnitude)
            lm.ensureLayout(for: tc)
            var checked = 0
            ts.enumerateAttribute(TranscriptDoc.bandAttr, in: NSRange(location: 0, length: ts.length)) { value, range, _ in
                guard let band = value as? BandDecoration, band.kind == .line,
                      let block = ts.attribute(TranscriptDoc.blockAttr, at: range.location, effectiveRange: nil) as? BlockDecoration,
                      block.kind == .code else { return }
                let full = fullAttributeRange(ts, TranscriptDoc.bandAttr, range)
                let blockRange = fullAttributeRange(ts, TranscriptDoc.blockAttr, NSRange(location: range.location, length: 1))
                guard let card = lm.blockRect(for: blockRange, deco: block, in: tc, origin: .zero),
                      let drawn = lm.lineBandRect(for: full, deco: band, in: tc, origin: .zero) else { return XCTFail("\(preset): no geometry") }
                checked += 1
                XCTAssertLessThanOrEqual(drawn.maxX, card.maxX + 0.5, "\(preset): band \(drawn) leaves its card \(card) on the right")
                XCTAssertGreaterThanOrEqual(drawn.minX, card.minX - 0.5, "\(preset): band \(drawn) leaves its card \(card) on the left")
            }
            XCTAssertEqual(checked, 3, "\(preset): two delete bands and one add band were measured")
        }
    }

    // MARK: C7, tables

    private func naturalWidth(headers: [String], row: [String], _ s: TranscriptDoc.Style) -> CGFloat {
        let body = s.body, bold = NSFontManager.shared.convert(body, toHaveTrait: .boldFontMask)
        var total: CGFloat = 0
        for (h, c) in zip(headers, row) {
            total += max(h.size(withAttributes: [.font: bold]).width, c.size(withAttributes: [.font: body]).width)
        }
        return total + 18 * CGFloat(headers.count - 1)
    }

    /// A table that fits the look's lane is not clamped: no cell is cut. It used to be cut 24 points (or,
    /// for a look with no measure, about 220 points) before the lane ended.
    func testATableUsesTheLooksWholeLaneBeforeAnyColumnIsClamped() throws {
        let headers = ["Area", "State", "Evidence"]
        for preset in [ChatStylePreset.conversation, .console, .page] {
            let s = style(preset)
            let old = max(240, (s.measure > 0 ? s.measure : 640) - 36)
            let lane = TranscriptDoc.tableLaneBudget(s)
            XCTAssertGreaterThan(lane, old, "\(preset): the lane is wider than the old budget")
            XCTAssertEqual(lane, (s.measure > 0 ? s.measure : 840) - 12, "\(preset): the lane is the look's measure less the trailing inset")
            // Grow one cell until the table is wider than the OLD budget and still inside the lane.
            var cell = "mounted reader pages"
            while naturalWidth(headers: headers, row: ["Timeline", "done", cell], s) <= old + 6 { cell += " x" }
            let natural = naturalWidth(headers: headers, row: ["Timeline", "done", cell], s)
            XCTAssertLessThan(natural, lane - 2, "\(preset): the fixture sits between the two budgets (\(old) < \(natural) < \(lane))")
            let fits = try table("| Area | State | Evidence |\n|---|---|---|\n| Timeline | done | \(cell) |")
            let drawn = TranscriptDoc.tableDoc(fits, style: s, message: UUID(), ordinal: 0).string
            XCTAssertTrue(drawn.contains(cell), "\(preset): the cell is whole")
            XCTAssertFalse(drawn.contains("\u{2026}"), "\(preset): nothing is cut while the table fits the lane: \(drawn)")
            // Wider than the lane: the widest column gives way, the narrow ones do not, and the route stays.
            let wide = cell + String(repeating: " and more evidence", count: 40)
            let over = try table("| Area | State | Evidence |\n|---|---|---|\n| Timeline | done | \(wide) |")
            let clamped = TranscriptDoc.tableDoc(over, style: s, message: UUID(), ordinal: 0)
            XCTAssertTrue(clamped.string.contains("Timeline\tdone\t"), "\(preset): narrow columns keep their text")
            XCTAssertTrue(clamped.string.contains("\u{2026}"), "\(preset): the over-wide cell is cut")
            XCTAssertTrue(clamped.string.contains("Open full table"), "\(preset): and the full table is one click away")
            // The clamped table spans the lane exactly: the rule's tab stop is the table's width.
            let rule = (clamped.string as NSString).range(of: " \t\n")
            let stops = (clamped.attribute(.paragraphStyle, at: rule.location, effectiveRange: nil) as? NSParagraphStyle)?.tabStops ?? []
            XCTAssertEqual(try XCTUnwrap(stops.first).location, lane, accuracy: 1.0, "\(preset): the widest column takes all the room left")
        }
    }

    // MARK: C10, the copy chip

    func testTheCopyChipIsAQuietTintOfTheAccentThatFollowsTheLook() throws {
        var fills: [String: NSColor] = [:]
        for preset in [ChatStylePreset.conversation, .console, .page] {
            for colour in [ChatColourLevel.calm, .balanced, .vivid] {
                for dark in [true, false] {
                    let s = style(preset, colour, dark: dark)
                    let pal = s.palette
                    for (name, surface) in [("code", pal.codeCardFill(colour)), ("table", pal.background)] {
                        let chip = TranscriptDoc.copyChip(payload: "x-\(name)", index: 1, noun: name == "table" ? "table" : nil,
                                                          style: s, on: name == "table" ? nil : surface)
                        let fill = try XCTUnwrap(chip.attribute(.backgroundColor, at: 1, effectiveRange: nil) as? NSColor)
                        let ink = try XCTUnwrap(chip.attribute(.foregroundColor, at: 1, effectiveRange: nil) as? NSColor)
                        let label = "\(preset)/\(colour)/\(dark ? "dark" : "light")/\(name)"
                        XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(ink, fill), 4.59, label + ": the label is legible on the chip")
                        // Quiet: the chip is close to the surface it sits on, where the accent itself is far from it.
                        XCTAssertLessThan(TranscriptContrast.ratio(fill, surface), 2.5, label + ": the chip reads as part of its surface")
                        XCTAssertLessThan(TranscriptContrast.ratio(fill, surface), TranscriptContrast.ratio(pal.color(.you), surface),
                                          label + ": quieter than the full-strength accent")
                        XCTAssertNotNil(chip.attribute(.link, at: 1, effectiveRange: nil), label + ": still a link")
                        fills["\(dark)/\(name)"] = fill
                    }
                }
            }
        }
        let d = TranscriptContrast.rgb(try XCTUnwrap(fills["true/code"])), l = TranscriptContrast.rgb(try XCTUnwrap(fills["false/code"]))
        XCTAssertGreaterThan(abs(d.r - l.r) + abs(d.g - l.g) + abs(d.b - l.b), 0.3, "the chip follows the appearance")
        // Colour off: exactly the fixed system chip it always was.
        let off = TranscriptDoc.copyChip(payload: "x-off", index: 1, noun: nil, style: style(.conversation, .off))
        XCTAssertEqual(off.attribute(.foregroundColor, at: 1, effectiveRange: nil) as? NSColor, .white)
    }

    // MARK: C11, saved step counts

    private func record(_ kind: String, _ n: Int, text: String = "", input: String = "") -> CommandemChat.ChatMessage {
        var m = CommandemChat.ChatMessage(role: "history_activity", text: text)
        m.historical = true; m.historyPartial = true; m.historyActivityKind = kind
        m.toolName = kind == "tool_call" ? "exec" : ""; m.toolInput = input
        m.sourceID = "count-source-\(kind)-\(n)"; m.recordRevision = "r1"
        return m
    }

    private func number(_ pattern: String, in text: String) -> Int? {
        guard let re = try? NSRegularExpression(pattern: pattern),
              let m = re.firstMatch(in: text, range: NSRange(location: 0, length: (text as NSString).length)),
              m.numberOfRanges > 1 else { return nil }
        return Int((text as NSString).substring(with: m.range(at: 1)))
    }

    /// The header, the drawn lines, "N more" and "Show all N" count the same thing: steps.
    func testAnExpandedSavedRunCountsInOneUnit() throws {
        let s = style(.conversation)
        // Saved steps: 14 calls, each with its output (28 records).
        var tools: [CommandemChat.ChatMessage] = []
        for i in 0..<14 {
            tools.append(record("tool_call", i, input: "go test ./internal/pkg\(i)/..."))
            tools.append(record("tool_output", i, text: "exit 0 \u{00B7} ok commandem/internal/pkg\(i) 0.4s"))
        }
        let t = TranscriptDoc.savedInline(tools, head: tools[0].id, tools: true, style: s)
        let text = t.text.string
        let lines = text.split(separator: "\n").map(String.init)
        let calls = lines.filter { $0.hasPrefix("exec") }.count, results = lines.filter { $0.hasPrefix("\u{21B3}") }.count
        XCTAssertEqual(t.counts.total, 14)
        XCTAssertEqual(number(#"(\d+) saved steps"#, in: text), 14, "the header counts steps: \(lines.first ?? "")")
        XCTAssertEqual(number(#"Show all (\d+) in a window"#, in: text), 14, "the reader link counts the same steps: \(lines.last ?? "")")
        XCTAssertEqual(calls, t.counts.shown, "every drawn step is counted as shown")
        XCTAssertEqual(results, calls, "a step is never drawn without its result")
        XCTAssertGreaterThan(calls, 0); XCTAssertLessThan(calls, 14, "the fixture is long enough to leave steps out")
        XCTAssertEqual(number(#"(\d+) more"#, in: text), 14 - calls, "N more is the steps not drawn: \(lines.last ?? "")")
        XCTAssertEqual(t.counts.more, 14 - calls)

        // Saved reasoning: nine one-step records, two of them with a second line of text.
        let reasoning = (0..<9).map { i in
            record("thinking", i, text: i % 4 == 1 ? "Reading part \(i) of the reader\nand its second line" : "Reading part \(i) of the reader")
        }
        let r = TranscriptDoc.savedInline(reasoning, head: reasoning[0].id, tools: false, style: s)
        let rLines = r.text.string.split(separator: "\n").map(String.init)
        let drawn = rLines.filter { $0.hasPrefix("Reading part") }.count
        XCTAssertEqual(number(#"(\d+) steps?"#, in: r.text.string), 9)
        XCTAssertEqual(r.counts.total, 9)
        XCTAssertEqual(drawn, r.counts.shown, "one drawn line per step: \(rLines)")
        XCTAssertEqual(rLines.count - 2, r.counts.shown, "a header, one line per shown step, and the reader link: \(rLines)")
        XCTAssertEqual(number(#"Show all (\d+) in a window"#, in: r.text.string), 9)
        XCTAssertEqual(number(#"(\d+) more"#, in: r.text.string) ?? 0, 9 - drawn)

        // A run with no call record is one step, never zero, and never more shown than there are.
        let orphans = [record("tool_output", 90, text: "exit 0 \u{00B7} ok"), record("tool_output", 91, text: "exit 0 \u{00B7} ok")]
        let o = TranscriptDoc.savedInline(orphans, head: orphans[0].id, tools: true, style: s)
        XCTAssertEqual(o.counts, .init(total: 1, shown: 1))
        XCTAssertNil(number(#"(\d+) more"#, in: o.text.string))
    }

    /// Real stored rows carry toolID (ChatHistoryRows.message copies row.toolID). A render cap must
    /// not count a visible call as a fully shown step while dropping its result from the same run.
    func testSavedToolRecordCapNeverSeparatesAKnownCallFromItsResult() {
        func tool(_ kind: String, _ id: String, _ index: Int) -> CommandemChat.ChatMessage {
            var m = record(kind, index, text: kind == "tool_output" ? "exit 0 · RESULT-\(id)" : "",
                           input: kind == "tool_call" ? "call-\(id)" : "")
            m.toolID = id
            return m
        }
        var rows: [CommandemChat.ChatMessage] = []
        for index in 0..<9 {
            rows.append(tool("tool_call", "p\(index)", index * 2))
            rows.append(tool("tool_output", "p\(index)", index * 2 + 1))
        }
        // Real parallel ordering: calls occupy source slots19/20, their results21/22.
        rows += [tool("tool_call", "A", 18), tool("tool_call", "B", 19),
                 tool("tool_output", "A", 20), tool("tool_output", "B", 21)]
        XCTAssertEqual(rows.count, NoteLookCaps.savedInlineRecords + 2, "INSTRUMENT: the cap is crossed")
        let shown = TranscriptDoc.savedInline(rows, head: rows[0].id, tools: true, style: style(.conversation))
        XCTAssertEqual(shown.counts.total, 11)
        let text = shown.text.string
        var visibleCalls = 0
        for id in (0..<9).map({ "p\($0)" }) + ["A", "B"] {
            let callShown = text.contains("call-\(id)"), resultShown = text.contains("RESULT-\(id)")
            XCTAssertEqual(callShown, resultShown, "step \(id): a known call/result must be shown or omitted together: \(text)")
            if callShown { visibleCalls += 1 }
        }
        XCTAssertGreaterThan(visibleCalls, 0, "INSTRUMENT: actual saved tool steps were drawn")
        XCTAssertEqual(shown.counts.shown, visibleCalls)
        XCTAssertEqual(shown.counts.more, 11 - visibleCalls)
    }

    /// Parallel calls do not finish FIFO. Group the actual stored toolID, rather than assigning every
    /// output to whichever call happened to be the latest record.
    func testSavedToolUnitsAssociateInterleavedResultsWithTheirActualToolID() {
        func tool(_ kind: String, _ id: String, _ index: Int) -> CommandemChat.ChatMessage {
            var m = record(kind, index, text: kind == "tool_output" ? "exit 0 · RESULT-\(id)" : "",
                           input: kind == "tool_call" ? "call-\(id)" : "")
            m.toolID = id
            return m
        }
        let rows = [tool("tool_call", "A", 0), tool("tool_call", "B", 1),
                    tool("tool_output", "A", 2), tool("tool_output", "B", 3)]
        let grouped = TranscriptDoc.savedRunUnits(rows, tools: true)
        XCTAssertEqual(grouped.total, 2)
        XCTAssertEqual(grouped.units.count, 2)
        for id in ["A", "B"] {
            let own = grouped.units.filter { unit in
                unit.entries.contains { entry in
                    if case .call(_, let command) = entry { return command == "call-\(id)" }
                    return false
                }
            }
            guard own.count == 1, let unit = own.first else { XCTFail("one actual unit for call \(id)"); continue }
            let results = unit.entries.compactMap { entry -> String? in
                if case .result(_, _, let text) = entry { return text }
                return nil
            }
            XCTAssertEqual(results, ["RESULT-\(id)"], "call \(id) retains only its actual toolID result")
            XCTAssertEqual(unit.steps, 1)
        }
    }


    func testSavedToolCapKeepsAnUnfinishedCallWhenTheSourceHasNoResultYet() {
        var rows: [CommandemChat.ChatMessage] = []
        for index in 0..<9 {
            var call = record("tool_call", index * 2, input: "call-p\(index)")
            var result = record("tool_output", index * 2 + 1, text: "exit 0 · RESULT-p\(index)")
            call.toolID = "p\(index)"; result.toolID = call.toolID
            rows += [call, result]
        }
        for (index, id) in ["A", "B"].enumerated() {
            var call = record("tool_call", index + 18, input: "call-\(id)")
            call.toolID = id; rows.append(call)
        }
        XCTAssertEqual(rows.count, NoteLookCaps.savedInlineRecords)
        let shown = TranscriptDoc.savedInline(rows, head: rows[0].id, tools: true, style: style(.conversation))
        XCTAssertTrue(shown.text.string.contains("call-A"))
        XCTAssertTrue(shown.text.string.contains("call-B"))
        XCTAssertEqual(shown.counts, .init(total: 11, shown: 11),
                       "a call is not hidden merely because its result does not exist in the source yet")
    }

}
