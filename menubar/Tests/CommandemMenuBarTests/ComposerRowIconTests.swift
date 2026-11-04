import AppKit
import XCTest
@testable import CommandemMenuBar

/// The loadout trigger is an icon-only DeferredMenu among 18pt row icons. It
/// once drew its glyph at the text chip's 9pt leading-symbol size. Pin that
/// its configured size and hit square match the attach control at every
/// density (attach uses cd(18) / cd(30) == ComposerRowIcon).
@MainActor
final class ComposerRowIconTests: XCTestCase {
    func testLoadoutSymbolSizeMatchesAttachAtEveryDensity() {
        for density in ControlDensityPrefs.all {
            let menu = DeferredMenu.rowIcon(symbolName: "slider.horizontal.3",
                                            accessibilityLabel: "Loadout", density: density) { [] }
            let attach = ControlDensityPrefs.scaled(18, for: density)
            XCTAssertEqual(menu.resolvedSymbolSize, attach, "density \(density)")
            XCTAssertEqual(ComposerRowIcon.pointSize(density: density), attach)
            XCTAssertEqual(ComposerRowIcon.hitSide(density: density),
                           ControlDensityPrefs.scaled(30, for: density))
        }
    }

    func testTextChipSymbolSizeIsUnchanged() {
        for density in ControlDensityPrefs.all {
            let chip = DeferredMenu(title: "Opus", symbolName: "sparkles",
                                    accessibilityLabel: "Model", density: density) { [] }
            XCTAssertEqual(chip.resolvedSymbolSize, ComposerChip.symbolSize(density: density))
            XCTAssertEqual(ComposerChip.symbolSize(density: density),
                           ControlDensityPrefs.scaled(9, for: density))
        }
    }
}
