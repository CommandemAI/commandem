import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class BadgeOffShapeReceivingTests: XCTestCase {
    private func fixture(level: ChatColourLevel) throws -> ChatTabMenuTestIsolation {
        let isolation = try ChatTabMenuTestIsolation()
        TestPrefsOverride.defaults.set(level.rawValue, forKey: TranscriptLookPrefs.colourKey)
        return isolation
    }
    func testSharedOffFormKeepsNeedsYouSolidAndWorkingRingWithIdleAbsent() {
        XCTAssertEqual(IconStatusBadgeAppearance.form(state: .needsYou, level: .off), .solid)
        XCTAssertEqual(IconStatusBadgeAppearance.form(state: .working, level: .off), .ring)
        XCTAssertNil(IconStatusBadgeAppearance.form(state: .idle, level: .off))
        for level in [ChatColourLevel.calm, .balanced, .vivid] {
            XCTAssertEqual(IconStatusBadgeAppearance.form(state: .needsYou, level: level), .solid)
            XCTAssertEqual(IconStatusBadgeAppearance.form(state: .working, level: level), .solid)
            XCTAssertNil(IconStatusBadgeAppearance.form(state: .idle, level: level))
        }
    }
    func testExistingProjectAndChatPrecedenceIsNotChangedByShape() {
        XCTAssertEqual(IconStatusBadgeState.project(attention: true, waiting: true, active: true), .needsYou)
        XCTAssertEqual(IconStatusBadgeState.project(attention: false, waiting: true, active: true), .needsYou)
        XCTAssertEqual(IconStatusBadgeState.project(attention: false, waiting: false, active: true), .working)
        XCTAssertEqual(IconStatusBadgeState.project(attention: false, waiting: false, active: false), .idle)
        XCTAssertEqual(IconStatusBadgeState.chat(busy: true, pendingConfirm: true, pendingPlan: false), .needsYou)
        XCTAssertEqual(IconStatusBadgeState.chat(busy: false, pendingConfirm: false, pendingPlan: true), .needsYou)
        XCTAssertEqual(IconStatusBadgeState.chat(busy: true, pendingConfirm: false, pendingPlan: false), .working)
        XCTAssertEqual(IconStatusBadgeState.chat(busy: false, pendingConfirm: false, pendingPlan: false), .idle)
    }
    private func apply(_ bar: ChatTabBarView, level: ChatColourLevel, busy: Bool, needsYou: Bool, dark: Bool = false) {
        bar.apply(items: [.init(id: 0, title: "Owned fixture", agent: "codex", busy: busy, needsYou: needsYou)],
            selected: 0, paneKey: "owned-off-shape", accent: .systemPurple, style: .glass,
            dark: dark, canStartDrag: false, onSelect: { _ in }, onClose: { _ in },
            closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil,
            moveAction: { _, _ in nil }, colourLevel: level)
    }
    private func mount(_ bar: ChatTabBarView, dark: Bool = false) -> NSWindow {
        _ = NSApplication.shared
        let window = NSWindow(contentRect: NSRect(x: 0, y: 0, width: 360, height: 48),
                              styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        window.setFrameOrigin(NSPoint(x: -10000, y: -10000))
        let content = NSView(frame: NSRect(x: 0, y: 0, width: 360, height: 48))
        window.contentView = content
        content.addSubview(bar)
        return window
    }
    private func disc(_ chip: ChatTabChipView) throws -> NativeIconStatusBadge {
        try XCTUnwrap(chip.subviews.compactMap { $0 as? NativeIconStatusBadge }.first)
    }
    private func alpha(_ colour: CGColor?) throws -> CGFloat {
        try XCTUnwrap(colour).alpha
    }
    func testActualNativeOffActivityIsHollowAndNeedsYouIsSolidWithoutMovingTheBadge() throws {
        let isolation = try fixture(level: .off)
        defer { isolation.restore() }
        let bar = ChatTabBarView(frame: NSRect(x: 0, y: 0, width: 340, height: 34))
        let window = mount(bar)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        apply(bar, level: .off, busy: true, needsYou: false)
        bar.layoutSubtreeIfNeeded()
        let active = try XCTUnwrap(bar.chipView(for: 0))
        let activeBadge = try disc(active)
        XCTAssertTrue(active.workingIndicatorVisibleForTesting, "Hiding the state is not a hollow ring")
        let activePath = try XCTUnwrap(active.workingIndicatorDrawnPathFrameForTesting)
        XCTAssertEqual(try alpha(activeBadge.fillColorForTesting), 0, accuracy: 0.0001,
            "Off working must have a real hollow shape, not another solid coloured disc")
        let line = try XCTUnwrap(activeBadge.strokeColorForTesting)
        let lineInk = try XCTUnwrap(NSColor(cgColor: line)?.usingColorSpace(.sRGB))
        let track = try XCTUnwrap(bar.subviews.compactMap { $0 as? ToolbarGlassTrackView }.first)
        let base = try XCTUnwrap(NSColor(cgColor: try XCTUnwrap(track.layer?.backgroundColor)))
        let fill = try XCTUnwrap(NSColor(cgColor: try XCTUnwrap(active.layer?.backgroundColor)))
        let ground = TranscriptContrast.blend(fill, over: base, alpha: fill.alphaComponent)
        let paintedLine = TranscriptContrast.blend(lineInk, over: ground, alpha: lineInk.alphaComponent)
        XCTAssertGreaterThanOrEqual(TranscriptContrast.ratio(paintedLine, ground), 3,
            "The hollow ring itself needs visible state ink; a clear disc with only ground stroke is invisible")
        apply(bar, level: .off, busy: true, needsYou: true)
        bar.layoutSubtreeIfNeeded()
        let needs = try XCTUnwrap(bar.chipView(for: 0))
        XCTAssertEqual(try alpha(try disc(needs).fillColorForTesting), 1, accuracy: 0.0001)
        XCTAssertEqual(needs.workingIndicatorDrawnPathFrameForTesting, activePath)
        XCTAssertTrue(needs.workingIndicatorVisibleForTesting)
        apply(bar, level: .off, busy: false, needsYou: false)
        bar.layoutSubtreeIfNeeded()
        XCTAssertFalse(try XCTUnwrap(bar.chipView(for: 0)).workingIndicatorVisibleForTesting)
    }
    func testActualNativeColourLevelChangeRepaintsShapeOnTheSameChip() throws {
        let isolation = try fixture(level: .calm)
        defer { isolation.restore() }
        let bar = ChatTabBarView(frame: NSRect(x: 0, y: 0, width: 340, height: 34))
        let window = mount(bar)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        apply(bar, level: .calm, busy: true, needsYou: false)
        bar.layoutSubtreeIfNeeded()
        let original = try XCTUnwrap(bar.chipView(for: 0))
        let path = original.workingIndicatorDrawnPathFrameForTesting
        XCTAssertEqual(try alpha(try disc(original).fillColorForTesting), 1, accuracy: 0.0001)
        apply(bar, level: .off, busy: true, needsYou: false)
        bar.layoutSubtreeIfNeeded()
        let off = try XCTUnwrap(bar.chipView(for: 0))
        XCTAssertTrue(off === original)
        XCTAssertEqual(off.workingIndicatorDrawnPathFrameForTesting, path)
        XCTAssertEqual(try alpha(try disc(off).fillColorForTesting), 0, accuracy: 0.0001)
        apply(bar, level: .vivid, busy: true, needsYou: false)
        bar.layoutSubtreeIfNeeded()
        XCTAssertTrue(bar.chipView(for: 0) === original)
        XCTAssertEqual(try alpha(try disc(original).fillColorForTesting), 1, accuracy: 0.0001)
    }
    func testActualNativeOffPlanGateRemainsVisibleWhenTheTurnIsNotBusy() throws {
        let isolation = try fixture(level: .off)
        defer { isolation.restore() }
        let bar = ChatTabBarView(frame: NSRect(x: 0, y: 0, width: 340, height: 34))
        let window = mount(bar)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        apply(bar, level: .off, busy: false, needsYou: false)
        bar.layoutSubtreeIfNeeded()
        XCTAssertFalse(try XCTUnwrap(bar.chipView(for: 0)).workingIndicatorVisibleForTesting)
        apply(bar, level: .off, busy: false, needsYou: true)
        bar.layoutSubtreeIfNeeded()
        let needs = try XCTUnwrap(bar.chipView(for: 0))
        XCTAssertTrue(needs.workingIndicatorVisibleForTesting,
            "A real pending plan is needs-you even though its turn is no longer in flight")
        XCTAssertEqual(try alpha(try disc(needs).fillColorForTesting), 1, accuracy: 0.0001)
        XCTAssertTrue(needs.accessibilityLabel()?.contains("Awaiting approval") == true)
    }
    func testNativeApprovalInputComesFromRealPendingGateBeforeBusy() {
        let chat = CommandemChat()
        chat.busy = true
        chat.pendingConfirm = .init(id: "owned-gate", tool: "fixture", preview: "Owned approval")
        let items = ChatTabStrip.items(ids: [0], agent: { _ in "codex" }, busy: { _ in chat.busy },
            needsYou: { _ in chat.pendingConfirm != nil || chat.pendingPlan != nil })
        XCTAssertEqual(items.count, 1)
        XCTAssertTrue(items[0].needsYou)
        XCTAssertTrue(items[0].busy, "Approval can coexist with the existing turn-in-flight flag")
        let file = ChatTabStrip.items(ids: [0], file: { _ in .init(id: 0, project: "Fixture", path: "fixture.swift") },
            agent: { _ in "codex" }, busy: { _ in true }, needsYou: { _ in true })
        XCTAssertFalse(file[0].needsYou)
        XCTAssertFalse(file[0].busy)
    }

    func testActualNativeOffBadgeInkIsMonochromeInBothAppearances() throws {
        let isolation = try fixture(level: .off)
        defer { isolation.restore() }
        for dark in [false, true] {
            let bar = ChatTabBarView(frame: NSRect(x: 0, y: 0, width: 340, height: 34))
            let window = mount(bar, dark: dark)
            defer { window.orderOut(nil); window.contentView = nil; window.close() }
            for needsYou in [false, true] {
                window.effectiveAppearance.performAsCurrentDrawingAppearance {
                    apply(bar, level: .off, busy: true, needsYou: needsYou, dark: dark)
                    bar.layoutSubtreeIfNeeded()
                }
                let chip = try XCTUnwrap(bar.chipView(for: 0))
                XCTAssertTrue(chip.workingIndicatorVisibleForTesting)
                let badge = try disc(chip)
                let fill = try XCTUnwrap(badge.fillColorForTesting)
                // This receiver works before the shape treatment too: it
                // examines the ACTUAL visible ink, whether solid or a ring.
                let visible: CGColor
                if fill.alpha > 0.01 { visible = fill }
                else { visible = try XCTUnwrap(badge.strokeColorForTesting) }
                let ink = try XCTUnwrap(NSColor(cgColor: visible)?.usingColorSpace(.sRGB))
                XCTAssertGreaterThanOrEqual(ink.alphaComponent, 0.95)
                let channels = [ink.redComponent, ink.greenComponent, ink.blueComponent]
                XCTAssertLessThanOrEqual(try XCTUnwrap(channels.max()) - (try XCTUnwrap(channels.min())), 0.025,
                    "Off state ink must be neutral, not the accent-purple disc retained while provider icons turn grey")
            }
        }
    }
}
