import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

final class RelaunchIdleBaselineTests: XCTestCase {
    private typealias Census = RelaunchProcessCensus
    private typealias Policy = RelaunchIdleBaseline
    private func row(_ pid: Int32, _ ppid: Int32, birth: Int64 = 1, state: Int32 = Int32(SSLEEP)) -> Census.Row {
        .init(pid: pid, ppid: ppid, startSeconds: birth, startMicroseconds: 7, state: state)
    }
    private var proxy: Census.Identity { row(100, 1).identity }
    private var primary: Census.Row { row(101, 100) }
    private var helper: Census.Row { row(102, 101) }
    private var resident: Census.Row { row(103, 102) }
    private var idle: Census.Observation { .init(proxy: proxy, descendants: [primary, helper, resident]) }
    private var baseline: Policy.Baseline {
        .init(proxy: proxy, primary: primary.identity,
            descendants: Set([primary, helper, resident].map(\.identity)))
    }

    func testSoleNativePrimaryAndResidentRuntimeCohortCanBeRecordedWithoutPaths() {
        XCTAssertEqual(Policy.capture(idle), baseline)
        XCTAssertNil(Policy.capture(.init(proxy: proxy, descendants: [primary, row(104, 100)])),
            "multiple direct children do not identify a sole primary")
    }
    func testSameIdleRuntimeCohortIsZeroNewWork() {
        XCTAssertEqual(Policy.workCount(baseline: baseline, current: idle), 0)
        XCTAssertEqual(Policy.workCount(baseline: baseline,
            current: .init(proxy: proxy, descendants: [primary, helper])), 0,
            "a resident helper disappearing is not new work")
    }
    func testNewGrandchildAndReusedPIDBirthAreNewWork() {
        XCTAssertEqual(Policy.workCount(baseline: baseline,
            current: .init(proxy: proxy, descendants: idle.descendants + [row(104, 103)])), 1)
        XCTAssertEqual(Policy.workCount(baseline: baseline,
            current: .init(proxy: proxy, descendants: [primary, row(102, 101, birth: 2), resident])), 1,
            "PID equality must not bless a different process lifetime")
    }
    func testMissingBaselineChangedProxyOrMissingPrimaryRemainsUnknown() {
        XCTAssertNil(Policy.workCount(baseline: nil, current: idle))
        XCTAssertNil(Policy.workCount(baseline: baseline, current: nil))
        XCTAssertNil(Policy.workCount(baseline: baseline,
            current: .init(proxy: row(100, 1, birth: 2).identity, descendants: idle.descendants)))
        XCTAssertNil(Policy.workCount(baseline: baseline,
            current: .init(proxy: proxy, descendants: [helper, resident])))
        XCTAssertNil(Policy.workCount(baseline: baseline,
            current: .init(proxy: proxy, descendants: [row(101, 100, birth: 2), helper, resident])))
    }
    func testEachTurnEndRecordsFullCurrentCohortIncludingAlreadyPresentBackgroundProcess() {
        // Exact coordinator contract, including its limitation: a worker
        // already present at recording becomes part of that idle cohort.
        let current = Census.Observation(proxy: proxy, descendants: idle.descendants + [row(104, 103)])
        XCTAssertEqual(Policy.workCount(baseline: baseline, current: current), 1)
        let refreshed = Policy.capture(current)
        XCTAssertEqual(refreshed?.descendants, Set(current.descendants.map(\.identity)))
        if let refreshed { XCTAssertEqual(Policy.workCount(baseline: refreshed, current: current), 0) }
    }
    func testMalformedDisconnectedCyclicAndOversizedCohortsCannotProveIdle() {
        XCTAssertNil(Policy.capture(.init(proxy: proxy, descendants: [primary, primary])))
        XCTAssertNil(Policy.capture(.init(proxy: proxy, descendants: [primary, row(102, 999)])))
        XCTAssertNil(Policy.capture(.init(proxy: proxy, descendants: [primary, row(102, 103), row(103, 102)])))
        let tooMany = (0...Policy.maximumDescendants).map { row(Int32(200 + $0), 100) }
        XCTAssertNil(Policy.capture(.init(proxy: proxy, descendants: tooMany)))
    }
    func testBusyOrQueuedAggregateStillRequiresDecisionEvenWithIdleCount() {
        let chat = RelaunchGuardChat(id: "owned", label: "fixture", agent: "codex",
            busy: true, live: true, pid: 100, willDetach: false)
        XCTAssertEqual(RelaunchWorkGuard.risks(chats: [chat], descendants: [100: 0]).map(\.id), ["owned"])
    }
}
