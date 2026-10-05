import XCTest
import GestureContract

final class GestureBindingResolverTests: XCTestCase {
    private struct EligibilityCall: Equatable {
        let input: GestureInput
        let action: ActionRef
    }

    private let defaultAction = ActionRef(family: .keyboardAction, id: "default-action")
    private let overrideAction = ActionRef(family: .keyboardCommand, id: "override-command")

    private func input(_ pattern: GesturePattern = .button(.middle),
                       platform: GesturePlatform = .macOS,
                       surface: GestureSurface = .paneChrome) -> GestureInput {
        GestureInput(platform: platform, surface: surface, pattern: pattern)
    }

    private func context(bindingRevision: UInt64) -> InvocationContext {
        InvocationContext(windowID: "origin-window", viewID: "origin-view", paneID: "origin-pane",
                          projectID: "origin-project", sessionID: "origin-session",
                          contextRevision: 7, bindingRevision: bindingRevision)
    }

    private func assertDuplicate(_ defaults: [GestureBinding], _ overrides: [GestureBinding],
                                 layer: GestureBindingLayer, input: GestureInput,
                                 file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertThrowsError(try GestureBindingResolver(defaults: defaults, overrides: overrides),
                             file: file, line: line) { error in
            XCTAssertEqual(error as? GestureBindingResolverError,
                           .duplicateInput(layer: layer, input: input), file: file, line: line)
        }
    }

    func testUnboundInputSkipsEligibility() throws {
        let bound = input()
        let absent = input(.button(.back))
        let resolver = try GestureBindingResolver(
            defaults: [GestureBinding(input: bound, action: defaultAction)], overrides: []
        )
        var calls = 0
        XCTAssertEqual(resolver.resolve(absent) { _, _ in
            calls += 1
            return .unknownAction
        }, .unbound)
        XCTAssertEqual(calls, 0)
        XCTAssertEqual(resolver.resolve(bound) { _, _ in nil }, .candidate(defaultAction))
    }

    func testDefaultInheritanceKeepsFamiliesPlatformsSurfacesAndPatternsDistinct() throws {
        let patterns: [GesturePattern] = [
            .stroke(try GestureStroke(directions: [.right, .up])),
            .stroke(try GestureStroke(directions: [.up, .right])),
            .button(.middle), .button(.back), .button(.forward),
            .tap(.single), .tap(.double), .tap(.longPress),
            .swipe(.left), .swipe(.right), .swipe(.up), .swipe(.down),
        ]
        var bindings: [GestureBinding] = []
        for platform in GesturePlatform.allCases {
            for surface in GestureSurface.allCases {
                for pattern in patterns {
                    // Unique references make an accidental family-only or
                    // platform/surface-free lookup observable.
                    let action = ActionRef(family: .mobileRootDestination, id: "reference-\(bindings.count)")
                    bindings.append(GestureBinding(input: input(pattern, platform: platform, surface: surface),
                                                   action: action))
                }
            }
        }
        XCTAssertEqual(bindings.count, 108)
        XCTAssertEqual(Set(bindings.map(\.input)).count, bindings.count)
        XCTAssertEqual(Set(bindings.map { $0.input.family }), Set(GestureFamily.allCases))
        let resolver = try GestureBindingResolver(defaults: bindings, overrides: [])
        var calls: [EligibilityCall] = []
        for binding in bindings {
            XCTAssertEqual(resolver.resolve(binding.input) { input, action in
                calls.append(EligibilityCall(input: input, action: action))
                return nil
            }, .candidate(binding.action), "\(binding.input)")
        }
        XCTAssertEqual(calls, bindings.map { EligibilityCall(input: $0.input, action: $0.action) })
        let differentStroke = input(.stroke(try GestureStroke(directions: [.right])))
        XCTAssertEqual(resolver.resolve(differentStroke) { _, _ in
            XCTFail("An absent complete stroke must not use a longer stroke's binding")
            return nil
        }, .unbound)
    }

    func testOverrideReplacesOnlyItsFullKey() throws {
        let selected = input(.tap(.double), platform: .iPadOS, surface: .shortcutPad)
        let nearby = [
            input(.tap(.double), platform: .iOS, surface: .shortcutPad),
            input(.tap(.double), platform: .iPadOS, surface: .transcriptPadding),
            input(.tap(.single), platform: .iPadOS, surface: .shortcutPad),
            input(.button(.middle), platform: .iPadOS, surface: .shortcutPad),
        ]
        let defaults = ([selected] + nearby).enumerated().map { index, key in
            GestureBinding(input: key, action: ActionRef(family: .keyboardAction, id: "default-\(index)"))
        }
        let resolver = try GestureBindingResolver(
            defaults: defaults, overrides: [GestureBinding(input: selected, action: overrideAction)]
        )
        var calls: [EligibilityCall] = []
        XCTAssertEqual(resolver.resolve(selected) { key, action in
            calls.append(EligibilityCall(input: key, action: action))
            return nil
        }, .candidate(overrideAction))
        XCTAssertEqual(calls, [EligibilityCall(input: selected, action: overrideAction)])
        for binding in defaults.dropFirst() {
            XCTAssertEqual(resolver.resolve(binding.input) { _, _ in nil }, .candidate(binding.action))
        }
    }

    func testRemovingOverrideRestoresDefaultAndRemovingBothUnbinds() throws {
        let key = input()
        let inherited = GestureBinding(input: key, action: defaultAction)
        let disabled = GestureBinding(input: key, action: overrideAction, disabled: true)
        let suppressed = try GestureBindingResolver(defaults: [inherited], overrides: [disabled])
        XCTAssertEqual(suppressed.resolve(key) { _, _ in nil }, .unavailable(.disabledBinding))

        // Reset is a new immutable snapshot without the override; it neither
        // erases the default nor leaves the disabled decision behind.
        let reset = try GestureBindingResolver(defaults: [inherited], overrides: [])
        XCTAssertEqual(reset.resolve(key) { _, _ in nil }, .candidate(defaultAction))
        let removed = try GestureBindingResolver(defaults: [], overrides: [])
        XCTAssertEqual(removed.resolve(key) { _, _ in
            XCTFail("Removing both layers must leave no action to check")
            return nil
        }, .unbound)
        XCTAssertEqual(suppressed.resolve(key) { _, _ in nil }, .unavailable(.disabledBinding))
    }

    func testDisabledOverrideSuppressesEligibleDefaultAndSkipsEligibility() throws {
        let key = input(.swipe(.left))
        let resolver = try GestureBindingResolver(
            defaults: [GestureBinding(input: key, action: defaultAction)],
            overrides: [GestureBinding(input: key, action: overrideAction, disabled: true)]
        )
        var calls = 0
        XCTAssertEqual(resolver.resolve(key) { _, _ in
            calls += 1
            return nil
        }, .unavailable(.disabledBinding))
        XCTAssertEqual(calls, 0)
        let inherited = try GestureBindingResolver(
            defaults: [GestureBinding(input: key, action: defaultAction)], overrides: []
        )
        XCTAssertEqual(inherited.resolve(key) { _, _ in nil }, .candidate(defaultAction))
    }

    func testDisabledDefaultSkipsEligibilityAndEnabledOverrideCanReplaceIt() throws {
        let key = input(.tap(.longPress))
        let disabled = GestureBinding(input: key, action: defaultAction, disabled: true)
        let resolver = try GestureBindingResolver(defaults: [disabled], overrides: [])
        var calls = 0
        XCTAssertEqual(resolver.resolve(key) { _, _ in
            calls += 1
            return .unknownAction
        }, .unavailable(.disabledBinding))
        XCTAssertEqual(calls, 0)
        let replaced = try GestureBindingResolver(
            defaults: [disabled], overrides: [GestureBinding(input: key, action: overrideAction)]
        )
        XCTAssertEqual(replaced.resolve(key) { _, _ in nil }, .candidate(overrideAction))
    }

    func testIneligibleOverrideReturnsExactReasonWithoutDefaultResurrection() throws {
        let key = input(.button(.forward), platform: .iOS, surface: .transcriptPadding)
        let reasons: [GestureUnavailableReason] = [
            .unknownAction, .unsupportedPlatform, .unsupportedSurface,
            .actionUnavailable, .projectRequired, .noNativeMenu,
        ]
        let resolver = try GestureBindingResolver(
            defaults: [GestureBinding(input: key, action: defaultAction)],
            overrides: [GestureBinding(input: key, action: overrideAction)]
        )
        for reason in reasons {
            var calls: [EligibilityCall] = []
            XCTAssertEqual(resolver.resolve(key) { input, action in
                calls.append(EligibilityCall(input: input, action: action))
                // The inherited action is intentionally eligible: a resolver
                // that falls back after refusal would return a candidate.
                return action == self.overrideAction ? reason : nil
            }, .unavailable(reason))
            XCTAssertEqual(calls, [EligibilityCall(input: key, action: overrideAction)])
        }
        XCTAssertEqual(resolver.resolve(key) { _, _ in nil }, .candidate(overrideAction),
                       "Eligibility belongs to each call, not a cached rejection")
        let inherited = try GestureBindingResolver(
            defaults: [GestureBinding(input: key, action: defaultAction)], overrides: []
        )
        XCTAssertEqual(inherited.resolve(key) { _, _ in nil }, .candidate(defaultAction))
    }

    func testDuplicateDefaultsRejectIdenticalAndConflictingBindings() {
        let key = input()
        let first = GestureBinding(input: key, action: defaultAction)
        assertDuplicate([first, first], [], layer: .defaults, input: key)
        assertDuplicate([first, GestureBinding(input: key, action: overrideAction)], [],
                        layer: .defaults, input: key)
        assertDuplicate([first, GestureBinding(input: key, action: defaultAction, disabled: true)], [],
                        layer: .defaults, input: key)
    }

    func testDuplicateOverridesRejectIdenticalAndConflictingBindings() {
        let key = input(.swipe(.down))
        let first = GestureBinding(input: key, action: overrideAction)
        assertDuplicate([], [first, first], layer: .overrides, input: key)
        assertDuplicate([], [first, GestureBinding(input: key, action: defaultAction)],
                        layer: .overrides, input: key)
        assertDuplicate([], [first, GestureBinding(input: key, action: overrideAction, disabled: true)],
                        layer: .overrides, input: key)
    }

    func testLayerOverlapAndSameActionOnMultipleInputsAreValid() throws {
        let selected = input()
        let second = input(.button(.back))
        let sameIDOtherFamily = ActionRef(family: .keyboardCommand, id: defaultAction.id)
        let resolver = try GestureBindingResolver(
            defaults: [GestureBinding(input: selected, action: defaultAction),
                       GestureBinding(input: second, action: defaultAction)],
            overrides: [GestureBinding(input: selected, action: sameIDOtherFamily)]
        )
        XCTAssertEqual(resolver.resolve(selected) { _, _ in nil }, .candidate(sameIDOtherFamily))
        XCTAssertEqual(resolver.resolve(second) { _, _ in nil }, .candidate(defaultAction))
        let additional = input(.swipe(.right), platform: .iPadOS, surface: .shortcutPad)
        let shared = try GestureBindingResolver(
            defaults: [], overrides: [GestureBinding(input: selected, action: overrideAction),
                                      GestureBinding(input: additional, action: overrideAction)]
        )
        for key in [selected, additional] {
            XCTAssertEqual(shared.resolve(key) { _, _ in nil }, .candidate(overrideAction))
        }
    }

    func testRecognizerEmittedStrokeResolvesWithMatchingBindingRevision() throws {
        let origin = context(bindingRevision: 3)
        let key = input(.stroke(try GestureStroke(directions: [.right, .up])))
        let resolver = try GestureBindingResolver(
            defaults: [GestureBinding(input: key, action: defaultAction)],
            overrides: [GestureBinding(input: key, action: overrideAction)]
        )
        var capture = DirectionalGestureRecognizer(configuration: .desktopHypothesis, context: origin,
                                                   platform: .macOS, surface: .paneChrome,
                                                   origin: GestureSample(x: 0, y: 0, timestamp: 0))
        capture.append(GestureSample(x: 18, y: 0, timestamp: 1))
        let released = try XCTUnwrap(capture.release(GestureSample(x: 18, y: 18, timestamp: 2),
                                                   currentContext: context(bindingRevision: 3)))
        XCTAssertEqual(released.context, origin)
        XCTAssertEqual(released.result, .recognized(key))
        guard case .recognized(let emittedInput) = released.result else {
            return XCTFail("Matching binding revision must release the complete stroke")
        }
        var calls: [EligibilityCall] = []
        XCTAssertEqual(resolver.resolve(emittedInput) { input, action in
            calls.append(EligibilityCall(input: input, action: action))
            return nil
        }, .candidate(overrideAction))
        XCTAssertEqual(calls, [EligibilityCall(input: key, action: overrideAction)])
        XCTAssertNil(capture.release(GestureSample(x: 18, y: 18, timestamp: 3), currentContext: origin))
    }

    func testBindingRevisionChangeCancelsBeforeStrokeCanReachResolver() throws {
        let origin = context(bindingRevision: 3)
        let key = input(.stroke(try GestureStroke(directions: [.right, .up])))
        let resolver = try GestureBindingResolver(
            defaults: [GestureBinding(input: key, action: defaultAction)],
            overrides: [GestureBinding(input: key, action: overrideAction)]
        )
        var capture = DirectionalGestureRecognizer(configuration: .desktopHypothesis, context: origin,
                                                   platform: .macOS, surface: .paneChrome,
                                                   origin: GestureSample(x: 0, y: 0, timestamp: 0))
        capture.append(GestureSample(x: 18, y: 0, timestamp: 1))
        capture.append(GestureSample(x: 18, y: 18, timestamp: 2))
        let released = try XCTUnwrap(capture.release(GestureSample(x: 18, y: 18, timestamp: 3),
                                                   currentContext: context(bindingRevision: 4)))
        XCTAssertEqual(released.context, origin)
        XCTAssertEqual(released.result, .cancelled(.bindingsChanged))
        var calls = 0
        if case .recognized(let emittedInput) = released.result {
            _ = resolver.resolve(emittedInput) { _, _ in
                calls += 1
                return nil
            }
        }
        XCTAssertEqual(calls, 0)
        XCTAssertNil(capture.release(GestureSample(x: 18, y: 18, timestamp: 4), currentContext: origin))
        XCTAssertEqual(resolver.resolve(key) { _, _ in nil }, .candidate(overrideAction),
                       "Cancellation must be distinguished from an absent or ineligible binding")
    }
}
