import Foundation

// PrefsSync unifies app-side preference mirrors with the CLI's
// settings.toml -- previously separate stores for ONE preference that never
// talked (the customizability audit's split-brain findings, fixed on the
// owner's call: "they should be in sync"). Preference mirrors include:
//   - default_mode  <-> the app's default chat mode (two-way; see below)
//   - focus_window  ->  the "working ... ago" marker window (read-only:
//     the app has no UI to set it, so there is nothing to write back;
//     `commandem prefs focus_window 2h` is the authoring surface)
//   - auto_resume_after_limit -> the acknowledged chat-resume mirror; its
//     Settings autosave writes TOML first, then explicitly acknowledges here.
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
    // Retires only launch reads still awaiting adoption; queued writers remain live.
    private var savedSettingsRevision: UInt64 = 0
    private var commandemPath: (() -> String?)?
    /// Test seams. Production leaves both at their defaults: the real defaults
    /// domain and the real `commandem prefs --json` fetch.
    var defaults: UserDefaults = .standard
    var fetchPrefs: ((String?) async -> (ok: Bool, output: String))?

    @discardableResult
    func start(commandemPath: @escaping () -> String?) -> Task<Void, Never>? {
        guard observer == nil else { return nil }
        self.commandemPath = commandemPath
        lastSeen = defaults.string(forKey: ChatModePrefs.defaultKey) ?? ""
        observer = NotificationCenter.default.addObserver(
            forName: UserDefaults.didChangeNotification, object: nil, queue: .main
        ) { _ in
            Task { @MainActor in PrefsSync.shared.defaultsChanged() }
        }
        let expectedRevision = savedSettingsRevision
        return Task { await adoptFromToml(expectedRevision: expectedRevision) }
    }

    private func defaultsChanged() {
        let cur = defaults.string(forKey: ChatModePrefs.defaultKey) ?? ""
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
    /// settings.toml `interrupts` ("approvals" | "all"; see
    /// support.InterruptsOrDefault), adopted at launch. NotificationPreferences
    /// reads it to decide which kinds may banner. "approvals" when unset.
    nonisolated(unsafe) static var interruptsMode: String = "approvals"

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
            let interrupts: String?
            let autoResumeAfterLimit: Bool?
            let autonomy: String?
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
        let mirror = defaults.string(forKey: AgentIdentityPrefs.key) ?? ""
        if !toml.isEmpty, toml != mirror {
            defaults.set(toml, forKey: AgentIdentityPrefs.key)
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
        let mirror = defaults.string(forKey: ChatAgentPrefs.defaultKey) ?? ""
        if ChatAgentPrefs.all.contains(toml), toml != mirror {
            defaults.set(toml, forKey: ChatAgentPrefs.defaultKey)
        } else if toml.isEmpty, ChatAgentPrefs.all.contains(mirror), mirror != "claude" {
            let path = commandemPath?()
            Task.detached(priority: .utility) {
                _ = await CommandemExec.capture(commandemPath: path,
                                                ["prefs", "agent", mirror])
            }
        }
    }

    private func adoptFromToml(expectedRevision: UInt64) async {
        // One retry: at cold launch the commandem path may not be resolved yet.
        for attempt in 0..<2 {
            if attempt > 0 { try? await Task.sleep(nanoseconds: 5_000_000_000) }
            guard expectedRevision == savedSettingsRevision else { return }
            let path = commandemPath?()
            let r: (ok: Bool, output: String)
            if let fetchPrefs {
                r = await fetchPrefs(path)
            } else {
                let c = await CommandemExec.capture(commandemPath: path, ["prefs", "--json"])
                r = (c.ok, c.output)
            }
            guard expectedRevision == savedSettingsRevision else { return }
            guard r.ok, let d = r.output.data(using: .utf8) else { continue }
            let dec = JSONDecoder()
            dec.keyDecodingStrategy = .convertFromSnakeCase
            guard let env = try? dec.decode(Envelope.self, from: d) else { return }
            adoptLaunchAutoResumeAfterLimit(env.settings.autoResumeAfterLimit,
                                           expectedRevision: expectedRevision, defaults: defaults)
            if let widgets = env.settings.homeWidgets, !widgets.isEmpty {
                let encoded = HomeLayout(encoded: widgets).normalized().encoded
                if defaults.string(forKey: HomeLayout.key) != encoded {
                    guard expectedRevision == savedSettingsRevision else { return }
                    defaults.set(encoded, forKey: HomeLayout.key)
                }
            }
            if let fw = env.settings.focusWindow, let secs = Self.parseGoDuration(fw) {
                guard expectedRevision == savedSettingsRevision else { return }
                Self.focusWindowSeconds = secs
            }
            if let sd = env.settings.snoozeDuration, !sd.isEmpty {
                guard expectedRevision == savedSettingsRevision else { return }
                Self.snoozeDuration = sd
            }
            if let ip = env.settings.interrupts, !ip.isEmpty {
                guard expectedRevision == savedSettingsRevision else { return }
                Self.interruptsMode = ip.lowercased()
            }
            if let ds = env.settings.directiveSync, !ds.isEmpty {
                guard expectedRevision == savedSettingsRevision else { return }
                Self.directiveSyncMode = ds
            }
            // agent_name: TOML wins at rest (adopt into the @AppStorage mirror);
            // if only the app side has a non-default name, seed the TOML once so
            // the CLI agrees from now on. Same two-way discipline as default_mode.
            guard expectedRevision == savedSettingsRevision else { return }
            adoptAgentName(env.settings.agentName ?? "")
            // agent (the GLOBAL default coding agent): the same two-way
            // discipline, closing the provider-audit finding-3 remainder --
            // the desktop's defaultChatAgent used to live only in UserDefaults
            // while cmdChat resolved an omitted --agent through settings.toml,
            // so the two defaults could silently disagree (395.1).
            guard expectedRevision == savedSettingsRevision else { return }
            adoptDefaultAgent(env.settings.agent ?? "")
            adoptLaunchAutonomy(env.settings.autonomy, expectedRevision: expectedRevision, defaults: defaults)
            let toml = env.settings.defaultMode ?? ""
            let mirror = defaults.string(forKey: ChatModePrefs.defaultKey) ?? ""
            if !toml.isEmpty, toml != mirror {
                guard expectedRevision == savedSettingsRevision else { return }
                lastSeen = toml
                defaults.set(toml, forKey: ChatModePrefs.defaultKey)
            } else if toml.isEmpty, !mirror.isEmpty, mirror != "default" {
                // First sync on a machine where only the app pref exists:
                // seed the TOML side once so the CLI agrees from now on.
                guard expectedRevision == savedSettingsRevision else { return }
                let path = commandemPath?()
                Task.detached(priority: .utility) {
                    _ = await CommandemExec.capture(commandemPath: path,
                                                    ["prefs", "default_mode", mirror])
                }
            }
            return
        }
    }

    /// Launch precedence for the autonomy tier: the app's own explicit key wins,
    /// then settings.toml `autonomy` (`commandem prefs autonomy <tier>`), then the
    /// shipped default (ChatAutonomyPrefs.defaultTier, unchanged here). So only an
    /// UNSET app key adopts the CLI value; an explicit app choice is never
    /// overwritten and an invalid tier is ignored. Reads the already-fetched
    /// `prefs --json` result, so nothing runs on a render path.
    @discardableResult
    func adoptLaunchAutonomy(_ configured: String?, expectedRevision: UInt64,
                             defaults: UserDefaults = .standard) -> Bool {
        guard expectedRevision == savedSettingsRevision else { return false }
        let tiers = ["standard", "guarded", "guarded-web", "full"]
        guard let tier = configured?.trimmingCharacters(in: .whitespaces).lowercased(),
              tiers.contains(tier),
              defaults.string(forKey: ChatAutonomyPrefs.key) == nil else { return false }
        defaults.set(tier, forKey: ChatAutonomyPrefs.key)
        return true
    }

    /// The `autonomy` value in a `prefs --json` envelope, nil when absent or unreadable.
    nonisolated static func launchAutonomy(fromPrefsJSON data: Data) -> String? {
        let dec = JSONDecoder()
        dec.keyDecodingStrategy = .convertFromSnakeCase
        return (try? dec.decode(Envelope.self, from: data))?.settings.autonomy
    }

    // The Settings toggle captures this ticket before awaiting its CLI write.
    // A newer accepted raw-settings save must retire the older completion too.
    var autoResumeAfterLimitRevision: UInt64 { savedSettingsRevision }

    @discardableResult
    func adoptLaunchAutoResumeAfterLimit(_ configured: Bool?, expectedRevision: UInt64,
                                        defaults: UserDefaults = .standard) -> Bool {
        guard expectedRevision == savedSettingsRevision else { return false }
        let wanted = configured ?? true
        if (defaults.object(forKey: ChatLimitResumePrefs.defaultKey) as? Bool ?? true) != wanted {
            defaults.set(wanted, forKey: ChatLimitResumePrefs.defaultKey)
        }
        return true
    }

    // Called only after the canonical CLI write acknowledged success. Never
    // echo mirror changes back into TOML through the defaults observer.
    @discardableResult
    func acknowledgeAutoResumeAfterLimit(_ enabled: Bool, expectedRevision: UInt64,
                                         defaults: UserDefaults = .standard) -> Bool {
        guard expectedRevision == savedSettingsRevision else { return false }
        savedSettingsRevision &+= 1
        if (defaults.object(forKey: ChatLimitResumePrefs.defaultKey) as? Bool ?? true) != enabled {
            defaults.set(enabled, forKey: ChatLimitResumePrefs.defaultKey)
        }
        return true
    }
}
// External proposal only; no compile, native execution or production copy.
// No explicit CLI, provider or session action is added here. Changed mirrors may
// invoke existing ordinary-UI chatKey reattachment behavior. Comments do not.
struct SavedSettingsAdoption: Equatable {
    let statusMessage: String
    init(statusMessage: String = "Saved.") { self.statusMessage = statusMessage }
}

enum SavedSettingsAdoptionFailure: Error, LocalizedError {
    case invalidEnvelope, unsupportedFocusDuration
    var errorDescription: String? {
        switch self {
        case .invalidEnvelope: return "Saved, but could not apply the settings response. Retry."
        case .unsupportedFocusDuration: return "Saved, but could not apply the focus duration. Retry."
        }
    }
}

fileprivate struct SavedSettingsFields: Decodable {
    let defaultMode: String?
    let focusWindow: String?
    let homeWidgets: String?
    let agentName: String?
    let snoozeDuration: String?
    let agent: String?
    let directiveSync: String?
    let interrupts: String?
    let autonomy: String?
    let chatAllowOverride: Bool?
    let powerMode: Bool?
    let autoResumeAfterLimit: Bool?
}
fileprivate struct SavedSettingsWire: Decodable { let settings: SavedSettingsFields }

extension PrefsSync {
    /// Pure validation for an accepted Reload baseline. No app adoption,
    /// defaults, cache, revision, CLI or provider work is performed.
    nonisolated static func validateSavedSettingsJSON(_ data: Data) throws {
        _ = try decodeSavedSettingsFields(data)
    }

    nonisolated fileprivate static func decodeSavedSettingsFields(_ data: Data) throws -> SavedSettingsFields {
        let decoder = JSONDecoder()
        decoder.keyDecodingStrategy = .convertFromSnakeCase
        let fields: SavedSettingsFields
        do { fields = try decoder.decode(SavedSettingsWire.self, from: data).settings }
        catch { throw SavedSettingsAdoptionFailure.invalidEnvelope }
        if let raw = fields.focusWindow, !raw.isEmpty,
           savedSettingsFocusDuration(raw) == nil {
            throw SavedSettingsAdoptionFailure.unsupportedFocusDuration
        }
        return fields
    }

    // Positive Go duration, with exact integer nanosecond accumulation.
    // Supports all Go units, including both Unicode microsecond spellings.
    // No change to the separate existing launch parser is made here.
    nonisolated fileprivate static func savedSettingsFocusDuration(_ raw: String) -> TimeInterval? {
        let bytes = Array(raw.utf8)
        var i = bytes.first == 43 ? 1 : 0
        let limit = UInt64(Int64.max)
        var total: UInt64 = 0
        let units: [([UInt8], UInt64)] = [
            (Array("ns".utf8), 1), (Array("us".utf8), 1_000),
            (Array("µs".utf8), 1_000), (Array("μs".utf8), 1_000),
            (Array("ms".utf8), 1_000_000), (Array("s".utf8), 1_000_000_000),
            (Array("m".utf8), 60_000_000_000), (Array("h".utf8), 3_600_000_000_000)]
        while i < bytes.count {
            let start = i
            var integer: UInt64 = 0
            while i < bytes.count, bytes[i] >= 48, bytes[i] <= 57 {
                let digit = UInt64(bytes[i] - 48)
                guard integer <= (limit - digit) / 10 else { return nil }
                integer = integer * 10 + digit
                i += 1
            }
            let hadInteger = i > start
            var fractionStart = i
            var fractionEnd = i
            if i < bytes.count, bytes[i] == 46 {
                i += 1
                fractionStart = i
                while i < bytes.count, bytes[i] >= 48, bytes[i] <= 57 { i += 1 }
                fractionEnd = i
            }
            guard hadInteger || fractionEnd > fractionStart else { return nil }
            guard let unit = units.first(where: { unit in
                i + unit.0.count <= bytes.count
                    && Array(bytes[i..<(i + unit.0.count)]) == unit.0
            }) else { return nil }
            i += unit.0.count
            let product = integer.multipliedReportingOverflow(by: unit.1)
            guard !product.overflow, product.partialValue <= limit else { return nil }
            // Scalar long multiplication, discarding exactly the fractional
            // decimal positions: no floating rounding/huge numerator needed.
            var fraction: UInt64 = 0
            if fractionEnd > fractionStart {
                for digit in bytes[fractionStart..<fractionEnd].reversed() {
                    fraction = (UInt64(digit - 48) * unit.1 + fraction) / 10
                }
            }
            guard product.partialValue <= limit - fraction else { return nil }
            let component = product.partialValue + fraction
            guard total <= limit - component else { return nil }
            total += component
        }
        guard total > 0 else { return nil }
        return Double(total) / 1_000_000_000
    }
}

extension PrefsSync {
    // The app-owned edit session captures previousJSON before editing and
    // advances it only after this entire synchronous adoption succeeds. The
    // caller performs its latest-generation/store guard immediately before
    // this method. Unchanged configured fields never touch a drifting mirror.
    @discardableResult
    func adoptSavedSettingsJSON(_ data: Data, previousJSON: Data,
                                defaults: UserDefaults = .standard) throws -> SavedSettingsAdoption {
        let prior = try Self.decodeSavedSettingsFields(previousJSON)
        let next = try Self.decodeSavedSettingsFields(data)
        func configured(_ value: String?) -> String? {
            guard let value, !value.isEmpty else { return nil }
            return value
        }
        let modeChanged = configured(prior.defaultMode) != configured(next.defaultMode)
        let focusChanged = configured(prior.focusWindow) != configured(next.focusWindow)
        let homeChanged = configured(prior.homeWidgets) != configured(next.homeWidgets)
        let nameChanged = configured(prior.agentName) != configured(next.agentName)
        let agentChanged = configured(prior.agent) != configured(next.agent)
        let snoozeChanged = configured(prior.snoozeDuration) != configured(next.snoozeDuration)
        let directiveChanged = configured(prior.directiveSync) != configured(next.directiveSync)
        let interruptsChanged = configured(prior.interrupts) != configured(next.interrupts)
        let autonomyChanged = configured(prior.autonomy) != configured(next.autonomy)
        let overrideChanged = (prior.chatAllowOverride ?? false) != (next.chatAllowOverride ?? false)
        let powerChanged = (prior.powerMode ?? false) != (next.powerMode ?? false)
        let autoResumeChanged = (prior.autoResumeAfterLimit ?? true) != (next.autoResumeAfterLimit ?? true)
        let focus: TimeInterval?
        if focusChanged {
            if let raw = configured(next.focusWindow) {
                guard let seconds = Self.savedSettingsFocusDuration(raw) else {
                    throw SavedSettingsAdoptionFailure.unsupportedFocusDuration
                }
                focus = seconds
            } else { focus = 1_800 }
        } else { focus = nil }
        // All decoding and potentially throwing preparation completed above.
        // Defaults writes below are synchronous, compare-gated and nonthrowing.
        struct Write { let key: String; let value: Any? }
        var writes: [Write] = []
        func planString(_ key: String, _ wanted: String?, fallback: String) -> String? {
            let current = defaults.string(forKey: key)
            guard (current ?? fallback) != (wanted ?? fallback) else { return current }
            writes.append(Write(key: key, value: wanted))
            return wanted
        }
        var finalStoredMode: String?
        if modeChanged {
            finalStoredMode = planString(ChatModePrefs.defaultKey, configured(next.defaultMode),
                                         fallback: "bypassPermissions")
        }
        if homeChanged {
            let wanted = configured(next.homeWidgets).map { HomeLayout(encoded: $0).normalized().encoded }
            let current = defaults.string(forKey: HomeLayout.key)
            let fallback = HomeLayout().normalized().encoded
            let currentEffective = current.map { HomeLayout(encoded: $0).normalized().encoded } ?? fallback
            if currentEffective != (wanted ?? fallback) {
                writes.append(Write(key: HomeLayout.key, value: wanted))
            }
        }
        if nameChanged {
            let trimmed = configured(next.agentName)?.trimmingCharacters(in: .whitespacesAndNewlines)
            let wanted = (trimmed == "" || trimmed == AgentIdentityPrefs.defaultName) ? nil : trimmed
            _ = planString(AgentIdentityPrefs.key, wanted, fallback: AgentIdentityPrefs.defaultName)
        }
        if agentChanged {
            let wanted = configured(next.agent)
            let admitted = ChatAgentPrefs.builtIn + ACPPresetAgents.ids + AgentModelPreferences.apiAgentIDs(
                raw: defaults.string(forKey: AgentModelPreferences.key) ?? "")
            // Terminal-only/unknown provider choices do not acquire invented
            // app routing. Existing launch adoption also ignores unsupported IDs.
            if wanted == nil || admitted.contains(wanted!) {
                _ = planString(ChatAgentPrefs.defaultKey, wanted, fallback: "claude")
            }
        }
        if autonomyChanged {
            _ = planString(ChatAutonomyPrefs.key, configured(next.autonomy), fallback: ChatAutonomyPrefs.defaultTier)
        }
        if overrideChanged, defaults.bool(forKey: "commandem.chatAllowOverride") != (next.chatAllowOverride ?? false) {
            writes.append(Write(key: "commandem.chatAllowOverride", value: next.chatAllowOverride ?? false))
        }
        if autoResumeChanged,
           (defaults.object(forKey: ChatLimitResumePrefs.defaultKey) as? Bool ?? true) != (next.autoResumeAfterLimit ?? true) {
            writes.append(Write(key: ChatLimitResumePrefs.defaultKey, value: next.autoResumeAfterLimit ?? true))
        }
        // Complete typed preparation succeeded. Even a comment-only accepted save
        // retires an earlier queued/in-flight launch read without mirror writes.
        savedSettingsRevision &+= 1
        // Mode is planned first. Echo bookkeeping must precede every mirror
        // write, including unrelated defaults notifications from other mirrors.
        if modeChanged { lastSeen = finalStoredMode ?? "" }
        for write in writes {
            if let value = write.value { defaults.set(value, forKey: write.key) }
            else { defaults.removeObject(forKey: write.key) }
        }
        // A registration-domain fallback can appear after key removal. The
        // production observer schedules a MainActor Task; settle its actual raw
        // echo value before this non-suspending method returns.
        if modeChanged { lastSeen = defaults.string(forKey: ChatModePrefs.defaultKey) ?? "" }
        if let focus, Self.focusWindowSeconds != focus { Self.focusWindowSeconds = focus }
        if snoozeChanged {
            let wanted = configured(next.snoozeDuration) ?? "24h"
            if Self.snoozeDuration != wanted { Self.snoozeDuration = wanted }
        }
        if directiveChanged {
            let wanted = configured(next.directiveSync)?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() ?? "ask"
            if Self.directiveSyncMode != wanted { Self.directiveSyncMode = wanted }
        }
        if interruptsChanged {
            // Re-adopt on save so "applies immediately" is true: the next
            // notification reads PrefsSync.interruptsMode.
            let wanted = configured(next.interrupts)?.trimmingCharacters(in: .whitespacesAndNewlines).lowercased() ?? "approvals"
            Self.interruptsMode = wanted == "all" ? "all" : "approvals"
        }
        var notices: [String] = []
        if overrideChanged { notices.append(next.chatAllowOverride == true ? "chat overrides armed" : "chat overrides disarmed") }
        if autonomyChanged { notices.append("autonomy updated") }
        if powerChanged { notices.append(next.powerMode == true ? "power mode enabled for new sessions" : "power mode disabled for new sessions") }
        return SavedSettingsAdoption(statusMessage: notices.isEmpty ? "Saved." : "Saved: " + notices.joined(separator: "; ") + ".")
    }
}
