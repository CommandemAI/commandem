import Foundation

enum MissionChatDraft {
    static let note = "Chat work is not checked automatically."

    static func line(missionRef: String, preview: MissionLaunchPreview?) -> String {
        let prefix = "Mission \(missionRef). "
        guard let preview, preview.missionRef == missionRef else {
            return prefix + "Check configuration could not be read."
        }
        let gate = preview.doneMeans.gate.trimmingCharacters(in: .whitespacesAndNewlines)
            .components(separatedBy: .newlines).joined(separator: " ")
        if preview.doneMeans.state == .gate, !gate.isEmpty {
            return prefix + "Done means: \(gate)."
        }
        if preview.doneMeans.state == .noGate {
            return prefix + "No check is set for this Mission."
        }
        return prefix + "Check configuration could not be read."
    }

    typealias Exec = ([String]) async -> CommandemExec.Result

    static func prepare(_ draft: String, project: String, exec: Exec) async -> String {
        guard let ref = CommandemWeek.workRef(in: draft) else { return draft }
        // Launch already selects only a unique bound gate. Preview only: no execution.
        let result = await exec(MissionLaunchArgs.preview(project: project, mission: ref, inputs: MissionLaunchInputs()))
        var preview = result.ok ? MissionLaunchPreview.decode(result.output) : nil
        if preview?.project != project || (ref.contains("@") && preview?.missionRef != ref) { preview = nil }
        let resolvedRef = preview?.missionRef.isEmpty == false ? preview!.missionRef : ref
        return draft + "\n" + line(missionRef: resolvedRef, preview: preview)
    }

    @MainActor
    static func stage(_ draft: String, project: String, commandemPath: String?) {
        Task { @MainActor in
            let text = await prepare(draft, project: project) { args in
                await CommandemExec.capture(commandemPath: commandemPath, args, timeout: 10)
            }
            ChatRegistry.shared.chat(for: project).pendingDraft = text
        }
    }
}
