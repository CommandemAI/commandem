import SwiftUI
import XCTest
@testable import CommandemMenuBar

// Empirical probe: is menu content built EAGERLY (during body evaluation /
// layout) or LAZILY (only when the menu is actually presented)?
//
// Why this exists: the RoadmapView restructure (hang capture
// hang_2026-08-09T12-02-35Z_stall-detail:Roadmap -- 244
// PlatformItemList.Item.update, 227 accessibilityEffectiveText) replaces
// ~30 per-row eager `Menu`s with cycle Buttons + `.contextMenu` for direct
// selection. That trade is only a win if `.contextMenu` content is NOT
// built per evaluation the way `Menu` content is. The RenderStormGuard
// comments lump .contextMenu into the "builds eagerly" list from caution;
// this probe MEASURES it on the current OS instead of guessing either way.
//
// The control (Menu) must show >0 content evaluations during an off-screen
// mount, proving the probe can see eager builds at all; the .contextMenu
// case is then a meaningful measurement, not a vacuous zero.
@MainActor
final class MenuLazinessProbeTests: XCTestCase {

    private func pump(_ seconds: TimeInterval = 0.1) {
        RunLoop.main.run(until: Date().addingTimeInterval(seconds))
    }

    final class Driver: ObservableObject {
        @Published var tick = 0
    }

    struct MenuHost: View {
        @ObservedObject var driver: Driver
        let onBuild: () -> Void
        var body: some View {
            VStack {
                Text("tick \(driver.tick)")
                Menu {
                    let _ = onBuild()
                    ForEach(0..<4, id: \.self) { i in
                        Button("item \(i)") {}
                    }
                } label: { Text("status") }
                .menuStyle(.borderlessButton).fixedSize()
            }
        }
    }

    struct ContextMenuHost: View {
        @ObservedObject var driver: Driver
        let onBuild: () -> Void
        var body: some View {
            VStack {
                Text("tick \(driver.tick)")
                Text("badge")
                    .contextMenu {
                        let _ = onBuild()
                        ForEach(0..<4, id: \.self) { i in
                            Button("item \(i)") {}
                        }
                    }
            }
        }
    }

    // Mount off-screen and force an actual RENDER (cacheDisplay), the same
    // discipline as the Snapshot harness -- layoutSubtreeIfNeeded alone does
    // not materialize menu adaptors, which left the first version of this
    // probe blind (both cases skipped).
    private func mountAndTick<V: View>(_ root: V) {
        let hosting = NSHostingView(rootView: root)
        hosting.frame = NSRect(x: 0, y: 0, width: 400, height: 200)
        let window = NSWindow(contentRect: hosting.frame,
                              styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.contentView = hosting
        hosting.layoutSubtreeIfNeeded()
        pump()
        if let rep = hosting.bitmapImageRepForCachingDisplay(in: hosting.bounds) {
            hosting.cacheDisplay(in: hosting.bounds, to: rep)
        }
        pump()
    }

    // Control: Menu content IS built eagerly. If this ever starts skipping,
    // the probe environment went blind and the lazy assertion below would be
    // vacuous -- skip rather than pass.
    func testMenuContentBuildsEagerly() throws {
        var builds = 0
        let driver = Driver()
        let host = MenuHost(driver: driver, onBuild: { builds += 1 })
        mountAndTick(host)
        guard builds > 0 else {
            throw XCTSkip("off-screen host did not build Menu content; probe blind here")
        }
        // Recorded, not asserted: how many times four items get built on one
        // mount (SwiftUI may build more than once per evaluation).
        print("MenuLazinessProbe: Menu content builds on mount = \(builds)")
    }

    // Recursively collect the AppKit class names under a view.
    private func subviewClassNames(_ view: NSView) -> [String] {
        var names: [String] = []
        for sub in view.subviews {
            names.append(NSStringFromClass(type(of: sub)))
            names.append(contentsOf: subviewClassNames(sub))
        }
        return names
    }

    private func looksLikeMenuAdaptor(_ className: String) -> Bool {
        let lower = className.lowercased()
        return lower.contains("popup") || lower.contains("menu")
    }

    // The measurement that decides the RoadmapView design. TWO findings,
    // recorded honestly (2026-08-09, macOS 26.6):
    //
    // 1. The .contextMenu content BUILDER runs eagerly -- once per evaluation,
    //    same rate as Menu's. The "contextMenu is lazy until right-click"
    //    claim is FALSE at the ViewBuilder level on this OS (measured: 2
    //    builds across mount + one parent re-eval, zero presentations). The
    //    RenderStormGuard comment lumping .contextMenu in with Menu was right.
    //
    // 2. BUT a non-presented .contextMenu materializes NO AppKit adaptor view.
    //    A borderlessButton Menu hosts an NSPopUpButton-family adaptor per
    //    row, and that adaptor is where the freeze cost lives
    //    (AppKitPopUpAdaptor.PlatformView.updateNSView ->
    //    PlatformItemList.Item.update -> accessibilityEffectiveText ->
    //    SystemSymbolTextStorage: 244/227/100 samples in the 2026-08-09
    //    Roadmap capture). No adaptor view => none of that class of work can
    //    run while the menu is closed; the eager builder run costs only plain
    //    view-value construction.
    //
    // So the cycle-Button + .contextMenu restructure is sound BECAUSE of
    // finding 2, not the (false) laziness claim. This test pins finding 2.
    func testContextMenuCreatesNoAppKitAdaptorWhileClosed() throws {
        var menuBuilds = 0
        var ctxBuilds = 0
        // Control first: prove the environment materializes Menu adaptors at
        // all, so a zero from the contextMenu host is a real measurement.
        let menuHosting = NSHostingView(rootView: MenuHost(driver: Driver(),
                                                           onBuild: { menuBuilds += 1 }))
        menuHosting.frame = NSRect(x: 0, y: 0, width: 400, height: 200)
        let menuWindow = NSWindow(contentRect: menuHosting.frame,
                                  styleMask: [.borderless],
                                  backing: .buffered, defer: false)
        menuWindow.contentView = menuHosting
        menuHosting.layoutSubtreeIfNeeded()
        pump()
        if let rep = menuHosting.bitmapImageRepForCachingDisplay(in: menuHosting.bounds) {
            menuHosting.cacheDisplay(in: menuHosting.bounds, to: rep)
        }
        pump()
        guard menuBuilds > 0 else {
            throw XCTSkip("off-screen host did not build Menu content; probe blind here")
        }
        let menuAdaptors = subviewClassNames(menuHosting).filter(looksLikeMenuAdaptor)
        guard !menuAdaptors.isEmpty else {
            throw XCTSkip("Menu host materialized no adaptor view; probe blind here")
        }

        let driver = Driver()
        let hosting = NSHostingView(rootView: ContextMenuHost(driver: driver,
                                                              onBuild: { ctxBuilds += 1 }))
        hosting.frame = NSRect(x: 0, y: 0, width: 400, height: 200)
        let window = NSWindow(contentRect: hosting.frame,
                              styleMask: [.borderless],
                              backing: .buffered, defer: false)
        window.contentView = hosting
        hosting.layoutSubtreeIfNeeded()
        pump()
        if let rep = hosting.bitmapImageRepForCachingDisplay(in: hosting.bounds) {
            hosting.cacheDisplay(in: hosting.bounds, to: rep)
        }
        pump()
        // Re-evaluate the parent too: the freeze cost was PER-EVALUATION, so
        // the no-adaptor property must hold across re-evals, not just mount.
        driver.tick += 1
        hosting.layoutSubtreeIfNeeded()
        if let rep = hosting.bitmapImageRepForCachingDisplay(in: hosting.bounds) {
            hosting.cacheDisplay(in: hosting.bounds, to: rep)
        }
        pump()

        // Finding 1, recorded (not load-bearing): the builder DID run eagerly.
        print("MenuLazinessProbe: contextMenu builder runs while closed = \(ctxBuilds) (eager)")
        let ctxAdaptors = subviewClassNames(hosting).filter(looksLikeMenuAdaptor)
        XCTAssertTrue(ctxAdaptors.isEmpty, """
            A closed .contextMenu materialized AppKit menu machinery \
            (\(ctxAdaptors.joined(separator: ", "))). The RoadmapView \
            cycle-button + contextMenu design relies on a closed context menu \
            hosting NO adaptor view (the PlatformItemList/AX-resolution cost \
            class needs one). Re-measure and move to a single shared \
            presentation if this fails on a newer OS.
            """)
    }
}
