import AppKit
import SwiftUI

/// Component evidence only: actual row and AppKit tab renderers, fixture data,
/// no owner state, subprocesses, preference writes or assembled-window claim.
enum BadgeIconSnapshotCatalog {
    static var names: [String] {
        var result: [String] = []
        for level in ChatColourLevel.allCases {
            for theme in ["light", "dark"] {
                for width in [58, 258, 320] {
                    result.append("badge-sidebar-\(width)-\(level.rawValue)-\(theme).png")
                }
                for style in ["glass", "underline"] {
                    for mode in ["titles", "icons"] {
                        result.append("badge-tabs-\(style)-\(mode)-\(level.rawValue)-\(theme).png")
                    }
                }
            }
        }
        return result
    }
}

extension Snapshot {
    static func renderBadgeIconSamples(into dir: String) {
        let prior = ThemeStore.verificationOverride
        ThemeStore.verificationOverride = nil
        defer { ThemeStore.verificationOverride = prior }
        for level in ChatColourLevel.allCases {
            for dark in [false, true] {
                let theme = dark ? "dark" : "light"
                let scheme: ColorScheme = dark ? .dark : .light
                let palette = TranscriptPalette(.init(dark: dark, accent: .systemPurple, status: .standard, theme: nil))
                for width in [58, 258, 320] {
                    shot("badge-sidebar-\(width)-\(level.rawValue)-\(theme)", into: dir,
                         size: CGSize(width: width, height: 304)) {
                        BadgeProjectRowsSnapshot(width: width, level: level, palette: palette)
                            .preferredColorScheme(scheme)
                    }
                }
                for style in [ToolbarChromeStyle.glass, .underline] {
                    for iconsOnly in [false, true] {
                        let mode = iconsOnly ? "icons" : "titles"
                        shot("badge-tabs-\(style.rawValue)-\(mode)-\(level.rawValue)-\(theme)", into: dir,
                             size: CGSize(width: 1440, height: 520)) {
                            BadgeTabMatrixSnapshot(level: level, style: style, dark: dark, iconsOnly: iconsOnly)
                                .preferredColorScheme(scheme)
                        }
                    }
                }
            }
        }
    }
}

private struct BadgeProjectRowsSnapshot: View {
    let width: Int
    let level: ChatColourLevel
    let palette: TranscriptPalette
    private let samples: [(String, String, TranscriptPalette.Token?)] = [
        ("Build", "active", .info), ("Approve", "needs attention", .warn),
        ("Fix check", "failed", .bad), ("Read note", "unread", .info),
        ("Resting", "idle", nil),
    ]
    var body: some View {
        VStack(spacing: 8) {
            ForEach(Array(samples.enumerated()), id: \.offset) { _, sample in
                let neutral = level == .calm || level == .off
                let seed = sample.2.map { neutral ? palette.color(.meta) : palette.color($0) } ?? palette.color(.meta)
                let ink = Color(nsColor: legible(seed, on: palette.background, min: 3))
                if width == 58 {
                    CompactProjectRow(name: sample.0, detail: "Fixture state", dotColor: ink,
                        statusText: sample.1, terminalLive: false, boardUnread: 0,
                        avatar: ProjectAvatar(colorHex: "5278AB", monogram: String(sample.0.prefix(1)), size: 28))
                } else {
                    ProjectRow(name: sample.0, detail: "Fixture state", dotColor: ink,
                        statusText: sample.1,
                        avatar: ProjectAvatar(colorHex: "5278AB", monogram: String(sample.0.prefix(1)), size: 18))
                        .padding(.horizontal, 10)
                }
            }
        }
        .frame(width: CGFloat(width), height: 304)
        .background(Color(nsColor: palette.background))
    }
}

private struct BadgeTabMatrixSnapshot: View {
    let level: ChatColourLevel
    let style: ToolbarChromeStyle
    let dark: Bool
    let iconsOnly: Bool
    private var items: [ChatTabStrip.Item] {
        [
            .init(id: 0, title: ChatAgentPrefs.label("claude"), agent: "claude", busy: true),
            .init(id: 1, title: "Codex", agent: "codex", busy: true),
            .init(id: 2, title: ChatAgentPrefs.label("gemini"), agent: "gemini", busy: false),
            .init(id: 3, title: "Antigravity", agent: "antigravity", busy: false),
            .init(id: 4, title: "Grok", agent: "grok", busy: false),
            .init(id: 5, title: "Local model", agent: "local", busy: true, modelLabel: "fixture:8b"),
            .init(id: 6, title: "Local (no model)", agent: "local", busy: false),
            .init(id: 7, title: "Custom", agent: "acp:fixture", busy: false),
            .init(id: 8, title: "Unknown", agent: "future", busy: false),
            .init(id: 9, title: "Developer", agent: "codex", busy: true, roleID: "developer"),
            .init(id: 10, title: "fixture.swift", agent: "", busy: true, filePath: "fixture.swift"),
        ]
    }
    var body: some View {
        VStack(alignment: .leading, spacing: 6) {
            Text("Actual native chips: each identity selected once").font(.caption).padding(.leading, 8)
            ForEach(items.map(\.id), id: \.self) { selected in
                BadgeNativeStripSnapshot(items: items, selected: selected, level: level,
                    style: style, dark: dark, iconsOnly: iconsOnly)
                    .frame(height: 36)
            }
        }
        .padding(8)
        .frame(width: 1440, height: 520)
        .themedSurface(.base, fallback: Color(nsColor: .windowBackgroundColor))
    }
}

private struct BadgeNativeStripSnapshot: NSViewRepresentable {
    let items: [ChatTabStrip.Item]
    let selected: Int
    let level: ChatColourLevel
    let style: ToolbarChromeStyle
    let dark: Bool
    let iconsOnly: Bool
    func makeNSView(context: Context) -> ChatTabBarContainerView { ChatTabBarContainerView() }
    func updateNSView(_ view: ChatTabBarContainerView, context: Context) {
        view.apply(items: items, selected: selected, paneKey: "badge-icon-fixture-\(selected)",
            accent: .systemPurple, style: style, dark: dark, canStartDrag: false,
            onSelect: { _ in }, onClose: { _ in }, onAdd: {}, closable: { _ in true },
            onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil },
            iconsOnly: iconsOnly, colourLevel: level)
    }
    func sizeThatFits(_ proposal: ProposedViewSize, nsView: ChatTabBarContainerView, context: Context) -> CGSize? {
        CGSize(width: proposal.width ?? 1424, height: 36)
    }
}
