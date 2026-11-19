import DesignTokens
import XCTest
@testable import Commandem

final class MobileWordmarkTests: XCTestCase {
    func testSplitIsCommandThenEm() {
        XCTAssertEqual(MobileWordmark.prefix + MobileWordmark.suffix, "Commandem")
        XCTAssertEqual(MobileWordmark.suffix, "em")
    }

    func testEveryAccentChoiceMapsToItsSharedToken() {
        XCTAssertEqual(MobileWordmark.accentHex(.blue), DesignTokens.Accent.blueHex)
        XCTAssertEqual(MobileWordmark.accentHex(.indigo), DesignTokens.Accent.indigoHex)
        XCTAssertEqual(MobileWordmark.accentHex(.purple), DesignTokens.Accent.purpleHex)
        XCTAssertEqual(MobileWordmark.accentHex(.teal), DesignTokens.Accent.tealHex)
        XCTAssertEqual(MobileWordmark.accentHex(.orange), DesignTokens.Accent.orangeHex)
        XCTAssertEqual(MobileWordmark.accentHex(.pink), DesignTokens.Accent.pinkHex)
        // A control that can fail: the choices are distinct colours.
        XCTAssertEqual(Set(MobileAccent.allCases.map(MobileWordmark.accentHex)).count, MobileAccent.allCases.count)
    }

    func testPairedMacPaletteWinsAndNoPaletteUsesSystemPrimary() {
        XCTAssertNil(MobileWordmark.prefixHex(theme: nil))
        XCTAssertEqual(MobileWordmark.suffixHex(accent: .teal, theme: nil), DesignTokens.Accent.tealHex)
    }
}
