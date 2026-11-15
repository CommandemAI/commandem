import AppKit
import SwiftUI
import XCTest
@testable import CommandemMenuBar

@MainActor
final class NativeStatusBadgePaletteReceivingTests: XCTestCase {
    private func colour(_ value: Color, dark: Bool) throws -> NSColor {
        var result: NSColor?
        NSAppearance(named: dark ? .darkAqua : .aqua)?.performAsCurrentDrawingAppearance {
            result = NSColor(value).usingColorSpace(.sRGB)
        }
        return try XCTUnwrap(result)
    }
    private func distance(_ one: NSColor, _ two: NSColor) -> CGFloat {
        abs(one.redComponent - two.redComponent) + abs(one.greenComponent - two.greenComponent) + abs(one.blueComponent - two.blueComponent)
    }
    private func assertInk(_ actual: NSColor, _ expected: NSColor, file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertLessThanOrEqual(distance(actual, expected), 0.025, file: file, line: line)
        XCTAssertEqual(actual.alphaComponent, expected.alphaComponent, accuracy: 0.01, file: file, line: line)
    }
    private func expected(_ style: StatusPaletteStyle, needsYou: Bool, dark: Bool) throws -> NSColor {
        TestPrefsOverride.defaults.set(style.rawValue, forKey: StatusPalette.styleKey)
        // Independent existing public property semantics, not the new shared
        // rule/cache. A provider/accent substitution must fail this receiver.
        return try colour(needsYou ? (style == .stoplight ? StatusPalette.bad : StatusPalette.warn)
            : (style == .stoplight ? StatusPalette.good : StatusPalette.info), dark: dark)
    }
    private func badge(_ chip: ChatTabChipView) throws -> NativeIconStatusBadge {
        try XCTUnwrap(chip.subviews.compactMap { $0 as? NativeIconStatusBadge }.first)
    }
    private func fill(_ chip: ChatTabChipView) throws -> NSColor {
        try XCTUnwrap(NSColor(cgColor: try XCTUnwrap(badge(chip).fillColorForTesting))?.usingColorSpace(.sRGB))
    }
    private func mount(_ bar: ChatTabBarView, dark: Bool) -> NSWindow {
        _ = NSApplication.shared
        let frame = NSRect(x: 0, y: 0, width: 380, height: 56)
        let window = NSWindow(contentRect: frame, styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false
        window.appearance = NSAppearance(named: dark ? .darkAqua : .aqua)
        window.setFrameOrigin(NSPoint(x: -15000, y: -15000))
        let content = NSView(frame: frame)
        window.contentView = content; content.addSubview(bar)
        return window
    }
    private func apply(_ bar: ChatTabBarView, window: NSWindow, dark: Bool, style: StatusPaletteStyle,
                       busy: Bool = true, needsYou: Bool = false, level: ChatColourLevel = .vivid,
                       file: Bool = false) {
        window.effectiveAppearance.performAsCurrentDrawingAppearance {
            bar.apply(items: [.init(id: 0, title: "Owned status", agent: "codex", busy: busy,
                filePath: file ? "fixture.swift" : nil, needsYou: needsYou)],
                selected: 0, paneKey: "owned-status", accent: .systemPurple, style: .glass,
                dark: dark, canStartDrag: false, onSelect: { _ in }, onClose: { _ in },
                closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil,
                moveAction: { _, _ in nil }, colourLevel: level, statusStyle: style)
            bar.layoutSubtreeIfNeeded()
        }
    }
    func testActualWorkingChipUsesSidebarStatusInsteadOfDifferentAccentInEverySchemeAndAppearance() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        for dark in [false, true] { for style in StatusPaletteStyle.allCases {
            let bar = ChatTabBarView(frame: NSRect(x: 0, y: 0, width: 360, height: 34))
            let window = mount(bar, dark: dark)
            defer { window.orderOut(nil); window.contentView = nil; window.close() }
            let target = try expected(style, needsYou: false, dark: dark)
            let accent = try colour(Color(nsColor: .systemPurple), dark: dark)
            XCTAssertGreaterThan(distance(target, accent), 0.1, "INSTRUMENT_INVALID: status and fixture accent must differ")
            apply(bar, window: window, dark: dark, style: style)
            let chip = try XCTUnwrap(bar.chipView(for: 0))
            XCTAssertTrue(chip.workingIndicatorVisibleForTesting)
            assertInk(try fill(chip), target)
        } }
    }
    func testActualPendingGateUsesAttentionBeforeBusyAndStaysVisibleAfterTheTurnEnds() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        for dark in [false, true] { for style in StatusPaletteStyle.allCases {
            let bar = ChatTabBarView(frame: NSRect(x: 0, y: 0, width: 360, height: 34))
            let window = mount(bar, dark: dark)
            defer { window.orderOut(nil); window.contentView = nil; window.close() }
            let target = try expected(style, needsYou: true, dark: dark)
            apply(bar, window: window, dark: dark, style: style, busy: true, needsYou: true)
            let first = try XCTUnwrap(bar.chipView(for: 0))
            XCTAssertTrue(first.workingIndicatorVisibleForTesting)
            assertInk(try fill(first), target)
            apply(bar, window: window, dark: dark, style: style, busy: false, needsYou: true)
            let stopped = try XCTUnwrap(bar.chipView(for: 0))
            XCTAssertTrue(stopped.workingIndicatorVisibleForTesting, "A real pending plan/confirmation remains needs-you after streaming ends")
            assertInk(try fill(stopped), target)
            XCTAssertTrue(stopped.accessibilityLabel()?.contains("Awaiting approval") == true)
        } }
    }
    func testStateChangesPreserveExistingStructuralRebuildCallbacksAndAccessibility() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        let bar = ChatTabBarView(frame: NSRect(x: 0, y: 0, width: 360, height: 34))
        let window = mount(bar, dark: true)
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        var selections: [Int] = [], closes: [Int] = []
        func render(busy: Bool, pending: Bool) {
            window.effectiveAppearance.performAsCurrentDrawingAppearance {
                bar.apply(items: [.init(id: 0, title: "Owned status", agent: "codex", busy: busy, needsYou: pending)],
                    selected: 0, paneKey: "owned-status", accent: .systemPurple, style: .glass,
                    dark: true, canStartDrag: false, onSelect: { selections.append($0) }, onClose: { closes.append($0) },
                    closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil },
                    colourLevel: .vivid, statusStyle: .standard)
                bar.layoutSubtreeIfNeeded()
            }
        }
        render(busy: true, pending: false)
        let original = try XCTUnwrap(bar.chipView(for: 0))
        let path = original.workingIndicatorDrawnPathFrameForTesting
        render(busy: true, pending: true)
        let pending = try XCTUnwrap(bar.chipView(for: 0))
        XCTAssertFalse(pending === original, "Busy/needsYou remain in the structural signature; old hover ownership is cancelled by unmount")
        XCTAssertNil(original.superview)
        XCTAssertEqual(pending.workingIndicatorDrawnPathFrameForTesting, path)
        assertInk(try fill(pending), try expected(.standard, needsYou: true, dark: true))
        XCTAssertTrue(pending.accessibilityLabel()?.contains("Awaiting approval") == true)
        let point = pending.convert(NSPoint(x: pending.bounds.midX, y: pending.bounds.midY), to: nil)
        let down = try XCTUnwrap(NSEvent.mouseEvent(with: .leftMouseDown, location: point,
            modifierFlags: [], timestamp: 1, windowNumber: window.windowNumber,
            context: nil, eventNumber: 1, clickCount: 1, pressure: 1))
        pending.mouseDown(with: down); pending.mouseUp(with: down)
        pending.invokeCloseForTesting()
        XCTAssertEqual(selections, [0]); XCTAssertEqual(closes, [0])
        render(busy: false, pending: false)
        let idle = try XCTUnwrap(bar.chipView(for: 0))
        XCTAssertFalse(idle === pending); XCTAssertNil(pending.superview)
        XCTAssertFalse(idle.workingIndicatorVisibleForTesting)
        XCTAssertFalse(idle.accessibilityLabel()?.contains("Awaiting approval") == true)
        XCTAssertEqual(selections, [0]); XCTAssertEqual(closes, [0])
    }
    func testStatusSchemeOnlyChangeRepaintsTheSameChip() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        for dark in [false, true] {
            let bar = ChatTabBarView(frame: NSRect(x: 0, y: 0, width: 360, height: 34))
            let window = mount(bar, dark: dark)
            defer { window.orderOut(nil); window.contentView = nil; window.close() }
            apply(bar, window: window, dark: dark, style: .standard)
            let original = try XCTUnwrap(bar.chipView(for: 0))
            for style in [StatusPaletteStyle.stoplight, .colorBlind, .standard] {
                apply(bar, window: window, dark: dark, style: style)
                XCTAssertTrue(bar.chipView(for: 0) === original)
                assertInk(try fill(original), try expected(style, needsYou: false, dark: dark))
            }
        }
    }
    func testOffRemainsMonochromeWithExistingHollowAndSolidShapesAndFileIdleOpposites() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        for dark in [false, true] { for style in StatusPaletteStyle.allCases {
            let bar = ChatTabBarView(frame: NSRect(x: 0, y: 0, width: 360, height: 34))
            let window = mount(bar, dark: dark)
            defer { window.orderOut(nil); window.contentView = nil; window.close() }
            apply(bar, window: window, dark: dark, style: style, level: .off)
            let work = try XCTUnwrap(bar.chipView(for: 0)), disc = try badge(work)
            XCTAssertEqual(try XCTUnwrap(disc.fillColorForTesting).alpha, 0, accuracy: 0.001)
            let ring = try XCTUnwrap(NSColor(cgColor: try XCTUnwrap(disc.strokeColorForTesting))?.usingColorSpace(.sRGB))
            XCTAssertLessThanOrEqual(max(ring.redComponent, max(ring.greenComponent, ring.blueComponent)) - min(ring.redComponent, min(ring.greenComponent, ring.blueComponent)), 0.025)
            apply(bar, window: window, dark: dark, style: style, needsYou: true, level: .off)
            let solid = try fill(try XCTUnwrap(bar.chipView(for: 0)))
            XCTAssertEqual(solid.alphaComponent, 1, accuracy: 0.001)
            XCTAssertLessThanOrEqual(max(solid.redComponent, max(solid.greenComponent, solid.blueComponent)) - min(solid.redComponent, min(solid.greenComponent, solid.blueComponent)), 0.025)
            apply(bar, window: window, dark: dark, style: style, busy: false)
            XCTAssertFalse(try XCTUnwrap(bar.chipView(for: 0)).workingIndicatorVisibleForTesting)
            apply(bar, window: window, dark: dark, style: style, needsYou: true, file: true)
            XCTAssertFalse(try XCTUnwrap(bar.chipView(for: 0)).workingIndicatorVisibleForTesting)
        } }
    }
    func testSharedSidebarRuleKeepsAttentionWaitingPriorityAndOldPublicPaletteProperties() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        XCTAssertEqual(IconStatusBadgeSignal.project(attention: true, waiting: true, active: true), .attention)
        XCTAssertEqual(IconStatusBadgeSignal.project(attention: false, waiting: true, active: true), .waiting)
        XCTAssertEqual(IconStatusBadgeSignal.chat(busy: true, pendingConfirm: true, pendingPlan: false), .attention)
        XCTAssertEqual(IconStatusBadgeSignal.chat(busy: false, pendingConfirm: false, pendingPlan: true), .attention)
        for dark in [false, true] { for style in StatusPaletteStyle.allCases {
            TestPrefsOverride.defaults.set(style.rawValue, forKey: StatusPalette.styleKey)
            for (role, legacy) in [(StatusPalette.State.good, StatusPalette.good), (.bad, StatusPalette.bad), (.warn, StatusPalette.warn), (.info, StatusPalette.info)] {
                assertInk(try colour(StatusPalette.color(role, style: style, theme: ThemeStore.current), dark: dark), try colour(legacy, dark: dark))
            }
            let waiting: Color = style == .standard ? .yellow : StatusPalette.warn
            assertInk(try colour(IconStatusBadgeAppearance.statusColour(signal: .waiting, style: style, theme: ThemeStore.current), dark: dark), try colour(waiting, dark: dark))
            let needs: Color = style == .stoplight ? StatusPalette.bad : StatusPalette.warn
            assertInk(try colour(IconStatusBadgeAppearance.statusColour(signal: .attention, style: style, theme: ThemeStore.current), dark: dark), try colour(needs, dark: dark))
        } }
    }
    func testActualHostLeafObservesExistingStatusPreferenceWithoutReplacingTheChip() async throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        TestPrefsOverride.defaults.set("standard", forKey: StatusPalette.styleKey)
        TestPrefsOverride.defaults.set("dark", forKey: ThemePrefs.modeKey)
        TestPrefsOverride.defaults.set("vivid", forKey: TranscriptLookPrefs.colourKey)
        let view = ChatTabBarHost(items: [.init(id: 0, title: "Owned status", agent: "codex", busy: true)],
            selected: 0, paneKey: "owned-status-leaf", onSelect: { _ in }, onClose: { _ in },
            onAdd: {}, closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil })
        let host = NSHostingView(rootView: AnyView(view.defaultAppStorage(TestPrefsOverride.defaults)))
        host.frame = NSRect(x: 0, y: 0, width: 600, height: 80)
        let window = NSWindow(contentRect: host.frame, styleMask: .borderless, backing: .buffered, defer: false)
        window.isReleasedWhenClosed = false; window.appearance = NSAppearance(named: .darkAqua)
        window.setFrameOrigin(NSPoint(x: -15000, y: -15000)); window.contentView = host
        defer { window.orderOut(nil); window.contentView = nil; window.close() }
        func descendants(_ view: NSView) -> [NSView] { [view] + view.subviews.flatMap(descendants) }
        func wait(_ condition: () -> Bool) async throws -> Bool {
            let end = ContinuousClock.now.advanced(by: .seconds(5))
            while ContinuousClock.now < end {
                host.layoutSubtreeIfNeeded()
                if condition() { return true }
                try await Task.sleep(for: .milliseconds(10))
            }
            return condition()
        }
        let mounted = try await wait { descendants(host).contains { ($0 as? ChatTabBarContainerView)?.bar.chipView(for: 0) != nil } }
        guard mounted else { return XCTFail("INSTRUMENT_INVALID: actual owned tab host must mount") }
        let container = try XCTUnwrap(descendants(host).compactMap { $0 as? ChatTabBarContainerView }.first)
        let chip = try XCTUnwrap(container.bar.chipView(for: 0))
        for style in [StatusPaletteStyle.stoplight, .colorBlind, .standard] {
            let target = try expected(style, needsYou: false, dark: true)
            let received = try await wait {
                guard let current = container.bar.chipView(for: 0), let actual = try? self.fill(current) else { return false }
                return current === chip && self.distance(actual, target) <= 0.025
            }
            XCTAssertTrue(received, "Actual private status preference must reach the mounted native cache/paint")
        }
        XCTAssertFalse(window.isKeyWindow); XCTAssertFalse(window.isMainWindow)
    }
    func testImportedStatusTokenChangeRepaintsTheSameChipWithoutUsingTheAccent() throws {
        let isolation = try ChatTabMenuTestIsolation(); defer { isolation.restore() }
        let fixture = try XCTUnwrap(ThemeStore.current)
        func themed(_ info: String) -> LoadedTheme {
            LoadedTheme(name: fixture.name, appearance: fixture.appearance, background: fixture.background,
                foreground: fixture.foreground, accent: fixture.accent, editorBackground: fixture.editorBackground,
                editorForeground: fixture.editorForeground, terminalBackground: fixture.terminalBackground,
                terminalForeground: fixture.terminalForeground, ansi: fixture.ansi,
                status: ThemeStatusColors(good: "117755", warn: "AA7700", bad: "AA3344", info: info),
                syntax: fixture.syntax, surfaces: fixture.surfaces, chrome: fixture.chrome)
        }
        for dark in [false, true] {
            ThemeStore.verificationOverride = themed("2255AA")
            let bar = ChatTabBarView(frame: NSRect(x: 0, y: 0, width: 360, height: 34))
            let window = mount(bar, dark: dark)
            defer { window.orderOut(nil); window.contentView = nil; window.close() }
            apply(bar, window: window, dark: dark, style: .standard)
            let chip = try XCTUnwrap(bar.chipView(for: 0))
            assertInk(try fill(chip), try expected(.standard, needsYou: false, dark: dark))
            ThemeStore.verificationOverride = themed("227799")
            apply(bar, window: window, dark: dark, style: .standard)
            XCTAssertTrue(bar.chipView(for: 0) === chip)
            assertInk(try fill(chip), try expected(.standard, needsYou: false, dark: dark))
        }
    }
}
