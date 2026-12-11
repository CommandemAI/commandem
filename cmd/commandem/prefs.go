package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agentcli"
	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/i18n"
	"github.com/CommandemAI/commandem/internal/lanelive"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roles"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/support"
)

// validModeNamesSorted derives the prefs-facing mode list from the
// validation set (support.ValidModeNames), sorted for stable help text.
// One source instead of a third hand-copy of the mode vocabulary.
func validModeNamesSorted() []string {
	out := make([]string, 0, len(support.ValidModeNames))
	for m := range support.ValidModeNames {
		out = append(out, m)
	}
	sort.Strings(out)
	return out
}

// knownPrefs lists every preference key, its description, and valid
// values (empty slice = freeform). The slice is the single source of
// truth for `commandem prefs` listing and validation.
var knownPrefs = []struct {
	Key   string
	Desc  string
	Valid []string // empty = any string accepted
}{
	{Key: "require_mission", Desc: "Refuse a run launched with neither --mission nor --no-mission (default off: such a launch warns and proceeds)", Valid: []string{"true", "false"}},
	{Key: "cli_auto_update", Desc: "Opt in to unattended CLI updates (off by default; never sends model prompts)", Valid: []string{"true", "false"}},
	{Key: "lookout_cli_pins", Desc: "Comma-separated CLI IDs intentionally pinned and quiet in Lookout"},
	{Key: "lookout_cli_release_threshold", Desc: "Newer releases Lookout must observe before alerting (0 uses the default of 3)"},
	{Key: "cli_auto_update_agents", Desc: "Exact comma-separated standalone CLI target IDs; empty means all eligible targets only when cli_auto_update is true"},
	{Key: "fresh_chat_context", Desc: "Start a fresh chat with capped project memory and recent sessions (default true)", Valid: []string{"true", "false"}},
	{Key: "carry_over_mode", Desc: "What a chat does with a session recorded under another Claude account: carry_over (default; copy it and fork, or resume from its summary above carry_over_limit), full (always copy and fork), digest (never copy; start from a digest), never (copy and seed nothing across accounts)", Valid: support.CarryOverModes},
	{Key: "carry_over_limit", Desc: fmt.Sprintf("messages above which carry_over mode resumes a carried session from its last summary (default %d)", support.CarryOverDefaultLimit)},
	{Key: "compact_boundary_tokens", Desc: fmt.Sprintf("A chat sends /compact itself at its first work boundary (a successful git commit, workbench land, squadron done/leave/close or Mission set done) once its context passes this many tokens (default %d)", support.CompactBoundaryDefaultTokens)},
	{Key: "compact_ceiling_tokens", Desc: fmt.Sprintf("Hard ceiling: a chat sends /compact at any turn end once its context reaches this many tokens (default %d)", support.CompactCeilingDefaultTokens)},
	{Key: "compact_idle_minutes", Desc: fmt.Sprintf("A chat idle this many minutes past the boundary size counts as a work boundary and compacts (default %d)", support.CompactIdleDefaultMinutes)},
	{Key: "auto_resume_after_limit", Desc: "Automatically resume chats after a confirmed limit reset (default true)", Valid: []string{"true", "false"}},
	{
		Key: "privacy_owner_messages",
		Desc: "how the privacy gate treats personal data in YOUR OWN chat messages: label (default; sent with a " +
			"content-free label and a receipt), ask (acknowledge once per matched value), block (refused). " +
			"`prefs privacy_owner_messages <value> <project>` sets one project. Credentials are refused whatever " +
			"it says, and so is strict mode with a provider that is neither local nor no-training. It does not " +
			"apply in a confidential or restricted project: there the provider posture decides (satisfied: sent " +
			"with a label and a receipt; not satisfied: refused). " +
			"`privacy show` states the effective rule.",
		Valid: []string{"label", "ask", "block"},
	},
	{
		Key: "privacy_other_messages",
		Desc: "how the privacy gate treats personal data in text you did NOT write (relayed notes, automatic turns, " +
			"agents, unknown clients) and in every unattended run: label (default; sent, logged on a receipt), " +
			"ask (refused until you acknowledge it in a watched chat; an unattended run is refused), block (refused). " +
			"`prefs privacy_other_messages <value> <project>` sets one project. Credentials are refused whatever " +
			"it says, and so is strict mode with a provider that is neither local nor no-training. It does not " +
			"apply in a confidential or restricted project: there the provider posture decides (satisfied: sent " +
			"with a label and a receipt; not satisfied: refused).",
		Valid: []string{"label", "ask", "block"},
	},
	{Key: "team_briefs", Desc: "Orders (handoff briefs) on template launches: on sends them (default), preview shows them only, off omits them", Valid: []string{"on", "preview", "off"}},
	{Key: "codex_service_tier", Desc: "Default Codex service tier passed to Codex launches (unset leaves the Codex config alone; priority uses quota faster). A per-account override wins", Valid: []string{"default", "priority"}},
	{Key: "agent_format", Desc: "Encoding for new agent definitions (unset defaults to toml)", Valid: []string{"toml", "yaml", "json"}},
	{Key: "roles.super_floor", Desc: "Minimum complexity for the super agent", Valid: []string{"hard", "moderate", "off"}},
	{Key: "roles_super_floor", Desc: "Minimum complexity for the super agent", Valid: []string{"hard", "moderate", "off"}},
	{Key: "roles_enforce_edits", Desc: "Super agent edit delegation", Valid: []string{"off", "delegate"}},
	{Key: "roles_read_cap_lines", Desc: "Read warning line cap (0 disables)"},
	{Key: "roles.enforce_edits", Desc: "Super agent edit delegation", Valid: []string{"off", "delegate"}},
	{Key: "roles.read_cap_lines", Desc: "Read warning line cap (0 disables)"},
	{
		Key: "roles.demotion_mode",
		Desc: "how a chat turn the complexity floor would demote off super is handled: ask (pre-send " +
			"countdown banner with a Keep-super override), auto (send demoted immediately, offer a " +
			"post-send insist-on-super chip; default), never (skip demotion for interactive chat)",
		Valid: []string{"ask", "auto", "never"},
	},
	{Key: "roles_demotion_mode", Desc: "same as roles.demotion_mode", Valid: []string{"ask", "auto", "never"}},
	{Key: "roles.demotion_countdown_seconds", Desc: "ask-mode countdown length in seconds (3-30; default 8)"},
	{Key: "roles_demotion_countdown_seconds", Desc: "same as roles.demotion_countdown_seconds"},
	{Key: "roles_tasks", Desc: "Replace all task-role preferences with a JSON object (kind: role); --clear resets all tasks"},
	{Key: "roles.tasks.plan", Desc: "Role for plan tasks"},
	{Key: "roles.tasks.review", Desc: "Role for review tasks"},
	{Key: "roles.tasks.implement", Desc: "Role for implement tasks"},
	{Key: "roles.tasks.research", Desc: "Role for research tasks"},
	{Key: "roles.tasks.trivial", Desc: "Role for trivial tasks"},
	{Key: "roles.super", Desc: "Planning and review agent/model binding"},
	{Key: "roles.worker", Desc: "Implementation agent/model binding"},
	{Key: "roles.research", Desc: "Research agent/model binding"},
	{Key: "roles.trivial", Desc: "Trivial task agent/model binding"},
	{Key: "home_widgets", Desc: "Home layout: ordered id:true|false:compact|regular|wide entries, comma-separated"},
	{
		Key:  "default_mode",
		Desc: "claude permission mode used when --mode is not explicitly set",
		// Derived from the validation set, not a third hand-copy -- the
		// hand-copied list here drifted once (lacked "auto").
		Valid: validModeNamesSorted(),
	},
	{
		Key:  "worker_mem_limit_mb",
		Desc: "RSS memory limit in MB for worker subprocesses (0 = no limit)",
	},
	{
		Key:  "attention_decay_hours",
		Desc: "auto-snooze projects in attention for longer than this (default 24, 0 = disabled)",
	},
	{
		Key:  "build_slot_min_cpu_idle_percent",
		Desc: "minimum CPU idle percentage for a new heavy build (1-100; default 20)",
	},
	{
		Key:  "build_slots",
		Desc: "heavy builds allowed at once on this machine for `commandem slot run` (1-64; unset derives 1 under 24 GB RAM or under 10 performance cores, 2 above that, 3 from 64 GB and 12 performance cores; a set value is fixed; COMMANDEM_BUILD_SLOTS wins)",
	},
	{
		Key:  "squadron_stale_minutes",
		Desc: "minutes without a heartbeat before a squadron member shows as stale (1-1440; unset means 10; a stale member is never dropped)",
	},
	{
		Key:  "lane_live_minutes",
		Desc: fmt.Sprintf("minutes for Lookout's coordinator silence and recent chat activity (1-%d; default %d)", support.LaneLiveMinutesLimit, lanelive.DefaultMinutes),
	},
	{
		Key:  "idle_lane_minutes",
		Desc: fmt.Sprintf("minutes a chat lane may sit idle with ready work before Lookout wakes the Admiral (1-%d; default %d; the COMMANDEM_IDLE_LANE_MINUTES environment variable overrides it)", support.IdleLaneMinutesLimit, rules.AdmIdleLaneMinutes),
	},
	{Key: "squadron_claim_overlap_proceed", Desc: "when a squadron claim duplicates another member's, proceed without the stderr warning (default off: warn, record the overlap and proceed)", Valid: []string{"true", "false"}},
	{Key: "squadron_stop_without_asking", Desc: "`squadron stop <id> --all` stops every member without its one confirmation (default off)", Valid: []string{"true", "false"}},
	{
		Key:  "workbench_pool_size",
		Desc: "optional workbench pool size below the provider cap (Codex 8, others 4)",
	},
	{
		Key:  "max_fanout",
		Desc: "worker-pool concurrency ceiling (1-16; unset inherits 6; explicit COMMANDEM_MAX_FANOUT wins)",
	},
	{
		Key:  "plan_human_hours_week",
		Desc: "human hours available to Plan each week (1-168; unset keeps availability explicitly unknown)",
	},
	{
		Key:   "agent_account_switch",
		Desc:  "let an unattended agent run move a chat lane to another account with `chat switch-account` (default off; owner only; a plugin never can)",
		Valid: []string{"true", "false"},
	},
	{
		Key:   "power_mode",
		Desc:  "auto-accept everything policy allows, in every chat mode (prompts only for ask-tier + gated sets)",
		Valid: []string{"true", "false"},
	},
	{
		Key:   "a2a_enabled",
		Desc:  "ARM the agent-to-agent bus: staged peer messages are delivered to running autopilot runs (owner-only; off = staged+audited but never delivered)",
		Valid: []string{"true", "false"},
	},
	{
		Key: "chat_resume_pick",
		Desc: "which conversation `@latest` reopens: commandem (the session commandem last ran; default) " +
			"or recent (the newest session on disk, whoever wrote it)",
		Valid: []string{"commandem", "recent"},
	},
	{
		Key:  "recipe_registry",
		Desc: "base URL of the plugin/skill registry (default: the official marketplace; --registry and COMMANDEM_RECIPE_REGISTRY override it for one run)",
	},
	{
		Key:  "mcp_registry_url",
		Desc: "base URL of the MCP server registry `mcp search` queries (default: the official MCP registry; COMMANDEM_MCP_REGISTRY_URL overrides it for one run)",
	},
	{
		Key:  "github_client_id",
		Desc: "OAuth app client id for registry publish sign-in (device flow); unset falls back to the gh CLI token. COMMANDEM_GITHUB_CLIENT_ID overrides it for one run",
	},
	{
		Key:  "plugin_max_failures",
		Desc: "consecutive plugin failures before disabling it (positive integer, default 5; COMMANDEM_PLUGIN_MAX_FAILURES overrides it for one run)",
	},
	{
		Key:  "focus_window",
		Desc: "how recent Claude activity counts as \"working on it\" (Go duration, default 30m; the app's marker follows it too)",
	},
	{
		Key:  "roadmap_sync_poll_interval",
		Desc: "default cadence for the scheduled roadmap<->GitHub-Issue poll (Go duration, default 45m; read by `roadmap --poll-install`)",
	},
	{
		Key:  "promote_window_default",
		Desc: "machine-wide fallback for how long a successful staging deploy stays eligible to `deploy --promote A->B` FROM (Go duration, default 24h; a source environment's own promote_window always wins)",
	},
	{
		Key:   "chat_allow_override",
		Desc:  "arm ONE-TIME hard-floor overrides at the live chat gate (seeds COMMANDEM_CHAT_ALLOW_OVERRIDE)",
		Valid: []string{"true", "false"},
	},
	{
		Key: "stash_guard_disabled",
		Desc: "turn OFF the git-stash guard for every agent-spawned child (claude, codex, gemini, the local tool " +
			"executor); default false keeps the guard ON (seeds COMMANDEM_NO_STASH_GUARD when true)",
		Valid: []string{"true", "false"},
	},
	{
		Key:   "lookout_nudge_disabled",
		Desc:  "turn OFF the Lookout's idle-lane nudge (it sends a lane the Continue line after 10 idle minutes with ready work); default false keeps it ON (seeds COMMANDEM_NO_LOOKOUT_NUDGE when true)",
		Valid: []string{"true", "false"},
	},
	{
		Key: "dev_mode",
		Desc: "turn ON developer-only instruments: the diag verbs, the app's Capture Lag Sample item and its memory " +
			"and stall loggers; default false, not for normal use (seeds COMMANDEM_DEV when true)",
		Valid: []string{"true", "false"},
	},
	{
		Key:  "local_llm_url",
		Desc: "OpenAI-compatible local model server URL (usually set via commandem model)",
	},
	{
		Key:  "local_llm_model",
		Desc: "local model name (usually set via commandem model)",
	},
	{
		Key:  "local_llm_tier",
		Desc: "local model capability tier override (low|medium|high)",
	},
	{
		Key:  "statusline_format",
		Desc: "statusline template ({model} {5h} {7d} {cost}); empty = the standard segments",
	},
	{
		Key: "agent_name",
		Desc: "display name of your fleet orchestration agent (default \"Admiral\"); shown in chat + " +
			"notifications. Display copy only -- never a persona prompt, never renames engine attribution.",
	},
	{
		Key: "roadmap_store",
		Desc: "directory holding each project's live roadmap at <dir>/<project>/roadmap (default: in-tree .commandem/roadmap); " +
			"a project switches once `commandem roadmap migrate-store` has filled its entry. COMMANDEM_ROADMAP_STORE overrides.",
	},
	{
		Key:  "mcp_plugins",
		Desc: "comma-separated HAND-DROPPED plugin names exposed as `commandem mcp` tools (default: none; marketplace plugins use their manifest's mcp_tool)",
	},
	{
		Key:  "ntfy_topic",
		Desc: "ntfy.sh topic for `commandem digest --send ntfy` (overridden by COMMANDEM_NTFY_TOPIC env)",
	},
	{
		Key: "slack_webhook_url",
		Desc: "Slack Incoming Webhook for `commandem slack`, as a reference: give an https URL and it is stored " +
			"in a 0600 file (the setting records file:<path>), or set file:<path> / keychain:<item> directly. " +
			"--webhook-url, --webhook-file and COMMANDEM_SLACK_WEBHOOK_URL win.",
	},
	{
		Key:  "linear_team_id",
		Desc: "Linear team for `commandem sync linear` (overridden by COMMANDEM_LINEAR_TEAM_ID env)",
	},
	{
		Key:   "lang",
		Desc:  "preferred UI locale (overridden by COMMANDEM_LANG env; default: detect from LC_ALL/LANG)",
		Valid: i18n.Locales(),
	},
	{
		Key:   "autonomy",
		Desc:  "default agent/chat autonomy tier (seeds COMMANDEM_CHAT_AUTONOMY; set by `persona apply`)",
		Valid: []string{"standard", "guarded", "guarded-web", "full"},
	},
	{
		Key:   "roadmap_design",
		Desc:  "roadmap design documents: off, auto scaffold, or require owner approval; manifest [roadmap] design overrides",
		Valid: []string{"off", "auto", "approve"},
	},
	{
		Key:   "op_auto_integrate",
		Desc:  "global default for a NEW operation's auto-merge setting (Mission 850); `op start --auto-integrate`/`--manual` always wins per-op",
		Valid: []string{"auto", "manual"},
	},
	{
		Key: "forge",
		Desc: "global code-forge default (github|none); \"none\" makes the forge-coupled health checks a " +
			"disclosed skip. A project's manifest `forge` overrides this. Per-hook toggles live in a " +
			"[hooks] table (hand-edit settings.toml or a project manifest).",
		Valid: []string{"github", "none"},
	},
	{
		Key: "recall_scope",
		Desc: "global default for how far `recall`/buildMemorySeed reach: fleet (every project, default), " +
			"project (the caller's own project only), project+general (own project + untagged lessons), " +
			"theater (every project sharing a cross-project theater with the caller's own), or an explicit " +
			"theater:<name>. An agent definition's own `--projects` scope and `recall --scope` both override " +
			"this per call.",
		Valid: []string{"fleet", "project", "project+general", "theater"},
	},
	{
		Key: "interrupts",
		Desc: "which notifications may interrupt you with a banner or sound: approvals (default; only a " +
			"pending tool approval or plan awaiting approval) or all (every kind, the earlier behavior). " +
			"Honored by the app, `notify`/`daemon --notify` and web push. Other kinds stay in the feed " +
			"and badges. Trigger notify/slack actions you declared and agent-owned reminders are exempt.",
		Valid: []string{"approvals", "all"},
	},
	{
		Key: "screenshot_sources",
		Desc: "which detectors `commandem screenshots` uses: folder+spotlight (default; the configured " +
			"folder is the fast path, Spotlight catches other folders and renamed files), folder, or spotlight. " +
			"See docs/screenshot-detection.md.",
		Valid: []string{"folder+spotlight", "folder", "spotlight", "off"},
	},
	{
		Key: "directive_sync",
		Desc: "how a changed brief directives source propagates into every project's managed " +
			"CLAUDE.md/AGENTS.md/GEMINI.md block: ask (default; one confirm-before-apply notification " +
			"naming how many projects are out of date), auto (apply immediately, log activity only), " +
			"off (do nothing; `commandem brief --apply` still works manually).",
		Valid: []string{"ask", "auto", "off"},
	},
	{
		Key: "agent",
		Desc: "global default coding agent for `open` (flag > project `agent` > this > claude). " +
			"An unknown value falls back to claude rather than erroring.",
		Valid: agentcli.Names(),
	},
	{
		Key:  "snooze_duration",
		Desc: "default `snooze` duration when no --for is given (Go duration, e.g. 24h, 4h, 30m). Empty = 24h.",
	},
	{
		Key: "usage_auto_refresh",
		Desc: "keep the exact rate-limit % fresh automatically (one minimal headless Haiku turn " +
			"when the cached % is stale, rate-limited). Spends ~$0.0006 per probe; off by default.",
		Valid: []string{"true", "false"},
	},
	{
		Key: "usage_refresh_interval",
		Desc: "how stale the exact rate-limit % may get before an auto-refresh is due " +
			"(Go duration, e.g. 5m, 10m, 90m). Empty = 90m. Measured probe cost is " +
			"~$0.0006 warm, so 5m is ~$0.16/day; floored at 1m.",
	},
	{
		Key: "attention_exclude_tags",
		Desc: "comma-separated project tags excluded from the attention bucket fleet-wide " +
			"(unset defaults to research-fixture; set to an empty value to disable exclusion " +
			"entirely). A project's manifest [attention] exclude_tags overrides this per project.",
	},
}

// cmdPrefs is the global preference get/set surface.
//
//	commandem prefs                         # list all
//	commandem prefs default_mode            # show one
//	commandem prefs default_mode plan       # set one
//	commandem prefs default_mode --clear    # reset to built-in default
func cmdPrefs(cmd *cobra.Command, args []string) int {
	if handled, code := draftValidationFromCommand(cmd, args, "prefs"); handled {
		return code
	}
	clear, _ := cmd.Flags().GetBool("clear")
	edit, _ := cmd.Flags().GetBool("edit")
	jsonOut, _ := cmd.Flags().GetBool("json")
	rest := args

	// --edit opens the settings file in $EDITOR; it manages the file directly,
	// not a single key, so it runs before the load/get/set flow.
	if edit {
		return prefsEdit()
	}

	prefs, err := support.LoadPreferences()
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	// --json emits the effective settings (the wire form the app reads).
	if jsonOut {
		return prefsJSON(prefs)
	}

	// No args: list all preferences.
	if len(rest) == 0 && !clear {
		return prefsListAll(prefs)
	}

	if len(rest) == 0 && clear {
		fmt.Fprintln(os.Stderr, "commandem: --clear requires a preference key.")
		return 2
	}

	key := rest[0]
	if !isKnownPref(key) {
		fmt.Fprintf(os.Stderr, "commandem: unknown preference %q.\n", key)
		fmt.Fprintln(os.Stderr, "commandem: known keys:")
		for _, kp := range knownPrefs {
			fmt.Fprintf(os.Stderr, "  %s\n", kp.Key)
		}
		return 2
	}

	// SDK registry and containment settings are owner-controlled.
	sdkKey := key == "recipe_registry" || key == "mcp_registry_url" || key == "github_client_id" || key == "plugin_max_failures" || key == "roadmap_store"
	if sdkKey && (len(rest) > 1 || clear) {
		laneEnv := false
		for _, k := range announceOwnerEnv {
			if strings.TrimSpace(os.Getenv(k)) != "" {
				laneEnv = true
			}
		}
		if laneEnv || os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("COMMANDEM_PLUGIN") != "" {
			fmt.Fprintf(os.Stderr, "commandem: `prefs %s` is refused inside an agent run, a plugin or a chat lane. Run it yourself.\n", key)
			return 1
		}
	}
	// Agents and plugins cannot change the privacy message rules either.
	privacyRuleKey := key == "privacy_owner_messages" || key == "privacy_other_messages"
	compactKey := key == "compact_boundary_tokens" || key == "compact_ceiling_tokens" || key == "compact_idle_minutes" ||
		key == "agent_account_switch" // owner-only: the same lane, agent-run and plugin refusal
	if compactKey && len(rest) > 2 {
		fmt.Fprintf(os.Stderr, "commandem: `prefs %s` is a global setting and takes no project.\n", key)
		return 2
	}
	// The thresholds are owner settings: an agent run, a plugin or a chat lane
	// (the app exports COMMANDEM_CHAT_* to the agent's shell) may not change them.
	if compactKey && (len(rest) > 1 || clear) {
		laneEnv := false
		for _, k := range announceOwnerEnv {
			if strings.TrimSpace(os.Getenv(k)) != "" {
				laneEnv = true
			}
		}
		if laneEnv || os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("COMMANDEM_PLUGIN") != "" {
			fmt.Fprintf(os.Stderr, "commandem: `prefs %s` is refused inside an agent run, a plugin or a chat lane. Run it yourself.\n", key)
			return 1
		}
	}
	if privacyRuleKey && (len(rest) > 1 || clear) &&
		(os.Getenv("COMMANDEM_AGENT_RUN") != "" || os.Getenv("COMMANDEM_PLUGIN") != "") {
		fmt.Fprintf(os.Stderr, "commandem: `prefs %s` is refused inside an unattended agent run or plugin. Run it yourself.\n", key)
		return 1
	}
	// Per-project form: owner settings only (never the committed manifest,
	// which an agent in the workspace can write).
	if privacyRuleKey && ((len(rest) == 3) || (clear && len(rest) == 2)) {
		pattern := rest[len(rest)-1]
		cfg, code := resolveProject(pattern)
		if cfg == nil {
			return code
		}
		if !clear && !support.ValidPrivacyOwnerMessages[rest[1]] {
			fmt.Fprintf(os.Stderr, "commandem: invalid value %q (want label, ask or block).\n", rest[1])
			return 2
		}
		err := support.MutatePreferences(func(p *support.Preferences) error {
			projects := &p.PrivacyOwnerMessagesProjects
			if key == "privacy_other_messages" {
				projects = &p.PrivacyOtherMessagesProjects
			}
			if clear {
				delete(*projects, cfg.Name)
				return nil
			}
			if *projects == nil {
				*projects = map[string]string{}
			}
			(*projects)[cfg.Name] = rest[1]
			return nil
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if clear {
			fmt.Printf("commandem: cleared %s for %s.\n", key, cfg.Name)
		} else {
			fmt.Printf("commandem: %s = %s for %s\n", key, rest[1], cfg.Name)
		}
		return 0
	}
	// Enforcement project overrides share the Roles pane's scope picker.
	if len(rest) == 3 && (key == "roles.super_floor" || key == "roles.enforce_edits" || key == "roles.read_cap_lines") {
		cfg, code := resolveProject(rest[2])
		if cfg == nil {
			return code
		}
		primary, _ := cmd.Flags().GetBool("primary")
		if code := guardWriteTarget(cfg.WorkingDir, cfg.Name, primary); code != 0 {
			return code
		}
		err := validateTierPref(key, rest[1])
		if err == nil {
			err = registry.UpdateManifestFields(cfg.WorkingDir, func(fields *registry.ManifestFields) error {
				if key == "roles.super_floor" {
					fields.RolesSuperFloor = rest[1]
				} else if key == "roles.enforce_edits" {
					fields.RolesEnforceEdits = rest[1]
				} else {
					n, _ := strconv.Atoi(rest[1])
					fields.RolesReadCapLines = &n
				}
				return nil
			})
		}

		if err != nil {
			fmt.Fprintln(os.Stderr, "commandem:", err)
			return 1
		}
		return 0
	}
	// Clear: reset to built-in default. Routed through MutatePreferences (load
	// fresh, mutate, save, all under one lock) rather than this command's own
	// earlier `prefs` snapshot -- see MutatePreferences's doc comment for why
	// a stale outer snapshot would otherwise re-clobber a concurrent writer's
	// unrelated change the instant this command saves.
	if clear {
		if err := support.MutatePreferences(func(p *support.Preferences) error {
			return prefsClear(p, key)
		}); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		fmt.Printf("commandem: cleared %s (built-in default applies).\n", key)
		return 0
	}

	// Get: show current value. attention_exclude_tags has its own getter: the
	// generic prefsGet reads "" as "not set", which would misreport an
	// explicit empty-list (exclusion disabled) as unconfigured.
	if len(rest) == 1 {
		if key == "attention_exclude_tags" {
			return prefsGetAttentionExcludeTags(prefs)
		}
		return prefsGet(prefs, key)
	}

	// Set: validate and write.
	value := rest[1]
	if len(rest) > 2 {
		fmt.Fprintln(os.Stderr, "commandem: too many arguments (expected: commandem prefs <key> <value>).")
		return 2
	}
	// A raw webhook URL is a secret: store it in its 0600 file and persist only
	// the file: reference, so settings.toml (0644) and the echo below never
	// carry it.
	if key == "slack_webhook_url" && support.LooksLikeURL(value) {
		path, err := support.WriteSlackWebhookSecret(value)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		value = "file:" + path
	}
	// Routed through MutatePreferences -- see the --clear branch's comment.
	if err := support.MutatePreferences(func(p *support.Preferences) error {
		return prefsSet(p, key, value)
	}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("commandem: %s = %s\n", key, value)
	return 0
}

func prefsListAll(prefs support.Preferences) int {
	fmt.Printf("commandem preferences (%s):\n\n", support.SettingsPath())
	for _, kp := range knownPrefs {
		val := prefsGetValue(prefs, kp.Key)
		display := val
		if display == "" {
			display = "(not set)"
		}
		fmt.Printf("  %-20s %s\n", kp.Key, display)
	}
	return 0
}

func prefsGet(prefs support.Preferences, key string) int {
	val := prefsGetValue(prefs, key)
	if val == "" {
		fmt.Printf("commandem: %s is not set (built-in default applies).\n", key)
	} else {
		fmt.Printf("%s\n", val)
	}
	return 0
}

// prefsGetAttentionExcludeTags prints the tri-state attention_exclude_tags
// preference with its resolved default disclosed, instead of letting the
// generic prefsGet's "" == "not set" rule collapse an explicit empty list
// (exclusion disabled) into the same message as "unset" (default applies).
func prefsGetAttentionExcludeTags(prefs support.Preferences) int {
	switch {
	case prefs.AttentionExcludeTags == nil:
		fmt.Printf("commandem: attention_exclude_tags is not set (built-in default applies: %s).\n",
			strings.Join(support.AttentionExcludeTagsDefault, ","))
	case len(prefs.AttentionExcludeTags) == 0:
		fmt.Println("commandem: attention_exclude_tags is explicitly empty (attention exclusion by tag is disabled).")
	default:
		fmt.Println(strings.Join(prefs.AttentionExcludeTags, ","))
	}
	return 0
}

func prefsGetValue(prefs support.Preferences, key string) string {
	if key == "cli_auto_update" {
		return strconv.FormatBool(prefs.CLIAutoUpdate)
	}
	if key == "require_mission" {
		return strconv.FormatBool(prefs.RequireMission)
	}
	if key == "squadron_claim_overlap_proceed" {
		return strconv.FormatBool(prefs.SquadronClaimOverlapProceed)
	}
	if key == "squadron_stop_without_asking" {
		return strconv.FormatBool(prefs.SquadronStopWithoutAsking)
	}
	if key == "carry_over_mode" {
		return prefs.CarryOverModeResolved()
	}
	if key == "carry_over_limit" {
		return strconv.Itoa(prefs.CarryOverLimitMessages())
	}
	switch key {
	case "compact_boundary_tokens":
		return strconv.Itoa(prefs.CompactBoundaryTokensResolved())
	case "compact_ceiling_tokens":
		return strconv.Itoa(prefs.CompactCeilingTokensResolved())
	case "compact_idle_minutes":
		return strconv.Itoa(prefs.CompactIdleMinutesResolved())
	}
	if key == "squadron_stale_minutes" {
		if prefs.SquadronStaleMinutes > 0 {
			return strconv.Itoa(prefs.SquadronStaleMinutes)
		}
		return ""
	}
	if key == "lane_live_minutes" {
		return strconv.Itoa(int(lanelive.Window(prefs.LaneLiveMinutes).Minutes()))
	}
	if key == "idle_lane_minutes" {
		return strconv.Itoa(rules.ResolveIdleLaneMinutes("", prefs.IdleLaneMinutes))
	}
	if key == "cli_auto_update_agents" {
		return prefs.CLIAutoUpdateAgents
	}
	if key == "roles_tasks" {
		if len(prefs.RolesTasks) == 0 {
			return ""
		}
		value, _ := json.Marshal(prefs.RolesTasks)
		return string(value)
	}
	if key == "roles.super_floor" || key == "roles_super_floor" {
		if prefs.RolesSuperFloor == "" {
			return "hard"
		}
		return prefs.RolesSuperFloor
	}
	if key == "roles.enforce_edits" || key == "roles_enforce_edits" {
		if prefs.RolesEnforceEdits == "" {
			return "off"
		}
		return prefs.RolesEnforceEdits
	}
	if key == "roles.read_cap_lines" || key == "roles_read_cap_lines" {
		return strconv.Itoa(prefs.RolesReadCapLines)
	}
	if key == "roles.demotion_mode" || key == "roles_demotion_mode" {
		if prefs.RolesDemotionMode == "" {
			return "auto"
		}
		return prefs.RolesDemotionMode
	}
	if key == "roles.demotion_countdown_seconds" || key == "roles_demotion_countdown_seconds" {
		if prefs.RolesDemotionCountdownSeconds == 0 {
			return "8"
		}
		return strconv.Itoa(prefs.RolesDemotionCountdownSeconds)
	}
	if strings.HasPrefix(key, "roles.") {
		if strings.HasPrefix(key, "roles.tasks.") {
			return prefs.RolesTasks[strings.TrimPrefix(key, "roles.tasks.")]
		}
		return prefs.Roles[strings.TrimPrefix(key, "roles.")]
	}
	switch key {
	case "default_mode":
		return prefs.DefaultMode
	case "worker_mem_limit_mb":
		if prefs.WorkerMemLimitMB > 0 {
			return fmt.Sprintf("%d", prefs.WorkerMemLimitMB)
		}
		return ""
	case "attention_decay_hours":
		if prefs.AttentionDecayHours > 0 {
			return fmt.Sprintf("%d", prefs.AttentionDecayHours)
		}
		return ""
	case "build_slot_min_cpu_idle_percent":
		if prefs.BuildSlotMinCPUIdlePercent > 0 {
			return strconv.Itoa(prefs.BuildSlotMinCPUIdlePercent)
		}
		return strconv.Itoa(buildslot.DefaultMinCPUIdlePercent)
	case "build_slots":
		if prefs.BuildSlots > 0 {
			return fmt.Sprintf("%d", prefs.BuildSlots)
		}
		return ""
	case "workbench_pool_size":
		if prefs.WorkbenchPoolSize > 0 {
			return fmt.Sprintf("%d", prefs.WorkbenchPoolSize)
		}
		return ""
	case "max_fanout":
		if prefs.MaxFanout > 0 {
			return strconv.Itoa(prefs.MaxFanout)
		}
		return ""
	case "plan_human_hours_week":
		if prefs.PlanHumanHoursWeek > 0 {
			return strconv.Itoa(prefs.PlanHumanHoursWeek)
		}
		return ""
	case "a2a_enabled":
		if prefs.A2AEnabled {
			return "true"
		}
		return ""
	case "agent_account_switch":
		if prefs.AgentAccountSwitch {
			return "true"
		}
		return ""
	case "power_mode":
		if prefs.PowerMode {
			return "true"
		}
		return ""
	case "auto_resume_after_limit":
		return strconv.FormatBool(prefs.AutoResumeAfterLimitEnabled())
	case "fresh_chat_context":
		return strconv.FormatBool(prefs.FreshChatContextEnabled())
	case "chat_resume_pick":
		return prefs.ChatResumePick
	case "recipe_registry":
		return prefs.RecipeRegistry
	case "mcp_registry_url":
		return prefs.MCPRegistryURL
	case "github_client_id":
		return prefs.GitHubClientID
	case "plugin_max_failures":
		if prefs.PluginMaxFailures > 0 {
			return strconv.Itoa(prefs.PluginMaxFailures)
		}
		return ""
	case "home_widgets":
		return prefs.HomeWidgets
	case "focus_window":
		return prefs.FocusWindow
	case "roadmap_sync_poll_interval":
		return prefs.RoadmapSyncPollInterval
	case "promote_window_default":
		return prefs.PromoteWindowDefault
	case "chat_allow_override":
		if prefs.ChatAllowOverride {
			return "true"
		}
		return ""
	case "stash_guard_disabled":
		if prefs.StashGuardDisabled {
			return "true"
		}
		return ""
	case "lookout_cli_pins":
		return prefs.LookoutCLIPins
	case "lookout_cli_release_threshold":
		if prefs.LookoutCLIReleaseThreshold == 0 {
			return ""
		}
		return strconv.Itoa(prefs.LookoutCLIReleaseThreshold)
	case "lookout_nudge_disabled":
		if prefs.LookoutNudgeDisabled {
			return "true"
		}
		return ""
	case "dev_mode":
		if prefs.DevMode {
			return "true"
		}
		return ""
	case "local_llm_url":
		return prefs.LocalLLMURL
	case "local_llm_model":
		return prefs.LocalLLMModel
	case "local_llm_tier":
		return prefs.LocalLLMTier
	case "roadmap_store":
		return prefs.RoadmapStore
	case "statusline_format":
		return prefs.StatuslineFormat
	case "agent_name":
		return prefs.AgentName
	case "ntfy_topic":
		return prefs.NtfyTopic
	case "slack_webhook_url":
		return prefs.SlackWebhookURL
	case "linear_team_id":
		return prefs.LinearTeamID
	case "mcp_plugins":
		return prefs.MCPPlugins
	case "lang":
		return prefs.Lang
	case "autonomy":
		return prefs.Autonomy
	case "roadmap_design":
		return prefs.RoadmapDesign
	case "op_auto_integrate":
		return prefs.OpAutoIntegrate
	case "forge":
		return prefs.Forge
	case "interrupts":
		return support.InterruptsOrDefault(prefs.Interrupts)
	case "directive_sync":
		return support.DirectiveSyncOrDefault(prefs.DirectiveSync)
	case "recall_scope":
		return support.RecallScopeOrDefault(prefs.RecallScope)
	case "screenshot_sources":
		return support.ScreenshotSourcesOrDefault(prefs.ScreenshotSources)
	case "agent":
		return prefs.Agent
	case "privacy_owner_messages":
		if prefs.PrivacyOwnerMessages == "" {
			return "label"
		}
		return prefs.PrivacyOwnerMessages
	case "privacy_other_messages":
		if prefs.PrivacyOtherMessages == "" {
			return "label"
		}
		return prefs.PrivacyOtherMessages
	case "agent_format":
		return prefs.AgentFormat
	case "codex_service_tier":
		return prefs.CodexServiceTier
	case "team_briefs":
		return prefs.TeamBriefsMode()
	case "snooze_duration":
		return prefs.SnoozeDuration
	case "usage_auto_refresh":
		if prefs.UsageAutoRefresh {
			return "true"
		}
		return ""
	case "usage_refresh_interval":
		return prefs.UsageRefreshInterval
	case "attention_exclude_tags":
		// Listing display only (prefsListAll); the single-key `prefs
		// attention_exclude_tags` get path uses prefsGetAttentionExcludeTags
		// instead so it can disclose the resolved default. Here, nil stays ""
		// (prefsListAll's generic "(not set)"); a non-nil empty slice is
		// distinguished as "(none)" so it never reads the same as unset.
		switch {
		case prefs.AttentionExcludeTags == nil:
			return ""
		case len(prefs.AttentionExcludeTags) == 0:
			return "(none)"
		default:
			return strings.Join(prefs.AttentionExcludeTags, ",")
		}
	}
	return ""
}

func prefsSet(prefs *support.Preferences, key, value string) error {
	if key == "roles.super_floor" || key == "roles_super_floor" {
		if err := validateTierPref(key, value); err != nil {
			return err
		}
		prefs.RolesSuperFloor = value
		return nil
	}
	if key == "roles.enforce_edits" || key == "roles_enforce_edits" || key == "roles.read_cap_lines" || key == "roles_read_cap_lines" {
		if err := validateTierPref(key, value); err != nil {
			return err
		}
		if strings.HasSuffix(key, "enforce_edits") {
			prefs.RolesEnforceEdits = value
		} else {
			prefs.RolesReadCapLines, _ = strconv.Atoi(value)
		}
		return nil
	}
	if key == "roles.demotion_mode" || key == "roles_demotion_mode" {
		if err := validateTierPref(key, value); err != nil {
			return err
		}
		prefs.RolesDemotionMode = value
		return nil
	}
	if key == "roles.demotion_countdown_seconds" || key == "roles_demotion_countdown_seconds" {
		if err := validateTierPref(key, value); err != nil {
			return err
		}
		prefs.RolesDemotionCountdownSeconds, _ = strconv.Atoi(value)
		return nil
	}
	kp := lookupPref(key)
	if kp == nil {
		return fmt.Errorf("unknown preference %q", key)
	}
	if key == "roles_tasks" {
		var tasks map[string]string
		if err := json.Unmarshal([]byte(value), &tasks); err != nil || tasks == nil {
			return fmt.Errorf("roles_tasks must be a JSON object mapping task kinds to roles")
		}
		for kind, role := range tasks {
			if !roles.ValidTask(kind) {
				return fmt.Errorf("unknown task kind %q", kind)
			}
			if !roles.Role(role).Valid() {
				return fmt.Errorf("unknown role %q for task %s", role, kind)
			}
		}
		prefs.RolesTasks = tasks
		return nil
	}
	if strings.HasPrefix(key, "roles.") {
		if strings.HasPrefix(key, "roles.tasks.") {
			if !roles.Role(value).Valid() {
				return fmt.Errorf("unknown role %q", value)
			}
			if prefs.RolesTasks == nil {
				prefs.RolesTasks = make(map[string]string)
			}
			prefs.RolesTasks[strings.TrimPrefix(key, "roles.tasks.")] = value
			return nil
		}
		if _, err := roles.Parse(value); err != nil {
			return err
		}
		if prefs.Roles == nil {
			prefs.Roles = make(map[string]string)
		}
		prefs.Roles[strings.TrimPrefix(key, "roles.")] = value
		return nil
	}
	if len(kp.Valid) > 0 {
		valid := false
		for _, v := range kp.Valid {
			if v == value {
				valid = true
				break
			}
		}
		// recall_scope's Valid list names the bare "theater" literal (for
		// settingsTemplate's doc comment + the generic membership check
		// above), but an explicit NAMED theater ("theater:web-presence")
		// can't be enumerated there -- support.ValidRecallScopeValue is the
		// one place that pattern is recognized (see its own doc comment).
		if !valid && key == "recall_scope" && support.ValidRecallScopeValue(value) {
			valid = true
		}
		if !valid {
			sorted := append([]string{}, kp.Valid...)
			sort.Strings(sorted)
			hint := ""
			if key == "recall_scope" {
				hint = ", or theater:<name>"
			}
			return fmt.Errorf("invalid value %q for %s (valid: %s%s)",
				value, key, strings.Join(sorted, ", "), hint)
		}
	}
	switch key {
	case "require_mission":
		prefs.RequireMission = value == "true"
	case "squadron_claim_overlap_proceed":
		prefs.SquadronClaimOverlapProceed = value == "true"
	case "squadron_stop_without_asking":
		prefs.SquadronStopWithoutAsking = value == "true"
	case "carry_over_mode":
		if !support.ValidCarryOverMode(value) {
			return fmt.Errorf("invalid value %q for %s (want %s)", value, key, strings.Join(support.CarryOverModes, "|"))
		}
		prefs.CarryOverMode = value
	case "carry_over_limit":
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 1000000 {
			return fmt.Errorf("invalid value %q for %s (must be a message count from 1 to 1000000)", value, key)
		}
		prefs.CarryOverLimit = n
	case "compact_boundary_tokens", "compact_ceiling_tokens":
		n, err := strconv.Atoi(value)
		if err != nil || n < 10000 || n > 5000000 {
			return fmt.Errorf("invalid value %q for %s (must be a token count from 10000 to 5000000)", value, key)
		}
		if key == "compact_boundary_tokens" {
			prefs.CompactBoundaryTokens = n
		} else {
			prefs.CompactCeilingTokens = n
		}
	case "compact_idle_minutes":
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 1440 {
			return fmt.Errorf("invalid value %q for %s (must be a number of minutes from 1 to 1440)", value, key)
		}
		prefs.CompactIdleMinutes = n
	case "squadron_stale_minutes":
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 1440 {
			return fmt.Errorf("invalid value %q for %s (must be an integer from 1 to 1440)", value, key)
		}
		prefs.SquadronStaleMinutes = n
	case "lane_live_minutes":
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > support.LaneLiveMinutesLimit {
			return fmt.Errorf("invalid value %q for %s (must be an integer from 1 to %d)", value, key, support.LaneLiveMinutesLimit)
		}
		prefs.LaneLiveMinutes = n
	case "idle_lane_minutes":
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > support.IdleLaneMinutesLimit {
			return fmt.Errorf("invalid value %q for %s (must be a whole number of minutes from 1 to %d)", value, key, support.IdleLaneMinutesLimit)
		}
		prefs.IdleLaneMinutes = n
	case "lookout_cli_pins":
		if _, err := support.ParseCLIAutoUpdateAgents(value); err != nil {
			return fmt.Errorf("invalid %s: use unique exact standalone CLI IDs separated by commas", key)
		}
		prefs.LookoutCLIPins = value
	case "lookout_cli_release_threshold":
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 {
			return fmt.Errorf("invalid %s: use a non-negative integer", key)
		}
		prefs.LookoutCLIReleaseThreshold = n
	case "cli_auto_update":
		prefs.CLIAutoUpdate = value == "true"
	case "cli_auto_update_agents":
		if _, err := support.ParseCLIAutoUpdateAgents(value); err != nil {
			return err
		}
		prefs.CLIAutoUpdateAgents = value
	case "default_mode":
		prefs.DefaultMode = value
	case "worker_mem_limit_mb":
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 {
			return fmt.Errorf("invalid value %q for %s (must be a non-negative integer)", value, key)
		}
		prefs.WorkerMemLimitMB = n
	case "attention_decay_hours":
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 {
			return fmt.Errorf("invalid value %q for %s (must be a non-negative integer)", value, key)
		}
		prefs.AttentionDecayHours = n
	case "build_slot_min_cpu_idle_percent":
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 100 {
			return fmt.Errorf("invalid value %q for %s (must be an integer from 1 to 100)", value, key)
		}
		prefs.BuildSlotMinCPUIdlePercent = n
	case "build_slots":
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > buildslot.MaxSlots {
			return fmt.Errorf("invalid value %q for %s (must be an integer from 1 to %d)", value, key, buildslot.MaxSlots)
		}
		prefs.BuildSlots = n
	case "workbench_pool_size":
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > maxWorkbenchPool {
			return fmt.Errorf("invalid value %q for %s (must be an integer from 1 to %d)", value, key, maxWorkbenchPool)
		}
		prefs.WorkbenchPoolSize = n
	case "max_fanout":
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > support.MaxFanoutLimit {
			return fmt.Errorf("invalid value %q for %s (must be an integer from 1 to %d)", value, key, support.MaxFanoutLimit)
		}
		prefs.MaxFanout = n
	case "plan_human_hours_week":
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 || n > 168 {
			return fmt.Errorf("invalid value %q for %s (must be an integer from 1 to 168)", value, key)
		}
		prefs.PlanHumanHoursWeek = n
	case "a2a_enabled":
		prefs.A2AEnabled = value == "true"
	case "agent_account_switch":
		prefs.AgentAccountSwitch = value == "true"
	case "power_mode":
		prefs.PowerMode = value == "true"
	case "fresh_chat_context":
		enabled := value == "true"
		prefs.FreshChatContext = &enabled
	case "auto_resume_after_limit":
		enabled := value == "true" // knownPrefs.Valid already requires true|false
		prefs.AutoResumeAfterLimit = &enabled
	case "chat_resume_pick":
		prefs.ChatResumePick = value // SavePreferences validates the value
	case "recipe_registry":
		prefs.RecipeRegistry = strings.TrimRight(strings.TrimSpace(value), "/")
	case "mcp_registry_url":
		prefs.MCPRegistryURL = strings.TrimRight(strings.TrimSpace(value), "/")
	case "github_client_id":
		prefs.GitHubClientID = strings.TrimSpace(value)
	case "plugin_max_failures":
		n, err := strconv.Atoi(value)
		if err != nil || n < 1 {
			return fmt.Errorf("invalid plugin_max_failures (want a positive integer)")
		}
		prefs.PluginMaxFailures = n
	case "home_widgets":
		if err := support.ValidateHomeWidgets(value); err != nil {
			return err
		}
		prefs.HomeWidgets = value
	case "focus_window":
		prefs.FocusWindow = value // SavePreferences validates the duration
	case "roadmap_sync_poll_interval":
		prefs.RoadmapSyncPollInterval = value // SavePreferences validates the duration
	case "promote_window_default":
		prefs.PromoteWindowDefault = value // SavePreferences validates the duration
	case "chat_allow_override":
		prefs.ChatAllowOverride = value == "true"
	case "stash_guard_disabled":
		prefs.StashGuardDisabled = value == "true"
	case "lookout_nudge_disabled":
		prefs.LookoutNudgeDisabled = value == "true"
	case "dev_mode":
		prefs.DevMode = value == "true"
	case "local_llm_url":
		prefs.LocalLLMURL = value
	case "local_llm_model":
		prefs.LocalLLMModel = value
	case "local_llm_tier":
		prefs.LocalLLMTier = value
	case "roadmap_store":
		prefs.RoadmapStore = value
	case "statusline_format":
		prefs.StatuslineFormat = value
	case "agent_name":
		prefs.AgentName = value // SavePreferences validates length + single-line
	case "ntfy_topic":
		prefs.NtfyTopic = value
	case "slack_webhook_url":
		prefs.SlackWebhookURL = value // a reference; cmdPrefs already moved a raw URL to its 0600 file
	case "linear_team_id":
		prefs.LinearTeamID = value // SavePreferences validates the token
	case "mcp_plugins":
		prefs.MCPPlugins = value
	case "lang":
		prefs.Lang = value
	case "autonomy":
		prefs.Autonomy = value
	case "roadmap_design":
		prefs.RoadmapDesign = value
	case "op_auto_integrate":
		prefs.OpAutoIntegrate = value // knownPrefs.Valid already gated it to auto|manual
	case "forge":
		prefs.Forge = value // SavePreferences validates github|none
	case "interrupts":
		prefs.Interrupts = value // knownPrefs.Valid gates approvals|all
	case "directive_sync":
		prefs.DirectiveSync = value // SavePreferences validates ask|auto|off
	case "screenshot_sources":
		prefs.ScreenshotSources = value // knownPrefs.Valid gated it
	case "recall_scope":
		prefs.RecallScope = value // knownPrefs.Valid already gated it to fleet|project|project+general
	case "agent":
		prefs.Agent = value // knownPrefs.Valid already gated it to a real agent
	case "privacy_owner_messages":
		prefs.PrivacyOwnerMessages = value // knownPrefs.Valid gated it
	case "privacy_other_messages":
		prefs.PrivacyOtherMessages = value // knownPrefs.Valid gated it
	case "codex_service_tier":
		prefs.CodexServiceTier = value // knownPrefs.Valid gates default and priority
	case "agent_format":
		prefs.AgentFormat = value // knownPrefs.Valid gates the three canonical encodings
	case "team_briefs":
		prefs.TeamBriefs = value // knownPrefs.Valid gates on|preview|off
	case "snooze_duration":
		prefs.SnoozeDuration = value // SavePreferences validates the duration
	case "usage_auto_refresh":
		prefs.UsageAutoRefresh = value == "true"
	case "usage_refresh_interval":
		prefs.UsageRefreshInterval = value
	case "attention_exclude_tags":
		prefs.AttentionExcludeTags = parseAttentionExcludeTagsArg(value)
	}
	return nil
}

// parseAttentionExcludeTagsArg turns the CLI's single comma-separated value
// into the tri-state []string Preferences.AttentionExcludeTags expects: an
// empty (or whitespace-only) value becomes a non-nil EMPTY slice -- the
// explicit "exclude nothing" the owner just typed -- never nil (nil is
// reserved for --clear, "go back to inheriting the built-in default").
// Whitespace around each tag and any blank entry (a stray ",,") are dropped.
func parseAttentionExcludeTagsArg(value string) []string {
	out := []string{}
	if strings.TrimSpace(value) == "" {
		return out
	}
	for _, part := range strings.Split(value, ",") {
		if t := strings.TrimSpace(part); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func prefsClear(prefs *support.Preferences, key string) error {
	if key == "cli_auto_update" {
		prefs.CLIAutoUpdate = false
		return nil
	}
	if key == "require_mission" {
		prefs.RequireMission = false
		return nil
	}
	if key == "squadron_claim_overlap_proceed" {
		prefs.SquadronClaimOverlapProceed = false
		return nil
	}
	if key == "squadron_stop_without_asking" {
		prefs.SquadronStopWithoutAsking = false
		return nil
	}
	if key == "squadron_stale_minutes" {
		prefs.SquadronStaleMinutes = 0
		return nil
	}
	if key == "carry_over_mode" {
		prefs.CarryOverMode = ""
		return nil
	}
	if key == "carry_over_limit" {
		prefs.CarryOverLimit = 0
		return nil
	}
	switch key {
	case "compact_boundary_tokens":
		prefs.CompactBoundaryTokens = 0
		return nil
	case "compact_ceiling_tokens":
		prefs.CompactCeilingTokens = 0
		return nil
	case "compact_idle_minutes":
		prefs.CompactIdleMinutes = 0
		return nil
	}
	if key == "lane_live_minutes" {
		prefs.LaneLiveMinutes = 0
		return nil
	}
	if key == "idle_lane_minutes" {
		prefs.IdleLaneMinutes = 0
		return nil
	}
	if key == "cli_auto_update_agents" {
		prefs.CLIAutoUpdateAgents = ""
		return nil
	}
	if key == "roles.super_floor" || key == "roles_super_floor" {
		prefs.RolesSuperFloor = ""
		return nil
	}
	if key == "roles.enforce_edits" || key == "roles_enforce_edits" {
		prefs.RolesEnforceEdits = ""
		return nil
	}
	if key == "roles.read_cap_lines" || key == "roles_read_cap_lines" {
		prefs.RolesReadCapLines = 0
		return nil
	}
	if key == "roles.demotion_mode" || key == "roles_demotion_mode" {
		prefs.RolesDemotionMode = ""
		return nil
	}
	if key == "roles.demotion_countdown_seconds" || key == "roles_demotion_countdown_seconds" {
		prefs.RolesDemotionCountdownSeconds = 0
		return nil
	}
	if key == "roles_tasks" {
		prefs.RolesTasks = nil
		return nil
	}
	if strings.HasPrefix(key, "roles.") {
		if strings.HasPrefix(key, "roles.tasks.") {
			delete(prefs.RolesTasks, strings.TrimPrefix(key, "roles.tasks."))
		} else {
			delete(prefs.Roles, strings.TrimPrefix(key, "roles."))
		}
		return nil
	}
	switch key {
	case "default_mode":
		prefs.DefaultMode = ""
	case "worker_mem_limit_mb":
		prefs.WorkerMemLimitMB = 0
	case "attention_decay_hours":
		prefs.AttentionDecayHours = 0
	case "build_slot_min_cpu_idle_percent":
		prefs.BuildSlotMinCPUIdlePercent = 0
	case "build_slots":
		prefs.BuildSlots = 0
	case "workbench_pool_size":
		prefs.WorkbenchPoolSize = 0
	case "max_fanout":
		prefs.MaxFanout = 0
	case "plan_human_hours_week":
		prefs.PlanHumanHoursWeek = 0
	case "a2a_enabled":
		prefs.A2AEnabled = false
	case "agent_account_switch":
		prefs.AgentAccountSwitch = false
	case "power_mode":
		prefs.PowerMode = false
	case "auto_resume_after_limit":
		prefs.AutoResumeAfterLimit = nil
	case "fresh_chat_context":
		prefs.FreshChatContext = nil
	case "chat_resume_pick":
		prefs.ChatResumePick = ""
	case "recipe_registry":
		prefs.RecipeRegistry = ""
	case "mcp_registry_url":
		prefs.MCPRegistryURL = ""
	case "github_client_id":
		prefs.GitHubClientID = ""
	case "plugin_max_failures":
		prefs.PluginMaxFailures = 0
	case "home_widgets":
		prefs.HomeWidgets = ""
	case "focus_window":
		prefs.FocusWindow = ""
	case "roadmap_sync_poll_interval":
		prefs.RoadmapSyncPollInterval = ""
	case "promote_window_default":
		prefs.PromoteWindowDefault = ""
	case "chat_allow_override":
		prefs.ChatAllowOverride = false
	case "stash_guard_disabled":
		prefs.StashGuardDisabled = false
	case "lookout_cli_pins":
		prefs.LookoutCLIPins = ""
	case "lookout_cli_release_threshold":
		prefs.LookoutCLIReleaseThreshold = 0
	case "lookout_nudge_disabled":
		prefs.LookoutNudgeDisabled = false
	case "dev_mode":
		prefs.DevMode = false
	case "local_llm_url":
		prefs.LocalLLMURL = ""
	case "local_llm_model":
		prefs.LocalLLMModel = ""
	case "local_llm_tier":
		prefs.LocalLLMTier = ""
	case "roadmap_store":
		prefs.RoadmapStore = ""
	case "statusline_format":
		prefs.StatuslineFormat = ""
	case "agent_name":
		prefs.AgentName = ""
	case "ntfy_topic":
		prefs.NtfyTopic = ""
	case "slack_webhook_url":
		prefs.SlackWebhookURL = ""
	case "linear_team_id":
		prefs.LinearTeamID = ""
	case "mcp_plugins":
		prefs.MCPPlugins = ""
	case "lang":
		prefs.Lang = ""
	case "autonomy":
		prefs.Autonomy = ""
	case "roadmap_design":
		prefs.RoadmapDesign = ""
	case "op_auto_integrate":
		prefs.OpAutoIntegrate = ""
	case "forge":
		prefs.Forge = ""
	case "interrupts":
		prefs.Interrupts = ""
	case "directive_sync":
		prefs.DirectiveSync = ""
	case "screenshot_sources":
		prefs.ScreenshotSources = ""
	case "recall_scope":
		prefs.RecallScope = ""
	case "agent":
		prefs.Agent = ""
	case "privacy_owner_messages":
		prefs.PrivacyOwnerMessages = ""
	case "privacy_other_messages":
		prefs.PrivacyOtherMessages = ""
	case "codex_service_tier":
		prefs.CodexServiceTier = ""
	case "agent_format":
		prefs.AgentFormat = ""
	case "team_briefs":
		prefs.TeamBriefs = ""
	case "snooze_duration":
		prefs.SnoozeDuration = ""
	case "usage_auto_refresh":
		prefs.UsageAutoRefresh = false
	case "usage_refresh_interval":
		prefs.UsageRefreshInterval = ""
	case "attention_exclude_tags":
		prefs.AttentionExcludeTags = nil // back to inheriting the built-in default
	}
	return nil
}

func isKnownPref(key string) bool {
	return lookupPref(key) != nil
}

// prefsJSON emits configured settings, not environment overrides, as the JSON
// wire form the menubar reads via `commandem prefs --json`. Includes the file
// path so the app can open it in its editor.
func prefsJSON(prefs support.Preferences) int {
	return emitJSON(struct {
		Path     string              `json:"path"`
		Settings support.Preferences `json:"settings"`
	}{
		Path:     support.SettingsPath(),
		Settings: prefs,
	})
}

// prefsEdit opens settings.toml in $VISUAL/$EDITOR (falling back to vi),
// seeding a documented, all-keys-commented template when the file is absent so
// a first-time editor sees every option. After the editor exits it re-parses
// the file and warns (without discarding it) on a syntax error.
func prefsEdit() int {
	path := support.SettingsPath()
	if path == "" {
		fmt.Fprintln(os.Stderr, "commandem: could not determine settings path.")
		return 1
	}
	if _, err := os.Stat(path); errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(support.Dir(), 0o755); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if err := os.WriteFile(path, []byte(settingsTemplate()), 0o644); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
	}
	editor := firstNonEmpty(os.Getenv("VISUAL"), os.Getenv("EDITOR"), "vi")
	// Route through the shell so an editor with args ("code -w") works, like
	// git does. The path is quoted because the macOS support dir contains a
	// space ("Application Support").
	c := exec.Command("/bin/sh", "-c", fmt.Sprintf(`%s "%s"`, editor, path))
	c.Stdin, c.Stdout, c.Stderr = os.Stdin, os.Stdout, os.Stderr
	if err := c.Run(); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: editor exited: %v\n", err)
		return 1
	}
	if _, err := support.LoadPreferences(); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: warning: %v (the file was saved, but commandem can't parse it yet)\n", err)
		return 1
	}
	fmt.Printf("commandem: saved %s\n", path)
	return 0
}

// settingsTemplate renders the seeded settings.toml: every known key as a
// commented example with its description, generated from knownPrefs so it can't
// drift from the real key set.
func settingsTemplate() string {
	var b strings.Builder
	b.WriteString("# commandem settings (TOML). Every key is optional; a missing or commented\n")
	b.WriteString("# key means the built-in default applies. Uncomment and edit to override.\n")
	b.WriteString("# List keys: `commandem prefs`   Set one: `commandem prefs <key> <value>`\n\n")
	for _, kp := range knownPrefs {
		b.WriteString("# " + kp.Desc + "\n")
		if len(kp.Valid) > 0 {
			b.WriteString("# valid: " + strings.Join(kp.Valid, " | ") + "\n")
		}
		b.WriteString("# " + kp.Key + " = " + prefsTemplateExample(kp.Key) + "\n\n")
	}
	return b.String()
}

// prefsTemplateExample returns a placeholder value for a key, typed so the
// commented example is valid TOML if uncommented.
func prefsTemplateExample(key string) string {
	switch key {
	case "cli_auto_update", "require_mission", "squadron_claim_overlap_proceed", "squadron_stop_without_asking":
		return "false"
	case "squadron_stale_minutes":
		return "10"
	case "carry_over_limit":
		return strconv.Itoa(support.CarryOverDefaultLimit)
	case "compact_boundary_tokens":
		return strconv.Itoa(support.CompactBoundaryDefaultTokens)
	case "compact_ceiling_tokens":
		return strconv.Itoa(support.CompactCeilingDefaultTokens)
	case "compact_idle_minutes":
		return strconv.Itoa(support.CompactIdleDefaultMinutes)
	case "lane_live_minutes":
		return strconv.Itoa(lanelive.DefaultMinutes)
	case "idle_lane_minutes":
		return strconv.Itoa(rules.AdmIdleLaneMinutes)
	case "auto_resume_after_limit", "fresh_chat_context":
		return "true"
	case "worker_mem_limit_mb", "attention_decay_hours":
		return "0"
	case "build_slot_min_cpu_idle_percent":
		return "20"
	case "build_slots":
		return "2"
	case "workbench_pool_size":
		return "4"
	case "max_fanout":
		return "6"
	case "attention_exclude_tags":
		return `["research-fixture"]`
	default:
		return `""`
	}
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if v != "" {
			return v
		}
	}
	return ""
}

func lookupPref(key string) *struct {
	Key   string
	Desc  string
	Valid []string
} {
	for i := range knownPrefs {
		if knownPrefs[i].Key == key {
			return &knownPrefs[i]
		}
	}
	return nil
}

func validateTierPref(key, value string) error {
	if strings.HasSuffix(key, "super_floor") {
		if value != "hard" && value != "moderate" && value != "off" {
			return fmt.Errorf("roles.super_floor must be hard|moderate|off")
		}
		return nil
	}
	if strings.HasSuffix(key, "demotion_mode") {
		if value != "ask" && value != "auto" && value != "never" {
			return fmt.Errorf("roles.demotion_mode must be ask|auto|never")
		}
		return nil
	}
	if strings.HasSuffix(key, "demotion_countdown_seconds") {
		n, err := strconv.Atoi(value)
		if err != nil || n < 3 || n > 30 {
			return fmt.Errorf("roles.demotion_countdown_seconds must be an integer between 3 and 30")
		}
		return nil
	}
	if strings.HasSuffix(key, "enforce_edits") {
		if value != "off" && value != "delegate" {
			return fmt.Errorf("roles.enforce_edits must be off|delegate")
		}
	} else {
		n, err := strconv.Atoi(value)
		if err != nil || n < 0 {
			return fmt.Errorf("roles.read_cap_lines must be a non-negative integer")
		}
	}
	return nil
}
