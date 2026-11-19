import AppKit
import XCTest
@testable import CommandemMenuBar

/// Toolbar chrome style (ToolbarChrome.swift): owner decision 2026-10-15
/// ("Glass capsule default, underline as the compact option", after
/// docs/toolbar-style-mockups.html). These pin the PURE resolution
/// precedence (explicit pref override > the active theme's own
/// chrome.toolbar_style > the built-in glass default -- mirroring Go's
/// `internal/theme.Chrome.ResolvedToolbarStyle`), the Decodable contract for
/// `LoadedTheme.chrome` (absent is nil, a known value round-trips), the
/// per-chip drawing decisions both AppKit strips share, and that a style
/// change rebuilds chips while an UNCHANGED `apply()` call does not -- the
/// render-performance doctrine's "style changes must not add per-tab redraw
/// work" requirement, made an actual regression gate rather than a comment.
@MainActor
final class ToolbarChromeStyleTests: XCTestCase {

    private func assertRenderedGeometry(_ bar: NSStackView, style: ToolbarChromeStyle,
                                        file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertEqual(bar.fittingSize.height, style == .glass ? 34 : 28, accuracy: 0.5,
                       "natural height follows rendered style", file: file, line: line)
        XCTAssertEqual(bar.edgeInsets.top, style == .glass ? 3 : 0, file: file, line: line)
        XCTAssertEqual(bar.edgeInsets.bottom, style == .glass ? 3 : 0, file: file, line: line)
    }


    // MARK: ToolbarChromeStyle.resolve -- precedence

    func testResolveFollowsExplicitOverrideEvenWhenThemeDiffers() {
        XCTAssertEqual(ToolbarChromeStyle.resolve(prefRaw: "underline", themeChromeStyle: "glass"), .underline)
        XCTAssertEqual(ToolbarChromeStyle.resolve(prefRaw: "glass", themeChromeStyle: "underline"), .glass)
    }

    func testResolveFollowsThemeWhenNoOverride() {
        XCTAssertEqual(ToolbarChromeStyle.resolve(prefRaw: "", themeChromeStyle: "underline"), .underline)
        XCTAssertEqual(ToolbarChromeStyle.resolve(prefRaw: "", themeChromeStyle: "glass"), .glass)
    }

    func testResolveDefaultsToGlassWhenNeitherIsSet() {
        XCTAssertEqual(ToolbarChromeStyle.resolve(prefRaw: "", themeChromeStyle: nil), .glass)
    }

    func testResolveDegradesAnUnrecognizedOverrideToTheTheme() {
        // A typo'd/stale pref value must never error or silently win over a
        // real theme choice -- it falls through exactly as if unset.
        XCTAssertEqual(ToolbarChromeStyle.resolve(prefRaw: "bogus", themeChromeStyle: "underline"), .underline)
    }

    func testResolveDegradesAnUnrecognizedThemeValueToTheDefault() {
        XCTAssertEqual(ToolbarChromeStyle.resolve(prefRaw: "", themeChromeStyle: "bogus"), .glass)
        XCTAssertEqual(ToolbarChromeStyle.resolve(prefRaw: "", themeChromeStyle: ""), .glass)
    }

    // MARK: ThemeChrome decode contract (mirrors internal/theme.Chrome)

    func testLoadedThemeDecodesAKnownChromeStyle() throws {
        let json = """
        {"name":"T","appearance":"dark","background":"#000000","foreground":"#ffffff",
         "accent":"#7c9cff","editor_background":"#000000","editor_foreground":"#ffffff",
         "terminal_background":"#000000","terminal_foreground":"#ffffff","ansi":[],
         "syntax":{"comment":"#1","string":"#2","keyword":"#3","number":"#4","function":"#5",
                   "type":"#6","variable":"#7","constant":"#8"},
         "chrome":{"toolbar_style":"underline"}}
        """
        let t = try JSONDecoder().decode(LoadedTheme.self, from: Data(json.utf8))
        XCTAssertEqual(t.chrome?.toolbarStyle, "underline")
    }

    func testLoadedThemeChromeIsNilWhenAbsent() throws {
        // An old theme file / a freshly imported VS Code theme (ImportVSCode
        // never writes chrome) must decode cleanly with no "chrome" key at all.
        let json = """
        {"name":"T","appearance":"dark","background":"#000000","foreground":"#ffffff",
         "accent":"#7c9cff","editor_background":"#000000","editor_foreground":"#ffffff",
         "terminal_background":"#000000","terminal_foreground":"#ffffff","ansi":[],
         "syntax":{"comment":"#1","string":"#2","keyword":"#3","number":"#4","function":"#5",
                   "type":"#6","variable":"#7","constant":"#8"}}
        """
        let t = try JSONDecoder().decode(LoadedTheme.self, from: Data(json.utf8))
        XCTAssertNil(t.chrome)
        XCTAssertEqual(ToolbarChromeStyle.resolve(prefRaw: "", themeChromeStyle: t.chrome?.toolbarStyle), .glass)
    }

    // MARK: ToolbarChromeChip -- the shared per-chip drawing decisions

    func testGlassChipFillAndBorderOnlyPaintTheSelectedChip() {
        let accent = NSColor.systemBlue
        XCTAssertEqual(ToolbarChromeChip.fill(selected: true, style: .glass, accent: accent),
                       accent.withAlphaComponent(0.20))
        XCTAssertEqual(ToolbarChromeChip.fill(selected: false, style: .glass, accent: accent), .clear)
        XCTAssertNotNil(ToolbarChromeChip.border(selected: true, style: .glass, accent: accent))
        XCTAssertNil(ToolbarChromeChip.border(selected: false, style: .glass, accent: accent),
                     "an inactive glass chip must be transparent -- only the shared capsule behind it draws")
    }

    func testUnderlineChipsNeverPaintAFillOrBorder() {
        let accent = NSColor.systemBlue
        for selected in [true, false] {
            XCTAssertEqual(ToolbarChromeChip.fill(selected: selected, style: .underline, accent: accent), .clear)
            XCTAssertNil(ToolbarChromeChip.border(selected: selected, style: .underline, accent: accent),
                        "underline is flat -- the hairline + accent bar carry the style, never a chip fill/border")
        }
    }

    // MARK: Rebuild-skip -- a style change rebuilds chips; an unchanged
    // apply() call must NOT (the render-performance doctrine's no-per-frame-
    // work requirement, made a real gate rather than a comment).

    private func sampleChatItems() -> [ChatTabStrip.Item] {
        [ChatTabStrip.Item(id: 0, title: "Claude", agent: "claude", busy: false),
         ChatTabStrip.Item(id: 1, title: "Codex", agent: "codex", busy: false)]
    }

    func testChatTabBarViewSkipsRebuildForAnIdenticalApplyCall() {
        let bar = ChatTabBarView()
        let items = sampleChatItems()
        func applyGlass() {
            bar.apply(items: items, selected: 0, paneKey: "p", accent: .systemBlue, style: .glass,
                      dark: false, canStartDrag: false, onSelect: { _ in }, onClose: { _ in },
                      closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil,
                      moveAction: { _, _ in nil })
        }
        applyGlass()
        guard let firstChip = bar.chipView(for: 0) else {
            return XCTFail("chip 0 should exist after the first apply()")
        }
        applyGlass() // identical call again
        XCTAssertTrue(bar.chipView(for: 0) === firstChip,
                      "an apply() call with nothing changed (including style) must not rebuild chips")
    }

    func testChatTabBarViewRebuildsChipsWhenStyleChanges() {
        let bar = ChatTabBarView()
        let items = sampleChatItems()
        bar.apply(items: items, selected: 0, paneKey: "p", accent: .systemBlue, style: .glass,
                  dark: false, canStartDrag: false, onSelect: { _ in }, onClose: { _ in },
                  closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil,
                  moveAction: { _, _ in nil })
        guard let glassChip = bar.chipView(for: 0) else {
            return XCTFail("chip 0 should exist after the glass apply()")
        }
        bar.apply(items: items, selected: 0, paneKey: "p", accent: .systemBlue, style: .underline,
                  dark: false, canStartDrag: false, onSelect: { _ in }, onClose: { _ in },
                  closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil,
                  moveAction: { _, _ in nil })
        guard let underlineChip = bar.chipView(for: 0) else {
            return XCTFail("chip 0 should exist after the underline apply()")
        }
        XCTAssertFalse(underlineChip === glassChip,
                       "a style change must rebuild chips (they draw differently per style)")
    }

    // MARK: Selection-in-place repaint + press-in-flight deferred style
    // rebuild (coordinator fix 2026-10-15, alongside Codex 21504c8e
    // "preserve pressed chip across selection updates"): a SELECTION change
    // must never rebuild (it would detach a pressed/mid-drag chip from
    // AppKit's tracking), and a STYLE change must defer its rebuild while
    // any chip reports a press in flight.

    func testChatTabBarViewRepaintsSelectionInPlaceWithoutRebuilding() {
        let bar = ChatTabBarView()
        let items = sampleChatItems()
        func apply(selected: Int) {
            bar.apply(items: items, selected: selected, paneKey: "p", accent: .systemBlue, style: .glass,
                      dark: false, canStartDrag: false, onSelect: { _ in }, onClose: { _ in },
                      closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil,
                      moveAction: { _, _ in nil })
        }
        apply(selected: 0)
        guard let chip0 = bar.chipView(for: 0), let chip1 = bar.chipView(for: 1) else {
            return XCTFail("both chips should exist after the first apply()")
        }
        apply(selected: 1) // selection-only change
        XCTAssertTrue(bar.chipView(for: 0) === chip0,
                      "a selection-only change must repaint in place, never rebuild (the Codex 21504c8e class)")
        XCTAssertTrue(bar.chipView(for: 1) === chip1,
                      "a selection-only change must repaint in place, never rebuild (the Codex 21504c8e class)")
    }

    func testChatTabBarViewDefersAStyleRebuildWhileAChipIsPressed() {
        let bar = ChatTabBarView()
        let items = sampleChatItems()
        bar.apply(items: items, selected: 0, paneKey: "p", accent: .systemBlue, style: .glass,
                  dark: false, canStartDrag: false, onSelect: { _ in }, onClose: { _ in },
                  closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil,
                  moveAction: { _, _ in nil })
        guard let pressedChip = bar.chipView(for: 0) else {
            return XCTFail("chip 0 should exist after the glass apply()")
        }
        assertRenderedGeometry(bar, style: .glass)
        bar.chipPressBegan() // simulates mouseDown on a chip -- a press is now in flight
        bar.apply(items: items, selected: 0, paneKey: "p", accent: .systemBlue, style: .underline,
                  dark: false, canStartDrag: false, onSelect: { _ in }, onClose: { _ in },
                  closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil,
                  moveAction: { _, _ in nil })
        XCTAssertTrue(bar.chipView(for: 0) === pressedChip,
                      "a style-only rebuild must be DEFERRED while a chip reports a press in flight, "
                      + "exactly the detachment risk Codex's fix closes for selection")
        assertRenderedGeometry(bar, style: .glass)
        bar.chipPressEnded() // simulates mouseUp/drag-end -- the deferred rebuild should now fire
        XCTAssertFalse(bar.chipView(for: 0) === pressedChip,
                       "the deferred style rebuild must replay the instant the last press ends")
        assertRenderedGeometry(bar, style: .underline)
    }

    private let fixtureGroups: [ProjectTabBar.Group] = [
        ProjectTabBar.Group(title: "Chat", icon: "bubble.left", tabs: [.chat]),
        ProjectTabBar.Group(title: "Terminal", icon: "terminal", tabs: [.shell]),
    ]

    private func projectGroupChips(_ bar: ProjectGroupChipBarView) -> [ProjectGroupChipView] {
        bar.arrangedSubviews.compactMap { $0 as? ProjectGroupChipView }
    }

    /// Owner report 2026-11-18: given more width than it asks for, the glass
    /// capsule stretched past the last chip and read as uneven spacing. The
    /// track must hug the chips at any bar width.
    func testGlassTrackHugsTheChipsWhenTheBarIsWider() {
        let bar = ProjectGroupChipBarView()
        let chat = CommandemChat()
        bar.apply(allGroups: fixtureGroups, visibleGroups: fixtureGroups, activeTab: .chat,
                  hiddenRaw: "", iconsOnly: true, iconPointSize: 13, iconSizeRaw: "medium",
                  accent: .systemBlue, style: .glass, dark: false, chat: chat,
                  onSelectTab: { _ in }, onReorder: { _, _ in }, onToggleHidden: { _ in },
                  onMoveGroup: { _, _ in }, onSetIconsOnly: { _ in }, onSetIconSizeRaw: { _ in },
                  onReset: {})
        let fitted = bar.fittingWidth(proposed: nil)
        XCTAssertGreaterThan(fitted, 0)
        bar.frame = NSRect(x: 0, y: 0, width: fitted + 200, height: 30)
        bar.layoutSubtreeIfNeeded()
        let track = bar.trackRect()
        XCTAssertLessThanOrEqual(track.width, fitted + 1,
                                 "capsule wider than the chips (\(track.width) vs fitted \(fitted))")
        let chips = projectGroupChips(bar)
        for chip in chips where !chip.isHidden {
            XCTAssertGreaterThanOrEqual(chip.frame.minX, track.minX - 0.5)
            XCTAssertLessThanOrEqual(chip.frame.maxX, track.maxX + 0.5)
        }
    }

    func testProjectGroupChipBarViewSkipsRebuildForAnIdenticalApplyCall() {
        let bar = ProjectGroupChipBarView()
        let chat = CommandemChat()
        func applyGlass() {
            bar.apply(allGroups: fixtureGroups, visibleGroups: fixtureGroups, activeTab: .chat,
                      hiddenRaw: "", iconsOnly: false, iconPointSize: 13, iconSizeRaw: "medium",
                      accent: .systemBlue, style: .glass, dark: false, chat: chat,
                      onSelectTab: { _ in }, onReorder: { _, _ in }, onToggleHidden: { _ in },
                      onMoveGroup: { _, _ in }, onSetIconsOnly: { _ in }, onSetIconSizeRaw: { _ in },
                      onReset: {})
        }
        applyGlass()
        let first = projectGroupChips(bar)
        XCTAssertEqual(first.count, 2)
        applyGlass()
        let second = projectGroupChips(bar)
        XCTAssertEqual(first.map(ObjectIdentifier.init), second.map(ObjectIdentifier.init),
                       "an apply() call with nothing changed (including style) must not rebuild chips")
    }

    func testProjectGroupChipBarViewRebuildsChipsWhenStyleChanges() {
        let bar = ProjectGroupChipBarView()
        let chat = CommandemChat()
        bar.apply(allGroups: fixtureGroups, visibleGroups: fixtureGroups, activeTab: .chat,
                  hiddenRaw: "", iconsOnly: false, iconPointSize: 13, iconSizeRaw: "medium",
                  accent: .systemBlue, style: .glass, dark: false, chat: chat,
                  onSelectTab: { _ in }, onReorder: { _, _ in }, onToggleHidden: { _ in },
                  onMoveGroup: { _, _ in }, onSetIconsOnly: { _ in }, onSetIconSizeRaw: { _ in },
                  onReset: {})
        let glass = projectGroupChips(bar)
        bar.apply(allGroups: fixtureGroups, visibleGroups: fixtureGroups, activeTab: .chat,
                  hiddenRaw: "", iconsOnly: false, iconPointSize: 13, iconSizeRaw: "medium",
                  accent: .systemBlue, style: .underline, dark: false, chat: chat,
                  onSelectTab: { _ in }, onReorder: { _, _ in }, onToggleHidden: { _ in },
                  onMoveGroup: { _, _ in }, onSetIconsOnly: { _ in }, onSetIconSizeRaw: { _ in },
                  onReset: {})
        let underline = projectGroupChips(bar)
        XCTAssertNotEqual(glass.map(ObjectIdentifier.init), underline.map(ObjectIdentifier.init),
                          "a style change must rebuild chips (they draw differently per style)")
    }

    func testProjectGroupChipBarViewDefersAStyleRebuildWhileAGroupIsPressed() {
        let bar = ProjectGroupChipBarView()
        let chat = CommandemChat()
        bar.apply(allGroups: fixtureGroups, visibleGroups: fixtureGroups, activeTab: .chat,
                  hiddenRaw: "", iconsOnly: false, iconPointSize: 13, iconSizeRaw: "medium",
                  accent: .systemBlue, style: .glass, dark: false, chat: chat,
                  onSelectTab: { _ in }, onReorder: { _, _ in }, onToggleHidden: { _ in },
                  onMoveGroup: { _, _ in }, onSetIconsOnly: { _ in }, onSetIconSizeRaw: { _ in },
                  onReset: {})
        let pressed = projectGroupChips(bar).map(ObjectIdentifier.init)
        assertRenderedGeometry(bar, style: .glass)
        bar.chipPressBegan() // simulates mouseDown on a group chip -- a drag may be starting
        bar.apply(allGroups: fixtureGroups, visibleGroups: fixtureGroups, activeTab: .chat,
                  hiddenRaw: "", iconsOnly: false, iconPointSize: 13, iconSizeRaw: "medium",
                  accent: .systemBlue, style: .underline, dark: false, chat: chat,
                  onSelectTab: { _ in }, onReorder: { _, _ in }, onToggleHidden: { _ in },
                  onMoveGroup: { _, _ in }, onSetIconsOnly: { _ in }, onSetIconSizeRaw: { _ in },
                  onReset: {})
        XCTAssertEqual(projectGroupChips(bar).map(ObjectIdentifier.init), pressed,
                       "a style-only rebuild must be DEFERRED while a group chip is mid-press/drag")
        assertRenderedGeometry(bar, style: .glass)
        bar.chipPressEnded()
        XCTAssertNotEqual(projectGroupChips(bar).map(ObjectIdentifier.init), pressed,
                          "the deferred style rebuild must replay the instant the last press ends")
        assertRenderedGeometry(bar, style: .underline)
    }

    // Latest-request controls: actual bar/chip identities and rendered fills,
    // not a copy of the deferred-closure state machine under test.
    func testChatStyleReversalDuringPressKeepsLatestRenderedStyle() throws {
        for initial: ToolbarChromeStyle in [.glass, .underline] {
            let bar = ChatTabBarView(), items = sampleChatItems()
            func apply(_ style: ToolbarChromeStyle) {
                bar.apply(items: items, selected: 0, paneKey: "p", accent: .systemBlue, style: style,
                    dark: false, canStartDrag: false, onSelect: { _ in }, onClose: { _ in },
                    closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil })
            }
            apply(initial)
            assertRenderedGeometry(bar, style: initial)
            let original = try XCTUnwrap(bar.chipView(for: 0))
            bar.chipPressBegan()
            apply(initial == .glass ? .underline : .glass)
            assertRenderedGeometry(bar, style: initial)
            apply(initial)
            assertRenderedGeometry(bar, style: initial)
            XCTAssertTrue(bar.chipView(for: 0) === original, "pending style must not detach pressed chip")
            bar.chipPressEnded()
            assertRenderedGeometry(bar, style: initial)
            XCTAssertTrue(bar.chipView(for: 0) === original, "reversed style request must cancel its superseded rebuild")
            let tracks = bar.subviews.compactMap { $0 as? ToolbarGlassTrackView }
            XCTAssertEqual(tracks.filter { !$0.isHidden }.count, initial == .glass ? 1 : 0)
        }
    }

    func testProjectStyleReversalDuringPressKeepsLatestRenderedStyle() {
        for initial: ToolbarChromeStyle in [.glass, .underline] {
            let bar = ProjectGroupChipBarView(), chat = CommandemChat()
            func apply(_ style: ToolbarChromeStyle) {
                bar.apply(allGroups: fixtureGroups, visibleGroups: fixtureGroups, activeTab: .chat,
                    hiddenRaw: "", iconsOnly: false, iconPointSize: 13, iconSizeRaw: "medium",
                    accent: .systemBlue, style: style, dark: false, chat: chat,
                    onSelectTab: { _ in }, onReorder: { _, _ in }, onToggleHidden: { _ in },
                    onMoveGroup: { _, _ in }, onSetIconsOnly: { _ in }, onSetIconSizeRaw: { _ in }, onReset: {})
            }
            apply(initial)
            assertRenderedGeometry(bar, style: initial)
            let original = projectGroupChips(bar).map(ObjectIdentifier.init)
            XCTAssertEqual(original.count, 2)
            bar.chipPressBegan()
            apply(initial == .glass ? .underline : .glass)
            assertRenderedGeometry(bar, style: initial)
            apply(initial)
            assertRenderedGeometry(bar, style: initial)
            XCTAssertEqual(projectGroupChips(bar).map(ObjectIdentifier.init), original)
            bar.chipPressEnded()
            assertRenderedGeometry(bar, style: initial)
            XCTAssertEqual(projectGroupChips(bar).map(ObjectIdentifier.init), original,
                           "returning to the rendered style must cancel the old deferred request")
            let tracks = bar.subviews.compactMap { $0 as? ToolbarGlassTrackView }
            XCTAssertEqual(tracks.filter { !$0.isHidden }.count, initial == .glass ? 1 : 0)
        }
    }

    func testChatSelectionRepaintsWhileDifferentStyleIsPending() throws {
        let bar = ChatTabBarView(), items = sampleChatItems()
        func apply(_ style: ToolbarChromeStyle, selected: Int) {
            bar.apply(items: items, selected: selected, paneKey: "p", accent: .systemBlue, style: style,
                dark: false, canStartDrag: false, onSelect: { _ in }, onClose: { _ in },
                closable: { _ in true }, onMove: nil, onMoveToOtherPane: nil, moveAction: { _, _ in nil })
        }
        apply(.glass, selected: 0)
        let first = try XCTUnwrap(bar.chipView(for: 0)), second = try XCTUnwrap(bar.chipView(for: 1))
        bar.chipPressBegan()
        apply(.underline, selected: 0)
        apply(.underline, selected: 1)
        XCTAssertTrue(bar.chipView(for: 0) === first); XCTAssertTrue(bar.chipView(for: 1) === second)
        XCTAssertEqual(try XCTUnwrap(first.layer?.backgroundColor).alpha, 0, accuracy: 0.001,
                       "selection must repaint the currently rendered glass style while rebuild waits")
        XCTAssertEqual(try XCTUnwrap(second.layer?.backgroundColor).alpha, 0.20, accuracy: 0.001)
        bar.chipPressEnded()
    }
}
