import GestureContract
import XCTest

/// Public shared-module decisions only. The fixture allowlist below does not
/// certify mobile capture, device delivery, navigation, or family activation.
final class MobileGestureBindingResolverTests: XCTestCase {
    private let mobilePlatforms: [GesturePlatform] = [.iOS, .iPadOS]
    private let mobileRootIDs: Set<String> = ["status", "chat", "fleet", "roadmap"]

    func testEveryMobileFamilyRequiresTheCallersExactRootAllowlist() throws {
        let patterns = try mobilePatterns()
        let actions = ["status", "chat", "fleet", "roadmap"].map(rootAction)
        let bindings = mobilePlatforms.flatMap { platform in
            zip(patterns, actions).map { pattern, action in
                GestureBinding(input: input(platform, pattern), action: action)
            }
        }
        let resolver = try GestureBindingResolver(defaults: bindings, overrides: [])

        XCTAssertEqual(Set(bindings.map(\.input.family)), Set(GestureFamily.allCases))
        for binding in bindings {
            var calls = 0
            let resolution = resolver.resolve(binding.input) { proposedInput, proposedAction in
                calls += 1
                XCTAssertEqual(proposedInput, binding.input)
                XCTAssertEqual(proposedAction, binding.action)
                return mobileEligibility(proposedInput, proposedAction)
            }
            XCTAssertEqual(resolution, .candidate(binding.action))
            XCTAssertEqual(calls, 1)
            XCTAssertEqual(resolver.resolve(binding.input) { _, _ in .actionUnavailable },
                           .unavailable(.actionUnavailable),
                           "A stored root ID cannot bypass the caller's current availability")
        }
    }

    func testMobileOwnershipHasNoPlatformOrSurfaceFallback() throws {
        for platform in mobilePlatforms {
            for pattern in try mobilePatterns() {
                let ownedInput = input(platform, pattern)
                let action = rootAction("status")
                let resolver = try GestureBindingResolver(
                    defaults: [GestureBinding(input: ownedInput, action: action)], overrides: []
                )
                XCTAssertEqual(resolver.resolve(ownedInput, eligibility: mobileEligibility), .candidate(action))

                let otherPlatforms = GesturePlatform.allCases.filter { $0 != platform }
                let otherSurfaces = GestureSurface.allCases.filter { $0 != .shortcutPad }
                let foreignInputs = otherPlatforms.map { input($0, pattern) }
                    + otherSurfaces.map { GestureInput(platform: platform, surface: $0, pattern: pattern) }
                for foreignInput in foreignInputs {
                    XCTAssertEqual(resolver.resolve(foreignInput) { _, _ in
                        XCTFail("An unowned key must not reach action eligibility")
                        return nil
                    }, .unbound)
                }
            }
        }
    }

    func testDesktopAndUnknownOverridesCannotInferMobileEquivalents() throws {
        let controls: [(ActionRef, GestureUnavailableReason)] = [
            (ActionRef(family: .keyboardAction, id: "commandPalette"), .unsupportedPlatform),
            (ActionRef(family: .keyboardCommand, id: "nextTab"), .unsupportedPlatform),
            (ActionRef(family: .keyboardAction, id: "status"), .unsupportedPlatform),
            (ActionRef(family: .keyboardCommand, id: "status"), .unsupportedPlatform),
            (rootAction("Status"), .unknownAction),
            (rootAction("futureDestination"), .unknownAction),
        ]
        for platform in mobilePlatforms {
            for pattern in try mobilePatterns() {
                let key = input(platform, pattern)
                let defaultAction = rootAction("status")
                let defaultBinding = GestureBinding(input: key, action: defaultAction)
                let inherited = try GestureBindingResolver(defaults: [defaultBinding], overrides: [])
                XCTAssertEqual(inherited.resolve(key, eligibility: mobileEligibility), .candidate(defaultAction))

                for (overrideAction, reason) in controls {
                    let resolver = try GestureBindingResolver(
                        defaults: [defaultBinding],
                        overrides: [GestureBinding(input: key, action: overrideAction)]
                    )
                    var actionsChecked: [ActionRef] = []
                    XCTAssertEqual(resolver.resolve(key) { proposedInput, proposedAction in
                        XCTAssertEqual(proposedInput, key)
                        actionsChecked.append(proposedAction)
                        return mobileEligibility(proposedInput, proposedAction)
                    }, .unavailable(reason))
                    XCTAssertEqual(actionsChecked, [overrideAction],
                                   "An inactive override must suppress rather than resurrect its default")
                }
            }
        }
    }

    func testExplicitMobileDisableSuppressesDefaultUntilReset() throws {
        for platform in mobilePlatforms {
            for pattern in try mobilePatterns() {
                let key = input(platform, pattern)
                let defaultBinding = GestureBinding(input: key, action: rootAction("status"))
                let customBinding = GestureBinding(input: key, action: rootAction("chat"))
                let custom = try GestureBindingResolver(defaults: [defaultBinding], overrides: [customBinding])
                XCTAssertEqual(custom.resolve(key, eligibility: mobileEligibility), .candidate(customBinding.action))

                let disabled = try GestureBindingResolver(
                    defaults: [defaultBinding],
                    overrides: [GestureBinding(input: key, action: customBinding.action, disabled: true)]
                )
                XCTAssertEqual(disabled.resolve(key) { _, _ in
                    XCTFail("An explicit disabled marker must not reach action eligibility")
                    return nil
                }, .unavailable(.disabledBinding))

                let reset = try GestureBindingResolver(defaults: [defaultBinding], overrides: [])
                XCTAssertEqual(reset.resolve(key, eligibility: mobileEligibility), .candidate(defaultBinding.action))
                XCTAssertEqual(disabled.resolve(key, eligibility: mobileEligibility), .unavailable(.disabledBinding),
                               "Constructing a reset snapshot must not mutate the older disabled snapshot")
            }
        }
    }

    func testPublicMobileResolverRejectsDuplicateOwnersWithinEachLayer() throws {
        for platform in mobilePlatforms {
            let key = input(platform, .tap(.single))
            let first = GestureBinding(input: key, action: rootAction("status"))
            let second = GestureBinding(input: key, action: rootAction("chat"), disabled: true)
            XCTAssertThrowsError(try GestureBindingResolver(defaults: [first, second], overrides: [])) {
                XCTAssertEqual($0 as? GestureBindingResolverError, .duplicateInput(layer: .defaults, input: key))
            }
            XCTAssertThrowsError(try GestureBindingResolver(defaults: [first], overrides: [first, second])) {
                XCTAssertEqual($0 as? GestureBindingResolverError, .duplicateInput(layer: .overrides, input: key))
            }
        }
    }

    func testRecognizedMobileStrokeUsesThePublicResolverWithoutAProject() throws {
        for platform in mobilePlatforms {
            let context = InvocationContext(viewID: "shortcut-pad", contextRevision: 1, bindingRevision: 4)
            var capture = DirectionalGestureRecognizer(
                configuration: try GestureRecognitionConfiguration(segmentThreshold: 24, maximumDuration: 5),
                context: context, platform: platform, surface: .shortcutPad,
                origin: GestureSample(x: 0, y: 0, timestamp: 0, convention: .yDown)
            )
            let expectedInput = input(platform, .stroke(try GestureStroke(directions: [.up])))
            let resolver = try GestureBindingResolver(
                defaults: [GestureBinding(input: expectedInput, action: rootAction("fleet"))], overrides: []
            )
            let release = try XCTUnwrap(capture.release(
                GestureSample(x: 0, y: -24, timestamp: 1, convention: .yDown), currentContext: context
            ))
            guard case .recognized(let recognizedInput) = release.result else {
                return XCTFail("The shared recognizer must emit a typed mobile binding key")
            }
            XCTAssertEqual(recognizedInput, expectedInput)
            XCTAssertNil(release.context.projectID)
            XCTAssertNil(release.context.sessionID)
            XCTAssertEqual(resolver.resolve(recognizedInput, eligibility: mobileEligibility),
                           .candidate(rootAction("fleet")))
        }
    }

    private func mobilePatterns() throws -> [GesturePattern] {
        [.stroke(try GestureStroke(directions: [.up])), .button(.back), .tap(.longPress), .swipe(.left)]
    }

    private func input(_ platform: GesturePlatform, _ pattern: GesturePattern) -> GestureInput {
        GestureInput(platform: platform, surface: .shortcutPad, pattern: pattern)
    }

    private func rootAction(_ id: String) -> ActionRef {
        ActionRef(family: .mobileRootDestination, id: id)
    }

    /// This local test policy uses existing mobile destination IDs. It is an
    /// explicit caller decision, not a shipped platform capability registry.
    private func mobileEligibility(_ input: GestureInput, _ action: ActionRef) -> GestureUnavailableReason? {
        guard mobilePlatforms.contains(input.platform) else { return .unsupportedPlatform }
        guard input.surface == .shortcutPad else { return .unsupportedSurface }
        guard action.family == .mobileRootDestination else { return .unsupportedPlatform }
        guard mobileRootIDs.contains(action.id) else { return .unknownAction }
        return nil
    }
}
