import Foundation
import XCTest
@testable import CommandemMenuBar

/// Architecture guard only. Actual pixels are received separately; one Canvas
/// in source does not certify frame time or native render performance.
final class ProviderOwnerBatchedChartSourceTests: XCTestCase {
    func testProviderFillTreatmentRetainsOneCanvasAndNoPerBarSwiftUILayers() throws {
        let menubar = URL(fileURLWithPath: #filePath).deletingLastPathComponent()
            .deletingLastPathComponent().deletingLastPathComponent()
        let source = try String(contentsOf: menubar.appendingPathComponent("Sources/CommandemMenuBar/UsageDashboard.swift"),
                                encoding: .utf8)
        let start = try XCTUnwrap(source.range(of: "struct UsageBarChart:"))
        let end = try XCTUnwrap(source.range(of: "struct UsageReadout:", range: start.upperBound..<source.endIndex))
        let chart = String(source[start.lowerBound..<end.lowerBound])
        let whole = NSRange(chart.startIndex..<chart.endIndex, in: chart)
        let canvases = try NSRegularExpression(pattern: #"\bCanvas\s*(?:\([^{}]*\))?\s*\{"#)
        let perElementViews = try NSRegularExpression(pattern: #"\bForEach\s*\("#)
        XCTAssertEqual(canvases.numberOfMatches(in: chart, range: whole), 1,
                       "The provider treatment must keep the chart's single batched Canvas")
        XCTAssertEqual(perElementViews.numberOfMatches(in: chart, range: whole), 0,
                       "Bars and stacked segments must remain Canvas paths, not per-bar SwiftUI layers")
    }
}
