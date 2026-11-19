import AppKit
import XCTest
@testable import CommandemMenuBar

/// A remote picture is a link where a media root exists and `[image: alt]`
/// where none does; the cached fragment must not cross that line.
final class TranscriptMediaFragmentKeyTests: XCTestCase {
    func testARemoteImageFragmentIsNotSharedAcrossMediaRoots() throws {
        let base = try MediaFixture.project()
        defer { try? FileManager.default.removeItem(at: base) }
        let message = CommandemChat.ChatMessage(role: "assistant", text: "![Chart](https://images.invalid/\(UUID().uuidString).png)")
        let without = TranscriptDoc.fragment(message, style: MediaFixture.style(root: nil)).string
        let with = TranscriptDoc.fragment(message, style: MediaFixture.style(root: base.appendingPathComponent("proj"))).string
        XCTAssertNotEqual(without, with, "no root: placeholder text; with a root: the link")
        let other = TranscriptDoc.fragment(message, style: MediaFixture.style(root: nil)).string
        XCTAssertEqual(without, other, "control: the same surface is still served from the cache")
    }
}
