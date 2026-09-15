import SwiftUI

// StatusView is the phone home screen: the attention-bucketed cross-project
// view ("what needs me right now?"), pull-to-refresh, tap a project for detail
// + dispatch. Mirrors the CLI/menubar grouping (Go computes the buckets).
struct StatusView: View {
    @EnvironmentObject var api: CommandemAPI
    @Environment(\.mobileTheme) private var mobileTheme
    @State private var data: StatusResponse?
    @State private var error: String?
    @State private var loading = true
    @State private var showSettings = {
        #if DEBUG
        // Simulator screenshot seam: open the real settings sheet without UI
        // automation. Release builds always begin with the sheet closed.
        return ProcessInfo.processInfo.environment["COMMANDEM_IOS_SHOW_SETTINGS"] == "1"
        #else
        return false
        #endif
    }()
    @EnvironmentObject var reach: ReachabilityModel

    var body: some View {
        NavigationStack {
            Group {
                if loading && data == nil {
                    ProgressView("Loading…")
                } else if let data {
                    List {
                        bucket("Needs attention", data.attention, tint: StatusPalette.warn(theme: mobileTheme), showSuggest: true)
                        bucket("Active", data.active, tint: StatusPalette.info(theme: mobileTheme), showSuggest: false)
                        bucket("Idle", data.idle, tint: .secondary, showSuggest: false)
                    }
                    .listStyle(.insetGrouped)
                    .mobileThemedScrollableBackground()
                    .overlay { if allEmpty(data) { emptyState } }
                } else if let error {
                    ContentUnavailableView("Couldn't reach Commandem", systemImage: "wifi.exclamationmark",
                                           description: Text(error))
                }
            }
            .safeAreaInset(edge: .top) {
                ReachabilityBanner(state: reach.state, lastReachable: reach.lastReachable,
                                   onRetry: { Task { await retry() } })
            }
            .navigationTitle("Commandem")
            .navigationDestination(for: Project.self) { p in
                ProjectDetailView(project: p)
            }
            .toolbar {
                ToolbarItem(placement: .topBarTrailing) {
                    Button { showSettings = true } label: {
                        Image(systemName: "paintpalette")
                    }
                    .accessibilityLabel("Appearance and accessibility")
                }
                ToolbarItem(placement: .topBarTrailing) {
                    Menu {
                        Button("Refresh", systemImage: "arrow.clockwise") { Task { await load() } }
                        if api.demo {
                            Button("Exit demo", systemImage: "xmark.circle") { api.signOut() }
                        } else {
                            Button("Sign out", systemImage: "rectangle.portrait.and.arrow.right", role: .destructive) {
                                api.signOut()
                            }
                        }
                    } label: { Image(systemName: "ellipsis.circle") }
                }
            }
            .refreshable { await load() }
            .sheet(isPresented: $showSettings) { SettingsView() }
            // Auto-refresh honoring the server's refresh_ms (its --interval),
            // floor 3s. The .task dies with the view, so no loop outlives it.
            .task { await pollLoop() }
        }
    }

    private func pollLoop() async {
        await load()
        while !Task.isCancelled {
            let ms = max(data?.refreshMs ?? 5000, 3000)
            try? await Task.sleep(for: .milliseconds(ms))
            if Task.isCancelled { return }
            await load()
        }
    }

    private func retry() async {
        await reach.refresh(api)
        await load()
    }

    @ViewBuilder
    private func bucket(_ title: String, _ projects: [Project], tint: Color, showSuggest: Bool) -> some View {
        if !projects.isEmpty {
            Section(header: Text("\(title) (\(projects.count))").foregroundStyle(tint)) {
                ForEach(projects) { p in
                    NavigationLink(value: p) {
                        ProjectRow(project: p, tint: tint, showSuggest: showSuggest)
                    }
                    .mobileThemedRowBackground()
                }
            }
        }
    }

    private var emptyState: some View {
        ContentUnavailableView("Nothing needs you", systemImage: "checkmark.circle",
                               description: Text("No projects are in the attention bucket right now."))
    }

    private func allEmpty(_ d: StatusResponse) -> Bool {
        d.attention.isEmpty && d.active.isEmpty && d.idle.isEmpty
    }

    private func load() async {
        if data == nil { loading = true }
        do {
            let fresh = try await api.status()
            // Change-detected on the BUCKETS: ts changes every fetch, so a
            // whole-payload compare would re-render every poll for nothing.
            if fresh.attention != data?.attention || fresh.active != data?.active
                || fresh.idle != data?.idle {
                data = fresh
            }
            error = nil
        } catch {
            // Keep stale data on a failed background poll.
            if data == nil { self.error = error.localizedDescription }
        }
        loading = false
    }
}

struct ProjectRow: View {
    let project: Project
    let tint: Color
    let showSuggest: Bool
    @Environment(\.mobileTheme) private var mobileTheme

    var body: some View {
        VStack(alignment: .leading, spacing: 3) {
            HStack(spacing: 8) {
                Circle().fill(tint).frame(width: 8, height: 8)
                Text(project.name).font(.body).fontWeight(.medium)
            }
            Text(project.summary).font(.caption).foregroundStyle(.secondary).lineLimit(2)
            if showSuggest, let s = project.suggest, !s.isEmpty {
                Text(s).font(.caption2).foregroundStyle(StatusPalette.warn(theme: mobileTheme)).italic().lineLimit(2)
            }
        }
        .padding(.vertical, 2)
    }
}

// SettingsView owns the phone shell's palette, native fallback appearance,
// accent, and accessible semantic status colors. Editor, terminal, and syntax
// tokens remain desktop-only.
struct SettingsView: View {
    @Environment(\.dismiss) private var dismiss
    @EnvironmentObject private var api: CommandemAPI
    // @AppStorage writes UserDefaults.standard under the same key StatusPalette
    // reads, so flipping this drives the palette on the next view refresh.
    @AppStorage(StatusPalette.colorBlindKey) private var colorBlindSafe = false
    @AppStorage(MobileAppearance.key) private var appearance = MobileAppearance.system.rawValue
    @AppStorage(MobileAccent.key) private var accent = MobileAccent.blue.rawValue
    @AppStorage(MobileThemeSelection.key) private var fullPalette = ""

    var body: some View {
        NavigationStack {
            Form {
                Section("Theme & appearance") {
                    Picker("Palette", selection: $fullPalette) {
                        Text("Phone presets").tag("")
                        if !api.themeCatalog.active.isEmpty {
                            Text("Follow Mac selection").tag(MobileThemeSelection.followMac)
                        }
                        if api.themeCatalog.themes.contains(where: \.isIncluded) {
                            Section("Included") {
                                ForEach(api.themeCatalog.themes.filter(\.isIncluded)) { theme in
                                    themeLabel(theme).tag(theme.id)
                                }
                            }
                        }
                        if api.themeCatalog.themes.contains(where: { !$0.isIncluded }) {
                            Section("Imported from editors") {
                                ForEach(api.themeCatalog.themes.filter { !$0.isIncluded }) { theme in
                                    themeLabel(theme).tag(theme.id)
                                }
                            }
                        }
                    }
                    .pickerStyle(.navigationLink)

                    Picker("Appearance", selection: $appearance) {
                        ForEach(MobileAppearance.allCases) { choice in
                            Text(choice.label).tag(choice.rawValue)
                        }
                    }
                    .pickerStyle(.segmented)
                    .disabled(!fullPalette.isEmpty)

                    Picker("Accent", selection: $accent) {
                        ForEach(MobileAccent.allCases) { choice in
                            Text(choice.label).tag(choice.rawValue)
                        }
                    }
                    .disabled(!fullPalette.isEmpty)

                    if let error = api.themeLoadError {
                        Label("Using the last downloaded themes. \(error)", systemImage: "wifi.slash")
                            .font(.caption)
                            .foregroundStyle(.secondary)
                    } else if api.themeCatalog.themes.isEmpty {
                        ProgressView("Loading palettes…")
                    }
                }
                .mobileThemedRowBackground()
                Section {
                    Toggle("Color-blind-safe colors", isOn: $colorBlindSafe)
                } header: {
                    Text("Accessibility")
                } footer: {
                    Text("Swap the green/red status colors for the Okabe-Ito blue/vermilion set, which stays distinguishable across color-vision types.")
                }
                .mobileThemedRowBackground()
            }
            .mobileThemedScrollableBackground()
            .navigationTitle("Settings")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .confirmationAction) {
                    Button("Done") { dismiss() }
                }
            }
            .task { await api.refreshThemes() }
        }
    }

    private func themeLabel(_ theme: MobileTheme) -> some View {
        HStack {
            Circle().fill(Color(hex: theme.accent)).frame(width: 9, height: 9)
            Text(theme.name)
            Spacer()
            Text(theme.appearance.capitalized).foregroundStyle(.secondary)
        }
    }
}
