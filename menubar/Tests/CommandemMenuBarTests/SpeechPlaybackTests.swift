import AVFoundation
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

    func testLatePlaybackCallbackCannotOwnNewUtterance() {
        let old = AVSpeechUtterance(string: "old")
        let current = AVSpeechUtterance(string: "current")

        XCTAssertFalse(SpeechPlaybackCallbackFence.belongsToCurrent(old, current: current))
        XCTAssertTrue(SpeechPlaybackCallbackFence.belongsToCurrent(current, current: current))
        XCTAssertFalse(SpeechPlaybackCallbackFence.belongsToCurrent(old, current: nil))
    }

    func testCompletedResponsePlanRespectsAutoReadAndSpokenLoop() {
        XCTAssertNil(SpokenTurnFlow.responsePlan(
            text: "**Done**", autoRead: false, loopArmed: false))
        XCTAssertNil(SpokenTurnFlow.responsePlan(
            text: "   ", autoRead: true, loopArmed: true))

        XCTAssertEqual(SpokenTurnFlow.responsePlan(
            text: "**Done**", autoRead: true, loopArmed: false),
            SpokenTurnResponsePlan(speech: "Done", listenAfterPlayback: false))
        XCTAssertEqual(SpokenTurnFlow.responsePlan(
            text: "**Done**", autoRead: false, loopArmed: true),
            SpokenTurnResponsePlan(speech: "Done", listenAfterPlayback: true))
    }

    func testSpokenLoopCaptureOnlyBuildsEditableDraftText() {
        XCTAssertEqual(SpokenTurnFlow.draftText(base: "", transcript: "  hello  "),
                       "hello")
        XCTAssertEqual(SpokenTurnFlow.draftText(base: "Existing", transcript: "next"),
                       "Existing next")
        XCTAssertEqual(SpokenTurnFlow.draftText(base: "Existing ", transcript: "next"),
                       "Existing next")
        XCTAssertEqual(SpokenTurnFlow.draftText(base: "Existing", transcript: "   "),
                       "Existing")
    }

    @MainActor
    func testEmptySpeechCompletesImmediately() {
        var completed = false
        SpeechPlaybackController.shared.speak("   ") { completed = true }
        XCTAssertTrue(completed)
    }
}
