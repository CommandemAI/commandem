import DesignTokens
import SwiftUI

/// Provider identity only: no status, role, owner, rank or project-name policy.
/// Generated pairs are the sole hue source. The finite immutable table builds
/// eight SwiftUI colours once; render/Canvas callers only perform lookups.
enum ProviderIdentityPalette {
    enum Identity: String, CaseIterable { case claude, codex, gemini, other }

    /// Preserve the transcript's existing provider aliases at the shared join.
    /// Call only with provider fields, never arbitrary project or user text.
    static func identity(named name: String) -> Identity {
        let n = name.lowercased()
        if n.contains("claude") { return .claude }
        if n.contains("codex") || n.contains("gpt") || n.contains("openai") { return .codex }
        if n.contains("gemini") { return .gemini }
        return .other
    }

    private struct Pair {
        let light: Color
        let dark: Color
        init(_ lightHex: String, _ darkHex: String) {
            light = Color(hex: lightHex)
            dark = Color(hex: darkHex)
        }
    }
    private static let colours: [Identity: Pair] = [
        .claude: Pair(DesignTokens.Provider.Claude.lightHex, DesignTokens.Provider.Claude.darkHex),
        .codex: Pair(DesignTokens.Provider.Codex.lightHex, DesignTokens.Provider.Codex.darkHex),
        .gemini: Pair(DesignTokens.Provider.Gemini.lightHex, DesignTokens.Provider.Gemini.darkHex),
        .other: Pair(DesignTokens.Provider.Other.lightHex, DesignTokens.Provider.Other.darkHex),
    ]
    static func color(_ name: String, dark: Bool) -> Color {
        // Usage and graph wire IDs are exact. Transcript aliases are a separate
        // presentation policy and must not recolour an unknown chart series.
        let pair = colours[Identity(rawValue: name) ?? .other] ?? colours[.other]!
        return dark ? pair.dark : pair.light
    }
}
