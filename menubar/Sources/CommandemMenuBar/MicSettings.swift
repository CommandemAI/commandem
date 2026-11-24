import AVFoundation
import CoreAudio
import OSLog
import SwiftUI

// Mic device selection + a live test meter for the composer's dictation, so
// "which mic, and is it actually picking up audio?" is answerable in-app rather
// than only in System Settings. The chosen device UID persists under
// commandem.micDeviceUID; VoiceInput + the tester both route the engine to it
// (else the system default). Dictation stays on-device (SFSpeechRecognizer,
// requiresOnDeviceRecognition) -- this only picks the input.

let micDeviceUIDKey = "commandem.micDeviceUID"

struct MicDevice: Identifiable, Hashable {
    let uid: String
    let name: String
    var id: String { uid }
}

enum MicDeviceRoutingError: LocalizedError {
    case unavailable

    var errorDescription: String? {
        "The selected microphone is unavailable. Choose another input device."
    }
}

enum MicDevices {
    /// Audio input devices from Core Audio, the same registry used to route
    /// AVAudioEngine. AVCaptureDevice omits some USB audio-only hardware (the
    /// Yeti GX field failure), which left a valid saved UID absent from the
    /// picker and made SwiftUI treat the selection as invalid.
    static func inputs() -> [MicDevice] {
        var address = AudioObjectPropertyAddress(
            mSelector: kAudioHardwarePropertyDevices,
            mScope: kAudioObjectPropertyScopeGlobal,
            mElement: kAudioObjectPropertyElementMain)
        var byteCount: UInt32 = 0
        guard AudioObjectGetPropertyDataSize(AudioObjectID(kAudioObjectSystemObject),
                                             &address, 0, nil, &byteCount) == noErr,
              byteCount > 0 else { return [] }
        var ids = [AudioDeviceID](repeating: 0,
                                  count: Int(byteCount) / MemoryLayout<AudioDeviceID>.size)
        let status = ids.withUnsafeMutableBytes { bytes in
            AudioObjectGetPropertyData(AudioObjectID(kAudioObjectSystemObject),
                                       &address, 0, nil, &byteCount, bytes.baseAddress!)
        }
        guard status == noErr else { return [] }
        return ids.compactMap { id in
            guard hasInputStreams(id),
                  let uid = stringProperty(kAudioDevicePropertyDeviceUID, device: id),
                  let name = stringProperty(kAudioObjectPropertyName, device: id) else { return nil }
            return MicDevice(uid: uid, name: name)
        }
        .sorted { $0.name.localizedStandardCompare($1.name) == .orderedAscending }
    }

    private static func hasInputStreams(_ device: AudioDeviceID) -> Bool {
        var address = AudioObjectPropertyAddress(
            mSelector: kAudioDevicePropertyStreams,
            mScope: kAudioDevicePropertyScopeInput,
            mElement: kAudioObjectPropertyElementMain)
        var byteCount: UInt32 = 0
        return AudioObjectGetPropertyDataSize(device, &address, 0, nil, &byteCount) == noErr
            && byteCount >= UInt32(MemoryLayout<AudioStreamID>.size)
    }

    private static func stringProperty(_ selector: AudioObjectPropertySelector,
                                       device: AudioDeviceID) -> String? {
        var address = AudioObjectPropertyAddress(
            mSelector: selector,
            mScope: kAudioObjectPropertyScopeGlobal,
            mElement: kAudioObjectPropertyElementMain)
        var value: CFString?
        var byteCount = UInt32(MemoryLayout<CFString?>.size)
        let status = withUnsafeMutablePointer(to: &value) { pointer in
            AudioObjectGetPropertyData(device, &address, 0, nil, &byteCount, pointer)
        }
        guard status == noErr, let value else { return nil }
        return value as String
    }

    /// Translate an AVCaptureDevice uniqueID (== the Core Audio device UID) to an
    /// AudioDeviceID so the engine's input node can be pointed at it.
    static func deviceID(forUID uid: String) -> AudioDeviceID? {
        var addr = AudioObjectPropertyAddress(
            mSelector: kAudioHardwarePropertyTranslateUIDToDevice,
            mScope: kAudioObjectPropertyScopeGlobal,
            mElement: kAudioObjectPropertyElementMain)
        var devID = AudioDeviceID(0)
        var cfUID = uid as CFString
        var outSize = UInt32(MemoryLayout<AudioDeviceID>.size)
        let inSize = UInt32(MemoryLayout<CFString>.size)
        let status = withUnsafeMutablePointer(to: &cfUID) { uidPtr -> OSStatus in
            AudioObjectGetPropertyData(AudioObjectID(kAudioObjectSystemObject),
                                       &addr, inSize, uidPtr, &outSize, &devID)
        }
        return (status == noErr && devID != 0) ? devID : nil
    }

    /// Route an engine's input node at the user's chosen device (no-op when
    /// unset or unresolvable -> the system default input is used). Best-effort:
    /// a device that just unplugged simply falls back to the default.
    static func applyPreferred(to engine: AVAudioEngine) throws {
        guard let uid = UserDefaults.standard.string(forKey: micDeviceUIDKey),
              !uid.isEmpty else { return }
        guard let devID = deviceID(forUID: uid) else { throw MicDeviceRoutingError.unavailable }
        try engine.inputNode.auAudioUnit.setDeviceID(devID)
    }
}

// MicTester runs a lightweight capture on the chosen device and publishes a live
// input level (0...1), so the Settings "Test" shows the mic is actually hearing
// audio -- the direct answer to "I tested it and nothing happened."
@MainActor
final class MicTester: ObservableObject {
    @Published private(set) var level: Double = 0
    @Published private(set) var running = false
    @Published private(set) var starting = false
    @Published private(set) var error = ""
    private let engine = AVAudioEngine()
    private var tapInstalled = false
    private var didObserveAudio = false
    private static let logger = Logger(subsystem: "com.scarcrux.commandem.menubar",
                                       category: "MicrophoneTest")

    func toggle() { running ? stop() : start() }

    func start() {
        guard !running, !starting else { return }
        starting = true
        error = ""
        AVCaptureDevice.requestAccess(for: .audio) { [weak self] ok in
            Task { @MainActor in
                guard let self else { return }
                self.starting = false
                guard ok else {
                    self.error = "Microphone access denied (System Settings ▸ Privacy & Security ▸ Microphone)."
                    return
                }
                do {
                    try MicDevices.applyPreferred(to: self.engine)
                } catch {
                    self.error = error.localizedDescription
                    Self.logger.error("Input routing failed: \(error.localizedDescription, privacy: .public)")
                    return
                }
                let input = self.engine.inputNode
                // The input scope is the hardware format. This matters for USB
                // microphones whose rate differs from the old/default device:
                // AVAudioInputNode cannot convert, and applying its stale output
                // format to the tap raises an AVFAudio exception.
                let fmt = input.inputFormat(forBus: 0)
                guard fmt.sampleRate > 0, fmt.channelCount > 0 else {
                    self.error = "No usable input device (check System Settings ▸ Sound ▸ Input)."
                    return
                }
                do {
                    if #available(macOS 27.0, *) {
                        let frames = AVAudioFrameCount(fmt.sampleRate * 0.1)
                        try input.installAudioTap(onBus: 0, bufferSize: frames, format: fmt) {
                            [weak self] buffer, _ in
                            let lvl = MicTester.rms(AVAudioPCMBuffer(copying: buffer))
                            Task { @MainActor in self?.receive(level: lvl) }
                        }
                    } else {
                        input.installTap(onBus: 0, bufferSize: 1024, format: fmt) {
                            [weak self] buffer, _ in
                            let lvl = MicTester.rms(buffer)
                            Task { @MainActor in self?.receive(level: lvl) }
                        }
                    }
                    self.tapInstalled = true
                    self.engine.prepare()
                    try self.engine.start()
                    self.running = true
                    Self.logger.info("Test capture started: rate=\(fmt.sampleRate, privacy: .public) channels=\(fmt.channelCount, privacy: .public)")
                } catch {
                    self.removeTap()
                    self.error = "Microphone unavailable: \(error.localizedDescription)"
                    Self.logger.error("Test capture failed: \(error.localizedDescription, privacy: .public)")
                }
            }
        }
    }

    func stop() {
        guard running || engine.isRunning || tapInstalled else { return }
        if engine.isRunning { engine.stop() }
        removeTap()
        engine.reset()
        running = false
        level = 0
        didObserveAudio = false
        Self.logger.info("Test capture stopped")
    }

    private func removeTap() {
        guard tapInstalled else { return }
        engine.inputNode.removeTap(onBus: 0)
        tapInstalled = false
    }

    private func receive(level: Double) {
        self.level = level
        if !didObserveAudio, level > 0.005 {
            didObserveAudio = true
            Self.logger.info("Test capture received audible input")
        }
    }

    nonisolated private static func rms(_ buf: AVAudioPCMBuffer) -> Double {
        guard let ch = buf.floatChannelData else { return 0 }
        let n = Int(buf.frameLength)
        guard n > 0 else { return 0 }
        let data = ch[0]
        var sum: Float = 0
        for i in 0..<n { let s = data[i]; sum += s * s }
        let rms = (sum / Float(n)).squareRoot()
        // Speech RMS sits ~0.01-0.1; scale so a normal voice fills the meter.
        return min(1.0, Double(rms) * 20)
    }
}

// DictationSettingsSection: the input-device picker + the live test meter, for
// embedding in the Settings window.
struct DictationSettingsSection: View {
    @AppStorage(micDeviceUIDKey) private var micUID = ""
    @AppStorage(VoiceCommandPrefs.handsFreeConfirmationKey)
    private var handsFreeConfirmation = true
    @StateObject private var tester = MicTester()
    @State private var devices: [MicDevice] = []

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Picker("Input device", selection: $micUID) {
                Text("System default").tag("")
                if !micUID.isEmpty, !devices.contains(where: { $0.uid == micUID }) {
                    Text("Unavailable device").tag(micUID)
                }
                ForEach(devices) { Text($0.name).tag($0.uid) }
            }
            .onChange(of: micUID) { _ in if tester.running { tester.stop() } }

            HStack(spacing: 10) {
                Button(tester.starting ? "Starting…" : (tester.running ? "Stop test" : "Test microphone")) {
                    tester.toggle()
                }
                .disabled(tester.starting)
                if tester.running {
                    GeometryReader { geo in
                        ZStack(alignment: .leading) {
                            RoundedRectangle(cornerRadius: 3).fill(Color.secondary.opacity(0.2))
                            RoundedRectangle(cornerRadius: 3)
                                .fill(tester.level > 0.02 ? Color.green : Color.secondary.opacity(0.4))
                                .frame(width: max(2, geo.size.width * tester.level))
                        }
                    }
                    .frame(height: 8)
                    Text(tester.level > 0.02 ? "hearing you" : "Silent. Try speaking.")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
            if !tester.error.isEmpty {
                Text(tester.error).font(.caption).foregroundStyle(StatusPalette.bad)
            }
            Toggle("Listen for spoken command confirmation", isOn: $handsFreeConfirmation)
            Text("After repeating a recognized command, listen for “run” or “cancel.” Destructive commands require their full confirmation phrase.")
                .font(.caption).foregroundStyle(.secondary)
            Text("Dictation is transcribed on this Mac, nothing goes to the cloud. Ordinary speech becomes composer text. Say “\(AgentIdentityPrefs.name), …” to request an app command you can preview first. You can change the name under Settings > Chat.")
                .font(.caption).foregroundStyle(.secondary)
        }
        .onAppear { devices = MicDevices.inputs() }
        .onDisappear { tester.stop() }
    }
}
