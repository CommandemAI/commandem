import XCTest
@testable import CommandemMenuBar

/// `announce --command compact` reaches the chat as a bare "/compact" (the
/// composer Compact button's own text), never inside the operator-note header.
final class AnnounceCommandWireTests: XCTestCase {
    private func record(command: String?, message: String = "/compact") -> AnnounceRecord {
        AnnounceRecord(id: "a1", project: "P", message: message, draft: nil, created_at: nil,
                       to: "claude@11111111-1111-4111-8111-111111111111", command: command)
    }

    func testCompactIsSentBare() {
        XCTAssertEqual(AnnounceWatch.wire(for: record(command: "compact"), composed: "[operator] /compact"), .bare("/compact"))
    }

    func testUnknownCommandIsNeverSentAsText() {
        XCTAssertEqual(AnnounceWatch.wire(for: record(command: "clear", message: "/clear"), composed: "[operator] /clear"), .none)
        XCTAssertEqual(AnnounceWatch.wire(for: record(command: "", message: "/x"), composed: "[operator] /x"), .none)
    }

    func testAnOrdinaryNoteKeepsItsHeader() {
        XCTAssertEqual(AnnounceWatch.wire(for: record(command: nil, message: "hi"), composed: "[operator] hi"), .note("[operator] hi"))
    }
}
