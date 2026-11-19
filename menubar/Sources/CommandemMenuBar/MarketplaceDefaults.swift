import Foundation

/// The official marketplace registry. One value for the whole product: the Go
/// binary's `defaultRegistryURL` and contract/vocab.json `default_registry_url`
/// carry the same string, and a test on each side asserts they agree. The app
/// uses it whenever the owner has not set their own registry.
enum MarketplaceDefaults {
    static let registryURL = "https://registry.commandem.app"

    /// The owner's registry when set, else the official default.
    static func effectiveRegistry(_ stored: String) -> String {
        let trimmed = stored.trimmingCharacters(in: .whitespacesAndNewlines)
        return trimmed.isEmpty ? registryURL : trimmed
    }
}
