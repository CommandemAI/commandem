import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor
final class OffNoteOuterCacheTests: XCTestCase {
    /// Call the actual document and representable owner keys. Changing only dark is insufficient
    /// to expose the old outer-key omission: Style's synthesized hash already includes dark.
    /// A delivered status-palette change leaves Style unchanged and must still rebuild solved inks.
    func testOffPaletteConsumersRekeyBothOwnersWhileOrdinaryOffStaysUnchanged() throws {
        let previous = TestPrefsOverride.active
        let suite = "off-note-outer-cache-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        TestPrefsOverride.active = defaults
        defer {
            defaults.removePersistentDomain(forName: suite)
            TestPrefsOverride.active = previous
        }
        defaults.set(StatusPaletteStyle.standard.rawValue, forKey: StatusPalette.styleKey)
        XCTAssertEqual(StatusPalette.style, .standard, "INSTRUMENT: private palette preference delivered")

        let note = try XCTUnwrap(Snapshot.noteLookFixture().first { $0.text.contains("Status: build 41") })
        XCTAssertNotNil(OperatorNoteCard.card(for: note))
        var reported = note
        reported.historical = true; reported.automaticReason = nil
        XCTAssertNotNil(OperatorNoteCard.card(for: reported), "actual replay marker remains a note")
        let thinking = CommandemChat.ChatMessage(role: "thinking", text: "Owned running step")
        let saved = Snapshot.savedActivityFixture()
        let savedThinking = try XCTUnwrap(saved.first { $0.historical && ChatHistoryRows.isHistoricalThinking($0) })
        let savedTool = try XCTUnwrap(saved.first { TranscriptDoc.isSavedToolGroupMember($0) })
        let consumers: [(String, [CommandemChat.ChatMessage])] = [
            ("shipped note", [note]), ("reported saved note", [reported]),
            ("live timeline", [thinking]), ("saved reasoning", [savedThinking]), ("saved tool steps", [savedTool])
        ]
        let ordinary = [CommandemChat.ChatMessage(role: "assistant", text: "Owned ordinary Off reply")]
        var style = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Codex")
        style.apply(look: Snapshot.chatLook(for: .conversation, colour: .off))
        style.colour = .off; style.dark = true; style.noteLook = .shipped; style.thinkLook = .shipped
        func doc(_ rows: [CommandemChat.ChatMessage], _ s: TranscriptDoc.Style) -> Int {
            TranscriptDoc.docKey(rows, style: s, newMarker: nil)
        }
        func host(_ rows: [CommandemChat.ChatMessage], _ s: TranscriptDoc.Style) -> Int {
            TranscriptFragmentHost.key(rows, style: s, expanded: [], expandedRuns: [])
        }
        let darkDoc = consumers.map { doc($0.1, style) }, darkHost = consumers.map { host($0.1, style) }
        let ordinaryDoc = doc(ordinary, style), ordinaryHost = host(ordinary, style)
        let ordinaryFragment = TranscriptDoc.fragmentKey(ordinary[0], style: style)
        var light = style; light.dark = false
        for (i, item) in consumers.enumerated() {
            XCTAssertNotEqual(darkDoc[i], doc(item.1, light), item.0 + ": document appearance")
            XCTAssertNotEqual(darkHost[i], host(item.1, light), item.0 + ": host appearance")
        }

        let paletteBefore = style.paletteKey
        defaults.set(StatusPaletteStyle.colorBlind.rawValue, forKey: StatusPalette.styleKey)
        XCTAssertEqual(StatusPalette.style, .colorBlind, "INSTRUMENT: palette-only transition delivered")
        XCTAssertNotEqual(paletteBefore, style.paletteKey, "INSTRUMENT: solved palette identity changed")
        for (i, item) in consumers.enumerated() {
            XCTAssertNotEqual(darkDoc[i], doc(item.1, style), item.0 + ": document must invalidate static palette inks")
            XCTAssertNotEqual(darkHost[i], host(item.1, style), item.0 + ": host must invalidate static palette inks")
        }
        XCTAssertEqual(ordinaryDoc, doc(ordinary, style), "ordinary Off document keeps its existing cache behavior")
        XCTAssertEqual(ordinaryHost, host(ordinary, style), "ordinary Off host keeps its existing cache behavior")
        XCTAssertEqual(ordinaryFragment, TranscriptDoc.fragmentKey(ordinary[0], style: style),
                       "ordinary Off fragment uses appearance-following system colours")
    }
}
