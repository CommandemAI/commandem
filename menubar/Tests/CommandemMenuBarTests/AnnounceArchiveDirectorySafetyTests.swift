import Darwin
import Foundation
import XCTest
@testable import CommandemMenuBar

// Proposed existing-API discriminator only. All destinations are owned fixture paths.
final class AnnounceArchiveDirectorySafetyTests: XCTestCase {
    func testSymlinkArchiveDirectoryRefusesWithoutChangingOwnedSentinel() throws {
        let fm = FileManager.default
        let root = fm.temporaryDirectory.appendingPathComponent("archive-directory-safety-" + UUID().uuidString,
                                                               isDirectory: true)
        try fm.createDirectory(at: root, withIntermediateDirectories: false,
                               attributes: [.posixPermissions: 0o700])
        defer { try? fm.removeItem(at: root) }
        let sentinel = root.appendingPathComponent("owned-sentinel", isDirectory: true)
        try fm.createDirectory(at: sentinel, withIntermediateDirectories: false,
                               attributes: [.posixPermissions: 0o750])
        let marker = sentinel.appendingPathComponent("marker")
        let bytes = Data("owned sentinel content".utf8)
        try bytes.write(to: marker)
        let archive = root.appendingPathComponent("announce-archive", isDirectory: true)
        try fm.createSymbolicLink(at: archive, withDestinationURL: sentinel)
        var before = stat()
        XCTAssertEqual(lstat(sentinel.path, &before), 0)
        XCTAssertEqual(before.st_mode & mode_t(0o7777), mode_t(0o750))
        let now = Date(timeIntervalSince1970: 1_800_000_000)
        let record = Data("{\"fixture\":true}".utf8)

        // Healthy opposite: valid bytes append through the same public seam.
        let healthy = root.appendingPathComponent("healthy-archive", isDirectory: true)
        try AnnounceArchive.append(kind: .named, id: "healthy-directory-control", reason: .pruned,
                                   record: record, directory: healthy, now: now)
        XCTAssertTrue(fm.fileExists(atPath: AnnounceArchive.path(kind: .named, at: now, directory: healthy).path))

        XCTAssertThrowsError(try AnnounceArchive.append(kind: .named, id: "symlink-directory-control",
                                                       reason: .pruned, record: record,
                                                       directory: archive, now: now))
        var after = stat()
        XCTAssertEqual(lstat(sentinel.path, &after), 0)
        XCTAssertEqual(after.st_mode & mode_t(0o7777), before.st_mode & mode_t(0o7777))
        XCTAssertEqual(after.st_ino, before.st_ino)
        XCTAssertEqual(try Data(contentsOf: marker), bytes)
        XCTAssertEqual(try fm.contentsOfDirectory(atPath: sentinel.path).sorted(), ["marker"])
    }
}
