import SwiftUI

// The Bridge root tab: four count tiles, then one capped card per active
// project. Counts come from GET /api/bridge (Go); this view recounts nothing.
// Three states are never confused: not read yet ("..."), read and empty
// ("0", drawn quiet), and could not be read ("Unknown" with the reason).
struct MobileBridgeView: View {
    @EnvironmentObject var api: CommandemAPI
    @Environment(\.mobileTheme) private var mobileTheme
    @EnvironmentObject var feed: MobileChangeFeed
    @StateObject private var model = MobileBridgeModel()
    @State private var filter = ""
    let openTab: (MobileRootTab) -> Void

    private var screen: MobileBridgeScreen {
        MobileBridgeScreen(data: model.data, phase: model.phase, error: model.error, filter: filter)
    }

    var body: some View {
        NavigationStack {
            let screen = screen
            ScrollView {
                VStack(alignment: .leading, spacing: 12) {
                    LazyVGrid(columns: [GridItem(.flexible()), GridItem(.flexible())], spacing: 10) {
                        ForEach(screen.tiles, id: \.id) { tile in
                            Button { openTab(tile.id == "waiting" ? .needsYou : .fleet) } label: {
                                tileLabel(tile)
                            }
                            .buttonStyle(.plain)
                            .accessibilityElement(children: .ignore)
                            .accessibilityLabel("\(tile.label): \(tile.value). \(tile.detail)")
                            .accessibilityIdentifier("bridge.tile.\(tile.id)")
                        }
                    }
                    if let message = screen.failureMessage {
                        VStack(alignment: .leading, spacing: 6) {
                            Text(message).foregroundStyle(StatusPalette.bad(theme: mobileTheme))
                            Button("Try again") { Task { await load() } }
                            Text("Check that Commandem is still running on your Mac.")
                                .font(.footnote).foregroundStyle(.secondary)
                        }
                        .accessibilityIdentifier("bridge.error")
                    }
                    if let note = feed.quietNote {
                        Text(note).font(.footnote).foregroundStyle(.secondary)
                            .accessibilityIdentifier("bridge.updating")
                    }
                    if let message = screen.staleMessage {
                        Text(message).font(.footnote).foregroundStyle(StatusPalette.info(theme: mobileTheme))
                            .accessibilityIdentifier("bridge.stale")
                    }
                    ForEach(screen.notes, id: \.self) { note in
                        Text(note).font(.footnote).foregroundStyle(StatusPalette.warn(theme: mobileTheme))
                    }
                    if screen.hasData {
                        Text("Active projects").font(.headline)
                        if let empty = screen.emptyMessage {
                            Text(empty).foregroundStyle(.secondary).accessibilityIdentifier("bridge.empty")
                        }
                        ForEach(screen.cards, id: \.project) { card in cardView(card) }
                        if let more = screen.moreMessage {
                            Text(more + " Every run is listed in Fleet.")
                                .font(.footnote).foregroundStyle(.secondary)
                        }
                    }
                }
                .padding()
            }
            .accessibilityIdentifier("bridge.list")
            // The same system search as Needs you and Chats, so the field takes
            // the themed surface and text colors instead of a bare roundedBorder
            // TextField (solid black in dark).
            .searchable(text: $filter, placement: .navigationBarDrawer(displayMode: .automatic),
                        prompt: "Find a project")
            .textInputAutocapitalization(.never)
            .autocorrectionDisabled()
            .refreshable { await load() }
            .loadedMarker("bridge.loaded", when: model.phase != .loading)
            .navigationTitle("Bridge")
            .navigationBarTitleDisplayMode(.inline)
            .mobileThemedScrollableBackground()
        }
        .task(id: api.activeProfileID) {
            model.reset()
            await load()
        }
        // The change feed refreshes this read: on a `bridge` change, on every
        // connect, and every 15s while the stream is down or unsupported.
        .onChange(of: feed.bridgeTick) { _, _ in Task { await load() } }
    }

    private func load() async { await model.refresh { try await api.bridge() } }

    private func color(_ tone: MobileBridgeTone) -> Color {
        switch tone {
        case .needs: StatusPalette.warn(theme: mobileTheme)
        case .failed: StatusPalette.bad(theme: mobileTheme)
        case .neutral: StatusPalette.info(theme: mobileTheme)
        case .quiet, .loading, .unknown: .secondary
        }
    }

    private func tileLabel(_ tile: MobileBridgeTileView) -> some View {
        VStack(alignment: .leading, spacing: 4) {
            Text(tile.label).font(.caption).foregroundStyle(.secondary)
            Text(tile.value).font(.title.weight(.semibold)).foregroundStyle(color(tile.tone))
            Text(tile.detail).font(.caption2).foregroundStyle(.secondary).lineLimit(2)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(10)
        .background(mobileTheme.map { Color(hex: $0.surfaces.elevated) } ?? Color(.secondarySystemBackground),
                    in: RoundedRectangle(cornerRadius: 10))
    }

    private func cardView(_ card: MobileBridgeCardView) -> some View {
        VStack(alignment: .leading, spacing: 8) {
            Text(card.project).font(.headline)
            HStack(spacing: 6) {
                ForEach(card.chips, id: \.text) { chip in
                    Text(chip.text).font(.caption2)
                        .padding(.horizontal, 6).padding(.vertical, 2)
                        .foregroundStyle(color(chip.tone))
                        .background(color(chip.tone).opacity(0.15), in: Capsule())
                }
            }
            ForEach(Array(card.rows.enumerated()), id: \.offset) { _, row in
                VStack(alignment: .leading, spacing: 1) {
                    Text(row.kindLabel).font(.caption2).foregroundStyle(.secondary)
                    Text(row.title).font(.subheadline)
                    if !row.meta.isEmpty { Text(row.meta).font(.caption2).foregroundStyle(.secondary) }
                }
            }
            if card.hiddenRows > 0 {
                Text("\(card.hiddenRows) more in this project").font(.caption2).foregroundStyle(.secondary)
            }
            HStack {
                if card.hasWaiting {
                    Button("Decide in Needs you") { openTab(.needsYou) }.buttonStyle(.borderedProminent)
                }
                if card.hasRuns { Button("Open in Fleet") { openTab(.fleet) }.buttonStyle(.bordered) }
            }
            .font(.footnote)
        }
        .frame(maxWidth: .infinity, alignment: .leading)
        .padding(10)
        .background(mobileTheme.map { Color(hex: $0.surfaces.elevated) } ?? Color(.secondarySystemBackground),
                    in: RoundedRectangle(cornerRadius: 10))
        .accessibilityIdentifier("bridge.card.\(card.project)")
    }
}
