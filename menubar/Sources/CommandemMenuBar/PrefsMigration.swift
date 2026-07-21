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
        reconcileWindowFrames(defaults)
    }

    // reconcileWindowFrames clears the STALE window-frame autosave keys ONCE.
    // The main window historically had two competing keys -- SwiftUI's
    // WindowGroup(id: "commandem-main") autosave and a manual autosaver under
    // "CommandemMainWindow" -- plus leftover "Polaris*"/"polaris-main" keys from
    // the rename. They diverged, so the window opened at whichever the manual
    // restore forced (a stale off-position frame) instead of where the user left
    // it. The autosaver now shares SwiftUI's "commandem-main" name, so a single
    // key remains; this drops the OTHERS so a stale far-off frame can't win.
    //
    // GUARDED by a one-shot flag: it must NOT run every launch, or it would wipe
    // the user's real saved frame each time and nothing would ever persist. The
    // live "commandem-main" key is intentionally KEPT (it's the single source of
    // truth going forward).
    static func reconcileWindowFrames(_ defaults: UserDefaults = .standard) {
        let flag = "commandem.windowFrameReconciled.v1"
        guard !defaults.bool(forKey: flag) else { return }
        defaults.set(true, forKey: flag)
        for key in defaults.dictionaryRepresentation().keys
            where (key.hasPrefix("NSWindow Frame ") || key.hasPrefix("NSSplitView Subview Frames "))
                && (key.contains("Polaris") || key.contains("polaris-main")
                    || key.contains("CommandemMainWindow")) {
            defaults.removeObject(forKey: key)
        }
    }
}
