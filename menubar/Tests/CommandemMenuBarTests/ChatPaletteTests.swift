import AppKit
import XCTest
@testable import CommandemMenuBar

/// Design review 14: every chromatic token is AA on the backgrounds it can
/// sit on, in both appearances, with every status palette, under imported
/// themes, and the fragment cache is keyed by what the palette depends on.
@MainActor
final class ChatPaletteTests: XCTestCase {

    private let panes: [(String, NSColor)] = [
        ("dark #232428", NSColor(hex: "#232428")!), ("dark #323232", NSColor(hex: "#323232")!),
        ("white", .white), ("paper #F7F5EF", NSColor(hex: "#F7F5EF")!),
    ]

    private func theme(dark: Bool, accent: String = "#ff0066", keyword: String = "#ff00ff") -> LoadedTheme {
        let bg = dark ? "#102030" : "#f4f1e8"
        return LoadedTheme(name: "Synthetic", appearance: dark ? "dark" : "light", background: bg,
            foreground: dark ? "#eeeeee" : "#111111", accent: accent, editorBackground: bg,
            editorForeground: "#eeeeee", terminalBackground: bg, terminalForeground: "#eeeeee",
            ansi: (0..<16).map { _ in "#808080" }, status: nil,
            syntax: SyntaxColors(comment: "#7a7a7a", string: "#00ff00", keyword: keyword, number: "#ffaa00",
                function: "#00aaff", type: "#00ffff", variable: "#ffffff", constant: "#ffffff"),
            surfaces: ThemeSurfaces(base: bg, surface: bg, elevated: bg, sidebar: bg, inset: bg), chrome: nil)
    }

    // MARK: legible

    func testLegibleReachesTheFloorForEveryHueOnBothBackgrounds() {
        let hues: [NSColor] = (0..<36).map { NSColor(hue: CGFloat($0) / 36, saturation: 0.9, brightness: 0.95, alpha: 1) }
            + [.white, .black, .systemGreen, .systemOrange, .systemBlue, .systemYellow]
        for (name, bg) in panes {
            for c in hues {
                let out = legible(c, on: bg)
                XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(out, bg), 4.5, "\(name) \(c)")
            }
        }
    }

    func testLegibleKeepsAColourThatAlreadyPasses() throws {
        let bg = NSColor(hex: "#232428")!
        let c = NSColor(hex: "#9CD0FF")!
        let out = legible(c, on: bg)
        let a = TranscriptContrast.rgb(c), b = TranscriptContrast.rgb(out)
        XCTAssertEqual(a.r, b.r, accuracy: 0.001)
        XCTAssertEqual(a.g, b.g, accuracy: 0.001)
        XCTAssertEqual(a.b, b.b, accuracy: 0.001)
    }

    func testLegibleKeepsTheHue() {
        // Raw systemGreen on white is 2.2:1; the result must still be green.
        let out = legible(NSColor(hex: "#34C759")!, on: .white)
        let (r, g, b) = TranscriptContrast.rgb(out)
        XCTAssertGreaterThan(g, r)
        XCTAssertGreaterThan(g, b)
        XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(out, .white), 4.5)
    }

    func testContrastMathMatchesTheWCAGReferenceValues() {
        XCTAssertEqual(TranscriptContrast.ratio(.white, .black), 21, accuracy: 0.01)
        XCTAssertEqual(TranscriptContrast.ratio(.white, .white), 1, accuracy: 0.001)
    }

    func testDefaultColourLevelIsVividAndAllThreeStaySelectable() {
        XCTAssertEqual(ChatColourLevel.chatDefault, .vivid)
        XCTAssertEqual(ChatColourLevel.parse(nil), .vivid)
        XCTAssertEqual(ChatColourLevel.parse("garbage"), .vivid)
        XCTAssertEqual(ChatColourLevel.parse("calm"), .calm)
        XCTAssertEqual(ChatColourLevel.parse("balanced"), .balanced)
        XCTAssertEqual(ChatColourLevel.selectable, [.calm, .balanced, .vivid])
        XCTAssertEqual(TranscriptLookPrefs.Values(familyRaw: "", lineSpacingRaw: "", wrapCode: false, densityRaw: "").colour, .vivid)
        XCTAssertTrue(SettingsWindowView.resettableKeys.contains(TranscriptLookPrefs.colourKey))
    }

    // MARK: Tokens

    private func inputs(dark: Bool, status: StatusPaletteStyle, theme: LoadedTheme? = nil,
                        accent: NSColor? = nil) -> TranscriptPalette.Inputs {
        .init(dark: dark, accent: accent ?? TranscriptPalette.defaultAccent(dark: dark),
              status: status, theme: theme)
    }

    func testEveryTokenIsAAOnItsBackgroundInBothAppearancesAndAllStatusPalettes() {
        for dark in [true, false] {
            for status in StatusPaletteStyle.allCases {
                let p = TranscriptPalette(inputs(dark: dark, status: status))
                for token in TranscriptPalette.Token.allCases where token != .ink {
                    // Syntax sits on the code card; everything else on the pane.
                    let isSyntax = [.synKeyword, .synString, .synNumber, .synType, .synComment].contains(token)
                    let bg = isSyntax ? p.cardBackground : p.background
                    XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(p.color(token), bg), 4.5,
                        "\(token) dark=\(dark) status=\(status)")
                }
                XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(p.color(.ink), p.background), 4.5)
            }
        }
    }

    func testTokensAlsoHoldOnTheRealPaneBackgrounds() {
        // The palette solves against the worse of the plausible backgrounds;
        // assert the claim against each concrete one, not just its own.
        for dark in [true, false] {
            let p = TranscriptPalette(inputs(dark: dark, status: .standard))
            for (name, bg) in panes where (TranscriptContrast.luminance(bg) < 0.18) == dark {
                for token in [TranscriptPalette.Token.meta, .you, .agentClaude, .agentCodex, .agentGemini,
                              .agentOther, .good, .bad, .warn, .info, .toolLook, .toolChange, .toolAct] {
                    XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(p.color(token), bg), 4.5, "\(token) on \(name)")
                }
            }
        }
    }

    func testColourBlindPaletteSwapsGoodAndBadForTheOkabeItoPair() {
        let std = TranscriptPalette(inputs(dark: true, status: .standard))
        let cb = TranscriptPalette(inputs(dark: true, status: .colorBlind))
        XCTAssertNotEqual(std.color(.good), cb.color(.good))
        XCTAssertNotEqual(std.color(.bad), cb.color(.bad))
        // Okabe-Ito "good" is a BLUE, "bad" is a vermilion: red-green safe.
        let good = TranscriptContrast.rgb(cb.color(.good)), bad = TranscriptContrast.rgb(cb.color(.bad))
        XCTAssertGreaterThan(good.b, good.r)
        XCTAssertGreaterThan(bad.r, bad.b)
        XCTAssertNotEqual(cb.key, std.key)
    }

    func testImportedThemeSupplyingLowContrastColoursIsStillLegible() {
        for dark in [true, false] {
            let t = theme(dark: dark, keyword: dark ? "#202020" : "#fafafa")
            let p = TranscriptPalette(inputs(dark: dark, status: .standard, theme: t))
            XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(p.color(.synKeyword), p.cardBackground), 4.5)
            XCTAssertEqual(p.background.hexString, NSColor(hex: t.surfaces!.base)!.hexString,
                           "tokens are solved against the theme's own base surface")
        }
    }

    func testAccentFollowsTheChosenAccentAndStaysLegible() {
        for accent in ["#FFD60A", "#98989D", "#0A84FF"] {
            for dark in [true, false] {
                let p = TranscriptPalette(inputs(dark: dark, status: .standard, accent: NSColor(hex: accent)))
                XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(p.color(.you), p.background), 4.5)
            }
        }
    }

    func testAgentNamesMapToEngineHues() {
        let p = TranscriptPalette(inputs(dark: true, status: .standard))
        XCTAssertEqual(p.agent(named: "Claude"), .agentClaude)
        XCTAssertEqual(p.agent(named: "Codex"), .agentCodex)
        XCTAssertEqual(p.agent(named: "Gemini CLI"), .agentGemini)
        XCTAssertEqual(p.agent(named: "Local"), .agentOther)
    }

    // MARK: Cache key (review 14 defect 3)

    private func codeMessage() -> CommandemChat.ChatMessage {
        CommandemChat.ChatMessage(role: "assistant", text: "Here:\n\n```go\nfunc main() { return }\n```\n")
    }

    private func keywordColour(of attributed: NSAttributedString) -> NSColor? {
        let s = attributed.string as NSString
        let r = s.range(of: "func")
        guard r.location != NSNotFound else { return nil }
        return attributed.attribute(.foregroundColor, at: r.location, effectiveRange: nil) as? NSColor
    }

    func testPaletteKeyChangesWhenASameNamedThemeIsReimportedWithDifferentColours() {
        func key(_ t: LoadedTheme) -> String {
            TranscriptPalette.makeKey(.init(dark: true, accent: TranscriptPalette.defaultAccent(dark: true), theme: t))
        }
        let a = theme(dark: true, keyword: "#ff00ff")
        XCTAssertNotEqual(key(a), key(theme(dark: true, keyword: "#00ff00")), "syntax")
        let status = LoadedTheme(name: a.name, appearance: a.appearance, background: a.background, foreground: a.foreground,
            accent: a.accent, editorBackground: a.editorBackground, editorForeground: a.editorForeground,
            terminalBackground: a.terminalBackground, terminalForeground: a.terminalForeground, ansi: a.ansi,
            status: ThemeStatusColors(good: "#00ff00", warn: "#ffff00", bad: "#ff0000", info: "#0000ff"),
            syntax: a.syntax, surfaces: a.surfaces, chrome: nil)
        XCTAssertNotEqual(key(a), key(status), "status colours")
        let surf = LoadedTheme(name: a.name, appearance: a.appearance, background: a.background, foreground: a.foreground,
            accent: a.accent, editorBackground: a.editorBackground, editorForeground: a.editorForeground,
            terminalBackground: a.terminalBackground, terminalForeground: a.terminalForeground, ansi: a.ansi,
            status: nil, syntax: a.syntax,
            surfaces: ThemeSurfaces(base: "#001100", surface: "#001100", elevated: "#001100", sidebar: "#001100", inset: "#001100"),
            chrome: nil)
        XCTAssertNotEqual(key(a), key(surf), "surfaces")
        XCTAssertEqual(key(a), key(theme(dark: true, keyword: "#ff00ff")), "identical content, identical key")
    }

    func testFragmentKeyChangesWithAppearanceThemeAccentAndStatusPalette() {
        let m = codeMessage()
        var base = TranscriptDoc.Style(bodySize: 14, designName: "System")
        base.colour = .calm
        let k0 = TranscriptDoc.fragmentKey(m, style: base)
        var light = base; light.dark = false
        XCTAssertNotEqual(k0, TranscriptDoc.fragmentKey(m, style: light), "appearance")
        var accent = base; accent.accentName = "green"
        XCTAssertNotEqual(k0, TranscriptDoc.fragmentKey(m, style: accent), "accent")
        let previous = ThemeStore.verificationOverride
        defer { ThemeStore.verificationOverride = previous }
        ThemeStore.verificationOverride = theme(dark: true)
        XCTAssertNotEqual(k0, TranscriptDoc.fragmentKey(m, style: base), "theme")
        var level = base; level.colour = .vivid
        XCTAssertNotEqual(k0, TranscriptDoc.fragmentKey(m, style: level), "colour level")
    }

    func testCodeColoursAreNotStaleAfterAnAppearanceOrThemeSwitch() throws {
        let previous = ThemeStore.verificationOverride
        defer { ThemeStore.verificationOverride = previous }
        ThemeStore.verificationOverride = nil
        // A long-enough distinct message so the cache is the only thing that
        // could make two builds agree.
        let m = codeMessage()
        var dark = TranscriptDoc.Style(bodySize: 14, designName: "System"); dark.colour = .calm; dark.dark = true
        var light = dark; light.dark = false
        let inDark = try XCTUnwrap(keywordColour(of: TranscriptDoc.fragment(m, style: dark)))
        let inLight = try XCTUnwrap(keywordColour(of: TranscriptDoc.fragment(m, style: light)))
        XCTAssertNotEqual(inDark, inLight, "a code block must recolour when the appearance flips")
        // Flip back: served from cache, and it is the DARK colour again.
        XCTAssertEqual(try XCTUnwrap(keywordColour(of: TranscriptDoc.fragment(m, style: dark))), inDark)

        ThemeStore.verificationOverride = theme(dark: true, keyword: "#ff00ff")
        let themed = try XCTUnwrap(keywordColour(of: TranscriptDoc.fragment(m, style: dark)))
        XCTAssertNotEqual(themed, inDark, "an imported theme's keyword colour must reach chat code")
        XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(themed, dark.palette.cardBackground), 4.5)
    }

    func testOffSurfacesKeepTheFixedSyntaxPalette() throws {
        // The roadmap and files surfaces use colour .off and must not change.
        let m = codeMessage()
        let off = TranscriptDoc.Style(bodySize: 14, designName: "System")
        XCTAssertEqual(off.colour, .off)
        XCTAssertEqual(TranscriptDoc.fragmentKey(m, style: off).contains("pal=-"), true)
    }

    // MARK: Headings follow zoom (defect 4)

    func testHeadingsScaleWithChatZoomButNotOnOtherSurfaces() throws {
        let m = CommandemChat.ChatMessage(role: "assistant", text: "# Title\n\nbody")
        func headingSize(_ style: TranscriptDoc.Style) throws -> CGFloat {
            let f = TranscriptDoc.fragment(m, style: style)
            let r = (f.string as NSString).range(of: "Title")
            return try XCTUnwrap(f.attribute(.font, at: r.location, effectiveRange: nil) as? NSFont).pointSize
        }
        var chat100 = TranscriptDoc.Style(bodySize: 14, designName: "System"); chat100.colour = .calm
        var chat150 = TranscriptDoc.Style(bodySize: 21, designName: "System"); chat150.colour = .calm
        XCTAssertEqual(try headingSize(chat100), 22, accuracy: 0.01)
        XCTAssertEqual(try headingSize(chat150), 33, accuracy: 0.01, "H1 must grow with the body")
        let roadmap = TranscriptDoc.Style(bodySize: 12, designName: "default")
        XCTAssertEqual(try headingSize(roadmap), 22, accuracy: 0.01, "non-chat surfaces keep fixed heading sizes")
    }
}

extension NSColor {
    /// Test helper: a stable string for equality across colour spaces.
    var hexString: String {
        let (r, g, b) = TranscriptContrast.rgb(self)
        return String(format: "%02x%02x%02x", Int(round(r * 255)), Int(round(g * 255)), Int(round(b * 255)))
    }
}
