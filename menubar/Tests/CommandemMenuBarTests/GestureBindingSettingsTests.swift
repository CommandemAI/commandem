import Darwin
import Foundation
import GestureContract
import XCTest
@testable import CommandemMenuBar

/// Actual local file operations on private Mac-host fixtures. These controls
/// do not certify capture, runtime action eligibility, devices or power loss.
@MainActor
final class GestureBindingSettingsModelTests: XCTestCase {
    func testConstructionAndRepeatedInspectionDoNotCreateAbsentOwnedState() throws {
        let fixture = try Fixture()
        defer { fixture.remove() }
        try fixture.write(Data("shared-root-canary".utf8), to: fixture.root.appendingPathComponent("canary"))
        let before = try fixture.tree()
        let model = GestureBindingSettingsModel(supportDirectoryURL: fixture.support)
        XCTAssertEqual(model.ownedState, .uninspected)
        XCTAssertNil(model.loadedRevision)
        XCTAssertEqual(try fixture.tree(), before)
        XCTAssertTrue(model.inspectIfNeeded())
        XCTAssertTrue(model.inspectIfNeeded())
        XCTAssertTrue(model.inspect())
        XCTAssertEqual(model.ownedState, .missing)
        XCTAssertNil(model.document)
        XCTAssertNil(model.loadedRevision)
        XCTAssertTrue(model.canCreate)
        XCTAssertFalse(model.canEdit)
        XCTAssertEqual(try fixture.tree(), before)

        let missingAncestor = fixture.root.appendingPathComponent("missing/also-missing", isDirectory: true)
        let refused = GestureBindingSettingsModel(supportDirectoryURL: missingAncestor)
        XCTAssertFalse(refused.inspect())
        XCTAssertFalse(refused.create())
        XCTAssertEqual(refused.notice, .path(.unavailable))
        XCTAssertEqual(try fixture.tree(), before)

        XCTAssertTrue(model.create())
        XCTAssertEqual(try fixture.entry(fixture.support).mode, 0o700)
        XCTAssertEqual(try fixture.entry(fixture.directory).mode, 0o700)
        XCTAssertEqual(try fixture.entry(fixture.root.appendingPathComponent("canary")), before["canary"])
    }

    func testInspectionPreservesValidCorruptAndPreviousRecoveryTreesWithoutLocks() throws {
        let fixture = try Fixture()
        defer { fixture.remove() }
        try fixture.establishOwnedDirectory()
        for bytes in [try allFamilies().reexport(), Data("{not valid json".utf8)] {
            try fixture.write(bytes, to: fixture.main)
            let before = try fixture.tree()
            let model = GestureBindingSettingsModel(supportDirectoryURL: fixture.support)
            XCTAssertTrue(model.inspect())
            if bytes == Data("{not valid json".utf8) {
                XCTAssertEqual(model.ownedState, .invalid(.invalidDocument))
                XCTAssertTrue(model.canRecover)
            } else {
                XCTAssertEqual(model.ownedState, .document)
                XCTAssertEqual(model.exportData(), bytes)
            }
            XCTAssertNil(model.loadedRevision)
            XCTAssertFalse(model.canEdit)
            XCTAssertEqual(try fixture.tree(), before)
            XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.directory.appendingPathComponent(".bindings.lock").path))
            try FileManager.default.removeItem(at: fixture.main)
        }
        try fixture.makeDirectory(fixture.archive)
        try fixture.write(Data("retained-corrupt-archive".utf8), to: fixture.archive.appendingPathComponent("original"))
        let before = try fixture.tree()
        let recovery = GestureBindingSettingsModel(supportDirectoryURL: fixture.support)
        XCTAssertTrue(recovery.inspectIfNeeded())
        XCTAssertEqual(recovery.ownedState, .recoveryPresent)
        XCTAssertNil(recovery.document)
        XCTAssertFalse(recovery.canCreate)
        XCTAssertTrue(recovery.canRecover)
        XCTAssertEqual(try fixture.tree(), before)
    }

    func testExplicitCreatePreservesSharedRootAndRechecksAppearingDocumentsAndArchives() throws {
        let fixture = try Fixture()
        defer { fixture.remove() }
        try fixture.makeDirectory(fixture.support, mode: 0o750)
        let canary = fixture.support.appendingPathComponent("unrelated-state")
        try fixture.write(Data("unrelated-state".utf8), to: canary, mode: 0o640)
        let canaryBefore = try fixture.entry(canary)
        let rootMode = try fixture.entry(fixture.support).mode
        let model = GestureBindingSettingsModel(supportDirectoryURL: fixture.support)
        XCTAssertTrue(model.inspect())
        XCTAssertTrue(model.create())
        XCTAssertEqual(model.notice, .created)
        XCTAssertEqual(model.rows.count, 0)
        XCTAssertNotNil(model.loadedRevision)
        XCTAssertFalse(model.isDirty)
        XCTAssertEqual(try fixture.entry(fixture.directory).mode, 0o700)
        XCTAssertEqual(try fixture.entry(fixture.main).mode, 0o600)
        XCTAssertEqual(try fixture.entry(fixture.support).mode, rootMode)
        XCTAssertEqual(try fixture.entry(canary), canaryBefore)

        try FileManager.default.removeItem(at: fixture.main)
        let staleInspector = GestureBindingSettingsModel(supportDirectoryURL: fixture.support)
        XCTAssertTrue(staleInspector.inspect())
        let appeared = Data(" {\"schema_version\":2,\"future\":true} \n".utf8)
        try fixture.write(appeared, to: fixture.main)
        XCTAssertFalse(staleInspector.create())
        XCTAssertEqual(staleInspector.protection, .futureSchema)
        XCTAssertEqual(try Data(contentsOf: fixture.main), appeared)
        XCTAssertNil(staleInspector.loadedRevision)
        try FileManager.default.removeItem(at: fixture.main)
        try fixture.makeDirectory(fixture.archive)
        try fixture.write(Data("prior-archive".utf8), to: fixture.archive.appendingPathComponent("prior"))
        XCTAssertFalse(staleInspector.create())
        XCTAssertEqual(staleInspector.notice, .recoveryRequired)
        XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.main.path))
    }

    func testProductionDisableSaveReloadAndResetPreserveEveryFamilyMetadata() throws {
        let fixture = try Fixture()
        defer { fixture.remove() }
        try fixture.establishOwnedDirectory()
        let initial = try allFamilies()
        try fixture.write(initial.reexport(), to: fixture.main)
        let model = GestureBindingSettingsModel(supportDirectoryURL: fixture.support)
        XCTAssertTrue(model.loadForEditing())
        let originalRows = model.rows
        XCTAssertEqual(Set(originalRows.compactMap { $0.input?.family }), Set(GestureFamily.allCases))
        XCTAssertEqual(Set(originalRows.compactMap { $0.input?.platform }), Set(GesturePlatform.allCases))
        let input = try XCTUnwrap(originalRows.first { $0.input?.pattern == .button(.middle) }?.input)
        let originalAction = try XCTUnwrap(originalRows.first { $0.input == input }?.action)
        XCTAssertTrue(model.disable(input))
        XCTAssertTrue(model.isDirty)
        XCTAssertTrue(model.save())
        let fresh = GestureBindingSettingsModel(supportDirectoryURL: fixture.support)
        XCTAssertTrue(fresh.loadForEditing())
        let disabled = try XCTUnwrap(fresh.rows.first { $0.layer == .overrides && $0.input == input })
        XCTAssertEqual(disabled.action, originalAction)
        XCTAssertEqual(disabled.disabled, true)
        XCTAssertEqual(resolve(input, in: try XCTUnwrap(fresh.document)), .unavailable(.disabledBinding))
        XCTAssertTrue(fresh.resetOverride(for: input))
        XCTAssertTrue(fresh.save())
        let loaded = try GestureConfigurationFileReader.read(from: fixture.main)
        guard case .document(let reset) = loaded else { return XCTFail("Expected the production saved document") }
        XCTAssertEqual(reset.defaults, initial.defaults)
        XCTAssertEqual(reset.overrides, initial.overrides)
        XCTAssertEqual(resolve(input, in: reset), .candidate(originalAction))
        XCTAssertFalse(fresh.isDirty)
    }

    func testFirstOwnedLoadPreservesImportedWhitespaceAndNavigationKeepsDraftAndToken() throws {
        let fixture = try Fixture()
        defer { fixture.remove() }
        try fixture.establishOwnedDirectory()
        try fixture.write(try GestureConfigurationEditor.create(defaults: [], overrides: []).reexport(), to: fixture.main)
        let imported = fixture.root.appendingPathComponent("import.json")
        let bytes = Data(" \n".utf8) + (try allFamilies().reexport()) + Data("\n  ".utf8)
        try fixture.write(bytes, to: imported)
        let sourceBefore = try fixture.entry(imported)
        let model = GestureBindingSettingsModel(supportDirectoryURL: fixture.support)
        XCTAssertTrue(model.importFile(from: imported))
        XCTAssertFalse(model.canSave)
        XCTAssertNil(model.loadedRevision)
        XCTAssertFalse(model.create())
        XCTAssertEqual(model.notice, .dirtyDraft)
        XCTAssertTrue(model.loadForEditing())
        let token = try XCTUnwrap(model.loadedRevision)
        XCTAssertEqual(model.exportData(), bytes)
        XCTAssertTrue(model.isDirty)
        XCTAssertTrue(model.canSave)
        XCTAssertTrue(model.inspectIfNeeded())
        XCTAssertTrue(model.inspect())
        XCTAssertEqual(model.loadedRevision, token)
        XCTAssertEqual(model.exportData(), bytes)
        XCTAssertTrue(model.save())
        XCTAssertEqual(try Data(contentsOf: fixture.main), bytes)
        XCTAssertEqual(try fixture.entry(imported), sourceBefore)
    }

    func testDirtyReloadImportAndFailedDiscardKeepOriginalPendingDraftUntilExplicitDiscard() throws {
        let fixture = try Fixture()
        defer { fixture.remove() }
        try fixture.establishOwnedDirectory()
        try fixture.write(try allFamilies().reexport(), to: fixture.main)
        let model = GestureBindingSettingsModel(supportDirectoryURL: fixture.support)
        XCTAssertTrue(model.loadForEditing())
        let input = try XCTUnwrap(model.rows.first?.input)
        XCTAssertTrue(model.disable(input))
        let draft = model.exportData()
        let revision = model.loadedRevision
        let replacement = fixture.root.appendingPathComponent("replacement.json")
        try fixture.write(try GestureConfigurationEditor.create(defaults: [], overrides: []).reexport(), to: replacement)
        XCTAssertFalse(model.reload())
        XCTAssertFalse(model.loadForEditing())
        XCTAssertFalse(model.importFile(from: replacement))
        XCTAssertEqual(model.exportData(), draft)
        XCTAssertEqual(model.loadedRevision, revision)
        try fixture.write(Data("{broken".utf8), to: replacement)
        XCTAssertFalse(model.importFile(from: replacement, discardDraft: true))
        XCTAssertEqual(model.notice, .invalidImport(.invalidDocument))
        XCTAssertEqual(model.exportData(), draft)
        XCTAssertEqual(model.loadedRevision, revision)
        XCTAssertTrue(model.reload(discardDraft: true))
        XCTAssertFalse(model.isDirty)
        XCTAssertEqual(model.exportData(), try Data(contentsOf: fixture.main))
    }

    func testOriginalProtectedDocumentsAndProtectedCurrentWithEditableImportRemainWriteRefused() throws {
        let fixtures: [(Data, GestureConfigurationEditorError)] = [
            (Data(" {\"schema_version\":2,\"future\":null} ".utf8), .futureSchema),
            (Data("{\"schema_version\":1,\"defaults\":[],\"overrides\":[],\"opaque\":true}".utf8), .unknownRootFields),
            (Data("{\"schema_version\":1,\"defaults\":[],\"overrides\":[],\"schema_version\":1}".utf8), .duplicateMember),
            (Data("{\"schema_version\":1,\"defaults\":[{\"input\":{\"platform\":\"iOS\",\"surface\":\"shortcutPad\",\"pattern\":{\"family\":\"customTap\",\"value\":\"single\"}},\"action\":{\"family\":\"futureAction\",\"id\":\"opaque\"},\"disabled\":false}],\"overrides\":[]}".utf8), .inertEntries)
        ]
        for (bytes, expected) in fixtures {
            let fixture = try Fixture()
            defer { fixture.remove() }
            try fixture.establishOwnedDirectory()
            try fixture.write(bytes, to: fixture.main)
            let model = GestureBindingSettingsModel(supportDirectoryURL: fixture.support)
            XCTAssertTrue(model.inspect())
            XCTAssertEqual(model.protection, expected)
            XCTAssertEqual(model.exportData(), bytes)
            if expected == .duplicateMember { XCTAssertEqual(model.document?.status, .currentSchema) }
            XCTAssertTrue(model.loadForEditing())
            let afterLoad = try fixture.tree()
            XCTAssertFalse(model.canEdit)
            XCTAssertFalse(model.save())
            XCTAssertFalse(model.resetOverride(for: mobileInput()))
            XCTAssertEqual(try fixture.tree(), afterLoad)
            let imported = fixture.root.appendingPathComponent("known.json")
            try fixture.write(try allFamilies().reexport(), to: imported)
            XCTAssertTrue(model.importFile(from: imported))
            let beforeRefusal = try fixture.tree()
            XCTAssertEqual(model.protection, expected)
            XCTAssertFalse(model.canSave)
            XCTAssertFalse(model.save())
            XCTAssertEqual(model.notice, .protectedDocument(expected))
            XCTAssertEqual(try fixture.tree(), beforeRefusal)
            XCTAssertEqual(try Data(contentsOf: fixture.main), bytes)
            XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.archive.path))

            // Reverse the sides: editable current bytes must not make a
            // protected replacement eligible for saving.
            let known = try allFamilies().reexport()
            try fixture.write(known, to: fixture.main)
            try fixture.write(bytes, to: imported)
            let cleanModel = GestureBindingSettingsModel(supportDirectoryURL: fixture.support)
            XCTAssertTrue(cleanModel.loadForEditing())
            XCTAssertNil(cleanModel.protection)
            XCTAssertTrue(cleanModel.importFile(from: imported))
            let beforeDesiredRefusal = try fixture.tree()
            XCTAssertEqual(cleanModel.protection, expected)
            XCTAssertEqual(cleanModel.exportData(), bytes)
            XCTAssertFalse(cleanModel.save())
            XCTAssertEqual(cleanModel.notice, .protectedDocument(expected))
            XCTAssertEqual(try fixture.tree(), beforeDesiredRefusal)
            XCTAssertEqual(try Data(contentsOf: fixture.main), known)
        }
    }

    func testNoOpValidationDoesNotRemoveAnOccupiedProbeOverrideOrRewriteImportedBytes() throws {
        let fixture = try Fixture()
        defer { fixture.remove() }
        let probeInput = GestureInput(platform: .macOS, surface: .paneChrome,
            pattern: .stroke(try GestureStroke(directions: [.left, .right, .left, .right])))
        let original = try GestureConfigurationEditor.create(defaults: [], overrides: [
            GestureBinding(input: probeInput, action: ActionRef(family: .keyboardAction, id: "probe-canary"), disabled: true)
        ])
        let bytes = Data(" \n".utf8) + original.reexport() + Data("\n".utf8)
        let imported = fixture.root.appendingPathComponent("probe.json")
        try fixture.write(bytes, to: imported)
        let model = GestureBindingSettingsModel(supportDirectoryURL: fixture.support)
        XCTAssertTrue(model.importFile(from: imported))
        XCTAssertNil(model.protection)
        XCTAssertEqual(model.exportData(), bytes)
        XCTAssertEqual(model.document?.overrides, original.overrides)
        XCTAssertTrue(model.loadForEditing())
        XCTAssertEqual(model.exportData(), bytes)
        XCTAssertEqual(model.document?.overrides, original.overrides)
    }

    func testExplicitRecoveryRetainsFullCorruptArchivesAndNeverSeedsMissingRecovery() throws {
        for corrupt in [Data("{broken json".utf8), Data(repeating: 0x61, count: GestureConfigurationCodec.maximumDocumentBytes + 1)] {
            let fixture = try Fixture()
            defer { fixture.remove() }
            try fixture.establishOwnedDirectory()
            try fixture.write(corrupt, to: fixture.main, mode: 0o640)
            let before = try fixture.tree()
            let model = GestureBindingSettingsModel(supportDirectoryURL: fixture.support)
            XCTAssertTrue(model.inspect())
            XCTAssertEqual(try fixture.tree(), before)
            let replacement = fixture.root.appendingPathComponent("repair.json")
            let valid = try allFamilies().reexport()
            try fixture.write(valid, to: replacement)
            XCTAssertTrue(model.importFile(from: replacement))
            XCTAssertTrue(model.recover())
            XCTAssertEqual(model.notice, .recovered)
            XCTAssertEqual(model.exportData(), valid)
            XCTAssertTrue(model.isDirty)
            XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.main.path))
            let archives = try FileManager.default.contentsOfDirectory(at: fixture.archive, includingPropertiesForKeys: nil)
            XCTAssertEqual(archives.count, 1)
            let archive = try XCTUnwrap(archives.first)
            XCTAssertEqual(try Data(contentsOf: archive), corrupt)
            let archivedEntry = try fixture.entry(archive)
            XCTAssertEqual(archivedEntry.mode, 0o640)
            XCTAssertTrue(model.save())
            XCTAssertEqual(try Data(contentsOf: fixture.main), valid)
            XCTAssertEqual(try fixture.entry(archive), archivedEntry)
            try FileManager.default.removeItem(at: fixture.main)
            let repeatModel = GestureBindingSettingsModel(supportDirectoryURL: fixture.support)
            XCTAssertTrue(repeatModel.inspect())
            XCTAssertEqual(repeatModel.ownedState, .recoveryPresent)
            XCTAssertNil(repeatModel.document)
            XCTAssertFalse(repeatModel.create())
            XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.main.path))
            XCTAssertEqual(try fixture.entry(archive), archivedEntry)
        }
    }

    func testExactExternalChangesConflictWithoutRebasingDirtyInspectionOrAutomaticRetry() throws {
        let fixture = try Fixture()
        defer { fixture.remove() }
        try fixture.establishOwnedDirectory()
        let baseline = try allFamilies().reexport()
        try fixture.write(baseline, to: fixture.main)
        let fixedModifiedDate = Date(timeIntervalSince1970: 1_700_000_000)
        try FileManager.default.setAttributes([.modificationDate: fixedModifiedDate], ofItemAtPath: fixture.main.path)
        let baselineEntry = try fixture.entry(fixture.main)
        let model = GestureBindingSettingsModel(supportDirectoryURL: fixture.support)
        XCTAssertTrue(model.loadForEditing())
        XCTAssertTrue(model.disable(try XCTUnwrap(model.rows.first?.input)))
        let pending = model.exportData()
        let token = model.loadedRevision
        let external = Data(String(decoding: baseline, as: UTF8.self).replacingOccurrences(of: "desktop-action", with: "changed-action").utf8)
        XCTAssertEqual(external.count, baseline.count)
        XCTAssertNotEqual(external, baseline)
        try fixture.write(external, to: fixture.main)
        try FileManager.default.setAttributes([.modificationDate: fixedModifiedDate], ofItemAtPath: fixture.main.path)
        let externalBefore = try fixture.entry(fixture.main)
        XCTAssertEqual(externalBefore.modifiedSeconds, baselineEntry.modifiedSeconds)
        XCTAssertEqual(externalBefore.modifiedNanos, baselineEntry.modifiedNanos)
        XCTAssertFalse(model.save())
        XCTAssertEqual(model.notice, .store(.revisionConflict))
        XCTAssertEqual(model.exportData(), pending)
        XCTAssertEqual(model.loadedRevision, token)
        XCTAssertEqual(try fixture.entry(fixture.main), externalBefore)
        XCTAssertTrue(model.inspect())
        XCTAssertEqual(model.loadedRevision, token)
        XCTAssertEqual(model.exportData(), pending)
        XCTAssertFalse(model.canSave)
        XCTAssertFalse(model.save())
        XCTAssertEqual(model.notice, .reviewRequired)
        XCTAssertFalse(model.reload())
        XCTAssertTrue(model.reload(discardDraft: true))
        XCTAssertEqual(model.exportData(), external)
        XCTAssertTrue(model.canEdit)
        XCTAssertTrue(model.disable(try XCTUnwrap(model.rows.first?.input)))
        try fixture.write(Data(" \n".utf8) + external, to: fixture.main)
        let whitespace = try Data(contentsOf: fixture.main)
        XCTAssertFalse(model.save())
        XCTAssertEqual(model.notice, .store(.revisionConflict))
        XCTAssertEqual(try Data(contentsOf: fixture.main), whitespace)
    }

    func testOriginalURLAndSymlinkNonDirectoryAndPermissionRefusalsDoNotRepairPaths() throws {
        let fixture = try Fixture()
        defer { fixture.remove() }
        let encodedPath = fixture.support.path
        let invalids = [
            URL(string: "file://user:password@localhost\(encodedPath)")!,
            URL(string: "file://localhost:99\(encodedPath)")!,
            URL(string: "file://\(encodedPath)?query=1")!,
            URL(string: "file://\(encodedPath)#fragment")!,
            URL(string: "file://\(encodedPath)%00suffix")!
        ]
        let before = try fixture.tree()
        for url in invalids {
            let model = GestureBindingSettingsModel(supportDirectoryURL: url)
            XCTAssertFalse(model.inspect())
            XCTAssertFalse(model.create())
            XCTAssertEqual(model.notice, .path(.invalidURL))
            XCTAssertEqual(try fixture.tree(), before)
        }
        let literal = fixture.root.appendingPathComponent("literal%00", isDirectory: true)
        let literalModel = GestureBindingSettingsModel(supportDirectoryURL: literal)
        XCTAssertTrue(literalModel.inspect())
        XCTAssertTrue(literalModel.create())

        try fixture.makeDirectory(fixture.support)
        try FileManager.default.createSymbolicLink(at: fixture.directory, withDestinationURL: literalModel.directoryURL)
        let symlinkBefore = try fixture.tree()
        let model = GestureBindingSettingsModel(supportDirectoryURL: fixture.support)
        XCTAssertFalse(model.inspect())
        XCTAssertFalse(model.loadForEditing())
        XCTAssertEqual(model.notice, .path(.symlink))
        XCTAssertEqual(try fixture.tree(), symlinkBefore)
        try FileManager.default.removeItem(at: fixture.directory)
        try fixture.write(Data("not-a-directory".utf8), to: fixture.directory)
        let fileBefore = try fixture.tree()
        XCTAssertFalse(model.create())
        XCTAssertEqual(model.notice, .path(.notDirectory))
        XCTAssertEqual(try fixture.tree(), fileBefore)
        try FileManager.default.removeItem(at: fixture.directory)
        try fixture.makeDirectory(fixture.directory)
        try fixture.write(try allFamilies().reexport(), to: fixture.main)
        try FileManager.default.removeItem(at: fixture.main)
        try FileManager.default.createSymbolicLink(at: fixture.main, withDestinationURL: literalModel.directoryURL.appendingPathComponent(GestureConfigurationStore.fileName))
        let finalLinkBefore = try fixture.tree()
        XCTAssertFalse(model.inspect())
        XCTAssertEqual(try fixture.tree(), finalLinkBefore)
        let target = literalModel.directoryURL.appendingPathComponent(GestureConfigurationStore.fileName)
        let targetBefore = try fixture.entry(target)
        XCTAssertFalse(model.loadForEditing())
        // Explicit Load may create its sidecar lock; it cannot follow/repair
        // the final symlink or alter the destination document.
        XCTAssertEqual(try fixture.entry(fixture.main), finalLinkBefore["support/gestures/bindings.json"])
        XCTAssertEqual(try fixture.entry(target), targetBefore)
        XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.archive.path))
        try FileManager.default.removeItem(at: fixture.main)

        XCTAssertNotEqual(geteuid(), 0, "Permission refusal control requires a non-root native test host")
        try fixture.chmod(fixture.directory, 0o000)
        defer { try? fixture.chmod(fixture.directory, 0o700) }
        XCTAssertFalse(FileManager.default.isReadableFile(atPath: fixture.directory.path))
        XCTAssertFalse(model.inspect())
        XCTAssertFalse(model.create())
        XCTAssertEqual(model.notice, .path(.unavailable))
        XCTAssertEqual(try fixture.entry(fixture.directory).mode, 0o000)
    }

    func testExclusiveExportPreservesSourceOwnedAndExistingTargetsIncludingAbsentAliases() throws {
        let fixture = try Fixture()
        defer { fixture.remove() }
        try fixture.establishOwnedDirectory()
        let source = fixture.root.appendingPathComponent("source.json")
        let bytes = Data(" \n".utf8) + (try allFamilies().reexport()) + Data("\n".utf8)
        try fixture.write(bytes, to: source)
        let model = GestureBindingSettingsModel(supportDirectoryURL: fixture.support)
        XCTAssertTrue(model.importFile(from: source))
        let before = try fixture.tree()
        XCTAssertFalse(model.export(to: source))
        XCTAssertFalse(model.export(to: fixture.main))
        XCTAssertEqual(try fixture.tree(), before)
        try FileManager.default.removeItem(at: source)
        let absentBefore = try fixture.tree()
        XCTAssertFalse(model.export(to: source))
        XCTAssertFalse(model.export(to: fixture.root.appendingPathComponent("SOURCE.JSON")))
        XCTAssertFalse(model.export(to: fixture.directory.appendingPathComponent("BINDINGS.JSON")))
        XCTAssertEqual(try fixture.tree(), absentBefore)
        let redundant = URL(string: "file://\(fixture.directory.path)//bindings.json")!
        XCTAssertFalse(model.export(to: redundant))
        XCTAssertEqual(try fixture.tree(), absentBefore)
        let output = fixture.root.appendingPathComponent("export.json")
        XCTAssertTrue(model.export(to: output))
        XCTAssertEqual(try Data(contentsOf: output), bytes)
        XCTAssertEqual(try fixture.entry(output).mode, 0o600)
        let outputBefore = try fixture.entry(output)
        XCTAssertFalse(model.export(to: output))
        XCTAssertEqual(try fixture.entry(output), outputBefore)
        let link = fixture.root.appendingPathComponent("link.json")
        try FileManager.default.createSymbolicLink(at: link, withDestinationURL: output)
        let linkedBefore = try fixture.tree()
        XCTAssertFalse(model.export(to: link))
        XCTAssertEqual(try fixture.tree(), linkedBefore)
    }

    private func mobileInput() -> GestureInput {
        GestureInput(platform: .iOS, surface: .shortcutPad, pattern: .tap(.single))
    }

    private func allFamilies() throws -> GestureConfigurationDocument {
        try GestureConfigurationEditor.create(defaults: [
            GestureBinding(input: GestureInput(platform: .macOS, surface: .paneChrome,
                pattern: .stroke(try GestureStroke(directions: [.right, .up]))),
                action: ActionRef(family: .keyboardAction, id: "desktop-action")),
            GestureBinding(input: GestureInput(platform: .macOS, surface: .transcriptPadding, pattern: .button(.middle)),
                action: ActionRef(family: .keyboardCommand, id: "local-command")),
            GestureBinding(input: mobileInput(), action: ActionRef(family: .mobileRootDestination, id: "missions")),
            GestureBinding(input: GestureInput(platform: .iPadOS, surface: .paneChrome, pattern: .swipe(.left)),
                action: ActionRef(family: .mobileRootDestination, id: "notes"), disabled: true)
        ], overrides: [])
    }

    private func resolve(_ input: GestureInput, in document: GestureConfigurationDocument) -> GestureBindingResolution {
        func bindings(_ entries: [GestureConfigurationEntry]) -> [GestureBinding] {
            entries.compactMap { if case .binding(let binding) = $0 { return binding }; return nil }
        }
        // Caller-owned fixture policy only; no platform/action support inference.
        return try! GestureBindingResolver(defaults: bindings(document.defaults), overrides: bindings(document.overrides))
            .resolve(input, eligibility: { _, _ in nil })
    }

    private struct Entry: Equatable {
        let mode: UInt16
        let modifiedSeconds: Int
        let modifiedNanos: Int
        let bytes: Data?
        let symlink: String?
    }

    private struct Fixture {
        let root: URL
        var support: URL { root.appendingPathComponent("support", isDirectory: true) }
        var directory: URL { support.appendingPathComponent("gestures", isDirectory: true) }
        var main: URL { directory.appendingPathComponent(GestureConfigurationStore.fileName) }
        var archive: URL { directory.appendingPathComponent(GestureConfigurationStore.quarantineDirectoryName, isDirectory: true) }

        init() throws {
            // POSIX canonicalization is explicit trusted fixture setup; Foundation
            // resolvingSymlinksInPath retains a /var alias on this test host.
            let parent = try gestureSettingsTrustedTemporaryDirectory()
            root = parent.appendingPathComponent("gesture-settings-\(UUID().uuidString)", isDirectory: true)
            try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false)
            try chmod(root, 0o700)
        }

        func establishOwnedDirectory() throws { try makeDirectory(support); try makeDirectory(directory) }
        func makeDirectory(_ url: URL, mode: UInt16 = 0o700) throws {
            try FileManager.default.createDirectory(at: url, withIntermediateDirectories: false)
            try chmod(url, mode)
        }
        func write(_ data: Data, to url: URL, mode: UInt16 = 0o600) throws {
            try data.write(to: url)
            try chmod(url, mode)
        }
        func chmod(_ url: URL, _ mode: UInt16) throws {
            guard url.path.withCString({ Darwin.chmod($0, mode_t(mode)) }) == 0 else {
                throw NSError(domain: NSPOSIXErrorDomain, code: Int(errno))
            }
        }
        func remove() { try? FileManager.default.removeItem(at: root) }

        func entry(_ url: URL) throws -> Entry {
            var info = stat()
            guard url.path.withCString({ lstat($0, &info) }) == 0 else {
                throw NSError(domain: NSPOSIXErrorDomain, code: Int(errno))
            }
            let kind = info.st_mode & mode_t(S_IFMT)
            return Entry(mode: UInt16(info.st_mode & 0o777),
                modifiedSeconds: info.st_mtimespec.tv_sec, modifiedNanos: info.st_mtimespec.tv_nsec,
                bytes: kind == mode_t(S_IFREG) ? try Data(contentsOf: url) : nil,
                symlink: kind == mode_t(S_IFLNK) ? try FileManager.default.destinationOfSymbolicLink(atPath: url.path) : nil)
        }
        func tree() throws -> [String: Entry] {
            var entries: [String: Entry] = [:]
            func visit(_ url: URL, relative: String) throws {
                let value = try entry(url)
                entries[relative] = value
                if value.symlink == nil && value.bytes == nil {
                    for child in try FileManager.default.contentsOfDirectory(at: url, includingPropertiesForKeys: nil).sorted(by: { $0.lastPathComponent < $1.lastPathComponent }) {
                        try visit(child, relative: relative == "." ? child.lastPathComponent : relative + "/" + child.lastPathComponent)
                    }
                }
            }
            try visit(root, relative: ".")
            return entries
        }
    }
}

import AppKit
import SwiftUI

/// Actual offscreen Settings controls with explicit private support state.
/// Native field editing and button actions prove application wiring, without
/// claiming physical input, capture activation, or action dispatch.
// ISOLATION: CommandemModel.openSettings writes "commandem.settingsTab" via
// TestPrefsOverride (no injectable `defaults` parameter); SettingsWindowView
// itself reads/writes that same key (and every other Settings preference)
// via @AppStorage, which resolves its store from the SwiftUI environment's
// `\.defaultAppStorage` rather than through TestPrefsOverride -- so
// SettingsHost below ALSO applies `.defaultAppStorage(TestPrefsOverride.
// defaults)` when mounting the view. Together these redirect this whole
// class off the real, shared UserDefaults.standard domain.
@MainActor
final class GestureBindingSettingsHostedTests: XCTestCase {
    private var suiteName: String!
    private var defaults: UserDefaults!

    override func setUp() {
        super.setUp()
        suiteName = "commandem-gesture-settings-hosted-test-\(UUID().uuidString)"
        defaults = ScratchDefaults(suiteName: suiteName)
        TestPrefsOverride.active = defaults
    }

    override func tearDown() {
        TestPrefsOverride.active = nil
        defaults.removePersistentDomain(forName: suiteName)
        defaults = nil
        super.tearDown()
    }

    func testHostedNativeSavePersistsDraftThroughActualSettingsControl() async throws {
        let fixture = try HostedFixture()
        defer { fixture.remove() }
        fixture.app.openSettings(.keyboard)
        XCTAssertTrue(fixture.model.loadForEditing())
        XCTAssertTrue(fixture.model.disable(fixture.input))
        let pending = try XCTUnwrap(fixture.model.exportData())
        let before = try Data(contentsOf: fixture.main)
        XCTAssertNotEqual(pending, before, "The Save control must receive an actual unsaved document")

        let host = SettingsHost(app: fixture.app, manager: fixture.model)
        defer { host.close() }
        let appeared = await eventually { host.saveButton() != nil }
        XCTAssertTrue(appeared, "Actual Settings must mount its native Save button")
        let save = try XCTUnwrap(host.saveButton())
        XCTAssertTrue(save.isEnabled)
        XCTAssertEqual(try Data(contentsOf: fixture.main), before, "Mounting does not implicitly save")
        save.performClick(nil)
        let saved = await eventually { !fixture.model.isDirty }
        XCTAssertTrue(saved, "The actual native button must invoke the Save hook")
        XCTAssertEqual(try Data(contentsOf: fixture.main), pending,
                       "A UI success label cannot substitute for written bytes")

        let fresh = try GestureConfigurationStore(directoryURL: fixture.directory).load()
        guard case .document(let persisted) = fresh.state else {
            return XCTFail("Independent production store reload must return the saved document")
        }
        XCTAssertEqual(persisted.reexport(), pending)
        let disabled = persisted.overrides.compactMap { entry -> GestureBinding? in
            if case .binding(let binding) = entry { return binding }
            return nil
        }.first { $0.input == fixture.input }
        XCTAssertEqual(disabled?.disabled, true)
        XCTAssertEqual(disabled?.action, fixture.action)
        let updated = await eventually { host.saveButton()?.isEnabled == false }
        XCTAssertTrue(updated, "The saved document no longer offers an enabled Save")
        XCTAssertEqual(try Data(contentsOf: fixture.canary), fixture.canaryBytes)
    }

    func testActualSettingsNavigationAndNativeSearchRetainDraftAndRevisionAcrossRemount() async throws {
        let fixture = try HostedFixture()
        defer { fixture.remove() }
        fixture.app.openSettings(.keyboard)
        XCTAssertTrue(fixture.model.loadForEditing())
        XCTAssertTrue(fixture.model.disable(fixture.input))
        let pending = try XCTUnwrap(fixture.model.exportData())
        let revision = try XCTUnwrap(fixture.model.loadedRevision)
        let stored = try Data(contentsOf: fixture.main)
        let host = SettingsHost(app: fixture.app, manager: fixture.model)
        defer { host.close() }
        let firstMount = await eventually { host.saveButton()?.isEnabled == true }
        XCTAssertTrue(firstMount)

        // This is the actual application navigation path used by contextual
        // links, while the same Settings assembly stays mounted.
        fixture.app.openSettings(.projects)
        let navigatedAway = await eventually { host.saveButton() == nil }
        XCTAssertTrue(navigatedAway, "Projects must hide the Input section")
        XCTAssertEqual(fixture.model.exportData(), pending)
        XCTAssertEqual(fixture.model.loadedRevision, revision)

        let search = try XCTUnwrap(host.searchField())
        try host.editSearch(search, text: "gestures")
        let searched = await eventually { host.saveButton()?.isEnabled == true }
        XCTAssertTrue(searched, "Native search must reveal Input even while Projects is selected")
        XCTAssertEqual(search.stringValue, "gestures", "The text edit must actually reach the native field")
        XCTAssertEqual(defaults.string(forKey: "commandem.settingsTab"), "projects")
        XCTAssertEqual(fixture.model.exportData(), pending)
        XCTAssertEqual(fixture.model.loadedRevision, revision)
        try host.editSearch(search, text: "")
        let searchCleared = await eventually { host.saveButton() == nil }
        XCTAssertTrue(searchCleared, "Clearing real search restores the selected section")

        fixture.app.openSettings(.keyboard)
        let returned = await eventually { host.saveButton()?.isEnabled == true }
        XCTAssertTrue(returned)
        host.unmount()
        let unmounted = await eventually { host.saveButton() == nil }
        XCTAssertTrue(unmounted)
        host.remount(app: fixture.app, manager: fixture.model)
        let remounted = await eventually { host.saveButton()?.isEnabled == true }
        XCTAssertTrue(remounted)
        XCTAssertEqual(fixture.model.exportData(), pending)
        XCTAssertEqual(fixture.model.loadedRevision, revision)
        XCTAssertTrue(fixture.model.isDirty)
        XCTAssertEqual(try Data(contentsOf: fixture.main), stored,
                       "Navigation, search and remount cannot save or reload pending edits")
        XCTAssertEqual(try Data(contentsOf: fixture.canary), fixture.canaryBytes)
    }

    func testHostedProtectedImportHasDisabledNativeSaveAndPreservesSourceAndOwnedBytes() async throws {
        let fixture = try HostedFixture()
        defer { fixture.remove() }
        fixture.app.openSettings(.keyboard)
        XCTAssertTrue(fixture.model.loadForEditing())
        let owned = try Data(contentsOf: fixture.main)
        let imported = fixture.root.appendingPathComponent("future-import.json")
        let bytes = Data(" \n{\"schema_version\":2,\"unknown\":{\"kept\":true}}\n ".utf8)
        try bytes.write(to: imported)
        XCTAssertTrue(fixture.model.importFile(from: imported))
        XCTAssertEqual(fixture.model.protection, .futureSchema)
        XCTAssertFalse(fixture.model.canSave, "The protected replacement must be refused before mounting controls")

        let host = SettingsHost(app: fixture.app, manager: fixture.model)
        defer { host.close() }
        let appeared = await eventually { host.saveButton() != nil }
        XCTAssertTrue(appeared)
        let save = try XCTUnwrap(host.saveButton())
        XCTAssertFalse(save.isEnabled, "An inspected document is not automatically editable")
        save.performClick(nil)
        await Task.yield()
        XCTAssertEqual(fixture.model.exportData(), bytes)
        XCTAssertTrue(fixture.model.isDirty)
        XCTAssertEqual(try Data(contentsOf: fixture.main), owned)
        XCTAssertEqual(try Data(contentsOf: imported), bytes)
        XCTAssertEqual(GestureBindingSettingsModel.captureLimitation,
                       "These imported/exported files are inspection-only. Configure active desktop mouse gestures in the Mouse gestures section above.")
    }

    func testInputUsesStableKeyboardDestinationAndRetainsOldSearchAliases() {
        XCTAssertEqual(SettingsSection.keyboard.rawValue, "keyboard")
        XCTAssertEqual(SettingsSection.keyboard.title, "Input")
        for query in ["keyboard", "shortcut", "palette", "command", "key", "hotkey",
                      "input", "gesture", "gestures", "binding", "bindings", "mouse", "trackpad"] {
            XCTAssertTrue(SettingsWindowView.matchesSection("keyboard", query: query), query)
        }
        XCTAssertTrue(SettingsWindowView.matchesSection("audio", query: "input"),
                      "The existing Audio input alias remains valid")
        XCTAssertFalse(SettingsWindowView.matchesSection("keyboard", query: "projects"))
    }

    /// LOAD-INDEPENDENT BY DESIGN (2026-10-12): this used to compute a fixed
    /// `ContinuousClock` deadline (3 real seconds) and poll until wall time
    /// passed it. A fixed wall-clock budget is exactly backwards under
    /// genuine machine contention (a concurrent `swift build -c release`,
    /// load 14-38/16 observed in the field alongside the HotPathEnvTests
    /// flake this same pass fixed): the busier the scheduler, the FEWER
    /// real poll attempts land inside the same 3 seconds, so a slow-but-
    /// correct UI settle can lose the race to the clock, not to a real bug.
    ///
    /// This was the ONE `eventually()` of three near-identical siblings in
    /// this test suite (SavedCommentDeliveryWiringTests,
    /// NativeNoteReaderWiringTests) built on `ContinuousClock`; the other
    /// two already have the elastic property adopted here: the retry
    /// BUDGET is a count of logical polls, not a span of wall time, so
    /// under contention that slows every `Task.sleep` wake-up, the loop
    /// simply takes longer in real time before exhausting its budget
    /// instead of being starved by a clock that keeps ticking regardless of
    /// how backed up the scheduler is. 150 x 20ms matches the original
    /// 3-second nominal budget on a quiet machine while scaling up for real
    /// under load, the same shape as `07835aa43`'s blastradius fix
    /// ("a bespoke per-test clock ... produces false failures under load
    /// this test does not control").
    private func eventually(_ predicate: () -> Bool) async -> Bool {
        for _ in 0..<150 {
            if predicate() { return true }
            try? await Task.sleep(for: .milliseconds(20))
        }
        return predicate()
    }

    @MainActor
    private final class SettingsHost {
        let host: NSHostingView<AnyView>
        let window: NSWindow

        init(app: CommandemModel, manager: GestureBindingSettingsModel) {
            _ = NSApplication.shared
            // ISOLATION: every @AppStorage in SettingsWindowView resolves its
            // store from this environment key -- without it, mounting the
            // real Settings view would read/write the real, shared
            // UserDefaults.standard domain regardless of TestPrefsOverride.
            host = NSHostingView(rootView: AnyView(
                SettingsWindowView(model: app, gestureBindings: manager)
                    .defaultAppStorage(TestPrefsOverride.defaults)))
            host.frame = NSRect(x: 0, y: 0, width: 640, height: 1200)
            window = NSWindow(contentRect: NSRect(x: -10000, y: -10000, width: 640, height: 1200),
                              styleMask: [.titled], backing: .buffered, defer: false)
            window.isReleasedWhenClosed = false
            window.contentView = host
            window.initialFirstResponder = nil
            window.setIsVisible(true)
            window.makeFirstResponder(nil)
            host.layoutSubtreeIfNeeded()
        }

        func saveButton() -> NSButton? {
            host.layoutSubtreeIfNeeded()
            return views(host).compactMap { $0 as? NSButton }.first {
                $0.accessibilityIdentifier() == "gesture-bindings-save" && !$0.isHiddenOrHasHiddenAncestor
            }
        }

        func searchField() -> NSTextField? {
            host.layoutSubtreeIfNeeded()
            return views(host).compactMap { $0 as? NSTextField }.first {
                $0.placeholderString == "Search settings" && !$0.isHiddenOrHasHiddenAncestor
            }
        }

        func editSearch(_ search: NSTextField, text: String) throws {
            guard window.makeFirstResponder(search), let editor = search.currentEditor() as? NSTextView else {
                throw NSError(domain: "GestureSettingsHostedControl", code: 1)
            }
            editor.insertText(text, replacementRange: NSRange(location: 0, length: editor.string.utf16.count))
        }

        func unmount() {
            window.makeFirstResponder(nil)
            host.rootView = AnyView(Text("Private Settings remount control"))
            host.layoutSubtreeIfNeeded()
        }

        func remount(app: CommandemModel, manager: GestureBindingSettingsModel) {
            host.rootView = AnyView(
                SettingsWindowView(model: app, gestureBindings: manager)
                    .defaultAppStorage(TestPrefsOverride.defaults))
            host.layoutSubtreeIfNeeded()
        }

        func close() {
            window.makeFirstResponder(nil)
            window.orderOut(nil)
            window.contentView = nil
            window.close()
        }

        private func views(_ root: NSView) -> [NSView] {
            [root] + root.subviews.flatMap(views)
        }
    }

    @MainActor
    private struct HostedFixture {
        let root: URL
        let suiteName: String
        let app: CommandemModel
        let model: GestureBindingSettingsModel
        let input = GestureInput(platform: .macOS, surface: .paneChrome, pattern: .button(.middle))
        let action = ActionRef(family: .keyboardAction, id: "commandPalette")
        let canaryBytes = Data("private-shared-root-canary".utf8)
        var support: URL { root.appendingPathComponent("support", isDirectory: true) }
        var directory: URL { support.appendingPathComponent("gestures", isDirectory: true) }
        var main: URL { directory.appendingPathComponent(GestureConfigurationStore.fileName) }
        var canary: URL { support.appendingPathComponent("unrelated-state") }

        init() throws {
            let fixtureRoot = try gestureSettingsTrustedTemporaryDirectory()
                .appendingPathComponent("gesture-settings-hosted-\(UUID().uuidString)", isDirectory: true)
            let fixtureSuite = "gesture-settings-hosted-\(UUID().uuidString)"
            let defaults = try XCTUnwrap(ScratchDefaults(suiteName: fixtureSuite))
            let fixtureApp = CommandemModel(notificationCenter: NotificationCenterStore(defaults: defaults))
            fixtureApp.commandemPath = nil
            root = fixtureRoot
            suiteName = fixtureSuite
            app = fixtureApp
            let support = fixtureRoot.appendingPathComponent("support", isDirectory: true)
            let directory = support.appendingPathComponent("gestures", isDirectory: true)
            model = GestureBindingSettingsModel(supportDirectoryURL: support)
            do {
                for url in [root, support, directory] {
                    try FileManager.default.createDirectory(at: url, withIntermediateDirectories: false,
                                                            attributes: [.posixPermissions: 0o700])
                }
                try canaryBytes.write(to: canary)
                let initial = try GestureConfigurationEditor.create(defaults: [
                    GestureBinding(input: input, action: action)
                ], overrides: [])
                let store = try GestureConfigurationStore(directoryURL: directory)
                _ = try store.save(initial, expectedRevision: store.load().revision)
            } catch {
                try? FileManager.default.removeItem(at: root)
                defaults.removePersistentDomain(forName: suiteName)
                throw error
            }
        }

        func remove() {
            try? FileManager.default.removeItem(at: root)
            ScratchDefaults(suiteName: suiteName)?.removePersistentDomain(forName: suiteName)
        }
    }
}

/// Canonicalize only the existing trusted test parent, before choosing a new
/// UUID-owned child. Production input paths retain their strict refusal policy.
private func gestureSettingsTrustedTemporaryDirectory() throws -> URL {
    let canonicalPath = try FileManager.default.temporaryDirectory.withUnsafeFileSystemRepresentation { path in
        guard let path, let resolved = Darwin.realpath(path, nil) else {
            throw NSError(domain: NSPOSIXErrorDomain, code: Int(errno))
        }
        defer { free(resolved) }
        return String(cString: resolved)
    }
    let parent = URL(fileURLWithPath: canonicalPath, isDirectory: true)
    XCTAssertEqual(parent.path, canonicalPath, "The fixture must deliver the POSIX anchor unchanged")
    var path = ""
    for part in parent.path.split(separator: "/") {
        path += "/" + part
        var info = stat()
        guard path.withCString({ lstat($0, &info) }) == 0 else {
            throw NSError(domain: NSPOSIXErrorDomain, code: Int(errno))
        }
        let kind = info.st_mode & mode_t(S_IFMT)
        XCTAssertNotEqual(kind, mode_t(S_IFLNK), "No symlink ancestor may invalidate the trusted fixture")
        guard kind == mode_t(S_IFDIR) else {
            throw NSError(domain: NSPOSIXErrorDomain, code: Int(ENOTDIR))
        }
    }
    return parent
}
