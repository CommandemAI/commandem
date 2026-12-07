import XCTest
@testable import CommandemMenuBar

/// Owner 2026-12-06: at the narrow width of the composer in the report
/// (about 385 pt) the strip showed "Context 91%" and hid the Weekly usage.
final class ComposerUsageOverContextTests: XCTestCase {
    private let narrow: CGFloat = 385

    func testNarrowWidthIsCompact() {
        XCTAssertTrue(ComposerStripMetrics.isCompact(width: narrow))
    }

    func testWeeklyUsageIsShownAtNarrowWidth() {
        XCTAssertTrue(ComposerStripMetrics.weeklyMeterShown(compact: ComposerStripMetrics.isCompact(width: narrow)))
        XCTAssertTrue(ComposerStripMetrics.weeklyMeterShown(compact: false))
    }

    func testContextYieldsToUsageOnlyWhenCompactAndUsageAvailable() {
        XCTAssertTrue(ComposerStripMetrics.contextLabelYields(compact: true, weeklyAvailable: true))
        XCTAssertFalse(ComposerStripMetrics.contextLabelYields(compact: true, weeklyAvailable: false),
                       "no usage to show: context keeps its slot")
        XCTAssertFalse(ComposerStripMetrics.contextLabelYields(compact: false, weeklyAvailable: true),
                       "wide strip fits both")
    }

    func testCompactLabelDropsContextButKeepsCostFallbackRules() {
        XCTAssertEqual(ChatHeaderTelemetry.compactLabelText(base: "Context 91%", yieldsToUsage: true), "")
        XCTAssertEqual(ChatHeaderTelemetry.compactLabelText(base: "Context 91%", yieldsToUsage: false), "Context 91%")
    }

    func testContextReadoutIsAnIconWithNoText() {
        XCTAssertEqual(ChatHeaderTelemetry.contextVisibleText(), "")
        XCTAssertEqual(ChatHeaderTelemetry.contextStatusSymbol(cumulativeTurnSpend: false), "circle.lefthalf.filled")
        XCTAssertEqual(ChatHeaderTelemetry.contextStatusSymbol(cumulativeTurnSpend: true), "arrow.up.circle")
    }
}
