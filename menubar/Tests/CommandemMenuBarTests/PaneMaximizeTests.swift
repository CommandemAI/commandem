import XCTest
import SwiftUI
import AppKit
@testable import CommandemMenuBar

@MainActor
final class PaneMaximizeTests: XCTestCase {
    private func scratch() throws -> (UserDefaults, String) {
        let name = "commandem.tests.pane-maximize.\(UUID().uuidString)"
        return (try XCTUnwrap(ScratchDefaults(suiteName: name)), name)
    }

    // MARK: state machine

    func testMaximizeThenRestoreViaStrip() {
        var s = PaneLayoutState()
        XCTAssertFalse(s.isMaximized)
        s.maximize(.second)
        XCTAssertEqual(s.maximized, .second)
        s.restore()
        XCTAssertNil(s.maximized)
    }

    func testDividerDoubleClickRestoresBothAndIsNoOpWhenNormal() {
        var s = PaneLayoutState(maximized: .first)
        s.dividerDoubleClick()
        XCTAssertNil(s.maximized)
        s.dividerDoubleClick()
        XCTAssertNil(s.maximized)
    }

    func testHoverButtonMaximizesThenRestoresAndSwitchesPanes() {
        var s = PaneLayoutState()
        s.toggleButton(.first); XCTAssertEqual(s.maximized, .first)
        s.toggleButton(.second); XCTAssertEqual(s.maximized, .second)
        s.toggleButton(.second); XCTAssertNil(s.maximized)
    }

    func testShortcutTogglesTheFocusedPane() {
        var s = PaneLayoutState()
        s.toggleShortcut(focused: .second)
        XCTAssertEqual(s.maximized, .second)
        s.toggleShortcut(focused: .first)
        XCTAssertNil(s.maximized, "any focus restores when maximized")
    }

    func testRawRoundTripAndGarbage() {
        XCTAssertEqual(PaneLayoutState(raw: PaneLayoutState(maximized: .second).raw).maximized, .second)
        XCTAssertNil(PaneLayoutState(raw: "").maximized)
        XCTAssertNil(PaneLayoutState(raw: "bogus").maximized)
    }

    func testMarkerIdsMapToSlots() {
        XCTAssertEqual(PaneSlot(markerID: "primary|alpha"), .first)
        XCTAssertEqual(PaneSlot(markerID: "second|alpha"), .second)
        XCTAssertEqual(PaneSlot(markerID: "companion|alpha"), .second)
        XCTAssertNil(PaneSlot(markerID: "middle|alpha"))
    }

    func testFoldedPaneKeepsOnlyTheStrip() {
        let strip = PaneSplitGeometry.stripThickness
        XCTAssertEqual(PaneSplitGeometry.maximizedFirstSize(available: 800, maximized: .first), 800 - strip)
        XCTAssertEqual(PaneSplitGeometry.maximizedFirstSize(available: 800, maximized: .second), strip)
        XCTAssertEqual(PaneSplitGeometry.maximizedFirstSize(available: 10, maximized: .first), 0)
    }

    // MARK: persistence without per-toggle writes

    func testPersistenceWritesOnceOnFlushNotPerToggle() {
        var writes: [String] = []
        let p = PaneLayoutPersistence(initial: "", delay: 60) { writes.append($0) }
        for raw in ["first", "", "second", "", "first"] { p.schedule(raw) }
        XCTAssertEqual(writes, [], "toggling must not write")
        p.flush()
        XCTAssertEqual(writes, ["first"])
        p.flush()
        XCTAssertEqual(writes, ["first"], "nothing pending, nothing written")
    }

    func testPersistenceSkipsAWriteWhenTheValueSettlesBack() {
        var writes: [String] = []
        let p = PaneLayoutPersistence(initial: "", delay: 60) { writes.append($0) }
        p.schedule("first"); p.schedule("")
        p.flush()
        XCTAssertEqual(writes, [])
    }

    func testDebounceSettlesToOneWrite() {
        var writes: [String] = []
        let done = expectation(description: "settled")
        let p = PaneLayoutPersistence(initial: "", delay: 0.05) { writes.append($0); done.fulfill() }
        p.schedule("first"); p.schedule("second")
        wait(for: [done], timeout: 2)
        XCTAssertEqual(writes, ["second"])
    }

    func testModelNeverTouchesDefaultsUntilFlushThenRestores() throws {
        let (defaults, name) = try scratch()
        defer { defaults.removePersistentDomain(forName: name) }
        let key = PaneLayoutPersistence.defaultsKey
        let model = PaneLayoutModel(defaults: defaults, debounce: 60, observeQuit: false)
        model.focused = .second
        model.toggleShortcut()
        model.toggleButton(.first)
        model.dividerDoubleClick()
        model.toggleShortcut()
        XCTAssertNil(defaults.object(forKey: key), "no preference write per toggle")
        XCTAssertEqual(model.state.maximized, .second)
        model.flush()
        XCTAssertEqual(defaults.string(forKey: key), "second")
        let reopened = PaneLayoutModel(defaults: defaults, debounce: 60, observeQuit: false)
        XCTAssertEqual(reopened.state.maximized, .second)
    }

    // MARK: shortcut + palette registration

    func testShortcutIsRebindableAndInThePalette() throws {
        let action = try XCTUnwrap(KBCommandAction.all.first { $0.command == "pane:toggleMaximize" })
        XCTAssertEqual(action.defaultBinding, KeyBinding(key: "return", cmd: true, shift: true))
        XCTAssertTrue(PaletteTable.rows.contains { $0.command == "pane:toggleMaximize" })
        let url = URL(fileURLWithPath: #filePath).deletingLastPathComponent().deletingLastPathComponent()
            .deletingLastPathComponent().appendingPathComponent("Sources/CommandemMenuBar/CommandemWindow.swift")
        XCTAssertTrue(try String(contentsOf: url, encoding: .utf8).contains("case \"pane:toggleMaximize\""))
    }

    // MARK: snapshot

    func testMaximizedAndStripStatesRender() throws {
        let (scratch, scratchName) = try scratch()
        TestPrefsOverride.active = scratch
        defer { TestPrefsOverride.active = nil; scratch.removePersistentDomain(forName: scratchName) }
        let dir = FileManager.default.temporaryDirectory.appendingPathComponent("pane-max-" + UUID().uuidString)
        try FileManager.default.createDirectory(at: dir, withIntermediateDirectories: true)
        defer { try? FileManager.default.removeItem(at: dir) }
        Snapshot.renderPaneMaximizeSamples(into: dir.path)
        for name in ["pane-maximize-first", "pane-maximize-second", "pane-maximize-normal"] {
            for suffix in ["light", "dark"] {
                let url = dir.appendingPathComponent("\(name)-\(suffix).png")
                let image = try XCTUnwrap(NSImage(contentsOf: url), "missing \(url.lastPathComponent)")
                XCTAssertGreaterThan(image.size.width, 100)
            }
        }
    }

    // MARK: header button (owner 2026-12-09: in the header row, not a floating overlay)

    func testButtonSymbolAndLabelFlipWithState() {
        XCTAssertEqual(PaneMaximizeButtonStyle.symbol(maximized: false), "arrow.up.left.and.arrow.down.right")
        XCTAssertEqual(PaneMaximizeButtonStyle.symbol(maximized: true), "arrow.down.right.and.arrow.up.left")
        XCTAssertEqual(PaneMaximizeButtonStyle.label(maximized: false), "Maximize pane")
        XCTAssertEqual(PaneMaximizeButtonStyle.label(maximized: true), "Restore panes")
    }

    /// Two panes, each with a 32 pt header row. Every maximize button must sit
    /// inside a header row, vertically centered on it, and none may sit in a
    /// pane body. Frames come from layout preferences (LayoutFrameProbe), not the
    /// accessibility tree, which SwiftUI does not publish for an unshown window.
    func testMaximizeButtonSitsInEachHeaderRowAndNothingFloatsOnTheBody() throws {
        _ = NSApplication.shared
        LayoutFrameProbe.enabled = true
        defer { LayoutFrameProbe.enabled = false }
        let (defaults, _) = try scratch()
        let layout = PaneLayoutModel(defaults: defaults, observeQuit: false)
        var frames: [String: CGRect] = [:]
        func pane(_ slot: PaneSlot) -> some View {
            VStack(spacing: 0) {
                HStack { Text("Header"); Spacer(); PaneMaximizeButton() }
                    .padding(.horizontal, 12).frame(height: 32)
                Color.clear
            }
            .environment(\.paneMaximize, PaneMaximizeContext(slot: slot, layout: layout))
        }
        let host = NSHostingView(rootView: DraggableSplit(fraction: .constant(0.5), layout: layout) {
            pane(.first)
        } second: {
            pane(.second)
        }.layoutFrameProbeRoot { frames = $0 })
        host.frame = NSRect(x: 0, y: 0, width: 800, height: 400)
        let window = NSWindow(contentRect: host.frame, styleMask: [.borderless], backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.contentView = host
        defer { window.contentView = nil; window.close() }
        for _ in 0..<20 { RunLoop.current.run(until: Date().addingTimeInterval(0.05)); host.layoutSubtreeIfNeeded() }
        let buttons = frames.filter { $0.key.hasPrefix("pane.maximize.") }
        XCTAssertEqual(buttons.count, 2, "one maximize button per pane header: \(frames.keys.sorted())")
        for (id, frame) in buttons {
            XCTAssertEqual(frame.midY, 16, accuracy: 0.5, "\(id) is centered on the 32 pt header row")
        }
    }
}
