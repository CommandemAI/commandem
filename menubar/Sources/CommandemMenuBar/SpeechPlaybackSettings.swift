import AVFoundation
import SwiftUI

enum SpeechPlaybackPrefs {
    static let voiceKey = "commandem.audio.speechVoice"
    static let rateKey = "commandem.audio.speechRate"
    static let volumeKey = "commandem.audio.speechVolume"
    static let autoReadKey = "commandem.audio.autoReadResponses"

    static let defaultRate = Double(AVSpeechUtteranceDefaultSpeechRate)
    static let defaultVolume = 1.0
}

/// The response boundary decides whether speech starts and whether a fresh
/// on-device capture follows it. Keeping this decision pure prevents the
/// spoken loop from acquiring any path to `chat.send`: recognition can only
/// return editable composer text through `draftText` below.
struct SpokenTurnResponsePlan: Equatable {
    let speech: String
    let listenAfterPlayback: Bool
}

enum SpokenTurnFlow {
    static func responsePlan(text: String, autoRead: Bool,
                             loopArmed: Bool) -> SpokenTurnResponsePlan? {
        let spoken = SpeechText.plainText(from: text)
        guard !spoken.isEmpty, autoRead || loopArmed else { return nil }
        return SpokenTurnResponsePlan(speech: spoken,
                                      listenAfterPlayback: loopArmed)
    }

    static func draftText(base: String, transcript: String) -> String {
        let spoken = transcript.trimmingCharacters(in: .whitespacesAndNewlines)
        guard !spoken.isEmpty else { return base }
        if base.isEmpty { return spoken }
        if base.last?.isWhitespace == true { return base + spoken }
        return base + " " + spoken
    }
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
enum SpeechPlaybackCallbackFence {
    static func belongsToCurrent(_ callback: AVSpeechUtterance,
                                 current: AVSpeechUtterance?) -> Bool {
        current === callback
    }
}

@MainActor
final class SpeechPlaybackController: NSObject, ObservableObject, AVSpeechSynthesizerDelegate {
    private struct PlaybackRun {
        let evidenceID: String
        let project: String?
        let surface: String
        let action: String
        let startedAt: ContinuousClock.Instant
        let onFinish: (() -> Void)?
    }

    static let shared = SpeechPlaybackController()
    @Published private(set) var isSpeaking = false
    @Published private(set) var isPaused = false
    @Published private(set) var spokenPreview = ""
    private let synthesizer = AVSpeechSynthesizer()
    private var runs: [ObjectIdentifier: PlaybackRun] = [:]
    private var currentUtterance: AVSpeechUtterance?

    private let defaults: UserDefaults

    init(defaults: UserDefaults = .standard) {
        self.defaults = defaults
        super.init()
        synthesizer.delegate = self
    }

    struct Settings: Equatable { var voiceID: String; var rate: Double; var volume: Double }

    /// Counts utterances started, so a listener can tell that speech played
    /// during a capture window even if it ended before the result arrived.
    private(set) var playbackStarts = 0

    func currentSettings() -> Settings {
        return Settings(
            voiceID: defaults.string(forKey: SpeechPlaybackPrefs.voiceKey) ?? "",
            rate: defaults.object(forKey: SpeechPlaybackPrefs.rateKey) as? Double
                ?? SpeechPlaybackPrefs.defaultRate,
            volume: defaults.object(forKey: SpeechPlaybackPrefs.volumeKey) as? Double
                ?? SpeechPlaybackPrefs.defaultVolume)
    }

    func speak(_ text: String, project: String? = nil, surface: String = "response",
               action: String = "read_aloud", onFinish: (() -> Void)? = nil) {
        let settings = currentSettings()
        speak(text,
              voiceID: settings.voiceID, rate: settings.rate, volume: settings.volume,
              project: project, surface: surface, action: action,
              onFinish: onFinish)
    }

    func speak(_ text: String, voiceID: String, rate: Double, volume: Double,
               project: String? = nil, surface: String = "response",
               action: String = "read_aloud",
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
        let run = PlaybackRun(
            evidenceID: VoiceInteractionEvidence.newID(), project: project,
            surface: surface, action: action, startedAt: .now, onFinish: onFinish)
        runs[ObjectIdentifier(utterance)] = run
        currentUtterance = utterance
        playbackStarts += 1
        spokenPreview = spoken
        isPaused = false
        isSpeaking = true
        VoiceInteractionEvidence.record(
            id: run.evidenceID, stage: "playback_started", source: "playback", surface: surface,
            outcome: "started", action: action, project: project)
        synthesizer.speak(utterance)
    }

    func pause() {
        guard isSpeaking, !isPaused,
              synthesizer.pauseSpeaking(at: .immediate) else { return }
        isPaused = true
    }

    func resume() {
        guard isSpeaking, isPaused, synthesizer.continueSpeaking() else { return }
        isPaused = false
    }

    func stop() {
        if let utterance = currentUtterance {
            _ = finishEvidence(for: utterance, stage: "playback_cancelled", outcome: "cancelled")
            currentUtterance = nil
        }
        if synthesizer.isSpeaking {
            synthesizer.stopSpeaking(at: .immediate)
        }
        // @Published sends on every assignment, equal value or not. Writing
        // nothing when nothing changed keeps an idle stop() from invalidating
        // every observing view (and from raising AppKit's "layout requested
        // while layout in progress" when called from a teardown path).
        if isSpeaking { isSpeaking = false }
        if isPaused { isPaused = false }
        if !spokenPreview.isEmpty { spokenPreview = "" }
    }

    /// Stop for a view-teardown path (`.onDisappear`). SwiftUI can run a
    /// disappear action inside AppKit's layout pass, where a synchronous
    /// @Published write raises "layout requested while layout in progress"
    /// and SIGTRAPs. Nothing speaking means nothing to do; otherwise the stop
    /// runs on the next main-queue turn, and only if the same utterance is
    /// still current, so it cannot cancel speech started in the meantime.
    func stopDeferred() {
        guard isSpeaking || isPaused || currentUtterance != nil else { return }
        let target = currentUtterance
        Task { @MainActor [weak self] in
            guard let self, self.currentUtterance === target else { return }
            self.stop()
        }
    }

    nonisolated func speechSynthesizer(_ synthesizer: AVSpeechSynthesizer,
                                       didFinish utterance: AVSpeechUtterance) {
        Task { @MainActor [weak self] in
            guard let self else { return }
            let completion = self.finishEvidence(
                for: utterance, stage: "playback_completed", outcome: "completed")
            if SpeechPlaybackCallbackFence.belongsToCurrent(
                utterance, current: self.currentUtterance) {
                self.currentUtterance = nil
                self.isSpeaking = false
                self.isPaused = false
                self.spokenPreview = ""
                completion?()
            }
        }
    }

    nonisolated func speechSynthesizer(_ synthesizer: AVSpeechSynthesizer,
                                       didCancel utterance: AVSpeechUtterance) {
        Task { @MainActor [weak self] in
            guard let self else { return }
            _ = self.finishEvidence(
                for: utterance, stage: "playback_cancelled", outcome: "cancelled")
            if SpeechPlaybackCallbackFence.belongsToCurrent(
                utterance, current: self.currentUtterance) {
                self.currentUtterance = nil
                self.isSpeaking = false
                self.isPaused = false
                self.spokenPreview = ""
            }
        }
    }

    nonisolated func speechSynthesizer(_ synthesizer: AVSpeechSynthesizer,
                                       didPause utterance: AVSpeechUtterance) {
        Task { @MainActor [weak self] in self?.isPaused = true }
    }

    nonisolated func speechSynthesizer(_ synthesizer: AVSpeechSynthesizer,
                                       didContinue utterance: AVSpeechUtterance) {
        Task { @MainActor [weak self] in self?.isPaused = false }
    }

    @discardableResult
    private func finishEvidence(for utterance: AVSpeechUtterance,
                                stage: String, outcome: String) -> (() -> Void)? {
        guard let run = runs.removeValue(forKey: ObjectIdentifier(utterance)) else { return nil }
        VoiceInteractionEvidence.record(
            id: run.evidenceID, stage: stage, source: "playback", surface: run.surface,
            outcome: outcome, action: run.action,
            elapsedMS: VoiceInteractionEvidence.elapsedMS(since: run.startedAt),
            project: run.project)
        return run.onFinish
    }
}

struct SpeechPlaybackPresentation: Equatable {
    let isActive: Bool
    let isPaused: Bool
    let preview: String

    var status: String { isPaused ? "Reading paused" : "Reading response aloud" }
    var toggleTitle: String { isPaused ? "Resume" : "Pause" }
    var toggleSymbol: String { isPaused ? "play.fill" : "pause.fill" }
}

/// Chat-level playback control: the response action can start speech from any
/// transcript renderer, while this stable leaf keeps pause/resume/stop visible
/// next to the composer until the utterance ends.
struct SpeechPlaybackControlBar: View {
    @ObservedObject private var player = SpeechPlaybackController.shared
    let previewState: SpeechPlaybackPresentation?

    init(previewState: SpeechPlaybackPresentation? = nil) {
        self.previewState = previewState
    }

    private var presentation: SpeechPlaybackPresentation {
        previewState ?? SpeechPlaybackPresentation(
            isActive: player.isSpeaking,
            isPaused: player.isPaused,
            preview: player.spokenPreview)
    }

    var body: some View {
        let state = presentation
        if state.isActive {
            HStack(spacing: Space.sm) {
                Image(systemName: state.isPaused ? "speaker.slash.fill" : "speaker.wave.2.fill")
                    .foregroundStyle(.tint)
                    .accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 1) {
                    Text(state.status)
                        .font(.caption.weight(.semibold))
                    if !state.preview.isEmpty {
                        Text(state.preview)
                            .font(.caption2)
                            .foregroundStyle(.secondary)
                            .lineLimit(1)
                    }
                }
                Spacer(minLength: Space.sm)
                Button {
                    state.isPaused ? player.resume() : player.pause()
                } label: {
                    Label(state.toggleTitle, systemImage: state.toggleSymbol)
                }
                .buttonStyle(.borderless)
                .help("\(state.toggleTitle) spoken response")
                Button {
                    player.stop()
                } label: {
                    Label("Stop", systemImage: "stop.fill")
                }
                .buttonStyle(.borderless)
                .help("Stop reading aloud")
            }
            .padding(.horizontal, Space.sm)
            .padding(.vertical, Space.xs)
            .background(Color.accentColor.opacity(0.08), in: RoundedRectangle(cornerRadius: Radius.sm))
            .overlay(RoundedRectangle(cornerRadius: Radius.sm)
                .stroke(Color.accentColor.opacity(0.22)))
            .accessibilityElement(children: .contain)
        }
    }
}

/// Invisible turn-boundary observer. The chat model publishes only terminal,
/// live assistant responses after queues/auto-continue settle, so restored
/// history and intermediate autonomous turns are never unexpectedly spoken.
struct ChatSpeechTurnDriver: View {
    let chat: CommandemChat
    let project: String
    @Binding var loopArmed: Bool
    let onListen: () -> Void
    @AppStorage(SpeechPlaybackPrefs.autoReadKey) private var autoRead = false

    var body: some View {
        Color.clear
            .frame(width: 0, height: 0)
            .accessibilityHidden(true)
            .onChange(of: chat.completedResponseSerial) { _, _ in
                guard let plan = SpokenTurnFlow.responsePlan(
                    text: chat.completedResponseText,
                    autoRead: autoRead,
                    loopArmed: loopArmed) else { return }
                SpeechPlaybackController.shared.speak(
                    plan.speech, project: project, surface: "response",
                    action: plan.listenAfterPlayback ? "spoken_loop" : "auto_read") {
                    if plan.listenAfterPlayback, loopArmed { onListen() }
                }
            }
    }
}

/// Persistent, reviewable status for a pane's spoken turn loop. Captured speech
/// still lands in the composer; "Listen now" never presses Send on the user's
/// behalf.
struct SpokenTurnControlBar: View {
    @Binding var isArmed: Bool
    let onListen: () -> Void
    @ObservedObject private var player = SpeechPlaybackController.shared

    var body: some View {
        if isArmed {
            HStack(spacing: Space.sm) {
                Image(systemName: "ear")
                    .foregroundStyle(.tint)
                    .accessibilityHidden(true)
                VStack(alignment: .leading, spacing: 1) {
                    Text("Spoken conversation is on")
                        .font(.caption.weight(.semibold))
                    Text("Responses are read aloud; your next words land in the composer for review.")
                        .font(.caption2).foregroundStyle(.secondary).lineLimit(1)
                }
                Spacer(minLength: Space.sm)
                Button("Listen now", action: onListen)
                    .buttonStyle(.borderless)
                    .disabled(player.isSpeaking)
                Button("End") {
                    isArmed = false
                    player.stop()
                }
                .buttonStyle(.borderless)
            }
            .padding(.horizontal, Space.sm)
            .padding(.vertical, Space.xs)
            .background(Color.accentColor.opacity(0.08),
                        in: RoundedRectangle(cornerRadius: Radius.sm))
            .overlay(RoundedRectangle(cornerRadius: Radius.sm)
                .stroke(Color.accentColor.opacity(0.22)))
        }
    }
}

struct SpeechPlaybackSettingsSection: View {
    @AppStorage(SpeechPlaybackPrefs.voiceKey) private var voiceID = ""
    @AppStorage(SpeechPlaybackPrefs.rateKey) private var rate = SpeechPlaybackPrefs.defaultRate
    @AppStorage(SpeechPlaybackPrefs.volumeKey) private var volume = SpeechPlaybackPrefs.defaultVolume
    @AppStorage(SpeechPlaybackPrefs.autoReadKey) private var autoRead = false
    @StateObject private var player = SpeechPlaybackController.shared
    @StateObject private var catalogSession: SpeechVoiceCatalogSession
    @State private var previewText = "Commandem is ready."

    @MainActor
    init(catalog: SpeechVoiceCatalog? = nil) {
        _catalogSession = StateObject(wrappedValue:
            (catalog ?? SpeechVoiceCatalog.defaultForPresentation()).makeSession())
    }

    @MainActor
    init(voiceSupplier: @escaping @Sendable () -> [AVSpeechSynthesisVoice]) {
        // The producer and AVSpeech-to-value projection both execute inside
        // the catalog's background worker, never while evaluating this body.
        self.init(catalog: SpeechVoiceCatalog(provider: {
            voiceSupplier().map {
                SpeechVoiceValue(identifier: $0.identifier, name: $0.name, language: $0.language)
            }
        }))
    }

    static func settingsVoices(snapshotting: Bool = isSnapshotting,
                               load: () -> [AVSpeechSynthesisVoice] = { AVSpeechSynthesisVoice.speechVoices() }) -> [AVSpeechSynthesisVoice] {
        // Off-screen snapshots must not depend on the real speech service.
        // Its synchronous enumeration can strand the entire render on AX/TTS.
        guard !snapshotting else { return [] }
        return load().sorted {
            if $0.language == $1.language {
                return $0.name.localizedStandardCompare($1.name) == .orderedAscending
            }
            return $0.language.localizedStandardCompare($1.language) == .orderedAscending
        }
    }

    private var catalogStatus: String {
        switch catalogSession.state {
        case .notLoaded:
            return "Voice list has not been checked."
        case .loading(previous: nil):
            return "Loading voice list. Availability has not been checked."
        case .loading(previous: .some(_)):
            return "Refreshing voice list. Showing the last loaded list."
        case .loaded(let voices):
            return voices.isEmpty ? "The last completed check returned no voices." : "Voices found."
        }
    }

    var body: some View {
        let previous = catalogSession.state.lastLoadedValues
        let voices = previous ?? []
        VStack(alignment: .leading, spacing: 10) {
            Picker("Voice", selection: $voiceID) {
                Text("System default").tag("")
                if !voiceID.isEmpty, !voices.contains(where: { $0.identifier == voiceID }) {
                    Text(previous == nil ? "Saved voice (availability not yet checked)" :
                        "Saved voice (not in last loaded voice list)").tag(voiceID)
                }
                ForEach(voices, id: \.identifier) { voice in
                    Text("\(voice.name) · \(voice.language)").tag(voice.identifier)
                }
            }
            .accessibilityIdentifier("speech-voice-catalog-picker")

            HStack(alignment: .top) {
                Text(catalogStatus)
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
                    .accessibilityIdentifier("speech-voice-catalog-status")
                Spacer()
                Button("Refresh voice list") { catalogSession.refresh() }
                    .disabled(!catalogSession.canRefresh)
                    .accessibilityIdentifier("speech-voice-catalog-refresh")
            }
            if catalogSession.state.isLoading {
                Text("The macOS voice lookup may remain pending. Refresh is unavailable until it returns.")
                    .font(.caption).foregroundStyle(.secondary)
                    .fixedSize(horizontal: false, vertical: true)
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

            Toggle("Automatically read completed responses", isOn: $autoRead)
            Text("Spoken conversation can also enable read-aloud for one chat from the microphone's context menu. It listens again only after playback ends, and captured speech always waits in the composer for review.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)

            HStack {
                TextField("Preview text", text: $previewText)
                    .onSubmit { preview() }
                Button(player.isSpeaking ? "Stop" : "Play Preview") {
                    player.isSpeaking ? player.stop() : preview()
                }
                .disabled(previewText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }

            Text("Preview and agent responses use the macOS system speech voice; no model or network request is added.")
                .font(.caption).foregroundStyle(.secondary)
                .fixedSize(horizontal: false, vertical: true)
        }
        .onAppear { catalogSession.start() }
        .onDisappear {
            // Both write @Published state; defer past any layout pass in flight.
            catalogSession.stopDeferred()
            player.stopDeferred()
        }
    }

    private func preview() {
        player.speak(previewText, voiceID: voiceID, rate: rate, volume: volume,
                     surface: "settings", action: "settings_preview")
    }
}
