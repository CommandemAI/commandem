import Foundation

// Fixture fleet views for the Bridge command view: snapshots and tests. Every
// value is invented. The payloads go through BridgeCommandSource.decode, the
// same path as `projects dashboard --fleet --json`.
extension BridgeFixtures {
    private static func fleetJSON(_ view: [String: Any], schema: Int = 1) -> BridgeCommandSource {
        let top: [String: Any] = ["schema_version": schema, "observed_at": nowString, "bridge_view": view]
        let data = (try? JSONSerialization.data(withJSONObject: top)) ?? Data()
        return BridgeCommandSource.decode(ok: true, output: String(decoding: data, as: UTF8.self))
    }

    private static func lane(_ id: String, _ kind: String, _ name: String, _ project: String, agent: String?, model: String?,
                             status: String, task: String?, mission: String?, result: String?, minutes: Int?,
                             chat: String? = nil, bench: String? = nil) -> [String: Any] {
        [
            "id": id, "kind": kind, "name": name, "project": project, "agent": agent as Any? ?? NSNull(),
            "model": model as Any? ?? NSNull(), "status": status, "current_task": task as Any? ?? NSNull(),
            "mission_ref": mission as Any? ?? NSNull(), "last_result": result as Any? ?? NSNull(),
            "last_update": minutes.map { ago($0) } as Any? ?? NSNull(), "age_seconds": minutes.map { $0 * 60 } as Any? ?? NSNull(),
            "chat_address": chat as Any? ?? NSNull(), "workbench": bench as Any? ?? NSNull(),
        ]
    }

    private static func campaign(_ id: String, _ title: String, _ project: String, _ done: Int, _ total: Int,
                                 due: String?, state: String, risk: Bool?) -> [String: Any] {
        ["id": id, "title": title, "project": project, "done": done, "total": total,
         "due": due as Any? ?? NSNull(), "deadline_state": state, "at_risk": risk as Any? ?? NSNull()]
    }

    private static func mission(_ id: String, _ title: String, _ project: String, _ done: Int, _ total: Int,
                                owner: String?, minutes: Int?) -> [String: Any] {
        ["id": id, "title": title, "project": project, "done": done, "total": total,
         "owning_lane": owner as Any? ?? NSNull(), "last_update": minutes.map { ago($0) } as Any? ?? NSNull()]
    }

    private static let availableSources: [String: Any] = Dictionary(
        uniqueKeysWithValues: ["approvals", "chat_lanes", "landings", "receipts", "roadmaps", "runs", "squadrons", "workbenches"]
            .map { ($0, ["status": "available", "as_of": NSNull(), "reason": "Fixture source."] as [String: Any]) })

    /// Busy fleet: more lanes, Campaigns and Missions than the card cap, a
    /// partial landings source, an at-risk and a late Campaign, a Mission with
    /// no tasks, and lanes with unreported facts.
    static var commandBusy: BridgeCommandSource {
        let lanes: [[String: Any]] = [
            lane("sq-1/claude-1", "squadron_member", "claude-1", "Commandem", agent: "claude", model: "sonnet", status: "running",
                 task: "Bridge command view screen", mission: "Commandem@m-e1371166", result: "Merged the data verb", minutes: 2,
                 chat: "claude@a1", bench: "/work/commandem-claude-1"),
            lane("sq-1/claude-2", "squadron_member", "claude-2", "Commandem", agent: "claude", model: "sonnet", status: "waiting_owner",
                 task: "Choose the release number format", mission: "Commandem@m-e1371166", result: nil, minutes: 9, chat: "claude@a2"),
            lane("codex@b1", "chat_lane", "@commandem-side", "Commandem", agent: "codex", model: nil, status: "running",
                 task: nil, mission: nil, result: nil, minutes: 17, chat: "codex@b1"),
            lane("sq-2/codex-1", "squadron_member", "codex-1", "Pathem", agent: "codex", model: "gpt-5", status: "running",
                 task: "Add the retry path test", mission: "Pathem@m-110a300a", result: "Test added, check passed", minutes: 4,
                 chat: "codex@b2", bench: "/work/pathem-codex-1"),
            lane("sq-2/claude-3", "squadron_member", "claude-3", "Pathem", agent: "claude", model: "opus", status: "blocked",
                 task: "Migrate the folder tree state", mission: "Pathem@m-110a300a", result: nil, minutes: 33, chat: "claude@a3"),
            lane("sq-3/gemini-1", "squadron_member", "gemini-1", "Docs Site", agent: "gemini", model: nil, status: "stale",
                 task: "Fix broken anchors", mission: nil, result: "Fixed 11 anchors", minutes: 190, chat: "gemini@c1"),
            lane("sq-3/claude-4", "squadron_member", "claude-4", "Data Pipeline", agent: "claude", model: "haiku", status: "idle",
                 task: nil, mission: nil, result: "Backfilled the fixtures", minutes: 75, chat: "claude@a4"),
            lane("sq-3/codex-2", "squadron_member", "codex-2", "Data Pipeline", agent: "codex", model: "gpt-5", status: "dead",
                 task: "Re-run the schema test", mission: nil, result: nil, minutes: 600),
            lane("sq-3/codex-3", "squadron_member", "codex-3", "Data Pipeline", agent: "codex", model: nil, status: "done",
                 task: "Done long ago", mission: nil, result: nil, minutes: 900),
            lane("Pathem-claude-1", "workbench", "claude-1", "Pathem", agent: nil, model: nil, status: "not_reported",
                 task: nil, mission: nil, result: nil, minutes: nil, bench: "/work/pathem-claude-1"),
            lane("Pathem-claude-2", "workbench", "claude-2", "Pathem", agent: nil, model: nil, status: "not_reported",
                 task: nil, mission: nil, result: nil, minutes: nil, bench: "/work/pathem-claude-2"),
        ]
        var sources = availableSources
        sources["landings"] = ["status": "partial", "as_of": NSNull(), "reason": "Some repository histories were unavailable."] as [String: Any]
        let campaigns: [[String: Any]] = [
            campaign("c-1", "Public beta ships on Black Friday", "Commandem", 6, 9, due: "2026-11-27", state: "atRisk", risk: true),
            campaign("c-2", "Replace every other bot a streamer runs", "AgenticBot", 10, 13, due: nil, state: "noDeadline", risk: nil),
            campaign("c-3", "Huntem is safe, private and operable", "Huntem", 1, 7, due: "2026-10-10", state: "late", risk: false),
            campaign("c-4", "Every eligible payout captured, hands-off", "Claimem", 4, 5, due: "2026-12-31", state: "upcoming", risk: false),
            campaign("c-5", "Folder tree and stacked panes", "Pathem", 2, 6, due: "2026-12-05", state: "upcoming", risk: nil),
            campaign("c-6", "Docs that match the product", "Docs Site", 0, 4, due: nil, state: "noDeadline", risk: nil),
            campaign("c-7", "Reliable nightly pipeline", "Data Pipeline", 3, 8, due: nil, state: "noDeadline", risk: nil),
            campaign("c-8", "Quantum checker release", "Quantem", 5, 6, due: nil, state: "noDeadline", risk: nil),
        ]
        let missions: [[String: Any]] = [
            mission("m-e1371166", "Bridge command view: lanes, squadrons and updates", "Commandem", 1, 6, owner: "sq-1/claude-1", minutes: 2),
            mission("m-110a300a", "Folder tree column and stacked panes", "Pathem", 3, 5, owner: "sq-2/codex-1", minutes: 4),
            mission("m-aa000001", "Release numbering", "Commandem", 4, 4, owner: nil, minutes: 60),
            mission("m-aa000002", "Fix broken anchors across the guide", "Docs Site", 2, 7, owner: nil, minutes: 190),
            mission("m-aa000003", "Backfill schema test fixtures", "Data Pipeline", 0, 3, owner: nil, minutes: nil),
            mission("m-aa000004", "Supporter-facing experience", "AgenticBot", 0, 0, owner: nil, minutes: nil),
            mission("m-aa000005", "Payout capture audit", "Claimem", 1, 2, owner: nil, minutes: 3000),
        ]
        let kinds = ["lane_beat", "landing", "mission_comment", "needs_you"]
        let summaries = ["Re-apply squadron launch button on the new Bridge", "Merge: account device linking with one-click confirm",
                         "Stacked panes landed on main, unreleased", "Approval waiting: git push origin main"]
        let projects = ["Commandem", "Commandem", "Pathem", "Docs Site"]
        let updates: [[String: Any]] = (0..<24).map { i in
            ["at": ago(1 + i * 7), "kind": kinds[i % 4], "project": projects[i % 4], "ref": "ref-\(i)",
             "summary": summaries[i % 4] + " (\(i + 1))"]
        }
        return fleetJSON(["lanes": lanes, "squadrons": [], "campaigns": campaigns, "missions": missions, "updates": updates,
                          "updates_has_more": true, "busy": 3, "waiting_on_you": 1, "sources": sources])
    }

    /// Quiet fleet: registered workbenches that have not reported, nothing else.
    static var commandEmpty: BridgeCommandSource {
        let lanes = [
            lane("Pathem-claude-1", "workbench", "claude-1", "Pathem", agent: nil, model: nil, status: "not_reported",
                 task: nil, mission: nil, result: nil, minutes: nil, bench: "/work/pathem-claude-1"),
        ]
        return fleetJSON(["lanes": lanes, "squadrons": [], "campaigns": [], "missions": [], "updates": [],
                          "updates_has_more": false, "busy": 0, "waiting_on_you": 0, "sources": availableSources])
    }

    static var dashboardCommandBusy: BridgeInput {
        var input = dashboardBusy
        input.command = commandBusy
        return input
    }

    static var dashboardCommandEmpty: BridgeInput {
        var input = dashboardEmpty
        input.command = commandEmpty
        return input
    }
}
