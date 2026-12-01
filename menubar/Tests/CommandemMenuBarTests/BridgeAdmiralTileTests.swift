import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Mission m-e1c2f028 task 3: the Bridge's Admiral tile observes the Admiral
/// status store in its own small view, so a status update (polled every 60 s
/// on main) re-evaluates that tile and not the whole Bridge body.
@MainActor
final class BridgeAdmiralTileTests: XCTestCase {
    private func source(_ name: String) throws -> String {
        let url = URL(fileURLWithPath: #filePath)
            .deletingLastPathComponent().deletingLastPathComponent().deletingLastPathComponent()
            .appendingPathComponent("Sources/CommandemMenuBar/\(name)")
        return try String(contentsOf: url, encoding: .utf8)
    }

    private final class OffscreenWindow: NSWindow {
        override var canBecomeKey: Bool { false }
        override var canBecomeMain: Bool { false }
        override func constrainFrameRect(_ rect: NSRect, to screen: NSScreen?) -> NSRect {
            NSRect(origin: NSPoint(x: -20000, y: -20000), size: rect.size)
        }
    }

    /// Cheap pin: BridgePane.swift must not name the store at all.
    func testBridgePaneSourceDoesNotReferenceTheAdmiralStore() throws {
        let pane = try source("BridgePane.swift")
        XCTAssertFalse(pane.contains("AdmiralStatusStore"),
                       "Bridge's body must not observe AdmiralStatusStore; BridgeAdmiralTile does")
        let tile = try source("BridgeAdmiralTile.swift")
        XCTAssertTrue(tile.contains("@ObservedObject"), "the tile view owns the observation")
    }

    /// Behavior pin: a status change re-evaluates the tile, not BridgeView.
    func testStatusChangeReevaluatesTheTileButNotTheBridge() async throws {
        let suite = "commandem.test.bridgeadmiraltile.\(UUID().uuidString)"
        let defaults = try XCTUnwrap(ScratchDefaults(suiteName: suite))
        defer { defaults.removePersistentDomain(forName: suite) }
        let model = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults),
                                   synchronizeManifestPreferences: false,
                                   manifestMirrorSync: { _ in XCTFail("fixture must not synchronize manifests") })
        let store = AdmiralStatusStore.shared
        let prior = store.phase
        defer { store.setPhaseForPreview(prior) }
        store.setPhaseForPreview(.loaded(AdmiralSnapshotCatalog.fixture))
        let tile = AdmiralTile.make(phase: store.phase, now: BridgeFixtures.now)
        let host = NSHostingView(rootView: AnyView(
            BridgePaneView(model: model, paneHost: WorkPaneHost(), previewInput: BridgeFixtures.dashboardCommandBusy,
                           previewAvatars: BridgeFixtures.avatars, previewNow: BridgeFixtures.now,
                           previewRolePayload: RolesSettingsPayload.fixture,
                           previewAdmiral: tile, previewAdmiralLines: ["fixture"])
            .defaultAppStorage(defaults).frame(width: 980, height: 900)))
        host.frame = NSRect(x: 0, y: 0, width: 980, height: 900)
        let window = OffscreenWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        window.setIsVisible(true)
        for _ in 0..<10 {
            host.layoutSubtreeIfNeeded()
            try await Task.sleep(for: .milliseconds(50))
        }
        XCTAssertGreaterThan(RenderWatch.evaluationCount(for: "BridgeView"), 0, "fixture invalid: Bridge never rendered")
        let bridgeBefore = RenderWatch.evaluationCount(for: "BridgeView")
        let tileBefore = RenderWatch.evaluationCount(for: "BridgeAdmiralTile")

        let paused = AdmiralStatus(state: .paused, generatedAt: BridgeFixtures.now, lastTick: nil, nextWake: nil,
                                   landedToday: 7, escalations: [], sources: [])
        store.setPhaseForPreview(.loaded(paused))
        for _ in 0..<10 {
            host.layoutSubtreeIfNeeded()
            try await Task.sleep(for: .milliseconds(50))
        }
        XCTAssertGreaterThan(RenderWatch.evaluationCount(for: "BridgeAdmiralTile"), tileBefore,
                             "the tile must re-evaluate on a status change")
        XCTAssertEqual(RenderWatch.evaluationCount(for: "BridgeView"), bridgeBefore,
                       "a status change must not re-evaluate the Bridge body")
    }
}
