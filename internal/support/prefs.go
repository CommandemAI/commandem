package support

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/clitracking"
	"github.com/CommandemAI/commandem/internal/tomledit"
)

// Preferences holds user-configurable global defaults for commandem.
// Stored as TOML in ~/Library/Application Support/commandem/settings.toml --
// a hand-editable settings file (comments allowed, `commandem prefs --edit`),
// with `commandem prefs --json` as the machine-readable wire form the app reads.
// The json tags drive `--json`; the toml tags drive the on-disk file.
// BurntSushi's toml tags need care to keep the file minimal (only keys you
// actually set): `omitempty` omits empty strings but NOT numeric 0, while
// `omitzero` omits 0 but NOT empty strings. So strings use omitempty and ints
// use omitzero -- each with the option that actually drops its zero value.
type Preferences struct {
	// LookoutCLIPins lists intentionally pinned standalone CLI IDs.
	LookoutCLIPins string `json:"lookout_cli_pins,omitempty" toml:"lookout_cli_pins,omitempty"`
	// LookoutCLIReleaseThreshold defaults to three observed releases.
	LookoutCLIReleaseThreshold int `json:"lookout_cli_release_threshold,omitempty" toml:"lookout_cli_release_threshold,omitempty"`

	RolesSuperFloor   string `json:"roles_super_floor,omitempty" toml:"roles_super_floor,omitempty"`
	RolesEnforceEdits string `json:"roles_enforce_edits,omitempty" toml:"roles_enforce_edits,omitempty"`
	RolesReadCapLines int    `json:"roles_read_cap_lines,omitempty" toml:"roles_read_cap_lines,omitempty"`
	// RolesDemotionMode controls how an interactive chat turn that the
	// complexity floor would demote off the super role is HANDLED, not
	// whether it demotes (that stays super_floor's job). "auto" (default)
	// is the original behavior: send on the demoted role immediately and
	// offer a post-send "insist on super" chip. "ask" defers to a
	// pre-send countdown banner (Keep super / send demoted now) instead of
	// sending immediately. "never" skips demotion for interactive chat
	// entirely (equivalent to floor=off for this surface only, leaving
	// super_floor's own effect on other callers -- autopilot, review --
	// untouched). Empty means the built-in default, "auto".
	RolesDemotionMode string `json:"roles_demotion_mode,omitempty" toml:"roles_demotion_mode,omitempty"`
	// RolesDemotionCountdownSeconds is the "ask" banner's countdown length.
	// Clamped 3-30 at validation time; zero means the built-in default (8).
	RolesDemotionCountdownSeconds int               `json:"roles_demotion_countdown_seconds,omitempty" toml:"roles_demotion_countdown_seconds,omitzero"`
	RolesTasks                    map[string]string `json:"roles_tasks,omitempty" toml:"roles_tasks,omitempty"`
	Roles                         map[string]string `json:"roles,omitempty" toml:"roles,omitempty"`
	// RolesByTheater is the THIRD role-binding layer (theater synergy #5,
	// owner-approved 2026-10-29), stored as one `[roles.theater.<name>]`
	// table per theater: a GLOBAL binding a theater's op lanes route
	// through when their own project declares no manifest override.
	// Precedence sits between manifest and global (roles.ResolveForTheater).
	// A theater is purely derived from Campaign.Theater strings scattered
	// across every project's commandem.toml -- there is no first-class
	// Theater identity anywhere else -- so this table cannot live on
	// registry.ProjectConfig (a per-project manifest has no notion of "my
	// theater"; a project can belong to several). Decoded out of nested
	// TOML tables by UnmarshalTOML/tomledit.DecodeRoleTables, the same way
	// RolesTasks already is; the toml tag below is otherwise inert (see
	// RolesTasks's own tag for the precedent).
	RolesByTheater map[string]map[string]string `json:"roles_by_theater,omitempty" toml:"roles_by_theater,omitempty"`
	RoadmapDesign  string                       `json:"roadmap_design,omitempty" toml:"roadmap_design,omitempty"`
	// OpAutoIntegrate is the GLOBAL default for a NEW operation's
	// AutoIntegrate field (Mission 850 P3, owner decision: "auto-merge when
	// the gate passes, with a per-op and global-default manual override").
	// "" or "auto" (the built-in default) auto-merges once every gate holds;
	// "manual" flips the default to awaiting-review for every new operation.
	// `op start`'s own --auto-integrate/--manual flag always wins over this.
	// Resolved once, at `op start` authorization, and frozen onto the record
	// -- changing this pref never affects an already-authorized operation.
	OpAutoIntegrate string `json:"op_auto_integrate,omitempty" toml:"op_auto_integrate,omitempty"`
	// SchemaVersion is the on-disk schema stamp. Reads TOLERATE a future version
	// (unknown keys are ignored); only WRITE-BACK enforces the ceiling, refusing
	// to rewrite -- and thus downgrade -- a file a newer binary wrote.
	SchemaVersion int `json:"schema_version,omitempty" toml:"schema_version,omitzero"`

	DefaultMode         string `json:"default_mode,omitempty" toml:"default_mode,omitempty"`
	WorkerMemLimitMB    int    `json:"worker_mem_limit_mb,omitempty" toml:"worker_mem_limit_mb,omitzero"`
	AttentionDecayHours int    `json:"attention_decay_hours,omitempty" toml:"attention_decay_hours,omitzero"`
	// BuildSlots is how many heavy builds may run at once on this machine
	// (`commandem slot run`). Zero derives a default from RAM and performance
	// cores; see internal/buildslot.
	BuildSlots                 int `json:"build_slots,omitempty" toml:"build_slots,omitzero"`
	BuildSlotMinCPUIdlePercent int `json:"build_slot_min_cpu_idle_percent,omitempty" toml:"build_slot_min_cpu_idle_percent,omitzero"`
	// WorkbenchPoolSize is the per-provider workbench pool cap used by
	// `commandem workbench take`. Zero means the built-in default of 4.
	WorkbenchPoolSize int `json:"workbench_pool_size,omitempty" toml:"workbench_pool_size,omitzero"`
	// MaxFanout is the global worker-pool ceiling, not the requested worker
	// count or a process-global admission cap. Zero inherits the built-in
	// ceiling of 6. ApplyEnv seeds COMMANDEM_MAX_FANOUT; explicit env wins.
	MaxFanout int `json:"max_fanout,omitempty" toml:"max_fanout,omitzero"`
	// PlanHumanHoursWeek is the owner's explicitly available planning budget.
	// Zero means unknown: Plan must never infer human availability from an
	// empty calendar or present an absent preference as zero capacity.
	PlanHumanHoursWeek int `json:"plan_human_hours_week,omitempty" toml:"plan_human_hours_week,omitzero"`

	// HomeWidgets is the ordered id:visible:size layout adopted by the app at launch.
	HomeWidgets string `json:"home_widgets,omitempty" toml:"home_widgets,omitempty"`

	// FocusWindow is how recently a project must have had Claude activity to
	// count as "working on it now" (rules.Focus). A Go duration ("45m", "2h");
	// empty means the built-in 30m. Seeds COMMANDEM_FOCUS_WINDOW via ApplyEnv
	// (explicit env still wins), and the app reads it through `prefs --json`
	// so the menubar's "working ... ago" marker agrees with the CLI -- the
	// two used to diverge because the env var never reaches a GUI process.
	FocusWindow string `json:"focus_window,omitempty" toml:"focus_window,omitempty"`
	// RoadmapSyncPollInterval is the DEFAULT cadence for the scheduled
	// roadmap<->GitHub-Issue poll (`roadmap --poll-install`). A Go duration
	// ("45m", "1h"); empty means the built-in 45m default. Read at install time
	// (and whenever `--poll-install` re-runs), so changing it then reinstalling
	// retunes the launchd/systemd timer without passing --poll-interval each
	// time. The rate-limit guard still refuses a cadence that would overrun the
	// shared gh budget. focus_window is the sibling duration-pref pattern.
	RoadmapSyncPollInterval string `json:"roadmap_sync_poll_interval,omitempty" toml:"roadmap_sync_poll_interval,omitempty"`
	// PromoteWindowDefault is the MACHINE-WIDE fallback for how long a
	// successful staging deploy stays eligible to `deploy --promote
	// A->B` FROM (a Go duration like "24h"), when the source environment
	// has no PER-ENVIRONMENT promote_window of its own in commandem.toml
	// (registry.Environment.PromoteWindow always wins over this). Empty
	// means the built-in 24h. Owner decision 2026-10-28.
	PromoteWindowDefault string `json:"promote_window_default,omitempty" toml:"promote_window_default,omitempty"`
	// ChatResumePick decides WHICH conversation `@latest` reopens.
	//
	//   "commandem" (default) -- the session commandem itself last ran for
	//       this project. Predictable and never reattaches to a conversation
	//       you were holding elsewhere, but for a project you mostly use in
	//       an IDE or a terminal it is not the chat you last had.
	//   "recent" -- the newest session on disk regardless of who created it,
	//       so the app continues wherever you actually left off. Sessions
	//       being written RIGHT NOW are still skipped either way (claude
	//       refuses to resume a held session).
	//
	// Empty means "commandem". Seeds COMMANDEM_CHAT_RESUME_PICK via ApplyEnv;
	// an explicit env var still wins.
	ChatResumePick string `json:"chat_resume_pick,omitempty" toml:"chat_resume_pick,omitempty"`
	// RecipeRegistry, MCPRegistryURL and GitHubClientID persist three switches
	// that used to be env-only (COMMANDEM_RECIPE_REGISTRY, COMMANDEM_MCP_REGISTRY_URL,
	// COMMANDEM_GITHUB_CLIENT_ID): an env var is lost when the app relaunches.
	// ApplyEnv seeds each from here when the env var is unset; an explicit env
	// var still wins for one run. Empty means the built-in default.
	RecipeRegistry    string `json:"recipe_registry,omitempty" toml:"recipe_registry,omitempty"`
	MCPRegistryURL    string `json:"mcp_registry_url,omitempty" toml:"mcp_registry_url,omitempty"`
	GitHubClientID    string `json:"github_client_id,omitempty" toml:"github_client_id,omitempty"`
	PluginMaxFailures int    `json:"plugin_max_failures,omitempty" toml:"plugin_max_failures,omitempty"`
	// AutoResumeAfterLimit controls resuming an interrupted chat after its
	// limit reset has been confirmed. Nil inherits the built-in on default;
	// a pointer preserves an explicit false through JSON and TOML round trips.
	AutoResumeAfterLimit *bool `json:"auto_resume_after_limit,omitempty" toml:"auto_resume_after_limit,omitempty"`
	// FreshChatContext controls the capped project context (shared memory and
	// recent sessions) a fresh chat starts with. Nil inherits the built-in on
	// default; a pointer preserves an explicit false through TOML round trips.
	FreshChatContext *bool `json:"fresh_chat_context,omitempty" toml:"fresh_chat_context,omitempty"`
	// CarryOverMode decides what a chat does with a session recorded under
	// another account: "carry_over" (default) copies it and forks it, or resumes
	// from its summary above CarryOverLimit; "full" always copies and forks;
	// "digest" never copies and starts from a digest. Empty means carry_over.
	CarryOverMode string `json:"carry_over_mode,omitempty" toml:"carry_over_mode,omitempty"`
	// CarryOverLimit is the message count above which carry_over mode resumes
	// from the session's last compaction summary. 0 means the built-in default.
	CarryOverLimit int `json:"carry_over_limit,omitempty" toml:"carry_over_limit,omitzero"`
	// Auto-compaction (owner settings, never agent-writable). A chat sends
	// /compact itself between turns: at the first work boundary once its
	// context passes CompactBoundaryTokens, at turn end past the hard
	// CompactCeilingTokens, or after CompactIdleMinutes idle past the boundary
	// size. Zero means the default.
	CompactBoundaryTokens int    `json:"compact_boundary_tokens,omitempty" toml:"compact_boundary_tokens,omitzero"`
	CompactCeilingTokens  int    `json:"compact_ceiling_tokens,omitempty" toml:"compact_ceiling_tokens,omitzero"`
	CompactIdleMinutes    int    `json:"compact_idle_minutes,omitempty" toml:"compact_idle_minutes,omitzero"`
	NtfyTopic             string `json:"ntfy_topic,omitempty" toml:"ntfy_topic,omitempty"`
	// SlackWebhookURL is a REFERENCE to the Slack Incoming Webhook URL, never
	// the URL itself: `file:<absolute path>` or `keychain:<item>`. A webhook
	// URL is a bearer secret (anyone holding it can post to the channel), and
	// settings.toml is a 0644, hand-edited, `prefs --json`-printed file, so a
	// raw URL is refused by validatePreferences. `commandem prefs
	// slack_webhook_url <https URL>` stores the URL in a 0600 file
	// (SlackWebhookSecretPath) and records the file: reference here.
	SlackWebhookURL string `json:"slack_webhook_url,omitempty" toml:"slack_webhook_url,omitempty"`
	// LinearTeamID is the Linear team `commandem sync linear` files issues
	// under. Not a secret. COMMANDEM_LINEAR_TEAM_ID still wins.
	LinearTeamID string `json:"linear_team_id,omitempty" toml:"linear_team_id,omitempty"`
	// MCPPlugins names the HAND-DROPPED plugins (comma-separated) the owner
	// opts into the `commandem mcp` plugin bridge. Empty (the default) exposes
	// none: a manifest-less plugin is a private executable, so MCP exposure is
	// explicit consent, never a default (MCP audit 2026-10-13). Marketplace
	// plugins are governed by their manifest's mcp_tool instead.
	MCPPlugins string `json:"mcp_plugins,omitempty" toml:"mcp_plugins,omitempty"`
	// Lang is the preferred UI locale (language subtag, e.g. "es"). Empty
	// means "detect from the environment". The COMMANDEM_LANG env var overrides
	// this for a single invocation. See internal/i18n.
	Lang string `json:"lang,omitempty" toml:"lang,omitempty"`

	// Autonomy is the persistent default agent/chat autonomy tier
	// (standard|guarded|guarded-web|full). It seeds COMMANDEM_CHAT_AUTONOMY so
	// the GUI app -- which inherits launchd's env, not your shell's -- gets the
	// default; an explicit env/--autonomy still wins. Set by `commandem persona
	// apply` (or `commandem prefs autonomy <tier>`). See ApplyEnv.
	Autonomy string `json:"autonomy,omitempty" toml:"autonomy,omitempty"`

	// StatuslineFormat, when set, replaces the statusline verb's fixed
	// segment layout with a token template ({model} {5h} {7d} {cost}).
	StatuslineFormat string `json:"statusline_format,omitempty" toml:"statusline_format,omitempty"`

	// AgentName is the user-facing NAME of the fleet orchestration agent -- the
	// identity the app speaks AS in the copy commandem itself owns (the chat
	// empty state, fleet notifications). Empty means the built-in default
	// "Admiral". This is
	// PRODUCT SURFACE, not a persona prompt: it is substituted into UI copy only
	// and is NEVER injected into a model invocation, and it NEVER renames engine
	// attribution ("via claude opus" / "via codex" stays honest). The app reads
	// it through `prefs --json` at launch (PrefsSync) so the CLI and the menubar
	// agree on the name.
	AgentName string `json:"agent_name,omitempty" toml:"agent_name,omitempty"`

	// RoadmapStore is a directory that holds each project's live roadmap at
	// <dir>/<project>/roadmap (a private git repository works well). Empty
	// means the in-tree <repo>/.commandem/roadmap default. COMMANDEM_ROADMAP_STORE
	// overrides it. A project uses the store only once its entry exists
	// (`commandem roadmap migrate-store`).
	RoadmapStore string `json:"roadmap_store,omitempty" toml:"roadmap_store,omitempty"`

	// PowerMode: the gate becomes a POLICY ENFORCEMENT POINT everywhere --
	// every chat call the policy permits auto-approves with no card, in
	// every mode; prompts surface ONLY for policy-ask entries and the
	// elevated/floor set (which floor_mode + lifts control). The owner's
	// "automatically accept all approved security settings" (2026-07-27):
	// your rules decide, presence never adds friction. Exported to
	// COMMANDEM_POWER_MODE by ApplyEnv so app-spawned proxies honor it.
	PowerMode bool `json:"power_mode,omitempty" toml:"power_mode,omitzero"`
	// AgentAccountSwitch lets an unattended agent run use `chat
	// switch-account` (owner setting; off by default). A plugin never can.
	AgentAccountSwitch bool `json:"agent_account_switch,omitempty" toml:"agent_account_switch,omitzero"`

	// A2AEnabled ARMS the governed agent-to-agent bus (COMMANDEM_A2A): staged
	// peer messages are DELIVERED onto a recipient autopilot run's next turn
	// (any agent since the loop went agent-agnostic) instead of only being
	// audited. Owner-set by design -- a run cannot arm its own bus, and this
	// pref is the persisted form of that owner decision so the GUI app (which
	// never sees your shell env) inherits it via ApplyEnv. Off by default;
	// the A2A-B2 release battery (0/18 injection per arm, delivery 100%) is
	// what opened the channel for arming at all.
	A2AEnabled bool `json:"a2a_enabled,omitempty" toml:"a2a_enabled,omitzero"`

	// ChatAllowOverride arms ONE-TIME hard-floor overrides in interactive chat:
	// floor tools prompt per call at the live gate instead of being argv-
	// blocked; approvals are logged. Exported to COMMANDEM_CHAT_ALLOW_OVERRIDE
	// by ApplyEnv so the app's spawned proxies honor it too.
	ChatAllowOverride bool `json:"chat_allow_override,omitempty" toml:"chat_allow_override,omitzero"`

	// StashGuardDisabled turns OFF internal/stashguard's `git` wrapper (the
	// guard that refuses `git stash` for every agent-spawned child: claude's
	// RunTurn family + interactive chat, codex, gemini, and the local tool
	// executor). Zero value (false) keeps the guard ON by default -- unlike
	// the opt-IN guards above, this one is opt-OUT, so an absent key in
	// settings.toml means the floor applies. Exported to COMMANDEM_NO_STASH_GUARD
	// by ApplyEnv; the per-invocation env still wins (same discipline every
	// other pref-backed toggle follows).
	StashGuardDisabled bool `json:"stash_guard_disabled,omitempty" toml:"stash_guard_disabled,omitzero"`

	// LookoutNudgeDisabled is the kill switch for the Lookout's idle-lane
	// nudge (internal/admiral.Nudger, which sends the banner's Continue line
	// to a lane idle with ready work). Zero value (false) leaves the nudge ON;
	// true seeds COMMANDEM_NO_LOOKOUT_NUDGE via ApplyEnv, and that variable set
	// in the environment disables the nudge too.
	LookoutNudgeDisabled bool `json:"lookout_nudge_disabled,omitempty" toml:"lookout_nudge_disabled,omitzero"`

	// DevMode turns on the developer-only instruments: the `commandem diag`
	// verbs, the app's "Capture Lag Sample" menu item and its memory and stall
	// loggers. Off by default and not for normal use. COMMANDEM_DEV=1 does the
	// same for one process; ApplyEnv exports this pref as COMMANDEM_DEV so
	// app-spawned children agree. See DevMode in devmode.go.
	DevMode bool `json:"dev_mode,omitempty" toml:"dev_mode,omitzero"`

	// Local-model selection. These live in settings.toml rather than only in the
	// environment for a load-bearing reason: the menubar app is a GUI process, so
	// it inherits launchd's environment, NOT your shell's. A COMMANDEM_LOCAL_LLM_MODEL
	// exported in ~/.zshrc therefore works in the terminal and is SILENTLY INVISIBLE
	// to the app. A pref is seen by both. Env still wins when set (the escape hatch);
	// prefs are the persistent default. See ApplyEnv.
	LocalLLMURL   string `json:"local_llm_url,omitempty" toml:"local_llm_url,omitempty"`
	LocalLLMModel string `json:"local_llm_model,omitempty" toml:"local_llm_model,omitempty"`
	LocalLLMTier  string `json:"local_llm_tier,omitempty" toml:"local_llm_tier,omitempty"`

	// Forge is the GLOBAL default code-forge for every project ("github" |
	// "none"); a project's manifest `forge` overrides it. Empty = the built-in
	// default (github), so an absent key is exactly today's behavior. "none"
	// turns the forge-coupled health checks into a disclosed `skipped (no
	// forge)` fleet-wide. See internal/registry.ForgeOrDefault.
	Forge string `json:"forge,omitempty" toml:"forge,omitempty"`

	// DirectiveSync controls how a change to the brief directives source
	// (the support-dir directives.md + brief modules config) propagates into
	// every registered project's managed CLAUDE.md/AGENTS.md/GEMINI.md block
	// ("ask" | "auto" | "off"; empty = DirectiveSyncDefault = "ask"). "ask"
	// raises ONE notification naming how many projects are out of date and
	// runs `brief --apply` only on confirmation; "auto" applies immediately
	// and records an informational activity event instead of a notification;
	// "off" does neither (the owner still has the manual `commandem brief
	// --apply`). See DirectiveSyncOrDefault.
	DirectiveSync string `json:"directive_sync,omitempty" toml:"directive_sync,omitempty"`

	// Interrupts decides which notifications may INTERRUPT you ("approvals" |
	// "all"; empty = InterruptsDefault = "approvals"). Owner decision
	// 2026-11-04: by default only a pending approval (a tool Allow/Deny, or a
	// plan awaiting approval) produces a banner or sound. Everything else is
	// still delivered quietly (feed, badges, passive Notification Center
	// entry). "all" restores the earlier behavior. One setting, honored by
	// the app, `notify`/`daemon --notify` and web push. User-declared trigger
	// notify/slack actions and agent-owned reminders are deliberate
	// exceptions: the person asked for those.
	Interrupts string `json:"interrupts,omitempty" toml:"interrupts,omitempty"`

	// UsageAutoRefresh, when true, lets `commandem usage` opportunistically keep
	// the EXACT rate-limit % fresh: when the cached number is stale it spawns one
	// minimal headless probe turn in the background, rate-limited by a cooldown.
	// OFF by default because it SPENDS a tiny turn -- opt-in, disclosed (no silent
	// spend). An explicit `usage --refresh` is the manual one-shot.
	//
	// The old comment here said a terminal statusLine was "the only way to
	// harvest the exact %". That stopped being true on 2026-09-08 (headless
	// rate_limit_event carries unifiedWindows), which is what made a frequent
	// poll affordable -- see UsageRefreshInterval.
	UsageAutoRefresh bool `json:"usage_auto_refresh,omitempty" toml:"usage_auto_refresh,omitzero"`
	// CLIAutoUpdate is an explicit opt-in to unattended CLI maintenance.
	// Missing/false stays OFF. It never grants permission to send a model turn,
	// authenticate, or replace an executable whose activity is unknown.
	CLIAutoUpdate bool `json:"cli_auto_update,omitempty" toml:"cli_auto_update,omitzero"`
	// RequireMission refuses a run launched with neither --mission nor
	// --no-mission. Default off: such a launch warns and proceeds.
	RequireMission bool `json:"require_mission,omitempty" toml:"require_mission,omitzero"`
	// SquadronStaleMinutes is how long a squadron member may be silent before
	// it reads as stale. Zero means the built-in default of 10.
	SquadronStaleMinutes int `json:"squadron_stale_minutes,omitempty" toml:"squadron_stale_minutes,omitzero"`
	// LaneLiveMinutes sets the shared T7 progress grace and chat activity window.
	// Zero uses the default from lanelive.
	LaneLiveMinutes int `json:"lane_live_minutes,omitempty" toml:"lane_live_minutes,omitzero"`
	// IdleLaneMinutes is how long a chat lane may sit idle, with ready work in
	// its project, before Lookout wakes the Admiral. 0 means the built-in
	// default (10). The COMMANDEM_IDLE_LANE_MINUTES environment variable
	// overrides it when set.
	IdleLaneMinutes int `json:"idle_lane_minutes,omitempty" toml:"idle_lane_minutes,omitzero"`
	// SquadronClaimOverlapProceed is the remembered answer to a duplicate
	// squadron claim: proceed without the stderr warning.
	SquadronClaimOverlapProceed bool `json:"squadron_claim_overlap_proceed,omitempty" toml:"squadron_claim_overlap_proceed,omitzero"`
	// SquadronStopWithoutAsking is the remembered answer to the one
	// confirmation of `squadron stop --all`.
	SquadronStopWithoutAsking bool `json:"squadron_stop_without_asking,omitempty" toml:"squadron_stop_without_asking,omitzero"`
	// CLIAutoUpdateAgents is an exact comma-separated subset of maintenance
	// target IDs. Empty means all eligible targets only when CLIAutoUpdate is
	// true; it never enables maintenance by itself. Per-target manager/activity
	// admission still decides eligibility, not this preference's membership.
	CLIAutoUpdateAgents string `json:"cli_auto_update_agents,omitempty" toml:"cli_auto_update_agents,omitempty"`

	// UsageRefreshInterval is how stale the cached % may get before an
	// opportunistic refresh is due (a Go duration like "5m", "15m", "90m").
	// Empty = the built-in default.
	//
	// WHY IT IS TUNABLE, with the measurement that justifies it: the probe is
	// ONE haiku turn of 3 input + 4 output tokens, measured at $0.00057 warm /
	// $0.0023 cold on 2026-09-15 -- the spend is the cached system prompt, not
	// the prompt we send. So a 5-minute poll is ~$0.16/day and a 15-minute poll
	// ~$0.06/day. That is cheap enough to choose by how fresh you want the
	// number rather than by what you can afford, which the PTY probe never was.
	//
	// It is NOT free, and it spends a sliver of the very quota it measures, so
	// it stays gated on staleness + a cooldown and OFF unless asked for.
	UsageRefreshInterval string `json:"usage_refresh_interval,omitempty" toml:"usage_refresh_interval,omitempty"`

	// SnoozeDuration is the default `commandem snooze` duration used when no
	// --for is given (a Go duration string like "24h", "4h", "30m"). Empty =
	// the built-in 24h, so an absent key is exactly today's behavior. An
	// explicit --for always wins. Parity with the other per-invocation defaults.
	SnoozeDuration string `json:"snooze_duration,omitempty" toml:"snooze_duration,omitempty"`

	// Agent is the GLOBAL default coding agent ("claude" | "codex" | "gemini" |
	// ...), the fleet-wide fallback for `open`/`chat` when neither an --agent
	// flag nor a project's commandem.toml `agent` field is set. Parity with the
	// per-invocation model/mode/effort defaults; the resolution order is
	// flag > project agent > THIS > the built-in default (claude). Empty = the
	// built-in default, so an absent key is exactly today's behavior. An unknown
	// value falls back to the built-in default rather than erroring (a global
	// pref must never wedge every dispatch). See agentcli.ResolveWithDefault.
	Agent string `json:"agent,omitempty" toml:"agent,omitempty"`

	// PrivacyOwnerMessages is how the Data Use Gate treats personal data in the
	// owner's OWN chat messages: label (default; admit and label), ask
	// (acknowledge once per matched value) or block. PrivacyOwnerMessagesProjects
	// overrides it per project name; both live outside the [privacy] table, whose
	// reader rejects unknown keys. Credentials, unattended runs, strict and
	// incognito modes and confidential/restricted projects ignore both.
	PrivacyOwnerMessages         string            `json:"privacy_owner_messages,omitempty" toml:"privacy_owner_messages,omitempty"`
	PrivacyOwnerMessagesProjects map[string]string `json:"privacy_owner_messages_projects,omitempty" toml:"privacy_owner_messages_projects,omitempty"`
	// PrivacyOtherMessages is the same rule for text the owner did not write
	// (relayed, automatic, agent, unknown) and for every unattended run.
	// Default label: logged on a receipt, not refused (owner decision
	// 2026-11-13). ask and block are the opt-in stricter choices.
	PrivacyOtherMessages         string            `json:"privacy_other_messages,omitempty" toml:"privacy_other_messages,omitempty"`
	PrivacyOtherMessagesProjects map[string]string `json:"privacy_other_messages_projects,omitempty" toml:"privacy_other_messages_projects,omitempty"`

	// AgentFormat is the encoding a NEW agent definition
	// (.commandem/agents/<slug>.{toml,yaml,json}) is written in when nothing
	// more specific picks one (an explicit --format flag always wins). Empty
	// means the built-in default, "toml" -- commandem's own house format, so
	// an absent key is exactly today's behavior. This governs CREATION only:
	// editing an existing definition always writes back in that file's own
	// source encoding regardless of this pref (internal/agentdef's
	// format-preserving edit never converts). See agentdef.ParseFormatName.
	AgentFormat string `json:"agent_format,omitempty" toml:"agent_format,omitempty"`

	// CodexServiceTier is the default Codex service tier ("default" or
	// "priority") passed to Codex launches as service_tier. Empty leaves the
	// vendor config alone. A per-account override (internal/codextier) wins.
	CodexServiceTier string `json:"codex_service_tier,omitempty" toml:"codex_service_tier,omitempty"`

	// TeamBriefs says whether a template launch sends each worker its Orders
	// (the fixed handoff brief): "on" (send), "preview" (show in the launch
	// preview, send nothing) or "off". Empty means the built-in default, "on"
	// (owner decision 2026-11-26), so an absent key is the default.
	TeamBriefs string `json:"team_briefs,omitempty" toml:"team_briefs,omitempty"`

	// Hooks is the GLOBAL `[hooks]` table: the standing on/off posture for the
	// distributed enforcement hooks, applied fleet-wide unless a project's own
	// [hooks] table overrides a given hook. Each field is a *bool so ABSENT
	// (nil) = "use the built-in enabled default" -- an absent [hooks] table is
	// exactly today's behavior. Hand-editable in settings.toml; `prefs` does
	// not write nested tables (scalar keys only), so toggle these by hand or
	// via a project manifest.
	Hooks HooksPref `json:"hooks,omitempty" toml:"hooks,omitempty"`

	// Limits is the fleet-wide quota-exhaustion policy. Project manifests and
	// per-dispatch flags may override it; the effective rule is frozen on a run
	// before provider execution.
	Limits LimitsConfig `json:"limits,omitempty" toml:"limits,omitempty"`

	// RecallScope is the GLOBAL default for how far cross-project memory
	// recall reaches (D10, 2026-10-15 owner decision: "make fleet-wide
	// recall a preference"): "fleet" (every project, the long-standing
	// default and the moat), "project" (the caller's own project only),
	// "project+general" (the caller's own project plus untagged lessons),
	// "theater" (every project sharing a cross-project THEATER with the
	// caller's own project -- theater synergy #4, 2026-10-29), or an
	// explicit "theater:<name>" naming one theater directly. Empty means the
	// built-in default, "fleet" -- so an absent key is exactly today's
	// behavior. Precedence (highest first): an explicit per-call override
	// (`recall --scope`) > an agent definition's own declared project scope
	// (the `commandem mcp --projects` allowlist a compiled
	// `[[mcp_servers]].projects` entry arms) > this preference.
	// See internal/memory.Scope / internal/memory.ParseScopeValue and
	// CLAUDE.md's "How commandem recall scope works".
	RecallScope string `json:"recall_scope,omitempty" toml:"recall_scope,omitempty"`

	// ScreenshotSources selects which detectors `commandem screenshots`
	// uses: "folder+spotlight" (default), "folder", "spotlight", or "off"
	// (watching disabled). An
	// unknown value degrades to the default at read time. See
	// docs/screenshot-detection.md.
	ScreenshotSources string `json:"screenshot_sources,omitempty" toml:"screenshot_sources,omitempty"`

	// AttentionExcludeTags is the fleet-wide list of project tags excluded
	// from the attention bucket (owner, 2026-10-20: "exclude research-fixture
	// projects from attention too" -- p1-demo carries the `research-fixture`
	// tag so the Swift SIDEBAR hides its row, but that hide is display-only
	// and the Go attention policy never saw it, so a raw traceback in its
	// Error field still landed in `status --json`'s attention_projects).
	//
	// TRI-STATE, matched to BurntSushi/toml's own nil-vs-empty-slice decode
	// behavior (confirmed: an absent key decodes to a nil slice; an explicit
	// `= []` decodes to a non-nil, zero-length slice):
	//   - nil (the key is absent from settings.toml, the common case) ->
	//     AttentionExcludeTagsOrDefault returns AttentionExcludeTagsDefault
	//     (["research-fixture"]).
	//   - a non-nil EMPTY slice (the owner wrote `attention_exclude_tags = []`,
	//     or ran `commandem prefs attention_exclude_tags ""`) -> an EXPLICIT
	//     "exclude nothing", honored as-is, never silently backfilled with
	//     the default.
	//   - a non-nil, non-empty slice -> the exact configured list.
	//
	// A project's manifest `[attention] exclude_tags` overrides this list
	// ENTIRELY for that one project (not a merge), the same "project wins
	// outright" layering `forge` uses -- see registry.AttentionExcludeTagsFor.
	// No `omitempty` on the json tag (unlike every sibling string pref above):
	// json's omitempty drops a non-nil empty slice exactly like a nil one,
	// which would make `prefs --json` render an explicit "exclude nothing" as
	// indistinguishable from "unset" on the wire (`null` vs `[]` is the
	// distinction worth keeping). This is a NEW key, so omitting `omitempty`
	// here carries no back-compat cost.
	AttentionExcludeTags []string `json:"attention_exclude_tags" toml:"attention_exclude_tags,omitempty"`
}

// LimitsConfig is shared by settings.toml and project manifests. Empty fields
// mean "inherit". Notify is a pointer so explicit false remains distinguishable
// from an absent value during field-by-field precedence resolution.
type LimitsConfig struct {
	OnExhausted string            `json:"on_exhausted,omitempty" toml:"on_exhausted,omitempty"`
	WaitMax     string            `json:"wait_max,omitempty" toml:"wait_max,omitempty"`
	Failover    []string          `json:"failover,omitempty" toml:"failover,omitempty"`
	Then        string            `json:"then,omitempty" toml:"then,omitempty"`
	Notify      *bool             `json:"notify,omitempty" toml:"notify,omitempty"`
	Windows     map[string]string `json:"windows,omitempty" toml:"windows,omitempty"`
	Near        NearLimitsConfig  `json:"near,omitempty" toml:"near,omitempty"`
	Handback    HandbackConfig    `json:"handback,omitempty" toml:"handback,omitempty"`
}

// NearLimitsConfig governs a warning observed before a provider refuses a
// turn. Zero values inherit; resolution is field-by-field like exhaustion.
type NearLimitsConfig struct {
	Action                string         `json:"action,omitempty" toml:"action,omitempty"`
	MaxSignalAge          string         `json:"max_signal_age,omitempty" toml:"max_signal_age,omitempty"`
	DestinationMaxUsedPct int            `json:"destination_max_used_pct,omitempty" toml:"destination_max_used_pct,omitempty"`
	Thresholds            map[string]int `json:"thresholds,omitempty" toml:"thresholds,omitempty"`
}

// HandbackConfig controls whether a reset makes a reverse relay visible. A
// reset is eligibility only; fresh headroom and a new context review remain
// mandatory before any return.
type HandbackConfig struct {
	Mode         string `json:"mode,omitempty" toml:"mode,omitempty"`
	MaxSignalAge string `json:"max_signal_age,omitempty" toml:"max_signal_age,omitempty"`
}

// HooksPref mirrors registry.HooksConfig for the GLOBAL settings.toml `[hooks]`
// table. Duplicated (not imported) because internal/registry imports
// internal/support, so support must not depend on registry. A nil *bool means
// "unset" -- the effective-posture resolver (internal/health) falls through to
// the built-in enabled default.
type HooksPref struct {
	RoadmapPushBinding *bool `json:"roadmap_push_binding,omitempty" toml:"roadmap_push_binding"`
	MemoryCaptureHook  *bool `json:"memory_capture_hook,omitempty" toml:"memory_capture_hook"`
	TicketStampHook    *bool `json:"ticket_stamp_hook,omitempty" toml:"ticket_stamp_hook"`
}

// DefaultAgentName is the built-in name of the fleet orchestration agent when
// AgentName is unset. The fleet orchestrator is the Admiral (owner decision
// 2026-12-03; it was Commander, which merged into the Admiral): the identity that
// speaks in the UI IS the orchestrator subagent (.claude/agents/admiral.md), not a
// display-name over a separately named agent. It ties to the command-robot mascot.
// Only the value used when NOTHING is saved changed: a saved agent_name, including
// "Commander", is read as saved and never rewritten.
const DefaultAgentName = "Admiral"

// MaxAgentNameLen bounds the display name (it is chrome, not prose).
const MaxAgentNameLen = 40

// AgentNameOr returns the configured AgentName, or DefaultAgentName when unset.
func (p Preferences) AgentNameOr() string {
	if n := strings.TrimSpace(p.AgentName); n != "" {
		return n
	}
	return DefaultAgentName
}

// SettingsPath returns the absolute path to settings.toml.
func SettingsPath() string {
	return Path("settings.toml")
}

// legacyPrefsPath is the pre-TOML JSON file. Read once for migration.
func legacyPrefsPath() string {
	return Path("preferences.json")
}

// settingsHeader is prepended to every programmatic write so the file always
// points the reader at how to edit it. Hand-edits (via `--edit` or the in-app
// editor) write the literal buffer and keep any comments the user added; only
// `commandem prefs <key> <value>` re-encodes canonically.
const settingsHeader = "# commandem settings -- edit by hand or via `commandem prefs <key> <value>`.\n" +
	"# Run `commandem prefs` to list keys, `commandem prefs --edit` to open this file.\n\n"

// LoadPreferences reads settings.toml. A missing file returns a zero-value
// Preferences (every field empty, meaning "use the hardcoded default"). If
// settings.toml is absent but the legacy preferences.json exists, it is
// migrated once (read, re-written as TOML) and returned. A parse error is
// returned so the caller can decide whether to surface it or degrade.
func LoadPreferences() (Preferences, error) {
	var p Preferences
	path := SettingsPath()
	if path == "" {
		return p, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// One-time migration from the legacy JSON file, if present.
			if mp, ok := loadLegacyJSON(); ok {
				_ = SavePreferences(mp) // best-effort; the values still return
				return mp, nil
			}
			return p, nil
		}
		return p, fmt.Errorf("read settings: %w", err)
	}
	if err := toml.Unmarshal(data, &p); err != nil {
		return p, fmt.Errorf("parse settings: %w", err)
	}
	return p, nil
}

// LoadPreferencesReadOnly is LoadPreferences without the one-time legacy
// migration write, for read-only surfaces (a launch preview writes nothing).
// A legacy preferences.json still supplies the values.
func LoadPreferencesReadOnly() (Preferences, error) {
	var p Preferences
	path := SettingsPath()
	if path == "" {
		return p, nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if mp, ok := loadLegacyJSON(); ok {
				return mp, nil
			}
			return p, nil
		}
		return p, fmt.Errorf("read settings: %w", err)
	}
	if err := toml.Unmarshal(data, &p); err != nil {
		return p, fmt.Errorf("parse settings: %w", err)
	}
	return p, nil
}

// loadLegacyJSON reads the pre-TOML preferences.json for a one-time migration.
// Returns ok=false if the file is missing or unparseable (migration is skipped,
// not fatal).
func loadLegacyJSON() (Preferences, bool) {
	var p Preferences
	path := legacyPrefsPath()
	if path == "" {
		return p, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return p, false
	}
	if json.Unmarshal(data, &p) != nil {
		return p, false
	}
	return p, true
}

// ValidModeNames lists the claude --permission-mode values commandem
// recognizes, used for validation in SavePreferences and the prefs
// verb. Duplicated from internal/agents to avoid a dependency cycle
// (support is imported by agents, not the reverse). The duplication
// DRIFTED once (this set lacked "auto" while --mode accepted it, so
// `prefs default_mode auto` was rejected); TestPrefsModeNamesLockstep
// in internal/agents now pins the two sets equal.
var ValidModeNames = map[string]bool{
	"plan":              true,
	"acceptEdits":       true,
	"dontAsk":           true,
	"auto":              true,
	"bypassPermissions": true,
	"default":           true,
}

// CurrentPrefsSchemaVersion is the settings.toml schema this binary understands.
// Bump ONLY on a breaking change (a renamed/repurposed key); adding an optional
// key is additive and does NOT bump -- see the contract-resilience doctrine in
// CLAUDE.md. The version exists so a write-back can enforce a CEILING: an older
// binary refuses to rewrite a file a newer one wrote, rather than silently
// downgrading it.
const CurrentPrefsSchemaVersion = 1

// MaxFanoutLimit is the largest saved worker-pool ceiling. The runtime's
// independent hard cap must remain aligned with this preference limit.
const MaxFanoutLimit = 16

// LaneLiveMinutesLimit is the largest supported lane activity window.
const LaneLiveMinutesLimit = 1440

// IdleLaneMinutesLimit is the largest supported idle-lane wake threshold.
const IdleLaneMinutesLimit = 1440

// ErrPrefsFromNewerBinary is returned when settings.toml declares a schema newer
// than this binary understands. We refuse the write instead of clobbering it.
var ErrPrefsFromNewerBinary = errors.New("settings.toml was written by a newer commandem; refusing to rewrite it (run `commandem update`)")

// DirectiveSyncDefault is "ask": a directive change always raises one
// confirm-before-apply notification unless the owner explicitly opts into
// "auto" (apply immediately, log an activity event) or "off" (do nothing;
// manual `commandem brief --apply` still works).
const DirectiveSyncDefault = "ask"

// DirectiveSyncOrDefault resolves the directive_sync preference, defaulting
// unset/blank to DirectiveSyncDefault -- the same OrDefault shape
// internal/registry.ForgeOrDefault uses for the `forge` preference.
func DirectiveSyncOrDefault(raw string) string {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return DirectiveSyncDefault
	}
	return v
}

// InterruptsDefault is "approvals": only pending approvals interrupt.
const InterruptsDefault = "approvals"

// InterruptsOrDefault resolves the interrupts preference.
func InterruptsOrDefault(raw string) string {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return InterruptsDefault
	}
	return v
}

// InterruptsAll reports whether every notification kind may interrupt.
func InterruptsAll(raw string) bool { return InterruptsOrDefault(raw) == "all" }

// ValidRecallScopes duplicates internal/memory's Scope vocabulary as plain
// strings. internal/memory already depends on internal/store +
// internal/support (support.Path), so support importing memory back would
// cycle -- the same reason HooksPref above is a duplicate of
// internal/registry.HooksConfig rather than an import. Kept small (4
// literals) and pinned in lockstep with memory.Scopes() by
// cmd/commandem's TestRecallScopePrefsLockstep, the same discipline
// ValidModeNames documents for its own drift history.
//
// "theater" is the bare Scope literal only -- an explicit NAMED theater
// ("theater:web-presence") is not itself one of memory.Scopes()'s four
// values (ParseScopeValue resolves it to ScopeTheater plus a separate name),
// so it is validated by ValidRecallScopeValue below, not by membership in
// this map.
var ValidRecallScopes = map[string]bool{
	"fleet":           true,
	"project":         true,
	"project+general": true,
	"theater":         true,
}

// ValidRecallScopeValue reports whether raw is an acceptable recall_scope
// preference value: one of ValidRecallScopes' bare literals, or an explicit
// named theater ("theater:<name>", any non-empty name after the colon --
// the name itself is resolved against the real registry at call time by
// resolveRecallScope, which degrades an unknown/unresolvable theater to
// fleet rather than erroring, since a PREFERENCE value must never hard-fail
// recall; see cmd/commandem's resolveRecallScope). Case-insensitive on the
// "theater:" prefix, matching ValidRecallScopes' own lowercased keys.
func ValidRecallScopeValue(raw string) bool {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" || ValidRecallScopes[v] {
		return true
	}
	const prefix = "theater:"
	return strings.HasPrefix(v, prefix) && strings.TrimSpace(v[len(prefix):]) != ""
}

// AttentionExcludeTagsDefault is the tag list excluded from the attention
// bucket when attention_exclude_tags is UNSET (nil) in settings.toml. The
// literal "research-fixture" mirrors the Swift sidebar's fixture tag
// (menubar/Sources/CommandemMenuBar/SidebarTree.swift's fixtureTag constant,
// line ~85) -- both name research-harness/demo-fixture projects a power user
// never wants surfaced as needing attention. The two are NOT wired through a
// shared contract (contract/vocab.json covers closed WIRE ENUMS shared
// bidirectionally with a Swift-side lockstep test; this is a single default
// literal, not an enum set, and this workbench's scope is Go-only -- see
// TestAttentionExcludeTagsDefaultMirrorsSidebarFixtureTag), so a rename on
// either side needs its own test updated by hand; this comment + that test
// are the tripwire.
var AttentionExcludeTagsDefault = []string{"research-fixture"}

// AttentionExcludeTagsOrDefault resolves the attention_exclude_tags
// preference's tri-state (see the field's doc comment): nil (absent from
// settings.toml) applies AttentionExcludeTagsDefault; a non-nil slice --
// empty or not -- is honored EXACTLY as configured, including an explicit
// empty list disabling the exclusion entirely. Never returns nil (an absent
// preference always resolves to a concrete, non-nil list).
func AttentionExcludeTagsOrDefault(raw []string) []string {
	if raw == nil {
		return AttentionExcludeTagsDefault
	}
	return raw
}

// RecallScopeDefault is "fleet": the long-standing cross-project recall
// behavior, kept as the default when `recall_scope` is unset (D10,
// 2026-10-15) -- an absent key is exactly today's behavior.
const RecallScopeDefault = "fleet"

// RecallScopeOrDefault resolves the recall_scope preference, defaulting
// unset/blank to RecallScopeDefault -- the same OrDefault shape
// DirectiveSyncOrDefault / internal/registry.ForgeOrDefault use.
func RecallScopeOrDefault(raw string) string {
	v := strings.ToLower(strings.TrimSpace(raw))
	if v == "" {
		return RecallScopeDefault
	}
	return v
}

// ScreenshotSourcesDefault is the union of both detectors.
const ScreenshotSourcesDefault = "folder+spotlight"

// ScreenshotSourcesOrDefault resolves screenshot_sources; blank or an
// unknown (hand-edited) value degrades to the default rather than failing.
func ScreenshotSourcesOrDefault(raw string) string {
	switch v := strings.ToLower(strings.TrimSpace(raw)); v {
	case "folder", "spotlight", "folder+spotlight", "off":
		return v
	}
	return ScreenshotSourcesDefault
}

// validatePreferences rejects a Preferences value whose fields don't meet
// their documented contract (a bad duration, an out-of-range int, a
// multi-line display name that would corrupt a TOML line edit, ...).
//
// Extracted from SavePreferences (2026-10-13, an audit finding): until this
// fix, these checks lived ONLY inline at the top of SavePreferences, so when
// the 297c172d lost-update-race fix added MutatePreferences -- which calls
// savePreferencesLocked DIRECTLY, never SavePreferences -- every prefs write
// routed through it (every prefsSet/prefsClear in cmd/commandem/prefs.go,
// plus roles/limits/model) silently stopped being validated.
// `commandem prefs snooze_duration banana` (or a negative duration, or an
// agent_name containing a newline -- the exact case the comment below warns
// about) persisted uncaught. Both SavePreferences and MutatePreferences now
// call this, so there is one validation path regardless of which write
// route a caller takes.
func validatePreferences(p Preferences) error {
	if _, err := ParseCLIAutoUpdateAgents(p.CLIAutoUpdateAgents); err != nil {
		return err
	}
	if p.RolesSuperFloor != "" && p.RolesSuperFloor != "hard" && p.RolesSuperFloor != "moderate" && p.RolesSuperFloor != "off" {
		return fmt.Errorf("roles.super_floor must be hard|moderate|off")
	}
	if p.RolesEnforceEdits != "" && p.RolesEnforceEdits != "off" && p.RolesEnforceEdits != "delegate" {
		return fmt.Errorf("roles.enforce_edits must be off|delegate")
	}
	if p.RolesReadCapLines < 0 {
		return fmt.Errorf("roles.read_cap_lines must be non-negative")
	}
	if p.RolesDemotionMode != "" && p.RolesDemotionMode != "ask" && p.RolesDemotionMode != "auto" && p.RolesDemotionMode != "never" {
		return fmt.Errorf("roles.demotion_mode must be ask|auto|never")
	}
	if p.RolesDemotionCountdownSeconds != 0 && (p.RolesDemotionCountdownSeconds < 3 || p.RolesDemotionCountdownSeconds > 30) {
		return fmt.Errorf("roles.demotion_countdown_seconds must be between 3 and 30, or 0 to leave it at the built-in default (8)")
	}
	if p.PlanHumanHoursWeek < 0 || p.PlanHumanHoursWeek > 168 {
		return fmt.Errorf("plan_human_hours_week must be between 1 and 168, or 0 to leave it unknown")
	}
	if p.MaxFanout < 0 || p.MaxFanout > MaxFanoutLimit {
		return fmt.Errorf("max_fanout must be between 1 and %d, or 0 to inherit the built-in ceiling", MaxFanoutLimit)
	}
	if p.LaneLiveMinutes < 0 || p.LaneLiveMinutes > LaneLiveMinutesLimit {
		return fmt.Errorf("lane_live_minutes must be between 1 and %d, or 0 to use the built-in default", LaneLiveMinutesLimit)
	}
	if p.IdleLaneMinutes < 0 || p.IdleLaneMinutes > IdleLaneMinutesLimit {
		return fmt.Errorf("idle_lane_minutes must be a whole number of minutes between 1 and %d, or 0 to use the built-in default", IdleLaneMinutesLimit)
	}
	if err := ValidateHomeWidgets(p.HomeWidgets); err != nil {
		return err
	}
	switch p.RoadmapDesign {
	case "", "off", "auto", "approve":
	default:
		return fmt.Errorf("invalid roadmap_design %q (want off|auto|approve)", p.RoadmapDesign)
	}

	if p.DefaultMode != "" && !ValidModeNames[p.DefaultMode] {
		return fmt.Errorf("invalid default_mode %q", p.DefaultMode)
	}
	if p.ChatResumePick != "" &&
		p.ChatResumePick != "commandem" && p.ChatResumePick != "recent" {
		return fmt.Errorf("invalid chat_resume_pick %q (want \"commandem\" or \"recent\")", p.ChatResumePick)
	}
	for key, raw := range map[string]string{"recipe_registry": p.RecipeRegistry, "mcp_registry_url": p.MCPRegistryURL} {
		if err := ValidateRegistryURL(raw); err != nil {
			return fmt.Errorf("invalid %s: %w", key, err)
		}
	}
	if strings.ContainsAny(p.GitHubClientID, " \t\r\n") {
		return fmt.Errorf("invalid github_client_id (no whitespace)")
	}
	if p.PluginMaxFailures < 0 {
		return fmt.Errorf("plugin_max_failures must be positive, or zero to inherit the default")
	}
	if p.CarryOverMode != "" && !ValidCarryOverMode(p.CarryOverMode) {
		return fmt.Errorf("invalid carry_over_mode %q (want %s)", p.CarryOverMode, strings.Join(CarryOverModes, "|"))
	}
	if p.CarryOverLimit < 0 {
		return fmt.Errorf("invalid carry_over_limit %d (want a positive message count)", p.CarryOverLimit)
	}
	for _, c := range []struct {
		key string
		v   int
	}{{"compact_boundary_tokens", p.CompactBoundaryTokens}, {"compact_ceiling_tokens", p.CompactCeilingTokens}, {"compact_idle_minutes", p.CompactIdleMinutes}} {
		if c.v < 0 {
			return fmt.Errorf("invalid %s %d (want a positive number)", c.key, c.v)
		}
	}
	if p.FocusWindow != "" {
		if d, err := time.ParseDuration(p.FocusWindow); err != nil || d <= 0 {
			return fmt.Errorf("invalid focus_window %q (want a positive Go duration like 45m or 2h)", p.FocusWindow)
		}
	}
	if p.RoadmapSyncPollInterval != "" {
		if d, err := time.ParseDuration(p.RoadmapSyncPollInterval); err != nil || d <= 0 {
			return fmt.Errorf("invalid roadmap_sync_poll_interval %q (want a positive Go duration like 45m or 1h)", p.RoadmapSyncPollInterval)
		}
	}
	if p.PromoteWindowDefault != "" {
		if d, err := time.ParseDuration(p.PromoteWindowDefault); err != nil || d <= 0 {
			return fmt.Errorf("invalid promote_window_default %q (want a positive Go duration like 24h or 48h)", p.PromoteWindowDefault)
		}
	}
	if p.SnoozeDuration != "" {
		if d, err := time.ParseDuration(p.SnoozeDuration); err != nil || d <= 0 {
			return fmt.Errorf("invalid snooze_duration %q (want a positive Go duration like 24h or 4h)", p.SnoozeDuration)
		}
	}
	if err := ValidateSecretRef("slack_webhook_url", p.SlackWebhookURL); err != nil {
		return err
	}
	if id := p.LinearTeamID; id != "" && strings.ContainsAny(id, " \t\r\n\"'") {
		return fmt.Errorf("invalid linear_team_id (must be a single token: no whitespace or quotes)")
	}
	if f := strings.ToLower(strings.TrimSpace(p.Forge)); f != "" && f != "github" && f != "none" {
		return fmt.Errorf("invalid forge %q (want \"github\" or \"none\")", p.Forge)
	}
	if v := p.PrivacyOwnerMessages; v != "" && !ValidPrivacyOwnerMessages[v] {
		return fmt.Errorf("invalid privacy_owner_messages %q (want \"label\", \"ask\" or \"block\")", v)
	}
	for name, v := range p.PrivacyOwnerMessagesProjects {
		if !ValidPrivacyOwnerMessages[v] || strings.TrimSpace(name) == "" {
			return fmt.Errorf("invalid privacy_owner_messages_projects entry %q = %q", name, v)
		}
	}
	if v := p.PrivacyOtherMessages; v != "" && !ValidPrivacyOwnerMessages[v] {
		return fmt.Errorf("invalid privacy_other_messages %q (want \"label\", \"ask\" or \"block\")", v)
	}
	for name, v := range p.PrivacyOtherMessagesProjects {
		if !ValidPrivacyOwnerMessages[v] || strings.TrimSpace(name) == "" {
			return fmt.Errorf("invalid privacy_other_messages_projects entry %q = %q", name, v)
		}
	}
	if v := p.TeamBriefs; v != "" && v != "on" && v != "preview" && v != "off" {
		return fmt.Errorf("invalid team_briefs %q (want \"on\", \"preview\" or \"off\")", v)
	}
	if f := p.AgentFormat; f != "" && f != "toml" && f != "yaml" && f != "json" {
		return fmt.Errorf("invalid agent_format %q (want \"toml\", \"yaml\" or \"json\")", p.AgentFormat)
	}
	if v := p.CodexServiceTier; v != "" && v != "default" && v != "priority" {
		return fmt.Errorf("invalid codex_service_tier %q (want \"default\" or \"priority\")", v)
	}
	if d := strings.ToLower(strings.TrimSpace(p.DirectiveSync)); d != "" && d != "ask" && d != "auto" && d != "off" {
		return fmt.Errorf("invalid directive_sync %q (want \"ask\", \"auto\", or \"off\")", p.DirectiveSync)
	}
	if v := strings.ToLower(strings.TrimSpace(p.Interrupts)); v != "" && v != "approvals" && v != "all" {
		return fmt.Errorf("invalid interrupts %q (want \"approvals\" or \"all\")", p.Interrupts)
	}
	if !ValidRecallScopeValue(p.RecallScope) {
		return fmt.Errorf("invalid recall_scope %q (want \"fleet\", \"project\", \"project+general\", \"theater\", or \"theater:<name>\")", p.RecallScope)
	}
	if v := strings.ToLower(strings.TrimSpace(p.ScreenshotSources)); v != "" && ScreenshotSourcesOrDefault(v) != v {
		return fmt.Errorf("invalid screenshot_sources %q (want \"folder+spotlight\", \"folder\", \"spotlight\", or \"off\")", p.ScreenshotSources)
	}
	for _, t := range p.AttentionExcludeTags {
		if strings.TrimSpace(t) == "" {
			return fmt.Errorf("invalid attention_exclude_tags: entries must be non-empty " +
				"(write attention_exclude_tags = [] to disable exclusion, not a list containing an empty string)")
		}
	}
	if n := strings.TrimSpace(p.AgentName); n != "" {
		// A display name only: single line, bounded. Reject control chars (a
		// newline would corrupt the TOML line edit) and an over-long value.
		if strings.ContainsAny(n, "\n\r\t") {
			return fmt.Errorf("invalid agent_name (must be a single line)")
		}
		if len([]rune(n)) > MaxAgentNameLen {
			return fmt.Errorf("invalid agent_name (max %d characters)", MaxAgentNameLen)
		}
	}
	return nil
}

// SavePreferences validates and writes settings.toml atomically, editing ONLY
// the keys that actually changed.
//
// It used to do a canonical struct re-encode, which was a silent data-loss
// machine in three separate ways, all of them real:
//
//  1. It DESTROYED the user's comments -- in the one file we advertise as
//     hand-editable, whose entire reason for being TOML instead of JSON is that
//     it takes comments. Write a note next to a setting, toggle anything in the
//     app, and the note was gone.
//  2. It STRIPPED any key the writing binary's struct didn't know. So an older
//     binary doing a read-modify-write quietly ate a newer binary's fields. This
//     is not theoretical: it ate a saved local-model choice.
//  3. It reordered keys, so every write produced a noisy diff in a file people
//     hand-edit and might keep in version control.
//
// The surgical line-edit (internal/tomledit) fixes all three at once: unknown
// keys, comments, blank lines and ordering are preserved byte-for-byte, because
// we never touch the lines we didn't mean to change. The schema ceiling is the
// belt-and-braces guard for a genuinely breaking future change.
func SavePreferences(p Preferences) error {
	if err := validatePreferences(p); err != nil {
		return err
	}
	path := SettingsPath()
	if path == "" {
		return errors.New("could not determine settings path")
	}

	// The entire read-modify-write cycle below (read current file -> diff
	// against the desired struct -> tomledit surgical line-edit -> write tmp
	// -> rename) runs under a cross-process advisory lock on path+".lck".
	// Without it, two concurrent SavePreferences calls race: whichever
	// process's rename lands LAST wins outright, silently discarding the
	// other's change even though both calls succeeded (see withPrefsLock's
	// doc comment for the reproduced incident).
	return withPrefsLock(path, func() error {
		return savePreferencesLocked(path, p)
	})
}

// savePreferencesLocked performs SavePreferences's on-disk read-modify-write.
// Callers must hold withPrefsLock(path, ...) around this call.
func savePreferencesLocked(path string, p Preferences) error {
	if err := guardTestSettingsWrite(); err != nil {
		return err
	}
	raw, rerr := os.ReadFile(path)
	if rerr != nil && !errors.Is(rerr, os.ErrNotExist) {
		return fmt.Errorf("read settings: %w", rerr)
	}

	// Decode the CURRENT on-disk values from the bytes we just read -- do NOT call
	// LoadPreferences here. Its missing-file branch performs the legacy JSON
	// migration by calling back into SavePreferences, so doing so would make the
	// two mutually recursive and blow the stack. (It did; the tests caught it.)
	var cur Preferences
	var currentMetadata toml.MetaData
	if len(raw) > 0 {
		// Best-effort, as before; metadata distinguishes a root key from a
		// lookalike line inside an opaque multiline string.
		currentMetadata, _ = toml.Decode(string(raw), &cur)
	}

	// Ceiling: never downgrade a file a newer binary wrote.
	if cur.SchemaVersion > CurrentPrefsSchemaVersion {
		return fmt.Errorf("%w (file schema %d > %d)", ErrPrefsFromNewerBinary,
			cur.SchemaVersion, CurrentPrefsSchemaVersion)
	}

	if len(raw) == 0 {
		raw = []byte(settingsHeader)
	}
	lines := strings.Split(string(raw), "\n")

	setStr := func(key, want, have string) {
		if want == have {
			return
		}
		if strings.TrimSpace(want) == "" {
			lines = tomledit.RemoveKey(lines, key)
			return
		}
		lines = tomledit.SetKey(lines, key, tomledit.EncString(want))
	}
	setInt := func(key string, want, have int) {
		if want == have {
			return
		}
		if want == 0 {
			lines = tomledit.RemoveKey(lines, key)
			return
		}
		lines = tomledit.SetKey(lines, key, tomledit.EncInt(want))
	}

	setInt("schema_version", CurrentPrefsSchemaVersion, cur.SchemaVersion)
	setStr("default_mode", p.DefaultMode, cur.DefaultMode)
	setInt("worker_mem_limit_mb", p.WorkerMemLimitMB, cur.WorkerMemLimitMB)
	setInt("attention_decay_hours", p.AttentionDecayHours, cur.AttentionDecayHours)
	setInt("build_slots", p.BuildSlots, cur.BuildSlots)
	setInt("build_slot_min_cpu_idle_percent", p.BuildSlotMinCPUIdlePercent, cur.BuildSlotMinCPUIdlePercent)
	setInt("workbench_pool_size", p.WorkbenchPoolSize, cur.WorkbenchPoolSize)
	setInt("squadron_stale_minutes", p.SquadronStaleMinutes, cur.SquadronStaleMinutes)
	if p.LaneLiveMinutes == 0 {
		if currentMetadata.IsDefined("lane_live_minutes") {
			lines = tomledit.RemoveKey(lines, "lane_live_minutes")
		}
	} else {
		setInt("lane_live_minutes", p.LaneLiveMinutes, cur.LaneLiveMinutes)
	}
	if p.IdleLaneMinutes == 0 {
		if currentMetadata.IsDefined("idle_lane_minutes") {
			lines = tomledit.RemoveKey(lines, "idle_lane_minutes")
		}
	} else {
		setInt("idle_lane_minutes", p.IdleLaneMinutes, cur.IdleLaneMinutes)
	}
	// Clearing must also remove a hand-written zero; setInt skips equal values.
	if p.MaxFanout == 0 {
		if currentMetadata.IsDefined("max_fanout") {
			lines = tomledit.RemoveKey(lines, "max_fanout")
		}
	} else {
		setInt("max_fanout", p.MaxFanout, cur.MaxFanout)
	}
	setInt("plan_human_hours_week", p.PlanHumanHoursWeek, cur.PlanHumanHoursWeek)
	setStr("focus_window", p.FocusWindow, cur.FocusWindow)
	setStr("roadmap_sync_poll_interval", p.RoadmapSyncPollInterval, cur.RoadmapSyncPollInterval)
	setStr("promote_window_default", p.PromoteWindowDefault, cur.PromoteWindowDefault)
	setStr("home_widgets", p.HomeWidgets, cur.HomeWidgets)
	setStr("chat_resume_pick", p.ChatResumePick, cur.ChatResumePick)
	setStr("recipe_registry", p.RecipeRegistry, cur.RecipeRegistry)
	setStr("mcp_registry_url", p.MCPRegistryURL, cur.MCPRegistryURL)
	setStr("github_client_id", p.GitHubClientID, cur.GitHubClientID)
	setInt("plugin_max_failures", p.PluginMaxFailures, cur.PluginMaxFailures)
	setStr("carry_over_mode", p.CarryOverMode, cur.CarryOverMode)
	setInt("carry_over_limit", p.CarryOverLimit, cur.CarryOverLimit)
	setInt("compact_boundary_tokens", p.CompactBoundaryTokens, cur.CompactBoundaryTokens)
	setInt("compact_ceiling_tokens", p.CompactCeilingTokens, cur.CompactCeilingTokens)
	setInt("compact_idle_minutes", p.CompactIdleMinutes, cur.CompactIdleMinutes)
	setStr("ntfy_topic", p.NtfyTopic, cur.NtfyTopic)
	setStr("slack_webhook_url", p.SlackWebhookURL, cur.SlackWebhookURL)
	setStr("linear_team_id", p.LinearTeamID, cur.LinearTeamID)
	setStr("mcp_plugins", p.MCPPlugins, cur.MCPPlugins)
	setStr("lang", p.Lang, cur.Lang)
	setStr("autonomy", p.Autonomy, cur.Autonomy)
	setStr("statusline_format", p.StatuslineFormat, cur.StatuslineFormat)
	setStr("agent_name", strings.TrimSpace(p.AgentName), strings.TrimSpace(cur.AgentName))
	setStr("roadmap_store", strings.TrimSpace(p.RoadmapStore), strings.TrimSpace(cur.RoadmapStore))
	setStr("forge", p.Forge, cur.Forge)
	setStr("directive_sync", p.DirectiveSync, cur.DirectiveSync)
	setStr("interrupts", p.Interrupts, cur.Interrupts)
	setStr("recall_scope", p.RecallScope, cur.RecallScope)
	setStr("screenshot_sources", p.ScreenshotSources, cur.ScreenshotSources)
	setStr("roadmap_design", p.RoadmapDesign, cur.RoadmapDesign)
	setStr("agent", p.Agent, cur.Agent)
	setStr("agent_format", p.AgentFormat, cur.AgentFormat)
	setStr("codex_service_tier", p.CodexServiceTier, cur.CodexServiceTier)
	setStr("team_briefs", p.TeamBriefs, cur.TeamBriefs)
	setStr("privacy_owner_messages", p.PrivacyOwnerMessages, cur.PrivacyOwnerMessages)
	lines = tomledit.SetStringMapInSection(lines, "privacy_owner_messages_projects", p.PrivacyOwnerMessagesProjects, cur.PrivacyOwnerMessagesProjects, "")
	setStr("privacy_other_messages", p.PrivacyOtherMessages, cur.PrivacyOtherMessages)
	lines = tomledit.SetStringMapInSection(lines, "privacy_other_messages_projects", p.PrivacyOtherMessagesProjects, cur.PrivacyOtherMessagesProjects, "")
	setStr("snooze_duration", p.SnoozeDuration, cur.SnoozeDuration)
	setStr("usage_refresh_interval", p.UsageRefreshInterval, cur.UsageRefreshInterval)
	setStr("cli_auto_update_agents", p.CLIAutoUpdateAgents, cur.CLIAutoUpdateAgents)
	setStr("lookout_cli_pins", p.LookoutCLIPins, cur.LookoutCLIPins)
	setInt("lookout_cli_release_threshold", p.LookoutCLIReleaseThreshold, cur.LookoutCLIReleaseThreshold)
	// Tri-state list: nil means "key absent" (RemoveKey), a non-nil slice --
	// empty or not -- is written verbatim, mirroring Limits.Failover's own
	// array-literal encoding below but at the ROOT (plain SetKey/RemoveKey,
	// not the *InSection variants a nested table needs). Equality must check
	// nilness explicitly: equalStringSlices(nil, []string{}) is true (both
	// len 0), which would wrongly skip writing an explicit empty-list change.
	if (p.AttentionExcludeTags == nil) != (cur.AttentionExcludeTags == nil) ||
		!equalStringSlices(p.AttentionExcludeTags, cur.AttentionExcludeTags) {
		if p.AttentionExcludeTags == nil {
			lines = tomledit.RemoveKey(lines, "attention_exclude_tags")
		} else {
			encoded := make([]string, len(p.AttentionExcludeTags))
			for i, v := range p.AttentionExcludeTags {
				encoded[i] = tomledit.EncString(v)
			}
			lines = tomledit.SetKey(lines, "attention_exclude_tags", "["+strings.Join(encoded, ", ")+"]")
		}
	}
	// A missing key inherits on, so false must remain an explicit value.
	// The ordinary bool writer below removes false and cannot represent this.
	if !equalBoolPointers(p.AutoResumeAfterLimit, cur.AutoResumeAfterLimit) {
		if p.AutoResumeAfterLimit == nil {
			lines = tomledit.RemoveKey(lines, "auto_resume_after_limit")
		} else {
			lines = tomledit.SetKey(lines, "auto_resume_after_limit", strconv.FormatBool(*p.AutoResumeAfterLimit))
		}
	}
	if !equalBoolPointers(p.FreshChatContext, cur.FreshChatContext) {
		if p.FreshChatContext == nil {
			lines = tomledit.RemoveKey(lines, "fresh_chat_context")
		} else {
			lines = tomledit.SetKey(lines, "fresh_chat_context", strconv.FormatBool(*p.FreshChatContext))
		}
	}
	// BOOL keys had NO writer at all: `prefs power_mode true` reported
	// success, wrote nothing, and read back "(not set)" -- the silent
	// non-persistence behind "power mode enabled but still denied"
	// (2026-07-28). Bools are removed when false to keep the file minimal.
	setBool := func(key string, want, have bool) {
		if want == have {
			return
		}
		if !want {
			lines = tomledit.RemoveKey(lines, key)
			return
		}
		lines = tomledit.SetKey(lines, key, "true")
	}
	setBool("power_mode", p.PowerMode, cur.PowerMode)
	setBool("agent_account_switch", p.AgentAccountSwitch, cur.AgentAccountSwitch)
	setBool("a2a_enabled", p.A2AEnabled, cur.A2AEnabled)
	setBool("chat_allow_override", p.ChatAllowOverride, cur.ChatAllowOverride)
	setBool("stash_guard_disabled", p.StashGuardDisabled, cur.StashGuardDisabled)
	setBool("lookout_nudge_disabled", p.LookoutNudgeDisabled, cur.LookoutNudgeDisabled)
	setBool("dev_mode", p.DevMode, cur.DevMode)
	setBool("usage_auto_refresh", p.UsageAutoRefresh, cur.UsageAutoRefresh)
	setBool("cli_auto_update", p.CLIAutoUpdate, cur.CLIAutoUpdate)
	setBool("require_mission", p.RequireMission, cur.RequireMission)
	setBool("squadron_claim_overlap_proceed", p.SquadronClaimOverlapProceed, cur.SquadronClaimOverlapProceed)
	setBool("squadron_stop_without_asking", p.SquadronStopWithoutAsking, cur.SquadronStopWithoutAsking)

	setStr("local_llm_url", p.LocalLLMURL, cur.LocalLLMURL)
	setStr("local_llm_model", p.LocalLLMModel, cur.LocalLLMModel)
	setStr("local_llm_tier", p.LocalLLMTier, cur.LocalLLMTier)

	if p.RolesSuperFloor != cur.RolesSuperFloor {
		if p.RolesSuperFloor == "" {
			lines = tomledit.RemoveKeyInSection(lines, "roles", "super_floor", "")
		} else {
			lines = tomledit.SetKeyInSection(lines, "roles", "super_floor", strconv.Quote(p.RolesSuperFloor), "")
		}
	}
	if p.RolesEnforceEdits != cur.RolesEnforceEdits {
		if p.RolesEnforceEdits == "" {
			lines = tomledit.RemoveKeyInSection(lines, "roles", "enforce_edits", "")
		} else {
			lines = tomledit.SetKeyInSection(lines, "roles", "enforce_edits", strconv.Quote(p.RolesEnforceEdits), "")
		}
	}
	if p.RolesReadCapLines != cur.RolesReadCapLines {
		lines = tomledit.SetKeyInSection(lines, "roles", "read_cap_lines", strconv.Itoa(p.RolesReadCapLines), "")
	}
	if p.RolesDemotionMode != cur.RolesDemotionMode {
		if p.RolesDemotionMode == "" {
			lines = tomledit.RemoveKeyInSection(lines, "roles", "demotion_mode", "")
		} else {
			lines = tomledit.SetKeyInSection(lines, "roles", "demotion_mode", strconv.Quote(p.RolesDemotionMode), "")
		}
	}
	if p.RolesDemotionCountdownSeconds != cur.RolesDemotionCountdownSeconds {
		if p.RolesDemotionCountdownSeconds == 0 {
			lines = tomledit.RemoveKeyInSection(lines, "roles", "demotion_countdown_seconds", "")
		} else {
			lines = tomledit.SetKeyInSection(lines, "roles", "demotion_countdown_seconds", strconv.Itoa(p.RolesDemotionCountdownSeconds), "")
		}
	}
	lines = tomledit.SetStringMapInSection(lines, "roles", p.Roles, cur.Roles, "")
	lines = tomledit.SetStringMapInSection(lines, "roles.tasks", p.RolesTasks, cur.RolesTasks, "")
	// One [roles.theater.<name>] table per theater, each diffed
	// independently so an edit to one theater's bindings never touches
	// another's lines. A theater present in only one of want/have still
	// gets a pass (with a nil map on the other side), so SetStringMapInSection
	// removes every key -- and, once empty, the section header too.
	theaterNames := make(map[string]bool, len(p.RolesByTheater)+len(cur.RolesByTheater))
	for name := range p.RolesByTheater {
		theaterNames[name] = true
	}
	for name := range cur.RolesByTheater {
		theaterNames[name] = true
	}
	sortedTheaters := make([]string, 0, len(theaterNames))
	for name := range theaterNames {
		sortedTheaters = append(sortedTheaters, name)
	}
	sort.Strings(sortedTheaters)
	for _, name := range sortedTheaters {
		lines = tomledit.SetStringMapInSection(lines, "roles.theater."+name, p.RolesByTheater[name], cur.RolesByTheater[name], "")
	}

	limitString := func(key, want, have string) {
		if want == have {
			return
		}
		if strings.TrimSpace(want) == "" {
			lines = tomledit.RemoveKeyInSection(lines, "limits", key, "")
		} else {
			lines = tomledit.SetKeyInSection(lines, "limits", key, tomledit.EncString(want), "")
		}
	}
	limitString("on_exhausted", p.Limits.OnExhausted, cur.Limits.OnExhausted)
	limitString("wait_max", p.Limits.WaitMax, cur.Limits.WaitMax)
	limitString("then", p.Limits.Then, cur.Limits.Then)
	if !equalStringSlices(p.Limits.Failover, cur.Limits.Failover) {
		if len(p.Limits.Failover) == 0 {
			lines = tomledit.RemoveKeyInSection(lines, "limits", "failover", "")
		} else {
			encoded := make([]string, len(p.Limits.Failover))
			for i, value := range p.Limits.Failover {
				encoded[i] = tomledit.EncString(value)
			}
			lines = tomledit.SetKeyInSection(lines, "limits", "failover", "["+strings.Join(encoded, ", ")+"]", "")
		}
	}
	if !equalBoolPointers(p.Limits.Notify, cur.Limits.Notify) {
		if p.Limits.Notify == nil {
			lines = tomledit.RemoveKeyInSection(lines, "limits", "notify", "")
		} else {
			lines = tomledit.SetKeyInSection(lines, "limits", "notify", strconv.FormatBool(*p.Limits.Notify), "")
		}
	}
	lines = tomledit.SetStringMapInSection(lines, "limits.windows", p.Limits.Windows, cur.Limits.Windows, "")
	limitSectionString := func(section, key, want, have string) {
		if want == have {
			return
		}
		if strings.TrimSpace(want) == "" {
			lines = tomledit.RemoveKeyInSection(lines, section, key, "")
		} else {
			lines = tomledit.SetKeyInSection(lines, section, key, tomledit.EncString(want), "")
		}
	}
	limitSectionString("limits.near", "action", p.Limits.Near.Action, cur.Limits.Near.Action)
	limitSectionString("limits.near", "max_signal_age", p.Limits.Near.MaxSignalAge, cur.Limits.Near.MaxSignalAge)
	if p.Limits.Near.DestinationMaxUsedPct != cur.Limits.Near.DestinationMaxUsedPct {
		if p.Limits.Near.DestinationMaxUsedPct == 0 {
			lines = tomledit.RemoveKeyInSection(lines, "limits.near", "destination_max_used_pct", "")
		} else {
			lines = tomledit.SetKeyInSection(lines, "limits.near", "destination_max_used_pct", strconv.Itoa(p.Limits.Near.DestinationMaxUsedPct), "")
		}
	}
	lines = tomledit.SetIntMapInSection(lines, "limits.near.thresholds", p.Limits.Near.Thresholds, cur.Limits.Near.Thresholds, "")
	limitSectionString("limits.handback", "mode", p.Limits.Handback.Mode, cur.Limits.Handback.Mode)
	limitSectionString("limits.handback", "max_signal_age", p.Limits.Handback.MaxSignalAge, cur.Limits.Handback.MaxSignalAge)

	out := strings.Join(lines, "\n")

	// Guardrail: never write a file we can't read back (the same discipline as
	// registry.WriteManifestFields). A bug in the line editor must fail loudly,
	// not corrupt the user's settings.
	var check Preferences
	metadata, derr := toml.Decode(out, &check)
	if derr != nil {
		return fmt.Errorf("refusing to write settings: result would be invalid TOML: %w", derr)
	}
	// The line editor handles canonical root spelling only. Refuse an apparent
	// success that leaves a quoted/escaped key present or the wrong decoded value.
	if check.MaxFanout != p.MaxFanout || (p.MaxFanout == 0 && metadata.IsDefined("max_fanout")) {
		return errors.New("refusing to update max_fanout: settings key spelling cannot be safely edited; use prefs --edit to remove the root max_fanout key, then retry.")
	}
	if check.IdleLaneMinutes != p.IdleLaneMinutes || (p.IdleLaneMinutes == 0 && metadata.IsDefined("idle_lane_minutes")) {
		return errors.New("refusing to update idle_lane_minutes: settings key spelling cannot be safely edited; use prefs --edit to remove the root idle_lane_minutes key, then retry.")
	}
	if check.LaneLiveMinutes != p.LaneLiveMinutes || (p.LaneLiveMinutes == 0 && metadata.IsDefined("lane_live_minutes")) {
		return errors.New("refusing to update lane_live_minutes: settings key spelling cannot be safely edited; use prefs --edit to remove the root lane_live_minutes key, then retry.")
	}

	if !equalBoolPointers(check.AutoResumeAfterLimit, p.AutoResumeAfterLimit) {
		return errors.New("refusing to update auto_resume_after_limit: settings key spelling cannot be safely edited; use prefs --edit to remove the root auto_resume_after_limit key, then retry.")
	}
	if !equalBoolPointers(check.FreshChatContext, p.FreshChatContext) {
		return errors.New("refusing to update fresh_chat_context: settings key spelling cannot be safely edited; use prefs --edit to remove the root fresh_chat_context key, then retry.")
	}
	if check.CLIAutoUpdate != p.CLIAutoUpdate || check.CLIAutoUpdateAgents != p.CLIAutoUpdateAgents {
		return errors.New("refusing to update CLI maintenance preferences: settings key spelling cannot be safely edited; use prefs --edit to remove the root cli_auto_update keys, then retry.")
	}

	var buf bytes.Buffer
	buf.WriteString(out)
	// Inline WriteAtomic logic to avoid an import cycle (store imports
	// support). The same tmp+rename discipline applies.
	if err := os.MkdirAll(Dir(), 0o755); err != nil {
		return fmt.Errorf("mkdir for settings: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, buf.Bytes(), 0o644); err != nil {
		return fmt.Errorf("write settings tmp: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("rename settings: %w", err)
	}
	return nil
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ParseCLIAutoUpdateAgents validates explicit maintenance IDs without probing
// binaries or fetching metadata. An empty result means unrestricted target
// selection only after the separate default-OFF switch is enabled. The local
// provider and arbitrary ACP commands have no supported standalone updater.
func ParseCLIAutoUpdateAgents(raw string) ([]string, error) {
	if raw == "" {
		return nil, nil
	}
	seen := make(map[string]bool)
	var ids []string
	for _, id := range strings.Split(raw, ",") {
		target, ok := clitracking.Lookup(id)
		if !ok || id != target.ID || target.Binary == "" || seen[id] {
			return nil, errors.New("invalid cli_auto_update_agents: use unique exact standalone CLI target IDs separated by commas, or an empty value for all eligible targets")
		}
		seen[id] = true
		ids = append(ids, id)
	}
	return ids, nil
}

func equalBoolPointers(a, b *bool) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

// Carry-over modes (contract/vocab.json chat_carry_over.modes; the first is the
// default) and the default size limit in messages.
const (
	CarryOverModeCarry    = "carry_over"
	CarryOverModeFull     = "full"
	CarryOverModeDigest   = "digest"
	CarryOverModeNever    = "never"
	CarryOverDefaultLimit = 3000
)

// CarryOverModes lists the allowed carry_over_mode values, default first.
var CarryOverModes = []string{CarryOverModeCarry, CarryOverModeFull, CarryOverModeDigest, CarryOverModeNever}

// ValidCarryOverMode reports whether m is an allowed carry_over_mode.
func ValidCarryOverMode(m string) bool {
	for _, v := range CarryOverModes {
		if v == m {
			return true
		}
	}
	return false
}

// CarryOverModeResolved returns the effective mode; unset or unknown is carry_over.
func (p Preferences) CarryOverModeResolved() string {
	if ValidCarryOverMode(p.CarryOverMode) {
		return p.CarryOverMode
	}
	return CarryOverModeCarry
}

// CarryOverLimitMessages returns the effective size limit in messages.
func (p Preferences) CarryOverLimitMessages() int {
	if p.CarryOverLimit > 0 {
		return p.CarryOverLimit
	}
	return CarryOverDefaultLimit
}

// Auto-compaction defaults (owner decision 2026-12-06; raised to the Relaxed
// preset 2026-12-09: 500k / 800k / 30 min. Saved values are untouched).
const (
	CompactBoundaryDefaultTokens = 500000
	CompactCeilingDefaultTokens  = 800000
	CompactIdleDefaultMinutes    = 30
)

// CompactBoundaryTokensResolved is the context size past which a work
// boundary (or a long idle) triggers /compact.
func (p Preferences) CompactBoundaryTokensResolved() int {
	if p.CompactBoundaryTokens > 0 {
		return p.CompactBoundaryTokens
	}
	return CompactBoundaryDefaultTokens
}

// CompactCeilingTokensResolved is the hard ceiling that compacts at any turn end.
func (p Preferences) CompactCeilingTokensResolved() int {
	if p.CompactCeilingTokens > 0 {
		return p.CompactCeilingTokens
	}
	return CompactCeilingDefaultTokens
}

// CompactIdleMinutesResolved is how long a chat sits idle past the boundary
// size before that idle counts as a work boundary.
func (p Preferences) CompactIdleMinutesResolved() int {
	if p.CompactIdleMinutes > 0 {
		return p.CompactIdleMinutes
	}
	return CompactIdleDefaultMinutes
}

// FreshChatContextEnabled resolves the fresh-chat context preference; unset is on.
func (p Preferences) FreshChatContextEnabled() bool {
	return p.FreshChatContext == nil || *p.FreshChatContext
}

// AutoResumeAfterLimitEnabled resolves the canonical preference without
// collapsing an explicit false into the built-in on default.
func (p Preferences) AutoResumeAfterLimitEnabled() bool {
	return p.AutoResumeAfterLimit == nil || *p.AutoResumeAfterLimit
}

// DefaultModeOr returns the preference's DefaultMode if non-empty,
// otherwise the provided fallback. This is the single call site for
// the three-tier precedence: explicit flag > preference > hardcoded.
func (p Preferences) DefaultModeOr(fallback string) string {
	if p.DefaultMode != "" {
		return p.DefaultMode
	}
	return fallback
}

// TeamBriefsMode returns "on", "preview" or "off"; unset is "on".
func (p Preferences) TeamBriefsMode() string {
	switch p.TeamBriefs {
	case "preview", "off":
		return p.TeamBriefs
	}
	return "on"
}

// AgentFormatOr returns the raw agent_format preference string if set,
// otherwise fallback. Returned as a plain string (not internal/agentdef's
// Format type) because internal/agentdef already depends on this package;
// a reverse import would cycle. Callers choosing a NEW agent definition's
// encoding resolve it via agentdef.ParseFormatName(prefs.AgentFormatOr("toml")).
func (p Preferences) AgentFormatOr(fallback string) string {
	if p.AgentFormat != "" {
		return p.AgentFormat
	}
	return fallback
}

// ApplyEnv seeds the environment from the saved preferences, WITHOUT
// overriding anything already set. Order of authority: explicit env (a shell
// export or a trusted .env) > settings.toml > unset.
//
// This one function is what makes `commandem model <name>` stick everywhere: every
// existing os.Getenv("COMMANDEM_LOCAL_LLM_*") read site in internal/llm keeps
// working unchanged, and the GUI app -- which never sees your shell env -- now
// picks up the same model the CLI uses.
func (p Preferences) ApplyEnv() {
	setIfUnset := func(k, v string) {
		if strings.TrimSpace(v) == "" {
			return
		}
		if strings.TrimSpace(os.Getenv(k)) != "" {
			return // explicit env wins
		}
		_ = os.Setenv(k, v)
	}
	setIfUnset("COMMANDEM_LOCAL_LLM_URL", p.LocalLLMURL)
	setIfUnset("COMMANDEM_LOCAL_LLM_MODEL", p.LocalLLMModel)
	setIfUnset("COMMANDEM_LOCAL_LLM_TIER", p.LocalLLMTier)
	setIfUnset("COMMANDEM_CHAT_AUTONOMY", p.Autonomy)
	setIfUnset("COMMANDEM_FOCUS_WINDOW", p.FocusWindow)
	setIfUnset("COMMANDEM_CHAT_RESUME_PICK", p.ChatResumePick)
	setIfUnset("COMMANDEM_RECIPE_REGISTRY", p.RecipeRegistry)
	setIfUnset("COMMANDEM_MCP_REGISTRY_URL", p.MCPRegistryURL)
	setIfUnset("COMMANDEM_GITHUB_CLIENT_ID", p.GitHubClientID)
	if p.PluginMaxFailures > 0 {
		setIfUnset("COMMANDEM_PLUGIN_MAX_FAILURES", strconv.Itoa(p.PluginMaxFailures))
	}
	// Hand-edited out-of-range values must not become runtime overrides.
	if p.MaxFanout >= 1 && p.MaxFanout <= MaxFanoutLimit {
		setIfUnset("COMMANDEM_MAX_FANOUT", strconv.Itoa(p.MaxFanout))
	}
	if p.PowerMode {
		setIfUnset("COMMANDEM_POWER_MODE", "1")
	}
	if p.A2AEnabled {
		setIfUnset("COMMANDEM_A2A", "1")
	}
	if p.ChatAllowOverride {
		setIfUnset("COMMANDEM_CHAT_ALLOW_OVERRIDE", "1")
	}
	if p.StashGuardDisabled {
		setIfUnset("COMMANDEM_NO_STASH_GUARD", "1")
	}
	if p.LookoutNudgeDisabled {
		setIfUnset("COMMANDEM_NO_LOOKOUT_NUDGE", "1")
	}
	if p.DevMode {
		setIfUnset("COMMANDEM_DEV", "1")
	}
}

// ValidateRegistryURL accepts empty (built-in default) or an absolute http(s)
// URL with a host. Credentials in the URL are refused so a saved setting never
// holds a secret.
func ValidateRegistryURL(raw string) error {
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return fmt.Errorf("want an absolute http(s) URL")
	}
	if u.User != nil {
		return fmt.Errorf("the URL must not embed credentials")
	}
	if u.ForceQuery || u.RawQuery != "" || u.Fragment != "" {
		return fmt.Errorf("the registry base URL must not contain a query or fragment")
	}
	return nil
}

// ValidateHomeWidgets keeps the CLI wire contract aligned with HomeLayout.
// Partial layouts are allowed: the app appends missing registry entries.
func ValidateHomeWidgets(raw string) error {
	if raw == "" {
		return nil
	}
	known := map[string]bool{"fleet": true, "committee": true, "approvals": true, "chats": true, "messages": true, "memory": true, "flow": true, "branches": true, "usage": true, "inbox": true, "nextaction": true, "stalled": true, "repos": true, "reminders": true, "machine": true, "monitors": true, "spend": true}
	seen := map[string]bool{}
	for _, entry := range strings.Split(raw, ",") {
		fields := strings.Split(entry, ":")
		if len(fields) != 3 || !known[fields[0]] || seen[fields[0]] {
			return fmt.Errorf("invalid home_widgets entry %q (want unique known id:visible:size)", entry)
		}
		if fields[1] != "true" && fields[1] != "false" {
			return fmt.Errorf("invalid home_widgets visibility %q (want true|false)", fields[1])
		}
		switch fields[2] {
		case "compact", "regular", "wide":
		default:
			return fmt.Errorf("invalid home_widgets size %q (want compact|regular|wide)", fields[2])
		}
		seen[fields[0]] = true
	}
	return nil
}

// UnmarshalTOML separates nested task/theater preferences from the flat
// binding string map.
func (p *Preferences) UnmarshalTOML(value interface{}) error {
	type plain Preferences
	tasks, theaters, err := tomledit.DecodeRoleTables(value, (*plain)(p))
	if tasks != nil {
		p.RolesTasks = tasks
	}
	if theaters != nil {
		p.RolesByTheater = theaters
	}
	return err
}
