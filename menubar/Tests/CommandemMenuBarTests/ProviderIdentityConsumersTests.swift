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
            ("antigravity", "antigravity", DesignTokens.Provider.Antigravity.lightHex, DesignTokens.Provider.Antigravity.darkHex),
            ("copilot", "copilot", DesignTokens.Provider.Copilot.lightHex, DesignTokens.Provider.Copilot.darkHex),
            ("other", "other", "", ""),
            ("Claude", "claude", DesignTokens.Provider.Claude.lightHex, DesignTokens.Provider.Claude.darkHex),
            ("Codex", "codex", DesignTokens.Provider.Codex.lightHex, DesignTokens.Provider.Codex.darkHex),
            ("gpt", "codex", DesignTokens.Provider.Codex.lightHex, DesignTokens.Provider.Codex.darkHex),
            ("openai", "codex", DesignTokens.Provider.Codex.lightHex, DesignTokens.Provider.Codex.darkHex),
            ("Gemini CLI", "gemini", DesignTokens.Provider.Gemini.lightHex, DesignTokens.Provider.Gemini.darkHex),
            ("Antigravity", "antigravity", DesignTokens.Provider.Antigravity.lightHex, DesignTokens.Provider.Antigravity.darkHex),
            ("Copilot", "copilot", DesignTokens.Provider.Copilot.lightHex, DesignTokens.Provider.Copilot.darkHex),
            ("Grok", "other", DesignTokens.Provider.Other.lightHex, DesignTokens.Provider.Other.darkHex),
            ("Local", "other", DesignTokens.Provider.Other.lightHex, DesignTokens.Provider.Other.darkHex),
            ("custom", "other", DesignTokens.Provider.Other.lightHex, DesignTokens.Provider.Other.darkHex),
        ]
        for (name, identity, light, dark) in rows {
            XCTAssertEqual(ProviderIdentityPalette.identity(named: name).rawValue, identity, name)
            for (isDark, hex) in [(false, light), (true, dark)] {
                let canonical = ["claude", "codex", "gemini", "antigravity", "copilot"].contains(name)
                let expected: NSColor
                if canonical { expected = try XCTUnwrap(NSColor(hex: "#" + hex)) }
                else { expected = NSColor(Color.secondary) }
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
    func testTranscriptKeepsWarmClaudeAndSettledCodexWithTextContrast() throws {
        for dark in [false, true] {
            let p = TranscriptPalette(.init(dark: dark, accent: .systemPurple, status: .standard, theme: nil))
            let claude = TranscriptContrast.rgb(p.color(.agentClaude))
            let codex = TranscriptContrast.rgb(p.color(.agentCodex))
            XCTAssertGreaterThan(claude.r, claude.g)
            XCTAssertGreaterThan(claude.g, claude.b)
            let seed = try XCTUnwrap(NSColor(hex: dark ? DesignTokens.Provider.Codex.darkHex : DesignTokens.Provider.Codex.lightHex))
            let expectedCodex = TranscriptContrast.rgb(legible(seed, on: p.background))
            XCTAssertEqual(codex.r, expectedCodex.r, accuracy: 0.0001)
            XCTAssertEqual(codex.g, expectedCodex.g, accuracy: 0.0001)
            XCTAssertEqual(codex.b, expectedCodex.b, accuracy: 0.0001)
            for token: TranscriptPalette.Token in [.agentClaude, .agentCodex, .agentGemini, .agentAntigravity, .agentCopilot, .agentOther] {
                XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(p.color(token), p.background), 4.5)
            }
        }
    }
}
