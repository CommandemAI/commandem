import AVFoundation
import SwiftUI

enum SpeechPlaybackPrefs {
    static let voiceKey = "commandem.audio.speechVoice"
    static let rateKey = "commandem.audio.speechRate"
    static let volumeKey = "commandem.audio.speechVolume"

    static let defaultRate = Double(AVSpeechUtteranceDefaultSpeechRate)
    static let defaultVolume = 1.0
}

enum SpeechText {
    /// Speech should hear the authored words rather than Markdown punctuation.
    /// Foundation's parser is local and preserves code contents while removing
    /// presentation markers; malformed/incomplete Markdown safely falls back.
    static func plainText(from markdown: String) -> String {
        let trimmed = markdown.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !trimmed.isEmpty else { return "" }
        guard let attributed = try? AttributedString(markdown: trimmed) else { return trimmed }
        return String(attributed.characters).trimmingCharacters(in: .whitespacesAndNewlines)
    }
}

/// Owns only the short Settings preview. Agent-response playback can reuse the
/// same persisted voice/rate/volume without keeping a synthesizer alive in the
/// Settings view hierarchy.
@MainActor
final class SpeechPlaybackController: NSObject, ObservableObject, AVSpeechSynthesizerDelegate {
    static let shared = SpeechPlaybackController()
    @Published private(set) var isSpeaking = false
    private let synthesizer = AVSpeechSynthesizer()
    private var onFinish: (() -> Void)?

    override init() {
        super.init()
        synthesizer.delegate = self
    }

    func speak(_ text: String, onFinish: (() -> Void)? = nil) {
        let defaults = UserDefaults.standard
        speak(text,
              voiceID: defaults.string(forKey: SpeechPlaybackPrefs.voiceKey) ?? "",
              rate: defaults.object(forKey: SpeechPlaybackPrefs.rateKey) as? Double
                    ?? SpeechPlaybackPrefs.defaultRate,
              volume: defaults.object(forKey: SpeechPlaybackPrefs.volumeKey) as? Double
                      ?? SpeechPlaybackPrefs.defaultVolume,
              onFinish: onFinish)
    }

    func speak(_ text: String, voiceID: String, rate: Double, volume: Double,
               onFinish: (() -> Void)? = nil) {
        stop()
        let spoken = SpeechText.plainText(from: text)
        guard !spoken.isEmpty else {
            onFinish?()
            return
        }

        let utterance = AVSpeechUtterance(string: spoken)
        if !voiceID.isEmpty {
            utterance.voice = AVSpeechSynthesisVoice(identifier: voiceID)
        }
        utterance.rate = Float(rate)
        utterance.volume = Float(volume)
        self.onFinish = onFinish
        isSpeaking = true
        synthesizer.speak(utterance)
    }

    func stop() {
        onFinish = nil
        if synthesizer.isSpeaking {
            synthesizer.stopSpeaking(at: .immediate)
        }
        isSpeaking = false
    }

    nonisolated func speechSynthesizer(_ synthesizer: AVSpeechSynthesizer,
                                       didFinish utterance: AVSpeechUtterance) {
        Task { @MainActor [weak self] in
            guard let self else { return }
            let completion = self.onFinish
            self.onFinish = nil
            self.isSpeaking = false
            completion?()
        }
    }

    nonisolated func speechSynthesizer(_ synthesizer: AVSpeechSynthesizer,
                                       didCancel utterance: AVSpeechUtterance) {
        Task { @MainActor [weak self] in
            self?.onFinish = nil
            self?.isSpeaking = false
        }
    }
}

struct SpeechPlaybackSettingsSection: View {
    @AppStorage(SpeechPlaybackPrefs.voiceKey) private var voiceID = ""
    @AppStorage(SpeechPlaybackPrefs.rateKey) private var rate = SpeechPlaybackPrefs.defaultRate
    @AppStorage(SpeechPlaybackPrefs.volumeKey) private var volume = SpeechPlaybackPrefs.defaultVolume
    @StateObject private var player = SpeechPlaybackController.shared
    @State private var previewText = "Commandem is ready."

    private var voices: [AVSpeechSynthesisVoice] {
        AVSpeechSynthesisVoice.speechVoices().sorted {
            if $0.language == $1.language {
                return $0.name.localizedStandardCompare($1.name) == .orderedAscending
            }
            return $0.language.localizedStandardCompare($1.language) == .orderedAscending
        }
    }

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            Picker("Voice", selection: $voiceID) {
                Text("System default").tag("")
                if !voiceID.isEmpty, !voices.contains(where: { $0.identifier == voiceID }) {
                    Text("Unavailable voice").tag(voiceID)
                }
                ForEach(voices, id: \.identifier) { voice in
                    Text("\(voice.name) — \(voice.language)").tag(voice.identifier)
                }
            }

            LabeledContent("Rate") {
                Slider(value: $rate,
                       in: Double(AVSpeechUtteranceMinimumSpeechRate)...Double(AVSpeechUtteranceMaximumSpeechRate))
                    .frame(maxWidth: 260)
            }
            LabeledContent("Volume") {
                Slider(value: $volume, in: 0...1)
                    .frame(maxWidth: 260)
            }

            HStack {
                TextField("Preview text", text: $previewText)
                    .onSubmit { preview() }
                Button(player.isSpeaking ? "Stop" : "Play Preview") {
                    player.isSpeaking ? player.stop() : preview()
                }
                .disabled(previewText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }

            Text("Preview uses the macOS system speech voice. These output settings are shared with upcoming read-aloud and spoken-agent controls.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
        .onDisappear { player.stop() }
    }

    private func preview() {
        player.speak(previewText, voiceID: voiceID, rate: rate, volume: volume)
    }
}
