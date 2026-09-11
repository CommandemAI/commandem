import Foundation

/// SnoozePrefs: the app-side view of the snooze default + the duration menu
/// (audit phase 131). The CLI has had `snooze_duration` in settings.toml all
/// along; the app hard-coded "24h" at eight dispatch sites and offered no
/// choice. Every site now routes through here: the DEFAULT honors the
/// adopted pref, and the surfaces that can host a submenu offer the fixed
/// duration set (Go syntax -- hours only, since Go durations have no days).
enum SnoozePrefs {
    /// The dispatch default: the adopted settings.toml pref, else 24h.
    static var defaultDuration: String { PrefsSync.snoozeDuration }

    /// The submenu set: label + Go duration. Small and fixed on purpose
    /// (menus build eagerly; a custom-duration field stays a CLI affair:
    /// `commandem snooze --for 90m`).
    static let options: [(label: String, duration: String)] = [
        ("1 hour", "1h"), ("4 hours", "4h"), ("24 hours", "24h"), ("3 days", "72h"),
    ]

    static func label(for duration: String) -> String {
        options.first(where: { $0.duration == duration })?.label ?? duration
    }
}
