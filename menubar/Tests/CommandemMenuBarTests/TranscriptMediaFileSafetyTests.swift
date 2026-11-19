import AppKit
import XCTest
@testable import CommandemMenuBar

/// A hard link inside the project can alias a file outside it, and a path
/// check followed by a path-based stat can be raced. The file is opened
/// without following links and judged by fstat.
final class TranscriptMediaFileSafetyTests: XCTestCase {
    private var base: URL!
    private var root: URL { base.appendingPathComponent("proj") }

    override func setUpWithError() throws { base = try MediaFixture.project() }
    override func tearDown() { try? FileManager.default.removeItem(at: base) }

    func testAHardLinkToAnOutsideFileIsNotConfinedButAPlainFileIs() throws {
        let plain = try MediaFixture.png(root.appendingPathComponent("docs/plain.png"))
        let secret = try MediaFixture.png(base.appendingPathComponent("outside/secret.png"))
        let alias = root.appendingPathComponent("docs/alias.png")
        try FileManager.default.linkItem(at: secret, to: alias)
        XCTAssertNotNil(TranscriptMedia.confined(plain.path, root: root.path), "control: a plain file passes")
        XCTAssertNil(TranscriptMedia.confined(alias.path, root: root.path), "hard link: more than one name")
        XCTAssertNotNil(TranscriptQuickLook.confined(plain, roots: [root.path]))
        XCTAssertNil(TranscriptQuickLook.confined(alias, roots: [root.path]))
    }

    func testAFifoIsNeverOpened() throws {
        let fifo = root.appendingPathComponent("docs/pipe.png")
        XCTAssertEqual(mkfifo(fifo.path, 0o600), 0)
        XCTAssertNil(TranscriptMedia.confined(fifo.path, root: root.path))
        XCTAssertNil(TranscriptQuickLook.confined(fifo, roots: [root.path]))
    }
}
