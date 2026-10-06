import Foundation
@testable import GestureContract
import XCTest
#if canImport(Darwin)
import Darwin
#elseif canImport(Glibc)
import Glibc
#endif

final class GestureConfigurationStoreTests: XCTestCase {
    private enum FixtureError: Error { case expectedDocument, fileOperation, checkpoint, timeout }

    private struct Fixture: Sendable {
        let directory: URL
        var main: URL { directory.appendingPathComponent("bindings.json") }
        var lock: URL { directory.appendingPathComponent(".bindings.lock") }
        var recovery: URL { directory.appendingPathComponent("bindings.json.corrupt", isDirectory: true) }

        init() throws {
            directory = FileManager.default.temporaryDirectory
                .appendingPathComponent("gesture-store-\(UUID().uuidString)", isDirectory: true)
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
                                                    attributes: [.posixPermissions: 0o700])
            try Self.write(Data("unrelated store canary".utf8), to: directory.appendingPathComponent("keep.txt"))
            try Self.write(Data([0, 1, 127, 255]), to: directory.appendingPathComponent("keep.bin"))
        }

        func write(_ data: Data) throws { try Self.write(data, to: main) }
        func cleanup() { try? FileManager.default.removeItem(at: directory) }

        // An in-place external writer makes size/time/inode-based revisions falsifiable.
        static func write(_ data: Data, to url: URL) throws {
            let descriptor = open(url.path, O_WRONLY | O_CREAT | O_TRUNC | O_CLOEXEC | O_NOFOLLOW, mode_t(0o640))
            guard descriptor >= 0 else { throw FixtureError.fileOperation }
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
                    guard count > 0 else { throw FixtureError.fileOperation }
                    offset += count
                }
            }
            guard fchmod(descriptor, mode_t(0o640)) == 0 else { throw FixtureError.fileOperation }
            try FileManager.default.setAttributes([.modificationDate: Date(timeIntervalSince1970: 1_700_000_000)],
                                                 ofItemAtPath: url.path)
        }
    }

    private struct Item: Equatable {
        let type: FileAttributeType
        let permissions: Int
        let modified: Date
        let bytes: Data?
        let destination: String?
    }

    private func tree(_ directory: URL) throws -> [String: Item] {
        var result: [String: Item] = [:]
        func visit(_ url: URL, name: String) throws {
            let attributes = try FileManager.default.attributesOfItem(atPath: url.path)
            let type = try XCTUnwrap(attributes[.type] as? FileAttributeType)
            result[name] = Item(type: type,
                                permissions: try XCTUnwrap(attributes[.posixPermissions] as? NSNumber).intValue,
                                modified: try XCTUnwrap(attributes[.modificationDate] as? Date),
                                bytes: type == .typeRegular ? try Data(contentsOf: url) : nil,
                                destination: type == .typeSymbolicLink
                                    ? try FileManager.default.destinationOfSymbolicLink(atPath: url.path) : nil)
            if type == .typeDirectory {
                for child in try FileManager.default.contentsOfDirectory(at: url, includingPropertiesForKeys: nil) {
                    try visit(child, name: name + "/" + child.lastPathComponent)
                }
            }
        }
        try visit(directory, name: ".")
        return result
    }

    private func assertCanaries(_ before: [String: Item], fixture: Fixture,
                                file: StaticString = #filePath, line: UInt = #line) throws {
        let after = try tree(fixture.directory)
        for name in ["./keep.txt", "./keep.bin"] {
            XCTAssertEqual(after[name], before[name], file: file, line: line)
        }
    }

    private func permission(_ url: URL) throws -> Int {
        try XCTUnwrap(FileManager.default.attributesOfItem(atPath: url.path)[.posixPermissions] as? NSNumber).intValue
    }

    private func document(_ snapshot: GestureConfigurationStoreSnapshot,
                          file: StaticString = #filePath, line: UInt = #line) throws -> GestureConfigurationDocument {
        guard case .document(let document) = snapshot.state else {
            XCTFail("Expected an inspected document, never an empty recovery substitute", file: file, line: line)
            throw FixtureError.expectedDocument
        }
        return document
    }

    private func assertMissing(_ snapshot: GestureConfigurationStoreSnapshot,
                               file: StaticString = #filePath, line: UInt = #line) {
        guard case .missing = snapshot.state else {
            return XCTFail("Absent state without a recovery directory must remain missing", file: file, line: line)
        }
    }

    private func assertRecovery(_ snapshot: GestureConfigurationStoreSnapshot,
                                error: GestureConfigurationCodecError? = nil,
                                file: StaticString = #filePath, line: UInt = #line) {
        guard case .recoveryRequired(let reason) = snapshot.state else {
            return XCTFail("Recovery must never become an eligible or ordinary missing configuration", file: file, line: line)
        }
        if let error {
            guard case .quarantined(let actual) = reason else {
                return XCTFail("The first recovery must identify the delivered codec failure", file: file, line: line)
            }
            XCTAssertEqual(actual, error, file: file, line: line)
        } else {
            guard case .previousQuarantine = reason else {
                return XCTFail("A fresh absent-main load must retain previous-quarantine recovery", file: file, line: line)
            }
        }
    }

    private func assertError(_ expected: GestureConfigurationStoreError,
                             file: StaticString = #filePath, line: UInt = #line,
                             operation: () throws -> GestureConfigurationStoreSnapshot) {
        XCTAssertThrowsError(try operation(), file: file, line: line) { error in
            XCTAssertEqual(error as? GestureConfigurationStoreError, expected, file: file, line: line)
        }
    }

    private func key(platform: GesturePlatform = .macOS, surface: GestureSurface = .paneChrome,
                     pattern: GesturePattern = .button(.middle)) -> GestureInput {
        GestureInput(platform: platform, surface: surface, pattern: pattern)
    }

    private func knownBytes(id: String = "action-A") throws -> Data {
        try JSONSerialization.data(withJSONObject: [
            "schema_version": 1, "defaults": [[
                "input": ["platform": "macOS", "surface": "paneChrome",
                          "pattern": ["family": "extraButton", "value": "middle"]],
                "action": ["family": "keyboardAction", "id": id], "disabled": false,
            ]], "overrides": [],
        ], options: [.sortedKeys])
    }

    private func knownDocument(id: String = "action-A") throws -> GestureConfigurationDocument {
        try GestureConfigurationCodec.decode(knownBytes(id: id))
    }

    private func bindings(_ entries: [GestureConfigurationEntry]) throws -> [GestureBinding] {
        try entries.map { entry in
            let value: GestureBinding?
            if case .binding(let binding) = entry { value = binding } else { value = nil }
            return try XCTUnwrap(value, "Resolver controls must consume recognized stored output")
        }
    }

    private func recoveryBytes(_ fixture: Fixture) throws -> [String: Data] {
        let names = try FileManager.default.contentsOfDirectory(atPath: fixture.recovery.path)
        return try Dictionary(uniqueKeysWithValues: names.map {
            ($0, try Data(contentsOf: fixture.recovery.appendingPathComponent($0)))
        })
    }

    private func inode(_ url: URL) throws -> UInt64 {
        let descriptor = open(url.path, O_RDONLY | O_NONBLOCK | O_CLOEXEC | O_NOFOLLOW)
        guard descriptor >= 0 else { throw FixtureError.fileOperation }
        defer { _ = close(descriptor) }
        var attributes = stat()
        guard fstat(descriptor, &attributes) == 0 else { throw FixtureError.fileOperation }
        return UInt64(attributes.st_ino)
    }

    private final class Attempt: @unchecked Sendable {
        private let lock = NSLock()
        private var stored: Result<GestureConfigurationStoreSnapshot, Error>?
        let completed = DispatchSemaphore(value: 0)

        func run(_ operation: () throws -> GestureConfigurationStoreSnapshot) {
            let result = Result(catching: operation)
            lock.lock(); stored = result; lock.unlock()
            completed.signal()
        }

        var result: Result<GestureConfigurationStoreSnapshot, Error>? {
            lock.lock(); defer { lock.unlock() }
            return stored
        }
    }

    private final class Checkpoint: @unchecked Sendable {
        let reached = DispatchSemaphore(value: 0)
        let released = DispatchSemaphore(value: 0)

        func hold() throws {
            reached.signal()
            guard released.wait(timeout: .now() + 5) == .success else { throw FixtureError.timeout }
        }
    }

    private func assertNonblockingError(_ expected: GestureConfigurationStoreError,
                                        unblock: @escaping @Sendable () -> Void = {},
                                        file: StaticString = #filePath, line: UInt = #line,
                                        operation: @escaping @Sendable () throws -> GestureConfigurationStoreSnapshot) {
        let attempt = Attempt()
        DispatchQueue.global().async { attempt.run(operation) }
        let finished = attempt.completed.wait(timeout: .now() + 2)
        if finished != .success {
            unblock()
            _ = attempt.completed.wait(timeout: .now() + 2)
        }
        XCTAssertEqual(finished, .success, "The refusal must not hang on a lock or FIFO", file: file, line: line)
        guard case .failure(let error)? = attempt.result else {
            return XCTFail("Expected the fixed refusal after delivering the real filesystem condition", file: file, line: line)
        }
        XCTAssertEqual(error as? GestureConfigurationStoreError, expected, file: file, line: line)
    }

    func testMissingCreatesOnlyPrivateRetainedLockWithoutSeedingDefaults() throws {
        let fixture = try Fixture(); defer { fixture.cleanup() }
        let before = try tree(fixture.directory)
        let store = try GestureConfigurationStore(directoryURL: fixture.directory)
        XCTAssertEqual(GestureConfigurationStore.fileName, "bindings.json")
        XCTAssertEqual(GestureConfigurationStore.quarantineDirectoryName, "bindings.json.corrupt")
        let first = try store.load()
        assertMissing(first)
        XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.main.path))
        XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.recovery.path))
        XCTAssertEqual(try permission(fixture.lock), 0o600)
        XCTAssertEqual(try permission(fixture.directory), 0o700)
        let lockInode = try inode(fixture.lock)
        let second = try GestureConfigurationStore(directoryURL: fixture.directory).load()
        assertMissing(second)
        XCTAssertEqual(second.revision, first.revision)
        XCTAssertEqual(try inode(fixture.lock), lockInode, "The lock must be retained, not replaced per operation")
        XCTAssertEqual(Set(try FileManager.default.contentsOfDirectory(atPath: fixture.directory.path)),
                       Set(["keep.txt", "keep.bin", ".bindings.lock"]))
        try assertCanaries(before, fixture: fixture)
    }

    func testProductionSaveReloadsAllFamiliesDisabledOverridesAndImmutableSnapshots() throws {
        let fixture = try Fixture(); defer { fixture.cleanup() }
        let canaries = try tree(fixture.directory)
        let defaults = [
            GestureBinding(input: key(pattern: .stroke(try GestureStroke(directions: [.left, .up]))),
                           action: ActionRef(family: .keyboardCommand, id: "unregistered-desktop")),
            GestureBinding(input: key(platform: .iPadOS, surface: .shortcutPad, pattern: .button(.back)),
                           action: ActionRef(family: .mobileRootDestination, id: "fleet")),
            GestureBinding(input: key(platform: .iOS, surface: .transcriptPadding, pattern: .tap(.double)),
                           action: ActionRef(family: .mobileRootDestination, id: "status")),
            GestureBinding(input: key(platform: .iOS, surface: .shortcutPad, pattern: .swipe(.up)),
                           action: ActionRef(family: .keyboardAction, id: "same-id-is-not-capability")),
        ]
        let disabled = GestureBinding(input: defaults[2].input, action: defaults[2].action, disabled: true)
        let desired = try GestureConfigurationEditor.create(defaults: defaults, overrides: [disabled])
        let bytes = desired.reexport()
        let store = try GestureConfigurationStore(directoryURL: fixture.directory)
        let missing = try store.load()
        let saved = try store.save(desired, expectedRevision: missing.revision)
        XCTAssertEqual(try document(saved).reexport(), bytes)
        XCTAssertEqual(try Data(contentsOf: fixture.main), bytes)
        XCTAssertEqual(try permission(fixture.main), 0o600)
        XCTAssertEqual(try permission(fixture.lock), 0o600)
        let loaded = try GestureConfigurationStore(directoryURL: fixture.directory).load()
        XCTAssertEqual(try document(loaded).defaults, defaults.map(GestureConfigurationEntry.binding))
        XCTAssertEqual(try document(loaded).overrides, [.binding(disabled)])
        XCTAssertEqual(loaded.revision, saved.revision)
        XCTAssertNotEqual(loaded.revision, missing.revision)
        let loadedDocument = try document(loaded)
        let resolver = try GestureBindingResolver(defaults: bindings(loadedDocument.defaults),
                                                  overrides: bindings(loadedDocument.overrides))
        var eligibilityCalls = 0
        XCTAssertEqual(resolver.resolve(disabled.input) { _, _ in eligibilityCalls += 1; return nil },
                       .unavailable(.disabledBinding))
        XCTAssertEqual(eligibilityCalls, 0)
        let reset = try GestureConfigurationEditor.resetOverride(for: disabled.input, in: document(loaded))
        let savedReset = try store.save(reset, expectedRevision: loaded.revision)
        XCTAssertTrue(try document(savedReset).overrides.isEmpty)
        let resetDocument = try document(savedReset)
        let resetResolver = try GestureBindingResolver(defaults: bindings(resetDocument.defaults),
                                                       overrides: bindings(resetDocument.overrides))
        XCTAssertEqual(resetResolver.resolve(disabled.input) { _, action in
            action.family == .mobileRootDestination ? nil : .unsupportedPlatform
        }, .candidate(disabled.action))
        XCTAssertEqual(resetResolver.resolve(defaults[0].input) { _, action in
            action.family == .mobileRootDestination ? nil : .unsupportedPlatform
        }, .unavailable(.unsupportedPlatform))
        XCTAssertEqual(try document(loaded).reexport(), bytes)
        XCTAssertEqual(try document(saved).reexport(), bytes)
        assertMissing(missing)
        XCTAssertEqual(desired.reexport(), bytes)
        XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.recovery.path))
        try assertCanaries(canaries, fixture: fixture)
    }

    func testExpectedRevisionRejectsEqualSizeEqualTimeSameInodeExternalEditInsteadOfOverwriting() throws {
        let fixture = try Fixture(); defer { fixture.cleanup() }
        let firstBytes = try knownBytes(id: "action-A")
        let secondBytes = try knownBytes(id: "action-B")
        XCTAssertEqual(firstBytes.count, secondBytes.count)
        try fixture.write(firstBytes)
        let store = try GestureConfigurationStore(directoryURL: fixture.directory)
        let captured = try store.load()
        let originalAttributes = try FileManager.default.attributesOfItem(atPath: fixture.main.path)
        let originalInode = try inode(fixture.main)
        try fixture.write(secondBytes)
        let editedAttributes = try FileManager.default.attributesOfItem(atPath: fixture.main.path)
        XCTAssertEqual(editedAttributes[.size] as? NSNumber, originalAttributes[.size] as? NSNumber)
        XCTAssertEqual(editedAttributes[.modificationDate] as? Date, originalAttributes[.modificationDate] as? Date)
        XCTAssertEqual(editedAttributes[.modificationDate] as? Date, Date(timeIntervalSince1970: 1_700_000_000))
        XCTAssertEqual(try inode(fixture.main), originalInode)
        XCTAssertEqual(try Data(contentsOf: fixture.main), secondBytes, "External B must actually be delivered")
        let before = try tree(fixture.directory)
        assertError(.revisionConflict) { try store.save(knownDocument(id: "action-C"), expectedRevision: captured.revision) }
        XCTAssertEqual(try tree(fixture.directory), before)
        XCTAssertEqual(try document(captured).reexport(), firstBytes)
        let current = try store.load()
        XCTAssertNotEqual(current.revision, captured.revision)
        let accepted = try store.save(knownDocument(id: "action-C"), expectedRevision: current.revision)
        XCTAssertEqual(try document(accepted).reexport(), try knownBytes(id: "action-C"))
    }

    func testExpectedRevisionRejectsMissingCreatedDeletedAndWrongDirectoryTransitions() throws {
        let fixture = try Fixture(); defer { fixture.cleanup() }
        let other = try Fixture(); defer { other.cleanup() }
        let store = try GestureConfigurationStore(directoryURL: fixture.directory)
        let missing = try store.load()
        let unrelated = try GestureConfigurationStore(directoryURL: other.directory).load()
        let desired = try knownDocument()
        let beforeWrongStore = try tree(fixture.directory)
        assertError(.revisionConflict) { try store.save(desired, expectedRevision: unrelated.revision) }
        XCTAssertEqual(try tree(fixture.directory), beforeWrongStore)
        try fixture.write(knownBytes(id: "external"))
        let created = try tree(fixture.directory)
        assertError(.revisionConflict) { try store.save(desired, expectedRevision: missing.revision) }
        XCTAssertEqual(try tree(fixture.directory), created)
        let present = try store.load()
        try FileManager.default.removeItem(at: fixture.main)
        let deleted = try tree(fixture.directory)
        assertError(.revisionConflict) { try store.save(desired, expectedRevision: present.revision) }
        XCTAssertEqual(try tree(fixture.directory), deleted)
        assertMissing(try store.load())
    }

    func testRevisionBindsOpenedDirectoryIdentityAtTheSamePath() throws {
        let fixture = try Fixture(); defer { fixture.cleanup() }
        let old = try GestureConfigurationStore(directoryURL: fixture.directory).load()
        let moved = fixture.directory.appendingPathExtension("moved")
        try FileManager.default.moveItem(at: fixture.directory, to: moved)
        defer { try? FileManager.default.removeItem(at: moved) }
        try FileManager.default.createDirectory(at: fixture.directory, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        let newStore = try GestureConfigurationStore(directoryURL: fixture.directory)
        let current = try newStore.load()
        XCTAssertNotEqual(current.revision, old.revision)
        let before = try tree(fixture.directory)
        let oldBefore = try tree(moved)
        assertError(.revisionConflict) { try newStore.save(knownDocument(), expectedRevision: old.revision) }
        XCTAssertEqual(try tree(fixture.directory), before)
        XCTAssertEqual(try tree(moved), oldBefore)
    }

    private func protectedDocuments() throws -> [(Data, GestureConfigurationEditorError)] {
        let knownInput = #"{"platform":"macOS","surface":"paneChrome","pattern":{"family":"extraButton","value":"middle"}}"#
        let knownAction = #"{"family":"keyboardAction","id":"guard"}"#
        let guardAction = #"{"family":"keyboardAction","id":"guard","future_guard":true}"#
        var cases: [(String, GestureConfigurationEditorError)] = [
            (#"{"schema_version":2,"opaque":{"keep":true}}"#, .futureSchema),
            (#"{"schema_version":1,"defaults":[],"overrides":[],"future_guard":true}"#, .unknownRootFields),
        ]
        let inert = [
            "{\"input\":\(knownInput),\"action\":\(knownAction),\"disabled\":false,\"future_guard\":true}",
            #"{"input":{"platform":"futureOS","surface":"paneChrome","pattern":{"family":"extraButton","value":"middle"}},"action":{"family":"keyboardAction","id":"guard"},"disabled":false}"#,
            "{\"input\":\(knownInput),\"action\":{\"family\":\"futureAction\",\"id\":\"guard\"},\"disabled\":false}",
        ]
        for value in inert {
            cases.append(("{\"schema_version\":1,\"defaults\":[\(value)],\"overrides\":[]}", .inertEntries))
            cases.append(("{\"schema_version\":1,\"defaults\":[],\"overrides\":[\(value)]}", .inertEntries))
        }
        for actions in [[knownAction, guardAction], [guardAction, knownAction]] {
            cases.append(("{\"schema_version\":1,\"defaults\":[{\"input\":\(knownInput),\"action\":\(actions[0]),\"action\":\(actions[1]),\"disabled\":false}],\"overrides\":[]}", .duplicateMember))
        }
        for values in [["[]", "[\(inert[0])]"], ["[\(inert[0])]", "[]"]] {
            cases.append(("{\"schema_version\":1,\"defaults\":\(values[0]),\"defaults\":\(values[1]),\"overrides\":[]}", .duplicateMember))
        }
        cases.append((#"{"schema_version":1,"defaults":[],"default\u0073":[],"overrides":[]}"#, .duplicateMember))
        cases.append(("{\"schema_version\":1,\"defaults\":[{\"input\":\(knownInput),\"action\":{\"family\":\"keyboardAction\",\"id\":\"one\",\"\\u0069d\":\"two\"},\"disabled\":false}],\"overrides\":[]}", .duplicateMember))
        return cases.map { (Data($0.0.utf8), $0.1) }
    }

    func testProtectedCurrentDocumentsRefuseSaveInsteadOfBypassingOrDroppingGuards() throws {
        let fixture = try Fixture(); defer { fixture.cleanup() }
        let store = try GestureConfigurationStore(directoryURL: fixture.directory)
        let replacement = try knownDocument(id: "replacement")
        for (bytes, reason) in try protectedDocuments() {
            try fixture.write(bytes)
            let captured = try store.load()
            XCTAssertEqual(try document(captured).reexport(), bytes)
            let before = try tree(fixture.directory)
            assertError(.storedDocumentNotEditable(reason)) {
                try store.save(replacement, expectedRevision: captured.revision)
            }
            XCTAssertEqual(try tree(fixture.directory), before)
            XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.recovery.path))
            XCTAssertEqual(try document(captured).reexport(), bytes)
        }
    }

    func testProtectedReplacementDocumentsRefuseBeforeAnyFilesystemMutation() throws {
        let fixture = try Fixture(); defer { fixture.cleanup() }
        let store = try GestureConfigurationStore(directoryURL: fixture.directory)
        let existing = try store.save(knownDocument(), expectedRevision: store.load().revision)
        for (bytes, reason) in try protectedDocuments() {
            let replacement = try GestureConfigurationCodec.decode(bytes)
            let before = try tree(fixture.directory)
            assertError(.replacementNotEditable(reason)) {
                try store.save(replacement, expectedRevision: existing.revision)
            }
            XCTAssertEqual(try tree(fixture.directory), before)
            XCTAssertEqual(replacement.reexport(), bytes)
        }
        // Invalid replacement must precede even a newly corrupt current file.
        try fixture.write(Data("new corrupt owned bytes".utf8))
        let future = try GestureConfigurationCodec.decode(Data(#"{"schema_version":2}"#.utf8))
        let corruptBefore = try tree(fixture.directory)
        assertError(.replacementNotEditable(.futureSchema)) {
            try store.save(future, expectedRevision: existing.revision)
        }
        XCTAssertEqual(try tree(fixture.directory), corruptBefore)
        XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.recovery.path))
    }

    func testAtomicReplacementKeepsOpenOldInodeAndPublishesCompleteNewBytes() throws {
        let fixture = try Fixture(); defer { fixture.cleanup() }
        let store = try GestureConfigurationStore(directoryURL: fixture.directory)
        let first = try store.save(knownDocument(id: "first"), expectedRevision: store.load().revision)
        let originalBytes = try document(first).reexport()
        let oldDescriptor = open(fixture.main.path, O_RDONLY | O_CLOEXEC | O_NOFOLLOW)
        guard oldDescriptor >= 0 else { throw FixtureError.fileOperation }
        defer { _ = close(oldDescriptor) }
        var oldAttributes = stat()
        XCTAssertEqual(fstat(oldDescriptor, &oldAttributes), 0)
        let replacement = try GestureConfigurationCodec.decode(knownBytes(id: "second") + Data(repeating: 0x20, count: 4096))
        let second = try store.save(replacement, expectedRevision: first.revision)
        var buffer = [UInt8](repeating: 0, count: originalBytes.count + 1)
        let count = buffer.withUnsafeMutableBytes { raw -> Int in
            #if canImport(Darwin)
            return Darwin.read(oldDescriptor, raw.baseAddress, raw.count)
            #elseif canImport(Glibc)
            return Glibc.read(oldDescriptor, raw.baseAddress, raw.count)
            #endif
        }
        XCTAssertEqual(count, originalBytes.count)
        XCTAssertEqual(Data(buffer.prefix(max(count, 0))), originalBytes)
        XCTAssertNotEqual(try inode(fixture.main), UInt64(oldAttributes.st_ino))
        XCTAssertEqual(try Data(contentsOf: fixture.main), replacement.reexport())
        XCTAssertEqual(try document(second).reexport(), replacement.reexport())
        XCTAssertEqual(try document(first).reexport(), originalBytes)
    }

    func testFinalExpectedRevisionRecheckRejectsExternalBytesDeliveredAfterTemporarySync() throws {
        let fixture = try Fixture(); defer { fixture.cleanup() }
        let initialStore = try GestureConfigurationStore(directoryURL: fixture.directory)
        let first = try initialStore.save(knownDocument(id: "initial"), expectedRevision: initialStore.load().revision)
        let oldBytes = try document(first).reexport()
        let desired = try knownDocument(id: "desired")
        let externalBytes = try knownBytes(id: "outside")
        let baselineNames = Set(try FileManager.default.contentsOfDirectory(atPath: fixture.directory.path))
        let store = try GestureConfigurationStore(directoryURL: fixture.directory, beforeCommit: {
            XCTAssertEqual(try Data(contentsOf: fixture.main), oldBytes)
            let names = Set(try FileManager.default.contentsOfDirectory(atPath: fixture.directory.path))
            let temporaryNames = names.subtracting(baselineNames)
            XCTAssertEqual(temporaryNames.count, 1, "Checkpoint must see a real complete exclusive temporary file")
            for name in temporaryNames {
                let temporary = fixture.directory.appendingPathComponent(name)
                XCTAssertEqual(try Data(contentsOf: temporary), desired.reexport())
                let attributes = try FileManager.default.attributesOfItem(atPath: temporary.path)
                XCTAssertEqual((attributes[.posixPermissions] as? NSNumber)?.intValue, 0o600)
            }
            try fixture.write(externalBytes)
            XCTAssertEqual(try Data(contentsOf: fixture.main), externalBytes)
        })
        assertError(.revisionConflict) { try store.save(desired, expectedRevision: first.revision) }
        XCTAssertEqual(try Data(contentsOf: fixture.main), externalBytes)
        XCTAssertEqual(Set(try FileManager.default.contentsOfDirectory(atPath: fixture.directory.path)), baselineNames)
        XCTAssertEqual(try document(first).reexport(), oldBytes)
    }

    func testCheckpointExceptionRefusesBeforeRenameAndCleansTheTemporaryFile() throws {
        let fixture = try Fixture(); defer { fixture.cleanup() }
        let initialStore = try GestureConfigurationStore(directoryURL: fixture.directory)
        let first = try initialStore.save(knownDocument(), expectedRevision: initialStore.load().revision)
        let before = try tree(fixture.directory)
        let store = try GestureConfigurationStore(directoryURL: fixture.directory, beforeCommit: {
            throw FixtureError.checkpoint
        })
        assertError(.writeFailed) { try store.save(knownDocument(id: "new"), expectedRevision: first.revision) }
        let after = try tree(fixture.directory)
        XCTAssertEqual(Set(after.keys), Set(before.keys))
        for (name, item) in before where name != "." { XCTAssertEqual(after[name], item) }
        XCTAssertEqual(after["."]?.permissions, before["."]?.permissions)
        XCTAssertEqual(try Data(contentsOf: fixture.main), try document(first).reexport())
    }

    func testIndependentStoresRefuseBusyWhileTheFirstHoldsItsPrecommitLock() throws {
        let fixture = try Fixture(); defer { fixture.cleanup() }
        let initialStore = try GestureConfigurationStore(directoryURL: fixture.directory)
        let first = try initialStore.save(knownDocument(), expectedRevision: initialStore.load().revision)
        let desired = try knownDocument(id: "first-writer")
        let rival = try knownDocument(id: "second-writer")
        let gate = Checkpoint()
        let attempt = Attempt()
        DispatchQueue.global().async {
            attempt.run {
                let firstStore = try GestureConfigurationStore(directoryURL: fixture.directory, beforeCommit: { try gate.hold() })
                return try firstStore.save(desired, expectedRevision: first.revision)
            }
        }
        defer { gate.released.signal() }
        XCTAssertEqual(gate.reached.wait(timeout: .now() + 2), .success)
        XCTAssertEqual(try Data(contentsOf: fixture.main), try document(first).reexport())
        assertNonblockingError(.busy, unblock: { gate.released.signal() }) {
            try GestureConfigurationStore(directoryURL: fixture.directory).load()
        }
        assertNonblockingError(.busy, unblock: { gate.released.signal() }) {
            try GestureConfigurationStore(directoryURL: fixture.directory).save(rival, expectedRevision: first.revision)
        }
        gate.released.signal()
        XCTAssertEqual(attempt.completed.wait(timeout: .now() + 2), .success)
        guard case .success(let committed)? = attempt.result else { return XCTFail("First cooperating writer must commit") }
        XCTAssertEqual(try document(committed).reexport(), desired.reexport())
        assertError(.revisionConflict) {
            try GestureConfigurationStore(directoryURL: fixture.directory).save(rival, expectedRevision: first.revision)
        }
        XCTAssertEqual(try Data(contentsOf: fixture.main), desired.reexport())
    }

    func testRealExternalDescriptorFlockRefusesLoadAndSaveWithoutChangingState() throws {
        let fixture = try Fixture(); defer { fixture.cleanup() }
        let store = try GestureConfigurationStore(directoryURL: fixture.directory)
        let captured = try store.load()
        let descriptor = open(fixture.lock.path, O_RDWR | O_CLOEXEC | O_NOFOLLOW)
        guard descriptor >= 0 else { throw FixtureError.fileOperation }
        defer { _ = flock(descriptor, LOCK_UN); _ = close(descriptor) }
        XCTAssertEqual(flock(descriptor, LOCK_EX | LOCK_NB), 0)
        let before = try tree(fixture.directory)
        assertNonblockingError(.busy, unblock: { _ = flock(descriptor, LOCK_UN) }) {
            try GestureConfigurationStore(directoryURL: fixture.directory).load()
        }
        // Reacquiring also makes the save control independent after a faulty blocking load is released.
        XCTAssertEqual(flock(descriptor, LOCK_EX | LOCK_NB), 0)
        let desired = try knownDocument()
        assertNonblockingError(.busy, unblock: { _ = flock(descriptor, LOCK_UN) }) {
            try GestureConfigurationStore(directoryURL: fixture.directory).save(desired, expectedRevision: captured.revision)
        }
        XCTAssertEqual(try tree(fixture.directory), before)
        XCTAssertEqual(flock(descriptor, LOCK_UN), 0)
        assertMissing(try store.load())
    }

    func testFreshLoadsKeepRecoveryRequiredInsteadOfReturningMissingAfterQuarantine() throws {
        let fixture = try Fixture(); defer { fixture.cleanup() }
        let store = try GestureConfigurationStore(directoryURL: fixture.directory)
        let missing = try store.load()
        let corrupt = Data("{\"schema_version\":1, broken owned state".utf8)
        try fixture.write(corrupt)
        let canaries = try tree(fixture.directory)
        let quarantined = try store.load()
        assertRecovery(quarantined, error: .invalidDocument)
        XCTAssertNotEqual(quarantined.revision, missing.revision)
        XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.main.path))
        XCTAssertEqual(try permission(fixture.recovery), 0o700)
        let artifacts = try recoveryBytes(fixture)
        XCTAssertEqual(artifacts.count, 1)
        XCTAssertEqual(Array(artifacts.values), [corrupt])
        let recoveredTree = try tree(fixture.directory)
        for _ in 0..<4 {
            let fresh = try GestureConfigurationStore(directoryURL: fixture.directory).load()
            assertRecovery(fresh)
            XCTAssertEqual(fresh.revision, quarantined.revision)
            XCTAssertEqual(try tree(fixture.directory), recoveredTree)
        }
        let repair = try knownDocument(id: "explicit-repair")
        let saved = try store.save(repair, expectedRevision: quarantined.revision)
        XCTAssertEqual(try document(saved).reexport(), repair.reexport())
        XCTAssertEqual(try recoveryBytes(fixture), artifacts)
        try FileManager.default.removeItem(at: fixture.main)
        assertRecovery(try GestureConfigurationStore(directoryURL: fixture.directory).load())
        XCTAssertEqual(try recoveryBytes(fixture), artifacts)
        try assertCanaries(canaries, fixture: fixture)
    }

    func testRecoveryRevisionCannotSilentlyRepairAnotherNewCorruptionDuringSave() throws {
        let fixture = try Fixture(); defer { fixture.cleanup() }
        let store = try GestureConfigurationStore(directoryURL: fixture.directory)
        let firstBad = Data("first malformed owned bytes".utf8)
        try fixture.write(firstBad)
        let oldRecovery = try store.load()
        assertRecovery(oldRecovery, error: .invalidDocument)
        let firstArtifacts = try recoveryBytes(fixture)
        let secondBad = Data("second malformed owned bytes".utf8)
        try fixture.write(secondBad)
        XCTAssertEqual(try Data(contentsOf: fixture.main), secondBad)
        assertError(.revisionConflict) { try store.save(knownDocument(), expectedRevision: oldRecovery.revision) }
        XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.main.path))
        let artifacts = try recoveryBytes(fixture)
        XCTAssertEqual(artifacts.count, 2)
        for (name, bytes) in firstArtifacts { XCTAssertEqual(artifacts[name], bytes) }
        XCTAssertTrue(artifacts.values.contains(secondBad))
        let fresh = try GestureConfigurationStore(directoryURL: fixture.directory).load()
        assertRecovery(fresh)
        _ = try store.save(knownDocument(id: "explicit-after-new-recovery"), expectedRevision: fresh.revision)
        XCTAssertEqual(try recoveryBytes(fixture), artifacts)
    }

    func testCorruptionDeliveredAtCheckpointIsQuarantinedAndRefusesTheSave() throws {
        let fixture = try Fixture(); defer { fixture.cleanup() }
        let initialStore = try GestureConfigurationStore(directoryURL: fixture.directory)
        let first = try initialStore.save(knownDocument(), expectedRevision: initialStore.load().revision)
        let corrupt = Data("corruption delivered after temporary fsync".utf8)
        let store = try GestureConfigurationStore(directoryURL: fixture.directory, beforeCommit: { try fixture.write(corrupt) })
        assertError(.revisionConflict) { try store.save(knownDocument(id: "desired"), expectedRevision: first.revision) }
        XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.main.path))
        XCTAssertEqual(Array(try recoveryBytes(fixture).values), [corrupt])
        assertRecovery(try GestureConfigurationStore(directoryURL: fixture.directory).load())
        XCTAssertEqual(try document(first).reexport(), try knownBytes())
        XCTAssertEqual(Set(try FileManager.default.contentsOfDirectory(atPath: fixture.directory.path)),
                       Set(["keep.txt", "keep.bin", ".bindings.lock", "bindings.json.corrupt"]))
    }

    func testPriorRecoveryArtifactSurvivesAnotherQuarantineWithoutCollisionOverwrite() throws {
        let fixture = try Fixture(); defer { fixture.cleanup() }
        try FileManager.default.createDirectory(at: fixture.recovery, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        let prior = fixture.recovery.appendingPathComponent("prior-artifact")
        let priorBytes = Data([0, 255, 42, 9])
        try Fixture.write(priorBytes, to: prior)
        let priorBefore = try tree(fixture.recovery)
        let newBad = Data("another corruption".utf8)
        try fixture.write(newBad)
        assertRecovery(try GestureConfigurationStore(directoryURL: fixture.directory).load(), error: .invalidDocument)
        let artifacts = try recoveryBytes(fixture)
        XCTAssertEqual(artifacts.count, 2)
        XCTAssertEqual(artifacts["prior-artifact"], priorBytes)
        XCTAssertTrue(artifacts.values.contains(newBad))
        XCTAssertEqual(try tree(fixture.recovery)["./prior-artifact"], priorBefore["./prior-artifact"])
    }

    func testExactFileBudgetSavesOneMiBAndQuarantinesEveryByteOfOversizedState() throws {
        let fixture = try Fixture(); defer { fixture.cleanup() }
        let prefix = Data(#"{"schema_version":1,"defaults":[],"overrides":[]}"#.utf8)
        let bytes = prefix + Data(repeating: 0x20, count: 1_048_576 - prefix.count)
        XCTAssertEqual(bytes.count, 1_048_576)
        let desired = try GestureConfigurationCodec.decode(bytes)
        let store = try GestureConfigurationStore(directoryURL: fixture.directory)
        let saved = try store.save(desired, expectedRevision: store.load().revision)
        XCTAssertEqual(try Data(contentsOf: fixture.main), bytes)
        XCTAssertEqual(try document(store.load()).reexport(), bytes)
        let oversized = bytes + Data([0x20])
        XCTAssertEqual(oversized.count, 1_048_577)
        try fixture.write(oversized)
        assertRecovery(try store.load(), error: .documentTooLarge)
        XCTAssertEqual(Array(try recoveryBytes(fixture).values), [oversized])
        XCTAssertEqual(try document(saved).reexport(), bytes)
        assertRecovery(try GestureConfigurationStore(directoryURL: fixture.directory).load())
        let evenLarger = oversized + Data(repeating: 0x20, count: 65_536)
        try fixture.write(evenLarger)
        assertRecovery(try store.load(), error: .documentTooLarge)
        let artifacts = try recoveryBytes(fixture)
        XCTAssertEqual(artifacts.count, 2)
        XCTAssertTrue(artifacts.values.contains(oversized))
        XCTAssertTrue(artifacts.values.contains(evenLarger), "Quarantine must preserve beyond the bounded detection read")
    }

    func testEmptyNonUTF8AndDuplicateOwnershipAreActualCorruptionNotMissing() throws {
        let known = #"{"input":{"platform":"macOS","surface":"paneChrome","pattern":{"family":"extraButton","value":"middle"}},"action":{"family":"keyboardAction","id":"action"},"disabled":false}"#
        let fixtures: [(Data, GestureConfigurationCodecError)] = [
            (Data(), .invalidDocument), (Data([255, 254, 0, 128]), .invalidDocument),
            (Data("{\"schema_version\":1,\"defaults\":[\(known),\(known)],\"overrides\":[]}".utf8), .duplicateInput(layer: .defaults)),
            (Data("{\"schema_version\":1,\"defaults\":[],\"overrides\":[\(known),\(known)]}".utf8), .duplicateInput(layer: .overrides)),
        ]
        for (bytes, error) in fixtures {
            let fixture = try Fixture(); defer { fixture.cleanup() }
            try fixture.write(bytes)
            let before = try tree(fixture.directory)
            assertRecovery(try GestureConfigurationStore(directoryURL: fixture.directory).load(), error: error)
            XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.main.path))
            XCTAssertEqual(Array(try recoveryBytes(fixture).values), [bytes])
            try assertCanaries(before, fixture: fixture)
        }
    }

    func testRealPermissionFailuresPreserveCorruptionAndPreviouslySavedBytes() throws {
        guard geteuid() != 0 else {
            return XCTFail("Permission-0555 controls require an unprivileged process; UID0 cannot certify them")
        }
        let fixture = try Fixture()
        defer {
            try? FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: fixture.directory.path)
            fixture.cleanup()
        }
        let store = try GestureConfigurationStore(directoryURL: fixture.directory)
        _ = try store.load()
        let corrupt = Data("recoverable denied quarantine".utf8)
        try fixture.write(corrupt)
        try FileManager.default.setAttributes([.posixPermissions: 0o555], ofItemAtPath: fixture.directory.path)
        let corruptBefore = try tree(fixture.directory)
        assertError(.quarantineFailed) { try store.load() }
        XCTAssertEqual(try tree(fixture.directory), corruptBefore)
        XCTAssertEqual(try Data(contentsOf: fixture.main), corrupt)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: fixture.directory.path)
        try fixture.write(knownBytes())
        let current = try store.load()
        try FileManager.default.setAttributes([.posixPermissions: 0o555], ofItemAtPath: fixture.directory.path)
        let beforeSave = try tree(fixture.directory)
        let checkpointStore = try GestureConfigurationStore(directoryURL: fixture.directory, beforeCommit: {
            XCTFail("Denied temporary-file creation must not reach the commit checkpoint")
        })
        assertError(.writeFailed) { try checkpointStore.save(knownDocument(id: "new"), expectedRevision: current.revision) }
        XCTAssertEqual(try tree(fixture.directory), beforeSave)
    }

    func testUnreadableMainThrowsReadFailureWithoutQuarantineOrEmptyFallback() throws {
        guard geteuid() != 0 else {
            return XCTFail("Permission-000 control requires an unprivileged process; UID0 cannot certify it")
        }
        let fixture = try Fixture(); defer { fixture.cleanup() }
        try fixture.write(knownBytes())
        let store = try GestureConfigurationStore(directoryURL: fixture.directory)
        _ = try store.load()
        let before = try tree(fixture.directory)
        try FileManager.default.setAttributes([.posixPermissions: 0], ofItemAtPath: fixture.main.path)
        defer { try? FileManager.default.setAttributes([.posixPermissions: 0o640], ofItemAtPath: fixture.main.path) }
        assertError(.readFailed) { try store.load() }
        XCTAssertEqual(try permission(fixture.main), 0)
        XCTAssertFalse(FileManager.default.fileExists(atPath: fixture.recovery.path))
        try FileManager.default.setAttributes([.posixPermissions: 0o640], ofItemAtPath: fixture.main.path)
        XCTAssertEqual(try tree(fixture.directory), before)
    }

    func testExistingLockModesRefuseWithoutRestoringPermissionsOrReplacingTheLock() throws {
        for mode in [0o644, 0o400] {
            let fixture = try Fixture()
            defer {
                try? FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: fixture.lock.path)
                fixture.cleanup()
            }
            let store = try GestureConfigurationStore(directoryURL: fixture.directory)
            let current = try store.save(knownDocument(), expectedRevision: store.load().revision)
            let lockInode = try inode(fixture.lock)
            try FileManager.default.setAttributes([.posixPermissions: mode], ofItemAtPath: fixture.lock.path)
            XCTAssertEqual(try permission(fixture.lock), mode, "Deliver the altered retained-lock mode")
            let before = try tree(fixture.directory)
            assertError(.invalidLockFile) { try store.load() }
            assertError(.invalidLockFile) {
                try store.save(knownDocument(id: "replacement"), expectedRevision: current.revision)
            }
            XCTAssertEqual(try permission(fixture.lock), mode, "Refusal must not restore revoked authorization")
            XCTAssertEqual(try inode(fixture.lock), lockInode)
            XCTAssertEqual(try tree(fixture.directory), before)
        }
    }

    func testExistingRecoveryDirectoryModesRefuseWithoutRestoringPermissionsOrChangingArtifacts() throws {
        for mode in [0o755, 0o500] {
            let fixture = try Fixture()
            defer {
                try? FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: fixture.recovery.path)
                fixture.cleanup()
            }
            let store = try GestureConfigurationStore(directoryURL: fixture.directory)
            _ = try store.load()
            try FileManager.default.createDirectory(at: fixture.recovery, withIntermediateDirectories: false,
                                                    attributes: [.posixPermissions: 0o700])
            try Fixture.write(Data("prior recovery artifact canary".utf8),
                              to: fixture.recovery.appendingPathComponent("prior-artifact"))
            let recovery = try store.load()
            assertRecovery(recovery)
            // A new corrupt main must remain in place when the recovery directory is not private/writable.
            try fixture.write(Data("corruption awaiting authorized recovery".utf8))
            try FileManager.default.setAttributes([.posixPermissions: mode], ofItemAtPath: fixture.recovery.path)
            XCTAssertEqual(try permission(fixture.recovery), mode, "Deliver the altered recovery-directory mode")
            let before = try tree(fixture.directory)
            assertError(.quarantineFailed) { try store.load() }
            assertError(.quarantineFailed) {
                try store.save(knownDocument(), expectedRevision: recovery.revision)
            }
            XCTAssertEqual(try permission(fixture.recovery), mode, "Refusal must not restore revoked authorization")
            XCTAssertEqual(try tree(fixture.directory), before)
        }
    }

    func testInvalidRecoveryPathsFailWithoutSeedingOrFollowingTheirTargets() throws {
        for kind in ["regular", "directory-link", "dangling-link", "fifo"] {
            let fixture = try Fixture(); defer { fixture.cleanup() }
            let store = try GestureConfigurationStore(directoryURL: fixture.directory)
            _ = try store.load()
            switch kind {
            case "regular": try Fixture.write(Data("protected recovery canary".utf8), to: fixture.recovery)
            case "directory-link":
                try FileManager.default.createSymbolicLink(atPath: fixture.recovery.path, withDestinationPath: fixture.directory.path)
            case "dangling-link":
                try FileManager.default.createSymbolicLink(atPath: fixture.recovery.path, withDestinationPath: "absent-recovery")
            default: XCTAssertEqual(mkfifo(fixture.recovery.path, mode_t(0o600)), 0)
            }
            let beforeMissing = try tree(fixture.directory)
            assertNonblockingError(.quarantineFailed, unblock: {
                let fd = open(fixture.recovery.path, O_RDWR | O_NONBLOCK | O_CLOEXEC)
                if fd >= 0 { _ = close(fd) }
            }) { try GestureConfigurationStore(directoryURL: fixture.directory).load() }
            XCTAssertEqual(try tree(fixture.directory), beforeMissing)
            try fixture.write(Data("bad main must survive invalid recovery location".utf8))
            let beforeCorrupt = try tree(fixture.directory)
            assertNonblockingError(.quarantineFailed, unblock: {
                let fd = open(fixture.recovery.path, O_RDWR | O_NONBLOCK | O_CLOEXEC)
                if fd >= 0 { _ = close(fd) }
            }) { try GestureConfigurationStore(directoryURL: fixture.directory).load() }
            XCTAssertEqual(try tree(fixture.directory), beforeCorrupt)
        }
    }

    func testFinalMainAndLockSymlinksDirectoriesAndFIFOsRefuseWithoutFollowing() throws {
        for isLock in [false, true] {
            for kind in ["symlink", "dangling", "directory", "fifo"] {
                let fixture = try Fixture(); defer { fixture.cleanup() }
                let store = try GestureConfigurationStore(directoryURL: fixture.directory)
                _ = try store.load()
                let selected = isLock ? fixture.lock : fixture.main
                if isLock { try FileManager.default.removeItem(at: selected) }
                switch kind {
                case "symlink":
                    try FileManager.default.createSymbolicLink(atPath: selected.path,
                                                              withDestinationPath: fixture.directory.appendingPathComponent("keep.txt").path)
                case "dangling":
                    try FileManager.default.createSymbolicLink(atPath: selected.path, withDestinationPath: "absent-target")
                case "directory": try FileManager.default.createDirectory(at: selected, withIntermediateDirectories: false)
                default: XCTAssertEqual(mkfifo(selected.path, mode_t(0o600)), 0)
                }
                let before = try tree(fixture.directory)
                assertNonblockingError(isLock ? .invalidLockFile : .notRegularFile, unblock: {
                    let fd = open(selected.path, O_RDWR | O_NONBLOCK | O_CLOEXEC)
                    if fd >= 0 { _ = close(fd) }
                }) { try GestureConfigurationStore(directoryURL: fixture.directory).load() }
                XCTAssertEqual(try tree(fixture.directory), before)
            }
        }
    }

    func testDirectoryURLAuthorityNULAndNonDirectoryRefusalsNeverCreateParents() throws {
        let fixture = try Fixture(); defer { fixture.cleanup() }
        var local = try XCTUnwrap(URLComponents(url: fixture.directory, resolvingAgainstBaseURL: false))
        local.host = "localhost"
        assertMissing(try GestureConfigurationStore(directoryURL: XCTUnwrap(local.url)).load())
        let before = try tree(fixture.directory)
        var foreign = local; foreign.host = "remote.invalid"
        var queried = local; queried.query = "fixture"
        var fragmented = local; fragmented.fragment = "fixture"
        var user = local; user.user = "fixture"
        var password = user; password.password = "fixture"
        var port = local; port.port = 123
        var encodedNUL = local; encodedNUL.percentEncodedPath += "%00suffix"
        let nulURL = try XCTUnwrap(encodedNUL.url)
        XCTAssertTrue(try XCTUnwrap(URLComponents(url: nulURL, resolvingAgainstBaseURL: false)).percentEncodedPath.contains("%00suffix"))
        let invalid = [try XCTUnwrap(URL(string: "https://example.invalid/store")),
                       try XCTUnwrap(URL(string: "relative-store")), try XCTUnwrap(foreign.url),
                       try XCTUnwrap(queried.url), try XCTUnwrap(fragmented.url), try XCTUnwrap(user.url),
                       try XCTUnwrap(password.url), try XCTUnwrap(port.url), nulURL,
                       URL(fileURLWithPath: fixture.directory.path + "\u{0000}suffix")]
        for url in invalid {
            XCTAssertThrowsError(try GestureConfigurationStore(directoryURL: url)) { error in
                XCTAssertEqual(error as? GestureConfigurationStoreError, .invalidDirectoryURL)
            }
        }
        let absent = fixture.directory.appendingPathComponent("no-parent/no-directory", isDirectory: true)
        let regular = fixture.directory.appendingPathComponent("keep.txt")
        let link = fixture.directory.appendingPathComponent("directory-link")
        let directoryLinkURL = fixture.directory.appendingPathComponent("directory-link", isDirectory: true)
        let dangling = fixture.directory.appendingPathComponent("dangling-directory")
        let fifo = fixture.directory.appendingPathComponent("directory.fifo")
        try FileManager.default.createSymbolicLink(atPath: link.path, withDestinationPath: fixture.directory.path)
        try FileManager.default.createSymbolicLink(atPath: dangling.path, withDestinationPath: "absent-directory")
        XCTAssertEqual(mkfifo(fifo.path, mode_t(0o600)), 0)
        let withLink = try tree(fixture.directory)
        for url in [absent, regular, link, directoryLinkURL, dangling] {
            XCTAssertThrowsError(try GestureConfigurationStore(directoryURL: url)) { error in
                XCTAssertEqual(error as? GestureConfigurationStoreError, .directoryUnavailable)
            }
        }
        assertNonblockingError(.directoryUnavailable, unblock: {
            let descriptor = open(fifo.path, O_RDWR | O_NONBLOCK | O_CLOEXEC)
            if descriptor >= 0 { _ = close(descriptor) }
        }) { try GestureConfigurationStore(directoryURL: fifo).load() }
        XCTAssertEqual(try tree(fixture.directory), withLink)
        XCTAssertFalse(FileManager.default.fileExists(atPath: absent.deletingLastPathComponent().path))
        try FileManager.default.removeItem(at: link)
        try FileManager.default.removeItem(at: dangling)
        try FileManager.default.removeItem(at: fifo)
        XCTAssertEqual(try tree(fixture.directory).filter { $0.key != "." }, before.filter { $0.key != "." })
    }

    func testLiteralPercent00OwnedDirectoryIsAllowedWithoutDoubleDecoding() throws {
        let fixture = try Fixture(); defer { fixture.cleanup() }
        let directory = fixture.directory.appendingPathComponent("literal%00", isDirectory: true)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
                                                attributes: [.posixPermissions: 0o700])
        let encoded = try XCTUnwrap(URLComponents(url: directory, resolvingAgainstBaseURL: false)).percentEncodedPath
        XCTAssertTrue(encoded.contains("literal%2500"))
        XCTAssertFalse(encoded.contains("%00"))
        let store = try GestureConfigurationStore(directoryURL: directory)
        let missing = try store.load()
        assertMissing(missing)
        let desired = try knownDocument()
        let saved = try store.save(desired, expectedRevision: missing.revision)
        XCTAssertEqual(try document(saved).reexport(), desired.reexport())
        XCTAssertEqual(try Data(contentsOf: directory.appendingPathComponent("bindings.json")), desired.reexport())
    }
}
