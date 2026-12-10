import Foundation

// Canonical wire-string vocabulary -- the Swift mirror of the Go core's
// enum-like strings (agent phase, attention bucket, check status, monitor
// status). These values are compared as literals across the build/install
// boundary (the menubar and ~/go/bin/commandem ship separately), so a
// mismatch silently mis-buckets a project or hides an Approve button.
//
// contract/vocab.json at the repo root is the single source of truth. A
// Go test asserts the Go consts match it; WireVocabTests asserts these
// enums' raw values match it. Using these enums instead of raw string
// literals at comparison sites makes a typo a compile error (an enum case)
// rather than a silently-dead branch -- which is exactly the bug this
// replaced (a `"awaiting_approval"` underscore vs the wire `"awaiting-approval"`).

enum AgentPhase: String, CaseIterable {
    case queued
    case planning
    case planned
    case awaitingApproval = "awaiting-approval"
    case awaitingContextReview = "awaiting_context_review"
    case executing
    case waitingQuota = "waiting_quota"
    case executed
    case dismissed
    case running
    case done
    case failed
    case killed

    /// Phases that need the user to act now (review a plan / approve).
    static let needsApproval: Set<AgentPhase> = [.planned, .awaitingApproval]

    /// A quota relay is parked with three explicit choices; it must never be
    /// rendered as a generic plan approval or as active provider work.
    static let needsContextReview: Set<AgentPhase> = [.awaitingContextReview]

    /// Terminal phases: the run is over (review the diff / nothing more
    /// happens automatically).
    static let terminal: Set<AgentPhase> = [.done, .failed, .killed]

    /// In-flight phases: a worker is actively running this run.
    static let inFlight: Set<AgentPhase> = [.planning, .executing, .waitingQuota, .running]

    /// True when a raw phase string (from the wire) is in `set`. Unknown
    /// or nil phases match nothing.
    static func matches(_ raw: String?, _ set: Set<AgentPhase>) -> Bool {
        guard let raw, let p = AgentPhase(rawValue: raw) else { return false }
        return set.contains(p)
    }
}

enum SourceAvailabilitySource: String, CaseIterable, Decodable, Sendable {
    case polaris

    /// Presentation is independent of the stable source identifier on the wire.
    var displayName: String {
        switch self {
        case .polaris: return "Project status"
        }
    }
}

enum SourceAvailabilityState: String, CaseIterable, Decodable, Sendable {
    case incomplete
}

enum SourceAvailabilityReason: String, CaseIterable, Decodable, Sendable {
    case fanoutDeadline = "fanout_deadline"
    case fanoutCancelled = "fanout_cancelled"

    var caption: String {
        switch self {
        case .fanoutDeadline: return "deadline"
        case .fanoutCancelled: return "cancelled"
        }
    }
}

enum AttentionBucket: String, CaseIterable {
    case attention
    case active
    case quiet
}

/// How a bucket is named and drawn. The wire value ("attention") never changes; these words do.
/// Mirrors contract/vocab.json `bucket_labels` and Go's rules.BucketLabels; WireVocabTests asserts both.
struct BucketLabel: Equatable {
    /// Chip text where space is tight.
    let short: String
    /// Text where there is room (Bridge tile, Home card).
    let long: String
    /// SF Symbol name.
    let icon: String

    static let attention = BucketLabel(short: "Needs you", long: "Needs you", icon: "exclamationmark.bubble.fill")
    static let active = BucketLabel(short: "Active", long: "Active", icon: "waveform")

    /// nil for the quiet bucket, which has no chip.
    static func of(_ bucket: AttentionBucket) -> BucketLabel? {
        switch bucket {
        case .attention: return .attention
        case .active: return .active
        case .quiet: return nil
        }
    }
}

enum CheckStatus: String, CaseIterable {
    case pass
    case fail
    case skip
}

/// `directive_drift` health states (contract/vocab.json `directive_drift_states`).
enum DirectiveDriftState: String, CaseIterable {
    case current
    case stale
    case deferred
    case missing
}

enum MonitorStatus: String, CaseIterable {
    case up
    case down
    case unknown
}

// Audit H7: these three sets crossed the boundary hand-mirrored, with no
// lockstep guard -- PolicySettingsPane's floor catalog carries a literal
// "Keep in sync when the floor changes" comment, and the chat-mode list
// already drifted once ("auto" missing on the prefs side). They now assert
// against contract/vocab.json like every other wire vocabulary.
enum ChatModeVocab: String, CaseIterable {
    case plan, `default`, acceptEdits, dontAsk, auto, bypassPermissions
}

// Display labels mirror chat_mode_display_labels. Stored mode and tier values use their own vocabularies.
enum ChatModeDisplayLabel: String, CaseIterable {
    case guardedAuto = "Custom auto (guarded)"
    case fullAuto = "Custom auto"
    case geminiYOLO = "YOLO"
    case claudeAuto = "Auto (Claude decides)"
    case antigravityFullAutoPreview = "Custom auto (Preview)"
}

// Mirrors chat_restart in contract/vocab.json: the proxy event that asks the app to restart a chat with
// a brief, and the automatic reason that brief's first turn carries.
enum ChatRestartVocab {
    static let event = "restart_requested"
    static let automaticReason = "restart_brief"
}

// Mirrors lane_continue_line in contract/vocab.json: the words of the interrupted-chat banner's
// Continue action. The Lookout's idle-lane nudge (Go, internal/contract) sends the same line.
enum LaneContinueVocab {
    static let line = "Continue your previous response -- it may have been cut off."
}

// Observed lane states persisted by the desktop and read by internal/chatlanes.
// Nil metadata remains unknown; unknown is not a writer-observed state.
// Both languages pin this triplet against contract/vocab.json.
// Closed phases emitted by the privacy gate. Presentation has a separate
// unknown sentinel so a newer phase cannot trigger legacy automatic sends.
enum ChatPrivacyPhaseVocab: String, CaseIterable {
    case startup, turn, steer, continuation
}

enum ChatLaneStateVocab: String, CaseIterable {
    case busy
    case idle
    case awaitingApproval = "awaiting-approval"
}

/// `usage --fleet` row limit_state. The thresholds live in Go.
enum UsageLimitStateVocab: String, CaseIterable {
    case ok, near, at, unknown
}

/// `usage --fleet --cached` cache_state, per row and for the report.
enum UsageCacheStateVocab: String, CaseIterable {
    case fresh, stale, empty
}

/// Passive account/lane JOIN coverage (`lanes_at_limit_coverage`). Cache age
/// is a separate domain. Missing/newer raw values map to nil, never available.
enum UsageLaneCoverageVocab: String, CaseIterable {
    case available, missing, invalid, partial, stale
}

enum AutonomyTierVocab: String, CaseIterable {
    case standard, guarded
    case guardedWeb = "guarded-web"
    case full
}

enum FloorModeVocab: String, CaseIterable {
    case hard, disclosed
}

enum PolicyTierVocab: String, CaseIterable {
    case deny, ask, allow
    case unsafeAllow = "unsafe_allow"
}

// Mission m-b78d462e task 2: mirrors internal/agents.ContinuityReason's wire
// values. CommandemChat.detectContinuityHint emits the raw strings directly
// (it predates this enum being needed there and is exercised by
// ContinuityHintTests), so this enum's job today is the same lockstep
// contract role as the others above -- asserted against
// contract/vocab.json's continuity_reasons by WireVocabTests, so a rename on
// either side of the Go/Swift boundary fails a test.
enum ContinuityReasonVocab: String, CaseIterable {
    case none, fork
    case agentSwitch = "agent_switch"
    case modeFlip = "mode_flip"
    case modelSwitch = "model_switch"
    case profileSwitch = "profile_switch"
    case compaction
}

/// Mirrors internal/agents persona enforcement grades (personadelivery.go),
/// carried on the chat hello as `persona_enforcement`. Asserted against
/// contract/vocab.json's persona_enforcement by WireVocabTests.
enum PersonaEnforcementVocab: String, CaseIterable {
    case enforced, partial, instructed, unsupported
}

// Mirrors internal/agents.FailureKind (toolfailure.go): the closed
// classification of a failed tool_result, carried on ChatEvent as
// failure_kind. Asserted against contract/vocab.json's tool_failure_kinds
// by WireVocabTests. `exit`, `notFound`, and `usage` are the kinds the
// window renders NEUTRALLY (an ordinary non-zero exit, a missing PATH
// binary / Read target, or a harness/tool-precondition rejection the agent
// self-corrects -- the sleep-chain guard, an unread-before-Edit file, an
// oversized Read, a stale replace string); every other case stays the
// alarm-red treatment -- see CommandemChat.ChatMessage.isNeutralToolFailure.
enum ToolFailureKindVocab: String, CaseIterable {
    case exit
    case blocked
    case denied
    case sandbox
    case timeout
    case notFound = "not_found"
    case usage
    case error
}

// Mirrors internal/rules' SuggestAction kind constants: the closed
// vocabulary carried on a StatusProject/StreamProject's additive
// `action.kind` field (docs/design-api-contract.md's "Structured
// suggestion actions" addendum, the fix for the 2026-10-14 Android P0
// finding that a phone rendered `suggest`'s raw CLI command verbatim).
// Asserted against contract/vocab.json's suggestion_action_kinds by
// WireVocabTests. `none` means nothing is dispatchable for this
// suggestion (a client should render no button); `ack`/`snooze`/`kill`
// are the standing per-card affordances every attention row already
// offers, included in the closed set even though SuggestAction itself
// never RETURNS them as its primary recommendation.
enum SuggestionActionKindVocab: String, CaseIterable {
    case none
    case open
    case nudge
    case approve
    case monitor
    case vulns
    case links
    case check
    case log
    case review
    case workbenchLand = "workbench_land"
    case custom
    case ack
    case snooze
    case kill
}

// Mirrors cmd/commandem/inbox.go's AllInboxKinds(): the CLOSED set of
// `commandem inbox --json` item `kind` values (contract/vocab.json's
// inbox_kinds, asserted in lockstep by cmd/commandem/contract_test.go's
// TestInboxKindsMatchContract). This is a SMALL, fully-declared vocabulary
// the Go inbox verb enumerates completely -- unlike stream_events (an
// open-ended, additive event list Swift intentionally handles only a
// curated subset of), so it mirrors the other closed vocabularies above
// (ToolFailureKindVocab, SuggestionActionKindVocab, ...) with EQUALITY, not
// a subset check. Deliberately separate from NotifKind
// (NotificationCenterView.swift): NotifKind is the richer RENDERING enum
// that also covers kinds from non-inbox sources (update/fleet/attention/
// message/system/directive_sync come from the stream/model, never from
// `commandem inbox`), so NotifKind.allCases is neither a subset nor equal
// to this list. This enum exists purely as the wire-contract mirror.
enum InboxKindVocab: String, CaseIterable {
    case approval
    case plan
    case blocked
    case reminder
    case review
    case conflict
    case run
    case killed
    case ownerStep = "owner_step"
}

/// Mirrors contract/vocab.json needs_you_categories (Go: rules.CategoryYourSteps):
/// the Needs you groups the shell lays out on their own. Asserted by WireVocabTests.
enum NeedsYouCategoryVocab: String, CaseIterable {
    case yourSteps = "your_steps"
}

/// Mirrors contract/vocab.json owner_step_labels: the words for the owner-step
/// list and the Admiral entry on every client. Asserted by WireVocabTests.
enum OwnerStepLabelVocab {
    static let all: [String: String] = ["your_steps": "Your steps", "admiral": "Admiral"]
}

/// Mirrors contract/vocab.json owner_step_kinds (Go: rules.StepKindDecision,
/// rules.StepKindTask). A decision closes on the owner's answer in chat; a task
/// stays open until Done. Asserted by WireVocabTests.
enum OwnerStepKindVocab: String, CaseIterable {
    case decision
    case task
}

// Agent Builder (Mission m-ad137ec2, docs/design-agent-builder.md section
// 1.2's "Contract resilience"): the commandem.agent v1 enum-like strings.
// Already shipped Go-side (internal/agentdef/agentdef.go's Engines() /
// PermissionModes() / PropertyKinds() / ArtifactKinds() / CompileTargets() /
// MappingClasses(), asserted against contract/vocab.json by
// internal/agentdef's TestAgentDefinitionVocabMatchesContract); these six
// mirror them Swift-side for the Agent Builder sheet (AgentBuilderModel.swift),
// asserted against the SAME fixture by WireVocabTests so a rename on either
// side of the build boundary fails a test, exactly like every other wire
// vocabulary above.

/// Mirrors agentdef.Engine: the engines a definition can route to and
/// compile for.
enum AgentDefEngineVocab: String, CaseIterable {
    case claude, codex, gemini, antigravity, local
}

/// Mirrors agentdef.PermissionMode.
enum AgentDefPermissionModeVocab: String, CaseIterable {
    case plan, ask, edit
}

/// Mirrors agentdef.PropertyKind (the Console tags-as-properties: outcome
/// gate, stage-only schedule, artifact path).
enum AgentDefPropertyKindVocab: String, CaseIterable {
    case outcome, schedule, artifact
}

/// Mirrors agentdef.ArtifactKind.
enum AgentDefArtifactKindVocab: String, CaseIterable {
    case markdown, json, csv, png
}

/// Mirrors agentdef.CompileTarget: the five local engine targets plus the
/// `managed-agents` hosted wire target (`--export --to managed-agents`).
enum AgentDefCompileTargetVocab: String, CaseIterable {
    case claude, codex, gemini, antigravity, local
    case managedAgents = "managed-agents"
}

/// Mirrors `agents --validate --json`'s `outcome_check` (cmd/commandem's
/// outcomeCheck* consts): `not_set_up` is the NON-fatal "declared but the
/// gate file does not exist yet" state the sheet must not paint as invalid.
enum AgentDefOutcomeCheckVocab: String, CaseIterable {
    case none, ready, invalid
    case notSetUp = "not_set_up"
}

/// Mirrors agentdef.PersonaRole (`persona.role`, the declared team role).
enum AgentDefPersonaRoleVocab: String, CaseIterable {
    case orchestrator, developer, debugger, reviewer, planner, tester, researcher
}

/// Mirrors agentdef.MappingClass: the import/export fidelity classes section
/// 1.3's field-by-field map uses (exact/mapped/lossy-export/lossy-import/
/// cmd-only/passthrough).
enum AgentDefMappingClassVocab: String, CaseIterable {
    case exact, mapped
    case lossyExport = "lossy-export"
    case lossyImport = "lossy-import"
    case commandemOnly = "cmd-only"
    case passthrough
}

// Swarms workspace (Mission m-7aaf3a41, S1 shipped these Go-side; S13 is
// the first Swift consumer). Each mirrors an `internal/swarm` closed
// vocabulary, asserted against contract/vocab.json's swarm_* keys by
// WireVocabTests -- the same lockstep contract as every other enum above.

/// Mirrors swarm.Status: the swarm LIFECYCLE (derived, never trusted from
/// the persisted cache -- see swarm.Derive's doc comment).
enum SwarmStatusVocab: String, CaseIterable {
    case launching, running, stopping, finished, stopped, abandoned

    /// Statuses `swarm.Status.Terminal()` reports true for: no further
    /// worker can change the swarm's state.
    static let terminal: Set<SwarmStatusVocab> = [.finished, .stopped, .abandoned]
}

/// Mirrors swarm.Verdict: the swarm OUTCOME, a separate axis from Status
/// (a stopped swarm can still be a partial success).
enum SwarmVerdictVocab: String, CaseIterable {
    case pass, partial, fail, incomplete
}

/// Mirrors swarm.WorkerState: one roster entry's launch state.
enum SwarmWorkerStateVocab: String, CaseIterable {
    case pending, launched, removed
}

/// Mirrors swarm.Origin: the surface the owner launched the swarm from.
enum SwarmOriginVocab: String, CaseIterable {
    case conduct, orchestrate, broadcast, recipe, template
}

/// Mirrors swarm.EventKind: the closed set of recorded control-plane events.
enum SwarmEventKindVocab: String, CaseIterable {
    case created
    case workerLaunched = "worker_launched"
    case workerFinished = "worker_finished"
    case workerAdded = "worker_added"
    case workerRemoved = "worker_removed"
    case steered
    case workerKilled = "worker_killed"
    case stopRequested = "stop_requested"
    case capsChanged = "caps_changed"
    case synthesized
    case mergeLanded = "merge_landed"
    case mergeConflict = "merge_conflict"
    case mergeAssist = "merge_assist"
}

// Mission trust glyph (Mission m-fed79cd3, Slice 4): mirrors
// internal/missionstep's three closed vocabularies -- Steps()/Trusts()/
// Sources() -- asserted against contract/vocab.json's mission_steps/
// mission_trust/mission_verify_sources by WireVocabTests, the same
// lockstep contract as every other wire vocabulary above. See
// docs/design-mission-phase-trust.md: `step` is scheduling-independent
// progress (shape->build->verify->land->done), `trust` is the quiet,
// progressive-disclosure glyph vocabulary (TrustGlyph, AppTheme.swift),
// `source` names what established a Verify-level trust so the hover card
// never collapses "verified by project tests" into "verified by outcome
// gate".

/// Mirrors missionstep.Steps(). How far a Mission's REAL work has
/// gotten, independent of registry.Mission.Status's scheduling intent.
enum MissionStepVocab: String, CaseIterable {
    case shape, build, verify, land, done
}

/// Mirrors missionstep.Trusts(). `legacy` is a 2026-10-21 design
/// amendment (docs/design-mission-phase-trust.md "Coordinator
/// real-output review amendments"): a done Mission whose own recorded
/// activity predates this project's earliest Mission-trailer commit (or
/// that carries no comments at all) reads as `legacy`, not `unverified`
/// -- it is unfair to call a pre-convention completion "declared done
/// with no evidence" when the evidence convention itself did not exist
/// yet. `unverified` stays reserved for the genuinely recent mismatch.
enum MissionTrustVocab: String, CaseIterable {
    case verified
    case unverified
    case integrityWarning = "integrity_warning"
    case failed
    case ungated
    case unknown
    case legacy
}

/// Readiness reported by the Go Gate contract.
enum GateReadinessVocab: String, CaseIterable {
    case missing, draft
    case needsReview = "needs_review"
    case preflighted, stale, failed
}

/// Mirrors missiongrade.AllTrustStates() (contract/vocab.json
/// `mission_trust_states`): the named evidence state behind the card's
/// coarse `mission_trust` word. Go decides it (missiongrade.Trust, the one
/// rule, 2026-11-13); the app only picks a glyph for it and shows Go's own
/// `trust_label` and `known_by` text. Never derive a state here.
/// `verified` means the check failed on the unchanged base and passed on the
/// work; an approved check is the same state plus `check_approved`.
/// `unknown` doubles as the decode fallback for a missing or future value.
enum MissionTrustStateVocab: String, CaseIterable {
    case verified
    case checkPassedUnproven = "check_passed_unproven"
    case tampered
    case couldNotRun = "could_not_run"
    case recordUntrusted = "record_untrusted"
    case noCheck = "no_check"
    case notDiscriminating = "not_discriminating"
    case needsPerson = "needs_person"
    case failed
    case claimed
    case declaredDone = "declared_done"
    case legacy
    case unknown

    /// The state for a wire string. A missing, empty or unrecognised value
    /// (an older CLI, or a state added after this build) reads `unknown`.
    static func from(_ raw: String?) -> MissionTrustStateVocab {
        raw.flatMap(MissionTrustStateVocab.init(rawValue:)) ?? .unknown
    }
}

/// Mirrors internal/squadron `Statuses` (contract/vocab.json
/// `squadron_member_statuses`). Go reports and derives the status; the app only
/// lays it out. A future value reads `running` (the least alarming real state),
/// and Go's own `why` text still explains it.
enum SquadronMemberStatusVocab: String, CaseIterable {
    case running
    case waitingBuildSlot = "waiting_build_slot"
    case waitingOwner = "waiting_owner"
    case blocked
    case done
    case stopped

    static func from(_ raw: String?) -> SquadronMemberStatusVocab {
        raw.flatMap(SquadronMemberStatusVocab.init(rawValue:)) ?? .running
    }
}

/// Mirrors internal/squadron member duty (contract/vocab.json
/// `squadron_member_duties`): a standing squadron member is on duty, on
/// standby, or parked. Duty is separate from status (a standby member keeps
/// its last status). Empty or missing reads `active`, as Go reads it; a value
/// added after this build also reads `active` rather than hiding the member.
enum SquadronMemberDutyVocab: String, CaseIterable {
    case active, standby, parked

    static func from(_ raw: String?) -> SquadronMemberDutyVocab {
        raw.flatMap(SquadronMemberDutyVocab.init(rawValue:)) ?? .active
    }
}

/// Mirrors internal/squadron `Stalenesses` (`squadron_staleness`). Computed in
/// Go on read; never derive it in a view.
enum SquadronStalenessVocab: String, CaseIterable {
    case fresh, quiet, stale, dead
}

/// Mirrors internal/squadron `MessageKinds` (`squadron_message_kinds`). An unknown
/// kind (added after this build) is rendered as plain text by the caller.
enum SquadronMessageKindVocab: String, CaseIterable {
    case brief, text
    case noteIn = "note_in"
    case noteOut = "note_out"
    case toolCall = "tool_call"
    case toolResult = "tool_result"
    case beat, commit, landing
}

/// Mirrors internal/squadron `EventKinds` (`squadron_events`).
enum SquadronEventVocab: String, CaseIterable {
    case created, joined
    case taskChanged = "task_changed"
    case statusChanged = "status_changed"
    case stale
    case claimOverlap = "claim_overlap"
    case stopped
    case leftDone = "left_done"
    case leftStopped = "left_stopped"
    case closed
    case queueClaim = "queue_claim"
    case queueCompletion = "queue_completion"
    case queueBlocked = "queue_blocked"
    case queuePause = "queue_pause"
    case queueFinish = "queue_finish"
    case originChatMove = "origin_chat_move"
}

/// Mirrors internal/squadron task states (`squadron_task_states`).
enum SquadronTaskStateVocab: String, CaseIterable {
    case pending, claimed, done, failed
}

/// Mirrors internal/teambrief closed vocabularies (`team_brief_*` keys in
/// contract/vocab.json). Display and decode only: the brief is authored and
/// rendered in Go.
enum TeamBriefAuthorKindVocab: String, CaseIterable {
    case admiral, owner, agent
    case squadLeader = "squad_leader"
    case squadronLaunch = "squadron_launch"
}

enum TeamBriefRefKindVocab: String, CaseIterable {
    case file, mission, commit, receipt, url, handoff
}

enum TeamBriefRelationVocab: String, CaseIterable {
    case lead, report, peer, reviewer, feeds
    case reviewedBy = "reviewed_by"
    case fedBy = "fed_by"
}

enum TeamBriefGateClassVocab: String, CaseIterable {
    case deliverable, invariant
}

enum TeamBriefGateBaseFailVocab: String, CaseIterable {
    case seen, claimed, unknown
    case notApplicable = "not_applicable"
}

enum TeamBriefGateSourceVocab: String, CaseIterable {
    case workerVerify = "worker_verify"
    case capsVerify = "caps_verify"
    case missionCheck = "mission_check"
    case gateContract = "gate_contract"
}

enum TeamBriefChannelVocab: String, CaseIterable {
    case squadronBeat = "squadron_beat"
    case announce
    case swarmReport = "swarm_report"
}

enum TeamBriefWhenVocab: String, CaseIterable {
    case onStart = "on_start"
    case onBlocked = "on_blocked"
    case onDone = "on_done"
    case onRegression = "on_regression"
}

enum TeamBriefReportStatusVocab: String, CaseIterable {
    case done, blocked, partial
}

enum TeamBriefProvenanceVocab: String, CaseIterable {
    case computed, authored, imported
}

enum TeamBriefTierVocab: String, CaseIterable {
    case `super`, worker, research, trivial
}

/// Mirrors contract/vocab.json `week_review_statuses` (cmd/commandem/week.go).
/// Frozen wire values. `linkedRun` is spelled "verified" on the wire and
/// only means a done commitment has a linked run. It is NOT a grade: what
/// checked that run is on the receipt's trust fields, and the app shows
/// those. Never render this case as the word verified.
enum WeekReviewStatusVocab: String, CaseIterable {
    case linkedRun = "verified"
    case noReceipt = "unverified"
    case unfinished
    case missing
    case notChecked = "not_checked"
}

/// Mirrors missionstep.Sources(): what established a Verify-level Trust
/// (owner decision 2, docs/design-mission-phase-trust.md -- a passing
/// project test and a passed outcome gate both render the same filled
/// `verified` glyph, but the hover card/context menu always name which).
enum MissionVerifySourceVocab: String, CaseIterable {
    case gate
    case projectTests = "project_tests"
    case none
}

/// Mirrors contract/vocab.json `launch_enforced_by` (internal/launch).
enum LaunchEnforcedByVocab: String, CaseIterable {
    case kernelSandbox = "kernel_sandbox"
    case agentSandbox = "agent_sandbox"
    case denyList = "deny_list"
    case runCap = "run_cap"
    case none
    case unknown
}

/// Mirrors `launch_done_states`.
enum LaunchDoneStateVocab: String, CaseIterable {
    case gate
    case noGate = "no_gate"
}

/// Mirrors `launch_history_states`.
enum LaunchHistoryStateVocab: String, CaseIterable {
    case known, none, unknown
}

// Reported failure causes; unknown future values retain the ordinary Debrief route.
enum RunFailureKindVocab: String, CaseIterable {
    case runFailed = "run-failed"
    case manifestSyntax = "manifest-syntax"
    case quota
    case agentMissing = "agent-missing"
    case checkFailed = "check-failed"
}

// Mirrors internal/agents approvaljournal.go: why an approval decision went the
// way it did, and how it was settled, as written to policy_audit.jsonl rows
// (`cause`, `causes`, `resolution`). Asserted against contract/vocab.json's
// approval_causes and approval_resolutions by WireVocabTests.
enum ApprovalCauseVocab: String, CaseIterable {
    case denyRule = "deny_rule"
    case askRule = "ask_rule"
    case allowRule = "allow_rule"
    case hardFloor = "hard_floor"
    case policyUnavailable = "policy_unavailable"
    case savedGrant = "saved_grant"
    case sessionGrant = "session_grant"
    case modeFull = "mode_full"
    case modeAcceptEdits = "mode_accept_edits"
    case modeDefault = "mode_default"
    case modePlan = "mode_plan"
    case unclassifiableShell = "unclassifiable_shell"
    case gateControl = "gate_control"
    case unscopedTarget = "unscoped_target"
    case unknownTool = "unknown_tool"
    case readOnlyTool = "read_only_tool"
    case malformedRequest = "malformed_request"
    case workspaceMismatch = "workspace_mismatch"
    case ownerGone = "owner_gone"
    case unknown
    // Package FA-2: named by the Go journal so every writer is in the vocabulary.
    case outwardTool = "outward_tool"
    case floorLift = "floor_lift"
    case approveAll = "approve_all"
    case crossWorktree = "cross_worktree"
    case writeWindow = "write_window"
    case policyReset = "policy_reset"
    case approvalList = "approval_list"
    // Package YO-1: the YOLO toggle and the publishing opt-in.
    case yolo
    case yoloPublishing = "yolo_publishing"
    case publishing
    // A shipped protected entry carded (Ask mode or ~/.ssh), not an owner rule.
    case builtinCheck = "builtin_check"
}

/// The YOLO toggle's closed vocabularies (package YO-1), mirrored from
/// contract/vocab.json. YOLO is not a chat mode: `ChatModeVocab` is untouched.
enum YOLOScopeVocab: String, CaseIterable { case tab, fleet }

enum YOLOExpiryVocab: String, CaseIterable {
    case oneHour = "1h"
    case fourHours = "4h"
    case untilILeave = "until_i_leave"
    case none
}

enum YOLOEndReasonVocab: String, CaseIterable {
    case expired
    case ownerOff = "owner_off"
    case ownerLeft = "owner_left"
    case screenLocked = "screen_locked"
    case appRestarted = "app_restarted"
    case chatEnded = "chat_ended"
    case policyUnreadable = "policy_unreadable"
    case reset
}

enum PublishingClassVocab: String, CaseIterable {
    case packagePublish = "package_publish"
    case repoVisibility = "repo_visibility"
    case publicDeploy = "public_deploy"
}

/// Named default-floor entries and the approval list (package FA-2), mirrored
/// from contract/vocab.json `default_floor_rules`, `approval_list` and
/// `approval_list_labels`. Card text comes from the vocab, never a literal.
enum DefaultFloorRuleVocab: String, CaseIterable {
    case criticalRM = "critical-rm"
    case protectedPaths = "protected-paths"
    case publishing
}

enum ApprovalListVocab: String, CaseIterable {
    case wipe = "approval:wipe"
    case policyFiles = "approval:policy-files"
    case gateConfig = "approval:gate-config"
}

enum ApprovalResolutionVocab: String, CaseIterable {
    case auto
    case ownerDecision = "owner_decision"
    case timeout
    case chatEnded = "chat_ended"
    case ownerGone = "owner_gone"
    case cancelled
    case providerSettled = "provider_settled"
}


/// `error_class` on a chat `error` event: what kind of failure the Go proxy
/// classified. Mirrors contract/vocab.json `chat_error_classes`; the dock uses
/// it to pick a class and action, and falls back to message matching when the
/// field is absent (an older proxy).
enum ChatErrorClassVocab: String, CaseIterable {
    case limit
    case connection
    case signIn = "sign_in"
    case turnFailed = "turn_failed"
    case blockedSend = "blocked_send"
    case unknown
}

/// Lane-name format mirror of contract/vocab.json `lane_names`. Go mints the
/// name (`announce name ensure`) from the registered workbench project; the
/// app only shows what Go bound, so this mirror exists to pin the shared
/// format. A lane in a workbench is `@<project>-wb-<slot>`; a main-checkout
/// lane keeps `@<project>-<agent>`. Retired names stay as aliases in Go.
enum LaneNameVocab {
    static let workbenchInfix = "wb"
    static let workbenchFormat = "@{project}-wb-{slot}"
    static let mainCheckoutFormat = "@{project}-{agent}"

    /// Lowercase [a-z0-9-] slug, matching Go's announce.nameSlug.
    static func slug(_ raw: String) -> String {
        var out = ""
        for scalar in raw.lowercased().unicodeScalars {
            if (scalar.value >= 97 && scalar.value <= 122) || (scalar.value >= 48 && scalar.value <= 57) {
                out.unicodeScalars.append(scalar)
            } else if !out.isEmpty, !out.hasSuffix("-") {
                out += "-"
            }
        }
        while out.hasSuffix("-") { out.removeLast() }
        return out.isEmpty ? "project" : out
    }

    /// The handle (without "@") for a lane. A workbench slot, when the lane is
    /// registered as one, wins over the agent word.
    static func handle(project: String, agent: String, workbenchSlot: String?) -> String {
        if let slot = workbenchSlot, !slot.isEmpty {
            return "\(slug(project))-\(workbenchInfix)-\(slug(slot))"
        }
        return "\(slug(project))-\(slug(agent))"
    }
}

/// Fleet responsibilities, independent of an agent definition's persona role.
enum OperationalLaneRole: String, CaseIterable, Codable {
    case admiral
    case coordinator
    case side
    case planner
    case squadronLead = "squadron_lead"
    case worker
    case testLane = "test_lane"
}
