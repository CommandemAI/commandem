import SwiftUI

// The read-only Bots screen, reached from Fleet. Templates with version and a
// Built-in / Yours badge, then Loadout names. Loading, empty and error states
// are distinct; a failed read never shows as an empty list. All wording comes
// from MobileBotsScreen.
struct MobileBotsView: View {
    @EnvironmentObject var api: CommandemAPI
    @Environment(\.mobileTheme) private var mobileTheme
    @StateObject private var model = MobileBotsModel()
    /// Same cadence as the web Bots poll.
    private static let pollSeconds: UInt64 = 30

    var body: some View {
        let screen = model.screen
        List {
            if screen.phase == .loading {
                Section { ProgressView("Loading…").accessibilityIdentifier("bots.loading") }
            }
            if let message = screen.failureMessage {
                Section {
                    Text(message).foregroundStyle(StatusPalette.bad(theme: mobileTheme))
                    Button("Try again") { Task { await load() } }
                    Text("Check that Commandem is still running on your Mac.")
                        .font(.footnote).foregroundStyle(.secondary)
                }
                .accessibilityIdentifier("bots.error")
            }
            if let message = screen.staleMessage {
                Section {
                    Text(message).font(.footnote).foregroundStyle(StatusPalette.info(theme: mobileTheme))
                }
                .accessibilityIdentifier("bots.stale")
            }
            if screen.hasData {
                Section(MobileBotsScreen.templatesHeading) {
                    if let empty = screen.templatesEmptyMessage {
                        Text(empty).foregroundStyle(.secondary).accessibilityIdentifier("bots.templates.empty")
                    }
                    ForEach(screen.templateRows, id: \.name) { row in
                        VStack(alignment: .leading, spacing: 3) {
                            HStack(spacing: 8) {
                                Text(row.name).font(.body.weight(.semibold))
                                badge(row.badge)
                            }
                            Text(row.versionLine).font(.caption).foregroundStyle(.secondary)
                            if let description = row.description {
                                Text(description).font(.caption).foregroundStyle(.secondary)
                            }
                        }
                        .padding(.vertical, 2)
                        .accessibilityElement(children: .combine)
                        .accessibilityIdentifier("bots.template.\(row.name)")
                    }
                }
                Section(MobileBotsScreen.loadoutsHeading) {
                    if let empty = screen.loadoutsEmptyMessage {
                        Text(empty).foregroundStyle(.secondary).accessibilityIdentifier("bots.loadouts.empty")
                    }
                    ForEach(screen.loadoutRows, id: \.id) { row in
                        HStack(spacing: 8) {
                            Text(row.name).font(.body)
                            if let tag = row.badge { badge(tag) }
                        }
                        .accessibilityIdentifier("bots.loadout.\(row.id)")
                    }
                }
                Section {
                    Text(MobileBotsScreen.readOnlyNote)
                        .font(.footnote).foregroundStyle(.secondary)
                }
            }
        }
        .listStyle(.insetGrouped)
        .mobileThemedScrollableBackground()
        .accessibilityIdentifier("bots.list")
        .loadedMarker("bots.loaded", when: screen.phase != .loading)
        .navigationTitle(MobileBotsScreen.title)
        .navigationBarTitleDisplayMode(.inline)
        .refreshable { await load() }
        .task {
            // Cancelled with the view, so the poll dies with the screen.
            while !Task.isCancelled {
                await load()
                try? await Task.sleep(nanoseconds: Self.pollSeconds * 1_000_000_000)
            }
        }
    }

    private func load() async { await model.refresh { try await api.bots() } }

    private func badge(_ text: String) -> some View {
        let tint = text == "Yours" ? StatusPalette.info(theme: mobileTheme) : Color.secondary
        return Text(text)
            .font(.caption2.weight(.semibold))
            .foregroundStyle(tint)
            .padding(.horizontal, 6).padding(.vertical, 1)
            .background(Capsule().fill(tint.opacity(0.18)))
    }
}
