import Foundation

// Fixture Debriefs built against loop-design/BUILD_PLAN.md's shared contract
// (unit 6 `commandem debrief` had not yet produced debrief-sample.json when
// this was written). Used by Snapshot.swift and the probe tests only.
enum DebriefFixture {
    private static func next(merge: Bool, branch: Bool = true) -> String {
        """
        [{"id":"mark_done","label":"Mark Mission done","argv":["commandem","roadmap","Pathem","--set","3","--status","done"],"side_effects":"Sets the Mission to done. A Mission linked to a GitHub issue closes that issue through sync.","available":true,"unavailable_reason":""},
         {"id":"retry","label":"Retry with the same settings","argv":["commandem","retry","--run","r-100"],"side_effects":"Stages a new queued run with the original settings. Nothing starts until the runner does.","available":true,"unavailable_reason":""},
         {"id":"new_task","label":"Stage a new task with a tighter brief","argv":["commandem","enqueue","--mission","Pathem@m-1a2b3c4d","--","Pathem"],"runnable":false,"needs_input":"task text, appended as the last argument","side_effects":"Stages a new task. Nothing runs yet.","available":true,"unavailable_reason":""},
         {"id":"merge","label":"Merge branch","argv":["commandem","workbench"],"side_effects":"Opens Review & Merge.","available":\(merge && branch),"unavailable_reason":"\(merge && branch ? "" : "Nothing to merge: no branch was recorded.")"},
         {"id":"discard","label":"Discard branch","argv":[],"side_effects":"Deletes the branch.","available":\(branch),"unavailable_reason":"\(branch ? "" : "No branch was recorded.")"},
         {"id":"replay","label":"Replay","argv":["commandem","replay","r-100"],"side_effects":"Read only.","available":true,"unavailable_reason":""},
         {"id":"park","label":"Park Mission","argv":["commandem","roadmap","Pathem","--set","3","--status","parked"],"side_effects":"Moves the Mission to parked.","available":false,"unavailable_reason":"The Mission is already done."}]
        """
    }

    private static func make(result: String, gate: String, changes: String, cost: String,
                             mission: String, evidence: String, failure: String, nextJSON: String) -> String {
        """
        {"debrief":{"schema_version":1,"run_id":"r-100","project":"Pathem","kind":"autopilot","mission_ref":"Pathem@m-1a2b3c4d",
         "asked_for":{"task":"Add retry with backoff to the sync worker and cover it with a test.","mission_title":"Sync worker is resilient"},
         "who":{"agent":"example-agent","model":"large","effort":"high","account":"work"},
         "started_at":"2026-11-04T09:00:00Z","ended_at":"2026-11-04T09:14:00Z","duration_seconds":840,
         "result":\(result),"gate":\(gate),"changes":\(changes),"cost":\(cost),"mission":\(mission),
         "evidence":\(evidence),"failure_summary":\(failure),"next":\(nextJSON)}}
        """
    }

    /// Success with a passing gate.
    static let successWithGate = make(
        result: #"{"phase":"done","reason":"done","stopped_by":"goal"}"#,
        gate: #"{"state":"passed","source":"outcome_gate","name":"sync-retry","evidence":"go test ./sync passed, 14 tests","evidence_age_seconds":120}"#,
        changes: #"{"state":"known","branch":"agent/sync-retry","files":4,"insertions":96,"deletions":11,"left_dirty":"no","touched_rules":[]}"#,
        cost: #"{"state":"reported","usd":2.41,"turns":18}"#,
        mission: #"{"status":"now","changed_during_run":"yes","changed_to":"done","backed_by_gate":"yes"}"#,
        evidence: #"{"state":"recorded","missing":[]}"#,
        failure: "[]", nextJSON: next(merge: true))

    /// No gate: reads Unverified, never success.
    static let noGate = make(
        result: #"{"phase":"done","reason":"done","stopped_by":"goal"}"#,
        gate: #"{"state":"none","source":"none","name":"","evidence":"","evidence_age_seconds":0}"#,
        changes: #"{"state":"known","branch":"agent/sync-retry","files":2,"insertions":40,"deletions":3,"left_dirty":"unknown","touched_rules":[]}"#,
        cost: #"{"state":"not_reported","usd":0,"turns":9}"#,
        mission: #"{"status":"now","changed_during_run":"no","changed_to":"","backed_by_gate":"unknown"}"#,
        evidence: #"{"state":"recorded","missing":[]}"#,
        failure: "[]", nextJSON: next(merge: true))

    /// Failed with a short summary.
    static let failed = make(
        result: #"{"phase":"failed","reason":"verify failed 3 times","stopped_by":"turn_cap"}"#,
        gate: #"{"state":"failed","source":"verify_command","name":"sync-retry","evidence":"TestBackoffCapsAtThirtySeconds failed","evidence_age_seconds":300}"#,
        changes: #"{"state":"known","branch":"agent/sync-retry","files":3,"insertions":71,"deletions":9,"left_dirty":"yes","touched_rules":[]}"#,
        cost: #"{"state":"reported","usd":4.87,"turns":25}"#,
        mission: #"{"status":"now","changed_during_run":"no","changed_to":"","backed_by_gate":"no"}"#,
        evidence: #"{"state":"recorded","missing":[]}"#,
        failure: #"["The run used all 25 turns.","The gate failed on its last three checks: backoff did not cap at 30s.","The working tree still holds uncommitted edits to sync/worker.go."]"#,
        nextJSON: next(merge: false))

    /// Evidence incomplete.
    static let evidenceIncomplete = make(
        result: #"{"phase":"done","reason":"done","stopped_by":"unknown"}"#,
        gate: #"{"state":"unknown","source":"unknown","name":"","evidence":"","evidence_age_seconds":0}"#,
        changes: #"{"state":"unknown","branch":"","files":0,"insertions":0,"deletions":0,"left_dirty":"unknown","touched_rules":[]}"#,
        cost: #"{"state":"not_reported","usd":0,"turns":0}"#,
        mission: #"{"status":"now","changed_during_run":"unknown","changed_to":"","backed_by_gate":"unknown"}"#,
        evidence: #"{"state":"incomplete","missing":["No receipt was written: the runner exited before finishing.","The worktree was removed, so the diff cannot be read."]}"#,
        failure: "[]", nextJSON: next(merge: false, branch: false))

    /// The run edited its own gate and the manifest, and moved the Mission with no passing gate behind it.
    static let touchedRules = make(
        result: #"{"phase":"done","reason":"done","stopped_by":"goal"}"#,
        gate: #"{"state":"vacuous","source":"outcome_gate","name":"sync-retry","evidence":"gate passed on an unchanged tree","evidence_age_seconds":60}"#,
        changes: #"{"state":"known","branch":"agent/sync-retry","files":5,"insertions":33,"deletions":58,"left_dirty":"no","touched_rules":[".commandem/gates/sync-retry.json","commandem.toml"]}"#,
        cost: #"{"state":"reported","usd":1.12,"turns":11}"#,
        mission: #"{"status":"done","changed_during_run":"yes","changed_to":"done","backed_by_gate":"no","note":"status changes are not timestamped; an edit made outside the run's own branch cannot be detected"}"#,
        evidence: #"{"state":"recorded","missing":[]}"#,
        failure: "[]", nextJSON: next(merge: true))

    /// CAPTURED from the real gated demo run 1793833529 (passed outcome gate) after the turns/stopped_by fix.
    static let realGatedPassed = #"""
{
 "debrief": {
  "schema_version": 1,
  "run_id": "1793833529-f8d3a771923d",
  "project": "Project7",
  "kind": "runner",
  "mission_ref": "Project7@m-162d66e4",
  "asked_for": {
   "task": "README: remove the stale roadmap phase range README.md says the roadmap is 'milestones M1-M3, phases 0-7', but commandem.toml lists phases up to 10 at HEAD (and more in uncommitted work). Fix the sentence so it cannot be wrong: state the current range or just point at commandem.toml. README.md only.",
   "mission_title": "README: remove the stale roadmap phase range"
  },
  "who": {
   "agent": "example-agent",
   "model": "large",
   "effort": "",
   "account": "default"
  },
  "started_at": "2026-11-04T23:05:47Z",
  "ended_at": "2026-11-04T23:05:55Z",
  "duration_seconds": 8,
  "result": {
   "phase": "done",
   "reason": "done",
   "stopped_by": "gate"
  },
  "gate": {
   "state": "passed",
   "source": "outcome_gate",
   "name": "readme-roadmap-range",
   "evidence": "1 claim(s) passed",
   "evidence_age_seconds": 235
  },
  "changes": {
   "state": "known",
   "branch": "polaris/approve-Project7-20261104-180547-7a88",
   "files": 1,
   "insertions": 1,
   "deletions": 2,
   "left_dirty": "no_checkout",
   "touched_rules": [],
   "touched_rules_truncated": false,
   "base_note": "diff is the branch against its merge-base with the project's current checkout (main), not a base recorded at run start; if that checkout is not the branch the run started from, unrelated files can appear"
  },
  "cost": {
   "state": "reported",
   "usd": 0.20024000000000003,
   "turns": null,
   "cap_usd": 0,
   "unreported_turns": 0,
   "note": ""
  },
  "mission": {
   "status": "next",
   "changed_during_run": "unknown",
   "changed_to": "",
   "backed_by_gate": "unknown",
   "note": "status changes are not timestamped; a roadmap edit made outside the run's own branch cannot be detected"
  },
  "evidence": {
   "state": "recorded",
   "missing": []
  },
  "failure_summary": [],
  "next": [
   {
    "id": "mark_done",
    "label": "Mark Mission done",
    "argv": [
     "commandem",
     "roadmap",
     "Project7",
     "--set",
     "16",
     "--expect-id",
     "m-162d66e4",
     "--status",
     "done"
    ],
    "side_effects": "Sets the Mission status to done in commandem.toml. A Mission with a linked GitHub issue closes that issue when roadmap sync next runs (it also runs automatically after roadmap edits).",
    "available": true,
    "unavailable_reason": "",
    "surface": "cli",
    "runnable": true
   },
   {
    "id": "retry",
    "label": "Retry with the same settings",
    "argv": [],
    "side_effects": "Stages a NEW queued run copying this run's task and settings. The Mission link is dropped. Nothing starts until the runner. The brief cannot be changed.",
    "available": false,
    "unavailable_reason": "only failed or killed runs can be retried",
    "surface": "cli",
    "runnable": false
   },
   {
    "id": "new_task",
    "label": "Stage a new task with a tighter brief",
    "argv": [
     "commandem",
     "enqueue",
     "--mission",
     "Project7@m-162d66e4",
     "--",
     "Project7"
    ],
    "side_effects": "Stages a queued run for the project; nothing starts until the runner. Not directly runnable: argv is the command without the task text, which a person must write and append as the last argument.",
    "available": true,
    "unavailable_reason": "",
    "surface": "cli",
    "needs_input": "task text, appended as the last argument",
    "runnable": false
   },
   {
    "id": "park",
    "label": "Park the Mission (later)",
    "argv": [
     "commandem",
     "roadmap",
     "Project7",
     "--set",
     "16",
     "--expect-id",
     "m-162d66e4",
     "--status",
     "later"
    ],
    "side_effects": "Sets the Mission status to later in commandem.toml. It does not close a linked GitHub issue.",
    "available": true,
    "unavailable_reason": "",
    "surface": "cli",
    "runnable": true
   },
   {
    "id": "merge",
    "label": "Review and merge the branch",
    "argv": [],
    "side_effects": "Opens Branch Review in the app; a merge lands the branch in the project's main checkout and fires that repo's post-merge hook.",
    "available": true,
    "unavailable_reason": "",
    "surface": "app",
    "runnable": false
   },
   {
    "id": "discard",
    "label": "Discard the branch",
    "argv": [],
    "side_effects": "Opens Branch Review in the app; discarding deletes the branch and its commits.",
    "available": true,
    "unavailable_reason": "",
    "surface": "app",
    "runnable": false
   },
   {
    "id": "replay",
    "label": "Replay what happened",
    "argv": [
     "commandem",
     "replay",
     "1793833529-f8d3a771923d"
    ],
    "side_effects": "Read-only.",
    "available": true,
    "unavailable_reason": "",
    "surface": "cli",
    "runnable": true
   }
  ]
 }
}
"""#

    /// CAPTURED from a real `commandem debrief --json` (free text redacted, project renamed).
    static let realVacuousVerified = #"""
{
 "debrief": {
  "schema_version": 1,
  "run_id": "r-real",
  "project": "Example",
  "kind": "autopilot",
  "mission_ref": "",
  "asked_for": {
   "task": "(task text redacted)",
   "mission_title": ""
  },
  "who": {
   "agent": "example-agent",
   "model": "gpt-6-astra",
   "effort": "medium",
   "account": "default"
  },
  "started_at": "2026-10-13T10:47:12Z",
  "ended_at": "2026-10-13T10:50:50Z",
  "duration_seconds": 225,
  "result": {
   "phase": "done",
   "reason": "verified",
   "stopped_by": "gate"
  },
  "gate": {
   "state": "vacuous",
   "source": "verify_command",
   "name": "verify check",
   "evidence": "it accepted a run with no real change; the verify check passed on a branch with no changes",
   "evidence_age_seconds": 1916665
  },
  "changes": {
   "state": "unknown",
   "branch": "",
   "files": 0,
   "insertions": 0,
   "deletions": 0,
   "left_dirty": "unknown",
   "touched_rules": [],
   "touched_rules_truncated": false,
   "base_note": ""
  },
  "cost": {
   "state": "not_reported",
   "usd": 0,
   "turns": 1,
   "cap_usd": 0,
   "unreported_turns": 0,
   "note": ""
  },
  "mission": {
   "status": "",
   "changed_during_run": "unknown",
   "changed_to": "",
   "backed_by_gate": "unknown",
   "note": "run is not linked to a Mission"
  },
  "evidence": {
   "state": "recorded",
   "missing": []
  },
  "failure_summary": [
   "Gate passed, but on a branch with no changes, so it did not check this work"
  ],
  "next": [
   {
    "id": "mark_done",
    "label": "Mark Mission done",
    "argv": [],
    "side_effects": "Sets the Mission status to done in commandem.toml. A Mission with a linked GitHub issue closes that issue when roadmap sync next runs (it also runs automatically after roadmap edits). No passing gate backs this run (vacuous).",
    "available": false,
    "unavailable_reason": "run is not linked to a Mission",
    "surface": "cli",
    "runnable": false
   },
   {
    "id": "retry",
    "label": "Retry with the same settings",
    "argv": [],
    "side_effects": "Stages a NEW queued run copying this run's task and settings. The Mission link is dropped. Nothing starts until the runner. The brief cannot be changed.",
    "available": false,
    "unavailable_reason": "only failed or killed runs can be retried",
    "surface": "cli",
    "runnable": false
   },
   {
    "id": "new_task",
    "label": "Stage a new task with a tighter brief",
    "argv": [
     "commandem",
     "enqueue",
     "--",
     "Example"
    ],
    "side_effects": "Stages a queued run for the project; nothing starts until the runner. Not directly runnable: argv is the command without the task text, which a person must write and append as the last argument.",
    "available": true,
    "unavailable_reason": "",
    "surface": "cli",
    "needs_input": "task text, appended as the last argument",
    "runnable": false
   },
   {
    "id": "park",
    "label": "Park the Mission (later)",
    "argv": [],
    "side_effects": "Sets the Mission status to later in commandem.toml. It does not close a linked GitHub issue.",
    "available": false,
    "unavailable_reason": "run is not linked to a Mission",
    "surface": "cli",
    "runnable": false
   },
   {
    "id": "merge",
    "label": "Review and merge the branch",
    "argv": [],
    "side_effects": "Opens Branch Review in the app; a merge lands the branch in the project's main checkout and fires that repo's post-merge hook.",
    "available": false,
    "unavailable_reason": "this run has no isolated branch",
    "surface": "app",
    "runnable": false
   },
   {
    "id": "discard",
    "label": "Discard the branch",
    "argv": [],
    "side_effects": "Opens Branch Review in the app; discarding deletes the branch and its commits.",
    "available": false,
    "unavailable_reason": "this run has no isolated branch",
    "surface": "app",
    "runnable": false
   },
   {
    "id": "replay",
    "label": "Replay what happened",
    "argv": [
     "commandem",
     "replay",
     "r-real"
    ],
    "side_effects": "Read-only.",
    "available": true,
    "unavailable_reason": "",
    "surface": "cli",
    "runnable": true
   }
  ]
 }
}
"""#

    /// CAPTURED from a real `commandem debrief --json` (free text redacted, project renamed).
    static let realBlocked = #"""
{
 "debrief": {
  "schema_version": 1,
  "run_id": "r-real",
  "project": "Example",
  "kind": "autopilot",
  "mission_ref": "",
  "asked_for": {
   "task": "(task text redacted)",
   "mission_title": ""
  },
  "who": {
   "agent": "example-agent",
   "model": "",
   "effort": "",
   "account": "default"
  },
  "started_at": "2026-10-11T18:54:42Z",
  "ended_at": "2026-10-11T18:57:19Z",
  "duration_seconds": 155,
  "result": {
   "phase": "done",
   "reason": "blocked",
   "stopped_by": "unknown"
  },
  "gate": {
   "state": "unknown",
   "source": "unknown",
   "name": "",
   "evidence": "the record does not show whether a verify check was configured",
   "evidence_age_seconds": 0
  },
  "changes": {
   "state": "unknown",
   "branch": "",
   "files": 0,
   "insertions": 0,
   "deletions": 0,
   "left_dirty": "unknown",
   "touched_rules": [],
   "touched_rules_truncated": false,
   "base_note": ""
  },
  "cost": {
   "state": "not_reported",
   "usd": 0,
   "turns": 1,
   "cap_usd": 0,
   "unreported_turns": 0,
   "note": ""
  },
  "mission": {
   "status": "",
   "changed_during_run": "unknown",
   "changed_to": "",
   "backed_by_gate": "unknown",
   "note": "run is not linked to a Mission"
  },
  "evidence": {
   "state": "recorded",
   "missing": []
  },
  "failure_summary": [
   "The agent declared the goal blocked: (agent message redacted)",
   "Gate result inconclusive: the record does not show whether a verify check was configured"
  ],
  "next": [
   {
    "id": "mark_done",
    "label": "Mark Mission done",
    "argv": [],
    "side_effects": "Sets the Mission status to done in commandem.toml. A Mission with a linked GitHub issue closes that issue when roadmap sync next runs (it also runs automatically after roadmap edits). No passing gate backs this run (unknown).",
    "available": false,
    "unavailable_reason": "run is not linked to a Mission",
    "surface": "cli",
    "runnable": false
   },
   {
    "id": "retry",
    "label": "Retry with the same settings",
    "argv": [],
    "side_effects": "Stages a NEW queued run copying this run's task and settings. The Mission link is dropped. Nothing starts until the runner. The brief cannot be changed.",
    "available": false,
    "unavailable_reason": "only failed or killed runs can be retried",
    "surface": "cli",
    "runnable": false
   },
   {
    "id": "new_task",
    "label": "Stage a new task with a tighter brief",
    "argv": [
     "commandem",
     "enqueue",
     "--",
     "Example"
    ],
    "side_effects": "Stages a queued run for the project; nothing starts until the runner. Not directly runnable: argv is the command without the task text, which a person must write and append as the last argument.",
    "available": true,
    "unavailable_reason": "",
    "surface": "cli",
    "needs_input": "task text, appended as the last argument",
    "runnable": false
   },
   {
    "id": "park",
    "label": "Park the Mission (later)",
    "argv": [],
    "side_effects": "Sets the Mission status to later in commandem.toml. It does not close a linked GitHub issue.",
    "available": false,
    "unavailable_reason": "run is not linked to a Mission",
    "surface": "cli",
    "runnable": false
   },
   {
    "id": "merge",
    "label": "Review and merge the branch",
    "argv": [],
    "side_effects": "Opens Branch Review in the app; a merge lands the branch in the project's main checkout and fires that repo's post-merge hook.",
    "available": false,
    "unavailable_reason": "this run has no isolated branch",
    "surface": "app",
    "runnable": false
   },
   {
    "id": "discard",
    "label": "Discard the branch",
    "argv": [],
    "side_effects": "Opens Branch Review in the app; discarding deletes the branch and its commits.",
    "available": false,
    "unavailable_reason": "this run has no isolated branch",
    "surface": "app",
    "runnable": false
   },
   {
    "id": "replay",
    "label": "Replay what happened",
    "argv": [
     "commandem",
     "replay",
     "r-real"
    ],
    "side_effects": "Read-only.",
    "available": true,
    "unavailable_reason": "",
    "surface": "cli",
    "runnable": true
   }
  ]
 }
}
"""#


    static func decoded(_ json: String) -> DebriefData? { DebriefDoc.decode(Data(json.utf8)) }
}
