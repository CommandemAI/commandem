import AppKit
import DesignTokens
import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Existing-API receivers only. No future provider enum cases or tokens are
/// referenced, so missing joins fail as colour/identity assertions on baseline.
@MainActor
final class ProviderOwnerPaletteReceivingTests: XCTestCase {
    private func assertRGB(_ actual: NSColor, equals expected: NSColor, context: String,
                           file: StaticString = #filePath, line: UInt = #line) {
        let got = TranscriptContrast.rgb(actual), want = TranscriptContrast.rgb(expected)
        XCTAssertEqual(got.r, want.r, accuracy: 0.0001, context, file: file, line: line)
        XCTAssertEqual(got.g, want.g, accuracy: 0.0001, context, file: file, line: line)
        XCTAssertEqual(got.b, want.b, accuracy: 0.0001, context, file: file, line: line)
    }

    private func theme(dark: Bool) -> LoadedTheme {
        let ground = dark ? "#242832" : "#F7F5EF"
        let foreground = dark ? "#EEEEEE" : "#222222"
        let syntax = SyntaxColors(comment: foreground, string: foreground, keyword: foreground,
            number: foreground, function: foreground, type: foreground, variable: foreground, constant: foreground)
        return LoadedTheme(name: "Owner provider receiving fixture", appearance: dark ? "dark" : "light",
            background: ground, foreground: foreground, accent: "#537FC4",
            editorBackground: ground, editorForeground: foreground,
            terminalBackground: ground, terminalForeground: foreground,
            ansi: Array(repeating: foreground, count: 16), status: nil, syntax: syntax,
            surfaces: ThemeSurfaces(base: ground, surface: ground, elevated: ground, sidebar: ground, inset: ground),
            chrome: nil)
    }

    func testNamedProviderJoinsAndCanonicalSeriesUseSettledGeneratedSeeds() throws {
        let rows: [(String, String, String, String)] = [
            ("antigravity", "Antigravity", DesignTokens.Provider.Antigravity.lightHex, DesignTokens.Provider.Antigravity.darkHex),
            ("copilot", "Copilot", DesignTokens.Provider.Copilot.lightHex, DesignTokens.Provider.Copilot.darkHex),
        ]
        for (id, label, light, dark) in rows {
            XCTAssertEqual(ProviderIdentityPalette.identity(named: id).rawValue, id, id)
            XCTAssertEqual(ProviderIdentityPalette.identity(named: label).rawValue, id, label)
            for (isDark, hex) in [(false, light), (true, dark)] {
                let expected = try XCTUnwrap(NSColor(hex: hex))
                assertRGB(NSColor(ProviderIdentityPalette.color(id, dark: isDark)), equals: expected,
                          context: "shared palette canonical \(id) dark=\(isDark)")
                assertRGB(NSColor(UsagePalette.color(id, dark: isDark)), equals: expected,
                          context: "Usage canonical \(id) dark=\(isDark)")
            }
        }
    }

    func testTranscriptNamedProvidersFitTheGeneratedSeedOnAuthoredGround() throws {
        for dark in [false, true] {
            let palette = TranscriptPalette(.init(dark: dark, accent: .systemPurple,
                                                  status: .standard, theme: theme(dark: dark)))
            let rows: [(String, String)] = [
                ("antigravity", dark ? DesignTokens.Provider.Antigravity.darkHex : DesignTokens.Provider.Antigravity.lightHex),
                ("copilot", dark ? DesignTokens.Provider.Copilot.darkHex : DesignTokens.Provider.Copilot.lightHex),
            ]
            for (id, hex) in rows {
                let seed = try XCTUnwrap(NSColor(hex: hex))
                let expected = legible(seed, on: palette.background)
                let actual = palette.color(palette.agent(named: id))
                assertRGB(actual, equals: expected, context: "actual transcript join \(id) dark=\(dark)")
                XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(actual, palette.background), 4.6)
            }
        }
    }

    func testUntintedAdapterNamesRetainTheOtherIdentity() {
        for name in ["grok", "local", "ollama", "cursor", "aider", "goose", "acp:fixture", "unknown"] {
            XCTAssertEqual(ProviderIdentityPalette.identity(named: name).rawValue, "other", name)
        }
    }
}
