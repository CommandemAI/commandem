import DesignTokens
import Foundation

/// The two-tone "Commandem" wordmark (macOS: CommandemWordmark.swift): "Command"
/// in the primary ink, "em" in the accent. This file is the pure mapping, so it
/// is unit-tested without a simulator. The accent hex comes from the shared
/// design tokens (contract/tokens.json -> DesignTokens), never a literal here.
/// A paired-Mac palette, when selected, supplies both inks in its own hex.
enum MobileWordmark {
    static let prefix = "Command"
    static let suffix = "em"
    static var text: String { prefix + suffix }

    /// Token hex for each phone accent choice.
    static func accentHex(_ accent: MobileAccent) -> String {
        switch accent {
        case .blue: return DesignTokens.Accent.blueHex
        case .indigo: return DesignTokens.Accent.indigoHex
        case .purple: return DesignTokens.Accent.purpleHex
        case .teal: return DesignTokens.Accent.tealHex
        case .orange: return DesignTokens.Accent.orangeHex
        case .pink: return DesignTokens.Accent.pinkHex
        }
    }

    /// The suffix ink: the selected Mac palette's accent, else the token hex for
    /// the phone accent.
    static func suffixHex(accent: MobileAccent, theme: MobileTheme?) -> String {
        theme?.accent ?? accentHex(accent)
    }

    /// The prefix ink as a hex, or nil to use the system primary ink (which is
    /// the token text.primary: black in light, white in dark).
    static func prefixHex(theme: MobileTheme?) -> String? {
        theme?.foreground
    }
}
