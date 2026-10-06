import Foundation
import XCTest
import GestureContract

final class GestureTapRecognizerTests: XCTestCase {
    private let context = InvocationContext(
        windowID: "tap-window", viewID: "tap-view", paneID: "secondary",
        projectID: "tap-project", sessionID: "tap-session",
        contextRevision: 7, bindingRevision: 3
    )

    private func sample(_ time: Double, x: Double = 0, y: Double = 0) -> GestureSample {
        GestureSample(x: x, y: y, timestamp: time)
    }

    private func capture(_ tap: GestureTap = .single, slop: Double = 5,
                         interval: Double = 0.25, hold: Double = 0.5,
                         duration: Double = 2, origin: GestureSample? = nil,
                         platform: GesturePlatform = .macOS,
                         surface: GestureSurface = .shortcutPad) throws -> GestureTapRecognizer {
        GestureTapRecognizer(
            configuration: try GestureTapRecognitionConfiguration(
                movementSlop: slop, doubleTapInterval: interval,
                holdThreshold: hold, maximumDuration: duration
            ), tap: tap, context: context, platform: platform, surface: surface,
            origin: origin ?? sample(0)
        )
    }

    private func recognized(_ tap: GestureTap, platform: GesturePlatform = .macOS,
                            surface: GestureSurface = .shortcutPad) -> GestureReleaseResult {
        .recognized(GestureInput(platform: platform, surface: surface, pattern: .tap(tap)))
    }

    private func assertConsumed(_ recognizer: inout GestureTapRecognizer,
                                state: GestureRecognitionState,
                                file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertEqual(recognizer.phase, .terminal, file: file, line: line)
        XCTAssertEqual(recognizer.state, state, file: file, line: line)
        XCTAssertFalse(recognizer.holdPreview, file: file, line: line)
        XCTAssertNil(recognizer.release(sample(100, x: .nan), currentContext: nil), file: file, line: line)
        XCTAssertNil(recognizer.secondDown(sample(-1), currentContext: nil), file: file, line: line)
        XCTAssertNil(recognizer.move(sample(.infinity), currentContext: nil), file: file, line: line)
        XCTAssertNil(recognizer.advanceClock(to: .nan, currentContext: nil), file: file, line: line)
        XCTAssertNil(recognizer.cancel(.escape), file: file, line: line)
        XCTAssertEqual(recognizer.state, state, file: file, line: line)
        XCTAssertEqual(recognizer.phase, .terminal, file: file, line: line)
    }

    func testExplicitConfigurationRejectsInvalidNumbersWithoutInventingDefaults() throws {
        for number in [Double.nan, .infinity, -.infinity, 0, -1] {
            let fixtures: [(Double, Double, Double, Double, GestureTapConfigurationError)] = [
                (number, 0.25, 0.5, 2, .invalidMovementSlop),
                (5, number, 0.5, 2, .invalidDoubleTapInterval),
                (5, 0.25, number, 2, .invalidHoldThreshold),
                (5, 0.25, 0.5, number, .invalidMaximumDuration),
            ]
            for (slop, interval, hold, duration, expected) in fixtures {
                XCTAssertThrowsError(try GestureTapRecognitionConfiguration(
                    movementSlop: slop, doubleTapInterval: interval,
                    holdThreshold: hold, maximumDuration: duration
                )) { XCTAssertEqual($0 as? GestureTapConfigurationError, expected) }
            }
        }
        XCTAssertThrowsError(try capture(duration: 10.0001)) {
            XCTAssertEqual($0 as? GestureTapConfigurationError, .invalidMaximumDuration)
        }
        let tiny = try GestureTapRecognitionConfiguration(
            movementSlop: .leastNonzeroMagnitude, doubleTapInterval: .leastNonzeroMagnitude,
            holdThreshold: .leastNonzeroMagnitude, maximumDuration: .leastNonzeroMagnitude
        )
        XCTAssertEqual(tiny.maximumDuration, .leastNonzeroMagnitude)
        let explicit = try GestureTapRecognitionConfiguration(
            movementSlop: .greatestFiniteMagnitude, doubleTapInterval: 20,
            holdThreshold: 20, maximumDuration: 10
        )
        XCTAssertEqual(explicit.maximumDuration, 10)
        XCTAssertEqual(explicit.holdThreshold, 20)
    }

    func testSelectedSingleHoldDoesNotBecomeLongPressOrUseItsThresholdAsCutoff() throws {
        var recognizer = try capture(.single)
        XCTAssertEqual(recognizer.phase, .firstContact)
        XCTAssertNil(recognizer.advanceClock(to: 0.75, currentContext: context))
        XCTAssertFalse(recognizer.holdPreview)
        let release = recognizer.release(sample(1), currentContext: context)
        XCTAssertEqual(release?.result, recognized(.single))
        XCTAssertEqual(release?.context, context)
        assertConsumed(&recognizer, state: .released)
    }

    func testExactRadialSlopRecognizesWithCanonicalCoordinatesAndRetainsMetadata() throws {
        for platform in GesturePlatform.allCases {
            for convention in [GestureCoordinateConvention.yUp, .yDown] {
                var recognizer = try capture(origin: sample(0, x: 10, y: 20),
                                             platform: platform, surface: .transcriptPadding)
                let y = convention == .yUp ? 24.0 : -24.0
                let release = recognizer.release(
                    GestureSample(x: 13, y: y, timestamp: 0.25, convention: convention),
                    currentContext: context
                )
                XCTAssertEqual(release?.result, recognized(.single, platform: platform, surface: .transcriptPadding))
            }
        }
    }

    func testRadialSlopEqualityAndCrossingDifferInEveryQuadrant() throws {
        for xSign in [-1.0, 1.0] {
            for ySign in [-1.0, 1.0] {
                var boundary = try capture()
                XCTAssertNil(boundary.move(sample(0.125, x: 3 * xSign, y: 4 * ySign), currentContext: context))
                XCTAssertEqual(boundary.release(sample(0.25, x: 3 * xSign, y: 4 * ySign),
                                                currentContext: context)?.result, recognized(.single))
                var crossed = try capture()
                // Both axes are inside the slop; only a radial check refuses.
                XCTAssertEqual(crossed.move(sample(0.125, x: 4 * xSign, y: 4 * ySign),
                                            currentContext: context)?.result, .cancelled(.tapSlopExceeded))
                assertConsumed(&crossed, state: .cancelled(.tapSlopExceeded))
            }
        }
    }

    func testMovesRemainRelativeToFirstDownRatherThanLatestSample() throws {
        var recognizer = try capture(origin: sample(0, x: 100, y: 50))
        XCTAssertNil(recognizer.move(sample(0.125, x: 104, y: 50), currentContext: context))
        XCTAssertEqual(recognizer.move(sample(0.25, x: 108, y: 50), currentContext: context)?.result,
                       .cancelled(.tapSlopExceeded))
        assertConsumed(&recognizer, state: .cancelled(.tapSlopExceeded))
    }

    func testReleaseEnforcesSlopWithoutPrecedingMove() throws {
        for tap in [GestureTap.single, .longPress] {
            var recognizer = try capture(tap)
            XCTAssertEqual(recognizer.release(sample(0.75, x: 5.001), currentContext: context)?.result,
                           .cancelled(.tapSlopExceeded))
            assertConsumed(&recognizer, state: .cancelled(.tapSlopExceeded))
        }
    }

    func testDoubleWaitsForSecondDownAndReleaseWithoutHoldOrReleaseGapSubstitution() throws {
        var recognizer = try capture(.double)
        XCTAssertNil(recognizer.release(sample(0.125), currentContext: context))
        XCTAssertEqual(recognizer.phase, .awaitingSecondDown)
        XCTAssertNil(recognizer.release(sample(0.1875), currentContext: context))
        XCTAssertEqual(recognizer.phase, .awaitingSecondDown)
        XCTAssertNil(recognizer.secondDown(sample(0.25), currentContext: context))
        XCTAssertEqual(recognizer.phase, .secondContact)
        // The down gap has ended. The second contact can remain held beyond
        // both the old double interval and the unrelated hold threshold.
        XCTAssertNil(recognizer.advanceClock(to: 1, currentContext: context))
        XCTAssertFalse(recognizer.holdPreview)
        XCTAssertEqual(recognizer.release(sample(1.5), currentContext: context)?.result, recognized(.double))
        assertConsumed(&recognizer, state: .released)
    }

    func testRepeatedFirstReleaseCannotRenewDoubleTapDeadline() throws {
        var recognizer = try capture(.double)
        XCTAssertNil(recognizer.release(sample(0.125), currentContext: context))
        XCTAssertNil(recognizer.release(sample(0.25), currentContext: context))
        XCTAssertEqual(recognizer.secondDown(sample(0.375), currentContext: context)?.result, .cancelled(.timeout))
        assertConsumed(&recognizer, state: .cancelled(.timeout))
    }

    func testDoubleSecondDownStrictBoundaryIsIndependentOfClockCallbackOrder() throws {
        var before = try capture(.double)
        XCTAssertNil(before.release(sample(0.125), currentContext: context))
        XCTAssertNil(before.secondDown(sample(0.375.nextDown), currentContext: context))
        XCTAssertEqual(before.release(sample(0.5), currentContext: context)?.result, recognized(.double))
        for tickFirst in [false, true] {
            var boundary = try capture(.double)
            XCTAssertNil(boundary.release(sample(0.125), currentContext: context))
            if tickFirst {
                XCTAssertEqual(boundary.advanceClock(to: 0.375, currentContext: context)?.result, .cancelled(.timeout))
                XCTAssertNil(boundary.secondDown(sample(0.375), currentContext: context))
            } else {
                XCTAssertEqual(boundary.secondDown(sample(0.375), currentContext: context)?.result, .cancelled(.timeout))
                XCTAssertNil(boundary.advanceClock(to: 0.375, currentContext: context))
            }
            assertConsumed(&boundary, state: .cancelled(.timeout))
        }
    }

    func testLoneFirstTapExpiresWithoutNeedingAnUpAndEmitsOnlyOnce() throws {
        var recognizer = try capture(.double)
        XCTAssertNil(recognizer.release(sample(0.125), currentContext: context))
        XCTAssertNil(recognizer.advanceClock(to: 0.375.nextDown, currentContext: context))
        XCTAssertEqual(recognizer.phase, .awaitingSecondDown)
        XCTAssertEqual(recognizer.advanceClock(to: 0.375, currentContext: context)?.result, .cancelled(.timeout))
        assertConsumed(&recognizer, state: .cancelled(.timeout))
    }

    func testDoubleContactsUseOriginalDownForDownMoveAndReleaseSlop() throws {
        var boundary = try capture(.double)
        XCTAssertNil(boundary.release(sample(0.125, x: 3), currentContext: context))
        XCTAssertNil(boundary.secondDown(sample(0.25, x: 5), currentContext: context))
        XCTAssertEqual(boundary.release(sample(0.5, x: 5), currentContext: context)?.result, recognized(.double))
        for event in 0...2 {
            var crossed = try capture(.double)
            XCTAssertNil(crossed.release(sample(0.125, x: 3), currentContext: context))
            if event == 0 {
                XCTAssertEqual(crossed.secondDown(sample(0.25, x: 6), currentContext: context)?.result,
                               .cancelled(.tapSlopExceeded))
            } else {
                XCTAssertNil(crossed.secondDown(sample(0.25, x: 5), currentContext: context))
                let result = event == 1
                    ? crossed.move(sample(0.5, x: 6), currentContext: context)
                    : crossed.release(sample(0.5, x: 6), currentContext: context)
                XCTAssertEqual(result?.result, .cancelled(.tapSlopExceeded))
            }
            assertConsumed(&crossed, state: .cancelled(.tapSlopExceeded))
        }
    }

    func testLongPressPreviewIsInclusiveButNeverEmitsUntilRelease() throws {
        var recognizer = try capture(.longPress)
        XCTAssertNil(recognizer.advanceClock(to: 0.5.nextDown, currentContext: context))
        XCTAssertFalse(recognizer.holdPreview)
        XCTAssertNil(recognizer.advanceClock(to: 0.5, currentContext: context))
        XCTAssertTrue(recognizer.holdPreview)
        XCTAssertEqual(recognizer.state, .capturing)
        XCTAssertEqual(recognizer.phase, .firstContact)
        XCTAssertNil(recognizer.move(sample(0.75, x: 3, y: 4), currentContext: context))
        XCTAssertTrue(recognizer.holdPreview)
        XCTAssertEqual(recognizer.release(sample(1), currentContext: context)?.result, recognized(.longPress))
        assertConsumed(&recognizer, state: .released)
    }

    func testLongPressDirectReleaseThresholdDiffersFromEarlyEmptyRelease() throws {
        var early = try capture(.longPress)
        XCTAssertEqual(early.release(sample(0.5.nextDown), currentContext: context)?.result, .empty)
        assertConsumed(&early, state: .released)
        var boundary = try capture(.longPress)
        XCTAssertEqual(boundary.release(sample(0.5), currentContext: context)?.result, recognized(.longPress))
        assertConsumed(&boundary, state: .released)
    }

    func testHoldPreviewDisappearsOnMovementOrContextLoss() throws {
        var moved = try capture(.longPress)
        XCTAssertNil(moved.advanceClock(to: 0.5, currentContext: context))
        XCTAssertTrue(moved.holdPreview)
        XCTAssertEqual(moved.move(sample(0.75, x: 5.001), currentContext: context)?.result,
                       .cancelled(.tapSlopExceeded))
        assertConsumed(&moved, state: .cancelled(.tapSlopExceeded))
        var lost = try capture(.longPress)
        XCTAssertNil(lost.advanceClock(to: 0.5, currentContext: context))
        XCTAssertTrue(lost.holdPreview)
        XCTAssertEqual(lost.advanceClock(to: 0.75, currentContext: nil)?.result, .cancelled(.originUnavailable))
        assertConsumed(&lost, state: .cancelled(.originUnavailable))
    }

    func testHoldAtOrAboveCeilingCannotPreviewOrRecognizeAndDoesNotRestrictSingle() throws {
        for hold in [1.0, 2.0] {
            var long = try capture(.longPress, hold: hold, duration: 1)
            XCTAssertNil(long.advanceClock(to: 0.75, currentContext: context))
            XCTAssertFalse(long.holdPreview)
            XCTAssertEqual(long.release(sample(1), currentContext: context)?.result, .cancelled(.timeout))
            assertConsumed(&long, state: .cancelled(.timeout))
            var single = try capture(.single, hold: hold, duration: 1)
            XCTAssertEqual(single.release(sample(0.75), currentContext: context)?.result, recognized(.single))
        }
    }

    func testWholeSequenceCeilingAppliesToEveryModeWithoutSecondDownRestart() throws {
        for tap in GestureTap.allCases {
            for releaseTime in [1.999, 2.0] {
                var recognizer = try capture(tap)
                if tap == .double {
                    XCTAssertNil(recognizer.release(sample(1.75), currentContext: context))
                    XCTAssertNil(recognizer.secondDown(sample(1.875), currentContext: context))
                }
                let expected: GestureReleaseResult = releaseTime < 2 ? recognized(tap) : .cancelled(.timeout)
                XCTAssertEqual(recognizer.release(sample(releaseTime), currentContext: context)?.result, expected)
                assertConsumed(&recognizer, state: releaseTime < 2 ? .released : .cancelled(.timeout))
            }
        }
        var maximum = try capture(.single, duration: 10)
        XCTAssertEqual(maximum.advanceClock(to: 10, currentContext: context)?.result, .cancelled(.timeout))
        assertConsumed(&maximum, state: .cancelled(.timeout))
    }

    func testAdditionalDownCannotResetEitherHeldContact() throws {
        for tap in GestureTap.allCases {
            var first = try capture(tap)
            XCTAssertEqual(first.secondDown(sample(0.125), currentContext: context)?.result, .cancelled(.additionalTouch))
            assertConsumed(&first, state: .cancelled(.additionalTouch))
        }
        var second = try capture(.double)
        XCTAssertNil(second.release(sample(0.125), currentContext: context))
        XCTAssertNil(second.secondDown(sample(0.25), currentContext: context))
        XCTAssertEqual(second.secondDown(sample(0.3125), currentContext: context)?.result, .cancelled(.additionalTouch))
        assertConsumed(&second, state: .cancelled(.additionalTouch))
    }

    func testEveryExplicitCancellationPersistsAndDoesNotNeedReleaseDelivery() throws {
        for reason in GestureCancellationReason.allCases {
            var recognizer = try capture(.longPress)
            XCTAssertNil(recognizer.advanceClock(to: 0.5, currentContext: context))
            XCTAssertTrue(recognizer.holdPreview)
            XCTAssertEqual(recognizer.cancel(reason)?.result, .cancelled(reason))
            assertConsumed(&recognizer, state: .cancelled(reason))
        }
    }

    private func changedContexts() -> [(InvocationContext?, GestureCancellationReason)] {
        func changed(window: String = "tap-window", view: String = "tap-view",
                     pane: String = "secondary", project: String = "tap-project",
                     session: String = "tap-session", revision: UInt64 = 7,
                     binding: UInt64 = 3) -> InvocationContext {
            InvocationContext(windowID: window, viewID: view, paneID: pane, projectID: project,
                              sessionID: session, contextRevision: revision, bindingRevision: binding)
        }
        return [
            (nil, .originUnavailable), (changed(window: "other-window"), .windowChanged),
            (changed(view: "other-view"), .viewChanged), (changed(pane: "primary"), .paneChanged),
            (changed(project: "other-project"), .projectChanged), (changed(session: "other-session"), .sessionChanged),
            (changed(revision: 8), .contextChanged), (changed(binding: 4), .bindingsChanged),
        ]
    }

    func testEveryContextFieldAndMissingOriginAreRevalidatedOnEveryActiveEventPath() throws {
        // The last path is a repeated first up, not merely a normal release.
        for path in 0...4 {
            for (changed, reason) in changedContexts() {
                var recognizer = try capture(path == 1 || path == 4 ? .double : .longPress)
                if path == 1 || path == 4 {
                    XCTAssertNil(recognizer.release(sample(0.125), currentContext: context))
                }
                let decision: GestureRelease?
                switch path {
                case 0: decision = recognizer.move(sample(0.25), currentContext: changed)
                case 1: decision = recognizer.secondDown(sample(0.25), currentContext: changed)
                case 2: decision = recognizer.release(sample(0.25), currentContext: changed)
                case 3: decision = recognizer.advanceClock(to: 0.25, currentContext: changed)
                default: decision = recognizer.release(sample(0.25), currentContext: changed)
                }
                XCTAssertEqual(decision?.result, .cancelled(reason), "event path \(path)")
                XCTAssertEqual(decision?.context, context)
                assertConsumed(&recognizer, state: .cancelled(reason))
            }
        }
    }

    func testNonfiniteCoordinatesRejectAtOriginAndEveryCoordinateEvent() throws {
        for number in [Double.nan, .infinity, -.infinity] {
            for malformed in [sample(0.25, x: number), sample(0.25, y: number)] {
                var initial = try capture(origin: malformed)
                XCTAssertEqual(initial.state, .rejected(.invalidCoordinates))
                XCTAssertEqual(initial.cancel(.escape)?.result, .rejected(.invalidCoordinates))
                assertConsumed(&initial, state: .rejected(.invalidCoordinates))
                for path in 0...2 {
                    var later = try capture(path == 1 ? .double : .single)
                    if path == 1 { XCTAssertNil(later.release(sample(0.125), currentContext: context)) }
                    let decision: GestureRelease?
                    switch path {
                    case 0: decision = later.move(malformed, currentContext: context)
                    case 1: decision = later.secondDown(malformed, currentContext: context)
                    default: decision = later.release(malformed, currentContext: context)
                    }
                    XCTAssertEqual(decision?.result, .rejected(.invalidCoordinates))
                    assertConsumed(&later, state: .rejected(.invalidCoordinates))
                }
            }
        }
    }

    func testFiniteCoordinateDeltaOverflowRejectsAndStableRadialMathHandlesHugeAndTinySlop() throws {
        var overflow = try capture(slop: .greatestFiniteMagnitude,
                                   origin: sample(0, x: -.greatestFiniteMagnitude))
        XCTAssertEqual(overflow.release(sample(0.25, x: .greatestFiniteMagnitude), currentContext: context)?.result,
                       .rejected(.invalidCoordinates))
        assertConsumed(&overflow, state: .rejected(.invalidCoordinates))
        var huge = try capture(slop: .greatestFiniteMagnitude)
        XCTAssertEqual(huge.release(sample(0.25, x: 1e308, y: 1e308), currentContext: context)?.result,
                       recognized(.single), "Squaring finite deltas must not overflow an inside radius")
        var hugeCrossing = try capture(slop: .greatestFiniteMagnitude)
        XCTAssertEqual(hugeCrossing.move(sample(0.25, x: .greatestFiniteMagnitude, y: .greatestFiniteMagnitude),
                                          currentContext: context)?.result, .cancelled(.tapSlopExceeded))
        let tiny = Double.leastNonzeroMagnitude
        var exactTiny = try capture(slop: tiny)
        XCTAssertEqual(exactTiny.release(sample(0.25, x: tiny), currentContext: context)?.result, recognized(.single))
        var crossingTiny = try capture(slop: tiny)
        XCTAssertEqual(crossingTiny.release(sample(0.25, x: tiny * 2), currentContext: context)?.result,
                       .cancelled(.tapSlopExceeded), "Squaring must not underflow the movement away")
    }

    func testInvalidTimestampsRejectAtOriginAndOnEveryTimestampEvent() throws {
        for number in [Double.nan, .infinity, -.infinity, -1] {
            var initial = try capture(origin: sample(number))
            XCTAssertEqual(initial.state, .rejected(.invalidTimestamp))
            XCTAssertEqual(initial.release(sample(0.25), currentContext: context)?.result, .rejected(.invalidTimestamp))
            assertConsumed(&initial, state: .rejected(.invalidTimestamp))
            for path in 0...3 {
                var later = try capture(path == 1 ? .double : .single)
                if path == 1 { XCTAssertNil(later.release(sample(0.125), currentContext: context)) }
                let decision: GestureRelease?
                switch path {
                case 0: decision = later.move(sample(number), currentContext: context)
                case 1: decision = later.secondDown(sample(number), currentContext: context)
                case 2: decision = later.release(sample(number), currentContext: context)
                default: decision = later.advanceClock(to: number, currentContext: context)
                }
                XCTAssertEqual(decision?.result, .rejected(.invalidTimestamp))
                assertConsumed(&later, state: .rejected(.invalidTimestamp))
            }
        }
    }

    func testBackwardsTimeRejectsEveryEventButEqualTimestampsAreValid() throws {
        for path in 0...3 {
            var recognizer = try capture(path == 1 ? .double : .single, origin: sample(1))
            if path == 1 { XCTAssertNil(recognizer.release(sample(1.125), currentContext: context)) }
            let decision: GestureRelease?
            switch path {
            case 0: decision = recognizer.move(sample(0.5), currentContext: context)
            case 1: decision = recognizer.secondDown(sample(1), currentContext: context)
            case 2: decision = recognizer.release(sample(0.5), currentContext: context)
            default: decision = recognizer.advanceClock(to: 0.5, currentContext: context)
            }
            XCTAssertEqual(decision?.result, .rejected(.outOfOrderTimestamp))
            assertConsumed(&recognizer, state: .rejected(.outOfOrderTimestamp))
        }
        var equal = try capture(.double)
        XCTAssertNil(equal.release(sample(0), currentContext: context))
        XCTAssertNil(equal.release(sample(0), currentContext: context))
        XCTAssertNil(equal.secondDown(sample(0), currentContext: context))
        XCTAssertEqual(equal.release(sample(0), currentContext: context)?.result, recognized(.double))
    }

    func testVeryLargeFiniteTimestampsDoNotBecomeInvalidAndStillEnforceElapsedCeiling() throws {
        let greatest = Double.greatestFiniteMagnitude
        var equal = try capture(.single, origin: sample(greatest))
        XCTAssertNil(equal.advanceClock(to: greatest, currentContext: context))
        XCTAssertEqual(equal.release(sample(greatest), currentContext: context)?.result, recognized(.single))
        var elapsed = try capture(.single, duration: 10, origin: sample(greatest.nextDown))
        XCTAssertEqual(elapsed.release(sample(greatest), currentContext: context)?.result, .cancelled(.timeout))
        var backwards = try capture(.single, origin: sample(greatest))
        XCTAssertEqual(backwards.advanceClock(to: greatest.nextDown, currentContext: context)?.result,
                       .rejected(.outOfOrderTimestamp))
    }

    func testHighRateAndCoalescedDeliveryKeepPhaseAndAgreeOnOneRelease() throws {
        var dense = try capture(.longPress, duration: 10)
        var coalesced = try capture(.longPress, duration: 10)
        for index in 1...50_000 {
            let time = Double(index) / 20_000
            XCTAssertNil(dense.move(sample(time, x: index.isMultiple(of: 2) ? 1 : -1), currentContext: context))
        }
        XCTAssertEqual(dense.state, .capturing)
        XCTAssertEqual(dense.phase, .firstContact)
        XCTAssertTrue(dense.holdPreview)
        XCTAssertNil(coalesced.move(sample(2.5, x: 1), currentContext: context))
        XCTAssertEqual(dense.release(sample(3), currentContext: context)?.result, recognized(.longPress))
        XCTAssertEqual(coalesced.release(sample(3), currentContext: context)?.result, recognized(.longPress))
        assertConsumed(&dense, state: .released)
        assertConsumed(&coalesced, state: .released)
    }
}
