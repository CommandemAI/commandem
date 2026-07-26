import XCTest
@testable import CommandemMenuBar

// The "New" divider boundary contract + the last-read store round-trip.
final class ChatFollowTests: XCTestCase {
    private func msg(_ t: TimeInterval) -> CommandemChat.ChatMessage {
        CommandemChat.ChatMessage(role: "assistant", text: "m",
                                  timestamp: Date(timeIntervalSince1970: t))
    }

    func testDividerLandsAtTheReadBoundary() {
        let msgs = [msg(100), msg(200), msg(300)]
        let marker = Date(timeIntervalSince1970: 200)
        XCTAssertFalse(ChatTranscriptView.isNewBoundary(msgs, 0, marker: marker))
        XCTAssertFalse(ChatTranscriptView.isNewBoundary(msgs, 1, marker: marker),
                       "message AT the marker is read")
        XCTAssertTrue(ChatTranscriptView.isNewBoundary(msgs, 2, marker: marker))
    }

    func testNoMarkerOrAllReadMeansNoDivider() {
        let msgs = [msg(100), msg(200)]
        for i in msgs.indices {
            XCTAssertFalse(ChatTranscriptView.isNewBoundary(msgs, i, marker: nil))
            XCTAssertFalse(ChatTranscriptView.isNewBoundary(msgs, i,
                marker: Date(timeIntervalSince1970: 999)))
        }
    }

    func testEverythingNewShowsNoTopDivider() {
        // A divider above row 0 marks nothing findable -- suppressed.
        let msgs = [msg(100), msg(200)]
        XCTAssertFalse(ChatTranscriptView.isNewBoundary(msgs, 0,
            marker: Date(timeIntervalSince1970: 50)))
    }

    func testLastReadRoundTrip() {
        let proj = "commandem-test-lastread-\u{1}hermetic"
        defer { UserDefaults.standard.removeObject(forKey: "commandem.chatLastRead.\(proj)") }
        XCTAssertNil(ChatLastRead.get(proj))
        let d = Date(timeIntervalSince1970: 1_753_500_000)
        ChatLastRead.set(proj, d)
        XCTAssertEqual(ChatLastRead.get(proj)?.timeIntervalSince1970, d.timeIntervalSince1970)
    }
}
