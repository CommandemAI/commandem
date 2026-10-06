import GestureContract
import XCTest

/// Public-module logical samples certify sequence guards, not native touch
/// delivery, Draw/Tap UI arbitration, automatic timers or action dispatch.
final class MobileGestureDragSequenceRecognizerTests: XCTestCase {
    private let context = InvocationContext(viewID: "shortcut-pad", contextRevision: 4, bindingRevision: 2)

    private func capture(platform: GesturePlatform,
                         origin: GestureSample = GestureSample(x: 0, y: 0, timestamp: 0)) throws
        -> GestureDragSequenceRecognizer {
        GestureDragSequenceRecognizer(
            configuration: try GestureRecognitionConfiguration(segmentThreshold: 24, maximumDuration: 5),
            context: context, platform: platform, surface: .shortcutPad, origin: origin
        )
    }

    private func input(platform: GesturePlatform, directions: [GestureDirection]) throws -> GestureInput {
        GestureInput(platform: platform, surface: .shortcutPad,
                     pattern: .stroke(try GestureStroke(directions: directions)))
    }

    func testPublicDrawReleasePreservesMobileMetadataAndExplicitCallerEligibility() throws {
        for platform in [GesturePlatform.iOS, .iPadOS] {
            var guarded = try capture(platform: platform)
            XCTAssertNil(guarded.move(GestureSample(x: 0, y: -24, timestamp: 1, convention: .yDown),
                                     currentContext: context))
            XCTAssertNil(guarded.advanceClock(to: 2, currentContext: context))
            let release = try XCTUnwrap(guarded.release(
                GestureSample(x: 0, y: -24, timestamp: 3, convention: .yDown), currentContext: context
            ))
            let recognized = try input(platform: platform, directions: [.up])
            XCTAssertEqual(release.result, .recognized(recognized))
            XCTAssertEqual(release.context, context)
            XCTAssertEqual(recognized.family, .directionalStroke)
            XCTAssertEqual(guarded.platform, platform)
            XCTAssertEqual(guarded.surface, .shortcutPad)
            XCTAssertNil(release.context.projectID)

            // This allowlist is a caller fixture, not shipped mobile policy or
            // evidence that recognition enables or invokes a root destination.
            let mobile = ActionRef(family: .mobileRootDestination, id: "status")
            let resolver = try GestureBindingResolver(defaults: [GestureBinding(input: recognized, action: mobile)],
                                                     overrides: [])
            let eligibility: (GestureInput, ActionRef) -> GestureUnavailableReason? = { key, action in
                guard key.platform == platform, key.surface == .shortcutPad else { return .unsupportedSurface }
                guard action.family == .mobileRootDestination else { return .unsupportedPlatform }
                return action.id == "status" ? nil : .unknownAction
            }
            XCTAssertEqual(resolver.resolve(recognized, eligibility: eligibility), .candidate(mobile))
            let desktop = ActionRef(family: .keyboardAction, id: "status")
            let foreign = try GestureBindingResolver(defaults: [GestureBinding(input: recognized, action: desktop)],
                                                    overrides: [])
            XCTAssertEqual(foreign.resolve(recognized, eligibility: eligibility), .unavailable(.unsupportedPlatform))
            XCTAssertNil(guarded.release(GestureSample(x: 0, y: 24, timestamp: 4), currentContext: context))
        }
    }

    func testChangedMobileContextOnMoveOrClockCannotBeRestoredIntoAStroke() throws {
        let changed = InvocationContext(viewID: "shortcut-pad", contextRevision: 4, bindingRevision: 3)
        for platform in [GesturePlatform.iOS, .iPadOS] {
            for useClock in [false, true] {
                var guarded = try capture(platform: platform)
                XCTAssertNil(guarded.move(GestureSample(x: 24, y: 0, timestamp: 1), currentContext: context))
                let lost = useClock
                    ? guarded.advanceClock(to: 2, currentContext: changed)
                    : guarded.move(GestureSample(x: 48, y: 0, timestamp: 2), currentContext: changed)
                XCTAssertEqual(lost?.result, .cancelled(.bindingsChanged))
                XCTAssertEqual(lost?.context, context)
                XCTAssertEqual(guarded.state, .cancelled(.bindingsChanged))
                XCTAssertTrue(guarded.directions.isEmpty)
                XCTAssertTrue(guarded.visualPoints.isEmpty)
                XCTAssertNil(guarded.release(GestureSample(x: 48, y: 0, timestamp: 3), currentContext: context))
                XCTAssertNil(guarded.advanceClock(to: 4, currentContext: context))
                XCTAssertNil(guarded.cancel(.escape))
                XCTAssertEqual(guarded.state, .cancelled(.bindingsChanged))
            }
        }
    }

    func testMobileClockIsGeometryInertAndExpiresLostUpWithItsOwnTimeFloor() throws {
        for platform in [GesturePlatform.iOS, .iPadOS] {
            var guarded = try capture(platform: platform)
            XCTAssertNil(guarded.move(GestureSample(x: 24, y: 0, timestamp: 1), currentContext: context))
            let points = guarded.visualPoints
            let directions = guarded.directions
            let count = guarded.visualPointCount
            for index in 1...100 {
                XCTAssertNil(guarded.advanceClock(to: 1 + Double(index) / 100, currentContext: context))
                XCTAssertEqual(guarded.visualPoints, points)
                XCTAssertEqual(guarded.visualPointCount, count)
                XCTAssertEqual(guarded.directions, directions)
            }
            var staleRelease = guarded
            XCTAssertEqual(staleRelease.release(GestureSample(x: 48, y: 0, timestamp: 1.5),
                                                currentContext: context)?.result, .rejected(.outOfOrderTimestamp))
            var staleMove = guarded
            XCTAssertEqual(staleMove.move(GestureSample(x: 48, y: 0, timestamp: 1.5),
                                          currentContext: context)?.result, .rejected(.outOfOrderTimestamp))
            XCTAssertNil(guarded.advanceClock(to: 4.999, currentContext: context))
            // No coordinate sample or release delivers this timeout.
            XCTAssertEqual(guarded.advanceClock(to: 5, currentContext: context)?.result, .cancelled(.timeout))
            XCTAssertEqual(guarded.state, .cancelled(.timeout))
            XCTAssertEqual(guarded.visualPointCount, 0)
            XCTAssertTrue(guarded.directions.isEmpty)
            XCTAssertNil(guarded.release(GestureSample(x: 24, y: 0, timestamp: 6), currentContext: context))
        }
    }

    func testSelectedDrawNeverSubstitutesTapAndAllTerminalCallbacksAreOnce() throws {
        for platform in [GesturePlatform.iOS, .iPadOS] {
            var stationary = try capture(platform: platform)
            XCTAssertNil(stationary.advanceClock(to: 1, currentContext: context))
            XCTAssertEqual(stationary.release(GestureSample(x: 0, y: 0, timestamp: 2),
                                              currentContext: context)?.result, .empty)
            XCTAssertEqual(stationary.state, .released)
            XCTAssertNil(stationary.release(GestureSample(x: 24, y: 0, timestamp: 3), currentContext: context))

            var moved = try capture(platform: platform)
            XCTAssertNil(moved.move(GestureSample(x: 24, y: 0, timestamp: 1), currentContext: context))
            XCTAssertEqual(moved.release(GestureSample(x: 24, y: 0, timestamp: 2), currentContext: context)?.result,
                           .recognized(try input(platform: platform, directions: [.right])))
            XCTAssertNil(moved.move(GestureSample(x: 48, y: 0, timestamp: 3), currentContext: context))
            XCTAssertNil(moved.advanceClock(to: 4, currentContext: context))
            XCTAssertNil(moved.cancel(.appBackgrounded))

            var cancelled = try capture(platform: platform)
            XCTAssertEqual(cancelled.cancel(.accessibilityArbitration)?.result, .cancelled(.accessibilityArbitration))
            XCTAssertNil(cancelled.release(GestureSample(x: 24, y: 0, timestamp: 1), currentContext: context))
            XCTAssertNil(cancelled.move(GestureSample(x: 48, y: 0, timestamp: 2), currentContext: nil))
            XCTAssertNil(cancelled.advanceClock(to: 6, currentContext: nil))
            XCTAssertNil(cancelled.cancel(.timeout))
            XCTAssertEqual(cancelled.state, .cancelled(.accessibilityArbitration))
            XCTAssertTrue(cancelled.visualPoints.isEmpty)
        }
    }

    func testMobileWrapperUsesUnchangedSharedGeometryAndBoundedDenseCapture() throws {
        for platform in [GesturePlatform.iOS, .iPadOS] {
            let configuration = try GestureRecognitionConfiguration(segmentThreshold: 24, maximumDuration: 5)
            let origin = GestureSample(x: 0, y: 0, timestamp: 0)
            var guarded = try capture(platform: platform)
            var raw = DirectionalGestureRecognizer(configuration: configuration, context: context, platform: platform,
                                                  surface: .shortcutPad, origin: origin)
            for index in 1...1_000 {
                let sample = GestureSample(x: Double(index), y: 0, timestamp: Double(index) / 1_000)
                XCTAssertNil(guarded.move(sample, currentContext: context))
                raw.append(sample)
            }
            XCTAssertEqual(guarded.directions, raw.directions)
            XCTAssertEqual(guarded.visualPoints, raw.visualPoints)
            XCTAssertEqual(guarded.visualPointCount, 256)
            XCTAssertEqual(guarded.directions, [.right])
            let up = GestureSample(x: 976, y: 24, timestamp: 2)
            XCTAssertEqual(guarded.release(up, currentContext: context), raw.release(up, currentContext: context))
            XCTAssertTrue(guarded.visualPoints.isEmpty)

            var corners = try capture(platform: platform)
            for (index, point) in [(24.0, 24.0), (24, 48), (0, 48), (0, 24)].enumerated() {
                XCTAssertNil(corners.move(GestureSample(x: point.0, y: point.1, timestamp: Double(index + 1) / 10),
                                          currentContext: context))
            }
            XCTAssertEqual(corners.directions, [.right, .up, .left, .down])
            XCTAssertEqual(corners.move(GestureSample(x: 24, y: 24, timestamp: 1), currentContext: context)?.result,
                           .rejected(.segmentLimit))
            XCTAssertEqual(corners.state, .rejected(.segmentLimit))
            XCTAssertEqual(corners.visualPointCount, 0)
            XCTAssertNil(corners.release(GestureSample(x: 24, y: 24, timestamp: 2), currentContext: context))
        }
    }

    func testPublicInvalidOriginAndDeliveredInputKeepFirstCause() throws {
        for platform in [GesturePlatform.iOS, .iPadOS] {
            var invalidOrigin = try capture(platform: platform, origin: GestureSample(x: .nan, y: 0, timestamp: 0))
            XCTAssertEqual(invalidOrigin.state, .rejected(.invalidCoordinates))
            XCTAssertEqual(invalidOrigin.cancel(.appBackgrounded)?.result, .rejected(.invalidCoordinates))
            XCTAssertNil(invalidOrigin.release(GestureSample(x: 24, y: 0, timestamp: 1), currentContext: nil))
            XCTAssertEqual(invalidOrigin.state, .rejected(.invalidCoordinates))
            XCTAssertTrue(invalidOrigin.visualPoints.isEmpty)

            var invalidTime = try capture(platform: platform)
            XCTAssertEqual(invalidTime.advanceClock(to: .nan, currentContext: context)?.result, .rejected(.invalidTimestamp))
            XCTAssertNil(invalidTime.move(GestureSample(x: 24, y: 0, timestamp: 1), currentContext: context))
            XCTAssertEqual(invalidTime.state, .rejected(.invalidTimestamp))

            var invalidPoint = try capture(platform: platform)
            XCTAssertEqual(invalidPoint.release(GestureSample(x: .infinity, y: 0, timestamp: 1),
                                                 currentContext: context)?.result, .rejected(.invalidCoordinates))
            XCTAssertNil(invalidPoint.cancel(.escape))

            var missingOrigin = try capture(platform: platform)
            XCTAssertEqual(missingOrigin.move(GestureSample(x: .nan, y: 0, timestamp: -1), currentContext: nil)?.result,
                           .cancelled(.originUnavailable))
            XCTAssertNil(missingOrigin.release(GestureSample(x: 24, y: 0, timestamp: 1), currentContext: context))
            XCTAssertEqual(missingOrigin.state, .cancelled(.originUnavailable))
        }
    }
}
