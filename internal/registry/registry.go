// Package registry loads commandem's project list from TOML files in the
// commandem config directory ($HOME/Library/Application Support/commandem/
// projects/). This is the sole project registry; the beacon source
// adapter was retired (2026-05). `commandem migrate` imports beacon's
// existing projects/ dir via a one-time file copy.
package registry

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/log"
	privacydata "github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/support"
)

// AttentionConfig holds user-configurable attention rules from the
// [attention] table in commandem.toml. All fields are optional; zero
// values mean "disabled" (the rule does not fire). These rules add to
// (never replace) the built-in attention policy in internal/rules.
type AttentionConfig struct {
	StaleBranchDays     int    `toml:"stale_branch_days"`
	MaxUncommittedFiles int    `toml:"max_uncommitted_files"`
	RequireRecentCommit string `toml:"require_recent_commit"` // Go duration
	// ExcludeTags OVERRIDES the fleet-wide attention_exclude_tags preference
	// for THIS project, entirely -- not a merge, the same "project wins
	// outright" layering `forge` uses (see ForgeOrDefault / AttentionExclude-
	// TagsFor below). nil (the field absent from this project's [attention]
	// table, the common case) inherits the resolved global list; an explicit
	// list, even an empty one, replaces it outright for this project.
	ExcludeTags []string `toml:"exclude_tags"`
}

// HooksConfig is the per-project `[hooks]` table: standing on/off posture for
// the enforcement hooks commandem distributes (health --apply installs them).
// Each field is a *bool so ABSENT (nil) means "inherit the global default,
// else the built-in enabled default" -- a manifest that never mentions [hooks]
// behaves exactly as before. A present false is a deliberate, DISCLOSED opt-out
// (see the forge/hook-prefs scope note): the health check reports
// `skipped (disabled by pref)` and --apply never installs it. Manifest overrides
// the global settings.toml posture (support.Preferences.Hooks).
type HooksConfig struct {
	RoadmapPushBinding *bool `toml:"roadmap_push_binding" json:"roadmap_push_binding,omitempty"`
	MemoryCaptureHook  *bool `toml:"memory_capture_hook" json:"memory_capture_hook,omitempty"`
	TicketStampHook    *bool `toml:"ticket_stamp_hook" json:"ticket_stamp_hook,omitempty"`
}

// MemoryConfig is the per-project `[memory]` table: whether THIS project's
// own cross-project-memory lessons are eligible to be recalled by OTHER
// projects (D10, 2026-10-15 -- "make fleet-wide recall a preference" owner
// decision). Share is a *bool so ABSENT (nil) means "inherit the derived
// default" rather than a hardcoded true/false -- see MemorySharedOrDefault.
// This is a VISIBILITY opt-out, orthogonal to recall SCOPE (support.
// Preferences.RecallScope / `recall --scope`): a project can opt out of
// being recalled by others regardless of what scope the caller requests, and
// a project always sees its OWN lessons when it recalls, even with
// share = false (opting out hides you from others, never from yourself).
type MemoryConfig struct {
	Share *bool `toml:"share" json:"share,omitempty"`
}

// MemorySharedOrDefault resolves whether a project's own lessons may be
// recalled by OTHER projects (fleet / project+general scope recall
// originating elsewhere). An explicit [memory] share always wins; an absent
// share defaults to false for a privacy-SENSITIVE classification
// (confidential or restricted -- internal/privacy.ProjectPolicy.
// EffectiveClassification) and true otherwise, so a project marked
// privacy-sensitive via `commandem privacy` opts out of fleet-wide recall
// without the owner having to find a second knob (the owner's explicit
// instruction: "a project marked privacy-sensitive ... defaults to
// share=false").
func MemorySharedOrDefault(cfg ProjectConfig) bool {
	if cfg.Memory.Share != nil {
		return *cfg.Memory.Share
	}
	switch cfg.Privacy.EffectiveClassification() {
	case privacydata.ClassificationConfidential, privacydata.ClassificationRestricted:
		return false
	default:
		return true
	}
}

// Forge identifies the code-forge a project couples to for tickets/issues and
// the enforcement hooks that emit them. "github" (the default when absent) keeps
// every forge-coupled surface active; "none" turns them into a QUIET, DISCLOSED
// skip (the health checks report `skipped (no forge)`; the project's
// identifier/deep-links keep working forge-free). Modeled as an extensible
// string, not a bool, so a future "gitlab" slots in without a schema change.
const (
	ForgeGitHub = "github"
	ForgeNone   = "none"
)

// ForgeOrDefault normalizes a raw forge value: empty means the built-in default
// (github). Case-insensitive so "GitHub"/"None" both resolve. An unknown value
// (a future "gitlab") reads through verbatim (lowercased) rather than being
// coerced, since forge is deliberately an extensible string.
func ForgeOrDefault(raw string) string {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return ForgeGitHub
	}
	return v
}

// AttentionExcludeTagsFor resolves the EFFECTIVE attention-exclude tag list
// for ONE project: its own `[attention] exclude_tags` (cfg.Attention.
// ExcludeTags), when present, overrides globalExclude entirely for this
// project -- not a merge -- because an owner writing `exclude_tags = []` on
// one project means "I want to see THIS project's attention even though the
// fleet hides research-fixture projects by default," not "add nothing to
// the fleet-wide list." Absent per-project config (nil) inherits
// globalExclude, which the caller resolves once via support.
// AttentionExcludeTagsOrDefault before calling this per project.
func AttentionExcludeTagsFor(cfg ProjectConfig, globalExclude []string) []string {
	if cfg.Attention.ExcludeTags != nil {
		return cfg.Attention.ExcludeTags
	}
	return globalExclude
}

// ResolveAttentionExcluded reports whether any of a project's tags matches
// its effective exclude list (AttentionExcludeTagsFor), returning the first
// matching tag (stable, by the effective list's order) so the caller can
// stamp a self-describing reason (project.Project.AttentionExcludedTag)
// rather than a project just silently never alarming.
func ResolveAttentionExcluded(cfg ProjectConfig, tags, globalExclude []string) (excluded bool, matchedTag string) {
	for _, ex := range AttentionExcludeTagsFor(cfg, globalExclude) {
		for _, t := range tags {
			if t == ex {
				return true, ex
			}
		}
	}
	return false, ""
}

// CheckSpec is one synthetic HTTP check from the manifest's `[[check]]`
// array: a GET asserting the status code (expect_status, default any 2xx),
// optionally a response-body substring (expect_body), and optionally that
// the TLS cert is not expiring within ssl_expiry_days. Multiple entries =
// multi-endpoint monitoring. Consumed by the monitor engine.
type CheckSpec struct {
	URL           string `toml:"url"`
	ExpectStatus  int    `toml:"expect_status"`
	ExpectBody    string `toml:"expect_body"`
	SSLExpiryDays int    `toml:"ssl_expiry_days"`
	Name          string `toml:"name"`
}

// Script is one user-declared quick-action command from the manifest's
// `[[script]]` array (additive, read-only surface for `commandem quick` --
// see the Quick Actions design). Name must be unique among a project's own
// declared scripts (Validate does not enforce this across the manifest/
// plugin/check-run-deploy namespaces; `commandem quick` disambiguates at
// read time). Command is an opaque shell command, run with `sh -c` in the
// project's working_dir the same way check_command/run_command are -- no
// extra authority beyond what those commands already have.
type Script struct {
	Name        string `toml:"name"`
	Command     string `toml:"command"`
	Description string `toml:"description"`
}

// Environment is one named deploy target from the manifest's `[[environment]]`
// array (SPEC.md §2.1b, contract v3): a project with more than one deploy
// target (staging + production, say) declares one block per target instead
// of the legacy top-level deploy_command/health_url/[[check]]. Declaring
// BOTH the legacy fields and any [[environment]] block is a validation
// error (see Validate) -- a project migrates fully to [[environment]] or
// stays on the legacy single-environment fields, never both.
//
// A project with NO [[environment]] blocks is unaffected: `commandem deploy`
// synthesizes one implicit "production" Environment from the legacy fields
// (see cmd/commandem/deploy.go's resolveEnvironment), so today's single-
// deploy_command behavior is byte-identical.
type Environment struct {
	// Name is required, unique case-insensitive within the project, and may
	// not contain "->" (reserved for `deploy --promote A->B`).
	Name string `toml:"name"`
	// DeployCommand ships THIS environment. May be empty for an
	// environment that's declared only for monitoring/promotion-source
	// purposes; `deploy --env <name>` then refuses the same way a project
	// with no deploy_command at all does today.
	DeployCommand string `toml:"deploy_command"`
	// RollbackCommand, if set, is what `deploy --env <name> --rollback`
	// runs INSTEAD of re-deploying the previous commit (e.g. `vercel
	// rollback`, `fly releases rollback`). Empty falls back to re-running
	// DeployCommand against the previous successful receipt's commit.
	RollbackCommand string `toml:"rollback_command"`
	// RollbackCopyFiles are project-relative paths (e.g. ".env.production")
	// copied from the primary working_dir into the throwaway rollback
	// worktree before DeployCommand runs there (only used on the
	// re-deploy-previous-commit path, never when RollbackCommand is set).
	// A listed file that doesn't exist refuses the rollback BEFORE the
	// worktree is created.
	RollbackCopyFiles []string `toml:"rollback_copy_files"`
	// PromoteWindow is how long a successful deploy to THIS environment
	// stays eligible to promote FROM (a Go duration like "24h"). Empty
	// inherits the machine-wide promote_window_default preference, else a
	// built-in 24h.
	PromoteWindow string `toml:"promote_window"`
	// HealthURL is this environment's single check endpoint -- the
	// per-environment analog of the legacy top-level health_url.
	HealthURL string `toml:"health_url"`
	// Checks are this environment's synthetic HTTP checks -- the
	// per-environment analog of the legacy top-level [[check]] array.
	Checks []CheckSpec `toml:"check"`
	// URL is the environment's own live URL, shown for context in deploy/
	// promote/rollback confirmations. Independent of HealthURL (which is
	// the MONITORED endpoint, not necessarily the same as the project's
	// front door).
	URL string `toml:"url"`
}

// EnvironmentNames returns the declared environment names in manifest
// order, for error messages ("declared: staging, production").
func EnvironmentNames(c ProjectConfig) []string {
	names := make([]string, len(c.Environments))
	for i, e := range c.Environments {
		names[i] = e.Name
	}
	return names
}

// FindEnvironment resolves name against c's declared [[environment]]
// blocks, case-insensitively. Returns ok=false if c declares no
// environments or none matches.
func FindEnvironment(c ProjectConfig, name string) (Environment, bool) {
	for _, e := range c.Environments {
		if strings.EqualFold(e.Name, name) {
			return e, true
		}
	}
	return Environment{}, false
}

// Mission is one unit of roadmap work in a project's commandem.toml ([[mission]]).
// Missions are an ordered list; status is one of done|now|next|later. They live
// in a managed block at the end of commandem.toml (the brief->CLAUDE.md pattern)
// so editing them never disturbs the rest of the manifest. A mission SUPPORTS a
// campaign (Campaign = the goal's title): campaigns are the backbone the
// missions roll up to; a mission supporting no campaign is flagged unaligned.
type Mission struct {
	// Id is assigned once by the managed-block writer; position is display-only.
	Id     string `toml:"id,omitempty" json:"id"`
	Design string `toml:"design,omitempty" json:"design,omitempty"`

	Title  string `toml:"title" json:"title"`
	Status string `toml:"status" json:"status"`
	Note   string `toml:"note,omitempty" json:"note,omitempty"`
	// Campaign is the title of the campaign/goal this mission serves ("" = not
	// yet aligned to one). The link is by title, not index, so reordering
	// campaigns never re-points a mission.
	Campaign string `toml:"campaign,omitempty" json:"campaign,omitempty"`
	// LegacyCampaign is accepted only while decoding pre-Mission manifests.
	// Writers and JSON output never emit it.
	LegacyCampaign string `toml:"milestone,omitempty" json:"-"`
	// Issue is the GitHub issue number this mission was promoted to (0 = none).
	// The canonical link once a mission is pushed up: GitHub stays the shared
	// tracker, the mission is the local authoring surface (see the roadmap-PM
	// scope note in CLAUDE.md).
	Issue int `toml:"issue,omitempty" json:"issue,omitempty"`
	// SyncHash is the per-mission GitHub-sync stamp next to the canonical Issue
	// link: roadmap.Fingerprint over the mission's SYNCABLE content (title,
	// status, due, task titles+states) at the last successful issue sync. The
	// conflict policy reads it -- THE APP WINS: a local fingerprint differing
	// from this stamp means the mission was edited here since the last sync, so
	// sync PUSHES local state to the issue; GitHub-side checkbox edits apply
	// back only while the fingerprint still matches (untouched since last
	// sync). Empty = never synced (the first sync seeds by pushing). An older
	// binary rewriting the roadmap drops the stamp, which merely re-pushes on
	// the next sync -- benign by construction.
	SyncHash string `toml:"sync_hash,omitempty" json:"sync_hash,omitempty"`
	// SyncedAt is the RFC3339 time of the last successful issue sync
	// (display/debug only; SyncHash is the load-bearing half of the stamp).
	SyncedAt string `toml:"synced_at,omitempty" json:"synced_at,omitempty"`
	// Tasks is the mission's checklist of concrete sub-items ([[mission.task]]).
	Tasks []MissionTask `toml:"task,omitempty" json:"tasks,omitempty"`
	// Due is an optional target date (YYYY-MM-DD) for the mission.
	Due string `toml:"due,omitempty" json:"due,omitempty"`
	// Shared planning fields are canonical project state. Personal Plan layout,
	// filters, and draft scenarios remain in the local mode-0600 Plan store.
	Priority     *int   `toml:"priority,omitempty" json:"priority,omitempty"`
	Estimate     string `toml:"estimate,omitempty" json:"estimate,omitempty"`
	PlannedStart string `toml:"planned_start,omitempty" json:"planned_start,omitempty"`
	PlannedEnd   string `toml:"planned_end,omitempty" json:"planned_end,omitempty"`
	// DependsOn stores forward edges only, always preferring the durable
	// Project@m-xxxxxxxx form. Reverse "blocks" edges are computed in Plan.
	DependsOn []string `toml:"depends_on,omitempty" json:"depends_on,omitempty"`
	// Comments is a per-mission note THREAD ([[mission.comment]]) -- distinct from
	// the single free-text Note. Local, single-user, append-mostly; survives a
	// mission reaching "done" (the point of the owner request: comment on
	// finished work). Additive/omitempty, so an older binary round-trips it.
	Comments []MissionComment `toml:"comment,omitempty" json:"comments,omitempty"`
	// SyncBaseline is the PER-FIELD snapshot of the mission's syncable content
	// (title, status, due, each task's title+effective state) AT THE LAST
	// SUCCESSFUL GitHub sync -- the three-way-merge baseline. SyncHash is one
	// hash over that same slice (and stays, for the write-back concurrency guard
	// + display + a fast touched short-circuit); this records the VALUES, so the
	// sync can tell WHICH SIDE (local, GitHub, both, neither) changed each field
	// since the stamp and merge them field-by-field instead of whole-mission
	// app-wins. Additive + omitempty: a mission synced under the old one-hash
	// scheme has SyncHash != "" and SyncBaseline == nil; roadmap.Reconcile treats
	// a nil baseline as "unknown, do not attribute changes" for one pass and seeds
	// it, mirroring the "an older binary dropping the stamp merely re-pushes --
	// benign by construction" doctrine on SyncHash above.
	SyncBaseline *MissionSyncBaseline `toml:"sync_baseline,omitempty" json:"sync_baseline,omitempty"`
}

// MissionComment is one entry in a mission's comment thread. Text plus an optional
// RFC3339 timestamp; no author (single-user).
type MissionComment struct {
	Text string `toml:"text" json:"text"`
	At   string `toml:"at,omitempty" json:"at,omitempty"`
}

// MissionSyncBaseline is the last-synced snapshot of a mission's syncable
// fields, the baseline arm of the field-level three-way merge. Written only by
// a successful, conflict-free sync (roadmap.Reconcile + cmd/commandem's
// write-back); a nil baseline means "never synced under the field-level scheme"
// and is seeded on the next clean pass. Additive/omitempty so an older binary
// round-trips the mission unchanged.
type MissionSyncBaseline struct {
	Title  string                `toml:"title,omitempty" json:"title,omitempty"`
	Status string                `toml:"status,omitempty" json:"status,omitempty"`
	Due    string                `toml:"due,omitempty" json:"due,omitempty"`
	Tasks  []MissionTaskBaseline `toml:"task,omitempty" json:"tasks,omitempty"`
}

// MissionTaskBaseline is one task's local identity, title and effective state
// at the last sync. Older baselines have no identity and match by occurrence.
type MissionTaskBaseline struct {
	Id    string `toml:"id,omitempty" json:"id,omitempty"` // local identity; never rendered into GitHub bodies
	Title string `toml:"title" json:"title"`
	// State is the effective TaskState() value (pending|done|ask|skip) at the
	// last sync, not the raw Done/State split -- the merge reasons over the
	// single collapsed state.
	State string `toml:"state,omitempty" json:"state,omitempty"`
}

// CampaignComment is one entry in a campaign's comment thread
// ([[campaign.comment]]). Same shape as MissionComment and deliberately a
// distinct type rather than a shared one: the two live under different parent
// tables, and keeping them separate means a future field on one (a GitHub
// comment id, say) does not silently widen the other's TOML contract.
//
// Added 2026-09-07 (owner: "where are comments for campaigns"). Until then a
// campaign's only note field was Why -- a single definition-of-done string,
// not a thread -- so there was nowhere to record how a GOAL evolved, while
// every mission under it could be annotated. The asymmetry was the gap.
type CampaignComment struct {
	Text string `toml:"text" json:"text"`
	At   string `toml:"at,omitempty" json:"at,omitempty"`
}

// Campaign is a top-level GOAL a roadmap is organized around ([[campaign]] in
// the managed block): a named outcome the missions roll up to. Deliberately
// tracker-shaped (title + why/definition-of-done + status + optional target
// date) so it can later map to a GitHub campaign without a schema change --
// single-user roadmap-PM, never a multi-user system of record.
type Campaign struct {
	// Id is assigned once by the managed-block writer. Titles remain editable
	// presentation/link text; local collaboration targets use this identity.
	Id     string `toml:"id,omitempty" json:"id"`
	Design string `toml:"design,omitempty" json:"design,omitempty"`

	Title string `toml:"title" json:"title"`
	// Why states what "done" means for this goal / why it matters.
	Why    string `toml:"why,omitempty" json:"why,omitempty"`
	Status string `toml:"status,omitempty" json:"status,omitempty"` // now|next|later|done
	Due    string `toml:"due,omitempty" json:"due,omitempty"`       // target date (YYYY-MM-DD)
	// Theater names the cross-project group of Campaigns this one belongs to
	// (owner decision 5, 2026-10-15; docs/design-operation-runner.md "Owner
	// decisions, resolved"): Theater -> Campaign -> Mission, with an `op` as
	// the executed run. Empty = not grouped into any theater (the default;
	// an existing manifest round-trips unchanged). This is the minimal
	// definition surface the decision left open ("where a theater's
	// definition lives... is a P4 design question") -- a plain string field
	// on the Campaign that already exists, rather than a new global/manifest
	// registry: a theater is simply the set of Campaigns, across however
	// many projects, that name it. Deliberately NOT a workspace: a
	// `workspace` scopes what every VIEW shows; this scopes what an `op`
	// plans over.
	Theater string `toml:"theater,omitempty" json:"theater,omitempty"`
	// Comments is a per-campaign note THREAD ([[campaign.comment]]),
	// mirroring Mission.Comments. Distinct from Why: Why states what "done"
	// means, comments record how the goal EVOLVED. Additive + omitempty, so a
	// manifest written before this field round-trips unchanged.
	Comments []CampaignComment `toml:"comment,omitempty" json:"comments,omitempty"`
}

// RoadmapConfig is the per-project [roadmap] preference override.
type RoadmapConfig struct {
	Design string `toml:"design,omitempty" json:"design,omitempty"`
}

// Roadmap is a project's full managed roadmap: the Campaigns (goals) and the
// Missions that support them. It's the value the managed-block writer round-trips.
type Roadmap struct {
	Campaigns []Campaign
	Missions  []Mission
}

// MissionTask is one checkable sub-item under a mission.
type MissionTask struct {
	// Id is assigned once by an explicit task edit or task-id migration. Older
	// manifests omit it and remain byte-inert on reads and unrelated roadmap
	// writes; planning adapters refuse to synthesize identity from task order.
	Id    string `toml:"id,omitempty" json:"id,omitempty"`
	Title string `toml:"title" json:"title"`
	Done  bool   `toml:"done,omitempty" json:"done,omitempty"`
	// State extends the checkbox beyond done/not-done (additive, back-compat: an
	// old manifest with only `done` still loads). Values:
	//   ""     pending (an ordinary open task)
	//   "ask"  ask-me: an agent working this mission must STOP here and prompt for
	//          direction before proceeding (surfaced in the mission prompt).
	//   "skip" the agent passes over it (excluded from the work it's told to do).
	// "done" is NOT stored here -- it stays Done=true so existing readers and the
	// tasks_done/total counts are unchanged. TaskState() collapses the two.
	State string `toml:"state,omitempty" json:"state,omitempty"`
	// Note is free-text evidence or context for the task, authored by hand or by
	// an agent. Roadmap writes rebuild every task from this struct, so a key it
	// does not declare is silently deleted (the 2026-11-11 task-note loss).
	Note string `toml:"note,omitempty" json:"note,omitempty"`
	// Due is the optional calendar date (YYYY-MM-DD) for an owner step.
	Due string `toml:"due,omitempty" json:"due,omitempty"`
	// Asked, ChatSession and Anchor are additive fields for an OWNER STEP (a
	// task in state "ask" that only the owner can do). Asked is the RFC3339 time
	// the step was created (its age); ChatSession and Anchor record the chat
	// that raised it and the transcript message that asks, so the app can open
	// that chat and mark the message. All optional; older readers ignore them.
	Asked       string `toml:"asked,omitempty" json:"asked,omitempty"`
	ChatSession string `toml:"chat_session,omitempty" json:"chat_session,omitempty"`
	Anchor      string `toml:"anchor,omitempty" json:"anchor,omitempty"`
	// AskExcerpt, AskExcerptAt and AnchorNote are additive owner-step fields.
	// AskExcerpt is the redacted, capped tail of the message that asked, kept
	// so the context survives a compacted or closed chat; AskExcerptAt is when
	// it was saved; AnchorNote says why Anchor stayed "latest" (or why no
	// excerpt was kept) so the surface can explain itself.
	AskExcerpt   string `toml:"ask_excerpt,omitempty" json:"ask_excerpt,omitempty"`
	AskExcerptAt string `toml:"ask_excerpt_at,omitempty" json:"ask_excerpt_at,omitempty"`
	AnchorNote   string `toml:"anchor_note,omitempty" json:"anchor_note,omitempty"`
	// StepKind, AnsweredAt, AnswerExcerpt and ClosedBy are additive owner-step
	// fields. StepKind is "decision" (closes on the owner's chat answer) or
	// "task" (sign-ins, accounts, uploads; never closed automatically); empty
	// reads as "task". AnsweredAt and AnswerExcerpt record the owner's reply
	// in the asking chat (excerpt redacted, kept only for standard privacy);
	// ClosedBy is "answer" when a decision closed on that reply.
	StepKind      string `toml:"step_kind,omitempty" json:"step_kind,omitempty"`
	AnsweredAt    string `toml:"answered_at,omitempty" json:"answered_at,omitempty"`
	AnswerExcerpt string `toml:"answer_excerpt,omitempty" json:"answer_excerpt,omitempty"`
	ClosedBy      string `toml:"closed_by,omitempty" json:"closed_by,omitempty"`
	// AskedBy, OrigChatSession, OrigAnchor and OrigSessionID are additive
	// owner-step fields written by `admiral asked`. AskedBy is "admiral" once
	// the Admiral asked the owner in its own chat; ChatSession and Anchor then
	// point at the Admiral chat, and the Orig* fields keep the chat address,
	// message and Claude session id of the lane that raised the step, so the
	// answer can be relayed back to it.
	// ChatSessionID is the provider session id of the chat that raised the
	// step, recorded at creation while its address is live (additive). It
	// survives an app relaunch that changes the address.
	ChatSessionID   string `toml:"chat_session_id,omitempty" json:"chat_session_id,omitempty"`
	AskedBy         string `toml:"asked_by,omitempty" json:"asked_by,omitempty"`
	OrigChatSession string `toml:"orig_chat_session,omitempty" json:"orig_chat_session,omitempty"`
	OrigAnchor      string `toml:"orig_anchor,omitempty" json:"orig_anchor,omitempty"`
	OrigSessionID   string `toml:"orig_session_id,omitempty" json:"orig_session_id,omitempty"`
}

// Task state tokens (State field values; "done" is Done=true, "pending" is the
// zero value with Done=false).
const (
	TaskStatePending = "pending"
	TaskStateDone    = "done"
	TaskStateAsk     = "ask"
	TaskStateSkip    = "skip"
)

// TaskState returns the single effective state, collapsing Done and State:
// done > ask/skip > pending.
func (t MissionTask) TaskState() string {
	if t.Done {
		return TaskStateDone
	}
	switch t.State {
	case TaskStateAsk:
		return TaskStateAsk
	case TaskStateSkip:
		return TaskStateSkip
	default:
		return TaskStatePending
	}
}

// taskCycleOrder is the click-through order for the app's cycling checkbox.
var taskCycleOrder = []string{TaskStatePending, TaskStateDone, TaskStateAsk, TaskStateSkip}

// NextTaskState returns the state after cur in the cycle (wrapping).
func NextTaskState(cur string) string {
	for i, s := range taskCycleOrder {
		if s == cur {
			return taskCycleOrder[(i+1)%len(taskCycleOrder)]
		}
	}
	return TaskStateDone // unknown -> treat a click as "mark done"
}

// SetTaskState applies an effective state, keeping Done and State consistent.
func SetTaskState(t *MissionTask, state string) {
	switch state {
	case TaskStateDone:
		t.Done, t.State = true, ""
	case TaskStateAsk:
		t.Done, t.State = false, TaskStateAsk
	case TaskStateSkip:
		t.Done, t.State = false, TaskStateSkip
	default: // pending
		t.Done, t.State = false, ""
	}
}

// MissionStatuses is the ordered, opinionated set of mission states.
var MissionStatuses = []string{"done", "now", "next", "later"}

// missionDisplayOrder is the WORKFLOW order for reading a roadmap top-to-bottom:
// what's being done now, what's up next, what's deferred, then what's finished.
// Distinct from MissionStatuses (the storage/board-column order); this is purely
// for display sorting.
var missionDisplayOrder = []string{"now", "next", "later", "done"}

// MissionStatusRank returns a mission status's DISPLAY ordinal (now=0, next=1,
// later=2, done=3); an unknown status sorts last. Callers sort a roadmap by
// this so active work reads first and finished work last -- WITHOUT reordering
// the stored missions (so the numeric [[mission]] index the CLI/app edit by is
// unchanged; sort a copy or an index view, never the manifest).
func MissionStatusRank(status string) int {
	for i, s := range missionDisplayOrder {
		if status == s {
			return i
		}
	}
	return len(missionDisplayOrder)
}

// ProjectConfig is the parsed shape of one TOML in the registry dir.
// Combines the static config with the file's on-disk path so callers
// can show "edit this" hints.
type ProjectConfig struct {
	RolesSuperFloor   string            `json:"roles_super_floor,omitempty" toml:"roles_super_floor,omitempty"`
	RolesEnforceEdits string            `json:"roles_enforce_edits,omitempty" toml:"roles_enforce_edits,omitempty"`
	RolesReadCapLines *int              `json:"roles_read_cap_lines,omitempty" toml:"roles_read_cap_lines,omitempty"`
	RolesTasks        map[string]string `json:"roles_tasks,omitempty" toml:"roles_tasks,omitempty"`
	Roles             map[string]string `toml:"roles" json:"roles,omitempty"`

	Name                 string
	WorkingDir           string
	IconEmoji            string
	Agent                string // preferred agent CLI for `open` (P1)
	CheckCommand         string
	CheckIntervalMinutes int
	ProcessPattern       string
	LogGlob              string
	CompletionMarker     string
	ProgressRegex        string
	ProgressTotal        int
	QueueFile            string
	RunCommand           string
	DeployCommand        string
	HealthURL            string
	Checks               []CheckSpec
	// Scripts are the project's own `[[script]]` quick-action commands (see
	// the Script doc comment). Additive; empty for every project that
	// hasn't declared one.
	Scripts []Script
	// Environments are the project's named deploy targets (contract v3,
	// SPEC.md §2.1b). Empty for every project that hasn't adopted
	// [[environment]] -- see Environment's doc comment for the back-compat
	// contract. Mutually exclusive with DeployCommand (Validate enforces
	// this at `commandem add` time).
	Environments      []Environment
	LinksCheckCommand string
	MemLimitMB        int
	BudgetTokensWeek  int64
	Tags              []string
	PinnedLinks       []string // per-project pinned URLs (docs/dashboards/tickets)
	// PreviousPaths are earlier working directories of this project (it was
	// moved). Session history recorded under one still maps to the project.
	// Additive; empty for every project that never moved.
	PreviousPaths []string
	Campaigns     []Campaign
	Missions      []Mission
	// RoadmapErr reports a partial or unavailable split roadmap. Manifest consumers still get the project.
	RoadmapErr error `json:"-" toml:"-"`
	Roadmap    RoadmapConfig
	RoadmapDoc string // optional ROADMAP.md companion path (relative to WorkingDir)
	Attention  AttentionConfig
	// Forge is the code-forge the project couples to ("github" default,
	// "none" to quiet-skip the forge-coupled surfaces). Empty = the default;
	// use ForgeOrDefault to normalize.
	Forge string
	// Hooks is the per-project standing on/off posture for the distributed
	// enforcement hooks. A nil field means "inherit global, else enabled".
	Hooks HooksConfig
	// Memory is the per-project `[memory]` visibility posture (D10): whether
	// this project's own lessons may be recalled by OTHER projects. Nil Share
	// means "inherit the derived default"; use MemorySharedOrDefault.
	Memory  MemoryConfig
	Limits  support.LimitsConfig
	Privacy privacydata.ProjectPolicy
	// Credentials names, per project, which credential routes become which
	// environment variables for that project's agent children ([credentials]).
	Credentials CredentialsConfig
	ConfigPath  string
}

// CredentialsConfig is the additive [credentials] table. Env holds entries of
// the form "ENV_NAME=route" where route is a credential route name. It holds
// names only, never a value or a reference.
type CredentialsConfig struct {
	Env []string `toml:"env"`
}

// RoadmapValue returns the config's roadmap as a single value (campaigns +
// missions) -- the shape the managed-block writer round-trips.
func (c ProjectConfig) RoadmapValue() Roadmap {
	return Roadmap{Campaigns: c.Campaigns, Missions: c.Missions}
}

// IsPeriodic returns true if the project uses periodic check mode
// (mirrors beacon's `is_periodic` derivation: presence of check_command).
func (c ProjectConfig) IsPeriodic() bool { return c.CheckCommand != "" }

// IsLongRunning returns true if the project uses long-running mode
// (presence of process_pattern).
func (c ProjectConfig) IsLongRunning() bool { return c.ProcessPattern != "" }

// tomlProject is the wire shape used for decoding. Field names match
// beacon's TOML schema verbatim so the same TOML files load in either
// tool.
type tomlProject struct {
	RolesSuperFloor   string            `json:"roles_super_floor,omitempty" toml:"roles_super_floor,omitempty"`
	RolesEnforceEdits string            `json:"roles_enforce_edits,omitempty" toml:"roles_enforce_edits,omitempty"`
	RolesReadCapLines *int              `json:"roles_read_cap_lines,omitempty" toml:"roles_read_cap_lines,omitempty"`
	RolesTasks        map[string]string `toml:"roles_tasks"`
	Roles             map[string]string `toml:"roles"`

	Name                 string                    `toml:"name"`
	WorkingDir           string                    `toml:"working_dir"`
	IconEmoji            string                    `toml:"icon_emoji"`
	CheckCommand         string                    `toml:"check_command"`
	CheckIntervalMinutes int                       `toml:"check_interval_minutes"`
	ProcessPattern       string                    `toml:"process_pattern"`
	LogGlob              string                    `toml:"log_glob"`
	CompletionMarker     string                    `toml:"completion_marker"`
	ProgressRegex        string                    `toml:"progress_regex"`
	ProgressTotal        int                       `toml:"progress_total"`
	QueueFile            string                    `toml:"queue_file"`
	RunCommand           string                    `toml:"run_command"`
	DeployCommand        string                    `toml:"deploy_command"`
	HealthURL            string                    `toml:"health_url"`
	Checks               []CheckSpec               `toml:"check"`       // [[check]] array
	Scripts              []Script                  `toml:"script"`      // [[script]] array (quick actions)
	Environments         []Environment             `toml:"environment"` // [[environment]] array (contract v3)
	LinksCheckCommand    string                    `toml:"links_check_command"`
	MemLimitMB           int                       `toml:"mem_limit_mb"`
	BudgetTokensWeek     int64                     `toml:"budget_tokens_week"`
	Tags                 []string                  `toml:"tags"`
	PinnedLinks          []string                  `toml:"pinned_links"`
	PreviousPaths        []string                  `toml:"previous_paths,omitempty"`
	Attention            AttentionConfig           `toml:"attention"`
	Agent                string                    `toml:"agent"` // preferred agent CLI for `open` (P1)
	SquadronTemplate     string                    `toml:"squadron_template"`
	Campaign             []Campaign                `toml:"campaign"`  // [[campaign]] outcome array
	Missions             []Mission                 `toml:"mission"`   // [[mission]] roadmap array
	LegacyCampaign       []Campaign                `toml:"milestone"` // deprecated read alias
	LegacyMissions       []Mission                 `toml:"phase"`     // deprecated read alias
	Roadmap              RoadmapConfig             `toml:"roadmap"`
	RoadmapDoc           string                    `toml:"roadmap_doc"` // markdown roadmap companion (path)
	Forge                string                    `toml:"forge"`       // "github" (default) | "none"
	Hooks                HooksConfig               `toml:"hooks"`       // [hooks] per-hook standing posture
	Memory               MemoryConfig              `toml:"memory"`      // [memory] cross-project recall visibility (D10)
	Limits               support.LimitsConfig      `toml:"limits"`      // [limits] quota-exhaustion policy
	Privacy              privacydata.ProjectPolicy `toml:"privacy"`     // [privacy] project data-use policy
	Credentials          CredentialsConfig         `toml:"credentials"` // [credentials] env = ["NAME=route"]
}

// Dir returns commandem's project registry directory:
// $HOME/Library/Application Support/commandem/projects/
// Returns empty string if UserHomeDir fails (extremely unlikely on macOS).
func Dir() string { return support.Path("projects") }

// ArchiveDir returns the archived project subdirectory:
// $HOME/Library/Application Support/commandem/projects/archived/
// Projects moved here are hidden from Load() (which skips subdirectories)
// but remain recoverable via restore.
func ArchiveDir() string {
	d := Dir()
	if d == "" {
		return ""
	}
	return filepath.Join(d, "archived")
}

// Load reads all *.toml files from Dir() and returns the parsed
// configurations sorted by Name. A missing directory returns nil, nil
// (signaling "no projects registered yet" — caller decides whether to
// fall back to beacon).
func Load() ([]ProjectConfig, error) {
	dir := Dir()
	if dir == "" {
		return nil, errors.New("could not resolve home directory")
	}
	return LoadFrom(dir)
}

// InvalidConfig is a registry .toml that failed to decode or validate.
// LoadFromCollect returns these instead of aborting the whole load, so
// `commandem doctor` can report them and the other surfaces still show the
// projects that ARE valid.
type InvalidConfig struct {
	Path string
	Err  string
}

// LoadFrom reads all *.toml files from an explicit directory. Path
// injection exists so the registry is testable against fixture dirs
// without touching the real support dir. A single undecodable/invalid
// toml is SKIPPED (logged, not fatal) so one bad registration can't blank
// every surface -- use LoadFromCollect to see which were skipped.
func LoadFrom(dir string) ([]ProjectConfig, error) {
	configs, invalid, err := LoadFromCollect(dir)
	if err != nil {
		return nil, err
	}
	for _, iv := range invalid {
		log.Warnf("registry: skipping %s: %s", iv.Path, iv.Err)
	}
	return configs, nil
}

// LoadFromCollect is LoadFrom that also returns the skipped (invalid)
// files instead of just logging them, so a caller (doctor) can report
// them as findings. The dir-level error (can't read the directory) is
// still returned; per-file errors become InvalidConfig entries.
func LoadFromCollect(dir string) ([]ProjectConfig, []InvalidConfig, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil, nil
		}
		return nil, nil, fmt.Errorf("read registry dir %s: %w", dir, err)
	}
	var configs []ProjectConfig
	var invalid []InvalidConfig
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".toml" {
			continue
		}
		path := filepath.Join(dir, e.Name())
		var tp tomlProject
		if _, err := toml.DecodeFile(path, &tp); err != nil {
			invalid = append(invalid, InvalidConfig{Path: path, Err: fmt.Sprintf("decode: %v", err)})
			continue
		}
		if tp.Name == "" || tp.WorkingDir == "" {
			invalid = append(invalid, InvalidConfig{Path: path, Err: "name and working_dir are required"})
			continue
		}
		if tp.BudgetTokensWeek < 0 {
			invalid = append(invalid, InvalidConfig{Path: path, Err: "budget_tokens_week must be zero or positive"})
			continue
		}
		configs = append(configs, ProjectConfig{
			Name:                 tp.Name,
			WorkingDir:           support.ExpandHome(tp.WorkingDir),
			IconEmoji:            tp.IconEmoji,
			CheckCommand:         tp.CheckCommand,
			CheckIntervalMinutes: tp.CheckIntervalMinutes,
			ProcessPattern:       tp.ProcessPattern,
			LogGlob:              tp.LogGlob,
			CompletionMarker:     tp.CompletionMarker,
			ProgressRegex:        tp.ProgressRegex,
			ProgressTotal:        tp.ProgressTotal,
			QueueFile:            tp.QueueFile,
			RunCommand:           tp.RunCommand,
			DeployCommand:        tp.DeployCommand,
			HealthURL:            tp.HealthURL,
			Checks:               tp.Checks,
			Scripts:              tp.Scripts,
			Environments:         tp.Environments,
			LinksCheckCommand:    tp.LinksCheckCommand,
			MemLimitMB:           tp.MemLimitMB,
			BudgetTokensWeek:     tp.BudgetTokensWeek,
			Tags:                 tp.Tags,
			PinnedLinks:          tp.PinnedLinks,
			PreviousPaths:        expandAllHome(tp.PreviousPaths),
			Attention:            tp.Attention,
			Agent:                tp.Agent,
			RoadmapDoc:           tp.RoadmapDoc,
			Roadmap:              tp.Roadmap,
			Roles:                tp.Roles,
			RolesSuperFloor:      tp.RolesSuperFloor,
			RolesEnforceEdits:    tp.RolesEnforceEdits,
			RolesReadCapLines:    tp.RolesReadCapLines,
			RolesTasks:           tp.RolesTasks,
			Limits:               tp.Limits,
			Privacy:              tp.Privacy,
			Credentials:          tp.Credentials,
			Memory:               tp.Memory,
			ConfigPath:           path,
		})
	}
	sort.Slice(configs, func(i, j int) bool { return configs[i].Name < configs[j].Name })
	return configs, invalid, nil
}

// ToProjects converts ProjectConfigs to project.Project values with
// only the static fields populated (Name, WorkingDir, IsPeriodic).
// Augmentation sources (git, gh, future commandem-internal check runner)
// fill the remaining runtime fields.
func ToProjects(configs []ProjectConfig) []project.Project {
	out := make([]project.Project, 0, len(configs))
	for _, c := range configs {
		out = append(out, project.Project{
			Name:       c.Name,
			WorkingDir: c.WorkingDir,
			IsPeriodic: c.IsPeriodic(),
			LogGlob:    c.LogGlob,
			Tags:       c.Tags,
			AttentionRules: project.AttentionRules{
				StaleBranchDays:     c.Attention.StaleBranchDays,
				MaxUncommittedFiles: c.Attention.MaxUncommittedFiles,
				RequireRecentCommit: c.Attention.RequireRecentCommit,
			},
		})
	}
	return out
}

// MigrateFromBeacon copies beacon's TOML files into commandem's registry
// directory. Existing TOMLs in commandem's registry are not overwritten
// (skipped); the call is safe to re-run. Returns counts so the caller
// can report progress.
//
// Beacon's directory is hard-coded to the local convention
// (~/Documents/Shared/beacon/projects). When mission 11 absorption
// completes, this helper becomes the migration script and beacon's
// projects/ goes away.
func MigrateFromBeacon() (copied, skipped int, err error) {
	src := beaconProjectsDir()
	if src == "" {
		return 0, 0, errors.New("could not resolve beacon projects dir")
	}
	if _, err := os.Stat(src); err != nil {
		return 0, 0, fmt.Errorf("beacon projects dir not found at %s: %w", src, err)
	}
	dst := Dir()
	if err := os.MkdirAll(dst, 0o755); err != nil {
		return 0, 0, fmt.Errorf("create registry dir: %w", err)
	}
	entries, err := os.ReadDir(src)
	if err != nil {
		return 0, 0, fmt.Errorf("read %s: %w", src, err)
	}
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".toml" {
			continue
		}
		dstPath := filepath.Join(dst, e.Name())
		if _, err := os.Stat(dstPath); err == nil {
			skipped++
			continue
		}
		data, err := os.ReadFile(filepath.Join(src, e.Name()))
		if err != nil {
			return copied, skipped, fmt.Errorf("read %s: %w", e.Name(), err)
		}
		if err := os.WriteFile(dstPath, data, 0o644); err != nil {
			return copied, skipped, fmt.Errorf("write %s: %w", dstPath, err)
		}
		copied++
	}
	return copied, skipped, nil
}

func beaconProjectsDir() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Documents", "Shared", "beacon", "projects")
}

func expandAllHome(paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, support.ExpandHome(p))
		}
	}
	return out
}

func collapseAllHome(paths []string) []string {
	if len(paths) == 0 {
		return nil
	}
	out := make([]string, 0, len(paths))
	for _, p := range paths {
		out = append(out, support.CollapseHome(p))
	}
	return out
}
