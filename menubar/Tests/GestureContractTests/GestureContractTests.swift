import Foundation
import XCTest
@testable import GestureContract

final class GestureContractTests: XCTestCase {
    private let context = InvocationContext(
        windowID: "window-instance", viewID: "view-instance", paneID: "secondary",
        projectID: "project-stable-id", sessionID: "session-stable-id",
        contextRevision: 7, bindingRevision: 3
    )

    private func recognizer(origin: GestureSample = GestureSample(x: 0, y: 0, timestamp: 0),
                            context: InvocationContext? = nil) -> DirectionalGestureRecognizer {
        DirectionalGestureRecognizer(configuration: .desktopHypothesis, context: context ?? self.context,
                                     platform: .macOS, surface: .paneChrome, origin: origin)
    }

    private func expected(_ directions: [GestureDirection], platform: GesturePlatform = .macOS,
                          surface: GestureSurface = .paneChrome) throws -> GestureReleaseResult {
        .recognized(GestureInput(platform: platform, surface: surface,
                                 pattern: .stroke(try GestureStroke(directions: directions))))
    }

    func testEachDirectionAndCoordinateNormalization() throws {
        let fixtures: [(Double, Double, GestureDirection)] = [
            (-18, 0, .left), (18, 0, .right), (0, 18, .up), (0, -18, .down),
        ]
        for convention in [GestureCoordinateConvention.yUp, .yDown] {
            for (x, y, direction) in fixtures {
                let inputY = convention == .yUp ? y : -y
                var capture = recognizer()
                let sample = GestureSample(x: x, y: inputY, timestamp: 1, convention: convention)
                XCTAssertEqual(capture.release(sample, currentContext: context)?.result, try expected([direction]))
            }
        }
    }

    func testEveryCanonicalStrokeCanBeRecognized() throws {
        var fixtures: [[GestureDirection]] = [[]]
        var tested = 0
        for _ in 1...GestureStroke.maximumSegments {
            fixtures = fixtures.flatMap { prefix in
                GestureDirection.allCases.filter { $0 != prefix.last }.map { prefix + [$0] }
            }
            for fixture in fixtures {
                var capture = recognizer()
                var x = 0.0
                var y = 0.0
                for (index, direction) in fixture.enumerated() {
                    switch direction {
                    case .left: x -= 18
                    case .right: x += 18
                    case .up: y += 18
                    case .down: y -= 18
                    }
                    capture.append(GestureSample(x: x, y: y, timestamp: Double(index + 1)))
                }
                XCTAssertEqual(capture.release(GestureSample(x: x, y: y, timestamp: 5),
                                               currentContext: context)?.result, try expected(fixture), "\(fixture)")
                tested += 1
            }
        }
        XCTAssertEqual(tested, 160)
    }

    func testJitterAndRadiallyLongDiagonalRemainInsideSquareDeadZone() {
        var capture = recognizer()
        let points: [(Double, Double)] = [(17.99, 17.99), (-17.99, 17.99), (0, -17.99), (0, 0)]
        for (index, point) in points.enumerated() {
            capture.append(GestureSample(x: point.0, y: point.1, timestamp: Double(index + 1)))
        }
        XCTAssertTrue(capture.directions.isEmpty)
        XCTAssertEqual(capture.release(GestureSample(x: 0, y: 0, timestamp: 5), currentContext: context)?.result, .empty)
    }

    func testExactThresholdDiffersFromSubthresholdControl() throws {
        var below = recognizer()
        XCTAssertEqual(below.release(GestureSample(x: 17.999, y: 0, timestamp: 1),
                                    currentContext: context)?.result, .empty)
        var at = recognizer()
        XCTAssertEqual(at.release(GestureSample(x: 18, y: 0, timestamp: 1),
                                 currentContext: context)?.result, try expected([.right]))
    }

    func testDiagonalTiesChooseHorizontalAndDominantAxisCanChooseVertical() throws {
        let fixtures: [(Double, Double, GestureDirection)] = [
            (18, 18, .right), (18, -18, .right), (-18, 18, .left), (-18, -18, .left),
            (18, 19, .up), (-18, -19, .down),
        ]
        for (x, y, direction) in fixtures {
            var capture = recognizer()
            XCTAssertEqual(capture.release(GestureSample(x: x, y: y, timestamp: 1),
                                           currentContext: context)?.result, try expected([direction]))
        }
    }

    func testRepeatedDirectionsCollapseAndAdvanceAnchor() throws {
        var capture = recognizer()
        for index in 1...100 {
            capture.append(GestureSample(x: Double(index) * 18, y: 0, timestamp: Double(index) / 100))
        }
        XCTAssertEqual(capture.directions, [.right])
        // The left movement is measured from the last accepted anchor, rather
        // than the original down point, even though right repeats collapsed.
        XCTAssertEqual(capture.release(GestureSample(x: 1782, y: 0, timestamp: 2),
                                       currentContext: context)?.result, try expected([.right, .left]))
    }

    func testFourSegmentsRecognizeButFifthRejectsWholeCapture() throws {
        let samples: [GestureSample] = [
            GestureSample(x: 18, y: 0, timestamp: 1), GestureSample(x: 18, y: 18, timestamp: 2),
            GestureSample(x: 0, y: 18, timestamp: 3), GestureSample(x: 0, y: 0, timestamp: 4),
        ]
        var valid = recognizer()
        var invalid = recognizer()
        for sample in samples {
            valid.append(sample)
            invalid.append(sample)
        }
        XCTAssertEqual(valid.release(GestureSample(x: 0, y: 0, timestamp: 5),
                                     currentContext: context)?.result, try expected([.right, .up, .left, .down]))
        XCTAssertEqual(invalid.append(GestureSample(x: 18, y: 0, timestamp: 5)), .rejected(.segmentLimit))
        XCTAssertTrue(invalid.directions.isEmpty, "No valid four-segment prefix remains available after rejection")
        XCTAssertEqual(invalid.visualPointCount, 0)
        invalid.append(GestureSample(x: 36, y: 0, timestamp: 6))
        XCTAssertEqual(invalid.release(GestureSample(x: 36, y: 0, timestamp: 7),
                                       currentContext: context)?.result, .rejected(.segmentLimit))
        XCTAssertNil(invalid.release(GestureSample(x: 36, y: 0, timestamp: 8), currentContext: context))
    }

    func testTimeoutAtCeilingCancelsAndLateReleaseCannotBecomeAnEmptyClick() throws {
        var before = recognizer()
        XCTAssertEqual(before.release(GestureSample(x: 18, y: 0, timestamp: 9.999),
                                      currentContext: context)?.result, try expected([.right]))
        var at = recognizer()
        XCTAssertEqual(at.append(GestureSample(x: 0, y: 0, timestamp: 10)), .cancelled(.timeout))
        XCTAssertEqual(at.release(GestureSample(x: 0, y: 0, timestamp: 12), currentContext: context)?.result,
                       .cancelled(.timeout))
        XCTAssertNil(at.release(GestureSample(x: 0, y: 0, timestamp: 13), currentContext: context))
    }

    func testReleaseItselfEnforcesTimeoutWithoutAPrecedingMove() {
        var capture = recognizer()
        XCTAssertEqual(capture.release(GestureSample(x: 18, y: 0, timestamp: 10),
                                       currentContext: context)?.result, .cancelled(.timeout))
    }

    func testVisualRingEvictsChronologicallyWithoutChangingSemanticRecognition() throws {
        var capture = recognizer()
        for index in 1...1000 {
            capture.append(GestureSample(x: Double(index), y: 0, timestamp: Double(index) / 1000))
        }
        XCTAssertEqual(capture.state, .capturing)
        XCTAssertEqual(capture.visualPointCount, 256)
        XCTAssertEqual(capture.visualPoints.map(\.x), (745...1000).map(Double.init))
        XCTAssertEqual(capture.directions, [.right])
        XCTAssertEqual(capture.release(GestureSample(x: 1000, y: 0, timestamp: 2),
                                       currentContext: context)?.result, try expected([.right]))
        XCTAssertEqual(capture.visualPointCount, 0)
    }

    func testHighPollingAndCoalescedDeliveryAgreeAfterEarlyTrailHasBeenEvicted() throws {
        var dense = recognizer()
        var coalesced = recognizer()
        var x = 0.0
        var y = 0.0
        var sequence = 0
        let directions: [GestureDirection] = [.right, .up, .left, .down]
        for direction in directions {
            for _ in 1...1800 {
                switch direction {
                case .right: x += 1
                case .left: x -= 1
                case .up: y += 1
                case .down: y -= 1
                }
                sequence += 1
                dense.append(GestureSample(x: x, y: y, timestamp: Double(sequence) / 1000))
            }
            coalesced.append(GestureSample(x: x, y: y, timestamp: Double(sequence) / 1000))
        }
        XCTAssertEqual(dense.state, .capturing)
        XCTAssertEqual(dense.directions, directions)
        XCTAssertEqual(dense.visualPointCount, 256)
        XCTAssertNotEqual(dense.visualPoints.first, GesturePoint(x: 0, y: 0))
        let release = GestureSample(x: x, y: y, timestamp: 8)
        XCTAssertEqual(dense.release(release, currentContext: context)?.result, try expected(directions))
        XCTAssertEqual(coalesced.release(release, currentContext: context)?.result, try expected(directions))
    }

    func testVisualEvictionCannotHideFifthSemanticSegment() {
        var capture = recognizer()
        let endpoints: [(Double, Double)] = [(1800, 0), (1800, 1800), (0, 1800), (0, 0)]
        for (index, endpoint) in endpoints.enumerated() {
            capture.append(GestureSample(x: endpoint.0, y: endpoint.1, timestamp: Double(index + 1)))
        }
        for index in 1...500 {
            capture.append(GestureSample(x: 0, y: 0, timestamp: 4 + Double(index) / 1000))
        }
        XCTAssertEqual(capture.visualPointCount, 256)
        XCTAssertTrue(capture.visualPoints.allSatisfy { $0 == GesturePoint(x: 0, y: 0) })
        XCTAssertEqual(capture.release(GestureSample(x: 18, y: 0, timestamp: 5),
                                       currentContext: context)?.result, .rejected(.segmentLimit))
    }

    func testNonfiniteCoordinatesRejectAtOriginAndDuringCapture() {
        for number in [Double.nan, .infinity, -.infinity] {
            for sample in [GestureSample(x: number, y: 0, timestamp: 1),
                           GestureSample(x: 0, y: number, timestamp: 1)] {
                var origin = recognizer(origin: sample)
                XCTAssertEqual(origin.state, .rejected(.invalidCoordinates))
                XCTAssertEqual(origin.release(GestureSample(x: 18, y: 0, timestamp: 2),
                                              currentContext: context)?.result, .rejected(.invalidCoordinates))
                var later = recognizer()
                XCTAssertEqual(later.append(sample), .rejected(.invalidCoordinates))
                XCTAssertEqual(later.visualPointCount, 0)
                XCTAssertEqual(later.release(GestureSample(x: 18, y: 0, timestamp: 2),
                                             currentContext: context)?.result, .rejected(.invalidCoordinates))
            }
        }
    }

    func testFiniteCoordinateSubtractionOverflowAlsoRejects() {
        var capture = recognizer(origin: GestureSample(x: -Double.greatestFiniteMagnitude, y: 0, timestamp: 0))
        XCTAssertEqual(capture.release(GestureSample(x: .greatestFiniteMagnitude, y: 0, timestamp: 1),
                                       currentContext: context)?.result, .rejected(.invalidCoordinates))
    }

    func testInvalidTimestampsRejectAtOriginAndDuringCapture() {
        for number in [Double.nan, .infinity, -.infinity, -1] {
            let sample = GestureSample(x: 18, y: 0, timestamp: number)
            var origin = recognizer(origin: sample)
            XCTAssertEqual(origin.state, .rejected(.invalidTimestamp))
            XCTAssertEqual(origin.release(GestureSample(x: 18, y: 0, timestamp: 1),
                                          currentContext: context)?.result, .rejected(.invalidTimestamp))
            var later = recognizer()
            XCTAssertEqual(later.append(sample), .rejected(.invalidTimestamp))
            XCTAssertEqual(later.release(GestureSample(x: 18, y: 0, timestamp: 1),
                                         currentContext: context)?.result, .rejected(.invalidTimestamp))
        }
    }

    func testOutOfOrderTimeRejectsButEqualCoalescedTimestampsAreAllowed() throws {
        var invalid = recognizer()
        invalid.append(GestureSample(x: 18, y: 0, timestamp: 2))
        XCTAssertEqual(invalid.append(GestureSample(x: 18, y: 18, timestamp: 1)), .rejected(.outOfOrderTimestamp))
        XCTAssertEqual(invalid.release(GestureSample(x: 18, y: 18, timestamp: 3),
                                       currentContext: context)?.result, .rejected(.outOfOrderTimestamp))
        var equal = recognizer()
        equal.append(GestureSample(x: 18, y: 0, timestamp: 1))
        XCTAssertEqual(equal.release(GestureSample(x: 18, y: 18, timestamp: 1),
                                    currentContext: context)?.result, try expected([.right, .up]))
    }

    func testAllExplicitCancellationsPersistUntilOneRelease() {
        for reason in GestureCancellationReason.allCases {
            var capture = recognizer()
            capture.append(GestureSample(x: 18, y: 0, timestamp: 1))
            capture.cancel(reason)
            XCTAssertEqual(capture.state, .cancelled(reason))
            XCTAssertTrue(capture.directions.isEmpty)
            XCTAssertEqual(capture.visualPointCount, 0)
            capture.append(GestureSample(x: 18, y: 18, timestamp: 2))
            capture.cancel(.platformCancelled)
            XCTAssertEqual(capture.release(GestureSample(x: 18, y: 18, timestamp: 3),
                                           currentContext: context)?.result, .cancelled(reason))
            XCTAssertNil(capture.release(GestureSample(x: 18, y: 18, timestamp: 4), currentContext: context))
            XCTAssertEqual(capture.append(GestureSample(x: 36, y: 18, timestamp: 5)), .released)
        }
    }

    func testFirstTerminalCauseWinsOverLaterMalformedInputOrCancellation() {
        var cancelled = recognizer()
        cancelled.cancel(.lostRelease)
        cancelled.append(GestureSample(x: .nan, y: 0, timestamp: .nan))
        XCTAssertEqual(cancelled.release(GestureSample(x: 18, y: 0, timestamp: 1),
                                         currentContext: nil)?.result, .cancelled(.lostRelease))
        var rejected = recognizer()
        rejected.append(GestureSample(x: .nan, y: 0, timestamp: 1))
        rejected.cancel(.escape)
        XCTAssertEqual(rejected.release(GestureSample(x: 18, y: 0, timestamp: 2),
                                        currentContext: nil)?.result, .rejected(.invalidCoordinates))
    }

    func testReleaseRevalidatesEveryFrozenIdentityAndRevision() {
        let changes: [(InvocationContext?, GestureCancellationReason)] = [
            (nil, .originUnavailable),
            (changedContext(windowID: "different"), .windowChanged),
            (changedContext(viewID: "different"), .viewChanged),
            (changedContext(paneID: "primary"), .paneChanged),
            (changedContext(projectID: "different"), .projectChanged),
            (changedContext(sessionID: "different"), .sessionChanged),
            (changedContext(contextRevision: 8), .contextChanged),
            (changedContext(bindingRevision: 4), .bindingsChanged),
        ]
        for (current, reason) in changes {
            var capture = recognizer()
            capture.append(GestureSample(x: 18, y: 0, timestamp: 1))
            let result = capture.release(GestureSample(x: 18, y: 0, timestamp: 2), currentContext: current)
            XCTAssertEqual(result?.result, .cancelled(reason))
            XCTAssertEqual(result?.context, context, "Origin cannot be replaced with current selection")
            XCTAssertNil(capture.release(GestureSample(x: 18, y: 0, timestamp: 3), currentContext: context))
        }
    }

    func testEvenAnEmptyCaptureCannotFallbackFromAStaleOrigin() {
        var capture = recognizer()
        XCTAssertEqual(capture.release(GestureSample(x: 0, y: 0, timestamp: 1),
                                       currentContext: nil)?.result, .cancelled(.originUnavailable))
    }

    func testRootContextDoesNotRequireProjectOrSession() throws {
        let root = InvocationContext(viewID: "shortcut-pad", contextRevision: 1, bindingRevision: 0)
        var capture = DirectionalGestureRecognizer(configuration: try GestureRecognitionConfiguration(
            segmentThreshold: 24, maximumDuration: 5
        ), context: root, platform: .iOS, surface: .shortcutPad,
                                                   origin: GestureSample(x: 0, y: 0, timestamp: 0))
        let release = capture.release(GestureSample(x: 24, y: 0, timestamp: 1), currentContext: root)
        XCTAssertEqual(release?.result, try expected([.right], platform: .iOS, surface: .shortcutPad))
        XCTAssertEqual(release?.context, root)
    }

    func testRecognizedAndEmptyResultsAreExactlyOnce() throws {
        for x in [0.0, 18.0] {
            var capture = recognizer()
            let release = GestureSample(x: x, y: 0, timestamp: 1)
            XCTAssertEqual(capture.release(release, currentContext: context)?.result,
                           x == 0 ? .empty : try expected([.right]))
            XCTAssertNil(capture.release(release, currentContext: context))
            capture.cancel(.escape)
            XCTAssertEqual(capture.append(release), .released)
            XCTAssertTrue(capture.directions.isEmpty)
            XCTAssertEqual(capture.visualPointCount, 0)
        }
    }

    func testConfigurationRejectsInvalidThresholdsAndCaptureCeilings() throws {
        for threshold in [0.0, -1, .nan, .infinity, -.infinity] {
            XCTAssertThrowsError(try GestureRecognitionConfiguration(segmentThreshold: threshold, maximumDuration: 10)) {
                XCTAssertEqual($0 as? GestureContractError, .invalidSegmentThreshold)
            }
        }
        for duration in [0.0, -1, 10.001, .nan, .infinity, -.infinity] {
            XCTAssertThrowsError(try GestureRecognitionConfiguration(segmentThreshold: 18, maximumDuration: duration)) {
                XCTAssertEqual($0 as? GestureContractError, .invalidCaptureDuration)
            }
        }
        XCTAssertEqual(try GestureRecognitionConfiguration(segmentThreshold: 18, maximumDuration: 10), .desktopHypothesis)
        _ = try GestureRecognitionConfiguration(segmentThreshold: 0.25, maximumDuration: 0.5)
    }

    func testCanonicalStrokeConstructionAndDecodeRejectMalformedControls() throws {
        let malformed: [[GestureDirection]] = [[], [.left, .left], [.up, .down, .left, .right, .up]]
        for directions in malformed {
            XCTAssertThrowsError(try GestureStroke(directions: directions))
        }
        for json in ["[]", "[\"left\",\"left\"]", "[\"up\",\"down\",\"left\",\"right\",\"up\"]",
                     "[\"diagonal\"]", "{}", "null"] {
            XCTAssertThrowsError(try JSONDecoder().decode(GestureStroke.self, from: Data(json.utf8)))
        }
        let valid = try GestureStroke(directions: [.right, .up, .left, .down])
        XCTAssertEqual(try JSONDecoder().decode(GestureStroke.self, from: JSONEncoder().encode(valid)), valid)
    }

    func testTypedBindingKeysKeepFamiliesPlatformsAndSurfacesDisjoint() throws {
        let stroke = GesturePattern.stroke(try GestureStroke(directions: [.up]))
        let patterns: [GesturePattern] = [stroke, .button(.middle), .tap(.single), .swipe(.up)]
        let inputs = GesturePlatform.allCases.flatMap { platform in
            GestureSurface.allCases.flatMap { surface in
                patterns.map { GestureInput(platform: platform, surface: surface, pattern: $0) }
            }
        }
        XCTAssertEqual(Set(inputs).count, 36)
        XCTAssertEqual(patterns.map(\.family), [.directionalStroke, .extraButton, .customTap, .discreteSwipe])
    }

    func testBindingRoundTripPreservesDisabledStateAndContainsNoInvocationContext() throws {
        let input = GestureInput(platform: .macOS, surface: .transcriptPadding,
                                 pattern: .stroke(try GestureStroke(directions: [.up])))
        let binding = GestureBinding(input: input, action: ActionRef(family: .keyboardAction, id: "commandPalette"), disabled: true)
        let encoded = try JSONEncoder().encode(binding)
        XCTAssertEqual(try JSONDecoder().decode(GestureBinding.self, from: encoded), binding)
        let json = try XCTUnwrap(String(data: encoded, encoding: .utf8))
        for transient in ["windowID", "viewID", "paneID", "projectID", "sessionID", "contextRevision", "bindingRevision"] {
            XCTAssertFalse(json.contains(transient))
        }
        XCTAssertNotEqual(binding, GestureBinding(input: input, action: binding.action))
    }

    private func changedContext(windowID: String? = nil, viewID: String? = nil, paneID: String? = nil,
                                projectID: String? = nil, sessionID: String? = nil,
                                contextRevision: UInt64? = nil, bindingRevision: UInt64? = nil) -> InvocationContext {
        InvocationContext(windowID: windowID ?? context.windowID, viewID: viewID ?? context.viewID,
                          paneID: paneID ?? context.paneID, projectID: projectID ?? context.projectID,
                          sessionID: sessionID ?? context.sessionID,
                          contextRevision: contextRevision ?? context.contextRevision,
                          bindingRevision: bindingRevision ?? context.bindingRevision)
    }
}
