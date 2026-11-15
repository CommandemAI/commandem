import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class WordmarkInkReceivingTests: XCTestCase {
    private func fixture(dark: Bool, foreground: String? = nil, accent: String? = nil) -> LoadedTheme {
        let ground = dark ? "#182029" : "#f4eee5"
        let ink = foreground ?? (dark ? "#f1d5bf" : "#254b38")
        let suffix = accent ?? (dark ? "#8edacf" : "#1b5965")
        let syntax = SyntaxColors(comment: ink, string: ink, keyword: ink, number: ink,
            function: ink, type: ink, variable: ink, constant: ink)
        return LoadedTheme(name: "Owned wordmark fixture", appearance: dark ? "dark" : "light",
            background: ground, foreground: ink, accent: suffix, editorBackground: ground,
            editorForeground: ink, terminalBackground: ground, terminalForeground: ink,
            ansi: Array(repeating: ink, count: 16), status: nil, syntax: syntax,
            surfaces: ThemeSurfaces(base: ground, surface: ground, elevated: ground, sidebar: ground, inset: ground), chrome: nil)
    }

    private func alpha(for primary: NSColor, on ground: NSColor) -> Double {
        [0.78, 0.84, 0.90, 0.96, 1.0].first {
            TranscriptContrast.ratio(TranscriptContrast.blend(primary, over: ground, alpha: CGFloat($0)), ground) >= 4.5
        } ?? 1
    }
    func testActualAttributedEntryKeepsPrimaryAndThemeAccentWithInheritedFont() throws {
        for dark in [false, true] {
            let theme = fixture(dark: dark)
            let palette = TranscriptPalette(.init(dark: dark, accent: .systemPink, status: .standard, theme: theme))
            let primary = legible(try XCTUnwrap(NSColor(hex: theme.foreground)), on: palette.background)
            let accent = legible(try XCTUnwrap(NSColor(hex: theme.accent)), on: palette.background)
            XCTAssertNotEqual(Color(nsColor: accent), palette.swiftUI(.heading), "Fixture must distinguish authored accent from unrelated input accent")
            for level in [ChatColourLevel.calm, .balanced, .vivid] {
                let text = CommandemWordmark.attributed(prefix: "Welcome to ", level: level, palette: palette, theme: theme)
                let command = try XCTUnwrap(text.range(of: "Welcome to Command"))
                let suffix = try XCTUnwrap(text.range(of: "em", options: .backwards))
                XCTAssertEqual(String(text.characters), "Welcome to Commandem")
                XCTAssertEqual(text[command].foregroundColor, Color(nsColor: primary))
                XCTAssertEqual(text[suffix].foregroundColor, Color(nsColor: accent))
                XCTAssertNil(text[command].font); XCTAssertNil(text[suffix].font)
                XCTAssertNil(text[suffix].inlinePresentationIntent)
            }
        }
    }
    func testOffUsesSameAuthoredPrimaryWithInheritedEmphasisAndReadableDim() throws {
        for dark in [false, true] {
            let theme = fixture(dark: dark)
            let palette = TranscriptPalette(.init(dark: dark, accent: .systemPink, status: .standard, theme: theme))
            let primary = legible(try XCTUnwrap(NSColor(hex: theme.foreground)), on: palette.background)
            let opacity = alpha(for: primary, on: palette.background)
            XCTAssertLessThan(opacity, 1, "Strong fixture must admit a visible opacity distinction as well as emphasis")
            let text = CommandemWordmark.attributed(level: .off, palette: palette, theme: theme, font: .title)
            let command = try XCTUnwrap(text.range(of: "Command"))
            let suffix = try XCTUnwrap(text.range(of: "em", options: .backwards))
            XCTAssertEqual(text[command].foregroundColor, Color(nsColor: primary))
            XCTAssertEqual(text[suffix].foregroundColor, Color(nsColor: primary).opacity(opacity))
            XCTAssertNil(text[suffix].inlinePresentationIntent, "Semantic strong flattens the explicit Black weight in Text")
            XCTAssertNil(text[command].font); XCTAssertEqual(text[suffix].font, Font.title.weight(.black))
            XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(TranscriptContrast.blend(primary, over: palette.background, alpha: CGFloat(opacity)), palette.background), 4.5)
        }
    }
    func testSameNamedImportedThemeChangesInvalidateActualValueCache() throws {
        let first = fixture(dark: true)
        let second = fixture(dark: true, foreground: "#e7e3a8", accent: "#f3a4ca")
        XCTAssertEqual(first.name, second.name)
        // Reuse one palette intentionally: the exact authored fields must also
        // participate in the wordmark ink key, not only theme name/palette key.
        let palette = TranscriptPalette(.init(dark: true, accent: .systemPink, status: .standard, theme: first))
        let a = CommandemWordmark.attributed(level: .vivid, palette: palette, theme: first)
        let b = CommandemWordmark.attributed(level: .vivid, palette: palette, theme: second)
        let suffix = try XCTUnwrap(b.range(of: "em", options: .backwards))
        XCTAssertNotEqual(a, b)
        XCTAssertEqual(b[suffix].foregroundColor, Color(nsColor: legible(try XCTUnwrap(NSColor(hex: second.accent)), on: palette.background)))
    }
    func testDefaultPaletteAndMarginalImportedOffPreserveInheritedSizeAndContrast() throws {
        for dark in [false, true] {
            let plain = TranscriptPalette(.init(dark: dark, accent: .systemBlue, status: .standard, theme: nil))
            let vivid = CommandemWordmark.attributed(level: .vivid, palette: plain, theme: nil)
            let suffix = try XCTUnwrap(vivid.range(of: "em", options: .backwards))
            XCTAssertEqual(vivid[suffix].foregroundColor, Color(nsColor: legible(plain.color(.heading), on: plain.background)))
            let theme = fixture(dark: dark, foreground: dark ? "#777777" : "#777777")
            let palette = TranscriptPalette(.init(dark: dark, accent: .systemPink, status: .standard, theme: theme))
            let primary = legible(try XCTUnwrap(NSColor(hex: theme.foreground)), on: palette.background)
            let opacity = alpha(for: primary, on: palette.background)
            let off = CommandemWordmark.attributed(level: .off, palette: palette, theme: theme, font: .title)
            let tail = try XCTUnwrap(off.range(of: "em", options: .backwards))
            XCTAssertEqual(off[tail].foregroundColor, Color(nsColor: primary).opacity(opacity))
            XCTAssertNil(off[tail].inlinePresentationIntent, "Semantic strong flattens the explicit Black weight in Text")
            XCTAssertEqual(off[tail].font, Font.title.weight(.black))
            XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(TranscriptContrast.blend(primary, over: palette.background, alpha: CGFloat(opacity)), palette.background), 4.5)
        }
    }
    func testActualOffTitleBoldLeafPaintsSuffixSplitWhenMarginalInkCannotDim() async throws {
        let theme = fixture(dark: false, foreground: "#777777")
        let palette = TranscriptPalette(.init(dark: false, accent: .systemPink, status: .standard, theme: theme))
        let primary = legible(try XCTUnwrap(NSColor(hex: theme.foreground)), on: palette.background)
        XCTAssertEqual(alpha(for: primary, on: palette.background), 1, "Marginal fixture must isolate weight rather than an opacity difference")
        let suite = "wordmark-painted-title-" + UUID().uuidString
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        let priorPrefs = TestPrefsOverride.active, priorTheme = ThemeStore.verificationOverride
        TestPrefsOverride.active = defaults; ThemeStore.verificationOverride = theme
        defer { TestPrefsOverride.active = priorPrefs; ThemeStore.verificationOverride = priorTheme; defaults.removePersistentDomain(forName: suite) }
        // This reference follows the ACTUAL production attributed prefix ink,
        // never the expected theme ink. Separate value receivers enforce the
        // authored primary. An unsplit wrong-colour baseline must still equal
        // this reference and fail the painted split assertion.
        let production = CommandemWordmark.attributed(level: .off, palette: palette, theme: theme, font: .title)
        let prefix = try XCTUnwrap(production.range(of: "Command"))
        let actualPrefixInk = try XCTUnwrap(production[prefix].foregroundColor)
        XCTAssertNil(production[prefix].font, "Prefix must preserve the same inherited title font as the reference")
        let actual = try await raster(CommandemWordmark(colourLevel: .off).font(.title.weight(.bold))
            .environment(\.transcriptPalette, palette).defaultAppStorage(defaults), ground: palette.background)
        var unsplit = AttributedString("Command" + "em")
        unsplit.foregroundColor = actualPrefixInk
        let reference = try await raster(Text(unsplit).font(.title.weight(.bold)), ground: palette.background)
        XCTAssertNotEqual(actual, reference,
            "The actual single-Text leaf must paint an inherited-size stronger suffix on an already-bold heading; metadata alone is insufficient")
    }
    private enum Invalid: Error { case paint }
    private func raster<V: View>(_ content: V, ground: NSColor) async throws -> Data {
        _ = NSApplication.shared
        let host = NSHostingView(rootView: content.padding(20).frame(width: 480, height: 100, alignment: .leading)
            .background(Color(nsColor: ground)).preferredColorScheme(.light))
        host.frame = NSRect(x: 0, y: 0, width: 480, height: 100)
        let window = NSWindow(contentRect: host.frame, styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.appearance = NSAppearance(named: .aqua)
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000)); window.contentView = host
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        let deadline = ContinuousClock.now.advanced(by: .seconds(2))
        while ContinuousClock.now < deadline {
            host.layoutSubtreeIfNeeded()
            let image = try XCTUnwrap(NSBitmapImageRep(bitmapDataPlanes: nil, pixelsWide: 960, pixelsHigh: 200,
                bitsPerSample: 8, samplesPerPixel: 4, hasAlpha: true, isPlanar: false,
                colorSpaceName: .deviceRGB, bytesPerRow: 0, bitsPerPixel: 0))
            image.size = host.bounds.size
            window.effectiveAppearance.performAsCurrentDrawingAppearance { host.cacheDisplay(in: host.bounds, to: image) }
            var samples = Data(), painted = 0
            for y in stride(from: 0, to: image.pixelsHigh, by: 2) {
                for x in stride(from: 0, to: image.pixelsWide, by: 2) {
                    guard let c = image.colorAt(x: x, y: y)?.usingColorSpace(.sRGB) else { continue }
                    if c.alphaComponent > 0.95 && TranscriptContrast.ratio(c, ground) > 2 { painted += 1 }
                    for channel in [c.redComponent, c.greenComponent, c.blueComponent, c.alphaComponent] {
                        samples.append(UInt8(max(0, min(255, (channel * 255).rounded()))))
                    }
                }
            }
            if painted > 40 && WindowSelfCapture.opaqueSampleFraction(image) >= 0.99 { return samples }
            try await Task.sleep(for: .milliseconds(20))
        }
        XCTFail("INSTRUMENT_INVALID: owned wordmark leaf did not paint text and opaque ground")
        throw Invalid.paint
    }
}
