import Darwin
import XCTest
@testable import CommandemMenuBar

final class RelaunchProcessRowsetTests: XCTestCase {
    private typealias Census = RelaunchProcessCensus
    private func row(_ pid: Int32, _ ppid: Int32, birth: Int64 = 1, state: Int32 = Int32(SSLEEP)) -> Census.Row {
        .init(pid: pid, ppid: ppid, startSeconds: birth, startMicroseconds: 9, state: state)
    }
    private var root: Census.Row { row(100, 1) }
    private var rows: [Census.Row] { [root, row(101, 100), row(102, 101)] }
    private func observe(first: [Census.Row]? = nil, second: [Census.Row]? = nil,
                         before: Census.Row? = nil, after: Census.Row? = nil) -> [Int32: Census.Observation] {
        Census.observations(roots: [100], first: first ?? rows, second: second ?? rows,
            before: [100: before ?? root], after: [100: after ?? root])
    }
    func testTwoStableNativeTablesRetainExactBirthsAndAncestry() {
        let value = observe()[100]
        XCTAssertEqual(value?.proxy, root.identity)
        XCTAssertEqual(value?.descendants.map(\.pid), [101, 102])
        XCTAssertEqual(value?.descendants.map(\.identity), [row(101, 100).identity, row(102, 101).identity])
    }
    func testRunnableSleepingTransitionsAreNotProcessIdentityChanges() {
        XCTAssertNotNil(observe(second: [root, row(101, 100, state: Int32(SRUN)), row(102, 101)])[100])
    }
    func testChangedProxyOrDescendantBirthAndAppearanceRemainUnknown() {
        XCTAssertTrue(observe(after: row(100, 1, birth: 2)).isEmpty)
        XCTAssertTrue(observe(second: [row(100, 1, birth: 2), row(101, 100), row(102, 101)]).isEmpty)
        XCTAssertTrue(observe(second: [root, row(101, 100), row(102, 101, birth: 2)]).isEmpty)
        XCTAssertTrue(observe(second: rows + [row(103, 102)]).isEmpty)
        XCTAssertTrue(observe(second: [root, row(101, 100)]).isEmpty)
    }
    func testZombieIntermediateRetainsLiveGrandchildAndPartialOrDuplicateTablesRefuse() {
        let stable = [root, row(101, 100), row(102, 101, state: Int32(SZOMB)), row(103, 102)]
        XCTAssertEqual(observe(first: stable, second: stable)[100]?.descendants.map(\.pid), [101, 102, 103])
        XCTAssertTrue(Census.observations(roots: [100], first: nil, second: rows,
            before: [100: root], after: [100: root]).isEmpty)
        XCTAssertTrue(observe(first: rows + [rows[1]]).isEmpty)
        XCTAssertTrue(Census.observations(roots: [100, 100], first: rows, second: rows,
            before: [100: root], after: [100: root]).isEmpty)
    }
}
