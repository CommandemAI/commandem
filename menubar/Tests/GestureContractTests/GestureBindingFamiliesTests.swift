import Foundation
import GestureContract
import XCTest
#if canImport(Darwin)
import Darwin
#elseif canImport(Glibc)
import Glibc
#endif

/// Family-aware aggregate over the single versioned document: per-family +
/// per-platform classification, whole-family disable/reset, duplicate-ownership
/// review, cross-platform inert round trips, and corruption recovery. These
/// prove the reasoning layer only; capture, dispatch, and native arbitration
/// remain later subtasks.
final class GestureBindingFamiliesTests: XCTestCase {
    private typealias Object = [String: Any]

    private func input(platform: GesturePlatform = .macOS, surface: GestureSurface = .paneChrome,
                       pattern: GesturePattern) -> GestureInput {
        GestureInput(platform: platform, surface: surface, pattern: pattern)
    }

    private func binding(_ key: GestureInput, id: String = "unresolved-action",
                         family: ActionRef.Family = .keyboardAction,
                         disabled: Bool = false) -> GestureBinding {
        GestureBinding(input: key, action: ActionRef(family: family, id: id), disabled: disabled)
    }

    private func stroke(_ directions: [GestureDirection]) -> GesturePattern {
        .stroke(try! GestureStroke(directions: directions))
    }

    /// One wire entry object. `patternValue` is a `[String]` for strokes, a
    /// `String` otherwise. An unknown `actionFamily` produces an inert entry.
    private func entry(platform: String = "macOS", surface: String = "paneChrome",
                       patternFamily: String, patternValue: Any,
                       actionFamily: String = "keyboardAction", actionID: String = "id",
                       disabled: Bool = false) -> Object {
        ["input": ["platform": platform, "surface": surface,
                   "pattern": ["family": patternFamily, "value": patternValue]],
         "action": ["family": actionFamily, "id": actionID], "disabled": disabled]
    }

    private func decode(defaults: [Object] = [], overrides: [Object] = []) throws -> GestureConfigurationDocument {
        let object: Object = ["schema_version": 1, "defaults": defaults, "overrides": overrides]
        return try GestureConfigurationCodec.decode(JSONSerialization.data(withJSONObject: object))
    }

    // MARK: - Classification

    func testClassifiesActiveSuppressedForeignAndInertPerFamilyForOnePlatform() throws {
        // directionalStroke: a macOS active default.
        // extraButton: a macOS default suppressed by a disabled override.
        // discreteSwipe: an iPadOS binding (foreign on macOS).
        // customTap: an inert entry (unknown action family), preserved.
        let document = try decode(
            defaults: [
                entry(patternFamily: "directionalStroke", patternValue: ["left", "up"],
                      actionFamily: "keyboardCommand", actionID: "previousTab"),
                entry(patternFamily: "extraButton", patternValue: "middle", actionID: "paste"),
                entry(platform: "iPadOS", surface: "shortcutPad",
                      patternFamily: "discreteSwipe", patternValue: "down",
                      actionFamily: "mobileRootDestination", actionID: "fleet"),
                entry(patternFamily: "customTap", patternValue: "single",
                      actionFamily: "future-action", actionID: "guard"),
            ],
            overrides: [
                entry(patternFamily: "extraButton", patternValue: "middle", actionID: "paste", disabled: true),
            ])
        XCTAssertEqual(document.status, .currentSchema)

        let macOS = GestureBindingFamilies(document: document, platform: .macOS)
        let strokes = macOS.report(for: .directionalStroke)
        XCTAssertEqual(strokes.active.map(\.action.id), ["previousTab"])
        XCTAssertEqual(strokes.preset, .standard)
        let buttons = macOS.report(for: .extraButton)
        XCTAssertTrue(buttons.active.isEmpty)
        XCTAssertEqual(buttons.suppressed.map(\.action.id), ["paste"])
        XCTAssertEqual(buttons.preset, .disabled)
        let swipes = macOS.report(for: .discreteSwipe)
        XCTAssertEqual(swipes.foreign.map(\.input.platform), [.iPadOS])
        XCTAssertTrue(swipes.active.isEmpty)
        XCTAssertEqual(swipes.preset, .empty, "A foreign-only family is not active on this platform")
        let taps = macOS.report(for: .customTap)
        XCTAssertEqual(taps.inert, 1)
        XCTAssertTrue(taps.active.isEmpty)
        XCTAssertEqual(macOS.unattributedInert, 0, "The inert tap has a recognizable input, so it attributes to a family")

        // activeBindings is exactly the this-platform, enabled set a resolver may act on.
        XCTAssertEqual(macOS.activeBindings.map(\.action.id), ["previousTab"])
        XCTAssertEqual(macOS.foreignBindings.map(\.action.id), ["fleet"])
    }

    func testPlatformSwitchFlipsWhichKnownBindingsAreActiveVersusRetainedInactive() throws {
        let document = try GestureConfigurationEditor.create(
            defaults: [
                binding(input(pattern: stroke([.left])), id: "mac-stroke", family: .keyboardCommand),
                binding(input(platform: .iPadOS, surface: .shortcutPad, pattern: .swipe(.down)),
                        id: "pad-swipe", family: .mobileRootDestination),
            ], overrides: [])

        let onMac = GestureBindingFamilies(document: document, platform: .macOS)
        XCTAssertEqual(onMac.activeBindings.map(\.action.id), ["mac-stroke"])
        XCTAssertEqual(onMac.foreignBindings.map(\.action.id), ["pad-swipe"])

        let onPad = GestureBindingFamilies(document: document, platform: .iPadOS)
        XCTAssertEqual(onPad.activeBindings.map(\.action.id), ["pad-swipe"])
        XCTAssertEqual(onPad.foreignBindings.map(\.action.id), ["mac-stroke"])
    }

    func testPresetReportsCustomMixedAndEmpty() throws {
        // custom: a non-disabled override over a default.
        let custom = try GestureConfigurationEditor.create(
            defaults: [binding(input(pattern: .button(.middle)), id: "default")],
            overrides: [binding(input(pattern: .button(.middle)), id: "override", family: .keyboardCommand)])
        XCTAssertEqual(GestureBindingFamilies(document: custom, platform: .macOS)
            .report(for: .extraButton).preset, .custom)

        // mixed: one active input and one suppressed input in the same family.
        let mixed = try GestureConfigurationEditor.create(
            defaults: [
                binding(input(pattern: .button(.middle)), id: "live"),
                binding(input(pattern: .button(.back)), id: "off"),
            ],
            overrides: [binding(input(pattern: .button(.back)), id: "off", disabled: true)])
        XCTAssertEqual(GestureBindingFamilies(document: mixed, platform: .macOS)
            .report(for: .extraButton).preset, .mixed)

        // empty: no entry for a family at all.
        XCTAssertEqual(GestureBindingFamilies(document: mixed, platform: .macOS)
            .report(for: .discreteSwipe).preset, .empty)
    }

    // MARK: - Whole-family operations

    func testDisableFamilySuppressesEveryActiveInputAndLeavesOtherFamiliesUntouched() throws {
        let strokeA = binding(input(pattern: stroke([.left])), id: "stroke-a", family: .keyboardCommand)
        let strokeB = binding(input(surface: .transcriptPadding, pattern: stroke([.right])), id: "stroke-b")
        let button = binding(input(pattern: .button(.middle)), id: "button")
        let document = try GestureConfigurationEditor.create(defaults: [strokeA, strokeB, button], overrides: [])

        let disabled = try GestureBindingFamilies.disable(.directionalStroke, on: .macOS, in: document)
        let families = GestureBindingFamilies(document: disabled, platform: .macOS)
        XCTAssertTrue(families.report(for: .directionalStroke).active.isEmpty)
        XCTAssertEqual(Set(families.report(for: .directionalStroke).suppressed.map(\.action.id)),
                       ["stroke-a", "stroke-b"])
        XCTAssertEqual(families.report(for: .directionalStroke).preset, .disabled)
        // The extraButton family is untouched and still active.
        XCTAssertEqual(families.report(for: .extraButton).active.map(\.action.id), ["button"])
        XCTAssertEqual(families.report(for: .extraButton).preset, .standard)
        // Disable is idempotent.
        let again = try GestureBindingFamilies.disable(.directionalStroke, on: .macOS, in: disabled)
        XCTAssertEqual(again.reexport(), disabled.reexport())
    }

    func testResetFamilyRemovesOnlyItsOwnPlatformOverridesPreservingTheOthers() throws {
        let strokeDefault = binding(input(pattern: stroke([.left])), id: "stroke-default")
        let strokeOverride = binding(input(pattern: stroke([.left])), id: "stroke-custom", family: .keyboardCommand)
        let buttonOverride = binding(input(pattern: .button(.middle)), id: "button-custom")
        let foreignOverride = binding(input(platform: .iPadOS, surface: .shortcutPad, pattern: stroke([.up])),
                                      id: "pad-stroke", family: .mobileRootDestination)
        let document = try GestureConfigurationEditor.create(
            defaults: [strokeDefault],
            overrides: [strokeOverride, buttonOverride, foreignOverride])

        let reset = try GestureBindingFamilies.reset(.directionalStroke, on: .macOS, in: document)
        let families = GestureBindingFamilies(document: reset, platform: .macOS)
        // The macOS stroke override is gone; its inherited default is active again.
        XCTAssertEqual(families.report(for: .directionalStroke).active.map(\.action.id), ["stroke-default"])
        XCTAssertEqual(families.report(for: .directionalStroke).preset, .standard)
        // The button override and the foreign (iPadOS) stroke override are preserved.
        XCTAssertEqual(families.report(for: .extraButton).active.map(\.action.id), ["button-custom"])
        XCTAssertEqual(families.foreignBindings.map(\.action.id), ["pad-stroke"])
        // Resetting a family with no overrides is a byte-faithful no-op.
        XCTAssertEqual(try GestureBindingFamilies.reset(.customTap, on: .macOS, in: reset).reexport(),
                       reset.reexport())
    }

    func testFamilyOperationsRefuseAnInertDocumentWhollyLeavingItUnchanged() throws {
        let document = try decode(defaults: [
            entry(patternFamily: "directionalStroke", patternValue: ["left"],
                  actionFamily: "keyboardCommand", actionID: "good"),
            entry(patternFamily: "customTap", patternValue: "single",
                  actionFamily: "future-action", actionID: "guard"),
        ])
        let before = document.reexport()
        for operation in [
            { try GestureBindingFamilies.disable(.directionalStroke, on: .macOS, in: document) },
            { try GestureBindingFamilies.reset(.directionalStroke, on: .macOS, in: document) },
        ] {
            XCTAssertThrowsError(try operation()) { error in
                XCTAssertEqual(error as? GestureConfigurationEditorError, .inertEntries)
            }
        }
        XCTAssertEqual(document.reexport(), before)
    }

    // MARK: - Duplicate-ownership review

    func testOwnershipConflictsDiscloseOccupiedInputsAndInertReservationsAcrossFamilies() throws {
        let occupiedStroke = input(pattern: stroke([.left]))
        let inertTap = input(pattern: .tap(.single))
        let document = try decode(
            defaults: [
                entry(patternFamily: "directionalStroke", patternValue: ["left"],
                      actionFamily: "keyboardCommand", actionID: "incumbent-stroke"),
                entry(patternFamily: "customTap", patternValue: "single",
                      actionFamily: "future-action", actionID: "guard"), // inert, reserves the tap input
            ],
            overrides: [
                entry(patternFamily: "directionalStroke", patternValue: ["left"],
                      actionFamily: "keyboardCommand", actionID: "incumbent-stroke", disabled: true),
            ])

        let freeButton = binding(input(pattern: .button(.middle)), id: "free")
        let candidates = [
            binding(occupiedStroke, id: "challenger-stroke", family: .keyboardCommand),
            binding(inertTap, id: "challenger-tap"),
            freeButton,
        ]
        let conflicts = GestureBindingFamilies.ownershipConflicts(merging: candidates, into: document)
        XCTAssertEqual(conflicts.count, 2, "The free button is unowned; the stroke and tap are both occupied")

        let strokeConflict = try XCTUnwrap(conflicts.first { $0.input == occupiedStroke })
        XCTAssertEqual(strokeConflict.incumbent?.id, "incumbent-stroke")
        XCTAssertTrue(strokeConflict.incumbentDisabled, "The override wins, and it is disabled")
        XCTAssertEqual(strokeConflict.candidate.id, "challenger-stroke")

        let tapConflict = try XCTUnwrap(conflicts.first { $0.input == inertTap })
        XCTAssertNil(tapConflict.incumbent, "An inert reservation has no readable incumbent action")
        XCTAssertEqual(tapConflict.candidate.id, "challenger-tap")
    }

    // MARK: - Cross-platform inert round trip

    func testForeignEntriesSurviveAFamilyOperationByteFaithfullyAndStayInactive() throws {
        let macStroke = binding(input(pattern: stroke([.left])), id: "mac-stroke", family: .keyboardCommand)
        let padSwipe = binding(input(platform: .iPadOS, surface: .shortcutPad, pattern: .swipe(.down)),
                               id: "pad-swipe", family: .mobileRootDestination)
        let document = try GestureConfigurationEditor.create(defaults: [macStroke], overrides: [padSwipe])

        let disabled = try GestureBindingFamilies.disable(.directionalStroke, on: .macOS, in: document)
        // The foreign iPadOS override entry is byte-identical after the macOS operation.
        let reloaded = try GestureConfigurationCodec.decode(disabled.reexport())
        let survivingForeign = reloaded.overrides.compactMap { entry -> GestureBinding? in
            guard case .binding(let b) = entry, b.input.platform == .iPadOS else { return nil }
            return b
        }
        XCTAssertEqual(survivingForeign, [padSwipe])

        let onMac = GestureBindingFamilies(document: reloaded, platform: .macOS)
        XCTAssertEqual(onMac.foreignBindings.map(\.action.id), ["pad-swipe"])
        XCTAssertTrue(onMac.activeBindings.map(\.action.id).contains("pad-swipe") == false)
        // On its own platform the previously-foreign binding is active.
        XCTAssertEqual(GestureBindingFamilies(document: reloaded, platform: .iPadOS)
            .activeBindings.map(\.action.id), ["pad-swipe"])
    }

    func testOneInertFamilyDoesNotHideOtherFamiliesActiveBindings() throws {
        // The single-document analogue of "one family's bad data does not lose
        // the others": an unreadable (inert) entry is preserved while every other
        // family's bindings remain usable.
        let document = try decode(defaults: [
            entry(patternFamily: "directionalStroke", patternValue: ["left"],
                  actionFamily: "keyboardCommand", actionID: "good-stroke"),
            entry(patternFamily: "extraButton", patternValue: "middle", actionID: "good-button"),
            entry(patternFamily: "customTap", patternValue: "single",
                  actionFamily: "future-action", actionID: "guard"), // inert
        ])
        let families = GestureBindingFamilies(document: document, platform: .macOS)
        XCTAssertEqual(Set(families.activeBindings.map(\.action.id)), ["good-stroke", "good-button"])
        XCTAssertEqual(families.report(for: .customTap).inert, 1)
        XCTAssertTrue(families.report(for: .customTap).active.isEmpty)
    }

    // MARK: - Store round trip

    func testStoreRoundTripOfEveryFamilyThenPerFamilyResetAndReload() throws {
        let directory = try temporaryDirectory()
        defer { try? FileManager.default.removeItem(at: directory) }
        let store = try GestureConfigurationStore(directoryURL: directory)

        let defaults: [GestureBinding] = [
            binding(input(pattern: stroke([.left, .up])), id: "stroke", family: .keyboardCommand),
            binding(input(pattern: .button(.back)), id: "button"),
            binding(input(pattern: .tap(.longPress)), id: "tap"),
            binding(input(platform: .iPadOS, surface: .shortcutPad, pattern: .swipe(.down)),
                    id: "swipe", family: .mobileRootDestination),
        ]
        let overrides = [binding(input(pattern: .button(.back)), id: "button-custom", family: .keyboardCommand)]
        let document = try GestureConfigurationEditor.create(defaults: defaults, overrides: overrides)

        let missing = try store.load()
        let saved = try store.save(document, expectedRevision: missing.revision)
        guard case .document(let persisted) = saved.state else { return XCTFail("Expected a saved document") }

        // All four families survive persistence; the override makes extraButton custom.
        let before = GestureBindingFamilies(document: persisted, platform: .macOS)
        XCTAssertEqual(before.report(for: .directionalStroke).preset, .standard)
        XCTAssertEqual(before.report(for: .extraButton).preset, .custom)
        XCTAssertEqual(before.report(for: .customTap).preset, .standard)
        XCTAssertEqual(before.report(for: .discreteSwipe).foreign.map(\.action.id), ["swipe"])

        // Reset the extraButton family, save, reload, re-classify.
        let reset = try GestureBindingFamilies.reset(.extraButton, on: .macOS, in: persisted)
        let resaved = try store.save(reset, expectedRevision: saved.revision)
        let reloaded = try store.load()
        guard case .document(let current) = reloaded.state else { return XCTFail("Expected a reloaded document") }
        XCTAssertEqual(current.reexport(), resaved.state.documentBytes)
        let after = GestureBindingFamilies(document: current, platform: .macOS)
        XCTAssertEqual(after.report(for: .extraButton).preset, .standard, "Reset returned the button to its default")
        XCTAssertEqual(after.report(for: .extraButton).active.map(\.action.id), ["button"])
        // The other families are unchanged across the round trip.
        XCTAssertEqual(after.report(for: .directionalStroke).active.map(\.action.id), ["stroke"])
        XCTAssertEqual(after.report(for: .discreteSwipe).foreign.map(\.action.id), ["swipe"])
    }

    func testCorruptDocumentQuarantinesAndNeverReenablesAnIndependentStore() throws {
        // Two independent store directories. Corruption of one quarantines it and
        // leaves it with no active bindings; the other loads unaffected. In the
        // committed single-document model this is store-directory granularity.
        let corruptDir = try temporaryDirectory()
        let healthyDir = try temporaryDirectory()
        defer {
            try? FileManager.default.removeItem(at: corruptDir)
            try? FileManager.default.removeItem(at: healthyDir)
        }

        // The healthy store holds a valid all-families document.
        let healthyStore = try GestureConfigurationStore(directoryURL: healthyDir)
        let document = try GestureConfigurationEditor.create(
            defaults: [binding(input(pattern: stroke([.left])), id: "live", family: .keyboardCommand)],
            overrides: [])
        _ = try healthyStore.save(document, expectedRevision: healthyStore.load().revision)

        // The corrupt store gets bytes the codec rejects.
        try write(Data("{ not json".utf8), to: corruptDir.appendingPathComponent(GestureConfigurationStore.fileName))
        let corruptStore = try GestureConfigurationStore(directoryURL: corruptDir)
        let recovered = try corruptStore.load()
        guard case .recoveryRequired = recovered.state else {
            return XCTFail("A corrupt document must become recovery-required, never an active configuration")
        }
        // Standard bindings are not re-enabled: the main file is gone (quarantined).
        XCTAssertFalse(FileManager.default.fileExists(
            atPath: corruptDir.appendingPathComponent(GestureConfigurationStore.fileName).path))

        // The independent healthy store still loads and classifies its families.
        let healthy = try healthyStore.load()
        guard case .document(let persisted) = healthy.state else {
            return XCTFail("The healthy store must be unaffected by the other's corruption")
        }
        XCTAssertEqual(GestureBindingFamilies(document: persisted, platform: .macOS)
            .activeBindings.map(\.action.id), ["live"])
    }

    // MARK: - Helpers

    private func temporaryDirectory() throws -> URL {
        let url = FileManager.default.temporaryDirectory
            .appendingPathComponent("gesture-families-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: url, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        return url
    }

    private func write(_ data: Data, to url: URL) throws {
        let descriptor = open(url.path, O_WRONLY | O_CREAT | O_TRUNC | O_CLOEXEC | O_NOFOLLOW, mode_t(0o600))
        guard descriptor >= 0 else { throw CocoaError(.fileWriteUnknown) }
        defer { _ = close(descriptor) }
        try data.withUnsafeBytes { bytes in
            var offset = 0
            while offset < bytes.count {
                #if canImport(Darwin)
                let count = Darwin.write(descriptor, bytes.baseAddress!.advanced(by: offset), bytes.count - offset)
                #elseif canImport(Glibc)
                let count = Glibc.write(descriptor, bytes.baseAddress!.advanced(by: offset), bytes.count - offset)
                #endif
                if count < 0, errno == EINTR { continue }
                guard count > 0 else { throw CocoaError(.fileWriteUnknown) }
                offset += count
            }
        }
    }
}

private extension GestureConfigurationStoreState {
    var documentBytes: Data? {
        if case .document(let document) = self { return document.reexport() }
        return nil
    }
}
