import Foundation
import GestureContract
import XCTest
@testable import Commandem
#if canImport(UIKit)
import UIKit
#endif

/// Synthetic delivered samples qualify session logic only. The conditional
/// hosted methods exercise the production bounds adapter, not physical touch.
@MainActor
final class MobileGestureShortcutSessionTests: XCTestCase {
    private let context = InvocationContext(viewID: "unit-shortcut-pad", contextRevision: 4, bindingRevision: 2)

    private func environment(context: InvocationContext? = nil, enabled: Bool = true,
                             accessible: Bool = true) -> MobileGestureShortcutEnvironment {
        MobileGestureShortcutEnvironment(context: context ?? self.context, drawEnabled: enabled,
                                          accessibilityAllowsCapture: accessible)
    }

    private func session(platform: GesturePlatform = .iOS, lifetimeID: UUID = UUID()) throws
        -> MobileGestureShortcutSession {
        try MobileGestureShortcutSession(platform: platform,
                                          configuration: .init(segmentThreshold: 24, maximumDuration: 10),
                                          lifetimeID: lifetimeID)
    }

    private func sample(_ x: Double, _ y: Double, _ timestamp: Double) -> GestureSample {
        GestureSample(x: x, y: y, timestamp: timestamp, convention: .yDown)
    }

    private func begin(_ session: MobileGestureShortcutSession, contactID: UInt64 = 1,
                       timestamp: Double = 0) throws -> MobileGestureShortcutCaptureToken {
        let event = session.begin(contactID: contactID, kind: .directTouch, sample: sample(0, 0, timestamp),
                                  beganInsidePad: true, environment: environment())
        XCTAssertNil(event.terminal)
        XCTAssertNil(event.refused)
        return try XCTUnwrap(event.startedToken)
    }

    private func end(_ session: MobileGestureShortcutSession, _ token: MobileGestureShortcutCaptureToken,
                     x: Double = 24, y: Double = 0, time: Double = 1,
                     inside: Bool = true, others: Bool = false) -> MobileGestureShortcutEvent {
        session.end(token: token, sample: sample(x, y, time), endedInsidePad: inside,
                    otherPadDirectContactsPresent: others, environment: environment(), eligibility: { _, _ in nil })
    }

    private func assertCleared(_ session: MobileGestureShortcutSession,
                               file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertTrue(session.visualPoints.isEmpty, file: file, line: line)
        XCTAssertTrue(session.directions.isEmpty, file: file, line: line)
    }

    func testExplicitMobileHypothesisAndDefaultOffSinglePreference() throws {
        XCTAssertEqual(MobileGestureShortcutPreferences.drawEnabledKey, "commandem.mobile.gestures.draw.enabled.v1")
        XCTAssertFalse(MobileGestureShortcutPreferences.defaultDrawEnabled)
        XCTAssertEqual(MobileGestureShortcutSession.mobileStandardConfiguration.segmentThreshold, 24)
        XCTAssertEqual(MobileGestureShortcutSession.mobileStandardConfiguration.maximumDuration, 10)
        let session = try session()
        let off = session.begin(contactID: 1, kind: .directTouch, sample: sample(0, 0, 0), beganInsidePad: true,
                                environment: environment(enabled: MobileGestureShortcutPreferences.defaultDrawEnabled))
        XCTAssertEqual(off.refused, .captureDisabled)
        XCTAssertNil(off.startedToken)
        XCTAssertNil(off.terminal)
        XCTAssertEqual(session.phase, .idle)
        let token = try begin(session)
        XCTAssertEqual(end(session, token).terminal, .candidate(ActionRef(family: .mobileRootDestination, id: "chat")))
    }

    func testStandardDirectionsEmitIndependentCandidateOnlyOnRelease() throws {
        // Literal expectations intentionally do not read the production table.
        let cases: [(Double, Double, String)] = [
            (-24, 0, "status"), (24, 0, "chat"), (0, -24, "fleet"), (0, 24, "roadmap")
        ]
        for platform in [GesturePlatform.iOS, .iPadOS] {
            for (x, y, expectedID) in cases {
                let session = try session(platform: platform)
                let token = try begin(session)
                XCTAssertNil(session.move(token: token, sample: sample(x, y, 0.1), environment: environment()).terminal)
                XCTAssertNil(session.advanceClock(token: token, to: 0.2, environment: environment()).terminal)
                XCTAssertNil(session.lastTerminal)
                XCTAssertEqual(end(session, token, x: x, y: y, time: 0.3).terminal,
                               .candidate(ActionRef(family: .mobileRootDestination, id: expectedID)))
                XCTAssertEqual(session.phase, .idle)
                assertCleared(session)
            }
        }
    }

    func testEmptyUnboundAndSegmentOverflowNeverCandidate() throws {
        let empty = try session()
        let emptyToken = try begin(empty)
        XCTAssertEqual(end(empty, emptyToken, x: 0, y: 0).terminal, .empty)
        XCTAssertEqual(empty.phase, .idle)

        let unbound = try session()
        let unboundToken = try begin(unbound)
        XCTAssertNil(unbound.move(token: unboundToken, sample: sample(24, 0, 0.1), environment: environment()).terminal)
        XCTAssertEqual(end(unbound, unboundToken, x: 24, y: 24, time: 0.2).terminal, .unbound)
        assertCleared(unbound)

        let overflow = try session()
        let overflowToken = try begin(overflow)
        for (index, point) in [(24.0, 0.0), (24, 24), (0, 24), (0, 0)].enumerated() {
            XCTAssertNil(overflow.move(token: overflowToken, sample: sample(point.0, point.1, Double(index + 1) / 10),
                                       environment: environment()).terminal)
        }
        XCTAssertEqual(overflow.move(token: overflowToken, sample: sample(24, 0, 0.5),
                                      environment: environment()).terminal, .rejected(.segmentLimit))
        XCTAssertEqual(overflow.phase, .draining(overflowToken, originalContactEnded: false))
        XCTAssertNil(end(overflow, overflowToken).terminal)
        assertCleared(overflow)
    }

    func testAllTerminalCallbacksAreOnceAndClearFeedback() throws {
        let session = try session()
        let token = try begin(session)
        let candidate = MobileGestureShortcutTerminal.candidate(ActionRef(family: .mobileRootDestination, id: "chat"))
        XCTAssertEqual(end(session, token).terminal, candidate)
        XCTAssertEqual(session.lastTerminal, candidate)
        XCTAssertNil(end(session, token, time: 2).terminal)
        XCTAssertEqual(end(session, token, time: 2).refused, .staleToken)
        XCTAssertNil(session.move(token: token, sample: sample(48, 0, 3), environment: environment()).terminal)
        XCTAssertNil(session.advanceClock(token: token, to: 4, environment: environment()).terminal)
        XCTAssertNil(session.cancel(token: token, reason: .escape, originalContactEnded: true,
                                     otherPadDirectContactsPresent: false).terminal)
        XCTAssertNil(session.retire(reason: .appBackgrounded).terminal)
        XCTAssertEqual(session.lastTerminal, candidate)
        assertCleared(session)
    }

    func testTimeoutClockDoesNotInventGeometryAndDrainsUntilContactEnds() throws {
        let session = try session()
        let token = try begin(session, timestamp: 1000)
        XCTAssertNil(session.move(token: token, sample: sample(24, 0, 1001), environment: environment()).terminal)
        let points = session.visualPoints
        let directions = session.directions
        XCTAssertNil(session.advanceClock(token: token, to: 1009.999, environment: environment()).terminal)
        XCTAssertEqual(session.visualPoints, points)
        XCTAssertEqual(session.directions, directions)
        XCTAssertEqual(session.advanceClock(token: token, to: 1010, environment: environment()).terminal,
                       .cancelled(.timeout))
        XCTAssertEqual(session.phase, .draining(token, originalContactEnded: false))
        assertCleared(session)
        XCTAssertEqual(session.begin(contactID: 2, kind: .directTouch, sample: sample(0, 0, 1011),
                                      beganInsidePad: true, environment: environment()).refused, .sequenceBusy)
        XCTAssertNil(session.advanceClock(token: token, to: 1012, environment: environment()).terminal)
        XCTAssertNil(end(session, token, time: 1013).terminal)
        XCTAssertEqual(session.phase, .idle)
        let healthy = try begin(session, contactID: 2, timestamp: 1020)
        XCTAssertEqual(end(session, healthy, time: 1021).terminal,
                       .candidate(ActionRef(family: .mobileRootDestination, id: "chat")))
    }

    func testExtraDirectContactCannotReplaceOriginalAndWaitsForQuiescence() throws {
        let session = try session()
        let token = try begin(session)
        let extra = session.begin(contactID: 2, kind: .directTouch, sample: sample(0, 0, 0.1),
                                  beganInsidePad: true, environment: environment())
        XCTAssertNil(extra.startedToken)
        XCTAssertEqual(extra.terminal, .cancelled(.additionalTouch))
        XCTAssertEqual(session.phase, .draining(token, originalContactEnded: false))
        assertCleared(session)
        XCTAssertNil(end(session, token, others: true).terminal)
        XCTAssertEqual(session.phase, .draining(token, originalContactEnded: true))
        XCTAssertEqual(session.begin(contactID: 3, kind: .directTouch, sample: sample(0, 0, 2),
                                      beganInsidePad: true, environment: environment()).refused, .sequenceBusy)
        XCTAssertNil(session.contactsQuiesced(token: token).terminal)
        XCTAssertEqual(session.phase, .idle)
        XCTAssertEqual(session.lastTerminal, .cancelled(.additionalTouch))
        let fresh = try begin(session, contactID: 3, timestamp: 3)
        XCTAssertEqual(end(session, fresh, time: 4).terminal, .candidate(ActionRef(family: .mobileRootDestination, id: "chat")))
    }

    func testUnsupportedOutsideAndOffStartsRemainUnclaimed() throws {
        let session = try session()
        for kind in [MobileGestureShortcutInputKind.indirectPointer, .pencil, .unknown] {
            let event = session.begin(contactID: 1, kind: kind, sample: sample(0, 0, 0),
                                      beganInsidePad: true, environment: environment())
            XCTAssertEqual(event.refused, .unsupportedInput)
            XCTAssertNil(event.startedToken)
        }
        XCTAssertEqual(session.begin(contactID: 1, kind: .directTouch, sample: sample(0, 0, 0),
                                      beganInsidePad: false, environment: environment()).refused, .outsidePad)
        XCTAssertEqual(session.begin(contactID: 1, kind: .directTouch, sample: sample(0, 0, 0),
                                      beganInsidePad: true, environment: environment(enabled: false)).refused, .captureDisabled)
        XCTAssertEqual(session.begin(contactID: 1, kind: .directTouch, sample: sample(0, 0, 0),
                                      beganInsidePad: true, environment: environment(accessible: false)).refused,
                       .accessibilityCaptureDisabled)
        let unavailable = MobileGestureShortcutEnvironment(context: nil, drawEnabled: true, accessibilityAllowsCapture: true)
        XCTAssertEqual(session.begin(contactID: 1, kind: .directTouch, sample: sample(0, 0, 0),
                                      beganInsidePad: true, environment: unavailable).refused, .originUnavailable)
        XCTAssertEqual(session.phase, .idle)
        let unsupportedPlatform = try self.session(platform: .macOS)
        XCTAssertEqual(unsupportedPlatform.begin(contactID: 1, kind: .directTouch, sample: sample(0, 0, 0),
                                                  beganInsidePad: true, environment: environment()).refused, .unsupportedPlatform)
        let token = try begin(session)
        XCTAssertEqual(session.begin(contactID: 2, kind: .indirectPointer, sample: sample(24, 0, 0.1),
                                      beganInsidePad: true, environment: environment()).refused, .unsupportedInput)
        XCTAssertEqual(session.begin(contactID: 2, kind: .directTouch, sample: sample(24, 0, 0.1),
                                      beganInsidePad: false, environment: environment()).refused, .outsidePad)
        XCTAssertEqual(session.phase, .capturing(token))
        XCTAssertEqual(end(session, token).terminal, .candidate(ActionRef(family: .mobileRootDestination, id: "chat")))
    }

    func testDuplicateDownCannotRenewTheOriginalDeadline() throws {
        let session = try session()
        let token = try begin(session)
        let duplicate = session.begin(contactID: token.contactID, kind: .directTouch, sample: sample(0, 0, 9),
                                       beganInsidePad: true, environment: environment())
        XCTAssertEqual(duplicate.refused, .sequenceBusy)
        XCTAssertNil(duplicate.startedToken)
        XCTAssertEqual(session.advanceClock(token: token, to: 10, environment: environment()).terminal,
                       .cancelled(.timeout))
        XCTAssertNil(end(session, token, time: 11).terminal)
    }

    func testChangedContextCannotBeRestoredIntoAnActiveCapture() throws {
        let session = try session()
        let token = try begin(session)
        let changed = InvocationContext(viewID: context.viewID, contextRevision: 5, bindingRevision: 2)
        XCTAssertEqual(session.move(token: token, sample: sample(24, 0, 0.1),
                                     environment: environment(context: changed)).terminal, .cancelled(.contextChanged))
        XCTAssertNil(session.move(token: token, sample: sample(48, 0, 0.2), environment: environment()).terminal)
        XCTAssertNil(end(session, token).terminal)
        XCTAssertEqual(session.lastTerminal, .cancelled(.contextChanged))
        assertCleared(session)
        let healthy = try begin(session, timestamp: 2)
        XCTAssertEqual(end(session, healthy, time: 3).terminal, .candidate(ActionRef(family: .mobileRootDestination, id: "chat")))
    }

    func testOptOutInRetirementAndAccessibilityCannotReviveCapture() throws {
        for reason in [GestureCancellationReason.bindingsChanged, .accessibilityArbitration] {
            let session = try session()
            let token = try begin(session)
            let policy = reason == .bindingsChanged ? environment(enabled: false) : environment(accessible: false)
            XCTAssertEqual(session.advanceClock(token: token, to: 1, environment: policy).terminal, .cancelled(reason))
            XCTAssertNil(session.advanceClock(token: token, to: 2, environment: environment()).terminal)
            XCTAssertNil(end(session, token, time: 3).terminal)
            XCTAssertEqual(session.lastTerminal, .cancelled(reason))
        }
        let retired = try session()
        let token = try begin(retired)
        XCTAssertEqual(retired.retire(reason: .bindingsChanged).terminal, .cancelled(.bindingsChanged))
        XCTAssertEqual(retired.phase, .draining(token, originalContactEnded: false))
        XCTAssertNil(retired.move(token: token, sample: sample(24, 0, 1), environment: environment()).terminal)
        XCTAssertNil(end(retired, token, time: 2).terminal)
        let fresh = try begin(retired, timestamp: 3)
        XCTAssertEqual(end(retired, fresh, time: 4).terminal, .candidate(ActionRef(family: .mobileRootDestination, id: "chat")))
    }

    func testFrozenContextFieldsAndLossCancelBeforePolicyOrMalformedGeometry() throws {
        let cases: [(InvocationContext?, GestureCancellationReason)] = [
            (.init(windowID: "changed-window", viewID: context.viewID, contextRevision: 4, bindingRevision: 2), .windowChanged),
            (.init(viewID: "changed-view", contextRevision: 4, bindingRevision: 2), .viewChanged),
            (.init(viewID: context.viewID, paneID: "changed-pane", contextRevision: 4, bindingRevision: 2), .paneChanged),
            (.init(viewID: context.viewID, projectID: "changed-project", contextRevision: 4, bindingRevision: 2), .projectChanged),
            (.init(viewID: context.viewID, sessionID: "changed-session", contextRevision: 4, bindingRevision: 2), .sessionChanged),
            (.init(viewID: context.viewID, contextRevision: 5, bindingRevision: 2), .contextChanged),
            (.init(viewID: context.viewID, contextRevision: 4, bindingRevision: 3), .bindingsChanged),
            (nil, .originUnavailable)
        ]
        for (changed, expectedReason) in cases {
            let session = try session()
            let token = try begin(session)
            let unavailablePolicy = MobileGestureShortcutEnvironment(context: changed, drawEnabled: false,
                                                                       accessibilityAllowsCapture: false)
            XCTAssertEqual(session.move(token: token, sample: sample(.nan, 0, -1),
                                         environment: unavailablePolicy).terminal, .cancelled(expectedReason))
            XCTAssertNil(end(session, token).terminal)
            XCTAssertEqual(session.lastTerminal, .cancelled(expectedReason))
            assertCleared(session)
        }
    }

    func testStaleGenerationAndLifetimeCannotMutateTheFreshCapture() throws {
        let first = try session()
        let old = try begin(first)
        XCTAssertEqual(end(first, old).terminal, .candidate(ActionRef(family: .mobileRootDestination, id: "chat")))
        let fresh = try begin(first, timestamp: 2)
        XCTAssertNotEqual(old, fresh)
        XCTAssertEqual(first.move(token: old, sample: sample(.nan, 0, 3), environment: environment()).refused, .staleToken)
        XCTAssertEqual(first.advanceClock(token: old, to: 100, environment: environment()).refused, .staleToken)
        XCTAssertEqual(first.contactsQuiesced(token: old).refused, .staleToken)
        XCTAssertEqual(first.cancel(token: old, reason: .escape, originalContactEnded: true,
                                     otherPadDirectContactsPresent: false).refused, .staleToken)
        XCTAssertEqual(end(first, old, time: 4).refused, .staleToken)
        XCTAssertEqual(first.phase, .capturing(fresh))
        XCTAssertNil(first.lastTerminal)
        XCTAssertEqual(end(first, fresh, time: 3).terminal, .candidate(ActionRef(family: .mobileRootDestination, id: "chat")))

        let removed = try session()
        let removedToken = try begin(removed)
        XCTAssertEqual(removed.retire(reason: .viewRemoved).terminal, .cancelled(.viewRemoved))
        let replacement = try session()
        let replacementToken = try begin(replacement)
        XCTAssertNotEqual(removedToken.lifetimeID, replacementToken.lifetimeID)
        XCTAssertEqual(end(replacement, removedToken).refused, .staleToken)
        XCTAssertEqual(replacement.contactsQuiesced(token: removedToken).refused, .staleToken)
        XCTAssertEqual(replacement.phase, .capturing(replacementToken))
        XCTAssertEqual(end(replacement, replacementToken).terminal,
                       .candidate(ActionRef(family: .mobileRootDestination, id: "chat")))
    }

    func testObservedQuiescenceWithoutEndCancelsLostReleaseOnce() throws {
        let session = try session()
        let token = try begin(session)
        XCTAssertEqual(session.contactsQuiesced(token: token).terminal, .cancelled(.lostRelease))
        XCTAssertEqual(session.phase, .idle)
        XCTAssertEqual(session.lastTerminal, .cancelled(.lostRelease))
        XCTAssertNil(session.contactsQuiesced(token: token).terminal)
        XCTAssertEqual(end(session, token).refused, .staleToken)
        let healthy = try begin(session, timestamp: 2)
        XCTAssertEqual(end(session, healthy, time: 3).terminal, .candidate(ActionRef(family: .mobileRootDestination, id: "chat")))
    }

    func testOutsideReleaseCancelsBeforeCallerEligibilityAndPreservesFirstCause() throws {
        let session = try session()
        let token = try begin(session)
        XCTAssertNil(session.move(token: token, sample: sample(24, 0, 0.1), environment: environment()).terminal)
        var eligibilityCalls = 0
        let outside = session.end(token: token, sample: sample(48, 0, 0.2), endedInsidePad: false,
                                  otherPadDirectContactsPresent: false, environment: environment(), eligibility: { _, _ in
            eligibilityCalls += 1
            return nil
        })
        XCTAssertEqual(outside.terminal, .cancelled(.outsideSurface))
        XCTAssertEqual(eligibilityCalls, 0)
        XCTAssertEqual(session.lastTerminal, .cancelled(.outsideSurface))
        assertCleared(session)
        XCTAssertNil(end(session, token).terminal)
        XCTAssertNil(session.retire(reason: .appBackgrounded).terminal)
        XCTAssertEqual(session.lastTerminal, .cancelled(.outsideSurface))
        let healthy = try begin(session, timestamp: 2)
        XCTAssertEqual(end(session, healthy, time: 3).terminal, .candidate(ActionRef(family: .mobileRootDestination, id: "chat")))
    }

    func testNativeCancellationAndRetirementNeverInferOriginalContactEnd() throws {
        let session = try session()
        let token = try begin(session)
        XCTAssertEqual(session.cancel(token: token, reason: .platformCancelled, originalContactEnded: false,
                                       otherPadDirectContactsPresent: false).terminal, .cancelled(.platformCancelled))
        XCTAssertEqual(session.phase, .draining(token, originalContactEnded: false))
        XCTAssertNil(session.retire(reason: .viewRemoved).terminal)
        XCTAssertNil(session.cancel(token: token, reason: .escape, originalContactEnded: false,
                                     otherPadDirectContactsPresent: false).terminal)
        XCTAssertEqual(session.phase, .draining(token, originalContactEnded: false))
        XCTAssertEqual(session.lastTerminal, .cancelled(.platformCancelled))
        XCTAssertNil(session.cancel(token: token, reason: .escape, originalContactEnded: true,
                                     otherPadDirectContactsPresent: false).terminal)
        XCTAssertEqual(session.phase, .idle)
        assertCleared(session)
    }

    func testInvalidAndBackwardsSamplesUseTheSharedFirstReason() throws {
        let invalidOrigin = try session()
        let initial = invalidOrigin.begin(contactID: 1, kind: .directTouch, sample: sample(.nan, 0, 0),
                                           beganInsidePad: true, environment: environment())
        let invalidToken = try XCTUnwrap(initial.startedToken)
        XCTAssertEqual(initial.terminal, .rejected(.invalidCoordinates))
        XCTAssertNil(invalidOrigin.retire(reason: .appBackgrounded).terminal)
        XCTAssertNil(end(invalidOrigin, invalidToken).terminal)
        XCTAssertEqual(invalidOrigin.lastTerminal, .rejected(.invalidCoordinates))
        assertCleared(invalidOrigin)
        for timestamp in [Double.nan, -.infinity] {
            let invalidTime = try session()
            let token = try begin(invalidTime)
            XCTAssertEqual(invalidTime.advanceClock(token: token, to: timestamp, environment: environment()).terminal,
                           .rejected(.invalidTimestamp))
            XCTAssertNil(end(invalidTime, token).terminal)
        }
        let backwards = try session()
        let backwardsToken = try begin(backwards)
        XCTAssertNil(backwards.advanceClock(token: backwardsToken, to: 2, environment: environment()).terminal)
        XCTAssertEqual(backwards.move(token: backwardsToken, sample: sample(24, 0, 1), environment: environment()).terminal,
                       .rejected(.outOfOrderTimestamp))
        XCTAssertNil(end(backwards, backwardsToken, time: 3).terminal)
        let invalidEnd = try session()
        let endToken = try begin(invalidEnd)
        XCTAssertEqual(end(invalidEnd, endToken, x: .infinity).terminal, .rejected(.invalidCoordinates))
        XCTAssertEqual(invalidEnd.phase, .idle)
    }

    func testClosedStandardEligibilityAndCallerRefusalStayUnavailable() throws {
        let right = GestureInput(platform: .iOS, surface: .shortcutPad,
                                 pattern: .stroke(try GestureStroke(directions: [.right])))
        let chat = ActionRef(family: .mobileRootDestination, id: "chat")
        XCTAssertNil(MobileGestureShortcutSession.standardUnavailableReason(input: right, action: chat, platform: .iOS))
        for action in [ActionRef(family: .keyboardAction, id: "chat"),
                       ActionRef(family: .keyboardCommand, id: "chat"),
                       ActionRef(family: .mobileRootDestination, id: "approvals"),
                       ActionRef(family: .mobileRootDestination, id: "unknown")] {
            XCTAssertEqual(MobileGestureShortcutSession.standardUnavailableReason(input: right, action: action, platform: .iOS),
                           .unknownAction)
        }
        let wrongSurface = GestureInput(platform: .iOS, surface: .paneChrome, pattern: right.pattern)
        XCTAssertEqual(MobileGestureShortcutSession.standardUnavailableReason(input: wrongSurface, action: chat, platform: .iOS),
                       .unsupportedSurface)
        XCTAssertEqual(MobileGestureShortcutSession.standardUnavailableReason(input: right, action: chat, platform: .iPadOS),
                       .unsupportedPlatform)
        let tap = GestureInput(platform: .iOS, surface: .shortcutPad, pattern: .tap(.single))
        XCTAssertEqual(MobileGestureShortcutSession.standardUnavailableReason(input: tap, action: chat, platform: .iOS), .unknownAction)
        let session = try session()
        let token = try begin(session)
        var calls = 0
        let refused = session.end(token: token, sample: sample(24, 0, 1), endedInsidePad: true,
                                  otherPadDirectContactsPresent: false, environment: environment(), eligibility: { input, action in
            calls += 1
            XCTAssertEqual(input, right)
            XCTAssertEqual(action, chat)
            return .actionUnavailable
        })
        XCTAssertEqual(refused.terminal, .unavailable(.actionUnavailable))
        XCTAssertEqual(calls, 1)
        assertCleared(session)
    }

    func testOtherContactsObservedAtEndSuppressOtherwiseHealthyCandidate() throws {
        let session = try session()
        let token = try begin(session)
        XCTAssertEqual(end(session, token, others: true).terminal, .cancelled(.additionalTouch))
        XCTAssertEqual(session.phase, .draining(token, originalContactEnded: true))
        assertCleared(session)
        XCTAssertNil(session.contactsQuiesced(token: token).terminal)
        let healthy = try begin(session, timestamp: 2)
        XCTAssertEqual(end(session, healthy, time: 3).terminal, .candidate(ActionRef(family: .mobileRootDestination, id: "chat")))
    }

    func testSharedTraceBoundDoesNotBecomeUnboundedSessionHistory() throws {
        let session = try session()
        let token = try begin(session)
        for index in 1...600 {
            XCTAssertNil(session.move(token: token, sample: sample(Double(index), 0, Double(index) / 1000),
                                       environment: environment()).terminal)
            XCTAssertLessThanOrEqual(session.visualPoints.count, 256)
        }
        XCTAssertEqual(session.directions, [.right])
        XCTAssertEqual(end(session, token, x: 600, time: 1).terminal,
                       .candidate(ActionRef(family: .mobileRootDestination, id: "chat")))
        assertCleared(session)
    }

#if canImport(UIKit)
    func testHostedProductionEndAdapterInteriorReleaseDeliversChatOnce() throws {
        let session = try session()
        let env = environment()
        let down = session.begin(contactID: 1, kind: .directTouch, sample: sample(100, 100, 0),
                                  beganInsidePad: true, environment: env)
        let token = try XCTUnwrap(down.startedToken)
        XCTAssertNil(session.move(token: token, sample: sample(150, 100, 0.1), environment: env).terminal)
        var actions: [ActionRef] = []
        let adapter = MobileGestureShortcutPadInputAdapter(session: session, environment: { env }, eligibility: { _, _ in nil },
                                                           onAction: { actions.append($0); return true },
                                                           currentBounds: { CGRect(x: 0, y: 0, width: 200, height: 200) })
        let event = adapter.processEnd(token: token, nativePoint: CGPoint(x: 170, y: 100), timestamp: 0.2,
                                       otherPadDirectContactsPresent: false)
        let expected = ActionRef(family: .mobileRootDestination, id: "chat")
        XCTAssertEqual(event.terminal, .candidate(expected))
        XCTAssertEqual(actions, [expected])
        XCTAssertNil(adapter.processEnd(token: token, nativePoint: CGPoint(x: 170, y: 100), timestamp: 0.3,
                                         otherPadDirectContactsPresent: false).terminal)
        XCTAssertEqual(actions, [expected])
        assertCleared(session)
    }

    func testHostedProductionEndAdapterExteriorReleaseCancelsBeforeDispatch() throws {
        let session = try session()
        let env = environment()
        let down = session.begin(contactID: 1, kind: .directTouch, sample: sample(100, 100, 0),
                                  beganInsidePad: true, environment: env)
        let token = try XCTUnwrap(down.startedToken)
        XCTAssertNil(session.move(token: token, sample: sample(150, 100, 0.1), environment: env).terminal)
        var actions: [ActionRef] = []
        var eligibilityCalls = 0
        let adapter = MobileGestureShortcutPadInputAdapter(session: session, environment: { env }, eligibility: { _, _ in
            eligibilityCalls += 1
            return nil
        }, onAction: { actions.append($0); return true }, currentBounds: { CGRect(x: 0, y: 0, width: 200, height: 200) })
        let event = adapter.processEnd(token: token, nativePoint: CGPoint(x: 210, y: 100), timestamp: 0.2,
                                       otherPadDirectContactsPresent: false)
        XCTAssertEqual(event.terminal, .cancelled(.outsideSurface))
        XCTAssertEqual(session.lastTerminal, .cancelled(.outsideSurface))
        XCTAssertEqual(eligibilityCalls, 0)
        XCTAssertTrue(actions.isEmpty)
        XCTAssertNil(adapter.processEnd(token: token, nativePoint: CGPoint(x: 170, y: 100), timestamp: 0.3,
                                         otherPadDirectContactsPresent: false).terminal)
        XCTAssertTrue(actions.isEmpty)
        assertCleared(session)
    }
#endif
}
