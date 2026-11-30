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
        let suiteName = "commandem.test.speech.\(UUID().uuidString)"
        let suite = ScratchDefaults(suiteName: suiteName)!
        defer { suite.removePersistentDomain(forName: suiteName) }
        SpeechPlaybackController(defaults: suite).speak("   ") { completed = true }
        XCTAssertTrue(completed)
    }

    @MainActor
    func testSpeakReadsInjectedDefaultsNeverTheRealPreferences() {
        let suiteName = "commandem.test.speech.\(UUID().uuidString)"
        let suite = ScratchDefaults(suiteName: suiteName)!
        defer { suite.removePersistentDomain(forName: suiteName) }
        suite.set("com.example.voice", forKey: SpeechPlaybackPrefs.voiceKey)
        suite.set(0.31, forKey: SpeechPlaybackPrefs.rateKey)
        suite.set(0.42, forKey: SpeechPlaybackPrefs.volumeKey)
        let controller = SpeechPlaybackController(defaults: suite)
        let settings = controller.currentSettings()
        XCTAssertEqual(settings.voiceID, "com.example.voice")
        XCTAssertEqual(settings.rate, 0.31)
        XCTAssertEqual(settings.volume, 0.42)
        var completed = false
        controller.speak("   ") { completed = true }
        XCTAssertTrue(completed)
    }
}
