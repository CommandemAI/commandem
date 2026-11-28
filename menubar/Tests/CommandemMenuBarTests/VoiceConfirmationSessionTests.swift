import XCTest
@testable import CommandemMenuBar

/// The spoken-confirmation loop, driven with no audio: a scripted listener, a
/// fake speaker, a fake playback source and a manual clock. Mission "Spoken
/// alerts and voice authorization tested end to end", unit U2 (owner decisions
/// 2026-11-28: discard overlap with playback, 8 s deadline, final results
/// only, two-word phrases for state-changing commands).
@MainActor
final class VoiceConfirmationSessionTests: XCTestCase {
    final class Clock: VoiceConfirmationClock {
        private(set) var now: TimeInterval = 0
        private var pending: [(id: Int, due: TimeInterval, action: @MainActor () -> Void)] = []
        private var nextID = 0
        func schedule(after seconds: TimeInterval,
                      _ action: @escaping @MainActor () -> Void) -> () -> Void {
            nextID += 1
            let id = nextID
            pending.append((id, now + seconds, action))
            return { [weak self] in self?.pending.removeAll { $0.id == id } }
        }
        func advance(by seconds: TimeInterval) {
            let target = now + seconds
            while let next = pending.filter({ $0.due <= target }).min(by: { $0.due < $1.due }) {
                pending.removeAll { $0.id == next.id }
                now = next.due
                next.action()
            }
            now = target
        }
    }

    final class Listener: VoiceConfirmationListener {
        var onEvent: (@MainActor (VoiceRecognitionEvent) -> Void)?
        private(set) var starts = 0
        private(set) var cancels = 0
        func start(onEvent: @escaping @MainActor (VoiceRecognitionEvent) -> Void) {
            starts += 1
            self.onEvent = onEvent
        }
        func cancel() { cancels += 1; onEvent = nil }
        var isListening: Bool { onEvent != nil }
        func send(_ event: VoiceRecognitionEvent) { onEvent?(event) }
    }

    final class Speaker: VoiceConfirmationSpeaker, VoicePlaybackState {
        private(set) var spoken: [String] = []
        private var finish: (() -> Void)?
        var isSpeaking = false
        var playbackStarts = 0
        func speak(_ text: String, onFinish: @escaping () -> Void) {
            spoken.append(text)
            playbackStarts += 1
            isSpeaking = true
            finish = onFinish
        }
        func stop() { isSpeaking = false; finish = nil }
        /// The prompt finishes playing.
        func finishPrompt() {
            isSpeaking = false
            let done = finish
            finish = nil
            done?()
        }
        /// Some other speech (agent read-aloud) plays, as the shared controller would.
        func otherSpeechStarts() { playbackStarts += 1; isSpeaking = true }
        func otherSpeechEnds() { isSpeaking = false }
    }

    struct Rig {
        let session: VoiceConfirmationSession
        let listener: Listener
        let speaker: Speaker
        let clock: Clock
        let decisions: Box
    }
    final class Box { var list: [VoiceConfirmationDecision] = [] }

    private func rig(_ command: VoiceCommand,
                     actionable: @escaping () -> Bool = { true },
                     decide: ((String, VoiceCommand) -> VoiceCommandConfirmation?)? = nil) -> Rig {
        let session = VoiceConfirmationSession()
        let listener = Listener(), speaker = Speaker(), clock = Clock(), box = Box()
        session.configure(command: command, listener: listener, speaker: speaker,
                          playback: speaker, clock: clock, actionable: actionable,
                          decide: decide ?? VoiceCommand.confirmation,
                          onDecision: { box.list.append($0) })
        return Rig(session: session, listener: listener, speaker: speaker,
                   clock: clock, decisions: box)
    }

    /// Prompt, finish it, pass the 250 ms gap: the listener is now open.
    private func openListening(_ r: Rig) {
        r.session.begin()
        r.speaker.finishPrompt()
        // promptFinished hops through a Task; let it run.
        let exp = expectation(description: "prompt hop")
        Task { @MainActor in exp.fulfill() }
        wait(for: [exp], timeout: 1)
        r.clock.advance(by: 0.25)
    }

    private let queue = VoiceCommand(kind: .queue, project: nil)
    private let snooze = VoiceCommand(kind: .snoozeProject, project: "Pathem")
    private let stop = VoiceCommand(kind: .stopEverything, project: nil)

    // MARK: baseline flow

    func testFinalRunExecutesAReadOnlyCommand() {
        let r = rig(queue)
        openListening(r)
        XCTAssertTrue(r.listener.isListening)
        r.listener.send(.final("run"))
        XCTAssertEqual(r.decisions.list, [.execute])
    }

    func testUnrecognizedRepromptsOnceThenStops() {
        let r = rig(queue)
        openListening(r)
        r.listener.send(.final("run away"))
        XCTAssertEqual(r.decisions.list, [.unrecognized(transcript: "run away", attempt: 1)])
        XCTAssertEqual(r.speaker.spoken.count, 2, "one prompt plus one reprompt")
        r.speaker.finishPrompt()
        let exp = expectation(description: "hop")
        Task { @MainActor in exp.fulfill() }
        wait(for: [exp], timeout: 1)
        r.clock.advance(by: 0.25)
        r.listener.send(.final("maybe"))
        XCTAssertEqual(r.session.attempts, 2)
        XCTAssertEqual(r.speaker.spoken.count, 2, "no third prompt after two misses")
    }

    func testClosedSessionIgnoresLateResults() {
        let r = rig(queue)
        openListening(r)
        r.session.close()
        r.listener.send(.final("run"))
        XCTAssertEqual(r.decisions.list, [])
    }

    func testNotActionableIgnoresResults() {
        var live = true
        let r = rig(queue, actionable: { live })
        openListening(r)
        live = false
        r.listener.send(.final("run"))
        XCTAssertEqual(r.decisions.list, [])
    }

    // MARK: (a) discard captures that overlap playback

    func testCaptureOverlappingAgentSpeechIsDiscarded() {
        let r = rig(queue)
        openListening(r)
        r.speaker.otherSpeechStarts()
        r.listener.send(.final("yes"))
        XCTAssertEqual(r.decisions.list, [.discarded])
        XCTAssertFalse(r.listener.isListening)
    }

    func testSpeechThatStartedAndEndedInsideTheWindowStillDiscards() {
        let r = rig(queue)
        openListening(r)
        r.speaker.otherSpeechStarts()
        r.speaker.otherSpeechEnds()
        r.listener.send(.final("run"))
        XCTAssertEqual(r.decisions.list, [.discarded])
    }

    func testPlaybackFinishedBeforeListeningDoesNotDiscard() {
        let r = rig(queue)
        r.speaker.otherSpeechStarts()
        r.speaker.otherSpeechEnds()
        openListening(r)
        r.listener.send(.final("run"))
        XCTAssertEqual(r.decisions.list, [.execute])
    }

    // MARK: (b) 8 s deadline

    func testNoAnswerStopsAfterEightSecondsWithoutDeciding() {
        let r = rig(queue)
        openListening(r)
        r.clock.advance(by: 7.9)
        XCTAssertTrue(r.listener.isListening)
        r.clock.advance(by: 0.2)
        XCTAssertEqual(r.decisions.list, [.timedOut])
        XCTAssertFalse(r.listener.isListening)
        XCTAssertTrue(r.session.status.contains("Listen again"), r.session.status)
        r.listener.send(.final("run"))
        XCTAssertEqual(r.decisions.list, [.timedOut], "a late result decides nothing")
    }

    func testAnswerBeforeTheDeadlineCancelsIt() {
        let r = rig(queue)
        openListening(r)
        r.clock.advance(by: 3)
        r.listener.send(.final("run"))
        r.clock.advance(by: 10)
        XCTAssertEqual(r.decisions.list, [.execute])
    }

    // MARK: (c) final results only

    func testPartialNeverDecides() {
        let r = rig(queue)
        openListening(r)
        r.listener.send(.partial("run"))
        XCTAssertEqual(r.decisions.list, [])
    }

    func testRecognitionErrorDoesNotDeliverTheLastPartialAsADecision() {
        let r = rig(queue)
        openListening(r)
        r.listener.send(.failed(message: "boom", lastPartial: "run"))
        XCTAssertEqual(r.decisions.list, [])
    }

    // MARK: (d) two-word phrases for state-changing commands

    func testStateChangingCommandsRejectSingleWordAffirmatives() {
        for command in [snooze, VoiceCommand(kind: .openProject, project: "Pathem")] {
            for word in ["run", "yes", "confirm", "execute", "go"] {
                XCTAssertNil(VoiceCommand.confirmation(in: word, for: command),
                             "\(word) must not authorize \(command.kind)")
            }
            for phrase in ["run it", "execute it", "do it", "go ahead"] {
                XCTAssertEqual(VoiceCommand.confirmation(in: phrase, for: command), .execute)
            }
            XCTAssertEqual(VoiceCommand.confirmation(in: "cancel", for: command), .cancel)
            XCTAssertTrue(command.spokenConfirmationPrompt.contains("run it"))
            XCTAssertTrue(command.spokenReprompt.contains("run it"))
        }
    }

    func testReadOnlyCommandsKeepSingleWords() {
        for kind in [VoiceCommand.Kind.attention, .queue, .projectStatus] {
            let command = VoiceCommand(kind: kind, project: "Pathem")
            XCTAssertEqual(VoiceCommand.confirmation(in: "yes", for: command), .execute)
            XCTAssertEqual(VoiceCommand.confirmation(in: "run", for: command), .execute)
        }
    }

    func testSnoozeThroughTheLoopNeedsTwoWords() {
        let r = rig(snooze)
        openListening(r)
        r.listener.send(.final("run"))
        XCTAssertEqual(r.decisions.list, [.unrecognized(transcript: "run", attempt: 1)])
    }

    func testDestructiveStillNeedsTheFullPhraseThroughTheLoop() {
        let r = rig(stop)
        openListening(r)
        r.listener.send(.final("run it"))
        XCTAssertEqual(r.decisions.list, [.unrecognized(transcript: "run it", attempt: 1)])
    }

    func testNearMissesNeverAuthorizeThroughTheRealMatcher() {
        for phrase in ["run away", "running", "yes please", "runt", "I said run", "run run"] {
            XCTAssertNil(VoiceCommand.confirmation(in: phrase, for: queue), phrase)
        }
    }
}
