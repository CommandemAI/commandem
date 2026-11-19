import AppKit
import CryptoKit
import Darwin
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
        /// Ask TextKit for the actual attachment glyph's display rectangle.
        /// Its location is not the neighbouring text glyph's baseline.
        func attachmentFrame(at character: Int) -> CGRect {
            let glyphs = manager.glyphRange(forCharacterRange:
                NSRange(location: character, length: 1), actualCharacterRange: nil)
            return manager.boundingRect(forGlyphRange: glyphs, in: container)
        }
    }
    private func metrics(_ image: NSImage, dark: Bool, excludingProviderRing: Bool = false) throws -> AvatarMetrics {
        let bitmap = try XCTUnwrap(NSBitmapImageRep(data: try XCTUnwrap(image.tiffRepresentation)))
        guard bitmap.pixelsWide > 0, bitmap.pixelsWide <= 256, bitmap.pixelsHigh > 0,
              bitmap.pixelsHigh <= 256, image.size == NSSize(width: 30, height: 30) else { throw Invalid.image }
        // Honor the raster's ICC profile once. NSBitmapImageRep.colorAt
        // incorrectly tags these sRGB bytes as Generic RGB on this SDK.
        let pixels = try ProviderRasterReceivingPixels.decode(try XCTUnwrap(bitmap.cgImage))
        let ground: CGFloat = dark ? 0.30 : 0.80
        var bounds: CGRect?
        for y in 0..<pixels.height { for x in 0..<pixels.width {
            // Decoration is not optical glyph ink. Gemini's 30pt ring has
            // inner radius11.7 (15 - 1.2 - 2.1). A fixed11.2pt central
            // circle leaves a0.5pt AA margin even at the coarsest30px raster.
            // It preserves the18pt glyph's full horizontal/vertical extent.
            if excludingProviderRing {
                let dx = (CGFloat(x) + 0.5) * 30 / CGFloat(pixels.width) - 15
                let dy = (CGFloat(y) + 0.5) * 30 / CGFloat(pixels.height) - 15
                guard dx * dx + dy * dy <= 11.2 * 11.2 else { continue }
            }
            let c = pixels.rgba(x, y)
            guard c.a > 0.995 else { continue }
            let distance = max(abs(c.r - ground), max(abs(c.g - ground), abs(c.b - ground)))
            guard distance > 0.15 else { continue }
            let point = CGRect(x: CGFloat(x) * 30 / CGFloat(pixels.width),
                               y: CGFloat(y) * 30 / CGFloat(pixels.height),
                               width: 30 / CGFloat(pixels.width), height: 30 / CGFloat(pixels.height))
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
    private func referenceAvatar(side: CGFloat, shift: CGFloat = 0, dark: Bool, providerRing: Bool = false) -> NSImage {
        NSImage(size: NSSize(width: 30, height: 30), flipped: false) { rect in
            NSColor(white: dark ? 0.30 : 0.80, alpha: 1).setFill()
            NSBezierPath(ovalIn: rect.insetBy(dx: 1.2, dy: 1.2)).fill()
            if providerRing {
                // Every known geometry control carries the same real ring;
                // the fixed aperture excludes the real centre glyph only.
                NSGraphicsContext.saveGraphicsState()
                let outside = NSBezierPath(rect: rect)
                outside.appendOval(in: rect.insetBy(dx: 3.8, dy: 3.8))
                outside.windingRule = .evenOdd
                outside.addClip()
                OperatorNoteAvatar.image(for: OperatorNoteSender(provider: "gemini"),
                    px: 30, dark: dark, level: .vivid).draw(in: rect)
                NSGraphicsContext.restoreGraphicsState()
            }
            (dark ? NSColor.white : NSColor(white: 0.15, alpha: 1)).setFill()
            NSRect(x: (30 - side) / 2 + shift, y: (30 - side) / 2, width: side, height: side).fill()
            return true
        }
    }
    private func ringedOpticalControls(dark: Bool) throws {
        func accepts(_ side: CGFloat, shift: CGFloat = 0) -> Bool {
            let image = referenceAvatar(side: side, shift: shift, dark: dark, providerRing: true)
            guard let value = try? metrics(image, dark: dark, excludingProviderRing: true) else { return false }
            return admitted(value)
        }
        guard accepts(18), !accepts(12), !accepts(18, shift: 3), !accepts(24), !accepts(0) else {
            XCTFail("INSTRUMENT_INVALID: ringed18pt good,12pt small,+3pt shifted,24pt oversized and ring-only controls must discriminate")
            throw Invalid.controls
        }
    }
    func testThirtyPointProviderAvatarHasCenteredApproximatelySixtyPercentGlyph() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        for dark in [false, true] {
            try ringedOpticalControls(dark: dark)
            let appearance = try XCTUnwrap(NSAppearance(named: dark ? .darkAqua : .aqua))
            var result: Result<Void, Error>!
            appearance.performAsCurrentDrawingAppearance {
                result = Result {
                    for provider in ["claude", "codex", "gemini", "antigravity", "copilot"] {
                        let image = OperatorNoteAvatar.image(for: OperatorNoteSender(provider: provider), px: 30, dark: dark)
                        let raw = try self.metrics(image, dark: dark)
                        let actual = try self.metrics(image, dark: dark, excludingProviderRing: provider == "gemini")
                        if provider == "gemini" {
                            print("NOTE_HEADER_RING_PORT dark=\(dark) raw_ink=\(raw.ink) glyph_ink=\(actual.ink) fixed_aperture_radius=11.2")
                        }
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
            try ringedOpticalControls(dark: dark)
            let appearance = try XCTUnwrap(NSAppearance(named: dark ? .darkAqua : .aqua))
            var result: Result<Void, Error>!
            appearance.performAsCurrentDrawingAppearance {
                result = Result { for width: CGFloat in [260, 560] { try self.controls(width: width) } }
            }
            try result.get()
        }
    }

    private func attachmentAlignmentControls(width: CGFloat, dark: Bool) throws {
        let font = NSFont.systemFont(ofSize: 12, weight: .semibold)
        let paragraph = NSMutableParagraphStyle()
        paragraph.firstLineHeadIndent = 12; paragraph.headIndent = 48
        paragraph.tabStops = [NSTextTab(textAlignment: .left, location: 48, options: [:])]
        func actual(_ shift: CGFloat, side: CGFloat = 30) throws -> (frame: CGRect, cap: CGFloat, legacy: CGFloat, physical: NSSize) {
            let attachment = NoteAvatarAttachment(image: referenceAvatar(side: 18, dark: dark),
                side: side, baseline: (font.capHeight - side) / 2 + shift)
            let text = NSMutableAttributedString(attachment: attachment)
            text.addAttribute(.paragraphStyle, value: paragraph, range: NSRange(location: 0, length: 1))
            text.append(NSAttributedString(string: "\tHEADER", attributes: [.font: font, .paragraphStyle: paragraph]))
            let mounted = try layout(text, width: width)
            let name = try range("HEADER", in: text)
            let frame = mounted.attachmentFrame(at: 0)
            let cap = mounted.origin(at: name.location).y - font.capHeight / 2
            let legacy = mounted.origin(at: 0).y - attachment.bounds.midY
            return (frame, cap, legacy, attachment.bounds.size)
        }
        let good = try actual(0), shifted = try actual(6), oversized = try actual(0, side: 36)
        print("NOTE_ATTACHMENT_CONTROL width=\(width) dark=\(dark) good_frame=\(good.frame) good_cap=\(good.cap) shifted_frame=\(shifted.frame) shifted_cap=\(shifted.cap) legacy_good_center=\(good.legacy)")
        print("NOTE_ATTACHMENT_SIZE_CONTROL good_physical=\(good.physical) shifted_physical=\(shifted.physical) oversized_physical=\(oversized.physical) oversized_frame=\(oversized.frame)")
        guard good.physical == NSSize(width: 30, height: 30),
              shifted.physical == NSSize(width: 30, height: 30),
              oversized.physical != NSSize(width: 30, height: 30),
              oversized.frame.width > good.frame.width + 4,
              abs(good.frame.midY - good.cap) <= 1.5,
              abs(shifted.frame.midY - shifted.cap) >= 4.5,
              abs(good.legacy - good.cap) > 1.5 else {
            XCTFail("INSTRUMENT_INVALID: actual typed attachment good/shifted controls must discriminate; glyph location cannot be treated as common baseline")
            throw Invalid.controls
        }
    }

    func testTypedAttachmentBaselineReceiverAcceptsCenteredAndRejectsShiftedActualLayout() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        for dark in [false, true] {
            let appearance = try XCTUnwrap(NSAppearance(named: dark ? .darkAqua : .aqua))
            var result: Result<Void, Error>!
            appearance.performAsCurrentDrawingAppearance {
                result = Result { for width: CGFloat in [260, 560] {
                    try self.attachmentAlignmentControls(width: width, dark: dark)
                } }
            }
            try result.get()
        }
    }

    func testHeaderFlowControlsDistinguishInlineAndForcedSecondRow() throws {
        let attrs: [NSAttributedString.Key: Any] = [.font: NSFont.systemFont(ofSize: 12)]
        let inline = NSAttributedString(string: "NAME  KIND", attributes: attrs)
        let forced = NSAttributedString(string: "NAME\nKIND", attributes: attrs)
        let a = try layout(inline, width: 560), b = try layout(forced, width: 560)
        let an = a.origin(at: try range("NAME", in: inline).location)
        let ak = a.origin(at: try range("KIND", in: inline).location)
        let bn = b.origin(at: try range("NAME", in: forced).location)
        let bk = b.origin(at: try range("KIND", in: forced).location)
        guard abs(ak.y - an.y) <= 1, ak.x > an.x, bk.y > bn.y + 1 else {
            XCTFail("INSTRUMENT_INVALID: same-row receiver must reject a forced second row")
            throw Invalid.controls
        }
    }

    private let body = "BODYEDGESENTINEL alpha beta gamma delta epsilon zeta eta theta iota kappa lambda mu nu xi omicron pi rho sigma tau upsilon phi chi psi omega with a second group of wrapping words for the narrow card."
    private func fragments(queued: Bool, dark: Bool, handle: String,
                           provider: String) throws -> [(String, NSAttributedString)] {
        let address = provider + "@11111111-1111-4111-8111-111111111111"
        guard ChatRegistry.shared.runningChat(announceAddress: address) == nil else {
            XCTFail("INSTRUMENT_INVALID: synthetic sender address collides with a registered chat")
            throw Invalid.controls
        }
        let source = "[operator from " + handle + "] " + body
            + "\n\n(To reply to @layout-fixture only: commandem announce --to @layout-fixture --yes -- Fixture \"<your reply>\"; its current lane address is " + address + ")"
        let card = try XCTUnwrap(OperatorNoteCard.parse(source))
        let sender = OperatorNoteSender.resolve(card: card, directory: .init(lookupAddress: { _ in nil }))
        XCTAssertEqual(sender.provider, provider, "HEADER_PROVIDER_DELIVERY: exact supported lane prefix must resolve")
        XCTAssertEqual(sender.providerKind, AgentIconKind.resolve(provider))
        var message = CommandemChat.ChatMessage(role: "user", text: ChatAutomaticReason.operatorNote.wirePrefix + source,
                                               automaticReason: .operatorNote)
        message.queued = queued
        var style = TranscriptDoc.Style(bodySize: 14, designName: "System", agentName: ChatAgentPrefs.label(provider))
        style.apply(look: Snapshot.chatLook(for: .conversation, colour: .vivid))
        style.colour = .vivid; style.dark = dark; style.noteLook = .shipped
        let policy = TranscriptDoc.ActionPolicy(canRetry: false, expanded: [message.id], expandedTools: [])
        let live = TranscriptDoc.messageFragment(message, style: style, grouped: false, rule: false,
            answerSteps: nil, policy: policy)
        let settled = TranscriptDoc.buildWithRanges([message], style: style, newMarker: nil, policy: policy).text
        return [("live", live), ("settled", settled)]
    }
    private func outerBandStart(_ needle: String, text: NSAttributedString) throws -> Int {
        let hit = try range(needle, in: text)
        var effective = NSRange()
        guard text.attribute(TranscriptDoc.bandAttr, at: hit.location, effectiveRange: &effective) is BandDecoration,
              effective.location != NSNotFound, effective.length > 0 else { throw Invalid.text }
        return effective.location
    }
    /// Optional originals of the actual production attributed body. Uses only
    /// this fixture's in-process TextKit view, never a desktop/system capture.
    private func captureOwned(_ layout: Layout, provider: String, path: String,
        queued: Bool, dark: Bool, width: CGFloat, fullLabelPresent: Bool,
        nameX: CGFloat, avatarX: CGFloat, positions: [CGFloat], sealMatches: Bool) throws {
        guard let raw = ProcessInfo.processInfo.environment["COMMANDEM_NOTE_HEADER_OUTPUT_DIR"] else { return }
        let directory = URL(fileURLWithPath: raw, isDirectory: true)
        var info = stat()
        guard !raw.isEmpty, lstat(directory.path, &info) == 0,
              (info.st_mode & S_IFMT) == S_IFDIR, info.st_uid == geteuid(),
              (info.st_mode & 0o077) == 0 else { throw Invalid.image }
        let height = ceil(layout.manager.usedRect(for: layout.container).maxY) + 12
        guard height > 0, height <= 2048 else { throw Invalid.layout }
        layout.textView.frame.size = NSSize(width: width, height: height)
        layout.textView.drawsBackground = true
        layout.textView.backgroundColor = TranscriptPalette.current(dark: dark).background
        layout.textView.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        layout.textView.layoutSubtreeIfNeeded()
        guard let bitmap = layout.textView.bitmapImageRepForCachingDisplay(in: layout.textView.bounds) else { throw Invalid.image }
        layout.textView.cacheDisplay(in: layout.textView.bounds, to: bitmap)
        guard bitmap.pixelsWide > 0, bitmap.pixelsHigh > 0,
              let png = bitmap.representation(using: .png, properties: [:]) else { throw Invalid.image }
        let name = "note-header-\(provider)-\(path)-\(queued ? "queued" : "note")-\(Int(width))-\(dark ? "dark" : "light")"
        try png.write(to: directory.appendingPathComponent(name + ".png"), options: .withoutOverwriting)
        let receipt: [String: Any] = ["provider": provider, "path": path, "queued": queued,
            "dark": dark, "width": Double(width), "height": Double(height),
            "full_supported_provider_label_present": fullLabelPresent,
            "name_x": Double(nameX), "avatar_x": Double(avatarX),
            "hanging_positions": positions.map(Double.init), "seal_matches": sealMatches,
            "source": "production attributed fragment in owned TextKit view; private theme fixture",
            "png_sha256": SHA256.hash(data: png).map { String(format: "%02x", $0) }.joined()]
        let data = try JSONSerialization.data(withJSONObject: receipt, options: [.prettyPrinted, .sortedKeys])
        try data.write(to: directory.appendingPathComponent(name + ".json"), options: .withoutOverwriting)
        print("NOTE_HEADER_CAPTURE file=\(name).png full_label=\(fullLabelPresent) seal=\(sealMatches)")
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
                    try self.attachmentAlignmentControls(width: width, dark: dark)
                    for queued in [false, true] {
                        for provider in ["gemini", "copilot"] {
                        for handle in ["@n", "@long-layout-fixture-lane-with-a-long-name"] {
                        for (path, text) in try self.fragments(queued: queued, dark: dark, handle: handle, provider: provider) {
                        let expectedProviderLabel = AgentIconKind.resolve(provider).displayName
                        XCTAssertTrue(text.string.contains(expectedProviderLabel),
                            "HEADER_PROVIDER_LABEL: actual \(provider) note must show full supported label \(expectedProviderLabel)")
                        let seal = ChatHistoryViewport.sealNativeBodyReporting(text)
                        let sealed = try XCTUnwrap(seal.sealed, "\(path): \(seal.rejection ?? "")")
                        XCTAssertTrue(ChatHistoryViewport.nativeBodyMatches(sealed, text), "sealing preserves header geometry")
                        let layout = try self.layout(text, width: width)
                        let name = try self.range(handle, in: text)
                        let body = try self.range(self.body, in: text)
                        let avatarRange = try self.range("\u{FFFC}", in: text)
                        let avatar = try XCTUnwrap(text.attribute(.attachment, at: avatarRange.location, effectiveRange: nil) as? NoteAvatarAttachment)
                        XCTAssertEqual(avatar.bounds.size, NSSize(width: 30, height: 30))
                        let nameX = layout.origin(at: name.location).x
                        let avatarX = layout.origin(at: avatarRange.location).x
                        let nameOrigin = layout.origin(at: name.location)
                        let kindOrigin = layout.origin(at: try self.outerBandStart(queued ? "queued" : "note", text: text))
                        if width == 560, handle == "@n" {
                            XCTAssertEqual(kindOrigin.y, nameOrigin.y, accuracy: 1,
                                "short metadata fits and must stay on the same header baseline")
                            XCTAssertGreaterThan(kindOrigin.x, nameX, "kind follows the name on a fitting row")
                        }
                        let headerEnd = (text.string as NSString).range(of: "\n",
                            range: NSRange(location: name.location, length: text.length - name.location)).location
                        guard headerEnd != NSNotFound else { throw Invalid.text }
                        let headerGlyphs = layout.manager.glyphRange(forCharacterRange:
                            NSRange(location: name.location, length: headerEnd - name.location), actualCharacterRange: nil)
                        var headerLines = 0
                        layout.manager.enumerateLineFragments(forGlyphRange: headerGlyphs) { _, _, _, glyphs, _ in
                            let first = max(glyphs.location, headerGlyphs.location)
                            let character = layout.manager.characterIndexForGlyph(at: first)
                            XCTAssertEqual(layout.origin(at: character).x, nameX, accuracy: 1,
                                "each wrapped header line starts at the name edge")
                            headerLines += 1
                        }
                        if width == 260, handle.count > 10 {
                            XCTAssertGreaterThan(headerLines, 1, "long fixture actually wraps the header")
                        }
                        let nameFont = try XCTUnwrap(text.attribute(.font, at: name.location, effectiveRange: nil) as? NSFont)
                        let avatarFrame = layout.attachmentFrame(at: avatarRange.location)
                        let avatarCenter = avatarFrame.midY
                        let nameCenter = nameOrigin.y - nameFont.capHeight / 2
                        // TextKit's enclosing glyph rectangle can include
                        // line padding (32pt here). Physical attachment size
                        // is asserted exactly above on avatar.bounds.size;
                        // this enclosing rectangle supplies its centre only.
                        XCTAssertEqual(avatarCenter, nameCenter, accuracy: 1.5,
                            "actual avatar draw rectangle centers on the first header cap row")
                        print("NOTE_ATTACHMENT_BASELINE provider=\(provider) path=\(path) avatar_frame=\(avatarFrame) cap_center=\(nameCenter) attachment_glyph_location=\(layout.origin(at: avatarRange.location)) bounds_origin=\(avatar.bounds.origin)")
                        var positions = [nameX, layout.origin(at: body.location).x]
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
                        print("NOTE_HEADER_EDGE provider=\(provider) path=\(path) dark=\(dark) width=\(width) queued=\(queued) long=\(handle.count > 10) avatarX=\(avatarX) nameX=\(nameX) positions=\(positions)")
                        XCTAssertGreaterThanOrEqual(nameX - avatarX - 30, 4, "header must reserve a visible avatar/text gap")
                        XCTAssertTrue(self.shareEdge(positions), "header text, wrapped body and action-row leading edge must hang together")
                        if handle.count > 10 {
                            try self.captureOwned(layout, provider: provider, path: path,
                                queued: queued, dark: dark, width: width,
                                fullLabelPresent: text.string.contains(expectedProviderLabel),
                                nameX: nameX, avatarX: avatarX, positions: positions,
                                sealMatches: ChatHistoryViewport.nativeBodyMatches(sealed, text))
                        }
                        } } }
                    }
                }
            }
            try result.get()
        } }
    }
}
