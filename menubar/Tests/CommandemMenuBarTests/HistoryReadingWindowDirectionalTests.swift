import Foundation
import XCTest
@testable import CommandemMenuBar

final class HistoryReadingWindowDirectionalTests: XCTestCase {
    private func id(_ n: Int) -> UUID {
        UUID(uuidString: String(format: "00000000-0000-0000-0009-%012d", n))!
    }
    private func evidence(_ current: Range<Int>, anchor: Int,
                          visible: Set<UUID>? = nil, protected: Set<UUID> = []) -> HistoryReadingWindow.Evidence {
        let seen = visible ?? Set(current.map(id))
        return .init(token: .init(presentation: id(999), publication: 2, interaction: 3),
            currentIDs: current.map(id), anchorID: id(anchor), visibleIDs: seen,
            requiredCoverageIDs: seen, protectedIDs: protected,
            provenAboveViewport: [], provenBelowViewport: [], coverageComplete: true)
    }
    private func select(_ direction: HistoryReadingWindow.Direction,
                        _ evidence: HistoryReadingWindow.Evidence) -> Result<HistoryReadingWindow.Selection, HistoryReadingWindow.Rejection> {
        HistoryReadingWindow.select(ordered: (0..<100).map { .init(id: id($0), cost: 200) },
            direction: direction, evidence: evidence, currentToken: evidence.token,
            hasUnloadedBefore: false, hasUnloadedAfter: false)
    }
    func testOlderDropsTrailingVisibleRowsButKeepsExactAnchorAndSelection() throws {
        let proof = evidence(40..<100, anchor: 40, protected: [id(43)])
        let result = try select(.older, proof).get()
        XCTAssertEqual(result.ids, (0..<60).map(id))
        XCTAssertEqual(result.anchorID, id(40))
        XCTAssertTrue(result.ids.contains(id(43)))
        XCTAssertFalse(result.ids.contains(id(99)))
        XCTAssertEqual(result.cost, 12_000)
    }
    func testNewerDropsLeadingVisibleRowsButKeepsExactAnchorAndFindPin() throws {
        let proof = evidence(0..<60, anchor: 59, protected: [id(56)])
        let result = try select(.newer, proof).get()
        XCTAssertEqual(result.ids, (40..<100).map(id))
        XCTAssertEqual(result.anchorID, id(59))
        XCTAssertTrue(result.ids.contains(id(56)))
        XCTAssertFalse(result.ids.contains(id(0)))
        XCTAssertEqual(result.cost, 12_000)
    }
    func testUnknownRowsAndDistantSelectionRemainPinned() {
        let unknown = evidence(40..<100, anchor: 40, visible: [id(40)])
        let selected = evidence(40..<100, anchor: 40, protected: [id(99)])
        for proof in [unknown, selected] {
            switch select(.older, proof) {
            case .success: XCTFail("Unknown rows and explicit selection cannot be evicted for progress")
            case .failure(let error): XCTAssertEqual(error, .noProgress)
            }
        }
    }
}
