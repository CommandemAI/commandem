import Foundation
import GestureContract
import XCTest

final class GestureDragSequenceRecognizerTests: XCTestCase {
    private let context = InvocationContext(
        windowID: "window", viewID: "view", paneID: "secondary", projectID: "project",
        sessionID: "session", contextRevision: 7, bindingRevision: 3
    )

    private enum Event: CaseIterable {
        case move, release, clock

        func deliver(to capture: inout GestureDragSequenceRecognizer, sample: GestureSample,
                     context: InvocationContext?) -> GestureRelease? {
            switch self {
            case .move: return capture.move(sample, currentContext: context)
            case .release: return capture.release(sample, currentContext: context)
            case .clock: return capture.advanceClock(to: sample.timestamp, currentContext: context)
            }
        }
    }

    private func capture(origin: GestureSample = GestureSample(x: 0, y: 0, timestamp: 0),
                         configuration: GestureRecognitionConfiguration = .desktopHypothesis)
        -> GestureDragSequenceRecognizer {
        GestureDragSequenceRecognizer(configuration: configuration, context: context,
                                      platform: .macOS, surface: .paneChrome, origin: origin)
    }

    private func stroke(_ directions: [GestureDirection]) throws -> GestureReleaseResult {
        .recognized(GestureInput(platform: .macOS, surface: .paneChrome,
                                 pattern: .stroke(try GestureStroke(directions: directions))))
    }

    private func assertFeedbackCleared(_ capture: GestureDragSequenceRecognizer,
                                       file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertTrue(capture.directions.isEmpty, file: file, line: line)
        XCTAssertEqual(capture.visualPointCount, 0, file: file, line: line)
        XCTAssertTrue(capture.visualPoints.isEmpty, file: file, line: line)
    }

    func testInterveningContextLossCannotBeForgottenWhenOriginReturns() throws {
        let sample = GestureSample(x: 18, y: 0, timestamp: 1)
        let restoredUp = GestureSample(x: 18, y: 0, timestamp: 2)
        // This production-core control proves the geometry itself is valid;
        // append has no context parameter to retain an intervening loss.
        var raw = DirectionalGestureRecognizer(configuration: .desktopHypothesis, context: context,
                                              platform: .macOS, surface: .paneChrome,
                                              origin: GestureSample(x: 0, y: 0, timestamp: 0))
        raw.append(sample)
        XCTAssertEqual(raw.release(restoredUp, currentContext: context)?.result, try stroke([.right]))

        let changed = InvocationContext(windowID: "window", viewID: "view", paneID: "secondary",
                                        projectID: "project", sessionID: "session",
                                        contextRevision: 7, bindingRevision: 4)
        var guarded = capture()
        let result = guarded.move(sample, currentContext: changed)
        XCTAssertEqual(result?.result, .cancelled(.bindingsChanged))
        XCTAssertEqual(result?.context, context)
        XCTAssertEqual(guarded.state, .cancelled(.bindingsChanged))
        assertFeedbackCleared(guarded)
        XCTAssertNil(guarded.release(restoredUp, currentContext: context))
        XCTAssertNil(guarded.move(restoredUp, currentContext: context))
        XCTAssertNil(guarded.advanceClock(to: 3, currentContext: context))
        XCTAssertNil(guarded.cancel(.escape))
        XCTAssertEqual(guarded.state, .cancelled(.bindingsChanged))
    }

    func testEveryContextFieldIsRequiredOnEveryActiveEvent() {
        let variants: [(InvocationContext?, GestureCancellationReason)] = [
            (nil, .originUnavailable),
            (InvocationContext(windowID: "other", viewID: "view", paneID: "secondary", projectID: "project",
                               sessionID: "session", contextRevision: 7, bindingRevision: 3), .windowChanged),
            (InvocationContext(windowID: "window", viewID: "other", paneID: "secondary", projectID: "project",
                               sessionID: "session", contextRevision: 7, bindingRevision: 3), .viewChanged),
            (InvocationContext(windowID: "window", viewID: "view", paneID: "other", projectID: "project",
                               sessionID: "session", contextRevision: 7, bindingRevision: 3), .paneChanged),
            (InvocationContext(windowID: "window", viewID: "view", paneID: "secondary", projectID: "other",
                               sessionID: "session", contextRevision: 7, bindingRevision: 3), .projectChanged),
            (InvocationContext(windowID: "window", viewID: "view", paneID: "secondary", projectID: "project",
                               sessionID: "other", contextRevision: 7, bindingRevision: 3), .sessionChanged),
            (InvocationContext(windowID: "window", viewID: "view", paneID: "secondary", projectID: "project",
                               sessionID: "session", contextRevision: 8, bindingRevision: 3), .contextChanged),
            (InvocationContext(windowID: "window", viewID: "view", paneID: "secondary", projectID: "project",
                               sessionID: "session", contextRevision: 7, bindingRevision: 4), .bindingsChanged),
        ]
        for event in Event.allCases {
            for (changed, reason) in variants {
                var guarded = capture()
                XCTAssertNil(guarded.move(GestureSample(x: 18, y: 0, timestamp: 0.1), currentContext: context))
                let result = event.deliver(to: &guarded, sample: GestureSample(x: 18, y: 0, timestamp: 1),
                                           context: changed)
                XCTAssertEqual(result?.result, .cancelled(reason), "\(event): \(reason)")
                XCTAssertEqual(result?.context, context)
                XCTAssertEqual(guarded.state, .cancelled(reason))
                assertFeedbackCleared(guarded)
                XCTAssertNil(guarded.release(GestureSample(x: 18, y: 0, timestamp: 2), currentContext: context))
            }
        }
    }

    func testContextLossPrecedesInvalidDeliveredInputAndTimeout() {
        let changed = InvocationContext(windowID: "window", viewID: "view", paneID: "other",
                                        projectID: "project", sessionID: "session",
                                        contextRevision: 7, bindingRevision: 3)
        for event in Event.allCases {
            var guarded = capture()
            let result = event.deliver(to: &guarded, sample: GestureSample(x: .nan, y: .infinity, timestamp: 10),
                                       context: changed)
            XCTAssertEqual(result?.result, .cancelled(.paneChanged))
            XCTAssertEqual(guarded.state, .cancelled(.paneChanged))
        }
    }

    func testLostReleaseExpiresFromClockAtExactDuration() throws {
        let configuration = try GestureRecognitionConfiguration(segmentThreshold: 18, maximumDuration: 2)
        var guarded = capture(origin: GestureSample(x: 0, y: 0, timestamp: 5), configuration: configuration)
        XCTAssertNil(guarded.move(GestureSample(x: 18, y: 0, timestamp: 6), currentContext: context))
        XCTAssertNil(guarded.advanceClock(to: 6.999, currentContext: context))
        XCTAssertEqual(guarded.state, .capturing)
        let expired = guarded.advanceClock(to: 7, currentContext: context)
        XCTAssertEqual(expired?.result, .cancelled(.timeout))
        XCTAssertEqual(expired?.context, context)
        XCTAssertEqual(guarded.state, .cancelled(.timeout))
        assertFeedbackCleared(guarded)
        XCTAssertNil(guarded.advanceClock(to: 8, currentContext: context))
        XCTAssertNil(guarded.release(GestureSample(x: 18, y: 0, timestamp: 8), currentContext: context))

        var before = capture(origin: GestureSample(x: 0, y: 0, timestamp: 5), configuration: configuration)
        XCTAssertEqual(before.release(GestureSample(x: 18, y: 0, timestamp: 6.999),
                                      currentContext: context)?.result, try stroke([.right]))
    }

    func testClocksLeaveGeometryAnchorAndVisualRingExactlyUnchanged() throws {
        var guarded = capture()
        XCTAssertNil(guarded.move(GestureSample(x: 18, y: 0, timestamp: 0.1), currentContext: context))
        let directions = guarded.directions
        let points = guarded.visualPoints
        let count = guarded.visualPointCount
        for index in 1...1_000 {
            XCTAssertNil(guarded.advanceClock(to: 0.1 + Double(index) / 2_000, currentContext: context))
            XCTAssertEqual(guarded.directions, directions)
            XCTAssertEqual(guarded.visualPoints, points)
            XCTAssertEqual(guarded.visualPointCount, count)
        }
        // The next movement is still measured from the accepted x=18 anchor.
        XCTAssertEqual(guarded.release(GestureSample(x: 0, y: 0, timestamp: 1),
                                       currentContext: context)?.result, try stroke([.right, .left]))
        assertFeedbackCleared(guarded)
    }

    func testDeliveredClockEstablishesFloorForMovesAndReleases() throws {
        for event in [Event.move, .release, .clock] {
            var guarded = capture()
            XCTAssertNil(guarded.move(GestureSample(x: 18, y: 0, timestamp: 1), currentContext: context))
            XCTAssertNil(guarded.advanceClock(to: 2, currentContext: context))
            // This timestamp is newer than the inner recognizer's last point
            // but older than the delivered clock, so delegating alone fails.
            let result = event.deliver(to: &guarded, sample: GestureSample(x: 36, y: 0, timestamp: 1.999),
                                       context: context)
            XCTAssertEqual(result?.result, .rejected(.outOfOrderTimestamp))
            XCTAssertEqual(guarded.state, .rejected(.outOfOrderTimestamp))
            assertFeedbackCleared(guarded)
            XCTAssertNil(guarded.release(GestureSample(x: 36, y: 0, timestamp: 3), currentContext: context))
        }
        var equal = capture()
        XCTAssertNil(equal.advanceClock(to: 1, currentContext: context))
        XCTAssertNil(equal.move(GestureSample(x: 18, y: 0, timestamp: 1), currentContext: context))
        XCTAssertEqual(equal.release(GestureSample(x: 18, y: 0, timestamp: 1), currentContext: context)?.result,
                       try stroke([.right]))
    }

    func testOnlyReleaseRecognizesAndAStationaryDrawIsEmpty() throws {
        var guarded = capture()
        XCTAssertNil(guarded.move(GestureSample(x: 18, y: 0, timestamp: 1), currentContext: context))
        XCTAssertEqual(guarded.directions, [.right])
        XCTAssertNil(guarded.advanceClock(to: 2, currentContext: context))
        XCTAssertEqual(guarded.state, .capturing)
        XCTAssertEqual(guarded.release(GestureSample(x: 18, y: 0, timestamp: 3), currentContext: context)?.result,
                       try stroke([.right]))
        XCTAssertEqual(guarded.state, .released)
        assertFeedbackCleared(guarded)
        for event in Event.allCases {
            XCTAssertNil(event.deliver(to: &guarded, sample: GestureSample(x: 0, y: 0, timestamp: 4), context: nil))
        }
        XCTAssertNil(guarded.cancel(.escape))
        var empty = capture()
        XCTAssertEqual(empty.release(GestureSample(x: 0, y: 0, timestamp: 1), currentContext: context)?.result, .empty)
        XCTAssertEqual(empty.state, .released)
        XCTAssertNil(empty.release(GestureSample(x: 18, y: 0, timestamp: 2), currentContext: context))
    }

    func testExternalCancellationRetainsFirstCauseAndEmitsOnce() {
        let reasons: [GestureCancellationReason] = [
            .escape, .windowDeactivated, .appBackgrounded, .viewRemoved, .platformCancelled,
            .lostRelease, .additionalTouch, .outsideSurface, .accessibilityArbitration,
        ]
        for reason in reasons {
            var guarded = capture()
            XCTAssertNil(guarded.move(GestureSample(x: 18, y: 0, timestamp: 1), currentContext: context))
            XCTAssertEqual(guarded.cancel(reason)?.result, .cancelled(reason))
            XCTAssertEqual(guarded.state, .cancelled(reason))
            assertFeedbackCleared(guarded)
            for event in Event.allCases {
                XCTAssertNil(event.deliver(to: &guarded, sample: GestureSample(x: .nan, y: 0, timestamp: -1), context: nil))
                XCTAssertEqual(guarded.state, .cancelled(reason))
            }
            XCTAssertNil(guarded.cancel(.timeout))
        }
    }

    func testInvalidOriginRejectionSurvivesLaterContextAndCancellation() {
        let fixtures: [(GestureSample, GestureRejectionReason)] = [
            (GestureSample(x: .nan, y: 0, timestamp: 0), .invalidCoordinates),
            (GestureSample(x: 0, y: .infinity, timestamp: .nan), .invalidCoordinates),
            (GestureSample(x: 0, y: 0, timestamp: .nan), .invalidTimestamp),
            (GestureSample(x: 0, y: 0, timestamp: .infinity), .invalidTimestamp),
            (GestureSample(x: 0, y: 0, timestamp: -1), .invalidTimestamp),
        ]
        for (origin, reason) in fixtures {
            for event in Event.allCases {
                var guarded = capture(origin: origin)
                XCTAssertEqual(guarded.state, .rejected(reason))
                assertFeedbackCleared(guarded)
                let result = event.deliver(to: &guarded, sample: GestureSample(x: 18, y: 0, timestamp: 1), context: nil)
                XCTAssertEqual(result?.result, .rejected(reason))
                XCTAssertEqual(result?.context, context)
                XCTAssertNil(guarded.cancel(.escape))
                XCTAssertEqual(guarded.state, .rejected(reason))
            }
            var cancelledFirst = capture(origin: origin)
            XCTAssertEqual(cancelledFirst.cancel(.escape)?.result, .rejected(reason))
            XCTAssertNil(cancelledFirst.release(GestureSample(x: 18, y: 0, timestamp: 2), currentContext: context))
            XCTAssertEqual(cancelledFirst.state, .rejected(reason))
        }
    }

    func testInvalidDeliveredNumbersArePermanentRejections() {
        for event in Event.allCases {
            for timestamp in [Double.nan, .infinity, -.infinity, -1] {
                var guarded = capture()
                XCTAssertEqual(event.deliver(to: &guarded, sample: GestureSample(x: 18, y: 0, timestamp: timestamp),
                                             context: context)?.result, .rejected(.invalidTimestamp))
                XCTAssertEqual(guarded.state, .rejected(.invalidTimestamp))
                assertFeedbackCleared(guarded)
                XCTAssertNil(guarded.advanceClock(to: 2, currentContext: context))
            }
        }
        for event in [Event.move, .release] {
            for coordinate in [Double.nan, .infinity, -.infinity] {
                for point in [(coordinate, 0.0), (0.0, coordinate)] {
                    var guarded = capture()
                    XCTAssertEqual(event.deliver(to: &guarded,
                                                 sample: GestureSample(x: point.0, y: point.1, timestamp: 1),
                                                 context: context)?.result, .rejected(.invalidCoordinates))
                    XCTAssertEqual(guarded.state, .rejected(.invalidCoordinates))
                    assertFeedbackCleared(guarded)
                    XCTAssertNil(guarded.release(GestureSample(x: 18, y: 0, timestamp: 2), currentContext: context))
                }
            }
        }
    }

    func testBackwardsTimeAfterMoveRejectsEveryActiveEvent() {
        for event in Event.allCases {
            var guarded = capture()
            XCTAssertNil(guarded.move(GestureSample(x: 18, y: 0, timestamp: 1), currentContext: context))
            XCTAssertEqual(event.deliver(to: &guarded, sample: GestureSample(x: 0, y: 0, timestamp: 0.99),
                                         context: context)?.result, .rejected(.outOfOrderTimestamp))
            XCTAssertEqual(guarded.state, .rejected(.outOfOrderTimestamp))
            assertFeedbackCleared(guarded)
            XCTAssertNil(guarded.move(GestureSample(x: 36, y: 0, timestamp: 2), currentContext: context))
        }
    }

    func testWrapperDelegatesThresholdCornersAndAcceptedAnchorGeometry() throws {
        let fixtures: [([(Double, Double)], [GestureDirection])] = [
            ([(17.999, 17.999), (-17.999, 17.999), (0, 0)], []),
            ([(18, 0)], [.right]), ([(18, 18)], [.right]),
            ([(-18, -18)], [.left]), ([(18, 19)], [.up]), ([(18, -19)], [.down]),
            ([(18, 0), (36, 0), (18, 0)], [.right, .left]),
            ([(18, 0), (18, 18), (0, 18), (0, 0)], [.right, .up, .left, .down]),
        ]
        for (points, expectedDirections) in fixtures {
            var guarded = capture()
            var raw = DirectionalGestureRecognizer(configuration: .desktopHypothesis, context: context,
                                                  platform: .macOS, surface: .paneChrome,
                                                  origin: GestureSample(x: 0, y: 0, timestamp: 0))
            for (index, point) in points.enumerated() {
                let sample = GestureSample(x: point.0, y: point.1, timestamp: Double(index + 1) / 10)
                XCTAssertNil(guarded.move(sample, currentContext: context))
                XCTAssertEqual(raw.append(sample), guarded.state)
                XCTAssertEqual(guarded.directions, raw.directions)
                XCTAssertEqual(guarded.visualPoints, raw.visualPoints)
            }
            XCTAssertEqual(guarded.directions, expectedDirections)
            let last = try XCTUnwrap(points.last)
            let up = GestureSample(x: last.0, y: last.1, timestamp: 1)
            let guardedResult = guarded.release(up, currentContext: context)
            XCTAssertEqual(guardedResult, raw.release(up, currentContext: context))
            if expectedDirections.isEmpty {
                XCTAssertEqual(guardedResult?.result, .empty)
            } else {
                XCTAssertEqual(guardedResult?.result, try stroke(expectedDirections))
            }
        }
    }

    func testDenseDeliveryAndVisualEvictionPreserveCoreSemantics() throws {
        var guarded = capture()
        var raw = DirectionalGestureRecognizer(configuration: .desktopHypothesis, context: context,
                                              platform: .macOS, surface: .paneChrome,
                                              origin: GestureSample(x: 0, y: 0, timestamp: 0))
        for index in 1...5_000 {
            let sample = GestureSample(x: Double(index) / 10, y: 0, timestamp: Double(index) / 1_000)
            XCTAssertNil(guarded.move(sample, currentContext: context))
            raw.append(sample)
            XCTAssertLessThanOrEqual(guarded.visualPointCount, GestureDragSequenceRecognizer.maximumVisualPoints)
            if index.isMultiple(of: 1_000) {
                XCTAssertEqual(guarded.visualPoints, raw.visualPoints)
                let beforeClock = guarded.visualPoints
                XCTAssertNil(guarded.advanceClock(to: sample.timestamp, currentContext: context))
                XCTAssertEqual(guarded.visualPoints, beforeClock)
            }
        }
        XCTAssertEqual(guarded.visualPointCount, 256)
        XCTAssertEqual(guarded.visualPoints, raw.visualPoints)
        XCTAssertEqual(guarded.directions, [.right])
        let up = GestureSample(x: 500, y: 0, timestamp: 6)
        XCTAssertEqual(guarded.release(up, currentContext: context), raw.release(up, currentContext: context))
        assertFeedbackCleared(guarded)
    }

    func testFifthSegmentRejectsWholeCaptureImmediately() throws {
        var guarded = capture()
        for (index, point) in [(18.0, 0.0), (18, 18), (0, 18), (0, 0)].enumerated() {
            XCTAssertNil(guarded.move(GestureSample(x: point.0, y: point.1, timestamp: Double(index + 1)),
                                     currentContext: context))
        }
        XCTAssertEqual(guarded.directions, [.right, .up, .left, .down])
        var validFour = guarded
        XCTAssertEqual(validFour.release(GestureSample(x: 0, y: 0, timestamp: 4.5),
                                         currentContext: context)?.result, try stroke([.right, .up, .left, .down]))
        let overflow = guarded.move(GestureSample(x: 18, y: 0, timestamp: 5), currentContext: context)
        XCTAssertEqual(overflow?.result, .rejected(.segmentLimit))
        XCTAssertEqual(guarded.state, .rejected(.segmentLimit))
        assertFeedbackCleared(guarded)
        XCTAssertNil(guarded.release(GestureSample(x: 18, y: 0, timestamp: 6), currentContext: context))
    }

    func testReleaseSampleParticipatesInGeometryAndSegmentRefusal() throws {
        var guarded = capture()
        XCTAssertNil(guarded.move(GestureSample(x: 18, y: 0, timestamp: 1), currentContext: context))
        XCTAssertEqual(guarded.release(GestureSample(x: 18, y: 18, timestamp: 2), currentContext: context)?.result,
                       try stroke([.right, .up]))
        var overflow = capture()
        for (index, point) in [(18.0, 0.0), (18, 18), (0, 18), (0, 0)].enumerated() {
            XCTAssertNil(overflow.move(GestureSample(x: point.0, y: point.1, timestamp: Double(index + 1)),
                                      currentContext: context))
        }
        XCTAssertEqual(overflow.release(GestureSample(x: 18, y: 0, timestamp: 5),
                                        currentContext: context)?.result, .rejected(.segmentLimit))
        XCTAssertEqual(overflow.state, .rejected(.segmentLimit))
        assertFeedbackCleared(overflow)
    }

    func testNormalizationAndTypedMetadataRemainExact() throws {
        for platform in GesturePlatform.allCases {
            for surface in GestureSurface.allCases {
                var guarded = GestureDragSequenceRecognizer(
                    configuration: .desktopHypothesis, context: context, platform: platform, surface: surface,
                    origin: GestureSample(x: 0, y: 0, timestamp: 0, convention: .yDown)
                )
                let result = guarded.release(GestureSample(x: 0, y: -18, timestamp: 1, convention: .yDown),
                                             currentContext: context)
                XCTAssertEqual(result?.result, .recognized(GestureInput(
                    platform: platform, surface: surface, pattern: .stroke(try GestureStroke(directions: [.up]))
                )))
                XCTAssertEqual(result?.context, context)
                XCTAssertEqual(guarded.platform, platform)
                XCTAssertEqual(guarded.surface, surface)
                XCTAssertEqual(guarded.configuration, .desktopHypothesis)
            }
        }
    }

    func testDelegatedFiniteCoordinateDeltaOverflowRejects() {
        var guarded = capture(origin: GestureSample(x: Double.greatestFiniteMagnitude, y: 0, timestamp: 0))
        XCTAssertEqual(guarded.move(GestureSample(x: -Double.greatestFiniteMagnitude, y: 0, timestamp: 1),
                                    currentContext: context)?.result, .rejected(.invalidCoordinates))
        XCTAssertEqual(guarded.state, .rejected(.invalidCoordinates))
        assertFeedbackCleared(guarded)
        XCTAssertNil(guarded.cancel(.escape))
    }

    func testValueCopiesOwnIndependentCaptureAndTerminalDelivery() throws {
        var first = capture()
        XCTAssertNil(first.move(GestureSample(x: 18, y: 0, timestamp: 1), currentContext: context))
        var second = first
        XCTAssertEqual(first.cancel(.viewRemoved)?.result, .cancelled(.viewRemoved))
        assertFeedbackCleared(first)
        XCTAssertEqual(second.directions, [.right])
        XCTAssertEqual(second.visualPointCount, 2)
        XCTAssertEqual(second.release(GestureSample(x: 18, y: 0, timestamp: 2), currentContext: context)?.result,
                       try stroke([.right]))
        XCTAssertNil(first.release(GestureSample(x: 18, y: 0, timestamp: 2), currentContext: context))
        XCTAssertEqual(first.state, .cancelled(.viewRemoved))
    }
}
