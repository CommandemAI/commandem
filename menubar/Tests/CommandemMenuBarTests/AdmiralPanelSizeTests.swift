import XCTest
import SwiftUI
@testable import CommandemMenuBar

/// The Admiral panel's three sizes (Mission m-dba62cfd): cycle order,
/// per-window persistence, Escape with and without pin, and the layout of each.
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

    func testCycleOrderIsMiniPaneWideThenBack() {
        XCTAssertEqual(AdmiralPanelSize.mini.next, .pane)
        XCTAssertEqual(AdmiralPanelSize.pane.next, .wide)
        XCTAssertEqual(AdmiralPanelSize.wide.next, .mini)
        XCTAssertEqual(AdmiralPanelSize.allCases, [.mini, .pane, .wide])
    }

    func testCycleOpensAClosedPanelAtItsCurrentSizeThenAdvances() {
        let s = AdmiralPanelState(defaults: defaults)
        s.bind(windowID: "w")
        XCTAssertEqual(s.size, .pane, "the default is today's drawer")
        s.cycleSize()
        XCTAssertTrue(s.isOpen); XCTAssertEqual(s.size, .pane)
        s.cycleSize(); XCTAssertEqual(s.size, .wide)
        s.cycleSize(); XCTAssertEqual(s.size, .mini)
        s.cycleSize(); XCTAssertEqual(s.size, .pane)
    }

    func testSizeIsRememberedPerWindow() {
        let a = AdmiralPanelState(defaults: defaults)
        a.bind(windowID: "win-A")
        a.open(); a.setSize(.wide); a.setPinned(true); a.commitWidth(520)
        let again = AdmiralPanelState(defaults: defaults)
        again.bind(windowID: "win-A")
        XCTAssertEqual(again.size, .wide); XCTAssertTrue(again.isPinned); XCTAssertEqual(again.width, 520)
        let other = AdmiralPanelState(defaults: defaults)
        other.bind(windowID: "win-B")
        XCTAssertEqual(other.size, .pane, "another window keeps its own size")
        // a corrupt stored value reads as the default
        defaults.set("huge", forKey: "commandem.admiralPanel.win-C.size")
        let c = AdmiralPanelState(defaults: defaults); c.bind(windowID: "win-C")
        XCTAssertEqual(c.size, .pane)
    }

    func testEscapeStepsDownOneSizeUnpinnedAndIsIgnoredWhenPinned() {
        let s = AdmiralPanelState(defaults: defaults)
        s.bind(windowID: "w")
        s.open(); s.setSize(.wide)
        XCTAssertTrue(s.escape()); XCTAssertEqual(s.size, .pane); XCTAssertTrue(s.isOpen)
        XCTAssertTrue(s.escape()); XCTAssertEqual(s.size, .mini); XCTAssertTrue(s.isOpen)
        XCTAssertTrue(s.escape()); XCTAssertFalse(s.isOpen)
        XCTAssertFalse(s.escape(), "a closed panel does not handle Escape")
        s.open(); s.setSize(.wide); s.setPinned(true)
        XCTAssertFalse(s.escape()); XCTAssertEqual(s.size, .wide); XCTAssertTrue(s.isOpen)
    }

    func testSizeWritesOnlyOnADiscreteChange() {
        let s = AdmiralPanelState(defaults: defaults)
        s.bind(windowID: "w")
        s.setSize(.pane)
        XCTAssertNil(defaults.string(forKey: "commandem.admiralPanel.w.size"), "no write when nothing changed")
        s.setSize(.mini)
        XCTAssertEqual(defaults.string(forKey: "commandem.admiralPanel.w.size"), "mini")
    }

    func testLayoutPerSize() {
        let mini = AdmiralPanelLayout.make(size: .mini, paneWidth: 400, containerWidth: 1200)
        XCTAssertEqual(mini.width, AdmiralPanelLayout.miniWidth)
        XCTAssertTrue(mini.showsMiniStrip); XCTAssertFalse(mini.showsChat); XCTAssertFalse(mini.resizable)

        let pane = AdmiralPanelLayout.make(size: .pane, paneWidth: 9999, containerWidth: 1200)
        XCTAssertEqual(pane.width, AdmiralPanelState.maxWidth, "the pane width is clamped")
        XCTAssertTrue(pane.showsChat && pane.showsSteps && pane.showsEscalations && pane.resizable)
        XCTAssertFalse(pane.sideBySide)

        let wide = AdmiralPanelLayout.make(size: .wide, paneWidth: 400, containerWidth: 1200)
        XCTAssertNil(wide.width, "the whole work area")
        XCTAssertTrue(wide.sideBySide && wide.showsChat && wide.showsSteps)
        XCTAssertFalse(AdmiralPanelLayout.make(size: .wide, paneWidth: 400, containerWidth: 600).sideBySide,
                       "a narrow work area stacks the regions")
    }

    func testMiniStripWording() {
        XCTAssertEqual(AdmiralMiniText.countsLine(escalations: 1, steps: 3), "1 escalation · 3 steps")
        XCTAssertEqual(AdmiralMiniText.currentStep(.empty), "No steps waiting.")
        XCTAssertEqual(AdmiralMiniText.currentStep(AdmiralStepsSnapshotFixture.queue), "Pathem: Pick the storage backend")
        XCTAssertEqual(AdmiralMiniText.stateLine(.unavailable("x")), "Lookout unavailable")
        let all = AdmiralPanelSize.allCases.map(\.title).joined() + AdmiralMiniText.countsLine(escalations: 0, steps: 0)
        XCTAssertFalse(all.contains("\u{2014}"))
    }

    func testLiveSnapshotSizeCommandOpensAtThatSizeAndClosed() {
        let s = AdmiralPanelState(defaults: defaults)
        s.bind(windowID: "w")
        XCTAssertTrue(s.apply(sizeCommand: "admiralSize:wide"))
        XCTAssertTrue(s.isOpen); XCTAssertEqual(s.size, .wide)
        XCTAssertTrue(s.apply(sizeCommand: "admiralSize:mini")); XCTAssertEqual(s.size, .mini)
        XCTAssertTrue(s.apply(sizeCommand: "admiralSize:closed")); XCTAssertFalse(s.isOpen)
        XCTAssertFalse(s.apply(sizeCommand: "admiralSize:huge"))
        XCTAssertFalse(s.apply(sizeCommand: "overview"))
    }
}
