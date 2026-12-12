#if DEBUG
import AppKit
import SwiftUI

/// The footer menu's rows drawn as a plain list. An open NSMenu cannot be
/// rendered off-screen, so this is what the snapshot shows of it: the same row
/// model the native menu is built from, one text document, submenus indented.
struct ProfileMenuListPreview: View {
    let rows: [ProfileMenuRow]

    static func document(_ rows: [ProfileMenuRow], indent: String = "") -> AttributedString {
        var doc = AttributedString()
        for row in rows {
            switch row.kind {
            case .separator:
                var line = AttributedString("\n")
                line.font = .system(size: 5)
                doc.append(line)
            case .header:
                var line = AttributedString(indent + row.title.uppercased() + "\n")
                line.font = .caption.weight(.semibold)
                line.foregroundColor = .secondary
                doc.append(line)
            case .item:
                let mark = row.checked ? "✓ " : (indent.isEmpty ? "" : "  ")
                let tail = row.submenu.isEmpty ? "" : "  ›"
                var line = AttributedString(indent + mark + row.title + tail + "\n")
                line.font = .body
                if !row.enabled { line.foregroundColor = .secondary }
                doc.append(line)
                if !row.detail.isEmpty {
                    var detail = AttributedString(indent + (row.checked || !indent.isEmpty ? "  " : "") + row.detail + "\n")
                    detail.font = .caption
                    detail.foregroundColor = .secondary
                    doc.append(detail)
                }
                if !row.submenu.isEmpty { doc.append(document(row.submenu, indent: indent + "      ")) }
            }
        }
        return doc
    }

    var body: some View {
        Text(Self.document(rows))
            .frame(maxWidth: .infinity, maxHeight: .infinity, alignment: .topLeading)
            .padding(12)
    }
}

/// Case names, outside the main-actor renderer so the test target can read them.
enum ProfileFooterSnapshotCatalog {
    static let looks: [ChatStylePreset] = [.conversation, .console, .page]
    static let states = ["normal", "at-limit", "update-pending", "no-name"]

    static func names() -> [String] {
        var names: [String] = []
        for look in looks {
            for state in states {
                for scheme in ["light", "dark"] { names.append("profile-footer-\(look.rawValue)-\(state)-\(scheme).png") }
            }
        }
        return names + ["profile-menu-list-light.png", "profile-menu-list-dark.png",
                        "profile-editor-light.png", "profile-editor-dark.png"]
    }
}

extension Snapshot {
    static func profileMenuSampleInput() -> ProfileMenuInput {
        func row(_ provider: String, _ account: String, _ window: String, _ pct: Double?, _ limit: String,
                 cache: String? = "fresh", evidence: String = "reported", resets: String? = nil,
                 asOf: String? = nil) -> FleetUsageRow {
            FleetUsageRow(provider: provider, account: account, kind: "subscription", window: window,
                          evidence: evidence, used_pct: pct, resets_at: resets,
                          // The fixture clock below is 12:00:00Z. Fresh sample rows
                          // carry real age evidence relative to that frozen clock.
                          as_of: asOf ?? (cache == "fresh" ? "2026-11-13T11:59:50Z" : nil), source: "sample",
                          limit_state: limit, cache_state: cache)
        }
        var input = ProfileMenuInput(ownerName: "Alex Rivera", rows: [
            row("claude", "work", "5h", 62, "ok", resets: "2026-11-14T09:00:00Z"),
            row("claude", "work", "7d", 81, "ok", resets: "2026-11-18T09:00:00Z"),
            row("claude", "default", "7d", 12, "ok", cache: "stale", asOf: "2026-11-13T10:05:00Z"),
            row("codex", "default", "7d", 97, "at", resets: "2026-11-16T14:00:00Z"),
            row("gemini", "default", "plan", nil, "unknown", cache: nil, evidence: "unreported"),
            row("antigravity", "default", "plan", nil, "unknown", cache: nil, evidence: "unreported"),
        ], now: ISO8601DateFormatter().date(from: "2026-11-13T12:00:00Z")!, timeZone: TimeZone(identifier: "UTC")!)
        input.defaultAccounts = ["claude": "work"]
        input.accounts = ["claude": ["default", "work"], "codex": ["default"], "gemini": ["default"]]
        return input
    }

    /// 24 footer cases (3 looks, 4 states, light and dark) plus the menu model
    /// as a list. The row takes plain values, so no preference or store is read.
    @MainActor static func renderProfileFooterSamples(into dir: String) {
        let suiteName = "snapshot-profile-footer-" + UUID().uuidString
        guard let defaults = ScratchDefaults(suiteName: suiteName) else { return }
        let prior = TestPrefsOverride.active
        TestPrefsOverride.active = defaults
        defer {
            TestPrefsOverride.active = prior
            defaults.removePersistentDomain(forName: suiteName)
        }
        let at = ProfileFooterSummary(percent: 97, state: .at, provider: "codex", account: "default")
        let near = ProfileFooterSummary(percent: 84, state: .ok, provider: "claude", account: "work")
        for look in ProfileFooterSnapshotCatalog.looks {
            defaults.removePersistentDomain(forName: suiteName)
            look.apply(to: defaults)
            for state in ProfileFooterSnapshotCatalog.states {
                for (scheme, dark) in [("light", false), ("dark", true)] {
                    shot("profile-footer-\(look.rawValue)-\(state)-\(scheme)", into: dir,
                         size: CGSize(width: 240, height: 44)) {
                        ProfileFooterRow(
                            name: state == "no-name" ? "" : "Alex Rivera", emoji: "", colorHex: "#10B981",
                            summary: state == "at-limit" ? at : (state == "update-pending" ? near : ProfileFooterSummary()),
                            updatePending: state == "update-pending")
                            .defaultAppStorage(defaults)
                            .preferredColorScheme(dark ? .dark : .light)
                    }
                }
            }
        }
        renderProfileFooterSwitchSamples(into: dir, defaults: defaults)
        defaults.removePersistentDomain(forName: suiteName)
        defaults.set("Alex Rivera", forKey: UserProfilePrefs.nameKey)
        defaults.set("#10B981", forKey: UserProfilePrefs.colorKey)
        for (scheme, dark) in [("light", false), ("dark", true)] {
            // The two-row avatar/action layout measures 361 pt high at
            // this width. Keep a 400 pt capture canvas around the full editor.
            shot("profile-editor-\(scheme)", into: dir, size: CGSize(width: 380, height: 400)) {
                ProfileEditorSheet().defaultAppStorage(defaults).preferredColorScheme(dark ? .dark : .light)
            }
        }
        let rows = ProfileMenuBuilder.rows(profileMenuSampleInput())
        for (scheme, dark) in [("light", false), ("dark", true)] {
            shot("profile-menu-list-\(scheme)", into: dir, size: CGSize(width: 340, height: 760)) {
                ProfileMenuListPreview(rows: rows).preferredColorScheme(dark ? .dark : .light)
            }
        }
    }

    /// After the owner switches the default account (2026-12-07): the sidebar row
    /// keeps a percent for the account switched to even though it is under the
    /// old 80 percent floor, and the "now use" banner carries a close control.
    /// Control: the row before the switch (97 percent, at risk) is unchanged.
    @MainActor static func renderProfileFooterSwitchSamples(into dir: String, defaults: UserDefaults) {
        func row(_ account: String, _ pct: Double, _ limit: String) -> FleetUsageRow {
            FleetUsageRow(provider: "claude", account: account, kind: "subscription", window: "7d",
                          evidence: "reported", used_pct: pct, resets_at: nil, as_of: nil, freshness: 0,
                          source: "sample", limit_state: limit, cache_state: "fresh")
        }
        let rows = [row("default", 97, "at"), row("share", 26, "ok")]
        let before = ProfileFooterSummary.make(rows: rows, defaultAccounts: ["claude": "default"], focus: "claude")
        let after = ProfileFooterSummary.make(rows: rows, defaultAccounts: ["claude": "share"], focus: "claude")
        for (scheme, dark) in [("light", false), ("dark", true)] {
            for (name, summary) in [("before", before), ("after", after)] {
                shot("profile-footer-switch-\(name)-\(scheme)", into: dir, size: CGSize(width: 240, height: 44)) {
                    ProfileFooterRow(name: "Alex Rivera", emoji: "", colorHex: "#10B981", summary: summary)
                        .defaultAppStorage(defaults)
                        .preferredColorScheme(dark ? .dark : .light)
                }
            }
            shot("profile-footer-switch-banner-\(scheme)", into: dir, size: CGSize(width: 420, height: 60)) {
                StatusToastView(message: "New \(ProfileUsageText.label("claude")) chats now use share",
                                actionTitle: "Undo", onClose: {})
                    .padding(8)
                    .preferredColorScheme(dark ? .dark : .light)
            }
        }
    }
}
#endif
