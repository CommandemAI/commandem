#if DEBUG
import Foundation

/// Contract-shaped fixtures for the launch card, written from BUILD_PLAN.md's
/// `commandem launch --json` contract until the Go verb's own sample lands
/// (`loop-design/launch-sample.json`, unit 9). Used by snapshots and tests
/// only; nothing here is shown to a person as real data.
enum MissionLaunchFixtures {
    private static func doc(done: String, limits: String, who: String, history: String,
                            revision: String, launchable: Bool = true, blocked: String = "",
                            notes: String = "[]") -> String {
        """
        {"launch": {
          "schema_version": 1, "revision": "\(revision)",
          "project": "Commandem", "mission_ref": "Commandem@m-1a2b3c4d", "via": "enqueue",
          "launchable": \(launchable), "blocked_reason": "\(blocked)",
          "notes": \(notes),
          "policy": {"lifted": [], "added": [], "refused_lifts": [], "floor_mode": ""},
          "goal": {"title": "Make the fleet board sort by Mission step",
                   "note": "The board passes stepIndex nil; the field exists on the Mission.",
                   "tasks": [{"title": "Pass the real step index", "status": "pending"},
                             {"title": "Add the Step sort mode", "status": "pending"},
                             {"title": "Confirm the column with the owner", "status": "ask"},
                             {"title": "Write the probe test", "status": "done"}]},
          "done_means": \(done),
          "limits": \(limits),
          "who": \(who),
          "history": \(history),
          "argv": ["commandem", "enqueue", "Commandem", "--mission", "m-1a2b3c4d"]
        }}
        """
    }

    private static let who = """
    {"agent": "claude", "model": "sonnet", "effort": "medium", "account": "default", "source": "project binding",
     "fallback_agents": []}
    """
    private static let history = """
    {"state": "known", "runs": 6, "passed": 4, "failed": 2, "cost_range_usd": [1.4, 7.9],
     "label": "past runs, not a prediction"}
    """

    /// A reviewed, preflighted gate; hard limits where the platform gives them.
    static let gate = doc(
        done: """
        {"state": "gate", "gate": "board-step-sort", "reviewed": "yes", "preflighted": "yes",
         "plain": "Passes only when the board test sorts by step and fails on the unchanged tree."}
        """,
        limits: """
        [{"name": "writes", "value": "the run's own worktree only", "enforced_by": "kernel_sandbox", "note": ""},
         {"name": "egress", "value": "no network", "enforced_by": "kernel_sandbox", "note": ""},
         {"name": "commands", "value": "no push, no history rewrite, no cloud CLIs", "enforced_by": "deny_list",
          "note": "Matched by command name. A wrapped command can slip past it."},
         {"name": "turns", "value": "25", "enforced_by": "run_cap", "note": ""},
         {"name": "budget", "value": "$10", "enforced_by": "run_cap", "note": "May overshoot by one turn."}]
        """,
        who: who, history: history, revision: "9f3c1a77e0b2",
        notes: """
        ["enqueue stores no agent unless --agent is given: the runner re-resolves the role binding when it dispatches, so who may differ if roles change before then"]
        """)

    /// No gate attached: nothing will check the work.
    static let noGate = doc(
        done: """
        {"state": "no_gate", "gate": "", "reviewed": "unknown", "preflighted": "unknown", "plain": ""}
        """,
        limits: """
        [{"name": "writes", "value": "the run's own worktree only", "enforced_by": "kernel_sandbox", "note": ""},
         {"name": "egress", "value": "no network", "enforced_by": "kernel_sandbox", "note": ""},
         {"name": "commands", "value": "no push, no history rewrite", "enforced_by": "deny_list", "note": ""},
         {"name": "turns", "value": "25", "enforced_by": "run_cap", "note": ""},
         {"name": "budget", "value": "$10", "enforced_by": "run_cap", "note": ""}]
        """,
        who: who,
        history: """
        {"state": "none", "runs": 0, "passed": 0, "failed": 0, "cost_range_usd": [0, 0],
         "label": "past runs, not a prediction"}
        """,
        revision: "2d7e55c0a1f4")

    /// A gate, but a mix of mechanisms: an agent-side sandbox, a limit that is
    /// not enforced, one commandem cannot report, and a mechanism name this
    /// build has never heard of (which must read as unknown).
    static let mixed = doc(
        done: """
        {"state": "gate", "gate": "board-step-sort", "reviewed": "yes", "preflighted": "no", "plain": ""}
        """,
        limits: """
        [{"name": "writes", "value": "the project directory", "enforced_by": "agent_sandbox",
          "note": "Enforced by codex's own workspace-write sandbox."},
         {"name": "egress", "value": "no outbound network", "enforced_by": "none",
          "note": "This agent has no network control."},
         {"name": "commands", "value": "unreported", "enforced_by": "unknown", "note": ""},
         {"name": "turns", "value": "40", "enforced_by": "run_cap", "note": ""},
         {"name": "budget", "value": "not reported on a subscription", "enforced_by": "firewall_v2", "note": ""}]
        """,
        who: """
        {"agent": "codex", "model": "gpt", "effort": "high", "account": "work", "source": "Loadout",
         "fallback_agents": ["claude"]}
        """,
        history: history, revision: "c41b09de7a58",
        notes: """
        ["If codex hits its limit the run may fail over to claude, which has a different write boundary."]
        """)

    /// A launch the CLI itself blocks: a codex run with no gate.
    static let blocked = doc(
        done: """
        {"state": "no_gate", "gate": "", "reviewed": "no", "preflighted": "no",
         "plain": "No gate is attached to this Mission: nothing will check this."}
        """,
        limits: """
        [{"name": "writes", "value": "the project directory", "enforced_by": "agent_sandbox", "note": ""},
         {"name": "turns", "value": "no turn cap", "enforced_by": "none",
          "note": "enqueue carries no --max-turns; this is a shape, not a cap."}]
        """,
        who: """
        {"agent": "codex", "model": "gpt", "effort": "high", "account": "work", "source": "Loadout",
         "fallback_agents": []}
        """,
        history: history, revision: "5be0d3a91c77", launchable: false,
        blocked: "a codex run with no gate has nothing to verify it; attach a gate first")

    static func preview(_ text: String) -> MissionLaunchPreview {
        MissionLaunchPreview.decode(text) ?? MissionLaunchPreview()
    }

    /// A verbatim copy of unit 9's `loop-design/launch-sample.json`.
    static let unitNineSample = #"""
{
  "launch": {
    "schema_version": 1,
    "revision": "0e00b95569515694-058e9d406e53f7dcf5c15c756b0b4e44aed204a877dbe1cd",
    "project": "alpha",
    "mission_ref": "alpha@m-f9ec9182",
    "via": "enqueue",
    "goal": {
      "title": "Ship the thing",
      "note": "Use key [redacted:anthropic-key] never",
      "tasks": [
        {
          "title": "write tests",
          "status": "pending"
        }
      ],
      "tasks_omitted": 0
    },
    "done_means": {
      "state": "no_gate",
      "gate": "",
      "reviewed": "no",
      "preflighted": "no",
      "plain": "No gate is attached to this Mission: nothing will check this."
    },
    "limits": [
      {
        "name": "writes",
        "value": "any path this user account can write",
        "enforced_by": "none",
        "note": "claude has no write boundary here. An approved run executes in an isolated worktree unless approved --in-place, which keeps your tree untouched but does not stop writes elsewhere; the runner may execute differently"
      },
      {
        "name": "egress",
        "value": "git push, gh, curl, wget, ssh/scp/rsync, package publish and cloud CLIs refused by name",
        "enforced_by": "deny_list",
        "note": "best-effort: the list is built from your effective policy and matches command names, so a wrapped command (git -C, sh -c) can evade it. It is not a boundary; --sandbox is"
      },
      {
        "name": "commands",
        "value": "file edits auto-accepted; other tools depend on your Claude settings",
        "enforced_by": "deny_list",
        "note": "an approved run executes in acceptEdits, not bypassPermissions: edits are accepted, and whether other tools run depends on the allow rules in your Claude settings. The deny list is best-effort by name"
      },
      {
        "name": "turns",
        "value": "no turn cap",
        "enforced_by": "none",
        "note": "enqueue carries no --max-turns and an approved run is one execution turn after a read-only planning turn, but that is a shape, not a cap. In practice it is bounded by the $5 per-invocation backstop and the 20m0s per-turn timeout; ESCALATE, quota and context-review resumes can start further turns"
      },
      {
        "name": "budget",
        "value": "$5 per claude invocation",
        "enforced_by": "run_cap",
        "note": "claude's own --max-budget-usd backstop, applied by the claude CLI to the execution turn. It can overshoot, and cost can be missing on subscription accounts. enqueue cannot carry --max-budget-usd"
      }
    ],
    "who": {
      "agent": "claude",
      "model": "sonnet",
      "effort": "",
      "account": "default",
      "source": "role worker (default); account default",
      "fallback_agents": [],
      "failover_links": []
    },
    "policy": {
      "lifted": [],
      "added": [],
      "refused_lifts": [],
      "floor_mode": ""
    },
    "launchable": true,
    "blocked_reason": "",
    "history": {
      "state": "none",
      "scope": "",
      "runs": 0,
      "passed": 0,
      "failed": 0,
      "unchecked": 0,
      "cost_range_usd": null,
      "cost_reported_runs": 0,
      "label": "past runs, not a prediction"
    },
    "notes": [
      "the agent shown is pinned on the staged run; its model and effort are still resolved from the role binding when the runner dispatches"
    ],
    "argv": [
      "commandem",
      "enqueue",
      "--mission",
      "alpha@m-f9ec9182",
      "--agent",
      "claude",
      "--",
      "alpha",
      "Ship the thing\n\nUse key [redacted:anthropic-key] never\n\nOpen tasks:\n- write tests"
    ]
  }
}
"""#

    /// A verbatim copy of unit 9's `loop-design/launch-sample-capped.json`
    /// (a real per-run cap, enforced by `run_cap`).
    static let unitNineCappedSample = #"""
{
  "launch": {
    "schema_version": 1,
    "revision": "367137247a01da23-31b876406e53f7dcf558e04d6b0b4e44aed204a877aa8ab3",
    "project": "alpha",
    "mission_ref": "alpha@m-76128b39",
    "via": "enqueue",
    "goal": {
      "title": "Ship the thing",
      "note": "Use key [redacted:anthropic-key] never",
      "tasks": [
        {
          "title": "write tests",
          "status": "pending"
        }
      ],
      "tasks_omitted": 0
    },
    "done_means": {
      "state": "no_gate",
      "gate": "",
      "reviewed": "no",
      "preflighted": "no",
      "plain": "No gate is attached to this Mission: nothing will check this."
    },
    "limits": [
      {
        "name": "writes",
        "value": "any path this user account can write",
        "enforced_by": "none",
        "note": "claude has no write boundary here. An approved run executes in an isolated worktree unless approved --in-place, which keeps your tree untouched but does not stop writes elsewhere; the runner may execute differently"
      },
      {
        "name": "egress",
        "value": "git push, gh, curl, wget, ssh/scp/rsync, package publish and cloud CLIs refused by name",
        "enforced_by": "deny_list",
        "note": "best-effort: the list is built from your effective policy and matches command names, so a wrapped command (git -C, sh -c) can evade it. It is not a boundary; --sandbox is"
      },
      {
        "name": "commands",
        "value": "file edits auto-accepted; other tools depend on your Claude settings",
        "enforced_by": "deny_list",
        "note": "an approved run executes in acceptEdits, not bypassPermissions: edits are accepted, and whether other tools run depends on the allow rules in your Claude settings. If the agent ESCALATEs, the worker resume runs in bypassPermissions (roleWorkerTurn), which skips prompts for that turn. The deny list is best-effort by name"
      },
      {
        "name": "turns",
        "value": "no turn cap",
        "enforced_by": "none",
        "note": "enqueue carries no --max-turns (its budget cap is separate) and an approved run is one execution turn after a read-only planning turn, but that is a shape, not a cap. In practice it is bounded by the $1.00 run cost cap and the 20m0s per-turn timeout; ESCALATE, quota and context-review resumes can start further turns"
      },
      {
        "name": "budget",
        "value": "$1.00 per run",
        "enforced_by": "run_cap",
        "note": "stops at this total; if a turn reports no cost (or dies before its result) the run stops, so the bound is the known spend plus at most one turn's remaining budget (claude's own per-turn cap). The run stops with reason budget and needs attention. A capped run stops rather than failing over or waiting on quota (a quota refusal that spent nothing counts as an unreported turn). It counts agent turns only (plan, execute, ESCALATE and resumes); the runner and approve paths make no other model calls, and commands a gate or verify check runs are not counted. Cost is what claude reports, so one turn can overshoot; the $5 per-invocation backstop no longer applies to this run, since the cap is lower"
      }
    ],
    "who": {
      "agent": "claude",
      "model": "sonnet",
      "effort": "",
      "account": "default",
      "source": "role worker (default); account default",
      "fallback_agents": [],
      "failover_links": []
    },
    "policy": {
      "lifted": [],
      "added": [],
      "refused_lifts": [],
      "floor_mode": ""
    },
    "launchable": true,
    "blocked_reason": "",
    "history": {
      "state": "none",
      "scope": "",
      "runs": 0,
      "passed": 0,
      "failed": 0,
      "unchecked": 0,
      "cost_range_usd": null,
      "cost_reported_runs": 0,
      "label": "past runs, not a prediction"
    },
    "notes": [
      "the agent shown is pinned on the staged run; its model and effort are still resolved from the role binding when the runner dispatches"
    ],
    "argv": [
      "commandem",
      "enqueue",
      "--mission",
      "alpha@m-76128b39",
      "--agent",
      "claude",
      "--max-budget-usd",
      "1",
      "--",
      "alpha",
      "Ship the thing\n\nUse key [redacted:anthropic-key] never\n\nOpen tasks:\n- write tests"
    ]
  }
}
"""#
}
#endif
