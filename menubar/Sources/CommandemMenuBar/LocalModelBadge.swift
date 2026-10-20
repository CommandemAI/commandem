import SwiftUI

/// Shared presentation for the configured OpenAI-compatible server. The Local
/// agent name is not proof that a configured URL runs on this Mac or is free.
enum LocalModelBadge {
    static let symbolName = "desktopcomputer"
    static let accessibilityLabel = "Local server"
    static let tooltip = "Served by the configured OpenAI-compatible server, which may be remote or metered."
    static let inlineSuffix = " (Local)"
    static func inlineTier(_ tier: String) -> String {
        tier.isEmpty ? "" : " · " + tier.prefix(1).uppercased() + tier.dropFirst()
    }
}
