import Foundation

/// First-run defaults for a FRESH install only (owner decision 2026-12-10:
/// "optimized settings for minimal annoyance and the most impressive app",
/// superseding the 2026-12-06 "tester defaults stay safe" note).
///
/// Mechanism: the code-level fallbacks (`?? "system"`, `@AppStorage` literals)
/// stay as they are, so an existing user who never touched a setting keeps
/// what they see today. Instead, on a domain that holds no Commandem key at
/// all, the opinionated values are WRITTEN once as ordinary stored values.
/// Each key is written only when absent; stored keys and raw values are the
/// existing ones. Permission mode is not seeded: Full auto
/// (`bypassPermissions` + the `full` tier, sandbox kept) is already the
/// code default, and YOLO stays an explicit per-tab opt-in.
enum FreshInstallDefaults {
    /// Never seeded (owner, 2026-12-10).
    static let neverSeeded: Set<String> = [
        "commandem.chatAllowElevated", "commandem.chatAllowOverride",
        "commandem.showAllAgents", "commandem.skipBranchMergeConfirm",
    ]

    static var values: [String: Any] {
        var v: [String: Any] = [
            TranscriptLookPrefs.densityKey: "relaxed",
            TranscriptLookPrefs.columnKey: "leading",
            TranscriptLookPrefs.measureKey: 0,
            TranscriptLookPrefs.userFillKey: "solid",
            TranscriptLookPrefs.agentFillKey: "none",
            "commandem.sidebarGroup": "groups",
            "commandem.sortMode": "recent",
            "commandem.tabBarIconsOnly": true,
            PlanViewMode.storageKey: PlanViewMode.timeline.rawValue,
            ChatModelPrefs.defaultKey: "opus",
            ChatEffortPrefs.defaultKey: "high",
            // Owner 2026-12-10: a flagged Opus turn retries on Sonnet. Must differ
            // from the default model or retryFlaggedOnFallback is a no-op.
            "commandem.flagFallbackModel": "sonnet",
            ChatAutoContinuePrefsKeys.defaultOn: false,
            ChatAutoContinuePrefsKeys.delaySec: 600.0,
            NotificationPreferences.deliveryKey(.plan): NotificationDelivery.silent.rawValue,
            NotificationPreferences.deliveryKey(.blocked): NotificationDelivery.critical.rawValue,
        ]
        if let p = ThemeCatalog.all.first(where: { $0.id == "midnight" }) {
            v[ThemePrefs.modeKey] = p.mode.rawValue
            v[ThemePrefs.accentKey] = p.accent.rawValue
            v[ChatAppearancePrefs.colorKey] = p.bubble
            v[ThemePrefs.presetKey] = p.id
        }
        return v
    }

    /// True when the domain has never held a Commandem preference.
    static func isFresh(_ keys: some Sequence<String>) -> Bool {
        !keys.contains { $0.hasPrefix("commandem.") || $0.hasPrefix("firstRun.") }
    }

    /// Seeds `defaults` when `existingKeys` shows a fresh install. Returns the
    /// keys written (empty for an existing user).
    @discardableResult
    static func seedIfFresh(_ defaults: UserDefaults, existingKeys: [String]) -> [String] {
        guard isFresh(existingKeys) else { return [] }
        var written: [String] = []
        for (k, val) in values.sorted(by: { $0.key < $1.key })
        where defaults.object(forKey: k) == nil && !neverSeeded.contains(k) {
            defaults.set(val, forKey: k)
            written.append(k)
        }
        return written
    }

    /// App launch entry: the persisted app domain only (not registered or
    /// global defaults). Skipped under snapshots and tests.
    static func seedAtLaunch() {
        let env = ProcessInfo.processInfo.environment
        guard env["POLARIS_SNAPSHOT"] == nil, env["XCTestConfigurationFilePath"] == nil,
              let id = Bundle.main.bundleIdentifier else { return }
        let keys = Array((UserDefaults.standard.persistentDomain(forName: id) ?? [:]).keys)
        seedIfFresh(.standard, existingKeys: keys)
    }
}

enum ChatAutoContinuePrefsKeys {
    static let defaultOn = "commandem.chatAutoContinueDefaultOn"
    static let delaySec = "commandem.chat.autoContinueDelaySec"
}
