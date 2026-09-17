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

    func testPlaybackPresentationNamesPauseAndResumeActions() {
        let speaking = SpeechPlaybackPresentation(
            isActive: true, isPaused: false, preview: "A response")
        XCTAssertEqual(speaking.status, "Reading response aloud")
        XCTAssertEqual(speaking.toggleTitle, "Pause")
        XCTAssertEqual(speaking.toggleSymbol, "pause.fill")

        let paused = SpeechPlaybackPresentation(
            isActive: true, isPaused: true, preview: "A response")
        XCTAssertEqual(paused.status, "Reading paused")
        XCTAssertEqual(paused.toggleTitle, "Resume")
        XCTAssertEqual(paused.toggleSymbol, "play.fill")
    }

    @MainActor
    func testEmptySpeechCompletesImmediately() {
        var completed = false
        SpeechPlaybackController.shared.speak("   ") { completed = true }
        XCTAssertTrue(completed)
    }
}
