import XCTest
@testable import CommandemMenuBar

/// DesktopGestureFeedbackAppearance is pure (no UserDefaults); the Prefs
/// half is exercised through an isolated UserDefaults suite, mirroring
/// DesktopGestureProfileTests' own fixture-suite pattern so this file never
/// touches the shared `.standard` domain other concurrent test processes
/// contend on.
@MainActor
final class DesktopGestureFeedbackSettingsTests: XCTestCase {
    private func freshSuite() -> (defaults: UserDefaults, name: String) {
        let suite = "gesture-feedback-fixture-" + UUID().uuidString
        return (ScratchDefaults(suiteName: suite)!, suite)
    }

    func testDefaultAppearanceWhenNothingStored() {
        let (defaults, suite) = freshSuite()
        defer { defaults.removePersistentDomain(forName: suite) }
        let appearance = DesktopGestureFeedbackPrefs.appearance(defaults: defaults)
        XCTAssertTrue(appearance.visible)
        XCTAssertEqual(appearance.size, .medium)
        XCTAssertFalse(appearance.highContrast)
    }

    func testVisibleToggleRoundTrips() {
        let (defaults, suite) = freshSuite()
        defer { defaults.removePersistentDomain(forName: suite) }
        defaults.set(false, forKey: DesktopGestureFeedbackPrefs.visibleKey)
        XCTAssertFalse(DesktopGestureFeedbackPrefs.appearance(defaults: defaults).visible)
        defaults.set(true, forKey: DesktopGestureFeedbackPrefs.visibleKey)
        XCTAssertTrue(DesktopGestureFeedbackPrefs.appearance(defaults: defaults).visible)
    }

    func testSizeRoundTripsAllCases() {
        let (defaults, suite) = freshSuite()
        defer { defaults.removePersistentDomain(forName: suite) }
        for size in DesktopGestureFeedbackSize.allCases {
            defaults.set(size.rawValue, forKey: DesktopGestureFeedbackPrefs.sizeKey)
            XCTAssertEqual(DesktopGestureFeedbackPrefs.appearance(defaults: defaults).size, size)
        }
    }

    func testUnknownStoredSizeStringFallsBackToMedium() {
        let (defaults, suite) = freshSuite()
        defer { defaults.removePersistentDomain(forName: suite) }
        defaults.set("gigantic", forKey: DesktopGestureFeedbackPrefs.sizeKey)
        XCTAssertEqual(DesktopGestureFeedbackPrefs.appearance(defaults: defaults).size, .medium)
    }

    func testHighContrastRoundTrips() {
        let (defaults, suite) = freshSuite()
        defer { defaults.removePersistentDomain(forName: suite) }
        XCTAssertFalse(DesktopGestureFeedbackPrefs.appearance(defaults: defaults).highContrast)
        defaults.set(true, forKey: DesktopGestureFeedbackPrefs.highContrastKey)
        XCTAssertTrue(DesktopGestureFeedbackPrefs.appearance(defaults: defaults).highContrast)
    }

    func testSizeScaleMath() {
        XCTAssertEqual(DesktopGestureFeedbackSize.small.scale, 0.85)
        XCTAssertEqual(DesktopGestureFeedbackSize.medium.scale, 1.0)
        XCTAssertEqual(DesktopGestureFeedbackSize.large.scale, 1.3)
    }

    func testAppearanceDerivesBoxAndFontFromSize() {
        let small = DesktopGestureFeedbackAppearance(size: .small)
        XCTAssertEqual(small.labelFontSize, 13 * 0.85)
        XCTAssertEqual(small.boxSize, CGSize(width: 330 * 0.85, height: 44 * 0.85))
        let large = DesktopGestureFeedbackAppearance(size: .large)
        XCTAssertEqual(large.labelFontSize, 13 * 1.3)
        XCTAssertEqual(large.boxSize, CGSize(width: 330 * 1.3, height: 44 * 1.3))
    }

    func testHighContrastDerivesStrokeAlphaAndBorder() {
        let normal = DesktopGestureFeedbackAppearance(highContrast: false)
        XCTAssertEqual(normal.strokeWidth, 3)
        XCTAssertEqual(normal.backgroundAlpha, 0.96)
        XCTAssertEqual(normal.borderWidth, 0)
        let high = DesktopGestureFeedbackAppearance(highContrast: true)
        XCTAssertEqual(high.strokeWidth, 5)
        XCTAssertEqual(high.backgroundAlpha, 1)
        XCTAssertEqual(high.borderWidth, 2)
    }

    func testDefaultAppearanceConstantMatchesFreshStruct() {
        XCTAssertEqual(DesktopGestureFeedbackAppearance.default, DesktopGestureFeedbackAppearance())
    }
}
