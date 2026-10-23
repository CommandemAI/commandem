import XCTest
@testable import CommandemMenuBar

/// UNRUN: native-host qualification owns execution. These controls precede implementation.
final class ResizableSectionLayoutTests: XCTestCase {
    private func specs(_ fractions: [Double], minimum: CGFloat = 20) -> [ResizableSectionSpec] {
        fractions.enumerated().map {
            .init(id: "section-\($0.offset)", minHeight: minimum, collapsedHeight: 12,
                  defaultFraction: $0.element, collapsible: true)
        }
    }

    func testTwoAndThreeSectionsAccountForEveryDivider() {
        let cases: [([Double], CGFloat, [CGFloat])] = [([0.5, 0.5], 101, [50, 50]),
                                                       ([0.2, 0.3, 0.5], 302, [60, 90, 150])]
        for (fractions, available, expected) in cases {
            let values = specs(fractions)
            let result = ResizableSectionLayout.sizes(available: available, divider: 1,
                                                       specs: values, states: [])
            for (actual, wanted) in zip(result, expected) { XCTAssertEqual(actual, wanted, accuracy: 0.0001) }
            XCTAssertEqual(result.reduce(0, +) + CGFloat(values.count - 1), available, accuracy: 0.0001)
        }
    }

    func testMalformedSavedStateReconcilesByIDInSpecOrder() {
        let values = specs([0.2, 0.3, 0.5])
        let saved: [ResizableSectionState] = [
            .init(id: "section-2", fraction: 0.5),
            .init(id: "removed", fraction: 1),
            .init(id: "section-0", fraction: .nan, collapsed: true, restoreFraction: -.infinity),
        ]
        let result = ResizableSectionLayout.normalized(specs: values, saved: saved)
        XCTAssertEqual(result.map(\.id), values.map(\.id))
        XCTAssertEqual(result.map(\.fraction), [0.2, 0.3, 0.5])
        XCTAssertTrue(result.allSatisfy { $0.fraction.isFinite && $0.restoreFraction.isFinite })
        XCTAssertTrue(result[0].collapsed)
        XCTAssertFalse(result[1].collapsed)
    }

    func testInsufficientHeightFitsTemporarilyWithoutChangingIntent() {
        let values = specs([0.3, 0.7], minimum: 80)
        let state = ResizableSectionLayout.normalized(specs: values, saved: [])
        let small = ResizableSectionLayout.sizes(available: 101, divider: 1, specs: values, states: state)
        XCTAssertEqual(small, [50, 50])
        XCTAssertEqual(state.map(\.fraction), [0.3, 0.7])
        let large = ResizableSectionLayout.sizes(available: 1001, divider: 1, specs: values, states: state)
        XCTAssertEqual(large, [300, 700])
        XCTAssertEqual(ResizableSectionLayout.sizes(available: .nan, divider: 1, specs: values, states: state), [0, 0])
        let extreme = specs([0.5, 0.5], minimum: .greatestFiniteMagnitude)
        XCTAssertEqual(ResizableSectionLayout.sizes(available: 101, divider: 1, specs: extreme, states: []), [50, 50])
    }

    func testMovingAdjacentPairUsesAbsoluteCoordinateAndPreservesOtherSection() {
        let values = specs([0.2, 0.3, 0.5])
        let moved = ResizableSectionLayout.movingDivider(index: 1, to: 181, available: 302,
                                                         divider: 1, specs: values, states: [])
        for (actual, wanted) in zip(moved.map(\.fraction), [0.2, 0.4, 0.4]) {
            XCTAssertEqual(actual, wanted, accuracy: 0.0001)
        }
        let reset = ResizableSectionLayout.resetDivider(index: 1, available: 302, divider: 1,
                                                         specs: values, states: moved)
        for (actual, wanted) in zip(reset.map(\.fraction), [0.2, 0.3, 0.5]) {
            XCTAssertEqual(actual, wanted, accuracy: 0.0001)
        }
    }

    func testCollapseRetainsHeaderAndRestoreShareAndLastExpandedCannotCollapse() {
        let values = specs([0.2, 0.3, 0.5])
        let initial = ResizableSectionLayout.normalized(specs: values, saved: [])
        let collapsed = ResizableSectionLayout.togglingCollapse(index: 0, available: 302, divider: 1,
                                                                specs: values, states: initial)
        XCTAssertTrue(collapsed[0].collapsed)
        XCTAssertEqual(collapsed[0].restoreFraction, initial[0].fraction)
        let sizes = ResizableSectionLayout.sizes(available: 302, divider: 1, specs: values, states: collapsed)
        XCTAssertEqual(sizes[0], 12)
        XCTAssertEqual(sizes.reduce(0, +), 300, accuracy: 0.0001)
        XCTAssertEqual(ResizableSectionLayout.togglingCollapse(index: 0, available: 302, divider: 1,
                                                               specs: values, states: collapsed), initial)
        let second = ResizableSectionLayout.togglingCollapse(index: 1, available: 302, divider: 1,
                                                             specs: values, states: collapsed)
        XCTAssertEqual(ResizableSectionLayout.togglingCollapse(index: 2, available: 302, divider: 1,
                                                               specs: values, states: second), second)
    }

    func testActiveMinimumClampedNoOpPreservesStateAndRealMovePreservesOtherFrames() {
        let values: [ResizableSectionSpec] = [
            .init(id: "first", minHeight: 200, defaultFraction: 0.2),
            .init(id: "second", minHeight: 20, defaultFraction: 0.3),
            .init(id: "third", minHeight: 20, defaultFraction: 0.5),
        ]
        let original = ResizableSectionLayout.normalized(specs: values, saved: [])
        let before = ResizableSectionLayout.sizes(available: 302, divider: 1, specs: values, states: original)
        let expectedBefore: [CGFloat] = [200, 37.5, 62.5]
        XCTAssertEqual(before.count, expectedBefore.count)
        for (actual, wanted) in zip(before, expectedBefore) {
            XCTAssertEqual(actual, wanted, accuracy: 0.0001)
        }
        let clamped = ResizableSectionLayout.movingDivider(index: 0, to: 150, available: 302,
                                                           divider: 1, specs: values, states: original)
        XCTAssertEqual(clamped, original, "no effective frame change must not create persistence")
        let moved = ResizableSectionLayout.movingDivider(index: 0, to: 210, available: 302,
                                                         divider: 1, specs: values, states: original)
        let after = ResizableSectionLayout.sizes(available: 302, divider: 1, specs: values, states: moved)
        for (actual, wanted) in zip(after, [CGFloat(210), 27.5, 62.5]) {
            XCTAssertEqual(actual, wanted, accuracy: 0.0001)
        }
        XCTAssertNotEqual(moved, original)
        XCTAssertEqual(after[2], before[2], accuracy: 0.0001)
        let reset = ResizableSectionLayout.resetDivider(index: 0, available: 302, divider: 1,
                                                         specs: values, states: moved)
        let resetFrames = ResizableSectionLayout.sizes(available: 302, divider: 1, specs: values, states: reset)
        for (actual, wanted) in zip(resetFrames, before) { XCTAssertEqual(actual, wanted, accuracy: 0.0001) }
        XCTAssertEqual(ResizableSectionLayout.resetDivider(index: 0, available: 302, divider: 1,
                                                           specs: values, states: reset), reset,
                       "already clamped default reset is a no-op")
    }

    func testDragBelowMinimumCollapsesEligibleSectionAndClampsOthers() {
        var values = specs([0.5, 0.5], minimum: 40)
        let collapsed = ResizableSectionLayout.movingDivider(index: 0, to: 10, available: 201,
                                                             divider: 1, specs: values, states: [])
        XCTAssertTrue(collapsed[0].collapsed)
        values[0] = .init(id: values[0].id, minHeight: 40, collapsedHeight: 12,
                          defaultFraction: 0.5, collapsible: false)
        let clamped = ResizableSectionLayout.movingDivider(index: 0, to: 10, available: 201,
                                                           divider: 1, specs: values, states: [])
        XCTAssertFalse(clamped[0].collapsed)
        XCTAssertEqual(ResizableSectionLayout.sizes(available: 201, divider: 1,
                                                   specs: values, states: clamped)[0], 40, accuracy: 0.0001)
    }
}
