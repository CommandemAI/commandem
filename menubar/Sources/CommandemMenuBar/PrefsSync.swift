import Foundation

// PrefsSync unifies app-side preference mirrors with the CLI's
// settings.toml -- previously separate stores for ONE preference that never
// talked (the customizability audit's split-brain findings, fixed on the
// owner's call: "they should be in sync"). Two prefs ride it today:
//   - default_mode  <-> the app's default chat mode (two-way; see below)
//   - focus_window  ->  the "working ... ago" marker window (read-only:
//     the app has no UI to set it, so there is nothing to write back;
//     `commandem prefs focus_window 2h` is the authoring surface)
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
final class PrefsSync {
    static let shared = PrefsSync()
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
            Task { @MainActor in PrefsSync.shared.defaultsChanged() }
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

    /// The effective focus window (seconds) for the sidebar's "working ...
    /// ago" marker, adopted from settings.toml `focus_window` at launch.
    /// Defaults to the same 30m as rules.defaultFocusWindow. Read from the
    /// sidebar render path -- a plain static, never a published property
    /// (the marker re-derives each render anyway; a mid-session pref edit
    /// lands on next launch, like every other TOML-side change).
    nonisolated(unsafe) static var focusWindowSeconds: TimeInterval = 1800
    /// The GLOBAL default snooze duration (settings.toml `snooze_duration`,
    /// Go syntax), adopted at launch like focus_window. Every app snooze
    /// dispatch reads this instead of a hard-coded "24h" (audit quick win:
    /// the pref existed CLI-side while the app ignored it). "24h" when unset.
    nonisolated(unsafe) static var snoozeDuration: String = "24h"
    /// settings.toml `directive_sync` ("ask" | "auto" | "off"; see
    /// support.DirectiveSyncOrDefault). DirectiveSyncCheck reads this to
    /// skip its own poll entirely under "off" -- adopted at launch like
    /// every other read-only mirror here (the app has no UI to SET this
    /// pref; `commandem prefs directive_sync <v>` is the authoring surface).
    /// "ask" when unset, matching the Go-side default.
    nonisolated(unsafe) static var directiveSyncMode: String = "ask"

    /// parseGoDuration handles the Go duration syntax settings.toml uses
    /// ("45m", "2h", "1h30m", "90s", "1.5h"). Returns seconds, or nil on
    /// anything it doesn't understand (the caller keeps the default).
    nonisolated static func parseGoDuration(_ s: String) -> TimeInterval? {
        let units: [(String, Double)] = [("h", 3600), ("m", 60), ("s", 1)]
        var rest = Substring(s.trimmingCharacters(in: .whitespaces))
        guard !rest.isEmpty else { return nil }
        var total: Double = 0
        while !rest.isEmpty {
            let digits = rest.prefix { $0.isNumber || $0 == "." }
            guard let n = Double(digits), !digits.isEmpty else { return nil }
            rest = rest.dropFirst(digits.count)
            guard let (u, mult) = units.first(where: { rest.hasPrefix($0.0) })
            else { return nil }
            total += n * mult
            rest = rest.dropFirst(u.count)
        }
        return total > 0 ? total : nil
    }

    private struct Envelope: Decodable {
        struct Settings: Decodable {
            let defaultMode: String?
            let focusWindow: String?
            let homeWidgets: String?
            let agentName: String?
            let snoozeDuration: String?
            let agent: String?
            let directiveSync: String?
        }
        let settings: Settings
        enum CodingKeys: String, CodingKey { case settings }
    }

    // adoptAgentName reconciles settings.toml `agent_name` with the app's
    // @AppStorage mirror (commandem.agentName). TOML wins at rest; when only the
    // app has a non-default name, the TOML side is seeded once. Never writes the
    // mirror on every launch (idempotent), so it does not thrash the defaults
    // notification the render doctrine watches.
    private func adoptAgentName(_ toml: String) {
        let mirror = UserDefaults.standard.string(forKey: AgentIdentityPrefs.key) ?? ""
        if !toml.isEmpty, toml != mirror {
            UserDefaults.standard.set(toml, forKey: AgentIdentityPrefs.key)
        } else if toml.isEmpty, !mirror.isEmpty, mirror != AgentIdentityPrefs.defaultName {
            let path = commandemPath?()
            Task.detached(priority: .utility) {
                _ = await CommandemExec.capture(commandemPath: path,
                                                ["prefs", "agent_name", mirror])
            }
        }
    }

    // adoptDefaultAgent reconciles settings.toml `agent` with the app's
    // defaultChatAgent mirror -- the adoptAgentName pattern verbatim: TOML
    // wins at rest; a mirror-only non-default value seeds TOML once;
    // idempotent, so no per-launch defaults writes.
    private func adoptDefaultAgent(_ toml: String) {
        let mirror = UserDefaults.standard.string(forKey: ChatAgentPrefs.defaultKey) ?? ""
        if ChatAgentPrefs.all.contains(toml), toml != mirror {
            UserDefaults.standard.set(toml, forKey: ChatAgentPrefs.defaultKey)
        } else if toml.isEmpty, ChatAgentPrefs.all.contains(mirror), mirror != "claude" {
            let path = commandemPath?()
            Task.detached(priority: .utility) {
                _ = await CommandemExec.capture(commandemPath: path,
                                                ["prefs", "agent", mirror])
            }
        }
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
            if let widgets = env.settings.homeWidgets, !widgets.isEmpty {
                let encoded = HomeLayout(encoded: widgets).normalized().encoded
                if UserDefaults.standard.string(forKey: HomeLayout.key) != encoded {
                    UserDefaults.standard.set(encoded, forKey: HomeLayout.key)
                }
            }
            if let fw = env.settings.focusWindow, let secs = Self.parseGoDuration(fw) {
                Self.focusWindowSeconds = secs
            }
            if let sd = env.settings.snoozeDuration, !sd.isEmpty {
                Self.snoozeDuration = sd
            }
            if let ds = env.settings.directiveSync, !ds.isEmpty {
                Self.directiveSyncMode = ds
            }
            // agent_name: TOML wins at rest (adopt into the @AppStorage mirror);
            // if only the app side has a non-default name, seed the TOML once so
            // the CLI agrees from now on. Same two-way discipline as default_mode.
            adoptAgentName(env.settings.agentName ?? "")
            // agent (the GLOBAL default coding agent): the same two-way
            // discipline, closing the provider-audit finding-3 remainder --
            // the desktop's defaultChatAgent used to live only in UserDefaults
            // while cmdChat resolved an omitted --agent through settings.toml,
            // so the two defaults could silently disagree (395.1).
            adoptDefaultAgent(env.settings.agent ?? "")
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
