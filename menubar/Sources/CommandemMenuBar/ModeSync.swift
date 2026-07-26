import Foundation

// ModeSync unifies the app's default chat mode with the CLI's settings.toml
// `default_mode` -- previously two stores for ONE preference that never
// talked (the customizability audit's split-brain finding, fixed on the
// owner's call: "they should be in sync").
//
// Direction of truth follows the settings.toml doctrine (the `commandem
// model` precedent: TOML is what BOTH the shell and the GUI can see; a GUI
// process never inherits your shell's env):
//   - At launch, the TOML value is adopted into the app's @AppStorage
//     mirror (TOML wins at rest).
//   - When the app changes the mirror (Settings picker or the tray
//     submenu -- both bind the same key), the change writes through to
//     `commandem prefs default_mode <v>` fire-and-forget (last writer
//     wins, single-user).
// The app's PICKER stays curated (no "dontAsk" -- recorded rationale in
// ChatModePrefs), but an adopted TOML value passes through verbatim to the
// spawned proxy either way, so a power user's hand-set mode is honored
// even when the picker can't display it.
//
// Echo-safety: adoption sets `lastSeen` before touching defaults, so the
// observer sees value == lastSeen and does not write back; a same-value
// write-through is idempotent Go-side (SavePreferences edits only changed
// keys). The defaults observer fires for ANY defaults write (it is not
// per-key), so the handler is one in-memory read + compare -- cheap.
@MainActor
final class ModeSync {
    static let shared = ModeSync()
    private var observer: NSObjectProtocol?
    private var lastSeen = ""
    private var commandemPath: (() -> String?)?

    func start(commandemPath: @escaping () -> String?) {
        guard observer == nil else { return }
        self.commandemPath = commandemPath
        lastSeen = UserDefaults.standard.string(forKey: ChatModePrefs.defaultKey) ?? ""
        observer = NotificationCenter.default.addObserver(
            forName: UserDefaults.didChangeNotification, object: nil, queue: .main
        ) { _ in
            Task { @MainActor in ModeSync.shared.defaultsChanged() }
        }
        Task { await adoptFromToml() }
    }

    private func defaultsChanged() {
        let cur = UserDefaults.standard.string(forKey: ChatModePrefs.defaultKey) ?? ""
        guard cur != lastSeen else { return }
        lastSeen = cur
        guard !cur.isEmpty else { return }
        let path = commandemPath?()
        Task.detached(priority: .utility) {
            _ = await CommandemExec.capture(commandemPath: path,
                                            ["prefs", "default_mode", cur])
        }
    }

    private struct Envelope: Decodable {
        struct Settings: Decodable { let defaultMode: String? }
        let settings: Settings
        enum CodingKeys: String, CodingKey { case settings }
    }

    private func adoptFromToml() async {
        // One retry: at cold launch the commandem path may not be resolved yet.
        for attempt in 0..<2 {
            if attempt > 0 { try? await Task.sleep(nanoseconds: 5_000_000_000) }
            let r = await CommandemExec.capture(commandemPath: commandemPath?(),
                                                ["prefs", "--json"])
            guard r.ok, let d = r.output.data(using: .utf8) else { continue }
            let dec = JSONDecoder()
            dec.keyDecodingStrategy = .convertFromSnakeCase
            guard let env = try? dec.decode(Envelope.self, from: d) else { return }
            let toml = env.settings.defaultMode ?? ""
            let mirror = UserDefaults.standard.string(forKey: ChatModePrefs.defaultKey) ?? ""
            if !toml.isEmpty, toml != mirror {
                lastSeen = toml
                UserDefaults.standard.set(toml, forKey: ChatModePrefs.defaultKey)
            } else if toml.isEmpty, !mirror.isEmpty, mirror != "default" {
                // First sync on a machine where only the app pref exists:
                // seed the TOML side once so the CLI agrees from now on.
                let path = commandemPath?()
                Task.detached(priority: .utility) {
                    _ = await CommandemExec.capture(commandemPath: path,
                                                    ["prefs", "default_mode", mirror])
                }
            }
            return
        }
    }
}
