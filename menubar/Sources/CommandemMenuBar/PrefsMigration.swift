import Foundation

// PrefsMigration carries the user's saved menu-bar preferences across the
// Commandem -> Commandem rename. Every UserDefaults key was renamed from the
// "commandem." namespace to "commandem." (accent, theme, pane splits, pinned
// projects, chat prefs, ...). Without this, the rename would silently reset
// every setting to its default on first launch of the renamed app.
//
// It runs ONCE at app init (before any @AppStorage read): for each legacy
// "commandem.<key>" value, if the new "commandem.<key>" is unset, copy it over.
// Generic (iterates the defaults) so it needs no per-key list and can't drift
// out of sync with the code. Idempotent -- a second run finds the new keys
// already set and does nothing. The legacy keys are LEFT in place (harmless, a
// few KB) so a downgrade to an older build still finds its settings.
enum PrefsMigration {
    static let legacyPrefix = "commandem."
    static let newPrefix = "commandem."

    static func run(_ defaults: UserDefaults = .standard) {
        for (key, value) in defaults.dictionaryRepresentation() where key.hasPrefix(legacyPrefix) {
            let newKey = newPrefix + key.dropFirst(legacyPrefix.count)
            if defaults.object(forKey: newKey) == nil {
                defaults.set(value, forKey: newKey)
            }
        }
    }
}
