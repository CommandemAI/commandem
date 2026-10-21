import Foundation
import Darwin
import XCTest
@testable import CommandemMenuBar

final class PassiveMarkdownFileTests: XCTestCase {
    private struct Fixture {
        let directory: URL
        let project: URL

        init() throws {
            let temporary = FileManager.default.temporaryDirectory.path
            guard let canonical = realpath(temporary, nil) else { throw FixtureError.setup }
            defer { free(canonical) }
            directory = URL(fileURLWithPath: String(cString: canonical), isDirectory: true)
                .appendingPathComponent("passive-markdown-\(UUID().uuidString)", isDirectory: true)
            project = directory.appendingPathComponent("project", isDirectory: true)
            try FileManager.default.createDirectory(at: directory, withIntermediateDirectories: false,
                                                    attributes: [.posixPermissions: 0o700])
            try FileManager.default.createDirectory(at: project, withIntermediateDirectories: false,
                                                    attributes: [.posixPermissions: 0o700])
        }

        func write(_ bytes: Data, _ path: String = "note.md") throws -> URL {
            let file = project.appendingPathComponent(path)
            try FileManager.default.createDirectory(at: file.deletingLastPathComponent(),
                                                    withIntermediateDirectories: true,
                                                    attributes: [.posixPermissions: 0o700])
            try bytes.write(to: file)
            try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: file.path)
            return file
        }

        func cleanup() {
            do { try FileManager.default.removeItem(at: directory) }
            catch { XCTFail("Owned Markdown fixture cleanup failed") }
        }
    }

    private enum FixtureError: Error { case setup }

    private final class Attempt: @unchecked Sendable {
        private let lock = NSLock()
        private var error: Error?
        private var succeeded = false

        func finish(_ result: Swift.Result<PassiveMarkdownFile.Result, Error>) {
            lock.lock()
            defer { lock.unlock() }
            switch result {
            case .success: succeeded = true
            case .failure(let failure): error = failure
            }
        }

        func assertNonregular(file: StaticString = #filePath, line: UInt = #line) {
            lock.lock()
            defer { lock.unlock() }
            XCTAssertFalse(succeeded, file: file, line: line)
            XCTAssertEqual(error as? PassiveMarkdownFile.ReadError, .notRegularFile, file: file, line: line)
        }
    }

    private func assertRefused(_ root: String, _ path: String,
                               file: StaticString = #filePath, line: UInt = #line) {
        XCTAssertThrowsError(try PassiveMarkdownFile.read(root: root, relativePath: path),
                             file: file, line: line) { error in
            XCTAssertNotNil(error as? PassiveMarkdownFile.ReadError, file: file, line: line)
            if root.hasPrefix("/"), root.count > 1 {
                XCTAssertFalse(error.localizedDescription.contains(root), file: file, line: line)
            }
            XCTAssertFalse(error.localizedDescription.contains("private-target"), file: file, line: line)
        }
    }

    func testOrdinaryNestedMarkdownAndEmptyFile() throws {
        let fixture = try Fixture()
        defer { fixture.cleanup() }
        let original = Data("# Synthetic receipt\n\nA local note. 🌿\n".utf8)
        let file = try fixture.write(original, "docs/receipt.markdown")
        let result = try PassiveMarkdownFile.read(root: fixture.project.path, relativePath: "docs/receipt.markdown")
        XCTAssertEqual(result.text, String(data: original, encoding: .utf8))
        XCTAssertFalse(result.readTruncated)
        XCTAssertEqual(try Data(contentsOf: file), original)
        _ = try fixture.write(Data(), "empty.md")
        let empty = try PassiveMarkdownFile.read(root: fixture.project.path, relativePath: "empty.md")
        XCTAssertEqual(empty.text, "")
        XCTAssertFalse(empty.readTruncated)
    }

    func testRetainedRootSelectsItsOwnDocument() throws {
        let retained = try Fixture()
        defer { retained.cleanup() }
        let other = try Fixture()
        defer { other.cleanup() }
        _ = try retained.write(Data("retained project".utf8))
        _ = try other.write(Data("different project".utf8))
        XCTAssertEqual(try PassiveMarkdownFile.read(root: retained.project.path, relativePath: "note.md").text,
                       "retained project")
        assertRefused("", "note.md")
        assertRefused("project", "note.md")
    }

    func testRejectsAbsoluteTraversalMalformedPathsAndUnsupportedExtensions() throws {
        let fixture = try Fixture()
        defer { fixture.cleanup() }
        let file = try fixture.write(Data("synthetic text".utf8))
        for path in [file.path, "../note.md", "docs/../note.md", "./note.md", "docs//note.md",
                     "note.md/", "", "note.md\0.txt", "note.txt", "note.md.html"] {
            assertRefused(fixture.project.path, path)
        }
        assertRefused(fixture.project.path + "/../project", "note.md")
        assertRefused(fixture.project.path + "\0", "note.md")
        assertRefused("/", "note.md")
        assertRefused(fixture.project.path, "missing.md")
    }

    func testLegacyPathReadCanReachSymlinkTargetButPassiveReaderRefuses() throws {
        let fixture = try Fixture()
        defer { fixture.cleanup() }
        let target = fixture.directory.appendingPathComponent("private-target.md")
        let content = Data("synthetic outside-project control".utf8)
        try content.write(to: target)
        try FileManager.default.setAttributes([.posixPermissions: 0o600], ofItemAtPath: target.path)
        let link = fixture.project.appendingPathComponent("linked.md")
        try FileManager.default.createSymbolicLink(at: link, withDestinationURL: target)

        // Existing Files-pane IO uses FileHandle(forReadingAtPath:) followed
        // by readData(ofLength:). This receiving control demonstrates that the
        // synthetic target exists and that this path-based baseline follows it.
        let legacy = try XCTUnwrap(FileHandle(forReadingAtPath: link.path))
        defer { legacy.closeFile() }
        XCTAssertEqual(legacy.readData(ofLength: PassiveMarkdownFile.readByteLimit), content)
        assertRefused(fixture.project.path, "linked.md")
        XCTAssertEqual(try Data(contentsOf: target), content)
    }

    func testRejectsSymlinkedDirectoryAndRootAncestors() throws {
        let fixture = try Fixture()
        defer { fixture.cleanup() }
        _ = try fixture.write(Data("inside".utf8), "docs/note.md")
        try FileManager.default.createSymbolicLink(at: fixture.project.appendingPathComponent("alias"),
            withDestinationURL: fixture.project.appendingPathComponent("docs"))
        assertRefused(fixture.project.path, "alias/note.md")
        let rootAlias = fixture.directory.appendingPathComponent("root-alias")
        try FileManager.default.createSymbolicLink(at: rootAlias, withDestinationURL: fixture.project)
        assertRefused(rootAlias.path, "docs/note.md")
        assertRefused(rootAlias.appendingPathComponent("docs").path, "note.md")
    }

    func testRejectsDirectoriesAndFIFOWithoutWriter() throws {
        let fixture = try Fixture()
        defer { fixture.cleanup() }
        try FileManager.default.createDirectory(at: fixture.project.appendingPathComponent("directory.md"),
                                                withIntermediateDirectories: false)
        assertRefused(fixture.project.path, "directory.md")
        let fifo = fixture.project.appendingPathComponent("pipe.md")
        guard mkfifo(fifo.path, mode_t(0o600)) == 0 else { throw FixtureError.setup }
        // No writer exists during the observation. A timeout releases a
        // mistakenly blocking open and joins the reader so a red control does
        // not leave a parked worker behind in the host test process.
        let attempt = Attempt()
        let done = DispatchSemaphore(value: 0)
        let root = fixture.project.path
        DispatchQueue.global().async {
            attempt.finish(Swift.Result { try PassiveMarkdownFile.read(root: root, relativePath: "pipe.md") })
            done.signal()
        }
        let observed = done.wait(timeout: .now() + 2)
        if observed == .timedOut {
            let release = Darwin.open(fifo.path, O_RDWR | O_NONBLOCK | O_CLOEXEC)
            if release >= 0 {
                var byte: UInt8 = 97
                _ = Darwin.write(release, &byte, 1)
                _ = Darwin.close(release)
            }
            XCTAssertEqual(done.wait(timeout: .now() + 2), .success, "The owned FIFO reader must be joined")
        }
        XCTAssertEqual(observed, .success, "A FIFO must be refused without waiting for a writer")
        attempt.assertNonregular()
    }

    func testByteLimitDistinguishesExactBoundaryAndTruncation() throws {
        let fixture = try Fixture()
        defer { fixture.cleanup() }
        let limit = PassiveMarkdownFile.readByteLimit
        XCTAssertEqual(limit, 256 * 1024)
        _ = try fixture.write(Data(repeating: 97, count: limit), "exact.md")
        let exact = try PassiveMarkdownFile.read(root: fixture.project.path, relativePath: "exact.md")
        XCTAssertEqual(exact.text.utf8.count, limit)
        XCTAssertFalse(exact.readTruncated)
        _ = try fixture.write(Data(repeating: 98, count: limit + 31), "large.md")
        let large = try PassiveMarkdownFile.read(root: fixture.project.path, relativePath: "large.md")
        XCTAssertEqual(large.text.utf8.count, limit)
        XCTAssertTrue(large.readTruncated)
    }

    func testTruncationDropsOnlyIncompleteUTF8Scalar() throws {
        let fixture = try Fixture()
        defer { fixture.cleanup() }
        for width in 1...3 {
            let prefix = String(repeating: "a", count: PassiveMarkdownFile.readByteLimit - width)
            _ = try fixture.write(Data((prefix + "🌿after").utf8))
            let result = try PassiveMarkdownFile.read(root: fixture.project.path, relativePath: "note.md")
            XCTAssertEqual(result.text, prefix)
            XCTAssertTrue(result.readTruncated)
        }
    }

    func testRefusesNULAndInvalidUTF8IncludingInvalidTruncatedSuffix() throws {
        let fixture = try Fixture()
        defer { fixture.cleanup() }
        for bytes in [Data([97, 0, 98]), Data([0xFF]), Data([0xF0, 0x9F]), Data([0xC0, 0x80])] {
            _ = try fixture.write(bytes)
            assertRefused(fixture.project.path, "note.md")
        }
        var invalid = Data(repeating: 97, count: PassiveMarkdownFile.readByteLimit - 2)
        invalid.append(contentsOf: [0xF0, 0x80, 0x80, 0x80, 98])
        _ = try fixture.write(invalid)
        assertRefused(fixture.project.path, "note.md")
        var nulAtBoundary = Data(repeating: 97, count: PassiveMarkdownFile.readByteLimit - 1)
        nulAtBoundary.append(contentsOf: [0, 98])
        _ = try fixture.write(nulAtBoundary)
        assertRefused(fixture.project.path, "note.md")
    }
}
