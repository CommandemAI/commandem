import Foundation
import GestureContract
import XCTest

/// Public-module owned-file controls on the test host. Caller eligibility is
/// explicit; these do not certify device storage, activation, or power loss.
final class MobileGestureConfigurationStoreTests: XCTestCase {
    func testProductionSaveReloadsAllFamiliesPlatformsAndDisabledMetadataWithPrivatePermissions() throws {
        let directory = try fixtureDirectory()
        let store = try GestureConfigurationStore(directoryURL: directory)
        let missing = try store.load()
        assertMissing(missing)
        XCTAssertFalse(FileManager.default.fileExists(atPath: stateURL(directory).path))
        let before = try tree(directory)
        let defaults = [
            GestureBinding(input: GestureInput(platform: .macOS, surface: .paneChrome,
                                               pattern: .stroke(try GestureStroke(directions: [.left, .up]))),
                           action: ActionRef(family: .keyboardCommand, id: "previousTab")),
            GestureBinding(input: GestureInput(platform: .iPadOS, surface: .shortcutPad, pattern: .button(.back)),
                           action: rootAction("fleet")),
            GestureBinding(input: mobileTap(), action: ActionRef(family: .keyboardAction, id: "fleet")),
            GestureBinding(input: GestureInput(platform: .iOS, surface: .shortcutPad, pattern: .swipe(.up)),
                           action: rootAction("roadmap")),
        ]
        let overrides = [GestureBinding(input: mobileTap(), action: rootAction("status"), disabled: true)]
        let authored = try GestureConfigurationEditor.create(defaults: defaults, overrides: overrides)
        let saved = try store.save(authored, expectedRevision: missing.revision)
        let savedDocument = try document(saved)
        let reloaded = try GestureConfigurationStore(directoryURL: directory).load()
        let loaded = try document(reloaded)
        XCTAssertNotEqual(reloaded.revision, missing.revision)
        XCTAssertEqual(reloaded.revision, saved.revision)
        XCTAssertEqual(Set(defaults.map(\.input.family)), Set(GestureFamily.allCases))
        XCTAssertEqual(loaded.defaults, defaults.map(GestureConfigurationEntry.binding))
        XCTAssertEqual(loaded.overrides, overrides.map(GestureConfigurationEntry.binding))
        XCTAssertEqual(loaded.reexport(), authored.reexport())
        XCTAssertEqual(savedDocument.reexport(), authored.reexport())
        XCTAssertEqual(try readDocument(stateURL(directory)).reexport(), authored.reexport())
        let after = try tree(directory)
        XCTAssertEqual(after["."]?.permissions, 0o700)
        XCTAssertEqual(after["./\(GestureConfigurationStore.fileName)"]?.permissions, 0o600)
        for (name, witness) in after where witness.type == .typeRegular && !name.hasPrefix("./canary") {
            XCTAssertEqual(witness.permissions, 0o600, "Owned files must be private: \(name)")
        }
        assertCanariesUnchanged(before, after)
        XCTAssertFalse(FileManager.default.fileExists(atPath: recoveryURL(directory).path))
        assertMissing(missing)
    }

    func testPersistedDisableSuppressesDefaultAndResetRestoresCallerCheckedInheritance() throws {
        let directory = try fixtureDirectory()
        let store = try GestureConfigurationStore(directoryURL: directory)
        let base = GestureBinding(input: mobileTap(), action: rootAction("status"))
        let unrelated = GestureBinding(input: mobileTap(platform: .iPadOS), action: rootAction("fleet"))
        let chosen = GestureBinding(input: base.input, action: ActionRef(family: .keyboardCommand, id: "status"))
        let authored = try GestureConfigurationEditor.create(defaults: [base, unrelated], overrides: [chosen])
        let original = try store.save(authored, expectedRevision: store.load().revision)
        let originalBytes = try document(original).reexport()
        let before = try tree(directory)
        let disabled = try GestureConfigurationEditor.disable(base.input, in: document(original))
        let disabledSave = try store.save(disabled, expectedRevision: original.revision)
        let disabledReload = try GestureConfigurationStore(directoryURL: directory).load()
        let disabledDocument = try document(disabledReload)
        XCTAssertEqual(disabledDocument.overrides, [
            .binding(GestureBinding(input: base.input, action: chosen.action, disabled: true)),
        ])
        var calls = 0
        XCTAssertEqual(try resolver(disabledDocument).resolve(base.input, eligibility: { _, _ in
            calls += 1
            return nil
        }), .unavailable(.disabledBinding))
        XCTAssertEqual(calls, 0)
        let reset = try GestureConfigurationEditor.resetOverride(for: base.input, in: disabledDocument)
        let resetSave = try store.save(reset, expectedRevision: disabledReload.revision)
        let resetReload = try GestureConfigurationStore(directoryURL: directory).load()
        let resetDocument = try document(resetReload)
        XCTAssertEqual(resetReload.revision, resetSave.revision)
        XCTAssertTrue(resetDocument.overrides.isEmpty)
        XCTAssertEqual(resetDocument.defaults, authored.defaults)
        let resetResolver = try resolver(resetDocument)
        XCTAssertEqual(resetResolver.resolve(base.input, eligibility: { _, action in
            action.family == .mobileRootDestination && action.id == "status" ? nil : .unsupportedPlatform
        }), .candidate(base.action))
        XCTAssertEqual(resetResolver.resolve(base.input, eligibility: { _, _ in .actionUnavailable }),
                       .unavailable(.actionUnavailable))
        XCTAssertEqual(try resolver(authored).resolve(base.input, eligibility: { _, action in
            action.family == .mobileRootDestination ? nil : .unsupportedPlatform
        }), .unavailable(.unsupportedPlatform), "A matching desktop ID remains a foreign action reference")
        XCTAssertEqual(resetResolver.resolve(unrelated.input, eligibility: { _, _ in nil }), .candidate(unrelated.action))
        XCTAssertEqual(try readDocument(stateURL(directory)).reexport(), reset.reexport())
        XCTAssertEqual(try document(original).reexport(), originalBytes)
        XCTAssertEqual(try document(disabledSave).overrides, disabledDocument.overrides)
        assertCanariesUnchanged(before, try tree(directory))
    }

    func testMalformedAndOversizedStateQuarantineFullBytesAndFreshLoadsKeepRecoveryUntilExplicitSave() throws {
        let directory = try fixtureDirectory()
        let store = try GestureConfigurationStore(directoryURL: directory)
        _ = try store.load() // Establish the retained lock before corruption is delivered.
        let malformed = Data("{ retained malformed owned state".utf8)
        try writeFixture(malformed, to: stateURL(directory), permissions: 0o640)
        let before = try tree(directory)
        let quarantined = try store.load()
        assertRecovery(quarantined, reason: .quarantined(.invalidDocument))
        XCTAssertFalse(FileManager.default.fileExists(atPath: stateURL(directory).path))
        let firstArchives = try archives(directory)
        XCTAssertEqual(firstArchives.count, 1)
        XCTAssertEqual(firstArchives.values.first?.bytes, malformed)
        XCTAssertEqual(firstArchives.values.first?.permissions, 0o640)
        XCTAssertEqual(firstArchives.values.first?.modified, before["./\(GestureConfigurationStore.fileName)"]?.modified)
        XCTAssertEqual(try tree(recoveryURL(directory))["."]?.permissions, 0o700)
        let repeated = try GestureConfigurationStore(directoryURL: directory).load()
        assertRecovery(repeated, reason: .previousQuarantine)
        XCTAssertEqual(repeated.revision, quarantined.revision)
        XCTAssertEqual(try archives(directory), firstArchives)
        let repaired = try simpleDocument(id: "status")
        let repairedSnapshot = try store.save(repaired, expectedRevision: repeated.revision)
        XCTAssertEqual(try document(repairedSnapshot).reexport(), repaired.reexport())
        XCTAssertEqual(try archives(directory), firstArchives)
        XCTAssertEqual(try document(GestureConfigurationStore(directoryURL: directory).load()).reexport(), repaired.reexport())

        // The test authors an oversized file; production load must archive its
        // full inode, including bytes beyond the bounded read detection byte.
        let oversized = Data(repeating: 0x20, count: GestureConfigurationCodec.maximumDocumentBytes + 4096)
        try writeFixture(oversized, to: stateURL(directory), permissions: 0o640)
        let oversizedRecovery = try GestureConfigurationStore(directoryURL: directory).load()
        assertRecovery(oversizedRecovery, reason: .quarantined(.documentTooLarge))
        let allArchives = try archives(directory)
        XCTAssertEqual(allArchives.count, 2)
        XCTAssertTrue(allArchives.values.contains { $0.bytes == oversized })
        for (name, witness) in firstArchives { XCTAssertEqual(allArchives[name], witness) }
        let finalRecovery = try GestureConfigurationStore(directoryURL: directory).load()
        assertRecovery(finalRecovery, reason: .previousQuarantine)
        let finalRepair = try store.save(repaired, expectedRevision: finalRecovery.revision)
        XCTAssertEqual(try document(finalRepair).reexport(), repaired.reexport())
        XCTAssertEqual(try archives(directory), allArchives)

        // Save-time discovery must stop after quarantine, including when the
        // resulting recovery expectation matches an older recovery snapshot.
        let saveDiscoveredCorruption = Data("{ corrupt discovered by save".utf8)
        try writeFixture(saveDiscoveredCorruption, to: stateURL(directory), permissions: 0o640)
        assertStoreError(.revisionConflict) {
            try store.save(repaired, expectedRevision: finalRecovery.revision)
        }
        XCTAssertFalse(FileManager.default.fileExists(atPath: stateURL(directory).path))
        let saveArchives = try archives(directory)
        XCTAssertEqual(saveArchives.count, 3)
        XCTAssertTrue(saveArchives.values.contains { $0.bytes == saveDiscoveredCorruption })
        for (name, witness) in allArchives { XCTAssertEqual(saveArchives[name], witness) }
        let explicitRepair = try GestureConfigurationStore(directoryURL: directory).load()
        assertRecovery(explicitRepair, reason: .previousQuarantine)
        XCTAssertEqual(explicitRepair.revision, finalRecovery.revision)
        _ = try store.save(repaired, expectedRevision: explicitRepair.revision)
        XCTAssertEqual(try archives(directory), saveArchives)
        try FileManager.default.removeItem(at: stateURL(directory)) // Explicit external deletion.
        assertRecovery(try GestureConfigurationStore(directoryURL: directory).load(), reason: .previousQuarantine)
        assertCanariesUnchanged(before, try tree(directory))
        assertRecovery(quarantined, reason: .quarantined(.invalidDocument))
    }

    func testProtectedStoredAndReplacementDocumentsRefuseWithoutQuarantineOrMutation() throws {
        let protected: [(String, GestureConfigurationEditorError)] = [
            (#"{"schema_version":2,"future_guard":{"keep":true}}"#, .futureSchema),
            (#"{"schema_version":1,"defaults":[],"overrides":[],"future_guard":true}"#, .unknownRootFields),
            (#"{"schema_version":1,"defaults":[],"overrides":[{"input":{"platform":"iOS","surface":"shortcutPad","pattern":{"family":"customTap","value":"single"}},"action":{"family":"futureAction","id":"guard"},"disabled":true}]}"#, .inertEntries),
            (#"{"schema_version":1,"defaults":[],"overrides":[],"defaults":[]}"#, .duplicateMember),
        ]
        let desired = try simpleDocument(id: "status")
        let replacementDirectory = try fixtureDirectory()
        let replacementStore = try GestureConfigurationStore(directoryURL: replacementDirectory)
        let replacementBase = try replacementStore.save(desired, expectedRevision: replacementStore.load().revision)
        let replacementBefore = try tree(replacementDirectory)
        for fixture in protected {
            let directory = try fixtureDirectory()
            let store = try GestureConfigurationStore(directoryURL: directory)
            _ = try store.load()
            let bytes = Data(fixture.0.utf8)
            try writeFixture(bytes, to: stateURL(directory))
            let stored = try store.load()
            let inspected = try document(stored)
            XCTAssertEqual(inspected.reexport(), bytes)
            let before = try tree(directory)
            assertStoreError(.storedDocumentNotEditable(fixture.1)) {
                try store.save(desired, expectedRevision: stored.revision)
            }
            XCTAssertEqual(try tree(directory), before)
            XCTAssertEqual(try document(store.load()).reexport(), bytes)
            XCTAssertFalse(FileManager.default.fileExists(atPath: recoveryURL(directory).path))
            assertStoreError(.replacementNotEditable(fixture.1)) {
                try replacementStore.save(inspected, expectedRevision: replacementBase.revision)
            }
            XCTAssertEqual(try tree(replacementDirectory), replacementBefore)
            XCTAssertEqual(try document(replacementStore.load()).reexport(), desired.reexport())
            XCTAssertFalse(FileManager.default.fileExists(atPath: recoveryURL(replacementDirectory).path))
            XCTAssertEqual(inspected.reexport(), bytes)
        }
    }

    func testWhitespaceAndSameLengthSameTimeEditsRefuseStaleRevisionAndFreshRetrySucceeds() throws {
        let directory = try fixtureDirectory()
        let store = try GestureConfigurationStore(directoryURL: directory)
        let status = try simpleDocument(id: "status")
        let fleet = try simpleDocument(id: "planet")
        XCTAssertEqual(status.reexport().count, fleet.reexport().count)
        let original = try store.save(status, expectedRevision: store.load().revision)
        let originalBytes = try document(original).reexport()
        let whitespace = status.reexport() + Data([0x20])
        try writeFixture(whitespace, to: stateURL(directory))
        let beforeWhitespaceRefusal = try tree(directory)
        XCTAssertEqual(try readDocument(stateURL(directory)).defaults, status.defaults)
        assertStoreError(.revisionConflict) { try store.save(fleet, expectedRevision: original.revision) }
        XCTAssertEqual(try tree(directory), beforeWhitespaceRefusal)
        let freshWhitespace = try GestureConfigurationStore(directoryURL: directory).load()
        XCTAssertNotEqual(freshWhitespace.revision, original.revision)
        let retried = try store.save(fleet, expectedRevision: freshWhitespace.revision)
        XCTAssertEqual(try document(retried).reexport(), fleet.reexport())

        // Use an exactly representable fixture timestamp on both versions.
        try FileManager.default.setAttributes([.modificationDate: Date(timeIntervalSince1970: 1_700_000_000)],
                                             ofItemAtPath: stateURL(directory).path)
        let priorMetadata = try FileManager.default.attributesOfItem(atPath: stateURL(directory).path)
        let priorTime = try XCTUnwrap(priorMetadata[.modificationDate] as? Date)
        try writeFixture(status.reexport(), to: stateURL(directory), modified: priorTime)
        let changedMetadata = try FileManager.default.attributesOfItem(atPath: stateURL(directory).path)
        XCTAssertEqual(changedMetadata[.size] as? NSNumber, priorMetadata[.size] as? NSNumber)
        XCTAssertEqual(changedMetadata[.modificationDate] as? Date, priorTime)
        XCTAssertNotEqual(try Data(contentsOf: stateURL(directory)), fleet.reexport())
        let beforeSameSizeRefusal = try tree(directory)
        assertStoreError(.revisionConflict) { try store.save(fleet, expectedRevision: retried.revision) }
        XCTAssertEqual(try tree(directory), beforeSameSizeRefusal)
        let fresh = try GestureConfigurationStore(directoryURL: directory).load()
        XCTAssertNotEqual(fresh.revision, retried.revision)
        let committed = try store.save(fleet, expectedRevision: fresh.revision)
        XCTAssertEqual(try document(committed).reexport(), fleet.reexport())
        XCTAssertEqual(try document(GestureConfigurationStore(directoryURL: directory).load()).reexport(), fleet.reexport())
        XCTAssertEqual(try document(original).reexport(), originalBytes)
        assertCanariesUnchanged(beforeWhitespaceRefusal, try tree(directory))
    }

    func testRealDirectoryWriteFailureAndNonregularStateRefuseAndPreservePriorFiles() throws {
        let directory = try fixtureDirectory()
        let store = try GestureConfigurationStore(directoryURL: directory)
        let original = try simpleDocument(id: "status")
        let saved = try store.save(original, expectedRevision: store.load().revision)
        let replacement = try simpleDocument(id: "roadmap")
        try FileManager.default.setAttributes([.posixPermissions: 0o500], ofItemAtPath: directory.path)
        defer { try? FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: directory.path) }
        XCTAssertFalse(FileManager.default.isWritableFile(atPath: directory.path),
                       "Permission refusal requires a genuinely nonwritable fixture under the test user")
        let before = try tree(directory)
        assertStoreError(.writeFailed) { try store.save(replacement, expectedRevision: saved.revision) }
        XCTAssertEqual(try tree(directory), before)
        XCTAssertEqual(try readDocument(stateURL(directory)).reexport(), original.reexport())
        XCTAssertEqual(try document(saved).reexport(), original.reexport())

        let linkedDirectory = try fixtureDirectory()
        let linkedStore = try GestureConfigurationStore(directoryURL: linkedDirectory)
        let missing = try linkedStore.load()
        let target = linkedDirectory.appendingPathComponent("valid-target.json")
        try writeFixture(original.reexport(), to: target)
        XCTAssertEqual(try readDocument(target).reexport(), original.reexport())
        try FileManager.default.createSymbolicLink(at: stateURL(linkedDirectory), withDestinationURL: target)
        let beforeSymlink = try tree(linkedDirectory)
        assertStoreError(.notRegularFile) { try linkedStore.load() }
        assertStoreError(.notRegularFile) { try linkedStore.save(replacement, expectedRevision: missing.revision) }
        XCTAssertEqual(try tree(linkedDirectory), beforeSymlink)
        XCTAssertEqual(try Data(contentsOf: target), original.reexport())

        let nonregularDirectory = try fixtureDirectory()
        let nonregularStore = try GestureConfigurationStore(directoryURL: nonregularDirectory)
        let absent = try nonregularStore.load()
        try FileManager.default.createDirectory(at: stateURL(nonregularDirectory), withIntermediateDirectories: false)
        try writeFixture(Data("nested directory canary".utf8),
                         to: stateURL(nonregularDirectory).appendingPathComponent("keep.txt"))
        let beforeDirectory = try tree(nonregularDirectory)
        assertStoreError(.notRegularFile) { try nonregularStore.load() }
        assertStoreError(.notRegularFile) { try nonregularStore.save(replacement, expectedRevision: absent.revision) }
        XCTAssertEqual(try tree(nonregularDirectory), beforeDirectory)
    }

    private func mobileTap(platform: GesturePlatform = .iOS) -> GestureInput {
        GestureInput(platform: platform, surface: .shortcutPad, pattern: .tap(.single))
    }

    private func rootAction(_ id: String) -> ActionRef { ActionRef(family: .mobileRootDestination, id: id) }

    private func simpleDocument(id: String) throws -> GestureConfigurationDocument {
        try GestureConfigurationEditor.create(defaults: [GestureBinding(input: mobileTap(), action: rootAction(id))],
                                              overrides: [])
    }

    private func stateURL(_ directory: URL) -> URL { directory.appendingPathComponent(GestureConfigurationStore.fileName) }

    private func recoveryURL(_ directory: URL) -> URL {
        directory.appendingPathComponent(GestureConfigurationStore.quarantineDirectoryName, isDirectory: true)
    }

    private func document(_ snapshot: GestureConfigurationStoreSnapshot) throws -> GestureConfigurationDocument {
        let value: GestureConfigurationDocument?
        if case .document(let document) = snapshot.state { value = document } else { value = nil }
        return try XCTUnwrap(value, "Expected stored inspection metadata, never implicit defaults")
    }

    private func assertMissing(_ snapshot: GestureConfigurationStoreSnapshot,
                               file: StaticString = #filePath, line: UInt = #line) {
        guard case .missing = snapshot.state else {
            return XCTFail("Expected genuinely absent owned state", file: file, line: line)
        }
    }

    private func assertRecovery(_ snapshot: GestureConfigurationStoreSnapshot, reason: GestureConfigurationRecoveryReason,
                                file: StaticString = #filePath, line: UInt = #line) {
        guard case .recoveryRequired(let actual) = snapshot.state else {
            return XCTFail("Recovery must remain distinct from missing or an inherited document", file: file, line: line)
        }
        switch (actual, reason) {
        case (.previousQuarantine, .previousQuarantine): break
        case (.quarantined(let actualError), .quarantined(let expectedError)):
            XCTAssertEqual(actualError, expectedError, file: file, line: line)
        default: XCTFail("Unexpected fixed recovery reason", file: file, line: line)
        }
    }

    private func assertStoreError<T>(_ expected: GestureConfigurationStoreError,
                                     file: StaticString = #filePath, line: UInt = #line,
                                     _ operation: () throws -> T) {
        XCTAssertThrowsError(try operation(), file: file, line: line) { error in
            XCTAssertEqual(error as? GestureConfigurationStoreError, expected, file: file, line: line)
        }
    }

    private func resolver(_ document: GestureConfigurationDocument) throws -> GestureBindingResolver {
        func known(_ entries: [GestureConfigurationEntry]) throws -> [GestureBinding] {
            try entries.map { entry in
                let value: GestureBinding?
                if case .binding(let binding) = entry { value = binding } else { value = nil }
                return try XCTUnwrap(value, "Test resolver consumes wholly known authored metadata only")
            }
        }
        return try GestureBindingResolver(defaults: known(document.defaults), overrides: known(document.overrides))
    }

    private func fixtureDirectory() throws -> URL {
        let directory = FileManager.default.temporaryDirectory
            .appendingPathComponent("gesture-owned-state-\(UUID().uuidString)", isDirectory: true)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        addTeardownBlock { try? FileManager.default.removeItem(at: directory) }
        try writeFixture(Data("unrelated state canary".utf8), to: directory.appendingPathComponent("canary.txt"))
        try writeFixture(Data([0, 127, 255]), to: directory.appendingPathComponent("canary.bin"))
        return directory
    }

    private func writeFixture(_ bytes: Data, to url: URL, permissions: Int = 0o600,
                              modified: Date = Date(timeIntervalSince1970: 1_700_000_000)) throws {
        try bytes.write(to: url, options: .atomic)
        try FileManager.default.setAttributes([.posixPermissions: permissions, .modificationDate: modified],
                                             ofItemAtPath: url.path)
    }

    private func readDocument(_ url: URL) throws -> GestureConfigurationDocument {
        let result = try GestureConfigurationFileReader.read(from: url)
        let value: GestureConfigurationDocument?
        if case .document(let document) = result { value = document } else { value = nil }
        return try XCTUnwrap(value, "Expected an inspected real-file document")
    }

    private struct FilesystemWitness: Equatable {
        let type: FileAttributeType
        let permissions: Int
        let modified: Date
        let bytes: Data
        let linkDestination: String?
    }

    private func archives(_ directory: URL) throws -> [String: FilesystemWitness] {
        try tree(recoveryURL(directory)).filter { $0.value.type == .typeRegular }
    }

    private func assertCanariesUnchanged(_ before: [String: FilesystemWitness], _ after: [String: FilesystemWitness],
                                        file: StaticString = #filePath, line: UInt = #line) {
        for name in ["./canary.txt", "./canary.bin"] {
            XCTAssertNotNil(before[name], file: file, line: line)
            XCTAssertEqual(after[name], before[name], file: file, line: line)
        }
    }

    private func tree(_ root: URL) throws -> [String: FilesystemWitness] {
        var result: [String: FilesystemWitness] = [:]
        func visit(_ url: URL, relative: String) throws {
            let attributes = try FileManager.default.attributesOfItem(atPath: url.path)
            let type = try XCTUnwrap(attributes[.type] as? FileAttributeType)
            let permissions = try XCTUnwrap(attributes[.posixPermissions] as? NSNumber).intValue
            let modified = try XCTUnwrap(attributes[.modificationDate] as? Date)
            result[relative] = FilesystemWitness(type: type, permissions: permissions, modified: modified,
                                               bytes: type == .typeRegular ? try Data(contentsOf: url) : Data(),
                                               linkDestination: type == .typeSymbolicLink
                                                   ? try FileManager.default.destinationOfSymbolicLink(atPath: url.path) : nil)
            if type == .typeDirectory {
                for child in try FileManager.default.contentsOfDirectory(at: url, includingPropertiesForKeys: nil) {
                    try visit(child, relative: relative + "/" + child.lastPathComponent)
                }
            }
        }
        try visit(root, relative: ".")
        return result
    }
}
