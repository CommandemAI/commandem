import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Zebra striping of long tables: the Plan Table document and a chat transcript table (owner request
/// 2026-11-19). The render test writes PNGs to the directory in ZEBRA_PNG_DIR (when set) so the stripes
/// can be looked at; it also samples pixels so it fails when a stripe is not painted.
@MainActor
final class TableZebraRenderTests: XCTestCase {
    private func missions(_ n: Int) -> [CommandemRoadmapBoard.Mission] {
        (1...n).map { i in
            CommandemRoadmapBoard.Mission(
                project: "P", workingDir: "/tmp/P", missionID: String(format: "m-%08x", i), index: i,
                title: "Mission \(i)", status: "now", note: nil, issue: nil, tasksDone: nil, tasksTotal: nil, due: nil)
        }
    }

    func testPlanTableStripesEveryOtherRowAndSelectionWins() {
        let cards = missions(20)
        let built = PlanTableDoc.build(.init(groups: [.init(label: nil, cards: cards)], selectedID: cards[3].id))
        var fills: [Int: CardDecoration] = [:]
        for (i, c) in cards.enumerated() {
            let r = built.ranges[c.id]!
            if let d = built.text.attribute(DocDecor.cardAttr, at: r.location, effectiveRange: nil) as? CardDecoration {
                fills[i] = d
            }
        }
        // Rows 1, 3, 5... (zero-based odd) are striped; row 3 is selected and carries the accent instead.
        XCTAssertEqual(Set(fills.keys), Set(stride(from: 1, to: 20, by: 2)))
        XCTAssertNotNil(fills[3]?.stroke, "the selected row keeps its accent stroke")
        for (i, d) in fills where i != 3 {
            XCTAssertNil(d.stroke)
            XCTAssertTrue(d.fill === PlanTableDoc.zebraFill)
        }
        XCTAssertGreaterThanOrEqual(PlanTableDoc.zebraAlpha, 0.03)
        XCTAssertLessThanOrEqual(PlanTableDoc.zebraAlpha, 0.05)
    }

    private func transcriptView(dark: Bool, markdown: String) -> NSTextView {
        var s = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Codex")
        s.apply(look: Snapshot.chatLook(for: .conversation, colour: .vivid))
        s.colour = .vivid; s.dark = dark
        let text = TranscriptDoc.buildWithRanges([CommandemChat.ChatMessage(role: "assistant", text: markdown)],
                                                 style: s, newMarker: nil).text
        let storage = NSTextStorage(attributedString: text)
        let layout = BubbleLayoutManager()
        let container = TranscriptBubbleTextContainer(size: NSSize(width: 700, height: CGFloat.greatestFiniteMagnitude))
        container.lineFragmentPadding = 0
        storage.addLayoutManager(layout)
        layout.addTextContainer(container)
        layout.ensureLayout(for: container)
        let h = ceil(layout.usedRect(for: container).height) + 20
        let tv = NSTextView(frame: NSRect(x: 0, y: 0, width: 700, height: h), textContainer: container)
        tv.isEditable = false
        tv.drawsBackground = true
        tv.backgroundColor = dark ? NSColor(srgbRed: 0.04, green: 0.06, blue: 0.12, alpha: 1)
                                  : NSColor(srgbRed: 0.97, green: 0.97, blue: 0.98, alpha: 1)
        tv.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        return tv
    }

    private func luma(_ rep: NSBitmapImageRep, x: Int, y: Int) -> CGFloat {
        guard let c = rep.colorAt(x: x, y: y)?.usingColorSpace(.sRGB) else { return -1 }
        return 0.299 * c.redComponent + 0.587 * c.greenComponent + 0.114 * c.blueComponent
    }

    func testTranscriptTableRendersAlternatingBackgroundsInDarkAndLight() throws {
        var md = "| Item | Note |\n| --- | --- |\n"
        for i in 1...20 { md += "| row\(i) | note \(i) |\n" }
        for dark in [true, false] {
            let tv = transcriptView(dark: dark, markdown: md)
            let rep = try XCTUnwrap(tv.bitmapImageRepForCachingDisplay(in: tv.bounds))
            tv.cacheDisplay(in: tv.bounds, to: rep)
            if let dir = ProcessInfo.processInfo.environment["ZEBRA_PNG_DIR"],
               let png = rep.representation(using: .png, properties: [:]) {
                try png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("transcript-\(dark ? "dark" : "light").png"))
            }
            // Native table cells are separate paragraphs. Sample their padding beside the row label.
            let layout = try XCTUnwrap(tv.layoutManager), tc = try XCTUnwrap(tv.textContainer)
            let ns = tv.string as NSString
            var lumas: [Int: CGFloat] = [:]
            for i in 1...20 {
                let r = ns.range(of: "row\(i)\n")
                guard r.location != NSNotFound else { return XCTFail("row \(i) missing") }
                let label = NSRange(location: r.location, length: r.length - 1)
                let g = layout.glyphRange(forCharacterRange: label, actualCharacterRange: nil)
                let rect = layout.boundingRect(forGlyphRange: g, in: tc)
                let k = CGFloat(rep.pixelsHigh) / tv.bounds.height
                lumas[i] = luma(rep, x: Int((rect.minX - 3) * k), y: Int(rect.midY * k))
            }
            for i in stride(from: 2, through: 20, by: 2) {
                let plain = lumas[i - 1]!, striped = lumas[i]!
                XCTAssertGreaterThan(abs(plain - striped), 0.004, "dark=\(dark) row \(i) differs from row \(i - 1)")
                XCTAssertLessThan(abs(plain - striped), 0.12, "dark=\(dark) row \(i): faint, not a block")
            }
        }
    }

    /// The Plan Table document drawn through the shared decorated layout manager; the PNG is for looking at.
    func testPlanTablePaintsStripes() throws {
        for dark in [true, false] {
            let cards = missions(20)
            let built = PlanTableDoc.build(.init(groups: [.init(label: nil, cards: cards)], selectedID: nil))
            let storage = NSTextStorage(attributedString: built.text)
            let layout = DecoratedLayoutManager()
            let container = NSTextContainer(size: NSSize(width: 700, height: CGFloat.greatestFiniteMagnitude))
            container.lineFragmentPadding = 0
            storage.addLayoutManager(layout)
            layout.addTextContainer(container)
            layout.ensureLayout(for: container)
            let h = ceil(layout.usedRect(for: container).height) + 12
            let tv = NSTextView(frame: NSRect(x: 0, y: 0, width: 700, height: h), textContainer: container)
            tv.isEditable = false
            tv.drawsBackground = true
            tv.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
            tv.backgroundColor = dark ? NSColor(srgbRed: 0.04, green: 0.06, blue: 0.12, alpha: 1)
                                      : NSColor(srgbRed: 0.97, green: 0.97, blue: 0.98, alpha: 1)
            // A real (offscreen) window carries the appearance the way the app's window does.
            let window = NSWindow(contentRect: tv.frame, styleMask: [.borderless], backing: .buffered, defer: false)
            window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
            window.contentView = tv
            defer { window.contentView = nil }
            let rep = try XCTUnwrap(tv.bitmapImageRepForCachingDisplay(in: tv.bounds))
            tv.effectiveAppearance.performAsCurrentDrawingAppearance { tv.cacheDisplay(in: tv.bounds, to: rep) }
            if let dir = ProcessInfo.processInfo.environment["ZEBRA_PNG_DIR"],
               let png = rep.representation(using: .png, properties: [:]) {
                try png.write(to: URL(fileURLWithPath: dir).appendingPathComponent("plan-table-\(dark ? "dark" : "light").png"))
            }
            let k = CGFloat(rep.pixelsHigh) / tv.bounds.height
            var lumas: [Int: CGFloat] = [:]
            for (i, c) in cards.enumerated() {
                let g = layout.glyphRange(forCharacterRange: built.ranges[c.id]!, actualCharacterRange: nil)
                let rect = layout.boundingRect(forGlyphRange: g, in: container)
                lumas[i] = luma(rep, x: Int(500 * k), y: Int(rect.midY * k))
            }
            for i in stride(from: 1, to: 20, by: 2) {
                XCTAssertGreaterThan(abs(lumas[i]! - lumas[i - 1]!), 0.004, "dark=\(dark) row \(i)")
                XCTAssertLessThan(abs(lumas[i]! - lumas[i - 1]!), 0.12, "dark=\(dark) row \(i)")
            }
        }
    }
}
