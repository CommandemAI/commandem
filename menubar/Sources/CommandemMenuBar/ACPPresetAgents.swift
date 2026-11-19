import AppKit
import Combine
import Foundation

/// OpenCode, Copilot CLI and Cursor CLI as first-class chat agents (Mission
/// 1138). They run through Commandem's generic ACP engine as `acp:<preset>`
/// profiles; Go owns the engine, the install check (`setup agents --json`, a
/// live PATH lookup) and the registry (`acp add --preset`). This type only
/// names them for the picker and sequences the one-time registration.
///
/// Labels carry "(ACP, preview)" on purpose: the three are documented ACP
/// servers whose native permission coverage Commandem has not verified.
enum ACPPresetAgents {
    struct Preset: Equatable {
        /// Routing id, `acp:<name>`.
        let id: String
        /// The `acp add --preset` id, also the profile name.
        let preset: String
        /// The `setup agents` row id (install check and sign-in).
        let installID: String
        let label: String
        let summary: String
        /// The name used in catalog status text ("OpenCode returned 3 model choices").
        let shortName: String
    }

    static let all: [Preset] = [
        Preset(id: "acp:opencode", preset: "opencode", installID: "opencode",
               label: "OpenCode (ACP, preview)",
               summary: "OpenCode over ACP (opencode acp). Its own sign-in; permission coverage unverified.",
               shortName: "OpenCode"),
        Preset(id: "acp:copilot", preset: "copilot", installID: "copilot",
               label: "Copilot CLI (ACP, preview)",
               summary: "GitHub Copilot over ACP (copilot --acp, public preview). Its own sign-in.",
               shortName: "Copilot CLI"),
        Preset(id: "acp:cursor", preset: "cursor", installID: "cursor",
               label: "Cursor CLI (ACP, preview)",
               summary: "Cursor over ACP (cursor-agent acp). Its own sign-in; permission coverage unverified.",
               shortName: "Cursor CLI"),
    ]

    static var ids: [String] { all.map(\.id) }
    static func lookup(_ agent: String) -> Preset? { all.first { $0.id == agent } }
    /// The preset a `model --agent <preset>` catalog id names (wire agent, not chat id).
    static func lookup(presetID: String) -> Preset? { all.first { $0.preset == presetID } }
    static func isPreset(_ agent: String) -> Bool { lookup(agent) != nil }
    static func label(for agent: String) -> String? { lookup(agent)?.label }
    static func summary(for agent: String) -> String? { lookup(agent)?.summary }

    /// The installed check is keyed by the `setup agents` row, not the chat id.
    static func installed(_ agent: String, cache: (String) -> Bool?) -> Bool? {
        guard let preset = lookup(agent) else { return cache(agent) }
        return cache(preset.installID)
    }

    /// Pure parse of `acp ls --json` into the registered profile names.
    static func registeredNames(_ output: String) -> Set<String>? {
        struct Report: Decodable { struct Agent: Decodable { let name: String }; let agents: [Agent] }
        guard let report = try? JSONDecoder().decode(Report.self, from: Data(output.utf8)) else { return nil }
        return Set(report.agents.map(\.name))
    }

    /// Picking an ACP preset needs a registered profile. Registering is the
    /// owner's decision (it names a sandbox posture), so it is asked once, on
    /// the explicit pick, and the answer is the registry entry itself: a Yes is
    /// remembered as the profile, a Cancel changes nothing and is not nagged.
    static func choose(_ agent: String, commandemPath: String?, then proceed: @escaping @MainActor (String) -> Void) {
        guard let preset = lookup(agent) else {
            Task { @MainActor in proceed(agent) }
            return
        }
        Task { @MainActor in
            let listed = await CommandemExec.capture(commandemPath: commandemPath, ["acp", "ls", "--json"], timeout: 15)
            if listed.ok, registeredNames(listed.output)?.contains(preset.preset) == true {
                proceed(agent); return
            }
            guard confirmRegistration(preset) else { return }
            let added = await CommandemExec.capture(
                commandemPath: commandemPath,
                ["acp", "add", preset.preset, "--preset", preset.preset, "--sandbox", "none"], timeout: 30)
            if added.ok { proceed(agent) } else { present(failure: added.combined, for: preset) }
        }
    }

    @MainActor
    private static func confirmRegistration(_ preset: Preset) -> Bool {
        let alert = NSAlert()
        alert.messageText = "Set up \(preset.label)?"
        alert.informativeText = "Commandem will register \(preset.preset) to run without a process sandbox. "
            + "Every permission request it makes still goes through Commandem's approval rules, "
            + "but nothing limits what an approved command can do. You can remove it later with "
            + "commandem acp rm \(preset.preset)."
        alert.addButton(withTitle: "Set up without sandbox")
        alert.addButton(withTitle: "Cancel")
        return alert.runModal() == .alertFirstButtonReturn
    }

    @MainActor
    private static func present(failure: String, for preset: Preset) {
        let alert = NSAlert()
        alert.messageText = "Could not set up \(preset.label)"
        alert.informativeText = String(failure.split(whereSeparator: \.isNewline).first ?? "no output").prefix(240).description
        alert.runModal()
    }
}

/// One observable that re-publishes every ACP preset catalog's changes, so a view adds a single
/// `@ObservedObject` instead of one per preset.
@MainActor
final class ACPPresetCatalogHub: ObservableObject {
    static let shared = ACPPresetCatalogHub()
    private var tokens: [AnyCancellable] = []
    private init() {
        tokens = AntigravityCatalogState.acpPresets.values.map { state in
            state.objectWillChange.sink { [weak self] _ in self?.objectWillChange.send() }
        }
    }
}
