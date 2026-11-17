import AppKit
import XCTest
@testable import CommandemMenuBar

/// Measures actual native background paint, not a predicted future pill path.
@MainActor
final class NoteKindPillPaintGeometryReceivingTests: XCTestCase {
    private enum Invalid: Error { case fixture, layout, bitmap, controls }
    private let body = "PILLBODY alpha beta gamma delta epsilon zeta eta theta."
    private struct Mounted {
        let storage: NSTextStorage
        let manager: BubbleLayoutManager
        let container: NSTextContainer
        let view: NSTextView
        func origin(_ character: Int) -> CGPoint {
            let glyph = manager.glyphIndexForCharacter(at: character)
            let line = manager.lineFragmentRect(forGlyphAt: glyph, effectiveRange: nil)
            let point = manager.location(forGlyphAt: glyph)
            return CGPoint(x: line.minX + point.x, y: line.minY + point.y)
        }
    }
    private func mount(_ text: NSAttributedString, width: CGFloat) throws -> Mounted {
        let storage = NSTextStorage(attributedString: text)
        let manager = BubbleLayoutManager()
        let container = NSTextContainer(size: NSSize(width: width, height: CGFloat.greatestFiniteMagnitude))
        container.lineFragmentPadding = 0
        storage.addLayoutManager(manager); manager.addTextContainer(container)
        let view = NSTextView(frame: NSRect(x: 0, y: 0, width: width, height: 256), textContainer: container)
        view.textContainerInset = .zero; view.isHorizontallyResizable = false
        container.widthTracksTextView = true
        container.containerSize = NSSize(width: width, height: CGFloat.greatestFiniteMagnitude)
        manager.ensureLayout(for: container)
        guard manager.numberOfGlyphs > 0, manager.usedRect(for: container).height > 0 else { throw Invalid.layout }
        return Mounted(storage: storage, manager: manager, container: container, view: view)
    }
    private func range(_ needle: String, in text: NSAttributedString) throws -> NSRange {
        let value = (text.string as NSString).range(of: needle)
        guard value.location != NSNotFound else { throw Invalid.fixture }
        return value
    }
    private func band(_ title: String, in text: NSAttributedString) throws -> (NSRange, BandDecoration) {
        var found: (NSRange, BandDecoration)?
        text.enumerateAttribute(TranscriptDoc.bandAttr, in: NSRange(location: 0, length: text.length)) { value, range, _ in
            guard let decoration = value as? BandDecoration, decoration.kind == .pill else { return }
            let label = text.attributedSubstring(from: range).string
                .trimmingCharacters(in: .whitespacesAndNewlines.union(.init(charactersIn: "\u{00A0}")))
            if label == title { found = (range, decoration) }
        }
        return try XCTUnwrap(found, "Actual kind/action band missing: \(title)")
    }
    private func isolatedPill(_ text: NSAttributedString, target: NSRange, band: BandDecoration) -> NSAttributedString {
        let isolated = NSMutableAttributedString(attributedString: text)
        let full = NSRange(location: 0, length: isolated.length)
        // These keys paint decoration, not typography. Keep every character,
        // attachment, font and paragraph. Mount equality below witnesses that.
        for key in [TranscriptDoc.bubbleAttr, TranscriptDoc.blockAttr, TranscriptDoc.bandAttr, .backgroundColor] {
            isolated.removeAttribute(key, range: full)
        }
        isolated.addAttribute(TranscriptDoc.bandAttr, value: band, range: target)
        return isolated
    }
    private func paintedHeight(_ mounted: Mounted, width: CGFloat) throws -> CGFloat {
        let scale: CGFloat = 2, height: CGFloat = 256
        let pixelsWide = Int(width * scale), pixelsHigh = Int(height * scale)
        let space = try XCTUnwrap(CGColorSpace(name: CGColorSpace.sRGB))
        let context = try XCTUnwrap(CGContext(data: nil, width: pixelsWide, height: pixelsHigh,
            bitsPerComponent: 8, bytesPerRow: pixelsWide * 4, space: space,
            bitmapInfo: CGImageAlphaInfo.premultipliedLast.rawValue | CGBitmapInfo.byteOrder32Big.rawValue))
        context.clear(CGRect(x: 0, y: 0, width: CGFloat(pixelsWide), height: CGFloat(pixelsHigh)))
        context.translateBy(x: 0, y: height * scale)
        context.scaleBy(x: scale, y: -scale)
        let graphics = NSGraphicsContext(cgContext: context, flipped: true)
        NSGraphicsContext.saveGraphicsState()
        NSGraphicsContext.current = graphics
        mounted.manager.drawBackground(forGlyphRange: NSRange(location: 0, length: mounted.manager.numberOfGlyphs), at: .zero)
        NSGraphicsContext.restoreGraphicsState()
        let bytes = try XCTUnwrap(context.data).assumingMemoryBound(to: UInt8.self)
        var first = pixelsHigh, last = -1, count = 0
        for y in 0..<pixelsHigh { for x in 0..<pixelsWide {
            // Alpha alone measures shape; colour profile and y orientation
            // cannot alter its height. 2/255 rejects zero/rounding noise while
            // preserving the actual0.20 pill's antialiased boundary.
            if bytes[y * context.bytesPerRow + x * 4 + 3] > 2 {
                first = min(first, y); last = max(last, y); count += 1
            }
        } }
        guard last >= first, count > 10 else { throw Invalid.bitmap }
        return CGFloat(last - first + 1) / scale
    }
    private func nominalHeight(_ font: NSFont) -> CGFloat { ceil(font.ascender - font.descender) + 2 }
    private func admits(_ height: CGFloat, expected font: NSFont) -> Bool {
        abs(height - nominalHeight(font)) <= 2
    }
    private func controls(width: CGFloat) throws {
        let expected = NSFont.systemFont(ofSize: 10, weight: .semibold)
        func actual(_ size: CGFloat) throws -> CGFloat {
            let text = NSAttributedString(string: "\u{00A0}note\u{00A0}", attributes: [
                .font: NSFont.systemFont(ofSize: size, weight: .semibold),
                TranscriptDoc.bandAttr: BandDecoration(kind: .pill, color: .systemBlue, alpha: 0.20),
            ])
            return try paintedHeight(mount(text, width: width), width: width)
        }
        let good = try actual(10), oversized = try actual(30), tooSmall = try actual(4)
        print("NOTE_PILL_PAINT_CONTROL width=\(width) good=\(good) oversized=\(oversized) tooSmall=\(tooSmall) nominal=\(nominalHeight(expected))")
        guard admits(good, expected: expected), !admits(oversized, expected: expected), !admits(tooSmall, expected: expected) else {
            XCTFail("INSTRUMENT_INVALID: native10pt healthy pill,30pt oversized and4pt too-short controls must discriminate")
            throw Invalid.controls
        }
    }
    private func fragments(queued: Bool, dark: Bool) throws -> [(String, NSAttributedString)] {
        let address = "codex@77777777-7777-4777-8777-777777777777"
        guard ChatRegistry.shared.runningChat(announceAddress: address) == nil else { throw Invalid.fixture }
        let source = "[operator from @n] " + body
            + "\n\n(To reply to @n only: commandem announce --to @n --yes -- Fixture \"<your reply>\"; its current lane address is " + address + ")"
        let card = try XCTUnwrap(OperatorNoteCard.parse(source))
        let sender = OperatorNoteSender.resolve(card: card, directory: .init(lookupAddress: { _ in nil }))
        guard sender.provider == "codex" else { throw Invalid.fixture }
        var message = CommandemChat.ChatMessage(role: "user", text: ChatAutomaticReason.operatorNote.wirePrefix + source,
                                               automaticReason: .operatorNote)
        message.queued = queued
        var style = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: "Codex")
        style.apply(look: Snapshot.chatLook(for: .conversation, colour: .vivid))
        style.colour = .vivid; style.dark = dark; style.noteLook = .shipped
        let policy = TranscriptDoc.ActionPolicy(canRetry: false, expanded: [message.id], expandedTools: [])
        return [("live", TranscriptDoc.messageFragment(message, style: style, grouped: false, rule: false,
                    answerSteps: nil, policy: policy)),
                ("settled", TranscriptDoc.buildWithRanges([message], style: style, newMarker: nil, policy: policy).text)]
    }

    func testActualKindPillPaintFollowsItsFontWithoutChangingTheThirtyPointHeader() throws {
        let isolation = try ChatTabMenuTestIsolation()
        let priorNote = HarnessLookSwitch.note
        defer { HarnessLookSwitch.note = priorNote; isolation.restore() }
        HarnessLookSwitch.note = .shipped
        for dark in [false, true] {
            let appearance = try XCTUnwrap(NSAppearance(named: dark ? .darkAqua : .aqua))
            var outcome: Result<Void, Error>!
            appearance.performAsCurrentDrawingAppearance {
                outcome = Result {
                    for width: CGFloat in [700, 1100] {
                        try self.controls(width: width)
                        for queued in [false, true] {
                            for (path, text) in try self.fragments(queued: queued, dark: dark) {
                                let (kindRange, actualBand) = try self.band(queued ? "queued" : "note", in: text)
                                let font = try XCTUnwrap(text.attribute(.font, at: kindRange.location, effectiveRange: nil) as? NSFont)
                                XCTAssertEqual(font.pointSize, 10, accuracy: 0.01, "Actual default kind font was delivered")
                                let original = try self.mount(text, width: width)
                                let name = try self.range("@n", in: text)
                                let body = try self.range(self.body, in: text)
                                let attachmentRange = try self.range("\u{FFFC}", in: text)
                                let attachment = try XCTUnwrap(text.attribute(.attachment, at: attachmentRange.location, effectiveRange: nil) as? NoteAvatarAttachment)
                                XCTAssertEqual(attachment.bounds.size, NSSize(width: 30, height: 30))
                                XCTAssertEqual(original.origin(kindRange.location).y, original.origin(name.location).y, accuracy: 1,
                                    "The required one-row header baseline must remain")
                                let glyphs = original.manager.glyphRange(forCharacterRange: attachmentRange, actualCharacterRange: nil)
                                let avatarFrame = original.manager.boundingRect(forGlyphRange: glyphs, in: original.container)
                                let nameFont = try XCTUnwrap(text.attribute(.font, at: name.location, effectiveRange: nil) as? NSFont)
                                XCTAssertEqual(avatarFrame.midY, original.origin(name.location).y - nameFont.capHeight / 2, accuracy: 1.5)
                                XCTAssertEqual(original.origin(body.location).x, original.origin(name.location).x, accuracy: 1,
                                    "Body retains the hanging name edge")
                                if !queued {
                                    let (replyRange, _) = try self.band("Reply", in: text)
                                    XCTAssertEqual(original.origin(replyRange.location).x, original.origin(name.location).x, accuracy: 1,
                                        "Actions retain the hanging name edge")
                                }
                                let seal = ChatHistoryViewport.sealNativeBodyReporting(text)
                                let sealed = try XCTUnwrap(seal.sealed, seal.rejection ?? "")
                                XCTAssertTrue(ChatHistoryViewport.nativeBodyMatches(sealed, text))
                                let stripped = self.isolatedPill(text, target: kindRange, band: actualBand)
                                let painted = try self.mount(stripped, width: width)
                                let a = original.manager.usedRect(for: original.container), b = painted.manager.usedRect(for: painted.container)
                                guard abs(a.width - b.width) <= 0.01, abs(a.height - b.height) <= 0.01,
                                      abs(original.origin(kindRange.location).y - painted.origin(kindRange.location).y) <= 0.01,
                                      abs(original.origin(kindRange.location).x - painted.origin(kindRange.location).x) <= 0.01 else {
                                    XCTFail("INSTRUMENT_INVALID: removing only paint keys changed TextKit layout")
                                    throw Invalid.layout
                                }
                                let actualHeight = try self.paintedHeight(painted, width: width)
                                print("NOTE_KIND_PILL_ACTUAL_PAINT path=\(path) dark=\(dark) width=\(width) queued=\(queued) font=\(font.pointSize) nominal=\(self.nominalHeight(font)) paintedHeight=\(actualHeight) avatar=30 layoutPreserved=true")
                                XCTAssertTrue(self.admits(actualHeight, expected: font),
                                    "Actual kind pill must follow its10pt font with1pt padding per side (±2pt raster/leading), not its30pt neighbouring avatar")
                            }
                        }
                    }
                }
            }
            try outcome.get()
        }
    }
}
