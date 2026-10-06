import GestureContract
import XCTest

/// Public shared-module decisions using delivered logical samples. These
/// fixtures do not certify native touch capture, pad mode selection, device
/// arbitration, configuration activation, navigation, or action dispatch.
final class MobileGestureTapRecognizerTests: XCTestCase {
    private let platforms: [GesturePlatform] = [.iOS, .iPadOS]
    private let originContext = InvocationContext(
        viewID: "shortcut-pad", contextRevision: 7, bindingRevision: 11
    )

    func testSelectedSingleModeRecognizesOnlyOnReleaseWithoutHoldSubstitution() throws {
        for platform in platforms {
            var single = try capture(.single, platform)
            XCTAssertEqual(single.tap, .single)
            XCTAssertEqual(single.phase, .firstContact)
            XCTAssertNil(single.move(sample(0.5), currentContext: originContext))
            XCTAssertNil(single.advanceClock(to: 0.75, currentContext: originContext))
            XCTAssertFalse(single.holdPreview,
                           "An unrelated hold threshold cannot change the selected single mode")

            let release = try XCTUnwrap(single.release(sample(1.25), currentContext: originContext))
            XCTAssertEqual(release.result, .recognized(input(.single, platform)))
            XCTAssertEqual(release.context, originContext)
            XCTAssertEqual(single.state, .released)
            XCTAssertEqual(single.phase, .terminal)
            XCTAssertNil(single.release(sample(1.5), currentContext: originContext))
            XCTAssertNil(single.secondDown(sample(1.5), currentContext: originContext))
            XCTAssertNil(single.advanceClock(to: 5, currentContext: originContext))
        }
    }

    func testDoubleModeUsesFirstReleaseDeadlineAndOnlySecondReleaseRecognizes() throws {
        for platform in platforms {
            var double = try capture(.double, platform)
            XCTAssertNil(double.release(sample(0.75), currentContext: originContext))
            XCTAssertEqual(double.phase, .awaitingSecondDown)
            XCTAssertNil(double.release(sample(0.8125), currentContext: originContext),
                         "A repeated first release must not supply the second down")
            XCTAssertEqual(double.phase, .awaitingSecondDown)
            XCTAssertNil(double.secondDown(sample(0.875), currentContext: originContext))
            XCTAssertEqual(double.phase, .secondContact)
            XCTAssertNil(double.advanceClock(to: 1.5, currentContext: originContext))
            XCTAssertFalse(double.holdPreview)
            XCTAssertEqual(double.release(sample(1.625), currentContext: originContext)?.result,
                           .recognized(input(.double, platform)),
                           "Both contacts may exceed the unrelated hold threshold; the gap admits the down")
            XCTAssertNil(double.release(sample(1.75), currentContext: originContext))

            // Binary-exact timestamps distinguish strict gap equality from an
            // admitted down and detect a repeated up resetting the first clock.
            for deliverClockFirst in [false, true] {
                var expired = try capture(.double, platform)
                XCTAssertNil(expired.release(sample(0.125), currentContext: originContext))
                XCTAssertNil(expired.release(sample(0.25), currentContext: originContext))
                let terminal: GestureRelease?
                if deliverClockFirst {
                    terminal = expired.advanceClock(to: 0.375, currentContext: originContext)
                } else {
                    terminal = expired.secondDown(sample(0.375), currentContext: originContext)
                }
                XCTAssertEqual(terminal?.result, .cancelled(.timeout))
                XCTAssertEqual(terminal?.context, originContext)
                XCTAssertEqual(expired.state, .cancelled(.timeout))
                XCTAssertEqual(expired.phase, .terminal)
                XCTAssertNil(expired.secondDown(sample(0.375), currentContext: originContext))
                XCTAssertNil(expired.release(sample(0.5), currentContext: originContext))
            }
        }
    }

    func testLongPressPreviewIsInclusiveButRecognitionRequiresRelease() throws {
        for platform in platforms {
            var hold = try capture(.longPress, platform)
            XCTAssertNil(hold.advanceClock(to: 0.499, currentContext: originContext))
            XCTAssertFalse(hold.holdPreview)
            XCTAssertNil(hold.advanceClock(to: 0.5, currentContext: originContext))
            XCTAssertTrue(hold.holdPreview)
            XCTAssertNil(hold.advanceClock(to: 0.5, currentContext: originContext))
            XCTAssertTrue(hold.holdPreview,
                          "A repeated preview tick cannot itself recognize or dispatch")
            XCTAssertEqual(hold.release(sample(0.5), currentContext: originContext)?.result,
                           .recognized(input(.longPress, platform)))
            XCTAssertFalse(hold.holdPreview)
            XCTAssertNil(hold.release(sample(0.75), currentContext: originContext))

            var early = try capture(.longPress, platform)
            XCTAssertEqual(early.release(sample(0.499), currentContext: originContext)?.result, .empty)
            XCTAssertEqual(early.state, .released)
            XCTAssertEqual(early.phase, .terminal)
            XCTAssertNil(early.advanceClock(to: 0.5, currentContext: originContext))
            XCTAssertNil(early.release(sample(0.75), currentContext: originContext))

            // Explicit unreachable thresholds remain valid configuration; the
            // independent whole-capture ceiling wins rather than shortening it.
            var unreachable = try capture(.longPress, platform, holdThreshold: 5)
            XCTAssertNil(unreachable.advanceClock(to: 4.999, currentContext: originContext))
            XCTAssertFalse(unreachable.holdPreview)
            XCTAssertEqual(unreachable.release(sample(5), currentContext: originContext)?.result,
                           .cancelled(.timeout))
            XCTAssertFalse(unreachable.holdPreview)
        }
    }

    func testRadialSlopAndCallerArbitrationCancelWithoutChangingGestureFamily() throws {
        for platform in platforms {
            var equality = try capture(.single, platform)
            XCTAssertEqual(equality.release(sample(0.125, x: 6, y: 8),
                                            currentContext: originContext)?.result,
                           .recognized(input(.single, platform)),
                           "The 6/8/10 radial boundary is permitted")

            var radialCrossing = try capture(.single, platform)
            XCTAssertEqual(radialCrossing.move(sample(0.125, x: 8, y: 8),
                                               currentContext: originContext)?.result,
                           .cancelled(.tapSlopExceeded),
                           "Two axes below ten still cross a radial ten-point bound")
            XCTAssertNil(radialCrossing.release(sample(0.25), currentContext: originContext))
            XCTAssertEqual(radialCrossing.state, .cancelled(.tapSlopExceeded))

            var drift = try capture(.longPress, platform)
            XCTAssertNil(drift.move(sample(0.125, x: 6), currentContext: originContext))
            XCTAssertEqual(drift.move(sample(0.25, x: 12), currentContext: originContext)?.result,
                           .cancelled(.tapSlopExceeded),
                           "Small consecutive moves must not replace the original down anchor")
            XCTAssertNil(drift.release(sample(0.75), currentContext: originContext))
            XCTAssertFalse(drift.holdPreview)

            var secondOrigin = try capture(.double, platform)
            XCTAssertNil(secondOrigin.release(sample(0.125, x: 6), currentContext: originContext))
            XCTAssertEqual(secondOrigin.secondDown(sample(0.25, x: 12),
                                                   currentContext: originContext)?.result,
                           .cancelled(.tapSlopExceeded),
                           "The second contact uses the first down, not its preceding release")

            // These are explicit adapter decisions supplied by the caller;
            // invoking cancel here is not proof of native arbitration.
            for reason in [GestureCancellationReason.additionalTouch, .outsideSurface, .accessibilityArbitration] {
                var cancelled = try capture(.longPress, platform)
                XCTAssertNil(cancelled.advanceClock(to: 0.5, currentContext: originContext))
                XCTAssertTrue(cancelled.holdPreview)
                XCTAssertEqual(cancelled.cancel(reason)?.result, .cancelled(reason))
                XCTAssertEqual(cancelled.phase, .terminal)
                XCTAssertFalse(cancelled.holdPreview)
                XCTAssertNil(cancelled.cancel(.platformCancelled))
                XCTAssertNil(cancelled.release(sample(0.75), currentContext: originContext))
                XCTAssertEqual(cancelled.state, .cancelled(reason))
            }
        }
    }

    func testFrozenContextAndWholeSequenceCeilingEndPendingMobileCapture() throws {
        let changedContext = InvocationContext(
            viewID: "shortcut-pad", contextRevision: 8, bindingRevision: 11
        )
        let changedBindings = InvocationContext(
            viewID: "shortcut-pad", contextRevision: 7, bindingRevision: 12
        )
        for platform in platforms {
            var betweenTaps = try capture(.double, platform)
            XCTAssertNil(betweenTaps.release(sample(0.125), currentContext: originContext))
            let changed = betweenTaps.advanceClock(to: 0.25, currentContext: changedContext)
            XCTAssertEqual(changed?.result, .cancelled(.contextChanged))
            XCTAssertEqual(changed?.context, originContext)
            XCTAssertNil(betweenTaps.secondDown(sample(0.25), currentContext: originContext))
            XCTAssertNil(betweenTaps.release(sample(0.375), currentContext: originContext))

            var previewed = try capture(.longPress, platform)
            XCTAssertNil(previewed.advanceClock(to: 0.5, currentContext: originContext))
            XCTAssertTrue(previewed.holdPreview)
            let revision = previewed.release(sample(0.75), currentContext: changedBindings)
            XCTAssertEqual(revision?.result, .cancelled(.bindingsChanged))
            XCTAssertEqual(revision?.context, originContext)
            XCTAssertEqual(previewed.state, .cancelled(.bindingsChanged))
            XCTAssertNil(previewed.advanceClock(to: 1, currentContext: originContext))

            var unavailableOrigin = try capture(.single, platform)
            XCTAssertEqual(unavailableOrigin.move(sample(0.125), currentContext: nil)?.result,
                           .cancelled(.originUnavailable))
            XCTAssertNil(unavailableOrigin.release(sample(0.25), currentContext: originContext))

            for tap in GestureTap.allCases {
                var timedOut = try capture(tap, platform, maximumDuration: 2)
                if tap == .double {
                    XCTAssertNil(timedOut.release(sample(0.125), currentContext: originContext))
                    XCTAssertNil(timedOut.secondDown(sample(0.25), currentContext: originContext))
                }
                XCTAssertEqual(timedOut.advanceClock(to: 2, currentContext: originContext)?.result,
                               .cancelled(.timeout))
                XCTAssertEqual(timedOut.state, .cancelled(.timeout))
                XCTAssertEqual(timedOut.phase, .terminal)
                XCTAssertNil(timedOut.cancel(.outsideSurface))
                XCTAssertNil(timedOut.release(sample(2), currentContext: originContext))
            }
        }
    }

    func testRecognizedMobileTapRequiresExplicitRootEligibilityWithoutAProject() throws {
        let root = ActionRef(family: .mobileRootDestination, id: "status")
        for platform in platforms {
            for tap in GestureTap.allCases {
                var recognizer = try capture(tap, platform)
                if tap == .double {
                    XCTAssertNil(recognizer.release(sample(0.125), currentContext: originContext))
                    XCTAssertNil(recognizer.secondDown(sample(0.25), currentContext: originContext))
                }
                let release = try XCTUnwrap(recognizer.release(sample(0.75), currentContext: originContext))
                guard case .recognized(let recognizedInput) = release.result else {
                    XCTFail("The selected mobile tap must yield a public typed binding key")
                    continue
                }
                XCTAssertEqual(recognizedInput, input(tap, platform))
                XCTAssertNil(release.context.projectID)
                XCTAssertNil(release.context.sessionID)
                let binding = GestureBinding(input: recognizedInput, action: root)
                let inherited = try GestureBindingResolver(defaults: [binding], overrides: [])
                var eligibilityCalls = 0
                XCTAssertEqual(inherited.resolve(recognizedInput) { proposedInput, proposedAction in
                    eligibilityCalls += 1
                    XCTAssertEqual(proposedInput, recognizedInput)
                    XCTAssertEqual(proposedAction, root)
                    return fixtureEligibility(proposedInput, proposedAction)
                }, .candidate(root))
                XCTAssertEqual(eligibilityCalls, 1)

                for family in [ActionRef.Family.keyboardAction, .keyboardCommand] {
                    let foreign = ActionRef(family: family, id: root.id)
                    let overridden = try GestureBindingResolver(
                        defaults: [binding],
                        overrides: [GestureBinding(input: recognizedInput, action: foreign)]
                    )
                    XCTAssertEqual(overridden.resolve(recognizedInput, eligibility: fixtureEligibility),
                                   .unavailable(.unsupportedPlatform),
                                   "Matching IDs cannot infer mobile eligibility or resurrect the default")
                }
                let disabled = try GestureBindingResolver(
                    defaults: [binding],
                    overrides: [GestureBinding(input: recognizedInput, action: root, disabled: true)]
                )
                XCTAssertEqual(disabled.resolve(recognizedInput) { _, _ in
                    XCTFail("A disabled binding must not consult action eligibility")
                    return nil
                }, .unavailable(.disabledBinding))
            }
        }
    }

    private func capture(_ tap: GestureTap, _ platform: GesturePlatform,
                         holdThreshold: Double = 0.5, maximumDuration: Double = 5) throws -> GestureTapRecognizer {
        GestureTapRecognizer(
            configuration: try GestureTapRecognitionConfiguration(
                movementSlop: 10, doubleTapInterval: 0.25,
                holdThreshold: holdThreshold, maximumDuration: maximumDuration
            ),
            tap: tap, context: originContext, platform: platform, surface: .shortcutPad,
            origin: sample(0)
        )
    }

    private func sample(_ timestamp: Double, x: Double = 0, y: Double = 0) -> GestureSample {
        GestureSample(x: x, y: y, timestamp: timestamp, convention: .yDown)
    }

    private func input(_ tap: GestureTap, _ platform: GesturePlatform) -> GestureInput {
        GestureInput(platform: platform, surface: .shortcutPad, pattern: .tap(tap))
    }

    /// A deliberately explicit fixture policy, not a shipped mobile allowlist.
    private func fixtureEligibility(_ input: GestureInput, _ action: ActionRef) -> GestureUnavailableReason? {
        guard platforms.contains(input.platform) else { return .unsupportedPlatform }
        guard input.surface == .shortcutPad else { return .unsupportedSurface }
        guard action.family == .mobileRootDestination else { return .unsupportedPlatform }
        guard action.id == "status" else { return .unknownAction }
        return nil
    }
}
