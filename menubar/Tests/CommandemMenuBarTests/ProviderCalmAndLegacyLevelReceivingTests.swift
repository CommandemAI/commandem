#if DEBUG
import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Existing APIs: actual prepared glyph/avatar paints, actual overflow image
/// producer, and the actual SwiftUI preference modifier, with upper-level opposites.
@MainActor
final class ProviderCalmAndLegacyLevelReceivingTests: XCTestCase {
    private enum Invalid: Error { case image, delivery }
    private func colors(_ image: NSImage) throws -> [NSColor] {
        let bitmap = try XCTUnwrap(NSBitmapImageRep(data: try XCTUnwrap(image.tiffRepresentation)))
        let values = try ProviderRasterReceivingPixels.colors(bitmap, alpha: 0.995)
        guard values.count > 4 else { throw Invalid.image }
        return values
    }
    private func chromatic(_ colors: [NSColor]) -> Int {
        colors.filter {
            let c = TranscriptContrast.rgb($0)
            return max(c.r, max(c.g, c.b)) - min(c.r, min(c.g, c.b)) > 0.05
        }.count
    }
    func testActualGeminiCalmGlyphAndAvatarAreNeutralWithBalancedAndVividOpposites() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        for dark in [false, true] {
            let appearance = try XCTUnwrap(NSAppearance(named: dark ? .darkAqua : .aqua))
            var outcome: Result<Void, Error>!
            appearance.performAsCurrentDrawingAppearance {
                outcome = Result {
                    let palette = TranscriptPalette(.init(dark: dark, accent: .systemPurple, status: .standard, theme: nil))
                    let ground = NSColor(white: dark ? 0.14 : 0.96, alpha: 1)
                    for level in [ChatColourLevel.off, .calm, .balanced, .vivid] {
                        let coloured = level == .balanced || level == .vivid
                        let table = AgentIconColours.resolve(level: level, style: .glass, dark: dark, accent: .systemPurple)
                        for selected in [false, true] {
                            if coloured { XCTAssertNotNil(table.gradientImage(for: .gemini, selected: selected)) }
                            else { XCTAssertNil(table.gradientImage(for: .gemini, selected: selected), "Calm must use the same neutral native route as every provider") }
                        }
                        let glyph = ProviderGlyphPaint.image(for: .gemini, palette: palette, level: level,
                            background: ground, neutral: .gray)
                        let avatar = OperatorNoteAvatar.image(for: OperatorNoteSender(provider: "gemini"),
                            px: 30, dark: dark, level: level)
                        let glyphChroma = self.chromatic(try self.colors(glyph))
                        let avatarChroma = self.chromatic(try self.colors(avatar))
                        print("CALM_GEMINI_ACTUAL dark=\(dark) level=\(level.rawValue) glyphChroma=\(glyphChroma) avatarChroma=\(avatarChroma)")
                        if coloured {
                            XCTAssertGreaterThan(glyphChroma, 4, "Upper-level gradient opposite must actually paint")
                            XCTAssertGreaterThan(avatarChroma, 4, "Upper-level avatar/ring opposite must actually paint")
                        } else {
                            XCTAssertEqual(glyphChroma, 0, "Off/Calm Gemini glyph must be neutral")
                            XCTAssertEqual(avatarChroma, 0, "Off/Calm Gemini avatar must have no provider-coloured ring or glyph")
                        }
                    }
                }
            }
            try outcome.get()
        }
    }
    func testActualOverflowProducerKeepsCalmAndOffTemplateAndUpperLevelsGradient() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        let items: [ChatTabStrip.Item] = [.init(id: 0, title: "Fixture", agent: "gemini", busy: false)]
        for dark in [false, true] {
            let appearance = try XCTUnwrap(NSAppearance(named: dark ? .darkAqua : .aqua))
            let bar = ChatTabBarView(frame: .zero)
            for level in [ChatColourLevel.off, .calm, .balanced, .vivid] {
                bar.apply(items: items, selected: 0, paneKey: "calm-overflow-fixture", accent: .systemPurple,
                    style: .glass, dark: dark, canStartDrag: false, onSelect: { _ in }, onClose: { _ in },
                    closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil },
                    colourLevel: level, statusStyle: .standard)
                let image = try XCTUnwrap(bar.overflowIdentityImages(for: items, appearance: appearance)[0])
                if level == .balanced || level == .vivid {
                    XCTAssertFalse(image.isTemplate)
                    XCTAssertGreaterThan(chromatic(try colors(image)), 4)
                } else {
                    XCTAssertTrue(image === AgentIconImages.image(for: .gemini))
                    XCTAssertTrue(image.isTemplate, "Calm and Off retain the actual standard-menu neutral template")
                }
            }
        }
    }

    private struct LevelProbe: View {
        @Environment(\.transcriptLook) private var look
        var body: some View {
            switch look.colour {
            case .off: Color(red: 0, green: 0, blue: 0)
            case .calm: Color(red: 1, green: 0, blue: 0)
            case .balanced: Color(red: 0, green: 1, blue: 0)
            case .vivid: Color(red: 0, green: 0, blue: 1)
            }
        }
    }
    private func observed<V: View>(_ view: V) throws -> [CGFloat] {
        let renderer = ImageRenderer(content: view.frame(width: 8, height: 8))
        renderer.scale = 1; renderer.isOpaque = true
        let pixels = try ProviderRasterReceivingPixels.decode(XCTUnwrap(renderer.cgImage))
        guard pixels.width == 8, pixels.height == 8 else { throw Invalid.delivery }
        let p = pixels.rgba(4, 4)
        guard p.a > 0.995 else { throw Invalid.image }
        return [p.r, p.g, p.b]
    }
    private func tag(_ level: ChatColourLevel) -> [CGFloat] {
        switch level {
        case .off: return [0, 0, 0]
        case .calm: return [1, 0, 0]
        case .balanced: return [0, 1, 0]
        case .vivid: return [0, 0, 1]
        }
    }
    func testActualProviderPreferenceModifierNormalizesLegacyOffLikeChat() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        // Typed Off is still a real neutral leaf; only stored legacy Off normalizes.
        for level in ChatColourLevel.allCases {
            var look = TranscriptLookPrefs.Values.neutral; look.colour = level
            let actual = try observed(LevelProbe().environment(\.transcriptLook, look))
            for (a, expected) in zip(actual, tag(level)) { XCTAssertEqual(a, expected, accuracy: 0.01) }
        }
        let cases: [(String, ChatColourLevel)] = [("off", .vivid), ("calm", .calm), ("balanced", .balanced),
                                                 ("vivid", .vivid), ("", .vivid), ("future", .vivid)]
        for (raw, expected) in cases {
            let suite = "provider-level-fixture-" + UUID().uuidString
            let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
            defer { defaults.removePersistentDomain(forName: suite) }
            defaults.set(raw, forKey: TranscriptLookPrefs.colourKey)
            var inherited = TranscriptLookPrefs.Values.neutral; inherited.colour = .balanced
            let actual = try observed(LevelProbe().providerColourPreference()
                .environment(\.transcriptLook, inherited).defaultAppStorage(defaults))
            print("PROVIDER_LEVEL_ACTUAL raw=\(raw) rgb=\(actual) expected=\(expected.rawValue)")
            for (a, wanted) in zip(actual, tag(expected)) {
                XCTAssertEqual(a, wanted, accuracy: 0.01, "Stored legacy off must normalize to Vivid through the actual modifier")
            }
        }
    }
    func testActualGeminiTextFillKeepsCalmAndOffNormalInkWithUpperLevelGradientOpposites() throws {
        let isolation = try ChatTabMenuTestIsolation()
        defer { isolation.restore() }
        func families(_ colors: [NSColor]) -> Set<Int> {
            Set(colors.compactMap { color in
                let c = TranscriptContrast.rgb(color), hi = max(c.r, max(c.g, c.b)), lo = min(c.r, min(c.g, c.b))
                let delta = hi - lo
                guard delta > 0.05 else { return nil }
                let sector: CGFloat
                if hi == c.r { sector = (c.g - c.b) / delta }
                else if hi == c.g { sector = (c.b - c.r) / delta + 2 }
                else { sector = (c.r - c.g) / delta + 4 }
                let value = sector * 60, hue = value < 0 ? value + 360 : value
                if hue >= 180 && hue < 280 { return 0 }
                if hue >= 330 || hue < 35 { return 1 }
                if hue >= 35 && hue < 80 { return 2 }
                if hue >= 80 && hue < 180 { return 3 }
                return nil
            })
        }
        for dark in [false, true] {
            let ground = NSColor(white: dark ? 0.14 : 0.96, alpha: 1)
            let normal = Color(nsColor: NSColor(white: dark ? 0.90 : 0.15, alpha: 1))
            func render(_ style: AnyShapeStyle) throws -> ProviderRasterReceivingPixels.Pixels {
                let view = Text("MMMMMMMMMMMM").font(.system(size: 20, weight: .bold))
                    .foregroundStyle(style).frame(width: 260, height: 42, alignment: .leading)
                    .environment(\.colorScheme, dark ? .dark : .light)
                let renderer = ImageRenderer(content: view)
                renderer.scale = 2; renderer.isOpaque = false
                let pixels = try ProviderRasterReceivingPixels.decode(XCTUnwrap(renderer.cgImage))
                guard pixels.width == 520, pixels.height == 84,
                      pixels.colors(alpha: 0.995).count > 20 else { throw Invalid.delivery }
                return pixels
            }
            let reference = try render(AnyShapeStyle(normal))
            guard self.chromatic(reference.colors(alpha: 0.995)) == 0 else {
                XCTFail("INSTRUMENT_INVALID: supplied normal text must be neutral")
                throw Invalid.image
            }
            for level in [ChatColourLevel.off, .calm, .balanced, .vivid] {
                let actual = try render(ProviderIdentityPalette.textFill("gemini", dark: dark,
                    level: level, background: ground, normal: normal).style)
                let opaque = actual.colors(alpha: 0.995), coverage = families(opaque)
                print("CALM_GEMINI_TEXT_ACTUAL dark=\(dark) level=\(level.rawValue) opaque=\(opaque.count) families=\(coverage.sorted())")
                if level == .off || level == .calm {
                    XCTAssertEqual(self.chromatic(opaque), 0, "Calm/Off Gemini text keeps the supplied normal ink")
                    let difference = zip(actual.bytes, reference.bytes).map { abs(Int($0.0) - Int($0.1)) }.max() ?? 0
                    XCTAssertLessThanOrEqual(difference, 1, "Actual Calm/Off text paint must match the supplied normal reference")
                } else {
                    XCTAssertEqual(coverage, Set([0, 1, 2, 3]), "Balanced/Vivid actual text must deliver the multi-hue gradient opposite")
                }
            }
        }
    }
}
#endif
