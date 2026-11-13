import AppKit
import XCTest
@testable import CommandemMenuBar

/// Receiving controls for the unreadable Off-light notes in the actual E cohort.
@MainActor
final class OffNoteReadabilityTests: XCTestCase {
    private var previousDefaults: UserDefaults?
    private var previousNote = HarnessLookSwitch.note
    private var previousNotes = HarnessLookSwitch.expandAllNotes
    private var suite = ""

    override func setUp() {
        super.setUp()
        previousDefaults = TestPrefsOverride.active
        previousNote = HarnessLookSwitch.note
        previousNotes = HarnessLookSwitch.expandAllNotes
        suite = "off-note-readability-" + UUID().uuidString
        TestPrefsOverride.active = ScratchDefaults(suiteName: suite)
        XCTAssertNotNil(TestPrefsOverride.active)
        HarnessLookSwitch.note = .shipped
        HarnessLookSwitch.expandAllNotes = false
    }

    override func tearDown() {
        TestPrefsOverride.active?.removePersistentDomain(forName: suite)
        TestPrefsOverride.active = previousDefaults
        HarnessLookSwitch.note = previousNote
        HarnessLookSwitch.expandAllNotes = previousNotes
        super.tearDown()
    }

    private func style(dark: Bool, colour: ChatColourLevel = .off,
                       preset: ChatStylePreset = .conversation) -> TranscriptDoc.Style {
        var s = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Codex")
        s.apply(look: Snapshot.chatLook(for: preset, colour: colour))
        s.dark = dark; s.colour = colour
        return s
    }

    private func fragment(_ message: CommandemChat.ChatMessage, _ s: TranscriptDoc.Style) -> NSAttributedString {
        TranscriptDoc.messageFragment(message, style: s, grouped: false, rule: false, answerSteps: nil, policy: nil)
    }

    private func fixture(containing needle: String) throws -> CommandemChat.ChatMessage {
        let m = try XCTUnwrap(Snapshot.noteLookFixture().first { $0.text.contains(needle) })
        XCTAssertNotNil(OperatorNoteCard.card(for: m), "INSTRUMENT: actual cohort operator note")
        return m
    }

    /// Compute the background actually drawn behind this run, including its retained card and pill.
    /// Do not substitute a newly solved palette ink: the attributed run is what the native renderer uses.
    private func assertReadable(_ needle: String, in text: NSAttributedString, style s: TranscriptDoc.Style,
                                file: StaticString = #filePath, line: UInt = #line) throws {
        let r = (text.string as NSString).range(of: needle)
        XCTAssertNotEqual(r.location, NSNotFound, "INSTRUMENT: missing " + needle, file: file, line: line)
        guard r.location != NSNotFound else { return }
        let ink = try XCTUnwrap(text.attribute(.foregroundColor, at: r.location, effectiveRange: nil) as? NSColor,
                                file: file, line: line)
        // NoteLookFixtureView's actual pane backing (the reviewed PNGs), not the palette's
        // conservative solver background. This is composition math, not fixture recolouring.
        var fill = s.dark ? NSColor(srgbRed: 0.137, green: 0.141, blue: 0.157, alpha: 1) : NSColor.white
        if let bubble = text.attribute(TranscriptDoc.bubbleAttr, at: r.location, effectiveRange: nil) as? BubbleDecoration {
            XCTAssertTrue(bubble.treatment == .accentCard || bubble.treatment == .accentLine,
                          "INSTRUMENT: shipped note decoration", file: file, line: line)
            fill = TranscriptContrast.blend(bubble.fill, over: fill,
                alpha: bubble.treatment == .accentCard ? TranscriptRowLook.stripeAlpha : 0.05)
        } else {
            XCTFail("INSTRUMENT: note decoration missing", file: file, line: line)
        }
        if let pill = text.attribute(TranscriptDoc.bandAttr, at: r.location, effectiveRange: nil) as? BandDecoration {
            fill = TranscriptContrast.blend(pill.color, over: fill, alpha: pill.alpha)
        }
        XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(ink, fill), 4.5,
            "\(needle), \(s.colour), dark=\(s.dark): retained native ink must read against its actual fill; ink=\(TranscriptContrast.rgb(ink)) fill=\(TranscriptContrast.rgb(fill))",
            file: file, line: line)
    }

    private func statusTransition(firstDark: Bool, colour: ChatColourLevel = .off) throws {
        let m = try fixture(containing: "Status: build 41")
        for dark in [firstDark, !firstDark] {
            let s = style(dark: dark, colour: colour)
            try assertReadable("Build 41 is green", in: fragment(m, s), style: s)
        }
    }

    private func actionTransition(firstDark: Bool, colour: ChatColourLevel = .off) throws {
        let m = try fixture(containing: "The release train leaves")
        for dark in [firstDark, !firstDark] {
            let s = style(dark: dark, colour: colour), text = fragment(m, s)
            for (title, action) in [("Reply", "notereply"), ("Copy reply command", "notecopy")] {
                let r = (text.string as NSString).range(of: title)
                XCTAssertNotEqual(r.location, NSNotFound)
                guard r.location != NSNotFound else { continue }
                let link = try XCTUnwrap(text.attribute(.link, at: r.location, effectiveRange: nil) as? URL)
                XCTAssertEqual(link.host, action, "INSTRUMENT: actual receiving action")
                try assertReadable(title, in: text, style: s)
            }
        }
    }

    func testOffStatusRemainsReadableFromDarkToLight() throws { try statusTransition(firstDark: true) }
    func testOffStatusRemainsReadableFromLightToDark() throws { try statusTransition(firstDark: false) }
    func testOffReplyAndCopyRemainReadableFromDarkToLight() throws { try actionTransition(firstDark: true) }
    func testOffReplyAndCopyRemainReadableFromLightToDark() throws { try actionTransition(firstDark: false) }

    /// Opposed control: the normal colour route already carries appearance in its fragment identity.
    func testVividStatusReplyAndCopyRemainReadableAcrossAppearances() throws {
        try statusTransition(firstDark: true, colour: .vivid)
        try actionTransition(firstDark: true, colour: .vivid)
    }

    /// Use the real cohort status strings and native glyph layout, without mounting or activating a window.
    /// The Expand glyph must share the single banner line and retain its actual fold receiver.
    func testPageStatusHasOneNativeLineWithReachableExpandAt640Points() throws {
        for dark in [true, false] {
            for needle in ["Status: build 41", "Status: review of the journal"] {
                let m = try fixture(containing: needle)
                let text = fragment(m, style(dark: dark, colour: .vivid, preset: .page))
                let expand = (text.string as NSString).range(of: "Expand")
                XCTAssertNotEqual(expand.location, NSNotFound)
                guard expand.location != NSNotFound else { continue }
                let link = try XCTUnwrap(text.attribute(.link, at: expand.location, effectiveRange: nil) as? URL)
                XCTAssertEqual(link.host, "fold")
                let storage = NSTextStorage(attributedString: text)
                let layout = NSLayoutManager()
                let container = NSTextContainer(size: NSSize(width: 640, height: CGFloat.greatestFiniteMagnitude))
                container.lineFragmentPadding = 0
                storage.addLayoutManager(layout); layout.addTextContainer(container)
                layout.ensureLayout(for: container)
                let contentLength = (text.string.trimmingCharacters(in: .newlines) as NSString).length
                let glyphs = layout.glyphRange(forCharacterRange: NSRange(location: 0, length: contentLength), actualCharacterRange: nil)
                var lines = 0
                layout.enumerateLineFragments(forGlyphRange: glyphs) { _, _, _, _, _ in lines += 1 }
                XCTAssertEqual(lines, 1, "\(needle), dark=\(dark): collapsed status is one quiet line, including Expand")
                let expandGlyphs = layout.glyphRange(forCharacterRange: expand, actualCharacterRange: nil)
                let rect = layout.boundingRect(forGlyphRange: expandGlyphs, in: container)
                XCTAssertGreaterThan(rect.width, 0)
                XCTAssertGreaterThan(rect.height, 0)
                XCTAssertGreaterThanOrEqual(rect.minX, 0)
                XCTAssertLessThanOrEqual(rect.maxX, container.size.width)
                let point = NSPoint(x: rect.midX, y: rect.midY)
                var fraction: CGFloat = 0
                let hit = layout.glyphIndex(for: point, in: container, fractionOfDistanceThroughGlyph: &fraction)
                let character = layout.characterIndexForGlyph(at: hit)
                XCTAssertEqual(text.attribute(.link, at: character, effectiveRange: nil) as? URL, link,
                               "native glyph hit reaches the full Expand receiver")
            }
        }
    }
}
