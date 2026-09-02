import AVFoundation
import Speech
import SwiftUI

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
    @Published private(set) var partial = ""
    @Published private(set) var error = ""

    private let recognizer = SFSpeechRecognizer(locale: Locale.current)
    private var task: SFSpeechRecognitionTask?
    private var request: SFSpeechAudioBufferRecognitionRequest?
    private let engine = AVAudioEngine()

    /// True when dictation can run at all (recognizer present + supported).
    var available: Bool { recognizer?.isAvailable ?? false }

    /// start asks permission (once), then streams mic audio into the
    /// recognizer, publishing partial text as it goes. onFinal receives the
    /// best transcription when the user stops.
    func start(onFinal: @escaping (String) -> Void) {
        guard !listening else { return }
        error = ""
        // macOS does NOT reliably raise the Microphone TCC prompt just because
        // AVAudioEngine.inputNode starts -- so request microphone access
        // EXPLICITLY first. Without it the engine "starts" but the mic delivers
        // only silence: no partial text, no error -- the "I tested it and nothing
        // happened" symptom. Speech authorization is separate (below).
        AVCaptureDevice.requestAccess(for: .audio) { [weak self] micOK in
            Task { @MainActor in
                guard let self else { return }
                guard micOK else {
                    self.error = "Microphone access denied. Enable it in System Settings > Privacy & Security > Microphone."
                    return
                }
                SFSpeechRecognizer.requestAuthorization { status in
                    Task { @MainActor in
                        guard status == .authorized else {
                            self.error = "Speech recognition not authorized (System Settings > Privacy & Security > Speech Recognition)."
                            return
                        }
                        self.begin(onFinal: onFinal)
                    }
                }
            }
        }
    }

    private func begin(onFinal: @escaping (String) -> Void) {
        guard let recognizer, recognizer.isAvailable else {
            error = "Speech recognition unavailable for \(Locale.current.identifier)."
            return
        }
        let req = SFSpeechAudioBufferRecognitionRequest()
        req.shouldReportPartialResults = true
        // ON-DEVICE ONLY: never ship audio to Apple's servers from a tool
        // whose pitch is that your work stays on your machine.
        if recognizer.supportsOnDeviceRecognition {
            req.requiresOnDeviceRecognition = true
        } else {
            error = "On-device dictation isn't available for this locale; not using cloud recognition."
            return
        }
        request = req

        // Route the engine to the user's chosen input device (else the system
        // default). A no-op when no preference is set or it can't be resolved.
        MicDevices.applyPreferred(to: engine)

        let input = engine.inputNode
        let format = input.outputFormat(forBus: 0)
        // A missing/misconfigured input device reports a 0 sample rate; installing
        // a tap on it yields no audio. Fail LOUD instead of silently.
        guard format.sampleRate > 0, format.channelCount > 0 else {
            error = "No usable microphone input. Pick a device in Settings ▸ Chat ▸ Dictation, or check System Settings ▸ Sound ▸ Input."
            return
        }
        input.installTap(onBus: 0, bufferSize: 1024, format: format) { buf, _ in
            req.append(buf)
        }
        engine.prepare()
        do {
            try engine.start()
        } catch {
            self.error = "Microphone unavailable: \(error.localizedDescription)"
            input.removeTap(onBus: 0)
            return
        }
        listening = true
        partial = ""
        task = recognizer.recognitionTask(with: req) { [weak self] result, err in
            Task { @MainActor in
                guard let self else { return }
                if let result {
                    self.partial = result.bestTranscription.formattedString
                    if result.isFinal {
                        onFinal(self.partial)
                        self.stop()
                    }
                }
                if err != nil, self.listening {
                    // A recognizer error mid-stream: keep what we have.
                    if !self.partial.isEmpty { onFinal(self.partial) }
                    self.stop()
                }
            }
        }
    }

    /// stop ends the audio stream and finalizes. Idempotent.
    func stop() {
        guard listening || engine.isRunning else { return }
        engine.stop()
        engine.inputNode.removeTap(onBus: 0)
        request?.endAudio()
        task?.finish()
        task = nil
        request = nil
        listening = false
    }
}

// The composer's mic control. Tapping starts/stops dictation; partial text
// streams into the draft so you can see it land and edit before sending
// (never auto-sends -- the final call stays yours, like every other
// dispatch surface here).
struct VoiceInputButton: View {
    @Binding var draft: String
    @StateObject private var voice = VoiceInput()
    /// Draft text at the moment dictation started, so partials append rather
    /// than replace what you already typed.
    @State private var base = ""

    var body: some View {
        let _ = RenderWatch.tick("VoiceInputButton")
        Button {
            if voice.listening {
                voice.stop()
            } else {
                base = draft.isEmpty ? "" : draft + " "
                voice.start { final in
                    draft = base + final
                }
            }
        } label: {
            Image(systemName: voice.listening ? "mic.fill" : "mic")
                .font(ChatAppearancePrefs.chromeFont(13))
                .frame(width: 26, height: 26)
                .contentShape(Rectangle())
        }
        .buttonStyle(.plain)
        .foregroundStyle(voice.listening ? Color.accentColor : .secondary)
        .help(voice.error.isEmpty
              ? "Dictate (on-device speech recognition; text lands in the composer to edit before sending)"
              : voice.error)
        .accessibilityLabel(voice.listening ? "Stop dictation" : "Dictate")
        .onChange(of: voice.partial) { p in
            if voice.listening, !p.isEmpty { draft = base + p }
        }
    }
}
