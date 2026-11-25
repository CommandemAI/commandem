import SwiftUI
import XCTest
@testable import CommandemMenuBar

final class DashStripPlanTests: XCTestCase {
    func testCompactStripPlanIsTwoRowsAtMost() {
        for columns in 1...8 {
            for count in [3, 8, 12] {
                let collapsed = DashStripItem.items(count: count, columns: columns, expanded: false)
                XCTAssertLessThanOrEqual(DashStripItem.rows(collapsed.count, columns: columns), 2,
                                         "\(count) tiles in \(columns) columns")
                let hidden = collapsed.compactMap { item -> Int? in
                    if case .more(let n) = item { return n }
                    return nil
                }.first ?? 0
                let shown = collapsed.filter { if case .tile = $0 { return true }; return false }.count
                XCTAssertEqual(shown + hidden, count, "every tile is shown or counted in More")
            }
        }
        // Expanded shows everything plus a way back.
        let open = DashStripItem.items(count: 8, columns: 3, expanded: true)
        XCTAssertEqual(open.filter { if case .tile = $0 { return true }; return false }.count, 8)
        XCTAssertEqual(open.last, .fewer)
        // Nothing hidden when it fits: no toggle.
        XCTAssertEqual(DashStripItem.items(count: 8, columns: 4, expanded: false).count, 8)
        XCTAssertEqual(DashStripItem.items(count: 8, columns: 3, expanded: false).last, .more(3))
    }
}
