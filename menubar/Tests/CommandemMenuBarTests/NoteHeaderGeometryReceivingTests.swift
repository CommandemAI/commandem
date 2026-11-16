import AppKit
import XCTest
@testable import CommandemMenuBar

/// Existing-API draft. Measures real avatar pixels and real document TextKit
/// positions; it never references the future provider paint/context helpers.
@MainActor
final class NoteHeaderGeometryReceivingTests: XCTestCase {
    private enum Invalid: Error { case image, controls, text, layout, attachment }
    private struct AvatarMetrics { let ink: CGRect; let side: CGFloat }
    private struct Layout {
        let storage: NSTextStorage
        let manager: BubbleLayoutManager
        let container: NSTextContainer
        let textView: NSTextView
        func origin(at character: Int) -> CGPoint {
            let glyph = manager.glyphIndexForCharacter(at: character)
            let line = manager.lineFragmentRect(forGlyphAt: glyph, effectiveRange: nil)
            let point = manager.location(forGlyphAt: glyph)
            return CGPoint(x: line.minX + point.x, y: line.minY + point.y)
        }
    }
    private func metrics(_ image: NSImage, dark: Bool) throws -> AvatarMetrics {
        let bitmap = try XCTUnwrap(NSBitmapImageRep(data: try XCTUnwrap(image.tiffRepresentation)))
        guard bitmap.pixelsWide > 0, bitmap.pixelsWide <= 256, bitmap.pixelsHigh > 0,
              bitmap.pixelsHigh <= 256, image.size == NSSize(width: 30, height: 30) else { throw Invalid.image }
        let ground: CGFloat = dark ? 0.30 : 0.80
        var bounds: CGRect?
        for y in 0..<bitmap.pixelsHigh { for x in 0..<bitmap.pixelsWide {
            guard let color = bitmap.colorAt(x: x, y: y)?.usingColorSpace(.sRGB), color.alphaComponent > 0.995 else { continue }
            let c = TranscriptContrast.rgb(color)
            let distance = max(abs(c.r - ground), max(abs(c.g - ground), abs(c.b - ground)))
            guard distance > 0.15 else { continue }
            let point = CGRect(x: CGFloat(x) * 30 / CGFloat(bitmap.pixelsWide),
                               y: CGFloat(y) * 30 / CGFloat(bitmap.pixelsHigh),
                               width: 30 / CGFloat(bitmap.pixelsWide), height: 30 / CGFloat(bitmap.pixelsHigh))
            bounds = bounds.map { $0.union(point) } ?? point
        } }
        guard let bounds, !bounds.isEmpty else { throw Invalid.image }
        return AvatarMetrics(ink: bounds, side: 30)
    }
    private func admitted(_ value: AvatarMetrics) -> Bool {
        let fraction = max(value.ink.width, value.ink.height) / value.side
        return (0.56...0.64).contains(fraction)
            && abs(value.ink.midX - value.side / 2) <= 0.75
            && abs(value.ink.midY - value.side / 2) <= 0.75
    }
    private func referenceAvatar(side: CGFloat, shift: CGFloat = 0, dark: Bool) -> NSImage {
        NSImage(size: NSSize(width: 30, height: 30), flipped: false) { rect in
            NSColor(white: dark ? 0.30 : 0.80, alpha: 1).setFill()
            NSBezierPath(ovalIn: rect.insetBy(dx: 1.2, dy: 1.2)).fill()
            (dark ? NSColor.white : NSColor(white: 0.15, alpha: 1)).setFill()
            NSRect(x: (30 - side) / 2 + shift, y: (30 - side) / 2, width: side, height: side).fill()
            return true
        }
    }
    func testThirtyPointProviderAvatarHasCenteredApproximatelySixtyPercentGlyph() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        for dark in [false, true] {
            guard try admitted(metrics(referenceAvatar(side: 18, dark: dark), dark: dark)),
                  try !admitted(metrics(referenceAvatar(side: 12, dark: dark), dark: dark)),
                  try !admitted(metrics(referenceAvatar(side: 18, shift: 3, dark: dark), dark: dark)) else {
                XCTFail("INSTRUMENT_INVALID: centered60%, small40% and shifted controls must discriminate")
                throw Invalid.controls
            }
            let appearance = try XCTUnwrap(NSAppearance(named: dark ? .darkAqua : .aqua))
            var result: Result<Void, Error>!
            appearance.performAsCurrentDrawingAppearance {
                result = Result {
                    for provider in ["claude", "gemini"] {
                        let image = OperatorNoteAvatar.image(for: OperatorNoteSender(provider: provider), px: 30, dark: dark)
                        let actual = try self.metrics(image, dark: dark)
                        let fraction = max(actual.ink.width, actual.ink.height) / actual.side
                        print("NOTE_HEADER_AVATAR provider=\(provider) dark=\(dark) ink=\(actual.ink) fraction=\(fraction)")
                        XCTAssertTrue(self.admitted(actual), "30pt avatar must contain centered ~18pt optical glyph, not only an enlarged empty disc")
                    }
                }
            }
            try result.get()
        }
    }
    private func layout(_ text: NSAttributedString, width: CGFloat) throws -> Layout {
        let storage = NSTextStorage(attributedString: text)
        let manager = BubbleLayoutManager()
        let container = NSTextContainer(size: NSSize(width: width, height: CGFloat.greatestFiniteMagnitude))
        container.lineFragmentPadding = 0
        storage.addLayoutManager(manager); manager.addTextContainer(container)
        let textView = NSTextView(frame: NSRect(x: 0, y: 0, width: width, height: 1200), textContainer: container)
        textView.textContainerInset = .zero
        textView.isHorizontallyResizable = false
        container.widthTracksTextView = true
        container.containerSize = NSSize(width: width, height: CGFloat.greatestFiniteMagnitude)
        manager.ensureLayout(for: container)
        guard manager.numberOfGlyphs > 0, manager.usedRect(for: container).height > 0 else { throw Invalid.layout }
        return Layout(storage: storage, manager: manager, container: container, textView: textView)
    }
    private func range(_ needle: String, in text: NSAttributedString) throws -> NSRange {
        let result = (text.string as NSString).range(of: needle)
        guard result.location != NSNotFound else { throw Invalid.text }
        return result
    }
    private func shareEdge(_ positions: [CGFloat]) -> Bool {
        guard let first = positions.first else { return false }
        return positions.allSatisfy { abs($0 - first) <= 1 }
    }
    private func controls(width: CGFloat) throws {
        let good = NSMutableAttributedString(string: "HEADER\nBODY\nACTION", attributes: [.font: NSFont.systemFont(ofSize: 14)])
        let aligned = NSMutableParagraphStyle(); aligned.firstLineHeadIndent = 48; aligned.headIndent = 48
        good.addAttribute(.paragraphStyle, value: aligned, range: NSRange(location: 0, length: good.length))
        let bad = NSMutableAttributedString(attributedString: good)
        let shifted = aligned.mutableCopy() as! NSMutableParagraphStyle
        shifted.firstLineHeadIndent = 12; shifted.headIndent = 12
        bad.addAttribute(.paragraphStyle, value: shifted,
                         range: (bad.string as NSString).paragraphRange(for: try range("BODY", in: bad)))
        let a = try layout(good, width: width), b = try layout(bad, width: width)
        let positions = try ["HEADER", "BODY", "ACTION"].map { a.origin(at: try range($0, in: good).location).x }
        let opposite = try ["HEADER", "BODY", "ACTION"].map { b.origin(at: try range($0, in: bad).location).x }
        guard shareEdge(positions), !shareEdge(opposite) else {
            XCTFail("INSTRUMENT_INVALID: actual TextKit aligned and shifted controls must discriminate")
            throw Invalid.controls
        }
    }
    func testIndependentGeometryControlsDiscriminateAtBothWidthsAndAppearances() throws {
        for dark in [false, true] {
            XCTAssertTrue(try admitted(metrics(referenceAvatar(side: 18, dark: dark), dark: dark)))
            XCTAssertFalse(try admitted(metrics(referenceAvatar(side: 12, dark: dark), dark: dark)))
            XCTAssertFalse(try admitted(metrics(referenceAvatar(side: 18, shift: 3, dark: dark), dark: dark)))
            let appearance = try XCTUnwrap(NSAppearance(named: dark ? .darkAqua : .aqua))
            var result: Result<Void, Error>!
            appearance.performAsCurrentDrawingAppearance {
                result = Result { for width: CGFloat in [260, 560] { try self.controls(width: width) } }
            }
            try result.get()
        }
    }

    private let body = "BODYEDGESENTINEL alpha beta gamma delta epsilon zeta eta theta iota kappa lambda mu nu xi omicron pi rho sigma tau upsilon phi chi psi omega with a second group of wrapping words for the narrow card."
    private func fragment(queued: Bool, dark: Bool) throws -> NSAttributedString {
        let address = "gemini@11111111-1111-4111-8111-111111111111"
        let source = "[operator from @layout-fixture] " + body
            + "\n\n(To reply to @layout-fixture only: commandem announce --to @layout-fixture --yes -- Fixture \"<your reply>\"; its current lane address is " + address + ")"
        let card = try XCTUnwrap(OperatorNoteCard.parse(source))
        var message = CommandemChat.ChatMessage(role: "user", text: ChatAutomaticReason.operatorNote.wirePrefix + source,
                                               automaticReason: .operatorNote)
        message.queued = queued
        var style = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Gemini")
        style.apply(look: Snapshot.chatLook(for: .conversation, colour: .vivid))
        style.colour = .vivid; style.dark = dark; style.noteLook = .shipped
        return TranscriptDoc.operatorNoteFragment(card, m: message, style: style, grouped: false, expanded: true,
                                                   now: message.timestamp.addingTimeInterval(60))
    }
    private func outerBandStart(_ needle: String, text: NSAttributedString) throws -> Int {
        let hit = try range(needle, in: text)
        var effective = NSRange()
        guard text.attribute(TranscriptDoc.bandAttr, at: hit.location, effectiveRange: &effective) is BandDecoration,
              effective.location != NSNotFound, effective.length > 0 else { throw Invalid.text }
        return effective.location
    }
    func testNoteAndQueuedCardsKeepHeaderBodyAndActionsOnOneHangingEdgeAtBothWidths() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        let prior = HarnessLookSwitch.note
        defer { HarnessLookSwitch.note = prior }
        for dark in [false, true] { for width: CGFloat in [260, 560] {
            let appearance = try XCTUnwrap(NSAppearance(named: dark ? .darkAqua : .aqua))
            var result: Result<Void, Error>!
            appearance.performAsCurrentDrawingAppearance {
                result = Result {
                    try self.controls(width: width)
                    for queued in [false, true] {
                        let text = try self.fragment(queued: queued, dark: dark)
                        let layout = try self.layout(text, width: width)
                        let name = try self.range("@layout-fixture", in: text)
                        let body = try self.range(self.body, in: text)
                        let avatarRange = try self.range("\u{FFFC}", in: text)
                        let avatar = try XCTUnwrap(text.attribute(.attachment, at: avatarRange.location, effectiveRange: nil) as? NoteAvatarAttachment)
                        XCTAssertEqual(avatar.bounds.size, NSSize(width: 30, height: 30))
                        let nameX = layout.origin(at: name.location).x
                        let avatarX = layout.origin(at: avatarRange.location).x
                        let kindX = layout.origin(at: try self.outerBandStart(queued ? "queued" : "note", text: text)).x
                        var positions = [nameX, kindX, layout.origin(at: body.location).x]
                        let bodyGlyphs = layout.manager.glyphRange(forCharacterRange: body, actualCharacterRange: nil)
                        var bodyLines = 0
                        layout.manager.enumerateLineFragments(forGlyphRange: bodyGlyphs) { _, _, _, glyphs, _ in
                            let first = max(glyphs.location, bodyGlyphs.location)
                            let character = layout.manager.characterIndexForGlyph(at: first)
                            positions.append(layout.origin(at: character).x)
                            bodyLines += 1
                        }
                        if width == 260 { XCTAssertGreaterThan(bodyLines, 1, "narrow receiver must actually wrap") }
                        if queued {
                            XCTAssertEqual((text.string as NSString).range(of: "Copy reply command").location, NSNotFound)
                            XCTAssertEqual((text.string as NSString).range(of: "Reply").location, NSNotFound)
                        } else {
                            let reply = layout.origin(at: try self.outerBandStart("Reply", text: text))
                            let copy = layout.origin(at: try self.outerBandStart("Copy reply command", text: text))
                            positions.append(reply.x)
                            XCTAssertGreaterThan(copy.x, reply.x, "parallel actions retain their reading order")
                            XCTAssertEqual(copy.y, reply.y, accuracy: 1, "parallel actions share one action row")
                        }
                        print("NOTE_HEADER_EDGE dark=\(dark) width=\(width) queued=\(queued) avatarX=\(avatarX) nameX=\(nameX) positions=\(positions)")
                        XCTAssertGreaterThanOrEqual(nameX - avatarX - 30, 4, "header must reserve a visible avatar/text gap")
                        XCTAssertTrue(self.shareEdge(positions), "header text, kind/time paragraph, wrapped body and action-row leading edge must hang together")
                    }
                }
            }
            try result.get()
        } }
    }
}
