import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

/// Filesystem controls only. Actual re-exec/Bundle/domain/exit behavior is
/// qualified separately by the parked native startup and existing kill probes.
final class HarnessPrefsExternalAliasTests: XCTestCase {
    private func physical(_ url: URL) throws -> URL {
        guard let pointer = realpath(url.path, nil) else { throw POSIXError(.ENOENT) }
        defer { free(pointer) }
        return URL(fileURLWithPath: String(cString: pointer))
    }

    private func fixture() throws -> (root: URL, bundle: URL, executable: URL) {
        let root = FileManager.default.temporaryDirectory
            .appendingPathComponent("harness-alias-fixture-" + UUID().uuidString, isDirectory: true)
        let bundle = root.appendingPathComponent("Fixture.app", isDirectory: true)
        let directory = bundle.appendingPathComponent("Contents/MacOS", isDirectory: true)
        try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: true,
                                                attributes: [.posixPermissions: 0o700])
        let executable = directory.appendingPathComponent("FixtureApp")
        try Data("inert fixture, never executed\n".utf8).write(to: executable)
        try FileManager.default.setAttributes([.posixPermissions: 0o700], ofItemAtPath: executable.path)
        return (try physical(root), try physical(bundle), try physical(executable))
    }

    func testAliasesArePrivatePerRunOutsideBundleAndSeedAndLeaveBundleBytesIdentical() throws {
        let f = try fixture(); defer { try? FileManager.default.removeItem(at: f.root) }
        let before = try Data(contentsOf: f.executable)
        let beforeNames = try FileManager.default.subpathsOfDirectory(atPath: f.bundle.path).sorted()
        let first = try HarnessPrefsIsolation.createAlias(forExecutable: f.executable.path)
        defer { HarnessPrefsIsolation.removeAlias(first) }
        let second = try HarnessPrefsIsolation.createAlias(forExecutable: f.executable.path)
        defer { HarnessPrefsIsolation.removeAlias(second) }
        XCTAssertNotEqual(first.directory, second.directory)
        XCTAssertEqual(URL(fileURLWithPath: first.path).lastPathComponent, "FixtureApp-harness")
        for alias in [first, second] {
            XCTAssertFalse(alias.path.hasPrefix(f.root.path + "/"), "Alias must be outside the entire seed, including seed/tmp")
            XCTAssertEqual(URL(fileURLWithPath: alias.directory).deletingLastPathComponent().path,
                           try HarnessPrefsIsolation.systemTemporaryDirectory())
            var info = stat()
            XCTAssertEqual(lstat(alias.directory, &info), 0)
            XCTAssertEqual(info.st_uid, getuid())
            XCTAssertEqual(info.st_mode & 0o777, 0o700)
            XCTAssertEqual(alias.target, f.executable.path)
            XCTAssertEqual(try FileManager.default.destinationOfSymbolicLink(atPath: alias.path), alias.target)
        }
        XCTAssertEqual(try Data(contentsOf: f.executable), before)
        XCTAssertEqual(try FileManager.default.subpathsOfDirectory(atPath: f.bundle.path).sorted(), beforeNames)
        XCTAssertTrue(HarnessPrefsIsolation.removeAlias(first))
        XCTAssertFalse(FileManager.default.fileExists(atPath: first.directory))
        XCTAssertTrue(FileManager.default.fileExists(atPath: second.path), "One run's cleanup must leave the other run alone")
    }

    func testPostExecOwnershipRejectsInsideBundleAndChangedTargetsWithoutDeletingThem() throws {
        let f = try fixture(); defer { try? FileManager.default.removeItem(at: f.root) }
        let alias = try HarnessPrefsIsolation.createAlias(forExecutable: f.executable.path)
        defer { HarnessPrefsIsolation.removeAlias(alias) }
        XCTAssertNotNil(HarnessPrefsIsolation.ownedAlias(at: alias.path, executable: alias.target))
        XCTAssertNil(HarnessPrefsIsolation.ownedAlias(at: alias.path, executable: "/usr/bin/true"))
        let foreign = f.executable.path + "-harness"
        XCTAssertEqual(symlink(alias.target, foreign), 0)
        XCTAssertNil(HarnessPrefsIsolation.ownedAlias(at: foreign, executable: alias.target))
        XCTAssertTrue(FileManager.default.fileExists(atPath: foreign))
        XCTAssertEqual(unlink(alias.path), 0)
        XCTAssertEqual(symlink("/usr/bin/true", alias.path), 0)
        XCTAssertFalse(HarnessPrefsIsolation.removeAlias(alias), "A replaced alias must not be deleted as ours")
        XCTAssertEqual(try FileManager.default.destinationOfSymbolicLink(atPath: alias.path), "/usr/bin/true")
        XCTAssertEqual(unlink(alias.path), 0)
        XCTAssertEqual(symlink(alias.target, alias.path), 0) // Restore this fixture's actual canonical target.
    }
}
