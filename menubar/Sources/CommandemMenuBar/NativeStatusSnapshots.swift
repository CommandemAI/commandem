#if DEBUG
import AppKit
import SwiftUI

/// Owned real components, not an assembled window or a provider session.
enum NativeStatusSnapshotCatalog {
    static var names: [String] {
        StatusPaletteStyle.allCases.flatMap { status in
            ["light", "dark"].flatMap { theme in
                ["glass", "underline"].map { "status-native-\(status.rawValue)-\($0)-\(theme).png" }
            }
        }
    }
}

extension Snapshot {
    static func renderNativeStatusSamples(into dir: String) {
        let previous = ThemeStore.verificationOverride
        ThemeStore.verificationOverride = nil
        defer { ThemeStore.verificationOverride = previous }
        for status in StatusPaletteStyle.allCases {
            let suite = "native-status-snapshot-" + UUID().uuidString
            guard let defaults = ScratchDefaults(suiteName: suite) else { continue }
            // Fixture setup only. Production leaves receive these values.
            defaults.set(ChatColourLevel.vivid.rawValue, forKey: TranscriptLookPrefs.colourKey)
            defaults.set(status.rawValue, forKey: StatusPalette.styleKey)
            defer { defaults.removePersistentDomain(forName: suite) }
            for dark in [false, true] {
                let input = NativeStatusSheetInput(status: status, dark: dark)
                for style in [ToolbarChromeStyle.glass, .underline] {
                    shot("status-native-\(status.rawValue)-\(style.rawValue)-\(dark ? "dark" : "light")", into: dir,
                         size: CGSize(width: 1120, height: 420)) {
                        NativeStatusSheet(input: input, style: style)
                            .defaultAppStorage(defaults)
                            .preferredColorScheme(dark ? .dark : .light)
                    }
                }
            }
        }
    }
}

private struct NativeStatusSheetInput {
    let status: StatusPaletteStyle
    let dark: Bool
    let rows: [Row]
    let tabs: [ChatTabStrip.Item]
    struct Row: Identifiable {
        let id: Int
        let name: String
        let label: String
        let signal: IconStatusBadgeSignal
        let ink: Color
    }
    @MainActor init(status: StatusPaletteStyle, dark: Bool) {
        self.status = status; self.dark = dark
        // Same shared production priority and colour rule as the real sidebar.
        let values: [(String, String, IconStatusBadgeSignal)] = [
            ("Attention", "needs attention", .project(attention: true, waiting: true, active: true)),
            ("Waiting", "waiting for input", .project(attention: false, waiting: true, active: true)),
            ("Working", "active", .project(attention: false, waiting: false, active: true)),
            ("Idle", "idle", .project(attention: false, waiting: false, active: false)),
        ]
        rows = values.enumerated().map { index, value in
            Row(id: index, name: value.0, label: value.1, signal: value.2,
                ink: IconStatusBadgeAppearance.statusColour(signal: value.2, style: status, theme: nil))
        }
        tabs = [
            .init(id: 0, title: "Working", agent: "codex", busy: true, customCaption: true),
            .init(id: 1, title: "Pending + busy", agent: "claude", busy: true, customCaption: true, needsYou: true),
            .init(id: 2, title: "Pending idle", agent: "gemini", busy: false, customCaption: true, needsYou: true),
            .init(id: 3, title: "Idle", agent: "antigravity", busy: false, customCaption: true),
            .init(id: 4, title: "fixture.swift", agent: "", busy: true, filePath: "fixture.swift", needsYou: true),
        ]
    }
}

private struct NativeStatusSheet: View {
    let input: NativeStatusSheetInput
    let style: ToolbarChromeStyle
    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Text("Actual status components · \(input.status.label) · \(style.rawValue) · Vivid · \(input.dark ? "dark" : "light")")
                .font(.headline)
            Text("Synthetic rows. Native tabs select Working, then Pending idle. No provider usage.")
                .font(.caption).foregroundStyle(.secondary)
            ForEach([0, 2], id: \.self) { selected in
                NativeStatusStrip(input: input, style: style, selected: selected).frame(height: 36)
            }
            HStack(alignment: .top, spacing: 24) {
                VStack(alignment: .leading, spacing: 6) {
                    Text("Compact 58 pt + expanded 258 pt").font(.caption)
                    HStack(alignment: .top, spacing: 12) {
                        VStack(spacing: 6) {
                            ForEach(input.rows) { row in
                                CompactProjectRow(name: row.name, detail: row.label, dotColor: row.ink,
                                    statusText: row.label, statusBadgeState: row.signal.state,
                                    terminalLive: false, boardUnread: 0,
                                    avatar: ProjectAvatar(colorHex: "5278AB", monogram: String(row.name.prefix(1)), size: 28))
                                    .frame(height: 44)
                            }
                        }.frame(width: 58)
                        VStack(spacing: 6) {
                            ForEach(input.rows) { row in
                                ProjectRow(name: row.name, detail: row.label, dotColor: row.ink,
                                    statusText: row.label, statusBadgeState: row.signal.state,
                                    avatar: ProjectAvatar(colorHex: "5278AB", monogram: String(row.name.prefix(1)), size: 18))
                                    .padding(.horizontal, 10).frame(height: 44)
                            }
                        }.frame(width: 258)
                    }
                    .background(Surface.sidebar.color ?? Color(nsColor: .windowBackgroundColor))
                }
                VStack(alignment: .leading, spacing: 8) {
                    Text("Attention wins over waiting and working.")
                    Text("Waiting wins over working.")
                    Text("Pending idle stays visible. Idle has no badge.")
                    Text("File tab is the opposite: no chat-state badge.")
                }.font(.caption).foregroundStyle(.secondary).padding(.top, 28)
            }
        }
        .padding(16).frame(width: 1120, height: 420, alignment: .topLeading)
        .background(Color(nsColor: .windowBackgroundColor))
    }
}

private struct NativeStatusStrip: NSViewRepresentable {
    let input: NativeStatusSheetInput
    let style: ToolbarChromeStyle
    let selected: Int
    func makeNSView(context: Context) -> ChatTabBarContainerView { ChatTabBarContainerView() }
    func updateNSView(_ view: ChatTabBarContainerView, context: Context) {
        view.apply(items: input.tabs, selected: selected, paneKey: "native-status-fixture-\(selected)",
            accent: .systemPurple, style: style, dark: input.dark, canStartDrag: false,
            onSelect: { _ in }, onClose: { _ in }, onAdd: {}, closable: { _ in true },
            onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil },
            colourLevel: .vivid, statusStyle: input.status)
    }
    func sizeThatFits(_ proposal: ProposedViewSize, nsView: ChatTabBarContainerView, context: Context) -> CGSize? {
        CGSize(width: proposal.width ?? 1088, height: 36)
    }
}
#endif
