import AVFoundation
import OSLog
import Speech
import SwiftUI

enum VoiceCaptureOutcome: Equatable {
    case none
    case deliver(String)
    case fail(String)
}

enum VoiceCaptureEndpoint {
    /// Long enough for a natural phrase break, short enough that dictation
    /// feels complete without requiring a second press of the microphone.
    static let silenceDelayNanoseconds: UInt64 = 1_600_000_000

    static func shouldArm(for transcript: String, isFinal: Bool) -> Bool {
        !isFinal && !transcript.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty
    }
}

/// Keeps recognition completion deterministic. SFSpeechRecognizer may send a
/// final result after endAudio(), an error instead, or neither. The UI must wait
/// for that callback without ever delivering the same utterance twice.
struct VoiceCaptureFinalizer {
    private(set) var partial = ""
    private(set) var completed = false
    /// Dictation may fall back to the last partial when the recognizer errors
    /// or never sends a final result. An authorization capture must not: a
    /// partial is a guess that can still change (owner decision 2026-11-28).
    var deliversPartialFallback = true

    mutating func reset() {
        partial = ""
        completed = false
    }

    mutating func updatePartial(_ text: String) {
        guard !completed else { return }
        let trimmed = text.trimmingCharacters(in: .whitespacesAndNewlines)
        if !trimmed.isEmpty { partial = trimmed }
    }

    mutating func final(_ text: String) -> VoiceCaptureOutcome {
        updatePartial(text)
        return deliverPartial(or: "No speech was detected. Check the selected microphone and try again.")
    }

    mutating func failed(_ message: String) -> VoiceCaptureOutcome {
        guard deliversPartialFallback else { return failWithoutDelivery(message) }
        return deliverPartial(or: message)
    }

    mutating func timedOut() -> VoiceCaptureOutcome {
        let message = "No speech was detected. Check the selected microphone and try again."
        guard deliversPartialFallback else { return failWithoutDelivery(message) }
        return deliverPartial(or: message)
    }

    private mutating func failWithoutDelivery(_ message: String) -> VoiceCaptureOutcome {
        guard !completed else { return .none }
        completed = true
        return .fail(message)
    }

    private mutating func deliverPartial(or message: String) -> VoiceCaptureOutcome {
        guard !completed else { return .none }
        completed = true
        if !partial.isEmpty { return .deliver(partial) }
        return .fail(message)
    }
}

// VoiceInput: on-device dictation for the composer (owner ask 2026-07-29).
//
// Doctrine fit: Apple's SFSpeechRecognizer with requiresOnDeviceRecognition
// = true keeps audio on the machine -- no cloud, no key, no provider -- the
// same sovereignty line as the `apple` LLM/embedding providers. If
// on-device recognition isn't available for the locale we DON'T silently
// fall back to Apple's servers; we say so and stay off. macOS dictation
// (fn-fn) still works everywhere as the zero-integration path; this exists
// so the composer has a visible, in-app control with live partial text.
@MainActor
final class VoiceInput: ObservableObject {
    @Published private(set) var listening = false
    @Published private(set) var finishing = false
    @Published private(set) var partial = ""
    @Published private(set) var error = ""

    private static let logger = Logger(subsystem: "com.scarcrux.commandem.menubar",
                                       category: "VoiceCapture")
    private let recognizer = SFSpeechRecognizer(locale: Locale.current)
    private var task: SFSpeechRecognitionTask?
    private var request: SFSpeechAudioBufferRecognitionRequest?
    private let engine = AVAudioEngine()
    private var tapInstalled = false
    private var finalizer = VoiceCaptureFinalizer()
    private var onFinal: ((String, String) -> Void)?
    private var finishFallback: Task<Void, Never>?
    private var silenceEndpoint: Task<Void, Never>?
    private var captureGeneration = 0
    private var evidenceID = ""
    private var evidenceProject: String?
    private var evidenceSurface = "composer"
    private var captureStartedAt: ContinuousClock.Instant?

    /// True when dictation can run at all (recognizer present + supported).
    var available: Bool { recognizer?.isAvailable ?? false }

    /// start asks permission (once), then streams mic audio into the
    /// recognizer, publishing partial text as it goes. onFinal receives the
    /// best transcription when the user stops.
    func start(project: String? = nil, surface: String = "composer",
               finalResultsOnly: Bool = false,
               onFinal: @escaping (String, String) -> Void) {
        guard !listening, !finishing else { return }
        cancel()
        captureGeneration += 1
        let generation = captureGeneration
        evidenceID = VoiceInteractionEvidence.newID()
        evidenceProject = project
        evidenceSurface = surface
        self.onFinal = onFinal
        finalizer.reset()
        finalizer.deliversPartialFallback = !finalResultsOnly
        partial = ""
        error = ""
        // macOS does NOT reliably raise the Microphone TCC prompt just because
        // AVAudioEngine.inputNode starts -- so request microphone access
        // EXPLICITLY first. Without it the engine "starts" but the mic delivers
        // only silence: no partial text, no error -- the "I tested it and nothing
        // happened" symptom. Speech authorization is separate (below).
        AVCaptureDevice.requestAccess(for: .audio) { [weak self] micOK in
            Task { @MainActor in
                guard let self else { return }
                guard self.captureGeneration == generation else { return }
                guard micOK else {
                    self.record(stage: "authorization", source: "microphone",
                                outcome: "denied", failureClass: nil, attempt: 1)
                    self.error = "Microphone access denied. Enable it in System Settings > Privacy & Security > Microphone."
                    Self.logger.error("Microphone authorization denied")
                    self.releasePendingCallback()
                    return
                }
                self.record(stage: "authorization", source: "microphone",
                            outcome: "granted", attempt: 1)
                Self.logger.info("Microphone authorization granted")
                SFSpeechRecognizer.requestAuthorization { status in
                    Task { @MainActor in
                        guard self.captureGeneration == generation else { return }
                        guard status == .authorized else {
                            self.record(stage: "authorization", source: "speech_recognizer",
                                        outcome: status == .denied ? "denied" : "unavailable",
                                        attempt: 2)
                            self.error = "Speech recognition not authorized (System Settings > Privacy & Security > Speech Recognition)."
                            Self.logger.error("Speech authorization unavailable: \(String(describing: status), privacy: .public)")
                            self.releasePendingCallback()
                            return
                        }
                        self.record(stage: "authorization", source: "speech_recognizer",
                                    outcome: "granted", attempt: 2)
                        self.begin(generation: generation)
                    }
                }
            }
        }
    }

    private func begin(generation: Int) {
        guard let recognizer, recognizer.isAvailable else {
            recordFailure("recognizer_unavailable", source: "speech_recognizer")
            error = "Speech recognition unavailable for \(Locale.current.identifier)."
            Self.logger.error("Speech recognizer unavailable")
            releasePendingCallback()
            return
        }
        let req = SFSpeechAudioBufferRecognitionRequest()
        req.shouldReportPartialResults = true
        // ON-DEVICE ONLY: never ship audio to Apple's servers from a tool
        // whose pitch is that your work stays on your machine.
        if recognizer.supportsOnDeviceRecognition {
            req.requiresOnDeviceRecognition = true
        } else {
            recordFailure("on_device_unavailable", source: "speech_recognizer")
            error = "On-device dictation isn't available for this locale; not using cloud recognition."
            Self.logger.error("On-device recognition unsupported for current locale")
            releasePendingCallback()
            return
        }
        request = req

        // Route the engine to the user's chosen input device (else the system
        // default). A no-op when no preference is set or it can't be resolved.
        do {
            try MicDevices.applyPreferred(to: engine)
        } catch {
            recordFailure("input_route", source: "microphone")
            self.error = error.localizedDescription
            Self.logger.error("Input routing failed: \(error.localizedDescription, privacy: .public)")
            releasePendingCallback()
            return
        }

        let input = engine.inputNode
        // Use the hardware-side format. AVAudioInputNode performs no format
        // conversion, so a stale output format after selecting a USB mic (for
        // example 48 kHz default -> 96 kHz Yeti) makes installTap fault.
        let format = input.inputFormat(forBus: 0)
        // A missing/misconfigured input device reports a 0 sample rate; installing
        // a tap on it yields no audio. Fail LOUD instead of silently.
        guard format.sampleRate > 0, format.channelCount > 0 else {
            recordFailure("input_format", source: "microphone")
            error = "No usable microphone input. Pick a device in Settings ▸ Audio ▸ Input & dictation, or check System Settings ▸ Sound ▸ Input."
            Self.logger.error("Input format is unusable: rate=\(format.sampleRate, privacy: .public) channels=\(format.channelCount, privacy: .public)")
            releasePendingCallback()
            return
        }
        do {
            if #available(macOS 27.0, *) {
                let frames = AVAudioFrameCount(format.sampleRate * 0.1)
                try input.installAudioTap(onBus: 0, bufferSize: frames, format: format) {
                    buffer, _ in
                    req.append(AVAudioPCMBuffer(copying: buffer))
                }
            } else {
                input.installTap(onBus: 0, bufferSize: 1024, format: format) { buffer, _ in
                    req.append(buffer)
                }
            }
            tapInstalled = true
            engine.prepare()
            try engine.start()
        } catch {
            recordFailure("engine_start", source: "microphone")
            self.error = "Microphone unavailable: \(error.localizedDescription)"
            removeTap()
            Self.logger.error("Audio engine start failed: \(error.localizedDescription, privacy: .public)")
            releasePendingCallback()
            return
        }
        listening = true
        captureStartedAt = .now
        record(stage: "capture_started", source: "microphone", outcome: "started")
        Self.logger.info("Capture started: rate=\(format.sampleRate, privacy: .public) channels=\(format.channelCount, privacy: .public)")
        task = recognizer.recognitionTask(with: req) { [weak self] result, err in
            Task { @MainActor in
                guard let self else { return }
                guard self.captureGeneration == generation else { return }
                if let result {
                    self.partial = result.bestTranscription.formattedString
                    self.finalizer.updatePartial(self.partial)
                    if result.isFinal {
                        Self.logger.info("Final transcript received: characters=\(self.partial.count, privacy: .public)")
                        self.resolve(self.finalizer.final(self.partial), recognizedOutcome: "completed")
                    } else if VoiceCaptureEndpoint.shouldArm(for: self.partial, isFinal: false) {
                        self.armSilenceEndpoint(generation: generation)
                    }
                }
                if let err {
                    Self.logger.error("Recognition ended with error: \(err.localizedDescription, privacy: .public)")
                    self.resolve(self.finalizer.failed("Speech recognition failed: \(err.localizedDescription)"),
                                 recognizedOutcome: "partial")
                }
            }
        }
    }

    /// Stops recording but keeps the recognition task alive long enough to
    /// return its final transcript. A bounded fallback preserves the latest
    /// partial when the framework never emits an isFinal result.
    func stop() {
        guard listening || engine.isRunning else { return }
        silenceEndpoint?.cancel()
        silenceEndpoint = nil
        stopAudio()
        request?.endAudio()
        listening = false
        finishing = true
        Self.logger.info("Audio ended; waiting for final recognition result")
        finishFallback?.cancel()
        let generation = captureGeneration
        finishFallback = Task { [weak self] in
            try? await Task.sleep(nanoseconds: 1_500_000_000)
            guard !Task.isCancelled, let self else { return }
            guard self.captureGeneration == generation else { return }
            Self.logger.notice("Final recognition callback timed out; using best partial")
            self.resolve(self.finalizer.timedOut(), recognizedOutcome: "partial")
        }
    }

    /// Discards an in-flight capture (for teardown or a fresh start).
    func cancel() {
        let wasActive = onFinal != nil || listening || finishing
        if wasActive, !evidenceID.isEmpty {
            record(stage: "cancelled", source: "microphone", outcome: "cancelled")
        }
        captureGeneration += 1
        silenceEndpoint?.cancel()
        silenceEndpoint = nil
        finishFallback?.cancel()
        finishFallback = nil
        stopAudio()
        request?.endAudio()
        task?.cancel()
        task = nil
        request = nil
        onFinal = nil
        // @Published sends on every assignment, equal value or not: write only
        // on change so an idle cancel() invalidates no observing view.
        if listening { listening = false }
        if finishing { finishing = false }
        evidenceID = ""
        evidenceProject = nil
        captureStartedAt = nil
    }

    /// `cancel()` for `.onDisappear`. A disappear action can run inside
    /// AppKit's layout pass, where a synchronous @Published write raises
    /// "layout requested while layout in progress". Idle: cancel() writes
    /// nothing, so it runs now. Active: run on the next main turn, and only if
    /// no newer capture started meanwhile (the generation is unchanged).
    func cancelDeferred() {
        guard onFinal != nil || listening || finishing else { cancel(); return }
        let generation = captureGeneration
        Task { @MainActor [weak self] in
            guard let self, self.captureGeneration == generation else { return }
            self.cancel()
        }
    }

    private func releasePendingCallback() {
        silenceEndpoint?.cancel()
        silenceEndpoint = nil
        onFinal = nil
        request = nil
        evidenceID = ""
        evidenceProject = nil
        captureStartedAt = nil
    }

    /// Each new partial pushes the endpoint forward. Once speech has begun and
    /// no updated recognition arrives for the pause interval, finish capture
    /// exactly as if the user pressed the active microphone control.
    private func armSilenceEndpoint(generation: Int) {
        silenceEndpoint?.cancel()
        silenceEndpoint = Task { [weak self] in
            try? await Task.sleep(nanoseconds: VoiceCaptureEndpoint.silenceDelayNanoseconds)
            guard !Task.isCancelled, let self else { return }
            guard self.captureGeneration == generation, self.listening else { return }
            Self.logger.info("Speech pause detected; finishing transcript automatically")
            self.stop()
        }
    }

    private func stopAudio() {
        if engine.isRunning { engine.stop() }
        removeTap()
    }

    private func removeTap() {
        guard tapInstalled else { return }
        engine.inputNode.removeTap(onBus: 0)
        tapInstalled = false
    }

    private func resolve(_ outcome: VoiceCaptureOutcome, recognizedOutcome: String) {
        switch outcome {
        case .none:
            return
        case .deliver(let text):
            let callback = onFinal
            let id = evidenceID
            record(stage: "recognized", source: "speech_recognizer",
                   outcome: recognizedOutcome,
                   elapsedMS: VoiceInteractionEvidence.elapsedMS(since: captureStartedAt))
            cleanupRecognition()
            callback?(text, id)
        case .fail(let message):
            recordFailure("recognition", source: "speech_recognizer")
            error = message
            cleanupRecognition()
        }
    }

    private func cleanupRecognition() {
        captureGeneration += 1
        silenceEndpoint?.cancel()
        silenceEndpoint = nil
        finishFallback?.cancel()
        finishFallback = nil
        stopAudio()
        request?.endAudio()
        task?.cancel()
        task = nil
        request = nil
        onFinal = nil
        listening = false
        finishing = false
        evidenceID = ""
        evidenceProject = nil
        captureStartedAt = nil
    }

    private func record(stage: String, source: String, outcome: String,
                        failureClass: String? = nil, attempt: Int = 1,
                        elapsedMS: Int64? = nil) {
        guard !evidenceID.isEmpty else { return }
        VoiceInteractionEvidence.record(
            id: evidenceID, stage: stage, source: source, surface: evidenceSurface,
            outcome: outcome, failureClass: failureClass, attempt: attempt,
            elapsedMS: elapsedMS, project: evidenceProject)
    }

    private func recordFailure(_ failureClass: String, source: String) {
        record(stage: "failed", source: source, outcome: "failed",
               failureClass: failureClass,
               elapsedMS: VoiceInteractionEvidence.elapsedMS(since: captureStartedAt))
    }
}

// The composer's mic control. Tapping starts dictation; a speech pause finishes
// it automatically, while another tap remains an immediate manual stop. Text
// lands in the draft so you can see it and edit before sending
// (never auto-sends -- the final call stays yours, like every other
// dispatch surface here).
enum VoiceCaptureVisualState: CaseIterable {
    case idle
    case loopReady
    case recording
    case finishing
}

/// The state is carried by the control itself, so recording remains obvious
/// even when a floating status bubble is clipped by a narrow chat pane.
struct VoiceCaptureButtonLabel: View {
    let state: VoiceCaptureVisualState

    @ViewBuilder var body: some View {
        switch state {
        case .idle:
            Image(systemName: "mic")
                .font(ChatAppearancePrefs.chromeFont(13))
                .foregroundStyle(.secondary)
                .frame(width: 26, height: 26)
                .contentShape(Rectangle())
        case .loopReady:
            Image(systemName: "mic.fill")
                .font(ChatAppearancePrefs.chromeFont(13, weight: .semibold))
                .foregroundStyle(Color.accentColor)
                .frame(width: 26, height: 26)
                .background(Color.accentColor.opacity(0.12), in: Circle())
                .contentShape(Circle())
        case .recording:
            HStack(spacing: 5) {
                Image(systemName: "record.circle.fill")
                    .font(ChatAppearancePrefs.chromeFont(11, weight: .semibold))
                Text("Recording")
                    .font(ChatAppearancePrefs.chromeFont(11, weight: .semibold))
            }
            .foregroundStyle(Color.red)
            .padding(.horizontal, 8)
            .frame(height: 26)
            .background(Color.red.opacity(0.13), in: Capsule())
            .overlay(Capsule().strokeBorder(Color.red.opacity(0.35), lineWidth: 0.5))
            .contentShape(Capsule())
        case .finishing:
            HStack(spacing: 5) {
                ProgressView().controlSize(.mini)
                Text("Finishing")
                    .font(ChatAppearancePrefs.chromeFont(11, weight: .medium))
            }
            .foregroundStyle(.secondary)
            .padding(.horizontal, 8)
            .frame(height: 26)
            .background(Color.secondary.opacity(0.1), in: Capsule())
        }
    }
}

private struct PendingVoiceCommand: Identifiable {
    let command: VoiceCommand
    let evidenceID: String
    var id: String { evidenceID }
}

struct VoiceInputButton: View {
    @Environment(\.renderContext) private var renderContext
    @Binding var draft: String
    @Binding var spokenLoopArmed: Bool
    @Binding var listenTrigger: Int
    let project: String
    let commandemPath: String?
    var loadInputDevices: () -> [MicDevice] = { MicDevices.inputs() }
    #if DEBUG
    var onDictationMenuBuildForTesting: (() -> Void)? = nil
    var onDictationMenuContentForTesting: ((DictationContextMenu.Content) -> Void)? = nil
    #endif
    let openDictationSettings: () -> Void
    @StateObject private var voice = VoiceInput()
    @AppStorage(micDeviceUIDKey) private var micDeviceUID = ""
    @AppStorage(VoiceCommandPrefs.handsFreeConfirmationKey)
    private var handsFreeConfirmation = true
    /// Draft text at the moment dictation started, so partials append rather
    /// than replace what you already typed.
    @State private var base = ""
    @State private var pendingCommand: PendingVoiceCommand?
    @State private var mapping = false
    @State private var inputCatalog = DictationContextMenu.Catalog(devices: [])
    @State private var hasLoadedInputDevices = false

    var body: some View {
        let _ = RenderWatch.tick("VoiceInputButton", context: renderContext)
        Button {
            toggleDictation()
        } label: {
            VoiceCaptureButtonLabel(state: voice.listening ? .recording
                                         : (voice.finishing ? .finishing
                                            : (spokenLoopArmed ? .loopReady : .idle)))
        }
        .buttonStyle(.plain)
        .disabled(voice.finishing)
        .help(voice.error.isEmpty
              ? "Dictate (on-device; pauses finish automatically and text lands here to edit before sending)"
              : voice.error)
        .accessibilityLabel(voice.listening ? "Stop dictation"
                            : (voice.finishing ? "Finishing dictation"
                               : (spokenLoopArmed ? "Spoken conversation ready" : "Dictate")))
        // Keep speech partials inside this tiny subtree. Writing every partial
        // through the composer Binding bypassed ComposerField's 450ms native
        // debounce and re-evaluated the full chat pane several times a second.
        // The final transcript still lands in the editable composer.
        .overlay(alignment: .topTrailing) {
            if voice.listening || voice.finishing || !voice.error.isEmpty || mapping {
                Text(statusText)
                    .font(.caption)
                    .lineLimit(2)
                    .frame(maxWidth: 280, alignment: .leading)
                    .padding(8)
                    .background(.regularMaterial, in: RoundedRectangle(cornerRadius: 8))
                    .foregroundStyle(voice.error.isEmpty ? Color.primary : StatusPalette.bad)
                    .offset(y: -48)
                    .allowsHitTesting(false)
                    .accessibilityLabel("Dictation: \(statusText)")
            }
        }
        .popover(item: $pendingCommand) { pending in
            VoiceCommandPreview(command: pending.command, evidenceID: pending.evidenceID,
                                project: project, commandemPath: commandemPath,
                                handsFreeConfirmation: handsFreeConfirmation,
                                onDismiss: { pendingCommand = nil })
        }
        .contextMenu { dictationMenu }
        .onAppear {
            if !hasLoadedInputDevices { refreshInputDevices() }
        }
        .onChange(of: listenTrigger) { _, _ in
            guard spokenLoopArmed, !voice.listening, !voice.finishing else { return }
            beginDictation()
        }
        .onDisappear { voice.cancelDeferred() }
    }

    @ViewBuilder private var dictationMenu: some View {
        #if DEBUG
        let _ = onDictationMenuBuildForTesting?()
        #endif
        let snapshot = DictationContextMenu.Snapshot(
            listening: voice.listening, finishing: voice.finishing,
            spokenLoopArmed: spokenLoopArmed, selectedUID: micDeviceUID,
            handsFreeConfirmation: handsFreeConfirmation, catalog: inputCatalog)
        let content = DictationContextMenu.content(snapshot: snapshot) { action in
            performDictationMenuAction(action, snapshot: snapshot)
        }
        #if DEBUG
        let _ = onDictationMenuContentForTesting?(content)
        #endif
        ContextMenuItems(entries: content.primary)
        Divider()
        Menu {
            ContextMenuItems(entries: content.inputs)
            if let notice = content.catalogNotice {
                Divider()
                Text(notice)
            }
        } label: {
            Label(content.inputTitle, systemImage: "waveform")
        }
        .disabled(content.inputDisabledReason != nil)
        .help(content.inputDisabledReason ?? DictationContextMenu.cachedInputsHelp)
        ContextMenuItems(entries: content.settings)
        if !voice.error.isEmpty {
            Divider()
            Text(voice.error)
        }
    }

    private func refreshInputDevices() {
        guard !voice.listening, !voice.finishing else { return }
        inputCatalog = DictationContextMenu.Catalog(devices: loadInputDevices(), selectedUID: micDeviceUID)
        hasLoadedInputDevices = true
    }

    private func performDictationMenuAction(_ action: DictationContextMenu.Action,
                                           snapshot: DictationContextMenu.Snapshot) {
        switch action {
        case .toggleDictation:
            toggleDictation()
        case .startSpokenConversation:
            guard !voice.finishing else { return }
            spokenLoopArmed = true
            SpeechPlaybackController.shared.stop()
            beginDictation()
        case .endSpokenConversation:
            spokenLoopArmed = false
            voice.cancel()
            SpeechPlaybackController.shared.stop()
        case .useSystemDefaultInput:
            guard !voice.listening, !voice.finishing else { return }
            micDeviceUID = ""
        case .selectInputDevice(let index):
            guard !voice.listening, !voice.finishing,
                  snapshot.catalog.devices.indices.contains(index) else { return }
            // Capture the exact menu snapshot, not a possibly refreshed index.
            micDeviceUID = snapshot.catalog.devices[index].uid
        case .refreshInputDevices:
            refreshInputDevices()
        case .openAudioSettings:
            UserDefaults.standard.set("audio", forKey: "commandem.settingsTab")
            openDictationSettings()
        case .toggleSpokenCommandConfirmation:
            handsFreeConfirmation.toggle()
        }
    }

    private func toggleDictation() {
        if voice.listening {
            voice.stop()
            return
        }
        guard !voice.finishing else { return }
        beginDictation()
    }

    private func beginDictation() {
        guard !voice.listening, !voice.finishing else { return }
        base = draft.isEmpty ? "" : draft + " "
        voice.start(project: project, surface: "composer") { final, evidenceID in
            guard let request = VoiceCommand.explicitRequest(
                in: final, agentName: AgentIdentityPrefs.name) else {
                VoiceInteractionEvidence.record(
                    id: evidenceID, stage: "wake_checked", source: "deterministic",
                    surface: "composer", outcome: "unmatched", project: project)
                draft = SpokenTurnFlow.draftText(base: base, transcript: final)
                return
            }
            VoiceInteractionEvidence.record(
                id: evidenceID, stage: "wake_checked", source: "deterministic",
                surface: "composer", outcome: "matched", project: project)
            if let command = VoiceCommand.parse(request) {
                VoiceInteractionEvidence.record(
                    id: evidenceID, stage: "mapped", source: "deterministic",
                    surface: "composer", outcome: "mapped", action: command.kind.rawValue,
                    project: project)
                pendingCommand = PendingVoiceCommand(command: command, evidenceID: evidenceID)
            } else {
                let prefix = base
                mapping = true
                Task {
                    if let command = await VoiceCommand.mapWithApple(
                        request, commandemPath: commandemPath) {
                        VoiceInteractionEvidence.record(
                            id: evidenceID, stage: "mapped", source: "apple_model",
                            surface: "composer", outcome: "mapped",
                            action: command.kind.rawValue, project: project)
                        pendingCommand = PendingVoiceCommand(
                            command: command, evidenceID: evidenceID)
                    } else {
                        VoiceInteractionEvidence.record(
                            id: evidenceID, stage: "mapped", source: "apple_model",
                            surface: "composer", outcome: "missed", project: project)
                        draft = SpokenTurnFlow.draftText(base: prefix, transcript: final)
                    }
                    mapping = false
                }
            }
        }
    }

    private var statusText: String {
        if !voice.error.isEmpty { return voice.error }
        if mapping { return "Interpreting on device…" }
        if voice.finishing { return "Finishing transcription…" }
        if !voice.partial.isEmpty { return voice.partial }
        return "Listening… The transcript will finish after you pause."
    }
}

// Every recognized command stops here for a visible human review. The user can
// press a button or answer a repeated spoken prompt; both paths execute the
// exact argv shown here. Destructive speech requires the full command-specific
// confirmation phrase rather than a short "yes".
struct VoiceCommandPreview: View {
    let command: VoiceCommand
    let evidenceID: String
    let project: String?
    let commandemPath: String?
    let handsFreeConfirmation: Bool
    let autoStartConfirmation: Bool
    let onDismiss: () -> Void
    @StateObject private var confirmationVoice = VoiceInput()
    @StateObject private var speaker = SpeechPlaybackController.shared
    @State private var running = false
    @State private var result = ""
    @State private var succeeded: Bool?
    @StateObject private var confirmationSession = VoiceConfirmationSession()
    @State private var sessionConfigured = false
    @State private var confirmationAttempts = 0
    @State private var active = false
    @State private var terminalDecisionRecorded = false

    init(command: VoiceCommand, evidenceID: String = VoiceInteractionEvidence.newID(),
         project: String? = nil, commandemPath: String?, handsFreeConfirmation: Bool,
         autoStartConfirmation: Bool = true, onDismiss: @escaping () -> Void) {
        self.command = command
        self.evidenceID = evidenceID
        self.project = project
        self.commandemPath = commandemPath
        self.handsFreeConfirmation = handsFreeConfirmation
        self.autoStartConfirmation = autoStartConfirmation
        self.onDismiss = onDismiss
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 12) {
            Label("Voice command", systemImage: "waveform")
                .font(.headline)
            Text(command.title)
                .font(.body.weight(.medium))
            Text("commandem " + command.arguments.joined(separator: " "))
                .font(.system(.caption, design: .monospaced))
                .foregroundStyle(.secondary)
                .textSelection(.enabled)

            if handsFreeConfirmation, result.isEmpty, !running {
                Divider()
                HStack(spacing: 8) {
                    if speaker.isSpeaking || confirmationVoice.finishing {
                        ProgressView().controlSize(.small)
                    } else {
                        Image(systemName: confirmationVoice.listening ? "waveform" : "ear")
                            .foregroundStyle(confirmationVoice.listening ? Color.red : Color.secondary)
                    }
                    Text(spokenConfirmationStatus)
                        .font(.caption)
                        .foregroundStyle(confirmationVoice.error.isEmpty ? Color.secondary : StatusPalette.bad)
                    Spacer()
                    if !speaker.isSpeaking, !confirmationVoice.listening,
                       !confirmationVoice.finishing {
                        Button("Listen again") { repeatAndListen() }
                            .buttonStyle(.link)
                    }
                }
            }

            if !result.isEmpty {
                Divider()
                ScrollView {
                    Text(result)
                        .font(.system(.caption, design: .monospaced))
                        .frame(maxWidth: .infinity, alignment: .leading)
                        .textSelection(.enabled)
                }
                .frame(maxHeight: 240)  // bounded-scroller: one command result Text, transport output already display-capped
                .foregroundStyle(succeeded == false ? .red : .primary)
            }

            HStack {
                Button(result.isEmpty ? "Cancel" : "Done") { dismiss() }
                Spacer()
                if result.isEmpty {
                    Button(role: command.destructive ? .destructive : nil) {
                        run(decisionSource: "manual")
                    } label: {
                        if running { ProgressView().controlSize(.small) }
                        else { Text(command.destructive ? "Stop everything" : "Run") }
                    }
                    .buttonStyle(.borderedProminent)
                    .disabled(running)
                }
            }
        }
        .padding(16)
        .frame(width: 390)
        .onAppear {
            active = true
            VoiceInteractionEvidence.record(
                id: evidenceID, stage: "previewed", source: "preview",
                surface: "composer", outcome: "shown", action: command.kind.rawValue,
                project: project)
            if handsFreeConfirmation, autoStartConfirmation { repeatAndListen() }
        }
        .onDisappear {
            if result.isEmpty, !running, !terminalDecisionRecorded {
                recordDecision(outcome: "cancelled", source: "manual")
            }
            active = false
            confirmationSession.close()
            confirmationVoice.cancelDeferred()
            speaker.stopDeferred()
        }
    }

    private func run(decisionSource: String) {
        guard !running else { return }
        recordDecision(outcome: "confirmed", source: decisionSource)
        confirmationVoice.cancel()
        speaker.stop()
        running = true
        Task {
            let startedAt = ContinuousClock.now
            let response = await CommandemExec.capture(commandemPath: commandemPath,
                                                       command.arguments)
            VoiceInteractionEvidence.record(
                id: evidenceID, stage: "executed", source: "command", surface: "composer",
                outcome: response.ok ? "succeeded" : "failed", action: command.kind.rawValue,
                elapsedMS: VoiceInteractionEvidence.elapsedMS(since: startedAt), project: project)
            if !response.ok {
                VoiceInteractionEvidence.record(
                    id: evidenceID, stage: "failed", source: "command", surface: "composer",
                    outcome: "failed", action: command.kind.rawValue,
                    failureClass: "command", project: project)
            }
            succeeded = response.ok
            result = response.combined.isEmpty
                ? (response.ok ? "Completed." : "Command failed with exit \(response.exitCode).")
                : response.combined
            running = false
            speaker.speak(response.ok ? "Command completed." : "Command failed.",
                          project: project, surface: "confirmation", action: "command_result")
        }
    }

    private var spokenConfirmationStatus: String {
        if !confirmationVoice.error.isEmpty { return confirmationVoice.error }
        if speaker.isSpeaking { return "Repeating the command…" }
        if confirmationVoice.finishing { return "Checking your answer…" }
        if confirmationVoice.listening {
            return confirmationVoice.partial.isEmpty
                ? (command.destructive
                   ? "Listening for “confirm stop everything” or “cancel”…"
                   : "Listening for “\(command.confirmationHint)” or “cancel”…")
                : confirmationVoice.partial
        }
        return confirmationSession.status.isEmpty ? "Ready for spoken confirmation." : confirmationSession.status
    }

    private func repeatAndListen() {
        configureSession()
        confirmationSession.begin()
    }

    /// Wires the extracted confirmation loop to the real recognizer, speaker,
    /// playback state and clock. Idempotent; the loop itself is
    /// VoiceConfirmationSession and is tested without audio.
    private func configureSession() {
        guard !sessionConfigured else { return }
        sessionConfigured = true
        confirmationSession.configure(
            command: command,
            listener: VoiceInputConfirmationListener(voice: confirmationVoice, project: project),
            speaker: PlaybackConfirmationSpeaker(controller: speaker, project: project),
            playback: speaker,
            clock: SystemConfirmationClock(),
            actionable: { active && !running && result.isEmpty },
            onDecision: handleDecision)
    }

    private func handleDecision(_ decision: VoiceConfirmationDecision) {
        switch decision {
        case .execute:
            run(decisionSource: "spoken")
        case .cancel:
            recordDecision(outcome: "cancelled", source: "spoken")
            dismiss(recordDecision: false)
        case .unrecognized(_, let attempt):
            confirmationAttempts = attempt
            VoiceInteractionEvidence.record(
                id: evidenceID, stage: "decision", source: "spoken", surface: "confirmation",
                outcome: "unrecognized", action: command.kind.rawValue,
                attempt: attempt, project: project)
        case .timedOut:
            VoiceInteractionEvidence.record(
                id: evidenceID, stage: "decision", source: "spoken", surface: "confirmation",
                outcome: "missed", action: command.kind.rawValue,
                attempt: max(1, confirmationAttempts + 1), project: project)
        case .discarded:
            VoiceInteractionEvidence.record(
                id: evidenceID, stage: "decision", source: "spoken", surface: "confirmation",
                outcome: "unmatched", action: command.kind.rawValue,
                attempt: max(1, confirmationAttempts + 1), project: project)
        }
    }

    private func dismiss(recordDecision shouldRecord: Bool = true) {
        if shouldRecord, result.isEmpty, !running, !terminalDecisionRecorded {
            recordDecision(outcome: "cancelled", source: "manual")
        }
        active = false
        confirmationSession.close()
        confirmationVoice.cancel()
        speaker.stop()
        onDismiss()
    }

    private func recordDecision(outcome: String, source: String) {
        if outcome == "confirmed" || outcome == "cancelled" {
            guard !terminalDecisionRecorded else { return }
            terminalDecisionRecorded = true
        }
        VoiceInteractionEvidence.record(
            id: evidenceID, stage: "decision", source: source, surface: "confirmation",
            outcome: outcome, action: command.kind.rawValue,
            attempt: max(1, confirmationAttempts + 1), project: project)
    }
}
