import SwiftUI

// The Broadcast DIALOG is retired (home review C3): the same three actions
// (run command / queue task / broadcast goal) existed as three surfaces with
// drifting scope vocabularies, and the repo had already written this lesson
// once (the PWA de-scope): one honest surface beats two drifting ones. The
// HOME COMMAND INLET (HomeCommandBar) is now the one canonical broadcast
// surface -- every "Broadcast" entry point (palette, toolbar, app menu)
// focuses it via model.pendingInletMode. What remains here are the wire
// structs for the Go core's exec/orchestrate/conduct JSON, shared by the
// inlet and the run monitors. (Verbatim orchestrate broadcasts stay on the
// CLI; the inlet's goal mode is the conduct rung, the moat-first default.)

// Matches `commandem orchestrate --goal ... --json` (dry-run: the target list).
struct OrchestratePreview: Decodable {
    let goal: String
    let projects: [String]
    let fanout: Int
    let dry_run: Bool
}

// Matches the `--detach --json` confirmation from orchestrate/conduct: the run
// backgrounded itself (survives an app relaunch) instead of returning a final
// envelope. Shared by the Broadcast (orchestrate) + Conduct execute paths.
struct DetachedResponse: Decodable {
    let detached: Bool
    let verb: String
    let pid: Int
    let log: String
}

// Matches `commandem orchestrate --goal ... --execute --json`.
struct OrchestrateEnvelope: Decodable {
    let goal: String
    let fanout: Int
    let total_cost_usd: Double
    let results: [OrchestrateResult]
}

struct OrchestrateResult: Decodable, Identifiable {
    let project: String
    let reason: String
    let turns: Int?
    let cost_usd: Double?
    let branch: String?
    let diffstat: String?
    let note: String?
    let error: String?

    var id: String { project }
    var ok: Bool { (error ?? "").isEmpty }
    var statusLabel: String {
        if let e = error, !e.isEmpty { return "error: \(e)" }
        let hasChanges = !(branch ?? "").isEmpty
        return hasChanges ? reason : "\(reason), no changes"
    }
}

// Matches `commandem exec ... --json`.
struct ExecEnvelope: Decodable {
    let command: String
    let count: Int
    let failed: Int
    let results: [ExecResult]
}

struct ExecResult: Decodable, Identifiable {
    let project: String
    let working_dir: String
    let exit: Int
    let stdout: String?
    let stderr: String?
    let error: String?

    var id: String { project }
    var ok: Bool { error == nil && exit == 0 }
    var statusLabel: String {
        if let e = error, !e.isEmpty { return "error" }
        return exit == 0 ? "ok" : "exit \(exit)"
    }
    var displayText: String {
        var parts: [String] = []
        if let e = error, !e.isEmpty { parts.append(e) }
        if let o = stdout?.trimmingCharacters(in: .whitespacesAndNewlines), !o.isEmpty { parts.append(o) }
        if let s = stderr?.trimmingCharacters(in: .whitespacesAndNewlines), !s.isEmpty { parts.append(s) }
        let joined = parts.joined(separator: "\n")
        // Audit #7: exec --all over 40+ repos put MBs into one layout pass
        // (this feeds both the Command Center and Home). Tail slice: the
        // END of command output is what matters.
        let sl = DisplaySlice.tail(joined, cap: 16 * 1024)
        return sl.hidden > 0 ? "… (\(sl.hidden) earlier chars omitted)\n" + sl.shown : joined
    }
}

// Matches `commandem exec ... --dry-run --json`.
struct DryRunEnvelope: Decodable {
    let command: String
    let projects: [String]
    let dry_run: Bool
}
