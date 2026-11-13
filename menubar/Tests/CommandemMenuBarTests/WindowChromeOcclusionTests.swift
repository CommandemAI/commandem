import AppKit
import XCTest
@testable import CommandemMenuBar

@MainActor final class WindowChromeOcclusionTests: XCTestCase {
    func testRecordedLegacyOverlapIsRejectedAndInsetIsClear() {
        let root = NSView(frame: NSRect(x: 0, y: 0, width: 1500, height: 900))
        let chip = NSView(frame: NSRect(x: 334, y: 720, width: 102, height: 28))
        let backdrop = NSView(frame: NSRect(x: 318, y: 717, width: 1182, height: 76))
        root.addSubview(chip); root.addSubview(backdrop)
        func report() -> WindowChromeOcclusion.Report {
            WindowChromeOcclusion.inspect(root, isChip: { $0 === chip }, isBackdrop: { $0 === backdrop })
        }
        XCTAssertEqual(report().findings.count, 1, "Actual legacy geometry must be seen as obstructed")
        backdrop.frame.origin.y = 824
        XCTAssertTrue(report().findings.isEmpty, "Ordinary/inset geometry keeps material in the real titlebar")
        XCTAssertEqual(report().chipCount, 1)
        XCTAssertEqual(report().backdropCount, 1)
        XCTAssertTrue(report().complete)
    }
    func testMaterialBehindAChipAndHiddenMaterialDoNotConvict() {
        let root = NSView(frame: NSRect(x: 0, y: 0, width: 300, height: 100))
        let backdrop = NSView(frame: root.bounds)
        let chip = NSView(frame: NSRect(x: 20, y: 20, width: 100, height: 28))
        root.addSubview(backdrop); root.addSubview(chip)
        func report() -> WindowChromeOcclusion.Report {
            WindowChromeOcclusion.inspect(root, isChip: { $0 === chip }, isBackdrop: { $0 === backdrop })
        }
        XCTAssertTrue(report().findings.isEmpty)
        backdrop.removeFromSuperview(); root.addSubview(backdrop)
        XCTAssertEqual(report().findings.count, 1)
        backdrop.isHidden = true
        XCTAssertTrue(report().findings.isEmpty)
    }
    func testTraversalLimitCannotBeReportedAsComplete() {
        let root = NSView()
        for _ in 0..<4000 { root.addSubview(NSView()) }
        XCTAssertFalse(WindowChromeOcclusion.inspect(root).complete)
    }

    func testOuterDisclosureInsetCannotCoverProjectControls() {
        let root = NSView(frame: NSRect(x: 0, y: 0, width: 1500, height: 900))
        let chip = NSView(frame: NSRect(x: 1336, y: 792, width: 31, height: 28))
        let banner = NSView(frame: NSRect(x: 0, y: 793, width: 1500, height: 31))
        root.addSubview(chip); root.addSubview(banner)
        XCTAssertEqual(WindowChromeOcclusion.inspect(root, isChip: { $0 === chip }, isBackdrop: { $0 === banner }).findings.count, 1)
    }

}
