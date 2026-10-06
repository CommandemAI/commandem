import Foundation
import GestureContract
import XCTest
#if canImport(Darwin)
import Darwin
#endif

/// Mobile-platform consumption of the shared family-aware aggregate: the same
/// GestureContract module the desktop uses classifies, toggles whole families,
/// reviews duplicate ownership, keeps foreign-platform bindings inactive, and
/// round-trips through the store. Mobile has no separate binding engine; it
/// reasons over the one versioned document the desktop also owns.
final class MobileGestureBindingFamiliesTests: XCTestCase {
    private func input(platform: GesturePlatform = .iOS, surface: GestureSurface = .shortcutPad,
                       pattern: GesturePattern) -> GestureInput {
        GestureInput(platform: platform, surface: surface, pattern: pattern)
    }

    private func binding(_ key: GestureInput, id: String,
                         family: ActionRef.Family = .mobileRootDestination,
                         disabled: Bool = false) -> GestureBinding {
        GestureBinding(input: key, action: ActionRef(family: family, id: id), disabled: disabled)
    }

    private func swipe(_ direction: GestureDirection) -> GesturePattern { .swipe(direction) }

    func testMobileClassifiesActivePlatformAndRetainsDesktopBindingsInactive() throws {
        let document = try GestureConfigurationEditor.create(
            defaults: [
                binding(input(pattern: swipe(.up)), id: "roadmap"),
                binding(input(pattern: .tap(.single)), id: "status", family: .keyboardAction),
                binding(input(platform: .macOS, surface: .paneChrome,
                              pattern: .stroke(try GestureStroke(directions: [.left]))),
                        id: "mac-stroke", family: .keyboardCommand),
            ], overrides: [])

        let onPhone = GestureBindingFamilies(document: document, platform: .iOS)
        XCTAssertEqual(Set(onPhone.activeBindings.map(\.action.id)), ["roadmap", "status"])
        // The macOS directional stroke is retained but inactive on the phone.
        XCTAssertEqual(onPhone.foreignBindings.map(\.action.id), ["mac-stroke"])
        XCTAssertEqual(onPhone.report(for: .discreteSwipe).preset, .standard)
        XCTAssertEqual(onPhone.report(for: .directionalStroke).foreign.map(\.input.platform), [.macOS])
    }

    func testMobileDisableFamilyTurnsOffASwipeKindWithoutTouchingTaps() throws {
        let document = try GestureConfigurationEditor.create(
            defaults: [
                binding(input(pattern: swipe(.up)), id: "roadmap"),
                binding(input(pattern: swipe(.down)), id: "fleet"),
                binding(input(pattern: .tap(.single)), id: "status", family: .keyboardAction),
            ], overrides: [])
        let disabled = try GestureBindingFamilies.disable(.discreteSwipe, on: .iOS, in: document)
        let families = GestureBindingFamilies(document: disabled, platform: .iOS)
        XCTAssertTrue(families.report(for: .discreteSwipe).active.isEmpty)
        XCTAssertEqual(Set(families.report(for: .discreteSwipe).suppressed.map(\.action.id)), ["roadmap", "fleet"])
        XCTAssertEqual(families.report(for: .customTap).active.map(\.action.id), ["status"])
    }

    func testMobileResetFamilyPreservesOtherFamiliesAndForeignOverrides() throws {
        let swipeDefault = binding(input(pattern: swipe(.up)), id: "roadmap")
        let swipeOverride = binding(input(pattern: swipe(.up)), id: "roadmap-custom")
        let tapOverride = binding(input(pattern: .tap(.single)), id: "status", family: .keyboardAction)
        let macOverride = binding(input(platform: .macOS, surface: .paneChrome, pattern: .button(.middle)),
                                  id: "mac-paste", family: .keyboardCommand)
        let document = try GestureConfigurationEditor.create(
            defaults: [swipeDefault], overrides: [swipeOverride, tapOverride, macOverride])

        let reset = try GestureBindingFamilies.reset(.discreteSwipe, on: .iOS, in: document)
        let families = GestureBindingFamilies(document: reset, platform: .iOS)
        XCTAssertEqual(families.report(for: .discreteSwipe).active.map(\.action.id), ["roadmap"])
        XCTAssertEqual(families.report(for: .customTap).active.map(\.action.id), ["status"])
        XCTAssertEqual(families.foreignBindings.map(\.action.id), ["mac-paste"])
    }

    func testMobileOwnershipConflictDisclosesAnOccupiedSwipeBeforeReplacement() throws {
        let occupied = input(pattern: swipe(.up))
        let document = try GestureConfigurationEditor.create(
            defaults: [binding(occupied, id: "roadmap")], overrides: [])
        let conflicts = GestureBindingFamilies.ownershipConflicts(
            merging: [binding(occupied, id: "challenger"),
                      binding(input(pattern: swipe(.down)), id: "free")],
            into: document)
        XCTAssertEqual(conflicts.count, 1)
        XCTAssertEqual(conflicts.first?.incumbent?.id, "roadmap")
        XCTAssertEqual(conflicts.first?.candidate.id, "challenger")
    }

    func testMobileStoreRoundTripClassifiesAfterReload() throws {
        let directory = FileManager.default.temporaryDirectory
            .appendingPathComponent("mobile-families-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        defer { try? FileManager.default.removeItem(at: directory) }
        let store = try GestureConfigurationStore(directoryURL: directory)
        let document = try GestureConfigurationEditor.create(
            defaults: [binding(input(pattern: swipe(.up)), id: "roadmap"),
                       binding(input(platform: .macOS, surface: .paneChrome, pattern: .button(.back)),
                               id: "mac-button", family: .keyboardCommand)],
            overrides: [])
        _ = try store.save(document, expectedRevision: store.load().revision)
        let reloaded = try store.load()
        guard case .document(let persisted) = reloaded.state else { return XCTFail("Expected a reloaded document") }
        let families = GestureBindingFamilies(document: persisted, platform: .iOS)
        XCTAssertEqual(families.activeBindings.map(\.action.id), ["roadmap"])
        XCTAssertEqual(families.foreignBindings.map(\.action.id), ["mac-button"])
    }
}
