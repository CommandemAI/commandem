import SwiftUI
import XCTest
@testable import CommandemMenuBar

// ControlDensityPrefs contract tests. The load-bearing promises:
//
//   1. COMPACT REPRODUCES THE PRE-PREF SIZES (within a point). The bases in
//      code were chosen against the shipped dimensions (26pt composer boxes,
//      ~13pt roadmap glyphs, ~10pt badge text); if factor("compact") drifts,
//      "Compact = today's sizes" silently becomes false and the Settings
//      caption lies.
//   2. Densities are strictly ordered, so "larger" always means larger.
//   3. effective() validates junk and honors the snapshot-harness override
//      WITHOUT touching UserDefaults (the seam the density snapshots use).
final class ControlDensityTests: XCTestCase {

    override func tearDown() {
        ControlDensityPrefs.override = nil
        super.tearDown()
    }

    func testCompactReproducesPrePrefSizes() {
        // (base at Regular) -> the pre-pref dimension Compact must round to.
        let contract: [(base: CGFloat, prePref: CGFloat)] = [
            (24, 20),  // action-bar hit frame: was glyph-bounds (~13-20pt)
            (13, 11),  // action-bar glyph: was .caption (~10-11pt)
            (30, 26),  // composer control box: was 26
            (18, 15),  // attach "+" glyph: was 15
            (14, 12),  // Send label: was 12
            (12, 10),  // roadmap badge text: was .caption2 (~10)
            (15, 13),  // roadmap row glyph: was default body (~13)
        ]
        for c in contract {
            XCTAssertEqual(ControlDensityPrefs.scaled(c.base, for: "compact"),
                           c.prePref,
                           "compact must reproduce the pre-density size for base \(c.base)")
        }
    }

    func testDensitiesAreStrictlyOrdered() {
        for base: CGFloat in [12, 13, 18, 24, 30] {
            let c = ControlDensityPrefs.scaled(base, for: "compact")
            let r = ControlDensityPrefs.scaled(base, for: "regular")
            let l = ControlDensityPrefs.scaled(base, for: "large")
            XCTAssertLessThan(c, r, "compact < regular for base \(base)")
            XCTAssertLessThan(r, l, "regular < large for base \(base)")
        }
    }

    func testRegularIsIdentity() {
        // Bases are declared AT Regular, so Regular must pass them through.
        XCTAssertEqual(ControlDensityPrefs.scaled(24, for: "regular"), 24)
        XCTAssertEqual(ControlDensityPrefs.scaled(13, for: "regular"), 13)
    }

    func testEffectiveValidatesAndDefaultsToRegular() {
        XCTAssertEqual(ControlDensityPrefs.effective("compact"), "compact")
        XCTAssertEqual(ControlDensityPrefs.effective("banana"),
                       ControlDensityPrefs.defaultName,
                       "junk in the pref store must fall back to the default")
        XCTAssertEqual(ControlDensityPrefs.defaultName, "regular",
                       "Regular is the new default (owner feedback: buttons too small)")
    }

    func testOverrideOutranksStoredValue() {
        ControlDensityPrefs.override = "large"
        XCTAssertEqual(ControlDensityPrefs.effective("compact"), "large",
                       "the snapshot-harness override must win over any stored pref")
        XCTAssertEqual(ControlDensityPrefs.current, "large")
        ControlDensityPrefs.override = nil
        XCTAssertEqual(ControlDensityPrefs.effective("compact"), "compact")
    }

    func testControlSizeLadder() {
        XCTAssertEqual(ControlDensityPrefs.controlSize("compact"), .small)
        XCTAssertEqual(ControlDensityPrefs.controlSize("regular"), .regular)
        XCTAssertEqual(ControlDensityPrefs.controlSize("large"), .large)
        XCTAssertEqual(ControlDensityPrefs.controlSize("junk"), .regular)
    }
}
