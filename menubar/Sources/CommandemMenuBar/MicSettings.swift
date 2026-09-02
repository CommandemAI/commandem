import AVFoundation
import CoreAudio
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

enum MicDevices {
    /// Audio input devices (built-in + external), newest AVFoundation API.
    static func inputs() -> [MicDevice] {
        let types: [AVCaptureDevice.DeviceType] = [.microphone, .external]
        let session = AVCaptureDevice.DiscoverySession(deviceTypes: types, mediaType: .audio, position: .unspecified)
        // De-dupe by uniqueID (a device can surface under two types).
        var seen = Set<String>()
        var out: [MicDevice] = []
        for d in session.devices where !seen.contains(d.uniqueID) {
            seen.insert(d.uniqueID)
            out.append(MicDevice(uid: d.uniqueID, name: d.localizedName))
        }
        return out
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
    static func applyPreferred(to engine: AVAudioEngine) {
        guard let uid = UserDefaults.standard.string(forKey: micDeviceUIDKey),
              !uid.isEmpty, let devID = deviceID(forUID: uid) else { return }
        try? engine.inputNode.auAudioUnit.setDeviceID(devID)
    }
}

// MicTester runs a lightweight capture on the chosen device and publishes a live
// input level (0...1), so the Settings "Test" shows the mic is actually hearing
// audio -- the direct answer to "I tested it and nothing happened."
@MainActor
final class MicTester: ObservableObject {
    @Published private(set) var level: Double = 0
    @Published private(set) var running = false
    @Published private(set) var error = ""
    private let engine = AVAudioEngine()

    func toggle() { running ? stop() : start() }

    func start() {
        error = ""
        AVCaptureDevice.requestAccess(for: .audio) { [weak self] ok in
            Task { @MainActor in
                guard let self else { return }
                guard ok else {
                    self.error = "Microphone access denied (System Settings ▸ Privacy & Security ▸ Microphone)."
                    return
                }
                MicDevices.applyPreferred(to: self.engine)
                let input = self.engine.inputNode
                let fmt = input.outputFormat(forBus: 0)
                guard fmt.sampleRate > 0, fmt.channelCount > 0 else {
                    self.error = "No usable input device (check System Settings ▸ Sound ▸ Input)."
                    return
                }
                input.installTap(onBus: 0, bufferSize: 1024, format: fmt) { [weak self] buf, _ in
                    let lvl = MicTester.rms(buf)
                    Task { @MainActor in self?.level = lvl }
                }
                self.engine.prepare()
                do {
                    try self.engine.start()
                    self.running = true
                } catch {
                    input.removeTap(onBus: 0)
                    self.error = "Microphone unavailable: \(error.localizedDescription)"
                }
            }
        }
    }

    func stop() {
        guard running || engine.isRunning else { return }
        engine.stop()
        engine.inputNode.removeTap(onBus: 0)
        running = false
        level = 0
    }

    private static func rms(_ buf: AVAudioPCMBuffer) -> Double {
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
    @StateObject private var tester = MicTester()
    @State private var devices: [MicDevice] = []

    var body: some View {
        VStack(alignment: .leading, spacing: 8) {
            Picker("Input device", selection: $micUID) {
                Text("System default").tag("")
                ForEach(devices) { Text($0.name).tag($0.uid) }
            }
            .onChange(of: micUID) { _ in if tester.running { tester.stop() } }

            HStack(spacing: 10) {
                Button(tester.running ? "Stop test" : "Test microphone") { tester.toggle() }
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
                    Text(tester.level > 0.02 ? "hearing you" : "silent — speak")
                        .font(.caption).foregroundStyle(.secondary)
                }
            }
            if !tester.error.isEmpty {
                Text(tester.error).font(.caption).foregroundStyle(StatusPalette.bad)
            }
            Text("Dictation transcribes ON-DEVICE (no cloud). The mic button is in the chat composer.")
                .font(.caption).foregroundStyle(.secondary)
        }
        .onAppear { devices = MicDevices.inputs() }
        .onDisappear { tester.stop() }
    }
}
