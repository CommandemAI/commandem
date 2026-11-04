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

    static func decoded(_ json: String) -> DebriefData? { DebriefDoc.decode(Data(json.utf8)) }
}
