import XCTest
import SwiftUI
@testable import CommandemMenuBar

/// The Admiral panel's three sizes and two dock sides (Mission m-dba62cfd and
/// the 2026-11-27 owner decision): Strip (today's side pane, the default), Pane
/// (about half) and Whole area. The mini strip is gone and a saved "mini" reads as
/// Strip. Size and side are remembered per window across relaunches and written
/// only on a discrete change.
@MainActor
final class AdmiralPanelSizeTests: XCTestCase {
    private var suite = ""
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suite = "commandem-admiral-size-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suite)!
    }

    override func tearDown() {
        defaults.removePersistentDomain(forName: suite)
        super.tearDown()
    }

    private func state(_ window: String) -> AdmiralPanelState {
        let s = AdmiralPanelState(defaults: defaults)
        s.bind(windowID: window)
        return s
    }

    func testCycleOrderIsStripPaneWholeAreaThenBack() {
        XCTAssertEqual(AdmiralPanelSize.strip.next, .half)
        XCTAssertEqual(AdmiralPanelSize.half.next, .wide)
        XCTAssertEqual(AdmiralPanelSize.wide.next, .strip)
        XCTAssertEqual(AdmiralPanelSize.allCases, [.strip, .half, .wide])
        XCTAssertEqual(AdmiralPanelSize.allCases.map(\.title), ["Strip", "Pane", "Whole area"])
    }

    func testNothingSavedOpensTheStripOnTheRight() {
        let s = state("w")
        XCTAssertEqual(s.size, .strip, "the default is today's side pane, called Strip")
        XCTAssertEqual(s.side, .right)
        XCTAssertNil(defaults.string(forKey: "commandem.admiralPanel.w.size"), "reading writes nothing")
    }

    func testASavedMiniOrTheOldPaneReadsAsTheStrip() {
        // The mini strip is dropped; the old "pane" WAS today's side pane, now the Strip.
        for (i, legacy) in ["mini", "pane"].enumerated() {
            defaults.set(legacy, forKey: "commandem.admiralPanel.legacy\(i).size")
            XCTAssertEqual(state("legacy\(i)").size, .strip, legacy)
        }
        // Direct, because the default is also .strip: a window read alone cannot tell a migration from a miss.
        XCTAssertEqual(AdmiralPanelSize.stored("pane"), .strip, "the old pane value is today's side pane")
        XCTAssertEqual(AdmiralPanelSize.stored("mini"), .strip)
        XCTAssertEqual(AdmiralPanelSize.stored("strip"), .strip)
        XCTAssertEqual(AdmiralPanelSize.stored("half"), .half)
        XCTAssertEqual(AdmiralPanelSize.stored("wide"), .wide)
        XCTAssertNil(AdmiralPanelSize.stored("huge"))
        XCTAssertEqual(defaults.string(forKey: "commandem.admiralPanel.legacy0.size"), "mini", "a legacy value is read, never rewritten")
    }

    func testSizeAndSideSurviveARelaunchPerWindow() {
        let a = state("win-A")
        a.open(); a.setSize(.wide); a.setSide(.left); a.setPinned(true); a.commitWidth(520)
        // "Relaunch": a brand new state object over the same defaults.
        let again = state("win-A")
        XCTAssertEqual(again.size, .wide); XCTAssertEqual(again.side, .left)
        XCTAssertTrue(again.isPinned); XCTAssertEqual(again.width, 520)
        // A corrupt stored value reads as the default (here nothing else is remembered).
        defaults.removeObject(forKey: AdmiralPanelPrefs.lastSizeKey)
        defaults.removeObject(forKey: AdmiralPanelPrefs.lastSideKey)
        defaults.set("huge", forKey: "commandem.admiralPanel.win-C.size")
        defaults.set("up", forKey: "commandem.admiralPanel.win-C.side")
        let c = state("win-C")
        XCTAssertEqual(c.size, .strip); XCTAssertEqual(c.side, .right)
    }

    func testAWindowWithoutItsOwnChoiceOpensWithTheLastChoiceMade() {
        // A scene id that did not survive the relaunch is a new window: it starts from the last
        // choice made in any window, not from the default.
        let a = state("old-scene-id")
        a.setSize(.half); a.setSide(.left)
        let fresh = state("new-scene-id")
        XCTAssertEqual(fresh.size, .half); XCTAssertEqual(fresh.side, .left)
        // ...but one window's later choice never rewrites another window's saved choice.
        let b = state("win-B")
        b.setSize(.wide)
        a.setSize(.strip)
        XCTAssertEqual(state("win-B").size, .wide, "win-B keeps its own saved size")
        XCTAssertEqual(state("old-scene-id").size, .strip)
    }

    func testCycleOpensAClosedPanelAtItsCurrentSizeThenAdvances() {
        let s = state("w")
        s.cycleSize()
        XCTAssertTrue(s.isOpen); XCTAssertEqual(s.size, .strip)
        s.cycleSize(); XCTAssertEqual(s.size, .half)
        s.cycleSize(); XCTAssertEqual(s.size, .wide)
        s.cycleSize(); XCTAssertEqual(s.size, .strip)
    }

    func testEscapeStepsDownOneSizeUnpinnedAndIsIgnoredWhenPinned() {
        let s = state("w")
        s.open(); s.setSize(.wide)
        XCTAssertTrue(s.escape()); XCTAssertEqual(s.size, .half); XCTAssertTrue(s.isOpen)
        XCTAssertTrue(s.escape()); XCTAssertEqual(s.size, .strip); XCTAssertTrue(s.isOpen)
        XCTAssertTrue(s.escape()); XCTAssertFalse(s.isOpen)
        XCTAssertFalse(s.escape(), "a closed panel does not handle Escape")
        s.open(); s.setSize(.wide); s.setPinned(true)
        XCTAssertFalse(s.escape()); XCTAssertEqual(s.size, .wide); XCTAssertTrue(s.isOpen)
    }

    func testSizeAndSideWriteOnlyOnADiscreteChange() {
        let s = state("w")
        s.setSize(.strip); s.setSide(.right)
        XCTAssertNil(defaults.string(forKey: "commandem.admiralPanel.w.size"), "no write when nothing changed")
        XCTAssertNil(defaults.string(forKey: "commandem.admiralPanel.w.side"))
        XCTAssertNil(defaults.string(forKey: AdmiralPanelPrefs.lastSizeKey))
        s.setSize(.half); s.setSide(.left)
        XCTAssertEqual(defaults.string(forKey: "commandem.admiralPanel.w.size"), "half")
        XCTAssertEqual(defaults.string(forKey: "commandem.admiralPanel.w.side"), "left")
        XCTAssertEqual(defaults.string(forKey: AdmiralPanelPrefs.lastSizeKey), "half")
        XCTAssertEqual(defaults.string(forKey: AdmiralPanelPrefs.lastSideKey), "left")
    }

    func testSettingsChangesAreAdoptedByAnOpenPanel() {
        let s = state("w")
        defaults.set("wide", forKey: AdmiralPanelPrefs.lastSizeKey)
        defaults.set("left", forKey: AdmiralPanelPrefs.lastSideKey)
        NotificationCenter.default.post(name: AdmiralPanelPrefs.defaultsChanged, object: nil)
        let done = expectation(description: "adopted")
        DispatchQueue.main.async { done.fulfill() }
        wait(for: [done], timeout: 2)
        XCTAssertEqual(s.size, .wide); XCTAssertEqual(s.side, .left)
    }

    func testLayoutPerSize() {
        let strip = AdmiralPanelLayout.make(size: .strip, paneWidth: 9999, containerWidth: 1200)
        XCTAssertEqual(strip.width, AdmiralPanelState.maxWidth, "the strip width is clamped")
        XCTAssertEqual(AdmiralPanelLayout.make(size: .strip, paneWidth: AdmiralPanelState.defaultWidth, containerWidth: 1200).width, 400)
        XCTAssertTrue(strip.showsChat && strip.showsSteps && strip.showsEscalations && strip.resizable)
        XCTAssertFalse(strip.sideBySide)

        let half = AdmiralPanelLayout.make(size: .half, paneWidth: 400, containerWidth: 1200)
        XCTAssertEqual(half.width, 600, "about half the work area")
        XCTAssertFalse(half.resizable)
        XCTAssertEqual(AdmiralPanelLayout.make(size: .half, paneWidth: 400, containerWidth: 500).width, AdmiralPanelState.minWidth,
                       "never narrower than the minimum")

        let wide = AdmiralPanelLayout.make(size: .wide, paneWidth: 400, containerWidth: 1200)
        XCTAssertNil(wide.width, "the whole work area")
        XCTAssertTrue(wide.sideBySide && wide.showsChat && wide.showsSteps)
        XCTAssertFalse(AdmiralPanelLayout.make(size: .wide, paneWidth: 400, containerWidth: 600).sideBySide,
                       "a narrow work area stacks the regions")
    }

    func testSideMirrorsTheDrawer() {
        XCTAssertEqual(AdmiralPanelSide.right.alignment, .trailing)
        XCTAssertEqual(AdmiralPanelSide.left.alignment, .leading)
        XCTAssertEqual(AdmiralPanelSide.right.innerAlignment, .leading)
        XCTAssertEqual(AdmiralPanelSide.left.innerAlignment, .trailing)
        XCTAssertEqual(AdmiralPanelSide.right.moveEdge, .trailing)
        XCTAssertEqual(AdmiralPanelSide.left.moveEdge, .leading)
        XCTAssertEqual(AdmiralPanelSide.right.dragSign, -AdmiralPanelSide.left.dragSign)
        XCTAssertEqual(AdmiralPanelSide.right.shadowX, -AdmiralPanelSide.left.shadowX)
        XCTAssertEqual(AdmiralPanelSide.allCases.map(\.title), ["Dock right", "Dock left"])
    }

    func testWordingHasNoEmDash() {
        let all = AdmiralPanelSize.allCases.map(\.title).joined() + AdmiralPanelSide.allCases.map(\.title).joined()
        XCTAssertFalse(all.contains("\u{2014}"))
    }

    func testLiveSnapshotCommandsOpenAtThatSizeAndSide() {
        let s = state("w")
        XCTAssertTrue(s.apply(sizeCommand: "admiralSize:wide"))
        XCTAssertTrue(s.isOpen); XCTAssertEqual(s.size, .wide)
        XCTAssertTrue(s.apply(sizeCommand: "admiralSize:mini")); XCTAssertEqual(s.size, .strip, "a retired mini reads as Strip")
        XCTAssertTrue(s.apply(sizeCommand: "admiralSide:left")); XCTAssertEqual(s.side, .left)
        XCTAssertFalse(s.apply(sizeCommand: "admiralSide:up"))
        XCTAssertTrue(s.apply(sizeCommand: "admiralSize:closed")); XCTAssertFalse(s.isOpen)
        XCTAssertFalse(s.apply(sizeCommand: "admiralSize:huge"))
        XCTAssertFalse(s.apply(sizeCommand: "overview"))
    }

    /// The dock control uses sidebar glyphs: arrows to the edge read as (owner request) (owner, 2026-12-08).
    func testDockSideUsesSidebarGlyphsAndKeepsTitles() {
        XCTAssertEqual(AdmiralPanelSide.right.systemImage, "sidebar.right")
        XCTAssertEqual(AdmiralPanelSide.left.systemImage, "sidebar.left")
        XCTAssertEqual(AdmiralPanelSide.right.title, "Dock right")
        XCTAssertEqual(AdmiralPanelSide.left.title, "Dock left")
    }

    /// One layout menu (owner, 2026-12-10): its Dock side options are Left and Right, and choosing
    /// one runs the control's setSide, which writes the existing per-window and last-choice keys.
    func testLayoutMenuDockSideChoiceWritesTheExistingPreference() {
        XCTAssertEqual(AdmiralPanelSide.allCases.map(\.shortTitle).sorted(), ["Left", "Right"])
        let s = state("menu")
        let control = AdmiralSizeControl(size: s.size, setSize: { s.setSize($0) }, side: s.side, setSide: { s.setSide($0) })
        XCTAssertNil(defaults.string(forKey: AdmiralPanelPrefs.lastSideKey), "nothing written before a choice")
        control.setSide(.left)
        XCTAssertEqual(s.side, .left)
        XCTAssertEqual(defaults.string(forKey: "commandem.admiralPanel.menu.side"), "left")
        XCTAssertEqual(defaults.string(forKey: AdmiralPanelPrefs.lastSideKey), "left")
    }
}
