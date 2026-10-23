import SwiftUI
import XCTest
@testable import CommandemMenuBar

/// Candidate API controls for the Text builders used by the compact views.
/// Host compilation and rendering are required; these are not old-API RED tests.
@MainActor
final class CompactQuotaTypographyTests: XCTestCase {
    private let expectedFont = Font.system(size: 10, weight: .semibold).monospacedDigit()

    private func window(tag: String, value: Double?) -> ProviderQuotaWindow {
        .init(tag: tag, title: tag == "5h" ? "Session (5h)" : "Weekly (7d)",
              usedPercentage: value, status: "allowed", overage: false,
              stale: false, resetsAt: nil)
    }

    private func expectedLabel(_ value: String) -> Text {
        Text(value).font(expectedFont)
    }

    func testCompactValueFontRejectsDifferentSizeAndProportionalDigits() {
        let actual = ProviderQuotaChip.percentageLabel(55)
        let sameGlyphs = "55%"
        XCTAssertEqual(actual, expectedLabel(sameGlyphs))
        XCTAssertEqual(Typography.compactQuotaValue, expectedFont)
        XCTAssertNotEqual(actual, Text(sameGlyphs)
            .font(.system(size: 9, weight: .semibold).monospacedDigit()))
        XCTAssertNotEqual(actual, Text(sameGlyphs)
            .font(.system(size: 10, weight: .semibold)))
    }

    func testMatchedSessionAndWeeklyValuesUseTheSameNumericStyle() throws {
        for tag in ["5h", "7d"] {
            let quota = window(tag: tag, value: 55)
            let value = try XCTUnwrap(quota.usedPercentage)
            let chip = ProviderQuotaChip.percentageLabel(value)
            let meter = ComposerWeeklyQuotaMeter.percentageLabel(
                ComposerWeeklyQuotaPresentation(window: quota).percentageText)
            XCTAssertEqual(chip, expectedLabel("55%"), tag)
            XCTAssertEqual(meter, chip, tag)
        }
    }

    func testSwappingSessionAndWeeklyValuesDoesNotChangeTheirNumericStyle() throws {
        for values in [[42.0, 68.0], [68.0, 42.0]] {
            for (tag, value) in zip(["5h", "7d"], values) {
                let quota = window(tag: tag, value: value)
                let percentage = try XCTUnwrap(quota.usedPercentage)
                let expected = expectedLabel(String(Int(value)) + "%")
                XCTAssertEqual(ProviderQuotaChip.percentageLabel(percentage), expected, tag)
                XCTAssertEqual(ComposerWeeklyQuotaMeter.percentageLabel(
                    ComposerWeeklyQuotaPresentation(window: quota).percentageText), expected, tag)
            }
        }
    }

    func testExistingRoundingAndWeeklyUnknownAndOverflowLabelsArePreserved() {
        XCTAssertEqual(ProviderQuotaChip.percentageLabel(55.4), expectedLabel("55%"))
        XCTAssertEqual(ProviderQuotaChip.percentageLabel(55.5), expectedLabel("56%"))
        for (value, label) in [(nil as Double?, "?"), (1000.0, "999+%")] {
            let meter = ComposerWeeklyQuotaPresentation(window: window(tag: "7d", value: value))
            XCTAssertEqual(meter.percentageText, label)
            XCTAssertEqual(ComposerWeeklyQuotaMeter.percentageLabel(meter.percentageText), expectedLabel(label))
        }
    }
}
