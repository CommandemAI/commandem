import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

final class SettingsFilePublisherTests: XCTestCase {
    private static let seed = "lang = \"en\"\n"
    private static let changed = "lang = \"fr\"\n"

    private final class Fixture {
        let root: URL
        init() throws {
            root = FileManager.default.temporaryDirectory.appendingPathComponent(
                "settings-publisher-" + UUID().uuidString, isDirectory: true)
            try FileManager.default.createDirectory(at: root, withIntermediateDirectories: false,
                                                    attributes: [.posixPermissions: 0o700])
        }
        func cleanup() { try? FileManager.default.removeItem(at: root) }
        func file(_ group: String) throws -> URL {
            let directory = root.appendingPathComponent(group, isDirectory: true)
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
                                                    attributes: [.posixPermissions: 0o700])
            return directory.appendingPathComponent("settings.toml")
        }
        func seed(_ url: URL, mode: Int = 0o640) throws {
            try SettingsFilePublisherTests.seed.write(toFile: url.path, atomically: false, encoding: .utf8)
            try FileManager.default.setAttributes([.posixPermissions: mode], ofItemAtPath: url.path)
        }
    }

    // Exact previous SettingsFileEditor operations, not a guessed attribute oracle.
    private func originalSave(_ text: String, to path: URL) throws {
        let directory = (path.path as NSString).deletingLastPathComponent
        try? FileManager.default.createDirectory(atPath: directory, withIntermediateDirectories: true)
        try text.write(toFile: path.path, atomically: true, encoding: .utf8)
    }
    private func number(_ key: FileAttributeKey, of url: URL) throws -> UInt64 {
        let attributes = try FileManager.default.attributesOfItem(atPath: url.path)
        return try XCTUnwrap(attributes[key] as? NSNumber).uint64Value
    }
    private func lockURL(_ path: URL) -> URL { URL(fileURLWithPath: path.path + ".lck") }
    private func withHeldLock<T>(_ path: URL, _ operation: () throws -> T) throws -> T {
        let fd = Darwin.open(path.path, O_CREAT | O_RDWR | O_CLOEXEC, mode_t(0o644))
        guard fd >= 0 else { throw NSError(domain: NSPOSIXErrorDomain, code: Int(errno)) }
        defer { _ = Darwin.close(fd) }
        guard flock(fd, LOCK_EX | LOCK_NB) == 0 else {
            throw NSError(domain: NSPOSIXErrorDomain, code: Int(errno))
        }
        defer { _ = flock(fd, LOCK_UN) }
        return try operation()
    }
    private func replaceWithSameBytes(_ path: URL) throws {
        let replacement = path.deletingLastPathComponent().appendingPathComponent("replacement-" + UUID().uuidString)
        try Self.seed.write(toFile: replacement.path, atomically: false, encoding: .utf8)
        let oldInode = try number(.systemFileNumber, of: path)
        let freshInode = try number(.systemFileNumber, of: replacement)
        XCTAssertNotEqual(oldInode, freshInode, "fixture admission: distinct simultaneously existing inode required")
        guard Darwin.rename(replacement.path, path.path) == 0 else {
            throw NSError(domain: NSPOSIXErrorDomain, code: Int(errno))
        }
        XCTAssertEqual(try number(.systemFileNumber, of: path), freshInode)
    }

    func testHealthyPublicationMatchesOriginalFoundationBytesAndMode() throws {
        let f = try Fixture(); defer { f.cleanup() }
        let old = try f.file("old"), new = try f.file("new")
        try f.seed(old); try f.seed(new)
        let publisher = SettingsFilePublisher(path: new)
        let expected = try publisher.observe()
        try originalSave(Self.changed, to: old)
        let result = try publisher.publishValidated(expected: expected, bytes: Data(Self.changed.utf8))
        XCTAssertEqual(result.bytes, try Data(contentsOf: old))
        XCTAssertEqual(try Data(contentsOf: new), try Data(contentsOf: old))
        XCTAssertEqual(try number(.posixPermissions, of: new), try number(.posixPermissions, of: old))
    }

    func testMissingParentObservationDoesNotCreateAndValidatedPublishMatchesOriginal() throws {
        let f = try Fixture(); defer { f.cleanup() }
        let old = f.root.appendingPathComponent("old/a/b/settings.toml")
        let new = f.root.appendingPathComponent("new/a/b/settings.toml")
        let publisher = SettingsFilePublisher(path: new)
        XCTAssertEqual(try publisher.observe(), .absent)
        XCTAssertFalse(FileManager.default.fileExists(atPath: new.deletingLastPathComponent().path))
        try originalSave(Self.changed, to: old)
        let result = try publisher.publishValidated(expected: .absent, bytes: Data(Self.changed.utf8))
        XCTAssertEqual(result.bytes, try Data(contentsOf: old))
        XCTAssertEqual(try Data(contentsOf: new), try Data(contentsOf: old))
        XCTAssertEqual(try number(.posixPermissions, of: new), try number(.posixPermissions, of: old))
    }

    func testSameByteExternalInodeReplacementIsAdoptable() throws {
        let f = try Fixture(); defer { f.cleanup() }
        let old = try f.file("old"), new = try f.file("new")
        try f.seed(old); try f.seed(new)
        let publisher = SettingsFilePublisher(path: new)
        let accepted = try publisher.observe()
        try replaceWithSameBytes(old); try replaceWithSameBytes(new)
        let fresh = try publisher.observe()
        XCTAssertEqual(accepted, fresh, "adapter-style equality must allow same-byte inode replacement")
        XCTAssertTrue(accepted.hasSameSavedContents(as: fresh))
        try originalSave(Self.changed, to: old)
        let result = try publisher.publishValidated(expected: accepted, bytes: Data(Self.changed.utf8))
        XCTAssertEqual(result.bytes, try Data(contentsOf: old))
        XCTAssertEqual(try number(.posixPermissions, of: new), try number(.posixPermissions, of: old))
    }

    func testSameByteExternalModeChangeMatchesOriginalRatherThanConflicting() throws {
        let f = try Fixture(); defer { f.cleanup() }
        let old = try f.file("old"), new = try f.file("new")
        try f.seed(old, mode: 0o600); try f.seed(new, mode: 0o600)
        let publisher = SettingsFilePublisher(path: new)
        let accepted = try publisher.observe()
        for url in [old, new] { try FileManager.default.setAttributes([.posixPermissions: 0o640], ofItemAtPath: url.path) }
        XCTAssertEqual(try number(.posixPermissions, of: new), 0o640)
        XCTAssertEqual(accepted, try publisher.observe(), "adapter-style equality must allow same-byte mode replacement")
        try originalSave(Self.changed, to: old)
        let result = try publisher.publishValidated(expected: accepted, bytes: Data(Self.changed.utf8))
        XCTAssertEqual(result.bytes, try Data(contentsOf: old))
        XCTAssertEqual(try number(.posixPermissions, of: new), try number(.posixPermissions, of: old))
    }

    func testHeldPermanentLockRefusesWithoutWriteThenExplicitRetrySucceedsAndReleases() throws {
        let f = try Fixture(); defer { f.cleanup() }
        let file = try f.file("case"); try f.seed(file)
        let publisher = SettingsFilePublisher(path: file), sentinel = lockURL(file)
        let accepted = try publisher.observe()
        var sentinelInode: UInt64 = 0
        try withHeldLock(sentinel) {
            sentinelInode = try number(.systemFileNumber, of: sentinel)
            XCTAssertThrowsError(try publisher.publishValidated(expected: accepted, bytes: Data(Self.changed.utf8))) {
                XCTAssertEqual($0 as? SettingsFileStoreFailure, .busy)
            }
            XCTAssertEqual(try Data(contentsOf: file), Data(Self.seed.utf8))
            XCTAssertEqual(try number(.systemFileNumber, of: sentinel), sentinelInode)
        }
        let result = try publisher.publishValidated(expected: accepted, bytes: Data(Self.changed.utf8))
        XCTAssertEqual(result.bytes, Data(Self.changed.utf8))
        XCTAssertEqual(try number(.systemFileNumber, of: sentinel), sentinelInode)
        // Caller is immediately able to acquire the exact same permanent inode.
        try withHeldLock(sentinel) { XCTAssertEqual(try number(.systemFileNumber, of: sentinel), sentinelInode) }
    }

    func testChangedBytesRefuseAndPreserveExternalValueAndPermanentLock() throws {
        let f = try Fixture(); defer { f.cleanup() }
        let file = try f.file("case"); try f.seed(file)
        let publisher = SettingsFilePublisher(path: file), sentinel = lockURL(file)
        try withHeldLock(sentinel) { }
        let lockInode = try number(.systemFileNumber, of: sentinel)
        let accepted = try publisher.observe()
        let external = "lang = \"es\"\n"
        try originalSave(external, to: file)
        XCTAssertThrowsError(try publisher.publishValidated(expected: accepted, bytes: Data(Self.changed.utf8))) {
            XCTAssertEqual($0 as? SettingsFileStoreFailure, .conflict)
        }
        XCTAssertEqual(try Data(contentsOf: file), Data(external.utf8))
        XCTAssertEqual(try number(.systemFileNumber, of: sentinel), lockInode)
        try withHeldLock(sentinel) { }
    }

    func testAbsentAndEmptyRegularFileRemainDifferent() throws {
        let f = try Fixture(); defer { f.cleanup() }
        let file = try f.file("case")
        let publisher = SettingsFilePublisher(path: file)
        let absent = try publisher.observe()
        try "".write(toFile: file.path, atomically: false, encoding: .utf8)
        let empty = try publisher.observe()
        XCTAssertFalse(empty.hasSameSavedContents(as: absent))
        XCTAssertThrowsError(try publisher.publishValidated(expected: absent, bytes: Data(Self.changed.utf8))) {
            XCTAssertEqual($0 as? SettingsFileStoreFailure, .conflict)
        }
        XCTAssertEqual(try Data(contentsOf: file), Data())
        try FileManager.default.removeItem(at: file)
        XCTAssertThrowsError(try publisher.publishValidated(expected: empty, bytes: Data(Self.changed.utf8))) {
            XCTAssertEqual($0 as? SettingsFileStoreFailure, .conflict)
        }
        XCTAssertFalse(FileManager.default.fileExists(atPath: file.path))
    }

    func testSameBytesNoOpAdoptsFreshIdentityWithoutReplacingOrRewritingMode() throws {
        let f = try Fixture(); defer { f.cleanup() }
        let file = try f.file("case"); try f.seed(file)
        let publisher = SettingsFilePublisher(path: file)
        let accepted = try publisher.observe()
        try replaceWithSameBytes(file)
        try FileManager.default.setAttributes([.posixPermissions: 0o640], ofItemAtPath: file.path)
        let fresh = try publisher.observe(), inode = try number(.systemFileNumber, of: file)
        let result = try publisher.publishValidated(expected: accepted, bytes: Data(Self.seed.utf8))
        XCTAssertEqual(result, fresh)
        XCTAssertEqual(try number(.systemFileNumber, of: file), inode)
        XCTAssertEqual(try number(.posixPermissions, of: file), 0o640)
    }

    func testExistingLargeFileObservationDoesNotInventDraftValidationLoadCap() throws {
        let f = try Fixture(); defer { f.cleanup() }
        let file = try f.file("case")
        let bytes = Data(repeating: 65, count: (16 << 20) + 1)
        try bytes.write(to: file)
        let observation = try SettingsFilePublisher(path: file).observe()
        XCTAssertEqual(observation.bytes, bytes)
        // This is read semantics only; it does not grant >16MiB draft validation.
    }
}
