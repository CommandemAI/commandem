import SwiftUI

/// The Bridge's Admiral tile in its own view (Mission m-e1c2f028). It alone
/// observes AdmiralStatusStore, so the 60 s status poll re-evaluates this tile
/// and not the whole Bridge body. In a fixed (snapshot) Bridge the tile shows
/// the preview tile, or nothing when none is given.
struct BridgeAdmiralTile: View {
    var fixed = false
    var previewTile: OverviewTile? = nil
    var previewLines: [String] = []
    let now: Date
    var open: () -> Void = {}
    @ObservedObject var store: AdmiralStatusStore = .shared

    /// The Bridge poll's status refresh, kept here so the pane never names the store.
    static func refresh(commandemPath: String?) async {
        await AdmiralStatusStore.shared.refresh(commandemPath: commandemPath)
    }

    var body: some View {
        let _ = RenderWatch.tick("BridgeAdmiralTile")
        let tile = fixed ? previewTile : AdmiralTile.make(phase: store.phase, now: now)
        let lines = fixed ? previewLines : AdmiralTile.extraLines(phase: store.phase, now: now)
        if let tile {
            DashTile(tile: tile, role: .filter(selected: false, action: open)) {
                AdmiralTileLines(lines: lines)
            }
        }
    }
}
