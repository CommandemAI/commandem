#if DEBUG
import SwiftUI

// Snapshot cases for the chat tab strip under crowding and the tab search
// list, Midnight and Paper, at 980 and 520 wide. The strip case is a dozen
// plus tabs at their readable minimum with the overflow control; the search
// case renders the popover's list (the popover frame itself is AppKit chrome).
enum ChatTabSearchSnapshotCatalog {
    static let names: [String] = ["chat-tabs-crowded", "chat-tab-search"].flatMap { kind in
        ["midnight", "light"].flatMap { scheme in ["980", "520"].map { "\(kind)-\(scheme)-\($0).png" } }
    } + ["midnight", "light"].map { "chat-tabs-brand-family-\($0)-1200.png" }
        + ["midnight", "light"].map { "chat-tabs-brand-family-cramped-\($0)-520.png" }
        + ["midnight", "light"].map { "chat-tabs-role-handle-\($0)-1200.png" }
        + ["midnight", "light"].map { "chat-tabs-role-handle-cramped-\($0)-520.png" }
        + ["midnight", "light"].map { "chat-tabs-pinned-search-\($0)-520.png" }
        + ["midnight", "light"].map { "chat-tabs-30-icon-only-\($0)-980.png" }
        + ["midnight", "light"].map { "chat-tabs-30-mid-selected-\($0)-520.png" }

    /// Other projects' tabs for the list's second section: live ones from two
    /// projects plus recent ones, and one older than a week (searchable only).
    static func otherTabs(now: Date) -> [ChatTabSearch.OtherTab] {
        func tab(_ project: String, _ id: Int, _ title: String, _ agent: String, _ model: String,
                 ago: TimeInterval, busy: Bool = false, needsYou: Bool = false, failed: Bool = false,
                 color: String) -> ChatTabSearch.OtherTab {
            let item = ChatTabStrip.Item(id: id, title: title, agent: agent, busy: busy, modelLabel: model,
                                         needsYou: needsYou, failed: failed, lastActive: now.addingTimeInterval(-ago))
            return .init(project: project, paneKey: project, tabID: id, item: item,
                         avatar: ProjectAvatar(colorHex: color, monogram: String(project.prefix(1)), size: 14))
        }
        return [tab("Nimbus", 0, ChatAgentPrefs.label("claude") + " Opus", "claude", "Opus 5.5", ago: 40, busy: true, color: "5278AB"),
                tab("Nimbus", 2, "Codex", "codex", "GPT-5.1 Codex", ago: 3 * 3600, color: "5278AB"),
                tab("Orbit SDK", 0, ChatAgentPrefs.label("claude") + " Sonnet", "claude", "Sonnet 5.5", ago: 600, needsYou: true, color: "AB7852"),
                tab("Atlas Docs", 1, "Gemini Pro", "gemini", "Gemini 3 Pro", ago: 2 * 86_400, failed: true, color: "6AAB52"),
                tab("Atlas Docs", 3, "Qwen Coder", "local", "qwen3-coder:30b", ago: 12 * 86_400, color: "6AAB52")]
    }

    /// Brand plus family captions built through the real projection.
    static func brandFamilyItems() -> [ChatTabStrip.Item] {
        let rows: [(String, String)] = [("claude", "claude-opus-5-5"), ("claude", "claude-sonnet-5-5"),
                                        ("claude", "claude-fable-5-0"), ("codex", "gpt-5.1-codex"),
                                        ("gemini", "gemini-3-pro"), ("antigravity", "gemini-3.8-flash-medium"),
                                        ("antigravity", "claude-sonnet-4-6"), ("local", "qwen3-coder:30b"),
                                        ("codex", "gpt-5.6-sol"), ("codex", "gpt-5.1-codex-max"),
                                        ("grok", "grok-code-fast-1"), ("acp:opencode", "anthropic/claude-sonnet-4-5"),
                                        ("acp:copilot", "claude-haiku-4-5")]
        return ChatTabStrip.items(ids: Array(rows.indices), agent: { rows[$0].0 }, busy: { $0 == 1 },
                                  modelLabel: { rows[$0].1 }, name: { _ in .automatic })
    }

    /// Lanes captioned by role and @name: both, @name only, role only, neither.
    static func roleHandleItems() -> [ChatTabStrip.Item] {
        let rows: [(String?, String?)] = [("orchestrator", "commandem-coord"), (nil, "commandem-side"),
                                          ("reviewer", nil), (nil, nil), ("developer", "commandem-claude-18")]
        return ChatTabStrip.items(ids: Array(rows.indices), agent: { $0 == 2 ? "codex" : "claude" }, busy: { $0 == 1 },
                                  modelLabel: { $0 == 2 ? "gpt-5.1-codex" : "claude-opus-5-5" },
                                  name: { _ in .automatic },
                                  roleID: { rows[$0].0 }, handle: { rows[$0].1 })
    }

    /// Thirty tabs: far past what readable captions allow, so the strip shows
    /// icon-only tabs (selected tab keeps icon and close) plus the pinned chevron.
    static func thirtyItems() -> [ChatTabStrip.Item] {
        let agents = ["claude", "codex", "gemini", "antigravity"]
        return (0..<30).map { i in
            ChatTabStrip.Item(id: i, title: i == 0 ? "Admiral" : "Task \(i) review notes", agent: agents[i % 4],
                              busy: i == 3, modelLabel: ["Opus 5.5", "GPT-5.1 Codex", "Gemini 3 Pro", "Default"][i % 4],
                              needsYou: i == 5, failed: i == 7)
        }
    }

    static func items() -> [ChatTabStrip.Item] {
        let agents = ["claude", "codex", "gemini", "antigravity"]
        let titles = ["Admiral", "Fix flaky soak test", "Release notes", "Review pickup rule", "Plan Mission page",
                      "Codex Sol", "Local qwen3-coder", "Bridge lanes", "Verifier journal", "Tab search", "Debrief",
                      "Triage inbox", "Sparkle feed", "Receipts links"]
        let now = Date()
        return titles.enumerated().map { i, title in
            ChatTabStrip.Item(id: i, title: title, agent: agents[i % 4], busy: i == 1 || i == 6,
                              modelLabel: ["Opus 5.5", "GPT-5.1 Codex", "Gemini 3 Pro", "Default"][i % 4],
                              needsYou: i == 3, failed: i == 8,
                              lastActive: i == 12 ? nil : now.addingTimeInterval(-Double(i * i) * 90))
        }
    }
}

extension Snapshot {
    @MainActor
    static func renderChatTabSearchSamples(into dir: String) {
        let prior = ThemeStore.verificationOverride
        defer { ThemeStore.verificationOverride = prior }
        for dark in [true, false] {
            let theme = toolbarFixtureThemeForBar(dark: dark)
            ThemeStore.verificationOverride = theme
            withAppearancePref(dark: dark) {
                for width in [980, 520] {
                    let scheme = dark ? "midnight" : "light"
                    func frame<V: View>(_ v: V) -> some View {
                        v.padding(Space.lg)
                            .frame(maxHeight: .infinity, alignment: .top)
                            .themedSurface(.base, fallback: Color.clear)
                            .themedForeground()
                            .tint(Color(hex: theme.accent))
                            .preferredColorScheme(dark ? .dark : .light)
                    }
                    let items = ChatTabSearchSnapshotCatalog.items()
                    shot("chat-tabs-crowded-\(scheme)-\(width)", into: dir, size: CGSize(width: CGFloat(width), height: 64)) {
                        frame(ChatTabStrip(items: items, selected: 9, onSelect: { _ in }, onClose: { _ in }, onAdd: {}))
                    }
                    if width == 980 {
                        shot("chat-tabs-30-icon-only-\(scheme)-980", into: dir, size: CGSize(width: 980, height: 64)) {
                            frame(ChatTabStrip(items: ChatTabSearchSnapshotCatalog.thirtyItems(), selected: 9,
                                               onSelect: { _ in }, onClose: { _ in }, onAdd: {}))
                        }
                    }
                    if width == 520 {
                        // Mid-strip selection: edge fades on both sides must take the strip's ground
                        // (no pale band in Midnight) and leave the selected tab clear.
                        shot("chat-tabs-30-mid-selected-\(scheme)-520", into: dir, size: CGSize(width: 520, height: 64)) {
                            frame(ChatTabStrip(items: ChatTabSearchSnapshotCatalog.thirtyItems(), selected: 15,
                                               onSelect: { _ in }, onClose: { _ in }, onAdd: {}))
                        }
                        shot("chat-tabs-pinned-search-\(scheme)-520", into: dir, size: CGSize(width: 520, height: 64)) {
                            frame(ChatTabStrip(items: Array(items.prefix(2)), selected: 0,
                                               onSelect: { _ in }, onClose: { _ in }, onAdd: {}))
                        }
                        // Cramped: brand plus family does not fit, so chips show the family alone.
                        shot("chat-tabs-brand-family-cramped-\(scheme)-520", into: dir, size: CGSize(width: 520, height: 64)) {
                            frame(ChatTabStrip(items: ChatTabSearchSnapshotCatalog.brandFamilyItems(), selected: 0,
                                               onSelect: { _ in }, onClose: { _ in }, onAdd: {}))
                        }
                    }
                    if width == 520 {
                        shot("chat-tabs-role-handle-cramped-\(scheme)-520", into: dir, size: CGSize(width: 520, height: 64)) {
                            frame(ChatTabStrip(items: ChatTabSearchSnapshotCatalog.roleHandleItems(), selected: 0,
                                               onSelect: { _ in }, onClose: { _ in }, onAdd: {}))
                        }
                    }
                    if width == 980 {
                        shot("chat-tabs-role-handle-\(scheme)-1200", into: dir, size: CGSize(width: 1200, height: 64)) {
                            frame(ChatTabStrip(items: ChatTabSearchSnapshotCatalog.roleHandleItems(), selected: 0,
                                               onSelect: { _ in }, onClose: { _ in }, onAdd: {}))
                        }
                        shot("chat-tabs-brand-family-\(scheme)-1200", into: dir, size: CGSize(width: 1200, height: 64)) {
                            frame(ChatTabStrip(items: ChatTabSearchSnapshotCatalog.brandFamilyItems(), selected: 0,
                                               onSelect: { _ in }, onClose: { _ in }, onAdd: {}))
                        }
                    }
                    let icons = Dictionary(uniqueKeysWithValues: items.map { ($0.id, AgentIconImages.image(for: $0)) })
                    let others = ChatTabSearch.otherRows(ChatTabSearchSnapshotCatalog.otherTabs(now: Date()))
                    var allIcons = icons
                    for row in others.pool { allIcons[row.id] = AgentIconImages.image(for: row.item) }
                    let model = ChatTabSearchModel(rows: ChatTabSearch.rows(items: Array(items.prefix(2)), selected: 0, project: "Commandem"),
                                                   icons: allIcons, otherShown: others.shown, otherPool: others.pool,
                                                   onSelect: { _ in }, onClose: { _ in }, onDismiss: {})
                    shot("chat-tab-search-\(scheme)-\(width)", into: dir, size: CGSize(width: CGFloat(width), height: 520)) {
                        frame(ChatTabSearchView(model: model).background(.regularMaterial)
                            .clipShape(RoundedRectangle(cornerRadius: 10)).shadow(radius: 6))
                    }
                }
            }
        }
    }
}
#endif
