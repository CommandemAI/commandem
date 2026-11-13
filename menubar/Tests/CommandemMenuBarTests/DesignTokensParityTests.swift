import XCTest
import SwiftUI
import DesignTokens
@testable import CommandemMenuBar

// DesignTokensParityTests is Mission 817's "assert byte-equal values in a
// test first" bar: before AppTheme.swift and ios/Sources/StatusPalette.swift
// switched from hand-copied Color(hex:) literals to the generated
// DesignTokens (contract/tokens.json -> internal/designtokens -> this
// file's DesignTokens.generated.swift), these hex strings were the literal
// values both files hard-coded. This test pins the OLD values (copied here,
// not derived from DesignTokens) and asserts the generated token set still
// resolves to them -- so the AppTheme.swift/StatusPalette.swift edits in
// this commit could not have silently changed a rendered color.
// ISOLATION: StatusPalette.styleKey is GLOBAL; StatusPalette.style already
// takes an injectable `defaults:` parameter (default TestPrefsOverride.
// defaults) -- armed here so withStatusStyle's writes land in an isolated
// suite instead of racing other `swift test` processes on the real, shared
// UserDefaults.standard domain.
final class DesignTokensParityTests: XCTestCase {
    private var suiteName: String!
    private var isolatedDefaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suiteName = "commandem-design-tokens-parity-test-\(UUID().uuidString)"
        isolatedDefaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = isolatedDefaults
    }

    override func tearDown() {
        TestPrefsOverride.active = nil
        isolatedDefaults.removePersistentDomain(forName: suiteName)
        isolatedDefaults = nil
        super.tearDown()
    }

    // The exact strings AppTheme.swift's StatusPalette.stoplight case used
    // to hard-code, before this commit.
    func testStoplightMatchesThePreviouslyHandCopiedHex() {
        XCTAssertEqual(DesignTokens.Status.Stoplight.goodHex, "21BA45")
        XCTAssertEqual(DesignTokens.Status.Stoplight.badHex, "DB2828")
        XCTAssertEqual(DesignTokens.Status.Stoplight.warnHex, "FBBD08")
        XCTAssertEqual(DesignTokens.Status.Stoplight.infoHex, "2185D0")
    }

    // The exact strings AppTheme.swift's StatusPalette.colorBlind case AND
    // ios/Sources/StatusPalette.swift (hand-copied from the former, by its
    // own comment) used to hard-code, before this commit.
    func testColorBlindMatchesThePreviouslyHandCopiedHex() {
        XCTAssertEqual(DesignTokens.Status.ColorBlind.goodHex, "0072B2")
        XCTAssertEqual(DesignTokens.Status.ColorBlind.badHex, "D55E00")
        XCTAssertEqual(DesignTokens.Status.ColorBlind.warnHex, "E69F00")
        XCTAssertEqual(DesignTokens.Status.ColorBlind.infoHex, "56B4E9")
    }

    // The exact strings AppTheme.swift's AccentChoice.color used to
    // hard-code per case, before this commit.
    func testAccentMatchesThePreviouslyHandCopiedHex() {
        XCTAssertEqual(DesignTokens.Accent.blueHex, "0A84FF")
        XCTAssertEqual(DesignTokens.Accent.indigoHex, "5E5CE6")
        XCTAssertEqual(DesignTokens.Accent.purpleHex, "BF5AF2")
        XCTAssertEqual(DesignTokens.Accent.pinkHex, "FF375F")
        XCTAssertEqual(DesignTokens.Accent.redHex, "FF453A")
        XCTAssertEqual(DesignTokens.Accent.orangeHex, "FF9F0A")
        XCTAssertEqual(DesignTokens.Accent.yellowHex, "FFD60A")
        XCTAssertEqual(DesignTokens.Accent.greenHex, "30D158")
        XCTAssertEqual(DesignTokens.Accent.tealHex, "40C8E0")
        XCTAssertEqual(DesignTokens.Accent.graphiteHex, "98989D")
        XCTAssertEqual(DesignTokens.Accent.cbBlueHex, "0072B2")
        XCTAssertEqual(DesignTokens.Accent.cbSkyHex, "56B4E9")
        XCTAssertEqual(DesignTokens.Accent.cbGreenHex, "009E73")
        XCTAssertEqual(DesignTokens.Accent.cbVermilionHex, "D55E00")
        XCTAssertEqual(DesignTokens.Accent.cbPurpleHex, "CC79A7")
    }

    // AppTheme.swift's StatusPalette.good/bad/warn/info now READS
    // DesignTokens instead of a literal for the stoplight/colorBlind cases
    // -- assert the live call site still resolves to the same Color as the
    // old hard-coded hex, by comparing against a Color built straight from
    // the pinned string above (the same Color(hex:) initializer the old
    // code used). Drives StatusPalette.style via its own UserDefaults key
    // (styleKey), the same pattern other tests in this file use for
    // AppKit/UserDefaults-backed prefs (e.g. ChatCapacityErrorTests),
    // saving and restoring the prior value.
    private func withStatusStyle(_ style: StatusPaletteStyle, _ body: () -> Void) {
        isolatedDefaults.set(style.rawValue, forKey: StatusPalette.styleKey)
        defer { isolatedDefaults.removeObject(forKey: StatusPalette.styleKey) }
        body()
    }

    func testStatusPaletteStoplightCallSiteUnchanged() {
        withStatusStyle(.stoplight) {
            XCTAssertEqual(StatusPalette.good, Color(hex: "21BA45"))
            XCTAssertEqual(StatusPalette.bad, Color(hex: "DB2828"))
            XCTAssertEqual(StatusPalette.warn, Color(hex: "FBBD08"))
            XCTAssertEqual(StatusPalette.info, Color(hex: "2185D0"))
        }
    }

    func testStatusPaletteColorBlindCallSiteUnchanged() {
        withStatusStyle(.colorBlind) {
            XCTAssertEqual(StatusPalette.good, Color(hex: "0072B2"))
            XCTAssertEqual(StatusPalette.bad, Color(hex: "D55E00"))
            XCTAssertEqual(StatusPalette.warn, Color(hex: "E69F00"))
            XCTAssertEqual(StatusPalette.info, Color(hex: "56B4E9"))
        }
    }

    // AppTheme.swift's AccentChoice.color now READS DesignTokens instead of
    // a literal -- assert the live call site is unchanged.
    func testAccentChoiceCallSiteUnchanged() {
        XCTAssertEqual(AccentChoice.cbVermilion.color, Color(hex: "D55E00"))
        XCTAssertEqual(AccentChoice.graphite.color, Color(hex: "98989D"))
        XCTAssertEqual(AccentChoice.system.color, nil)
    }
}
