import AppKit
import DesignTokens
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class ProviderIdentityConsumersTests: XCTestCase {
    func testCanonicalUsageAndTranscriptAliasesKeepSeparateClassification() throws {
        let rows: [(String, String, String, String)] = [
            ("claude", "claude", DesignTokens.Provider.Claude.lightHex, DesignTokens.Provider.Claude.darkHex),
            ("codex", "codex", DesignTokens.Provider.Codex.lightHex, DesignTokens.Provider.Codex.darkHex),
            ("gemini", "gemini", DesignTokens.Provider.Gemini.lightHex, DesignTokens.Provider.Gemini.darkHex),
            ("other", "other", DesignTokens.Provider.Other.lightHex, DesignTokens.Provider.Other.darkHex),
            ("Claude", "claude", DesignTokens.Provider.Claude.lightHex, DesignTokens.Provider.Claude.darkHex),
            ("Codex", "codex", DesignTokens.Provider.Codex.lightHex, DesignTokens.Provider.Codex.darkHex),
            ("gpt", "codex", DesignTokens.Provider.Codex.lightHex, DesignTokens.Provider.Codex.darkHex),
            ("openai", "codex", DesignTokens.Provider.Codex.lightHex, DesignTokens.Provider.Codex.darkHex),
            ("Gemini CLI", "gemini", DesignTokens.Provider.Gemini.lightHex, DesignTokens.Provider.Gemini.darkHex),
            ("Antigravity", "other", DesignTokens.Provider.Other.lightHex, DesignTokens.Provider.Other.darkHex),
            ("Grok", "other", DesignTokens.Provider.Other.lightHex, DesignTokens.Provider.Other.darkHex),
            ("Local", "other", DesignTokens.Provider.Other.lightHex, DesignTokens.Provider.Other.darkHex),
            ("custom", "other", DesignTokens.Provider.Other.lightHex, DesignTokens.Provider.Other.darkHex),
        ]
        for (name, identity, light, dark) in rows {
            XCTAssertEqual(ProviderIdentityPalette.identity(named: name).rawValue, identity, name)
            for (isDark, hex) in [(false, light), (true, dark)] {
                let canonical = ["claude", "codex", "gemini", "other"].contains(name)
                let expectedHex = canonical ? hex : (isDark ? DesignTokens.Provider.Other.darkHex : DesignTokens.Provider.Other.lightHex)
                let expected = try XCTUnwrap(NSColor(hex: "#" + expectedHex))
                let want = TranscriptContrast.rgb(expected)
                for actual in [NSColor(UsagePalette.color(name, dark: isDark)),
                               NSColor(ProviderIdentityPalette.color(name, dark: isDark))] {
                    let got = TranscriptContrast.rgb(actual)
                    XCTAssertEqual(got.r, want.r, accuracy: 0.0001, name)
                    XCTAssertEqual(got.g, want.g, accuracy: 0.0001, name)
                    XCTAssertEqual(got.b, want.b, accuracy: 0.0001, name)
                }
            }
        }
    }
    func testUsageUnknownProviderStringsNeverAcquireAnotherSeriesIdentity() {
        for dark in [false, true] {
            let neutral = TranscriptContrast.rgb(NSColor(UsagePalette.color("other", dark: dark)))
            for name in ["Claude", "gpt", "openai", "my-claude-proxy", "codex-compatible", "gemini-future"] {
                let actual = TranscriptContrast.rgb(NSColor(UsagePalette.color(name, dark: dark)))
                XCTAssertEqual(actual.r, neutral.r, accuracy: 0.0001, name)
                XCTAssertEqual(actual.g, neutral.g, accuracy: 0.0001, name)
                XCTAssertEqual(actual.b, neutral.b, accuracy: 0.0001, name)
            }
        }
    }
    func testTranscriptKeepsWarmClaudeAndNeutralCodexWithTextContrast() {
        for dark in [false, true] {
            let p = TranscriptPalette(.init(dark: dark, accent: .systemPurple, status: .standard, theme: nil))
            let claude = TranscriptContrast.rgb(p.color(.agentClaude))
            let codex = TranscriptContrast.rgb(p.color(.agentCodex))
            XCTAssertGreaterThan(claude.r, claude.g)
            XCTAssertGreaterThan(claude.g, claude.b)
            XCTAssertEqual(codex.r, codex.g, accuracy: 1.0 / 255)
            XCTAssertEqual(codex.g, codex.b, accuracy: 1.0 / 255)
            for token: TranscriptPalette.Token in [.agentClaude, .agentCodex, .agentGemini, .agentOther] {
                XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(p.color(token), p.background), 4.5)
            }
        }
    }
}
