import Foundation

// The spoken-confirmation loop, extracted from VoiceCommandPreview so it can
// be driven without audio (owner-accepted design 2026-11-28, Mission
// "Spoken alerts and voice authorization tested end to end"). The session
// owns the decision logic; the view only renders it. Every outside effect is
// injected: the recognizer result stream, the speaker, the playback state and
// the clock.

enum VoiceRecognitionEvent: Equatable {
    case partial(String)
    case final(String)
    case failed(message: String, lastPartial: String?)
}

@MainActor
protocol VoiceConfirmationListener: AnyObject {
    func start(onEvent: @escaping @MainActor (VoiceRecognitionEvent) -> Void)
    func cancel()
}

@MainActor
protocol VoiceConfirmationSpeaker: AnyObject {
    func speak(_ text: String, onFinish: @escaping () -> Void)
    func stop()
}

/// Playback state as the session needs it. `playbackStarts` is a monotonic
/// counter, so an utterance that began and ended inside one capture window is
/// still seen as an overlap.
@MainActor
protocol VoicePlaybackState: AnyObject {
    var isSpeaking: Bool { get }
    var playbackStarts: Int { get }
}

@MainActor
protocol VoiceConfirmationClock: AnyObject {
    /// Runs `action` once after `seconds`. The returned closure cancels it.
    func schedule(after seconds: TimeInterval,
                  _ action: @escaping @MainActor () -> Void) -> () -> Void
}

enum VoiceConfirmationDecision: Equatable {
    case execute
    case cancel
    case unrecognized(transcript: String, attempt: Int)
    case timedOut
    case discarded
}

@MainActor
final class VoiceConfirmationSession: ObservableObject {
    @Published private(set) var status = ""
    @Published private(set) var attempts = 0

    static let maxAttempts = 2
    static let gapAfterPromptSeconds: TimeInterval = 0.25
    /// Owner decision 2026-11-28: stop after 8 s with no decision, then offer
    /// "Listen again". Measured from listen start, not from the first partial.
    static let listenDeadlineSeconds: TimeInterval = 8

    private var command = VoiceCommand(kind: .queue, project: nil)
    private var listener: VoiceConfirmationListener?
    private var speaker: VoiceConfirmationSpeaker?
    private var playback: VoicePlaybackState?
    private var clock: VoiceConfirmationClock?
    private var actionable: () -> Bool = { false }
    private var onDecision: (VoiceConfirmationDecision) -> Void = { _ in }
    private var decide: (String, VoiceCommand) -> VoiceCommandConfirmation? =
        VoiceCommand.confirmation
    private var open = false
    private var token = 0
    private var cancelDeadline: (() -> Void)?
    private var startPlaybackCount = 0

    func configure(command: VoiceCommand,
                   listener: VoiceConfirmationListener,
                   speaker: VoiceConfirmationSpeaker,
                   playback: VoicePlaybackState,
                   clock: VoiceConfirmationClock,
                   actionable: @escaping () -> Bool,
                   decide: @escaping (String, VoiceCommand) -> VoiceCommandConfirmation? =
                       VoiceCommand.confirmation,
                   onDecision: @escaping (VoiceConfirmationDecision) -> Void) {
        self.command = command
        self.listener = listener
        self.speaker = speaker
        self.playback = playback
        self.clock = clock
        self.actionable = actionable
        self.decide = decide
        self.onDecision = onDecision
        open = true
    }

    /// Speak the prompt, then listen. Also the "Listen again" action.
    func begin() {
        guard open, actionable() else { return }
        token += 1
        endListening()
        status = ""
        let mine = token
        speaker?.speak(command.spokenConfirmationPrompt) { [weak self] in
            Task { @MainActor in self?.promptFinished(token: mine) }
        }
    }

    /// The card went away: no later event may decide anything.
    func close() {
        open = false
        token += 1
        endListening()
    }

    private func endListening() {
        cancelDeadline?()
        cancelDeadline = nil
        listener?.cancel()
    }

    /// True when any speech played, or is playing, since listening began.
    /// The microphone cannot tell the speaker's voice from the owner's, so
    /// such a capture is never allowed to decide.
    private var overlappedPlayback: Bool {
        guard let playback else { return false }
        return playback.isSpeaking || playback.playbackStarts != startPlaybackCount
    }

    private func promptFinished(token mine: Int) {
        guard open, token == mine, actionable() else { return }
        _ = clock?.schedule(after: Self.gapAfterPromptSeconds) { [weak self] in
            guard let self, self.open, self.token == mine, self.actionable() else { return }
            self.listen()
        }
    }

    private func listen() {
        guard open, actionable() else { return }
        token += 1
        let mine = token
        status = command.destructive
            ? "Listening for the full confirmation phrase…"
            : "Listening for \(command.confirmationHint) or cancel…"
        startPlaybackCount = playback?.playbackStarts ?? 0
        listener?.start { [weak self] event in
            self?.handle(event, token: mine)
        }
        cancelDeadline = clock?.schedule(after: Self.listenDeadlineSeconds) { [weak self] in
            guard let self, self.open, self.token == mine else { return }
            self.expire()
        }
    }

    private func expire() {
        token += 1
        endListening()
        status = "No answer heard. Tap Listen again."
        onDecision(.timedOut)
    }

    private func discard() {
        token += 1
        endListening()
        status = "Ignored: audio was playing. Tap Listen again."
        onDecision(.discarded)
    }

    private func handle(_ event: VoiceRecognitionEvent, token mine: Int) {
        guard open, token == mine, actionable() else { return }
        if overlappedPlayback { discard(); return }
        switch event {
        case .partial:
            // Display only. A partial is a guess that can still change.
            return
        case .final(let text):
            cancelDeadline?()
            cancelDeadline = nil
            decideTranscript(text)
        case .failed(let message, _):
            // An error never decides, whatever partial text came before it.
            token += 1
            endListening()
            status = message
        }
    }

    private func decideTranscript(_ transcript: String) {
        switch decide(transcript, command) {
        case .execute:
            onDecision(.execute)
        case .cancel:
            onDecision(.cancel)
        case nil:
            attempts += 1
            status = "I heard “\(transcript)”, not \(command.confirmationHint) or cancel."
            onDecision(.unrecognized(transcript: transcript, attempt: attempts))
            if attempts < Self.maxAttempts {
                token += 1
                let mine = token
                speaker?.speak(command.spokenReprompt) { [weak self] in
                    Task { @MainActor in self?.promptFinished(token: mine) }
                }
            }
        }
    }
}

// MARK: Production adapters

@MainActor
final class VoiceInputConfirmationListener: VoiceConfirmationListener {
    private let voice: VoiceInput
    private let project: String?

    init(voice: VoiceInput, project: String?) {
        self.voice = voice
        self.project = project
    }

    func start(onEvent: @escaping @MainActor (VoiceRecognitionEvent) -> Void) {
        // Final results only: the recognizer's partial-on-error and
        // partial-on-timeout fallbacks are off for authorization.
        voice.start(project: project, surface: "confirmation",
                    finalResultsOnly: true) { transcript, _ in
            onEvent(.final(transcript))
        }
    }

    func cancel() { voice.cancel() }
}

@MainActor
final class PlaybackConfirmationSpeaker: VoiceConfirmationSpeaker {
    private let controller: SpeechPlaybackController
    private let project: String?

    init(controller: SpeechPlaybackController, project: String?) {
        self.controller = controller
        self.project = project
    }

    func speak(_ text: String, onFinish: @escaping () -> Void) {
        controller.speak(text, project: project, surface: "confirmation",
                         action: "confirmation_prompt", onFinish: onFinish)
    }

    func stop() { controller.stop() }
}

extension SpeechPlaybackController: VoicePlaybackState {}

@MainActor
final class SystemConfirmationClock: VoiceConfirmationClock {
    func schedule(after seconds: TimeInterval,
                  _ action: @escaping @MainActor () -> Void) -> () -> Void {
        let task = Task { @MainActor in
            try? await Task.sleep(nanoseconds: UInt64(seconds * 1_000_000_000))
            guard !Task.isCancelled else { return }
            action()
        }
        return { task.cancel() }
    }
}
