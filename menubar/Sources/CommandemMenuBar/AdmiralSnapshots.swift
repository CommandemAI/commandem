import SwiftUI

// Snapshot cases for the Admiral tab header and the Bridge tile (Mission
// m-92ecc379): light and dark, at 980 and 520 points. Fixture data only.
// COMMANDEM_SNAPSHOT_ONLY=admiral renders just these.

enum AdmiralSnapshotCatalog {
    static let widths = [980, 520]
    static var names: [String] {
        var out: [String] = []
        for scheme in ["dark", "light"] {
            for w in widths {
                out.append("admiral-tab-header-\(w)-\(scheme).png")
                out.append("admiral-tile-\(w)-\(scheme).png")
            }
        }
        return out
    }

    static let fixture = AdmiralStatus(
        state: .watching,
        generatedAt: BridgeFixtures.now, lastTick: BridgeFixtures.now.addingTimeInterval(-240), nextWake: nil,
        landedToday: 3,
        escalations: [
            AdmiralEscalation(id: "e1", trigger: "T3", level: 3, project: "Pathem", subject: "Lane stalled",
                              evidence: "no heartbeat for 2h", since: "", sourceRef: "squadron:sq-1"),
            AdmiralEscalation(id: "e2", trigger: "T7", level: 1, project: "Commandem", subject: "Check never failed",
                              evidence: "gate passed on base", since: "", sourceRef: "mission:m-1")],
        sources: [])
}

extension Snapshot {
    static func renderAdmiralSamples(into dir: String) {
        let prior = ThemeStore.verificationOverride
        defer { ThemeStore.verificationOverride = prior }
        for dark in [true, false] {
            let theme = toolbarFixtureThemeForBar(dark: dark)
            ThemeStore.verificationOverride = theme
            let scheme = dark ? "dark" : "light"
            withAppearancePref(dark: dark) {
                for w in AdmiralSnapshotCatalog.widths {
                    let phases: [(String, AdmiralStatusStore.Phase)] = [
                        ("watching", .loaded(AdmiralSnapshotCatalog.fixture)),
                        ("unavailable", .unavailable("commandem: unknown command \"admiral\"")),
                    ]
                    shot("admiral-tab-header-\(w)-\(scheme)", into: dir, size: CGSize(width: CGFloat(w), height: 210)) {
                        VStack(spacing: 0) {
                            AdmiralTabHeader(store: AdmiralStatusStore.fixture(.loaded(AdmiralSnapshotCatalog.fixture)),
                                             deliverer: AdmiralWakeDeliverer.fixture(on: true, undelivered: nil),
                                             commandemPath: nil, deliver: { _ in })
                            Divider()
                            AdmiralTabHeader(store: AdmiralStatusStore.fixture(.unavailable("commandem: unknown command \"admiral\"")),
                                             deliverer: AdmiralWakeDeliverer.fixture(on: false, undelivered: nil),
                                             commandemPath: nil, deliver: { _ in })
                            Divider()
                            AdmiralTabHeader(store: AdmiralStatusStore.fixture(.loaded(AdmiralSnapshotCatalog.fixture)),
                                             deliverer: AdmiralWakeDeliverer.fixture(on: true, undelivered: .init(seq: 7, reason: "the Admiral chat is not running")),
                                             commandemPath: nil, deliver: { _ in })
                            Spacer(minLength: 0)
                        }
                        .themedSurface(.base, fallback: Color.clear).themedForeground()
                        .tint(Color(hex: theme.accent))
                        .preferredColorScheme(dark ? .dark : .light)
                    }
                    let now = BridgeFixtures.now
                    let offline = AdmiralStatus(state: .offline, generatedAt: nil, lastTick: nil, nextWake: nil,
                                                landedToday: 0, escalations: [], sources: [])
                    let paused = AdmiralStatus(state: .paused, generatedAt: now, lastTick: now.addingTimeInterval(-3600), nextWake: nil,
                                               landedToday: 1, escalations: [], sources: [])
                    let cases: [(String, AdmiralStatusStore.Phase)] = [
                        ("a", .loaded(AdmiralSnapshotCatalog.fixture)), ("b", phases[1].1),
                        ("c", .loaded(offline)), ("d", .loaded(paused))]
                    let tiles = cases.map { c -> (OverviewTile, [String]) in
                        var t = AdmiralTile.make(phase: c.1, now: now)
                        t = OverviewTile(id: "admiral-" + c.0, label: t.label, value: t.value, detail: t.detail, systemImage: t.systemImage,
                                         tone: t.tone, unknown: t.unknown, destinationLabel: t.destinationLabel, help: t.help)
                        return (t, AdmiralTile.extraLines(phase: c.1, now: now))
                    }
                    shot("admiral-tile-\(w)-\(scheme)", into: dir, size: CGSize(width: CGFloat(w), height: w > 600 ? 260 : 520)) {
                        DashTileGrid(tiles: tiles.map(\.0)) { tile in
                            DashTile(tile: tile, role: .filter(selected: false, action: {})) {
                                AdmiralTileLines(lines: tiles.first { $0.0.id == tile.id }?.1 ?? [])
                            }
                        }
                        .padding(Space.md)
                        .frame(maxHeight: .infinity, alignment: .top)
                        .themedSurface(.base, fallback: Color.clear).themedForeground()
                        .tint(Color(hex: theme.accent))
                        .preferredColorScheme(dark ? .dark : .light)
                    }
                }
            }
        }
    }
}

extension AdmiralStatusStore {
    /// Snapshot seam: a store frozen in a given phase.
    static func fixture(_ phase: Phase) -> AdmiralStatusStore {
        let s = AdmiralStatusStore(runner: { _ in CommandemExec.Result(ok: false, output: "", stderr: "fixture", exitCode: 1) })
        s.setPhaseForPreview(phase)
        return s
    }
}

extension AdmiralWakeDeliverer {
    /// Snapshot seam: a deliverer frozen with a switch position and an optional undelivered wake.
    static func fixture(on: Bool, undelivered: Undelivered?) -> AdmiralWakeDeliverer {
        let d = AdmiralWakeDeliverer()
        d.setStateForPreview(on: on, undelivered: undelivered)
        return d
    }
}
