import XCTest
@testable import CommandemMenuBar

final class SpeechPlaybackTests: XCTestCase {
    func testPlainTextRemovesMarkdownPresentation() {
        XCTAssertEqual(SpeechText.plainText(from: "**Ready** with `commandem status`."),
                       "Ready with commandem status.")
    }

    func testPlainTextTrimsAndPreservesMalformedInput() {
        XCTAssertEqual(SpeechText.plainText(from: "  ordinary response  "), "ordinary response")
        XCTAssertEqual(SpeechText.plainText(from: "   "), "")
    }

    @MainActor
    func testEmptySpeechCompletesImmediately() {
        var completed = false
        SpeechPlaybackController.shared.speak("   ") { completed = true }
        XCTAssertTrue(completed)
    }
}
