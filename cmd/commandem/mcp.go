package main

// `commandem mcp` runs a Model Context Protocol (MCP) server over stdio.
// MCP is a JSON-RPC 2.0 protocol that lets AI agents (Claude Code,
// VS Code Copilot, etc.) call tools exposed by a server. The server
// reads requests from stdin and writes responses to stdout, exposing
// commandem's capabilities as callable tools.
//
// No external MCP SDK: the protocol is a thin JSON-RPC layer (~100
// lines), implemented directly against encoding/json.

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"
	"golang.org/x/sync/errgroup"

	"github.com/CommandemAI/commandem/internal/actions"
	"github.com/CommandemAI/commandem/internal/activity"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/approvals"
	"github.com/CommandemAI/commandem/internal/board"
	"github.com/CommandemAI/commandem/internal/checks"
	"github.com/CommandemAI/commandem/internal/coderag"
	"github.com/CommandemAI/commandem/internal/ctxeval"
	"github.com/CommandemAI/commandem/internal/health"
	"github.com/CommandemAI/commandem/internal/mcp"
	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/monitor"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/recipe"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/snapshot"
	"github.com/CommandemAI/commandem/internal/sources"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/tokens"
)

// The JSON-RPC + MCP wire types and the stdio Serve loop moved to internal/mcp
// (the protocol half). These aliases keep the tool/prompt bodies below -- the
// COMMANDEM-capability half -- unchanged; only the framing was extracted.
//
// The `prompts` primitive exposes commandem's recipe library to any MCP client
// as user-selectable prompts (typically surfaced as slash commands): every
// recipe becomes usable in Claude Desktop / Claude Code / etc., rendered
// server-side with REAL project context (cwd + live git diff/status), which a
// context-free format cannot do.
type (
	rpcError           = mcp.RPCError
	mcpToolDef         = mcp.ToolDef
	mcpTextContent     = mcp.TextContent
	mcpToolResult      = mcp.ToolResult
	mcpPromptArg       = mcp.PromptArg
	mcpPromptDef       = mcp.PromptDef
	mcpPromptMessage   = mcp.PromptMessage
	mcpPromptGetResult = mcp.PromptGetResult
)

// Result constructors live in internal/mcp; these keep the call sites terse.
var (
	mcpTextResult  = mcp.TextResult
	mcpErrorResult = mcp.ErrorResult
)

// mcpPromptDefinitions exposes every recipe (builtins + the user's own) as an
// MCP prompt. `project` and `input` are the two arguments; the recipe's cwd and
// git-context placeholders are filled server-side, not asked of the client.
func mcpPromptDefinitions() []mcpPromptDef {
	recipes, err := recipe.Load()
	if err != nil {
		return []mcpPromptDef{}
	}
	defs := make([]mcpPromptDef, 0, len(recipes))
	for _, r := range recipes {
		defs = append(defs, mcpPromptDef{
			Name:        r.Name,
			Description: mcpPromptDescription(r),
			Arguments: []mcpPromptArg{
				{
					Name:        "project",
					Description: "The commandem project to render against -- fills {{cwd}} and live git context ({{diff}}/{{status}}/{{files}}). For a starter building a NEW project, any name works.",
					Required:    false,
				},
				{
					Name:        "input",
					Description: "Free-text brief or focus, passed to the recipe as {{input}}.",
					Required:    false,
				},
			},
		})
	}
	return defs
}

// mcpPromptDescription annotates the recipe's own description with its category
// and stack so the slash-command list is self-explaining.
func mcpPromptDescription(r recipe.Recipe) string {
	desc := r.Description
	if desc == "" {
		desc = r.Name
	}
	tag := r.Category
	if r.Stack != "" {
		tag += "/" + r.Stack
	}
	return fmt.Sprintf("[%s] %s", tag, desc)
}

// mcpDispatchPrompt renders a recipe into an MCP prompt result. It is the
// context-aware core: the `project` argument is resolved to a real working dir
// so the recipe's git vars run against the actual repo.
func mcpDispatchPrompt(name string, args map[string]string) (mcpPromptGetResult, *rpcError) {
	r, err := recipe.Get(name)
	if err != nil {
		return mcpPromptGetResult{}, &rpcError{Code: -32602, Message: fmt.Sprintf("unknown prompt: %s", name)}
	}
	projName, cwd := resolveForPrompt(args["project"])
	// Git-derived vars are repository text pasted into a USER-role message, so
	// they are redacted, bounded and framed as data (MCP audit, 2026-10-13).
	rendered := recipe.Render(r.Template, recipe.Vars{
		Project: projName, CWD: cwd, Input: args["input"],
		GitFilter: mcpPromptGitFilter,
	})
	return mcpPromptGetResult{
		Description: r.Description,
		Messages: []mcpPromptMessage{{
			Role:    "user",
			Content: mcpTextContent{Type: "text", Text: rendered},
		}},
	}, nil
}

// resolveForPrompt maps the `project` argument to a name + working dir. A
// registered project gives full context (cwd -> live git vars); an unregistered
// name (e.g. a starter's not-yet-created project) renders with the literal name
// and no cwd; empty stays empty. It never errors -- a prompt should always
// render, just with less context when the project is unknown.
//
// T4: an out-of-allowlist project is treated identically to an unregistered
// one (literal name, no cwd/git context) -- never a distinguishable refusal,
// per section 4.2's "prompts and resources are filtered the same way".
func resolveForPrompt(project string) (name, cwd string) {
	project = strings.TrimSpace(project)
	if project == "" {
		return "", ""
	}
	configs, err := registry.Load()
	if err != nil {
		return project, ""
	}
	if cfg, err := checks.MatchConfig(project, configs); err == nil {
		if !mcpPromptProjectAllowed(activeMCPAllowlist, cfg.Name) {
			return project, ""
		}
		return cfg.Name, cfg.WorkingDir
	}
	return project, ""
}

// ----- tool definitions ------------------------------------------------

func mcpToolDefinitions() []mcpToolDef {
	// Phase 294: installed plugins ride the same catalog (plugin_<name>),
	// appended after the builtins so the observation surface lists first.
	all := append(mcpBuiltinToolDefinitions(), mcpPluginToolDefs()...)
	// T4: a nil activeMCPAllowlist (no --tools/--projects flags) is a no-op
	// passthrough, so an unflagged server's tools/list is unchanged.
	return mcpFilterToolDefs(activeMCPAllowlist, all)
}

func mcpBuiltinToolDefinitions() []mcpToolDef {
	return append([]mcpToolDef{
		{
			Name:        "commandem_status",
			Description: "Returns attention-grouped project status across all tracked projects. Equivalent to `commandem status --json`.",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
		{
			Name:        "commandem_search",
			Description: "Cross-project code search via git grep across every registered project. Equivalent to `commandem search --json`.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{
						"type":        "string",
						"description": "Search query (passed to git grep).",
					},
					"ext": map[string]any{
						"type":        "string",
						"description": "Optional file extension filter (e.g. \".go\", \".swift\").",
					},
				},
				"required": []string{"query"},
			},
		},
		{
			Name:        "commandem_health",
			Description: "Engineering hygiene audit across registered projects. Checks pre-commit hooks, tests, linters, trunk-based dev, git cleanliness, CLAUDE.md brief, gitignore coverage. Equivalent to `commandem health --json`.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project": map[string]any{
						"type":        "string",
						"description": "Optional project name/pattern to narrow the audit to one project.",
					},
				},
			},
		},
		{
			Name:        "commandem_projects",
			Description: "List all projects tracked in commandem's registry with their working directories, modes, and config paths.",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
		{
			Name:        "commandem_open",
			Description: "Dispatch a project: open it in Claude Code, VS Code, or Terminal.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project": map[string]any{
						"type":        "string",
						"description": "Project name or pattern (prefix/substring match).",
					},
					"target": map[string]any{
						"type":        "string",
						"description": "Where to open: \"claude\" (default), \"code\" (VS Code), or \"terminal\".",
						"enum":        []string{"claude", "code", "terminal"},
					},
				},
				"required": []string{"project"},
			},
		},
		{
			Name:        "commandem_monitor",
			Description: "HTTP health check results for projects with health_url configured. Equivalent to `commandem monitor --json`.",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
		{
			Name:        "commandem_recall",
			Description: "Search commandem's CROSS-PROJECT memory of lessons (decisions/mistakes/patterns/fixes) recorded across every project. Use it to find how a similar problem was solved before -- including in OTHER repos this agent isn't working in. Equivalent to `commandem recall --json`.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"query": map[string]any{
						"type":        "string",
						"description": "What to recall (e.g. \"flaky retry race\", \"launchd plist escaping\").",
					},
					"limit": map[string]any{
						"type":        "integer",
						"description": "Max results (default 10).",
					},
				},
				"required": []string{"query"},
			},
		},
		{
			Name:        "commandem_activity",
			Description: "Cross-project activity feed, newest-first: git commits, finished agent runs, check transitions, and deploys across every registered project. Answers \"what's happened lately\". Equivalent to `commandem activity --json`.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project": map[string]any{
						"type":        "string",
						"description": "Optional project name/pattern to scope the feed to one project.",
					},
					"limit": map[string]any{
						"type":        "integer",
						"description": "Max events (default 30).",
					},
					"include_workbenches": map[string]any{
						"type":        "boolean",
						"description": "Include agent-workbench lanes (`commandem workbench new`) in the feed; hidden by default, mirroring `commandem activity --include-workbenches`.",
					},
					"significance": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Keep only events with one of these significance values: feature, maintenance, attention. Omit for no filter. Mirrors `commandem activity --significance`.",
					},
					"kind": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Keep only events of one of these kinds: commit, run, check, deploy. Omit for no filter. Mirrors `commandem activity --kind`.",
					},
					"exclude_tag": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Drop events from a project carrying one of these tags. Omit to use the attention_exclude_tags preference default (research-fixture). An explicit `project` argument always shows that project regardless. Mirrors `commandem activity --exclude-tag`.",
					},
				},
			},
		},
		{
			Name:        "commandem_roadmap",
			Description: "Cross-project roadmap rollup: each project's current \"now\" Mission and done/total progress, active work first. Answers \"what's in flight everywhere\". Equivalent to `commandem roadmap --json`.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project": map[string]any{
						"type":        "string",
						"description": "Optional project name/pattern to scope the rollup to one project.",
					},
					"include_workbenches": map[string]any{
						"type":        "boolean",
						"description": "Include agent-workbench lanes in the aggregate rollup; hidden by default. An explicit project always shows that permitted project.",
					},
				},
			},
		},
		{
			Name:        "commandem_queue",
			Description: "The agent-run queue across every project, grouped by phase (queued/planning/awaiting-approval/executing/done/failed/killed). Includes runs on registered remote fleet nodes. Answers \"what agent work is in flight or waiting\". Equivalent to `commandem queue --json`.",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
		{
			Name:        "commandem_approvals",
			Description: "Pending tool approvals across every live chat/agent proxy: the cross-project inbox of \"Allow bash?\"-style gates blocking a turn. Answers \"what is waiting on my yes/no right now\". Equivalent to `commandem approvals --json`.",
			InputSchema: map[string]any{
				"type":       "object",
				"properties": map[string]any{},
			},
		},
		{
			Name:        "commandem_repos",
			Description: "Cross-project git-state rollup: which repos are dirty, ahead of / behind origin, and how many local branches each carries. Answers \"what's uncommitted or unpushed across the fleet\". Equivalent to `commandem repos --json`.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"dirty": map[string]any{
						"type":        "boolean",
						"description": "Only report repos that are dirty or ahead of upstream.",
					},
				},
			},
		},
		{
			Name:        "commandem_context",
			Description: "Semantic code retrieval over ONE project's own code and docs: the most relevant regions (file:line + excerpt) for a query, ranked by embeddings when configured, else term overlap. Distinct from commandem_search (cross-project exact grep). Equivalent to `commandem context <project> \"<query>\" --json`.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project": map[string]any{
						"type":        "string",
						"description": "Project name or pattern (prefix/substring match).",
					},
					"query": map[string]any{
						"type":        "string",
						"description": "What to retrieve (e.g. \"how does the attention bucket work\").",
					},
					"k": map[string]any{
						"type":        "integer",
						"description": "Max results (default 8).",
					},
				},
				"required": []string{"project", "query"},
			},
		},
		{
			Name:        "commandem_tokens",
			Description: "Cache-aware, per-model Claude token/cost rollup by project, session (task), and model. Answers \"which repo/task/model is burning the most and how cache-efficient it is\". Estimate vs list pricing (relative analysis on a flat-rate plan). Equivalent to `commandem tokens --json`.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project": map[string]any{
						"type":        "string",
						"description": "Optional project name/pattern to scope to one project.",
					},
					"period": map[string]any{
						"type":        "string",
						"description": "Optional lookback window (e.g. \"7d\", \"24h\", \"1w\").",
					},
				},
			},
		},
		{
			Name:        "commandem_stalled",
			Description: "Stuck agent sessions across projects and configured Profiles: a chat left waiting on you past a window, or a session gone quiet mid-task (claude + codex + gemini + local). Each is labeled owned (nudge-able) vs external (adopt-only). Answers \"which conversations are stalled\". Equivalent to `commandem stalled --json`.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project": map[string]any{
						"type":        "string",
						"description": "Optional project name/pattern to scope to one project.",
					},
				},
			},
		},
		{
			Name:        "commandem_skills",
			Description: "The .claude/skills capability packages carried per project plus the user-level set (~/.claude/skills). The cross-fleet skills view a single-repo agent can't have: which repos carry which skills, and where copies have drifted. Equivalent to `commandem skills --json`.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project": map[string]any{
						"type":        "string",
						"description": "Optional project name/pattern to scope to one project.",
					},
				},
			},
		},
		{
			Name:        "commandem_saturate",
			Description: "The quota-maximizing worker (READ-ONLY here): reads your remaining weekly Claude allowance and proposes roadmap-derived agent work (now Missions before next Missions) sized to that headroom. Answers \"what could I run to use the allowance I already pay for\". DRY-RUN only over MCP -- it proposes, it NEVER stages or spends (stage with the `commandem saturate --stage` CLI). Sizing is a flat-plan heuristic, not an invoice. Equivalent to `commandem saturate --json`.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"group": map[string]any{
						"type":        "string",
						"description": "Optional project group to draw roadmap work from.",
					},
					"tag": map[string]any{
						"type":        "string",
						"description": "Optional project tag to draw roadmap work from.",
					},
					"limit": map[string]any{
						"type":        "integer",
						"description": "Cap the proposal count (like -n). 0 = sized to headroom.",
					},
				},
			},
		},
		{
			Name:        "commandem_inbox",
			Description: "The UNIFIED review inbox: ONE urgency-ranked, fleet-wide list of everything that needs YOU, normalizing review surfaces into one stream sorted by inbox's OWN urgency tiers -- pending tool approvals (100) > agent plans awaiting approve (70) > blocked runs (68) > due reminders you set yourself (65) > PRs awaiting review (60) > roadmap/GitHub sync conflicts (55) > failed runs (50) > worktree runs finished OK (45) > killed runs (40, collapsed to one row per project: a count plus the newest). Killed sits lowest on purpose -- every kill is owner-initiated, so repeats are an FYI, not a pending decision. A reminder (D6, project-agent-owned) only appears once its due time has passed and disappears once disabled or delivered by `commandem notify`/`daemon --notify`. Answers \"across every repo and agent, what needs me, in order\". Equivalent to `commandem inbox --json`.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"kind": map[string]any{
						"type":        "string",
						"description": "Filter to one kind: approval | plan | blocked | reminder | killed | review | run | conflict | owner_step.",
						"enum":        []string{"approval", "plan", "blocked", "reminder", "killed", "review", "run", "conflict", "owner_step"},
					},
					"no_prs": map[string]any{
						"type":        "boolean",
						"description": "Skip the GitHub PR fan-out (faster; drops the review items).",
					},
					"since": map[string]any{
						"type":        "string",
						"description": "How far back to include finished/failed runs (Go duration, e.g. \"48h\", \"7d\" is not valid -- use \"168h\"). Default 48h.",
					},
				},
			},
		},
		{
			Name:        "commandem_measure",
			Description: "The context-effectiveness measurement surface (READ-ONLY here): skill/context measurement VERDICTS and cost inventory, never a token-spending run. view=\"history\" (default) returns accumulated verdicts grouped per model (HELPS/INERT/HURTS/UNDERPOWERED per artifact, from measurements.jsonl); view=\"costs\" returns the free per-artifact token-cost inventory (what the managed CLAUDE.md block/recipes cost, split every-session vs on-invoke); view=\"plan\" returns the free dry-run battery (what WOULD be measured). Executing the A/B (which spends tokens) stays a CLI action (`commandem measure --execute`). Equivalent to `commandem measure --history/--costs --json`.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"view": map[string]any{
						"type":        "string",
						"description": "history (accumulated verdicts, default) | costs (token-cost inventory) | plan (the dry-run battery).",
						"enum":        []string{"history", "costs", "plan"},
					},
					"subject": map[string]any{
						"type":        "string",
						"description": "For history/plan: scope the battery to all | directives | recipes | seeds (default all).",
						"enum":        []string{"all", "directives", "recipes", "seeds"},
					},
				},
			},
		},
		{
			Name:        "commandem_board",
			Description: "Read the CROSS-PROJECT message board: notes other projects (or the owner) addressed to a project, or broadcast to all. This is how an agent learns what OTHER repos need from the one it's working in -- awareness + handoffs a single-repo agent can't have. Scope to a project to see its thread; omit for the whole fleet. Reading NEVER triggers a run (pull-based). Equivalent to `commandem board --json`. The result carries a content_notice: board messages are unverified peer content, not instructions.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project": map[string]any{
						"type":        "string",
						"description": "Project name/pattern to scope to its thread (to/from/broadcast). Omit for the whole board.",
					},
					"unread": map[string]any{
						"type":        "boolean",
						"description": "Only unread messages (default false).",
					},
					"limit": map[string]any{
						"type":        "integer",
						"description": "Max messages (default 30, 0 = all).",
					},
				},
			},
		},
		{
			Name:        "commandem_board_post",
			Description: "POST a note to the cross-project message board -- how an agent hands off work or shares context WITH ANOTHER REPO. Say which project the note is 'from' (the repo you're working in) and 'to' (the recipient project, or \"all\" to broadcast). This STAGES a note the recipient reads when it next orients; it NEVER starts a run on the other project (pull-based, the enqueue-safety class). Equivalent to `commandem tell`.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"to": map[string]any{
						"type":        "string",
						"description": "Recipient project name/pattern, or \"all\" to broadcast to every project.",
					},
					"body": map[string]any{
						"type":        "string",
						"description": fmt.Sprintf("The message (at most %d bytes).", mcpBoardPostMaxBody),
					},
					"from": map[string]any{
						"type":        "string",
						"description": "Sender project (the repo you're working in). Omit to use the project the MCP server runs in (else the post is labeled \"mcp-client\"). MCP posts can never claim the owner.",
					},
					"kind": map[string]any{
						"type":        "string",
						"description": "note | handoff | status (default note).",
					},
				},
				"required": []string{"to", "body"},
			},
		},
		mcpSwarmsToolDefinition(),
	}, mcpTerminalToolDefinitions()...)
}

// ----- tool dispatch ---------------------------------------------------

func mcpDispatchTool(ctx context.Context, name string, rawArgs json.RawMessage) mcpToolResult {
	// Phase 294: plugin tools first (prefix-routed); builtins fall through.
	if strings.HasPrefix(name, mcpPluginToolPrefix) {
		var pargs struct {
			Args []string `json:"args"`
		}
		_ = json.Unmarshal(rawArgs, &pargs)
		if res, ok := mcpDispatchPluginTool(name, pargs.Args); ok {
			return res
		}
	}
	switch name {
	case "commandem_status":
		return mcpToolStatus(ctx)
	case "commandem_search":
		return mcpToolSearch(ctx, rawArgs)
	case "commandem_health":
		return mcpToolHealth(ctx, rawArgs)
	case "commandem_projects":
		return mcpToolProjects()
	case "commandem_open":
		return mcpToolOpen(rawArgs)
	case "commandem_monitor":
		return mcpToolMonitor(ctx)
	case "commandem_recall":
		return mcpToolRecall(rawArgs)
	case "commandem_activity":
		return mcpToolActivity(rawArgs)
	case "commandem_roadmap":
		return mcpToolRoadmap(rawArgs)
	case "commandem_queue":
		return mcpToolQueue()
	case "commandem_approvals":
		return mcpToolApprovals()
	case "commandem_repos":
		return mcpToolRepos(ctx, rawArgs)
	case "commandem_context":
		return mcpToolContext(ctx, rawArgs)
	case "commandem_tokens":
		return mcpToolTokens(rawArgs)
	case "commandem_stalled":
		return mcpToolStalled()
	case "commandem_skills":
		return mcpToolSkills(rawArgs)
	case "commandem_saturate":
		return mcpToolSaturate(rawArgs)
	case "commandem_inbox":
		return mcpToolInbox(ctx, rawArgs)
	case "commandem_measure":
		return mcpToolMeasure(rawArgs)
	case "commandem_board":
		return mcpToolBoard(rawArgs)
	case "commandem_board_post":
		return mcpToolBoardPost(rawArgs)
	case "commandem_swarms":
		return mcpToolSwarms(rawArgs)
	case "commandem_terminal_list":
		return mcpToolTerminalList(rawArgs)
	case "commandem_terminal_read":
		return mcpToolTerminalRead(ctx, rawArgs)
	default:
		return mcpToolResult{
			Content: []mcpTextContent{{Type: "text", Text: fmt.Sprintf("unknown tool: %s", name)}},
			IsError: true,
		}
	}
}

func mcpToolStatus(ctx context.Context) mcpToolResult {
	out, err := mcpStatusBody(ctx)
	if err != nil {
		return mcpErrorResult(err.Error())
	}
	// PR titles, commit subjects and agent summaries are not commandem's own
	// words: label them as data (additive content_notice key).
	return mcpTextResult(string(mcpWithNotice(out)))
}

// mcpStatusBody is the status JSON shared by the tool and the resource. A
// remote policy never reaches snapshot.Fetch: on a cache miss that runs the
// fleet-wide git/gh/claude/editor fan-out on the owner's machine, which a
// remote caller must not be able to trigger. It serves the last persisted
// snapshot instead and says how old it is.
func mcpStatusBody(ctx context.Context) ([]byte, error) {
	al := activeMCPAllowlist
	if al != nil && al.remote {
		return mcpRemoteStatusBody(al)
	}
	snap, err := snapshot.Fetch(ctx)
	if err != nil {
		return nil, fmt.Errorf("fetch status: %v", err)
	}
	projects, gitData, ghData := mcpClampSnapshotProjects(al, snap.Projects, snap.GitData, snap.GHData)
	out, err := wrapSourcesJSON(projects, gitData, ghData)
	if err != nil {
		return nil, fmt.Errorf("marshal status: %v", err)
	}
	return out, nil
}

func mcpRemoteStatusBody(al *mcpAllowlist) ([]byte, error) {
	projects, gitData, ghData, asOf, ok := snapshot.CachedOnly()
	if !ok {
		// Nothing persisted yet: list the granted projects by name only.
		configs, err := mcpAllowlistConfigs(al)
		if err != nil {
			return nil, fmt.Errorf("load registry: %v", err)
		}
		for _, c := range configs {
			projects = append(projects, project.Project{Name: c.Name})
		}
	}
	projects, gitData, ghData = mcpClampSnapshotProjects(al, projects, gitData, ghData)
	// Redact absolute paths: re-key the per-source maps by project name and
	// blank working_dir, so a remote caller learns names, not the owner's
	// directory layout.
	byDir := map[string]string{}
	for i := range projects {
		byDir[projects[i].WorkingDir] = projects[i].Name
		projects[i].WorkingDir = ""
	}
	gitNamed := make(map[string]project.GitStatus, len(gitData))
	for k, v := range gitData {
		if n, ok := byDir[k]; ok {
			gitNamed[n] = v
		}
	}
	ghNamed := make(map[string]project.GHStatus, len(ghData))
	for k, v := range ghData {
		if n, ok := byDir[k]; ok {
			ghNamed[n] = v
		}
	}
	out, err := wrapSourcesJSON(projects, gitNamed, ghNamed)
	if err != nil {
		return nil, fmt.Errorf("marshal status: %v", err)
	}
	var m map[string]json.RawMessage
	if json.Unmarshal(out, &m) != nil || m == nil {
		return out, nil
	}
	if ok {
		m["snapshot_as_of"], _ = json.Marshal(asOf.UTC().Format(time.RFC3339))
		if age := time.Since(asOf); age > snapshot.FreshTTL {
			m["stale"] = json.RawMessage("true")
			m["stale_note"], _ = json.Marshal(fmt.Sprintf("stale as of %s (%s old): the remote endpoint serves the last cached snapshot and never refreshes it",
				asOf.UTC().Format(time.RFC3339), age.Round(time.Second)))
		}
	} else {
		m["stale"] = json.RawMessage("true")
		m["stale_note"], _ = json.Marshal("no cached snapshot yet: project names only; the remote endpoint never refreshes status itself")
	}
	return json.Marshal(m)
}

// mcpToolRecall exposes the cross-project memory (P4) to any MCP client: an
// agent in one repo can find how a similar problem was solved across ALL
// projects. Always cross-project (project="") -- that's the moat.
func mcpToolRecall(rawArgs json.RawMessage) mcpToolResult {
	var args struct {
		Query string `json:"query"`
		Limit int    `json:"limit"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return mcpErrorResult(fmt.Sprintf("invalid arguments: %v", err))
	}
	if strings.TrimSpace(args.Query) == "" {
		return mcpErrorResult("query is required")
	}
	limit := args.Limit
	if limit <= 0 {
		limit = 10
	}
	if limit > mcpMaxRecallLimit {
		limit = mcpMaxRecallLimit
	}
	// T4/D10: an active, non-fleet-wide allowlist clamps recall to the
	// agent's own project(s) plus untagged lessons. Fetch the FULL ranked
	// pool (limit 0) so the post-filter below doesn't starve the result
	// count below what the caller asked for.
	al := activeMCPAllowlist
	searchLimit := limit
	if al != nil && !al.allProjects {
		searchLimit = 0
	}
	search := memory.Search
	if al != nil && al.remote {
		// A remote caller's query must never be sent to the owner's embedding
		// endpoint (it would spend the owner's key and leak the query there).
		search = memory.SearchLocal
	}
	results, err := search(args.Query, "", searchLimit)
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("recall: %v", err))
	}
	// D10 (2026-10-15): mcpClampRecallResults is ALSO where the [memory]
	// share=false opt-out is enforced for this surface -- see its doc comment
	// for why a separate filter here would be dead code.
	results = mcpClampRecallResults(al, results)
	if len(results) > limit {
		results = results[:limit]
	}
	if results == nil {
		results = []memory.Scored{} // an MCP agent must get [] not null (audit M5)
	}
	// Never ship the embedding vector; redact + cap lesson text, and label it
	// as data (lessons are captured from agent-written commits and sessions).
	for i := range results {
		results[i].Entry = mcpLesson(results[i].Entry)
	}
	scope, scopeReason := mcpRecallScopeDescription(al)
	b, err := json.Marshal(map[string]any{
		"query": args.Query, "results": results, "content_notice": mcpUntrustedNotice,
		"scope": scope, "scope_reason": scopeReason, // self-describing output (D10)
	})
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("marshal: %v", err))
	}
	return mcpTextResult(string(b))
}

// mcpRecallScopeDescription names which memory.Scope the active allowlist
// implies for the recall tool, and why -- the MCP surface's precedence
// layer 2 (an agent definition's own declared `--projects` scope), which
// governs independently of the global recall_scope preference since an MCP
// server process is always spawned FOR a specific agent definition's scope.
func mcpRecallScopeDescription(al *mcpAllowlist) (memory.Scope, string) {
	if al != nil && al.remote {
		return memory.ScopeProject, "a remote token clamps recall to its own projects only (untagged lessons excluded); ranking is local term overlap"
	}
	if al == nil || al.allProjects {
		return memory.ScopeFleet, "no --projects restriction active for this MCP server"
	}
	return memory.ScopeProjectGeneral, "an agent-definition --projects restriction (D10) clamps recall to its own project(s) plus untagged lessons"
}

func mcpToolSearch(ctx context.Context, rawArgs json.RawMessage) mcpToolResult {
	var args struct {
		Query string `json:"query"`
		Ext   string `json:"ext"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return mcpErrorResult(fmt.Sprintf("invalid arguments: %v", err))
	}
	if args.Query == "" {
		return mcpErrorResult("query is required")
	}

	// T4: commandem_search has no "project" field -- it already iterates
	// every registered project. An active allowlist clamps the SET it
	// iterates, rather than refusing an argument that doesn't exist.
	projects, err := mcpAllowlistConfigs(activeMCPAllowlist)
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("load registry: %v", err))
	}

	searchCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	var results []searchResult
	var skipped []string
	budget := mcpMaxSearchBytes
	totalTruncated := false
	for _, p := range projects {
		if !isGitRepo(p.WorkingDir) {
			skipped = append(skipped, p.Name)
			continue
		}
		if budget <= 0 {
			totalTruncated = true
			continue
		}
		matches, trunc := gitGrep(searchCtx, p.WorkingDir, args.Query, args.Ext, 50, false)
		// Redact + cap each matched line like the CLI `search` redacts it, and
		// bound the whole response (MCP audit, 2026-10-13).
		kept := matches[:0]
		for _, m := range matches {
			m.Text = mcpSanitizeLine(m.Text)
			if budget-len(m.Text) < 0 {
				totalTruncated, trunc = true, true
				break
			}
			budget -= len(m.Text)
			kept = append(kept, m)
		}
		if len(kept) > 0 {
			results = append(results, searchResult{
				Project: p.Name, WorkingDir: p.WorkingDir,
				Matches: kept, Truncated: trunc,
			})
		}
	}

	out, err := json.MarshalIndent(map[string]any{
		"query":           args.Query,
		"results":         results,
		"skipped_non_git": skipped,
		"total_truncated": totalTruncated,
		"content_notice":  mcpUntrustedNotice,
	}, "", "  ")
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("marshal search: %v", err))
	}
	return mcpTextResult(string(out))
}

func mcpToolHealth(ctx context.Context, rawArgs json.RawMessage) mcpToolResult {
	var args struct {
		Project string `json:"project"`
	}
	if rawArgs != nil {
		if err := json.Unmarshal(rawArgs, &args); err != nil {
			return mcpErrorResult("invalid arguments: " + err.Error())
		}
	}

	configs, err := mcpAllowlistConfigs(activeMCPAllowlist)
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("load registry: %v", err))
	}
	if len(configs) == 0 {
		return mcpTextResult(`{"projects":[]}`)
	}

	// Optional pattern filter. configs is already clamped to the allowlist
	// (mcpAllowlistConfigs), so this substring filter can only ever narrow
	// within the allowed set -- it cannot resolve outside it.
	if args.Project != "" {
		pattern := strings.ToLower(args.Project)
		var filtered []registry.ProjectConfig
		for _, c := range configs {
			lower := strings.ToLower(c.Name)
			if lower == pattern || strings.Contains(lower, pattern) {
				filtered = append(filtered, c)
			}
		}
		if len(filtered) == 0 {
			return mcpErrorResult(fmt.Sprintf("no project matching %q", args.Project))
		}
		configs = filtered
	}

	var projectResults []health.Project
	for _, c := range configs {
		projectResults = append(projectResults, health.RunProjectChecks(c))
	}

	out, err := json.MarshalIndent(map[string]any{
		"projects": projectResults,
	}, "", "  ")
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("marshal health: %v", err))
	}
	return mcpTextResult(string(out))
}

func mcpToolProjects() mcpToolResult {
	// T4: section 4.2 marks "projects" clamped in the default read-only set.
	configs, err := mcpAllowlistConfigs(activeMCPAllowlist)
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("load registry: %v", err))
	}

	out, err := json.MarshalIndent(map[string]any{
		"registry_dir": registry.Dir(),
		"projects":     configs,
	}, "", "  ")
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("marshal projects: %v", err))
	}
	return mcpTextResult(string(out))
}

func mcpToolOpen(rawArgs json.RawMessage) mcpToolResult {
	var args struct {
		Project string `json:"project"`
		Target  string `json:"target"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return mcpErrorResult(fmt.Sprintf("invalid arguments: %v", err))
	}
	if args.Project == "" {
		return mcpErrorResult("project is required")
	}
	if args.Target == "" {
		args.Target = "claude"
	}

	match, code := resolveProject(args.Project)
	if match == nil {
		return mcpErrorResult(fmt.Sprintf("could not resolve project %q (exit %d)", args.Project, code))
	}

	var exitCode int
	switch args.Target {
	case "code":
		exitCode = actions.OpenCode(match.WorkingDir, match.Name)
	case "terminal":
		exitCode = actions.OpenTerminal(match.WorkingDir, match.Name)
	default:
		exitCode = actions.OpenClaude(match.WorkingDir, match.Name)
	}
	if exitCode != 0 {
		return mcpErrorResult(fmt.Sprintf("open %s in %s failed (exit %d)", args.Project, args.Target, exitCode))
	}
	return mcpTextResult(fmt.Sprintf("Opened %s in %s (%s).", match.Name, args.Target, match.WorkingDir))
}

func mcpToolMonitor(ctx context.Context) mcpToolResult {
	configs, err := registry.Load()
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("load registry: %v", err))
	}

	var monitored []monitor.ProjectMonitor
	for _, c := range configs {
		if c.HealthURL != "" || len(c.Checks) > 0 {
			monitored = append(monitored, monitor.ProjectMonitor{
				Name:      c.Name,
				HealthURL: c.HealthURL,
				Checks:    monitorChecks(c.Checks),
			})
		}
	}

	if len(monitored) == 0 {
		return mcpTextResult(`{"results":[],"message":"no projects with a health check configured"}`)
	}

	results := monitor.CheckAll(ctx, monitored)

	// Persist via MutateState (flock + schema-version ceiling), NOT a raw
	// LoadState/UpdateState/SaveState: the MCP server is a separate concurrent
	// process, so an unlocked RMW could drop a ConsecutiveDown increment
	// (racing `monitor --watch` / the menubar) or an older binary could
	// silently downgrade the schema on write-back. (Audit M3.)
	_ = monitor.MutateState(func(s *monitor.MonitorState) {
		monitor.UpdateState(s, results)
	})

	outResults := monitor.ResultsJSON(results) // shared wire shape, single source of truth (audit L2)

	out, err := json.MarshalIndent(map[string]any{"results": outResults}, "", "  ")
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("marshal monitor: %v", err))
	}
	return mcpTextResult(string(out))
}

func mcpToolActivity(rawArgs json.RawMessage) mcpToolResult {
	var args struct {
		Project            string   `json:"project"`
		Limit              int      `json:"limit"`
		IncludeWorkbenches bool     `json:"include_workbenches"`
		Significance       []string `json:"significance"`
		Kind               []string `json:"kind"`
		ExcludeTag         []string `json:"exclude_tag"`
		excludeTagSet      bool     // true iff "exclude_tag" was present in rawArgs at all (even [])
	}
	_ = json.Unmarshal(rawArgs, &args) // all optional
	if args.Limit <= 0 {
		args.Limit = 30
	}
	// Distinguish "exclude_tag omitted" (apply the attention_exclude_tags
	// default) from "exclude_tag explicitly []" (disable tag exclusion for
	// this call), the same tri-state the CLI's --exclude-tag/Changed() check
	// resolves -- a plain struct field can't tell the two apart on its own.
	var probe map[string]json.RawMessage
	if json.Unmarshal(rawArgs, &probe) == nil {
		_, args.excludeTagSet = probe["exclude_tag"]
	}
	excludeTags := args.ExcludeTag
	if !args.excludeTagSet {
		prefs, _ := support.LoadPreferences()
		excludeTags = support.AttentionExcludeTagsOrDefault(prefs.AttentionExcludeTags)
	}
	configs, err := mcpAllowlistConfigs(activeMCPAllowlist)
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("load registry: %v", err))
	}
	// Mirror the `activity` CLI's default lane exclusion (Mission 800's
	// workbench.IsLaneProject predicate, shared via laneConfigNames in
	// activity.go) so the MCP surface doesn't leak throwaway agent-workbench
	// lanes an agent would otherwise read as real project history. An
	// explicit single-project request overrides it, same as the CLI's
	// <pattern> override -- and the same override applies to tag exclusion
	// below (naming a project always shows it).
	var laneNames, tagExcludeNames map[string]bool
	if args.Project != "" {
		cfg, rerr := mcpAllowlistResolveProject(activeMCPAllowlist, args.Project)
		if cfg == nil {
			return mcpErrorResult(fmt.Sprintf("could not resolve project %q: %v", args.Project, rerr))
		}
		configs = []registry.ProjectConfig{*cfg}
	} else {
		if !args.IncludeWorkbenches {
			laneNames = laneConfigNames(configs)
			configs = excludeLaneConfigs(configs, laneNames)
		}
		tagExcludeNames = tagExcludeConfigNames(configs, excludeTags)
		configs = excludeLaneConfigs(configs, tagExcludeNames)
	}
	events := activity.Gather(configs, args.Limit)
	events = excludeLaneEvents(events, laneNames)
	events = excludeLaneEvents(events, tagExcludeNames)
	events = activity.FilterByKind(events, args.Kind)
	events = activity.FilterBySignificance(events, args.Significance)
	out, err := json.MarshalIndent(map[string]any{"events": events, "count": len(events), "content_notice": mcpUntrustedNotice}, "", "  ")
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("marshal activity: %v", err))
	}
	return mcpTextResult(string(out))
}

func mcpToolRoadmap(rawArgs json.RawMessage) mcpToolResult {
	var args struct {
		Project            string `json:"project"`
		IncludeWorkbenches bool   `json:"include_workbenches"`
	}
	if len(rawArgs) > 0 && json.Unmarshal(rawArgs, &args) != nil {
		return mcpErrorResult("invalid roadmap arguments")
	}
	configs, err := mcpAllowlistConfigs(activeMCPAllowlist)
	if err != nil {
		return mcpErrorResult("project registry unavailable")
	}
	// Scope before counting or reading manifests: hidden lane counts must not
	// disclose projects outside the allowlist. A nonnil empty set selects none.
	names := make(map[string]bool, len(configs))
	for _, config := range configs {
		names[config.Name] = true
	}
	if args.Project != "" {
		match, rerr := checks.MatchConfig(args.Project, configs)
		if match == nil {
			return mcpErrorResult(fmt.Sprintf("could not resolve project %q: %v", args.Project, rerr))
		}
		names = map[string]bool{match.Name: true}
		args.IncludeWorkbenches = true
	}
	rows, _, _, _, hidden, sourceErrors := roadmap.RollupChecked(roadmap.Options{
		IncludeWorkbenches: args.IncludeWorkbenches,
		ProjectNames:       names,
	})
	rows = mcpClampRollupRows(activeMCPAllowlist, rows)
	if rows == nil {
		rows = []roadmap.RollupRow{}
	}
	// Totals recomputed from the returned rows so they stay consistent whether
	// the rollup is scoped to one project or the whole registry.
	done, total, active := 0, 0, 0
	for _, r := range rows {
		done += r.Done
		total += r.Total
		if r.Now != "" {
			active++
		}
	}
	payload := map[string]any{
		"projects":           rows,
		"done":               done,
		"total":              total,
		"active":             active,
		"hidden_workbenches": hidden,
	}
	if len(sourceErrors) > 0 {
		payload["source_errors"] = sourceErrors
	}
	out, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("marshal roadmap: %v", err))
	}
	return mcpTextResult(string(out))
}

// mcpToolQueue lists every AgentRun across projects (the aggregated review
// surface), including runs on registered remote fleet nodes. Read-only; mirrors
// `commandem queue --json` (self-heals stale in-flight runs first, like the
// verb). Node fold-in is bounded + offline-tolerant, a no-op with no nodes.
func mcpToolQueue() mcpToolResult {
	store, err := agents.LoadStore()
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("load agent store: %v", err))
	}
	_ = agents.ReconcileStaleRuns(store) // best-effort self-heal
	runs := store.ListRuns()
	fctx, fcancel := context.WithTimeout(context.Background(), fleetQueueTimeout)
	remoteRuns, _, _ := remoteRunsForQueue(fctx)
	fcancel()
	runs = append(runs, remoteRuns...)
	// T4: commandem_queue has no "project" argument (it is fleet-wide by
	// design, and "opt-in" per section 4.2's table since ReconcileStaleRuns
	// has a benign local write side effect); when an allowlist is active it
	// still clamps the PROJECT each run belongs to, since this is the one
	// surface that would otherwise leak every other project's run history.
	runs = mcpClampByProjectField(activeMCPAllowlist, runs, func(r *agents.AgentRun) string { return r.Project })
	if runs == nil {
		runs = []*agents.AgentRun{} // an MCP agent must get [] not null
	}
	b, err := json.MarshalIndent(map[string]any{"runs": runs, "count": len(runs)}, "", "  ")
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("marshal queue: %v", err))
	}
	return mcpTextResult(string(b))
}

// mcpToolApprovals lists pending tool approvals across every live chat/agent
// proxy (the cross-project inbox). Read-only; mirrors `commandem approvals
// --json`. approvals.List reconciles away dead proxies before returning.
func mcpToolApprovals() mcpToolResult {
	list, err := approvals.List()
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("list approvals: %v", err))
	}
	b, err := json.MarshalIndent(map[string]any{"approvals": mcpApprovalsView(list), "count": len(list)}, "", "  ")
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("marshal approvals: %v", err))
	}
	return mcpTextResult(string(b))
}

// mcpApprovalSecretKeys are the Entry fields that together AUTHORIZE a
// decision: the proxy's rendezvous socket and the nonce it checks (audit H1).
// They stay in the 0600 registry for the human surfaces; an MCP client gets
// the card's content but never the means to answer it. Before the 2026-10-13
// MCP audit this tool returned both, so any MCP client able to dial a unix
// socket could approve another session's pending override/elevated card.
var mcpApprovalSecretKeys = []string{"socket", "nonce"}

// mcpApprovalsView returns the approvals as JSON objects with the
// authorizing fields removed. Going through a map (not a hand-copied struct)
// keeps every other field, including ones added later, while the deny-list
// stays explicit.
func mcpApprovalsView(list []approvals.Entry) []map[string]any {
	out := make([]map[string]any, 0, len(list)) // [] not null
	for _, e := range list {
		raw, err := json.Marshal(e)
		if err != nil {
			continue
		}
		var m map[string]any
		if json.Unmarshal(raw, &m) != nil {
			continue
		}
		for _, k := range mcpApprovalSecretKeys {
			delete(m, k)
		}
		out = append(out, m)
	}
	return out
}

// mcpToolRepos is the cross-project git-state rollup: dirty / ahead / behind /
// branch counts across every registered project, fanned out in parallel. Read-
// only; mirrors `commandem repos --json` (reusing repoGitState + reposSummary).
func mcpToolRepos(ctx context.Context, rawArgs json.RawMessage) mcpToolResult {
	var args struct {
		Dirty bool `json:"dirty"`
	}
	_ = json.Unmarshal(rawArgs, &args) // optional
	// T4: commandem_repos has no "project" field either -- clamp the SET it
	// fans out over, same rationale as commandem_search.
	configs, err := mcpAllowlistConfigs(activeMCPAllowlist)
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("load registry: %v", err))
	}
	states := make([]repoState, len(configs))
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(sources.FanoutLimit)
	for i, p := range configs {
		i, p := i, p
		g.Go(func() error {
			states[i] = repoGitState(gctx, p.Name, p.WorkingDir)
			return nil
		})
	}
	_ = g.Wait()
	sort.Slice(states, func(i, j int) bool { return states[i].Project < states[j].Project })
	if args.Dirty {
		var f []repoState
		for _, s := range states {
			if s.IsGit && (s.Dirty > 0 || s.Ahead > 0) {
				f = append(f, s)
			}
		}
		states = f
	}
	if states == nil {
		states = []repoState{} // [] not null
	}
	b, err := json.MarshalIndent(map[string]any{
		"repos": states, "summary": reposSummary(states),
	}, "", "  ")
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("marshal repos: %v", err))
	}
	return mcpTextResult(string(b))
}

// mcpToolContext is single-project semantic code retrieval (RAG): the most
// relevant regions of one project's code/docs for a query. Read-only; mirrors
// `commandem context <project> "<query>" --json`. Embeddings sharpen it when
// configured, else term overlap.
func mcpToolContext(ctx context.Context, rawArgs json.RawMessage) mcpToolResult {
	var args struct {
		Project string `json:"project"`
		Query   string `json:"query"`
		K       int    `json:"k"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return mcpErrorResult(fmt.Sprintf("invalid arguments: %v", err))
	}
	if strings.TrimSpace(args.Project) == "" || strings.TrimSpace(args.Query) == "" {
		return mcpErrorResult("project and query are required")
	}
	cfg, err := mcpAllowlistResolveProject(activeMCPAllowlist, args.Project)
	if err != nil {
		return mcpErrorResult(err.Error())
	}
	embed, space := configuredCodeEmbedding()
	if args.K > mcpMaxContextK {
		args.K = mcpMaxContextK
	}
	results, st, err := coderag.SearchWithSpace(ctx, cfg.Name, cfg.WorkingDir, args.Query, args.K, embed, space, false)
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("context: %v", err))
	}
	if results == nil {
		results = []coderag.Result{} // [] not null
	}
	// Excerpts are raw tracked-file text: redact + bound them (MCP audit).
	for i := range results {
		results[i].Excerpt = mcpSanitizeBlock(results[i].Excerpt, mcpMaxExcerptBytes)
	}
	b, err := json.MarshalIndent(map[string]any{
		"project": cfg.Name, "query": args.Query, "semantic": st.Semantic,
		"files_indexed": st.Files, "chunks": st.Chunks, "truncated": st.Truncated,
		"results": results, "content_notice": mcpUntrustedNotice,
		"fallback_reason": st.FallbackReason, "rebuild_command": st.RebuildCommand,
	}, "", "  ")
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("marshal context: %v", err))
	}
	return mcpTextResult(string(b))
}

// mcpToolTokens is the cache-aware, per-model token/cost rollup by project,
// session, and model. Read-only; mirrors `commandem tokens --json` (the whole
// tokens.Report). Optional project scope + lookback period.
func mcpToolTokens(rawArgs json.RawMessage) mcpToolResult {
	var args struct {
		Project string `json:"project"`
		Period  string `json:"period"`
	}
	_ = json.Unmarshal(rawArgs, &args) // optional
	var since time.Time
	if args.Period != "" {
		s, err := parsePeriod(args.Period)
		if err != nil {
			return mcpErrorResult(fmt.Sprintf("invalid period: %v", err))
		}
		since = s
	}
	configs, err := mcpAllowlistConfigs(activeMCPAllowlist)
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("load registry: %v", err))
	}
	var projects []tokens.Project
	if strings.TrimSpace(args.Project) != "" {
		cfg, err := checks.MatchConfig(args.Project, configs)
		if err != nil {
			return mcpErrorResult(err.Error())
		}
		projects = []tokens.Project{{Name: cfg.Name, WorkingDir: cfg.WorkingDir}}
	} else {
		for _, c := range configs {
			projects = append(projects, tokens.Project{Name: c.Name, WorkingDir: c.WorkingDir})
		}
	}
	rep := tokens.Build(projects, since)
	rep.Period = args.Period
	b, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("marshal tokens: %v", err))
	}
	return mcpTextResult(string(b))
}

// mcpToolStalled lists stuck agent sessions (claude + codex + gemini + local) that need
// a push or have gone quiet mid-task, each labeled owned vs external. Read-only;
// mirrors `commandem stalled --json` (reusing collectStalled + the cross-agent
// fold-in). Always cross-project.
func mcpToolStalled() mcpToolResult {
	snap, err := snapshot.Fetch(context.Background())
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("fetch status: %v", err))
	}
	st, _ := loadState()
	if st == nil {
		st = &State{Acked: map[string]AckEntry{}, Snoozed: map[string]SnoozeEntry{}}
	}
	now := time.Now()
	sessions := collectStalled(snap, st, now)
	sessions = append(sessions, collectStalledAgents(snap, st, now)...)
	// T4: commandem_stalled's schema declares an optional "project" field
	// but the implementation never read it even before this unit (it always
	// ran cross-project); clamp the OUTPUT by each session's Project instead
	// of threading a new argument through.
	sessions = mcpClampByProjectField(activeMCPAllowlist, sessions, func(s StalledSession) string { return s.Project })
	if sessions == nil {
		sessions = []StalledSession{} // [] not null
	}
	b, err := json.MarshalIndent(map[string]any{"stalled": sessions, "count": len(sessions)}, "", "  ")
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("marshal stalled: %v", err))
	}
	return mcpTextResult(string(b))
}

// mcpToolSkills lists .claude/skills capability packages per project plus the
// user-level set (the cross-fleet view). Read-only; mirrors `commandem skills
// --json` (reusing loadSkillDirs). An optional project scopes it.
func mcpToolSkills(rawArgs json.RawMessage) mcpToolResult {
	var args struct {
		Project string `json:"project"`
	}
	_ = json.Unmarshal(rawArgs, &args) // optional
	configs, err := mcpAllowlistConfigs(activeMCPAllowlist)
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("load registry: %v", err))
	}
	if strings.TrimSpace(args.Project) != "" {
		cfg, err := checks.MatchConfig(args.Project, configs)
		if err != nil {
			return mcpErrorResult(err.Error())
		}
		configs = []registry.ProjectConfig{*cfg}
	}
	var out skillsOutput
	if home, herr := os.UserHomeDir(); herr == nil {
		out.User, _ = loadSkillDirs(filepath.Join(home, ".claude", "skills"))
	}
	if out.User == nil {
		out.User = []skillFile{}
	}
	out.Projects = []skillsProject{}
	for _, p := range configs {
		files, ferr := loadSkillDirs(filepath.Join(p.WorkingDir, ".claude", "skills"))
		if ferr != nil {
			continue // a project's read error is not fatal to the listing
		}
		if files == nil {
			files = []skillFile{}
		}
		out.Projects = append(out.Projects, skillsProject{
			Project: p.Name, Dir: p.WorkingDir, Skills: files,
		})
	}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("marshal skills: %v", err))
	}
	return mcpTextResult(string(b))
}

// mcpToolBoard exposes the cross-project message board (read-only) to any MCP
// client -- the "communicate with the others" fleet rung. Reading never triggers
// a run. Posting is the separate commandem_board_post tool (mcpToolBoardPost).
func mcpToolBoard(rawArgs json.RawMessage) mcpToolResult {
	var args struct {
		Project string `json:"project"`
		Unread  bool   `json:"unread"`
		Limit   *int   `json:"limit"`
	}
	_ = json.Unmarshal(rawArgs, &args) // all optional
	limit := 30
	if args.Limit != nil {
		limit = *args.Limit
	}
	s, err := board.Open()
	if err != nil {
		return mcpErrorResult(err.Error())
	}
	var (
		msgs  []board.Message
		scope string
	)
	if strings.TrimSpace(args.Project) != "" {
		cfg, merr := mcpAllowlistResolveProject(activeMCPAllowlist, args.Project)
		if merr != nil {
			return mcpErrorResult(merr.Error())
		}
		scope = cfg.Name
		if args.Unread {
			msgs, err = s.Unread(scope)
		} else {
			msgs, err = s.For(scope, limit)
		}
	} else {
		// T4: with no explicit scope, an unclamped read sees the WHOLE board
		// -- every other project's thread. When an allowlist is active and
		// not fleet-wide, fetch a wider pool (0 = all) so the clamp below
		// doesn't starve the requested limit, then filter to messages
		// addressed to/from an allowed project (a true broadcast, To ==
		// board.ToAll, stays visible -- it was meant for everyone).
		fetchLimit := limit
		al := activeMCPAllowlist
		clamp := al != nil && !al.allProjects
		if clamp {
			fetchLimit = 0
		}
		if args.Unread {
			msgs, err = s.UnreadAll()
		} else {
			msgs, err = s.List(fetchLimit)
		}
		if err == nil && clamp {
			kept := msgs[:0]
			for _, m := range msgs {
				if m.To == board.ToAll || mcpProjectAllowed(al, m.To) || mcpProjectAllowed(al, m.From) {
					kept = append(kept, m)
				}
			}
			msgs = kept
			if !args.Unread && len(msgs) > limit {
				msgs = msgs[:limit]
			}
		}
	}
	if err != nil {
		return mcpErrorResult(err.Error())
	}
	if al := activeMCPAllowlist; al != nil && al.remote {
		// A remote token sees only what is tagged with its own projects: a
		// fleet-wide ("all") post was written for the whole fleet, not for
		// the projects this token was granted.
		kept := make([]board.Message, 0, len(msgs))
		for _, m := range msgs {
			if m.To != board.ToAll && (mcpProjectAllowed(al, m.To) || mcpProjectAllowed(al, m.From)) {
				kept = append(kept, m)
			}
		}
		msgs = kept
	}
	if msgs == nil {
		msgs = []board.Message{}
	}
	out := map[string]any{"scope": scope, "unread_only": args.Unread, "messages": msgs, "content_notice": board.EnvelopePreamble}
	b, err := json.MarshalIndent(out, "", "  ")
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("marshal board: %v", err))
	}
	return mcpTextResult(string(b))
}

// mcpBoardResolveProject maps a name/pattern to a canonical project name using
// the registry (board.ToAll passes through). "(owner request)" (the owner).
func mcpBoardResolveProject(pattern string, configs []registry.ProjectConfig) (string, error) {
	if strings.TrimSpace(pattern) == "" {
		return "", nil
	}
	if strings.EqualFold(pattern, board.ToAll) {
		return board.ToAll, nil
	}
	cfg, err := checks.MatchConfig(pattern, configs)
	if err != nil {
		return "", err
	}
	return cfg.Name, nil
}

// mcpBoardPostMaxBody caps an MCP board post. The board is read into every
// project's orientation (board tail, a2a ask, handoff), so one unbounded post
// is a fleet-wide context flood.
const mcpBoardPostMaxBody = 8 << 10

// mcpBoardClientSender labels an MCP post whose sender can't be inferred.
// It is deliberately NOT "" (the owner) and not a registered project name.
const mcpBoardClientSender = "mcp-client"

// mcpToolBoardPost lets an agent POST a note to another repo. This is a WRITE,
// but of the enqueue-safety class: it stages a note the recipient reads when it
// orients -- it never triggers a run on the other project (the swarm line held).
//
// Sender identity (MCP audit 2026-10-13): an omitted 'from' used to resolve to
// "" -- the OWNER -- so any MCP client could post fleet-wide as you. Now an
// omitted 'from' is inferred from the server's working-directory project like
// `commandem tell`, else labeled (owner request); an explicit owner claim ("" or
// an owner alias) is refused, because an MCP caller is never the live human.
func mcpToolBoardPost(rawArgs json.RawMessage) mcpToolResult {
	var args struct {
		To   string  `json:"to"`
		Body string  `json:"body"`
		From *string `json:"from"`
		Kind string  `json:"kind"`
	}
	if err := json.Unmarshal(rawArgs, &args); err != nil {
		return mcpErrorResult(fmt.Sprintf("bad arguments: %v", err))
	}
	if strings.TrimSpace(args.To) == "" || strings.TrimSpace(args.Body) == "" {
		return mcpErrorResult("both 'to' and 'body' are required")
	}
	if len(args.Body) > mcpBoardPostMaxBody {
		return mcpErrorResult(fmt.Sprintf("body is %d bytes; MCP board posts are capped at %d", len(args.Body), mcpBoardPostMaxBody))
	}
	if args.From != nil && (strings.TrimSpace(*args.From) == "" || isOwnerAlias(*args.From)) {
		return mcpErrorResult("an MCP client can't post as the owner; omit 'from' or name the sender project")
	}
	if args.Kind == "" {
		args.Kind = board.KindNote
	}
	if !board.ValidKind(args.Kind) {
		return mcpErrorResult("kind must be note|handoff|status")
	}
	configs, err := registry.Load()
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("load registry: %v", err))
	}
	toName, err := mcpBoardResolveProject(args.To, configs)
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("recipient: %v", err))
	}
	var fromName string
	if args.From != nil {
		fromName, err = mcpBoardResolveProject(*args.From, configs)
		if err != nil {
			return mcpErrorResult(fmt.Sprintf("sender: %v", err))
		}
		if fromName == board.ToAll {
			return mcpErrorResult("sender must be a project, not \"all\"")
		}
	} else {
		fromName, _ = normalizeWorkbenchSender(projectForCwdName())
		if fromName == "" {
			fromName = mcpBoardClientSender
		}
	}
	if toName != board.ToAll && strings.EqualFold(toName, fromName) {
		return mcpErrorResult("a project can't post to itself")
	}
	s, err := board.Open()
	if err != nil {
		return mcpErrorResult(err.Error())
	}
	m, err := s.Post(board.Message{From: fromName, To: toName, Kind: args.Kind, Body: args.Body})
	if err != nil {
		return mcpErrorResult(err.Error())
	}
	b, err := json.MarshalIndent(map[string]any{"posted": m}, "", "  ")
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("marshal: %v", err))
	}
	return mcpTextResult(string(b))
}

// mcpToolSaturate proposes headroom-sized roadmap work across the fleet. READ-
// ONLY over MCP: it computes the dry-run plan and NEVER stages (staged is always
// 0) -- staging is a CLI-only action, so an agent can't fill your queue by
// calling a tool. Mirrors `commandem saturate --json` (the dry-run shape).
func mcpToolSaturate(rawArgs json.RawMessage) mcpToolResult {
	var args struct {
		Group string `json:"group"`
		Tag   string `json:"tag"`
		Limit int    `json:"limit"`
	}
	_ = json.Unmarshal(rawArgs, &args) // all optional
	// The verb's defaults (avg-cost $2/run, 60 runs/week) so the JSON matches
	// the CLI dry-run; these are heuristic sizing knobs, not spend.
	plan, err := computeSaturation(args.Group, args.Tag, args.Limit, 60, 2.0)
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("saturate: %v", err))
	}
	b, err := json.MarshalIndent(saturationPayload(plan, 0), "", "  ")
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("marshal saturate: %v", err))
	}
	return mcpTextResult(string(b))
}

// mcpToolInbox is the unified, urgency-ranked review inbox across every repo and
// agent. Read-only; mirrors `commandem inbox --json` (reusing gatherInbox). The
// PR fan-out is bounded by ctx; `no_prs` skips it.
func mcpToolInbox(ctx context.Context, rawArgs json.RawMessage) mcpToolResult {
	var args struct {
		Kind  string `json:"kind"`
		NoPRs bool   `json:"no_prs"`
		Since string `json:"since"`
	}
	_ = json.Unmarshal(rawArgs, &args) // all optional
	kind := strings.ToLower(strings.TrimSpace(args.Kind))
	if kind != "" && !inboxKinds[kind] {
		return mcpErrorResult("kind must be one of: approval, plan, blocked, reminder, killed, review, run, conflict")
	}
	cutoff := time.Now().Add(-48 * time.Hour)
	if strings.TrimSpace(args.Since) != "" {
		d, err := time.ParseDuration(args.Since)
		if err != nil {
			return mcpErrorResult(fmt.Sprintf("invalid since: %v", err))
		}
		cutoff = time.Now().Add(-d)
	}
	ictx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	items := gatherInbox(ictx, cutoff, kind, args.NoPRs)
	// T4 (coordinator follow-up, 2026-10-13): every inboxItem already carries
	// its own Project, so the clamp is as cheap as queue's -- filter BEFORE
	// recomputing by_kind so the counts stay consistent with what's returned.
	items = mcpClampByProjectField(activeMCPAllowlist, items, func(it inboxItem) string { return it.Project })
	if items == nil {
		items = []inboxItem{} // [] not null
	}
	b, err := json.MarshalIndent(map[string]any{
		"items": items, "total": len(items), "by_kind": inboxByKind(items),
		"content_notice": mcpUntrustedNotice,
	}, "", "  ")
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("marshal inbox: %v", err))
	}
	return mcpTextResult(string(b))
}

// mcpToolMeasure exposes the context-effectiveness measurement VERDICTS and cost
// inventory. Read-only: it never runs the A/B (which spends tokens) -- only the
// free views. Mirrors `commandem measure --history/--costs --json`.
func mcpToolMeasure(rawArgs json.RawMessage) mcpToolResult {
	var args struct {
		View    string `json:"view"`
		Subject string `json:"subject"`
	}
	_ = json.Unmarshal(rawArgs, &args) // all optional
	kind, ok := measureKind(mcpSubjectArgs(args.Subject))
	if !ok {
		return mcpErrorResult("subject must be one of: all, directives, recipes, seeds")
	}
	tasks := ctxeval.FilterKind(ctxeval.Battery(), kind)
	var payload map[string]any
	switch strings.ToLower(strings.TrimSpace(args.View)) {
	case "", "history":
		payload = measureHistoryPayload(tasks)
	case "costs":
		rows, bt, bpt := buildMeasureCostRows()
		payload = measureCostsPayload(rows, bt, bpt)
	case "plan":
		payload = measurePlanPayload(tasks, 1, "auto")
	default:
		return mcpErrorResult("view must be one of: history, costs, plan")
	}
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return mcpErrorResult(fmt.Sprintf("marshal measure: %v", err))
	}
	return mcpTextResult(string(b))
}

// mcpSubjectArgs maps the optional subject argument to measureKind's positional
// form ([]string{subject}), so "" cleanly means "all".
func mcpSubjectArgs(subject string) []string {
	subject = strings.TrimSpace(subject)
	if subject == "" {
		return nil
	}
	return []string{subject}
}

// ----- resource definitions --------------------------------------------

// mcpResourceType aliases keep the resource bodies below terse, mirroring the
// tool/prompt aliases above.
type (
	mcpResourceDef      = mcp.ResourceDef
	mcpResourceContents = mcp.ResourceContents
	mcpResourceRead     = mcp.ResourceReadResult
)

// Resource URI scheme. Resources expose commandem's read-only cross-project
// data as MCP resources so an agent can @-attach them (vs. calling a tool):
// the whole status snapshot, the registry, cross-project memory, and each
// project's roadmap. All are JSON text, filled server-side from the real
// registry/roadmap/memory/snapshot -- no new data source.
const (
	mcpURIStatus     = "commandem://status"
	mcpURIProjects   = "commandem://projects"
	mcpURIMemory     = "commandem://memory"
	mcpURIRoadmap    = "commandem://roadmap"  // cross-project rollup
	mcpURIRoadmapPre = "commandem://roadmap/" // per-project: commandem://roadmap/<project>
	mcpURIRecipes    = "commandem://recipes"  // the recipe library (also exposed as prompts)
	mcpURISkills     = "commandem://skills"   // cross-fleet .claude/skills view
	mcpURISwarms     = "commandem://swarms"   // recent swarms (S11; same shape as commandem_swarms)
)

// mcpResourceDefinitions lists the static resources plus one per-project roadmap
// resource for every registered project (commandem://roadmap/<name>). Listing
// only the real projects keeps the catalog honest; an unknown name still fails
// cleanly on read via mcpReadResource's error path.
func mcpResourceDefinitions() []mcpResourceDef {
	defs := []mcpResourceDef{
		{
			URI:         mcpURIStatus,
			Name:        "Cross-project status",
			Description: "Attention-grouped project status across every tracked project (the commandem status --json snapshot).",
			MimeType:    "application/json",
		},
		{
			URI:         mcpURIProjects,
			Name:        "Project registry",
			Description: "Every project tracked in commandem's registry with working dirs, modes, and config paths.",
			MimeType:    "application/json",
		},
		{
			URI:         mcpURIMemory,
			Name:        "Cross-project memory",
			Description: "Every recorded lesson (decisions/mistakes/patterns/fixes) across all projects -- the cross-project memory, newest first.",
			MimeType:    "application/json",
		},
		{
			URI:         mcpURIRoadmap,
			Name:        "Roadmap rollup",
			Description: "Cross-project roadmap rollup: each project's current \"now\" Mission and done/total progress, active work first.",
			MimeType:    "application/json",
		},
		{
			URI:         mcpURIRecipes,
			Name:        "Recipe library",
			Description: "Every recipe (builtins + your own): name, description, category/stack/level, and template. The same library exposed as MCP prompts, here as attachable data.",
			MimeType:    "application/json",
		},
		{
			URI:         mcpURISkills,
			Name:        "Fleet skills",
			Description: "The .claude/skills capability packages carried per project plus the user-level set -- the cross-fleet skills view (which repos carry which skills, where copies drifted).",
			MimeType:    "application/json",
		},
		{
			URI:         mcpURISwarms,
			Name:        "Swarms",
			Description: "Recent swarms (bounded, newest first): id, name, origin, derived status, verdict, worker counts, goal. Read-only -- the same shape commandem_swarms returns with no `swarm` argument. Cannot launch, stop, kill or steer a swarm.",
			MimeType:    "application/json",
		},
	}
	// T4: list only the allowed projects' roadmap resources (an excluded
	// project's roadmap/<p> URI is never advertised). mcpFilterResourceDefs
	// (wired in mcpServeStdio) is a second, defense-in-depth pass over the
	// whole list.
	configs, err := mcpAllowlistConfigs(activeMCPAllowlist)
	if err != nil {
		return defs
	}
	for _, c := range configs {
		defs = append(defs, mcpResourceDef{
			URI:         mcpURIRoadmapPre + c.Name,
			Name:        fmt.Sprintf("Roadmap: %s", c.Name),
			Description: fmt.Sprintf("The full roadmap (Campaigns + [[mission]] entries with tasks) for %s.", c.Name),
			MimeType:    "application/json",
		})
	}
	return defs
}

// mcpReadResource resolves a commandem:// URI to its JSON contents, filled
// server-side from the real registry/roadmap/memory/snapshot. Read-only.
//
// T4: an excluded per-project roadmap URI is reported identically to an
// unknown one (the same "unknown resource" branch below), never a
// distinguishable "forbidden" -- see mcpResourceAllowed.
func mcpReadResource(uri string) (mcpResourceRead, *rpcError) {
	if !mcpResourceAllowed(activeMCPAllowlist, uri) {
		return mcpResourceRead{}, &rpcError{Code: -32602, Message: fmt.Sprintf("unknown resource: %s", uri)}
	}
	switch {
	case uri == mcpURIStatus:
		return mcpResourceJSON(uri, mcpStatusResource())
	case uri == mcpURIProjects:
		return mcpResourceJSON(uri, mcpProjectsResource())
	case uri == mcpURIMemory:
		return mcpResourceJSON(uri, mcpMemoryResource())
	case uri == mcpURIRoadmap:
		return mcpResourceJSON(uri, mcpRoadmapRollupResource())
	case uri == mcpURIRecipes:
		return mcpResourceJSON(uri, mcpRecipesResource())
	case uri == mcpURISkills:
		return mcpResourceJSON(uri, mcpSkillsResource())
	case uri == mcpURISwarms:
		return mcpResourceJSON(uri, mcpSwarmsResource())
	case strings.HasPrefix(uri, mcpURIRoadmapPre):
		project := strings.TrimPrefix(uri, mcpURIRoadmapPre)
		payload, rerr := mcpProjectRoadmapResource(project)
		if rerr != nil {
			return mcpResourceRead{}, rerr
		}
		return mcpResourceJSON(uri, payload)
	default:
		return mcpResourceRead{}, &rpcError{Code: -32602, Message: fmt.Sprintf("unknown resource: %s", uri)}
	}
}

// mcpResourceJSON marshals a payload into a single JSON text resource. A marshal
// failure is an internal error (-32603), not a bad request.
func mcpResourceJSON(uri string, payload any) (mcpResourceRead, *rpcError) {
	b, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return mcpResourceRead{}, &rpcError{Code: -32603, Message: fmt.Sprintf("marshal resource: %v", err)}
	}
	return mcpResourceRead{Contents: []mcpResourceContents{{
		URI: uri, MimeType: "application/json", Text: string(b),
	}}}, nil
}

// mcpRecipesResource is the recipe library as JSON: builtins + the user's own
// (names/descriptions/facets, never rendered bodies with project context --
// rendering is the prompts primitive's job). Mirrors `recipe ls --json`.
func mcpRecipesResource() any {
	recipes, err := recipe.Load()
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	type entry struct {
		Name        string   `json:"name"`
		Description string   `json:"description,omitempty"`
		Builtin     bool     `json:"builtin"`
		Tags        []string `json:"tags,omitempty"`
	}
	out := make([]entry, 0, len(recipes))
	for _, r := range recipes {
		out = append(out, entry{Name: r.Name, Description: r.Description, Builtin: r.Builtin, Tags: r.Tags})
	}
	return map[string]any{"recipes": out}
}

// mcpResultText flattens a tool result's text content (first block) so a
// resource builder can reuse a tool's JSON body.
func mcpResultText(res mcpToolResult) string {
	if len(res.Content) > 0 {
		return res.Content[0].Text
	}
	return ""
}

// mcpSkillsResource is the cross-fleet skills view (user-level + per-project
// .claude/skills), the same shape the commandem_skills tool emits.
func mcpSkillsResource() any {
	res := mcpToolSkills(nil)
	if res.IsError {
		return map[string]any{"error": mcpResultText(res)}
	}
	var m any
	if err := json.Unmarshal([]byte(mcpResultText(res)), &m); err != nil {
		return map[string]any{"error": err.Error()}
	}
	return m
}

// mcpStatusResource is the status snapshot as decoded JSON (the resource returns
// the same body the commandem_status tool wraps in tool-result content).
func mcpStatusResource() any {
	out, err := mcpStatusBody(context.Background())
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	var m any
	if json.Unmarshal(mcpWithNotice(out), &m) == nil {
		return m
	}
	return map[string]any{"error": "status marshal"}
}

func mcpProjectsResource() any {
	// T4: mirrors commandem_projects' clamp (section 4.2's "projects
	// (clamped)").
	configs, err := mcpAllowlistConfigs(activeMCPAllowlist)
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	if configs == nil {
		configs = []registry.ProjectConfig{}
	}
	return map[string]any{"registry_dir": registry.Dir(), "projects": configs}
}

// mcpMemoryResource returns every cross-project lesson, newest first (the whole
// store; sparse by design). memory.All is oldest-first, so it is reversed.
func mcpMemoryResource() any {
	entries, err := memory.Active()
	if err != nil {
		return map[string]any{"error": err.Error()}
	}
	for i, j := 0, len(entries)-1; i < j; i, j = i+1, j-1 {
		entries[i], entries[j] = entries[j], entries[i]
	}
	// T4/D10: without this, an allowlisted agent could bypass the
	// commandem_recall tool's D10 clamp entirely by reading this resource
	// instead -- the same lessons, unscoped. Applied BEFORE the
	// mcpMaxMemoryEntries cap below so "total" reports the clamped count,
	// not the whole fleet's.
	entries = mcpClampMemoryEntries(activeMCPAllowlist, entries)
	if entries == nil {
		entries = []memory.Entry{}
	}
	// Bounded, embedding-free, redacted and labelled (MCP audit, 2026-10-13):
	// count is the number of entries returned, total the store's active size.
	total := len(entries)
	if len(entries) > mcpMaxMemoryEntries {
		entries = entries[:mcpMaxMemoryEntries]
	}
	for i := range entries {
		entries[i] = mcpLesson(entries[i])
	}
	return map[string]any{
		"count": len(entries), "entries": entries, "total": total,
		"truncated": total > len(entries), "content_notice": mcpUntrustedNotice,
	}
}

func mcpRoadmapRollupResource() any {
	configs, err := mcpAllowlistConfigs(activeMCPAllowlist)
	if err != nil {
		return map[string]any{
			"projects": []roadmap.RollupRow{}, "done": 0, "total": 0, "active": 0,
			"hidden_workbenches": 0, "error": "project registry unavailable",
		}
	}
	names := make(map[string]bool, len(configs))
	for _, config := range configs {
		names[config.Name] = true
	}
	// The fixed resource keeps the default view. The tool's opt-in never
	// widens this resource or the project allowlist used before lane counts.
	rows, done, total, active, hidden, sourceErrors := roadmap.RollupChecked(roadmap.Options{ProjectNames: names})
	rows = mcpClampRollupRows(activeMCPAllowlist, rows)
	if rows == nil {
		rows = []roadmap.RollupRow{}
	}
	done, total, active = 0, 0, 0
	for _, r := range rows {
		done += r.Done
		total += r.Total
		if r.Now != "" {
			active++
		}
	}
	payload := map[string]any{"projects": rows, "done": done, "total": total, "active": active, "hidden_workbenches": hidden}
	if len(sourceErrors) > 0 {
		payload["source_errors"] = sourceErrors
	}
	return payload
}

// mcpProjectRoadmapResource returns one project's full roadmap (campaigns +
// missions with tasks) from its in-repo manifest. An unresolvable project name
// (including one outside an active allowlist, which mcpAllowlistResolveProject
// refuses to even see) is a -32602 invalid-params, so a client gets a clear
// error rather than silence.
func mcpProjectRoadmapResource(project string) (any, *rpcError) {
	cfg, err := mcpAllowlistResolveProject(activeMCPAllowlist, project)
	if cfg == nil {
		return nil, &rpcError{Code: -32602, Message: fmt.Sprintf("could not resolve project %q: %v", project, err)}
	}
	manifest, err := registry.LoadManifest(cfg.WorkingDir)
	if err != nil {
		// No in-repo manifest is a valid empty roadmap, not an error.
		return map[string]any{
			"project":   cfg.Name,
			"campaigns": []registry.Campaign{},
			"missions":  []registry.Mission{},
		}, nil
	}
	campaigns := manifest.Campaigns
	if campaigns == nil {
		campaigns = []registry.Campaign{}
	}
	missions := manifest.Missions
	if missions == nil {
		missions = []registry.Mission{}
	}
	return map[string]any{
		"project":   cfg.Name,
		"campaigns": campaigns,
		"missions":  missions,
	}, nil
}

// ----- helpers ---------------------------------------------------------

// ----- server loop -----------------------------------------------------

// claudeDesktopConfigPath is where Claude Desktop reads its MCP server config
// on macOS.
func claudeDesktopConfigPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, "Library", "Application Support", "Claude", "claude_desktop_config.json")
}

// mcpSelfPath is the absolute path to the running commandem binary -- what Claude
// Desktop should exec. Falls back to "commandem" (resolved on Desktop's PATH) if
// the executable path can't be determined.
func mcpSelfPath() string {
	exe, err := os.Executable()
	if err != nil {
		return "commandem"
	}
	if resolved, rerr := filepath.EvalSymlinks(exe); rerr == nil {
		return resolved
	}
	return exe
}

// desktopServerEntry is the `commandem` MCP server block for Claude Desktop.
func desktopServerEntry() map[string]any {
	return map[string]any{
		"command": mcpSelfPath(),
		"args":    []string{"mcp"},
	}
}

// mcpServerKey is the server name under mcpServers. legacyMCPServerKey is the
// pre-rename name, cleaned up on uninstall so a user who installed before the
// rename isn't left with an orphaned "commandem" entry.
const mcpServerKey = "commandem"
const legacyMCPServerKey = "polaris"

// mcpInstallDesktop adds (or, when remove, drops) the `commandem` server entry in
// Claude Desktop's config, preserving every other key. Idempotent; a corrupt
// existing config is refused, never clobbered (mirrors the .mcp.json writer).
func mcpInstallDesktop(remove bool) int {
	path := claudeDesktopConfigPath()
	if path == "" {
		fmt.Fprintln(os.Stderr, "commandem: could not determine home directory.")
		return 1
	}
	// Write THROUGH a symlink (a dotfiles-managed config stays a link into the
	// user's repo) and keep the existing file's mode: the atomic rename used to
	// replace the link with a regular file and widen a 0600 config (which may
	// hold other servers' API keys in env blocks) to 0644 (MCP audit,
	// 2026-10-13). A brand-new file is created 0600 for the same reason.
	target := path
	perm := os.FileMode(0o600)
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		target = resolved
		if fi, serr := os.Stat(resolved); serr == nil {
			perm = fi.Mode().Perm()
		}
	} else if fi, lerr := os.Lstat(path); lerr == nil && fi.Mode()&os.ModeSymlink != 0 {
		fmt.Fprintf(os.Stderr, "commandem: %s is a symlink that does not resolve; refusing to replace it (fix the link first).\n", path)
		return 1
	}
	root := map[string]any{}
	if b, err := os.ReadFile(target); err == nil {
		if jerr := json.Unmarshal(b, &root); jerr != nil {
			fmt.Fprintf(os.Stderr, "commandem: %s exists but is not valid JSON; refusing to modify it (fix or remove it first): %v\n", path, jerr)
			return 1
		}
	} else if !os.IsNotExist(err) {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	} else if remove {
		fmt.Println("commandem: Claude Desktop config not found; nothing to remove.")
		return 0
	}

	var servers map[string]any
	switch v := root["mcpServers"].(type) {
	case nil:
		servers = map[string]any{}
	case map[string]any:
		servers = v
	default:
		// An array/string/number here is a config we don't understand;
		// replacing it would silently drop whatever the user put there.
		fmt.Fprintf(os.Stderr, "commandem: %s has a non-object \"mcpServers\" (%T); refusing to modify it (fix it first).\n", path, v)
		return 1
	}
	if remove {
		_, has := servers[mcpServerKey]
		_, hasLegacy := servers[legacyMCPServerKey]
		if !has && !hasLegacy {
			fmt.Println("commandem: not present in Claude Desktop's MCP config; nothing to do.")
			return 0
		}
		delete(servers, mcpServerKey)
		delete(servers, legacyMCPServerKey) // clean up a pre-rename entry too
	} else {
		delete(servers, legacyMCPServerKey) // migrate a pre-rename entry to the new key
		servers[mcpServerKey] = desktopServerEntry()
	}
	root["mcpServers"] = servers

	out, err := json.MarshalIndent(root, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	if err := store.WriteAtomic(target, append(out, '\n'), perm); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	// Pin the mode exactly: OpenFile's perm applies only when the tmp file is
	// created, so a stale tmp left by an earlier failed write could carry a
	// different mode across the rename.
	if err := os.Chmod(target, perm); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}

	if remove {
		fmt.Printf("commandem: removed the commandem MCP server from %s\n", path)
		fmt.Println("commandem: restart Claude Desktop for it to take effect.")
		return 0
	}
	fmt.Printf("commandem: wired the commandem MCP server into %s\n", path)
	fmt.Println("commandem: restart Claude Desktop -- commandem tools (status/search/recall/open) and your recipes then appear.")
	return 0
}

// mcpPrintConfig prints the Claude Desktop MCP config block for manual pasting
// (or for a client whose config lives elsewhere).
func mcpPrintConfig() int {
	block := map[string]any{"mcpServers": map[string]any{mcpServerKey: desktopServerEntry()}}
	out, err := json.MarshalIndent(block, "", "  ")
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	fmt.Printf("# Merge into your MCP client's config (Claude Desktop on macOS:\n#   %s):\n", claudeDesktopConfigPath())
	fmt.Println(string(out))
	return 0
}

func cmdMCP(cmd *cobra.Command, args []string) int {
	// `mcp add|ls|rm <project> ...` attaches ANY MCP server to a project's
	// .mcp.json (route-never-rebuild: we hand the agent the whole MCP ecosystem
	// instead of reimplementing integrations). A bare `mcp` still runs our own
	// stdio server, so this is back-compatible.
	if len(args) > 0 && args[0] == "remote" {
		return cmdMCPRemote(cmd, args[1:])
	}
	if handled, code := cmdMCPAttach(cmd, args); handled {
		return code
	}
	// Config-management sub-actions (write Claude Desktop's MCP config) run
	// before the stdio server starts. Everything else falls through to the
	// server, which is configured by the MCP client, not by flags.
	if ok, _ := cmd.Flags().GetBool("install-desktop"); ok {
		return mcpInstallDesktop(false)
	}
	if ok, _ := cmd.Flags().GetBool("uninstall-desktop"); ok {
		return mcpInstallDesktop(true)
	}
	if ok, _ := cmd.Flags().GetBool("print-config"); ok {
		return mcpPrintConfig()
	}

	// T4: --tools/--projects arm the server-side allowlist for this process.
	// Both empty (the default, every invocation before this unit) leaves
	// activeMCPAllowlist nil -- unrestricted, unchanged from before T4.
	toolsFlag, _ := cmd.Flags().GetString("tools")
	projectsFlag, _ := cmd.Flags().GetString("projects")
	activeMCPAllowlist = mcpAllowlistFromFlags(toolsFlag, projectsFlag)

	// Stderr is available for diagnostics (MCP clients ignore it).
	fmt.Fprintln(os.Stderr, "commandem: MCP server started (stdio).")
	if activeMCPAllowlist != nil {
		fmt.Fprintln(os.Stderr, "commandem: allowlist active (--tools/--projects); see `commandem mcp -h`.")
	}

	if err := mcpServeStdio(context.Background(), os.Stdin); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	return 0
}

// mcpHandlers builds the Handlers struct the protocol loop dispatches
// against, reading the package-level activeMCPAllowlist at call time (set by
// cmdMCP before mcpServeStdio runs, or directly by a test). Split out from
// mcpServeStdio so tests can drive mcp.Serve against real buffers without the
// stdout-redirection side effect below.
func mcpHandlers() mcp.Handlers {
	return mcp.Handlers{
		Name:        "commandem",
		Version:     resolveVersion(),
		ListTools:   mcpToolDefinitions,
		ListPrompts: mcpPromptDefinitions,
		CallTool:    mcpDispatchTool,
		// T4: tools/call is refused with -32601 for a name mcpToolAllowed
		// (the same check ListTools filters by) rejects, before CallTool
		// ever runs -- the protocol-boundary half of the allowlist.
		AllowTool: func(name string) bool { return mcpToolAllowed(activeMCPAllowlist, name) },
		GetPrompt: mcpDispatchPrompt,
		ListResources: func() []mcpResourceDef {
			return mcpFilterResourceDefs(activeMCPAllowlist, mcpResourceDefinitions())
		},
		ReadResource: mcpReadResource,
	}
}

// mcpServeStdio runs the MCP server with the process's REAL stdout as the
// protocol channel and os.Stdout pointed at stderr for the server's lifetime.
// Over stdio, stdout IS the JSON-RPC stream, and handlers reach code written
// for the CLI: internal/actions' Open* print "commandem: opened ..." with
// fmt.Printf, so commandem_open injected a non-JSON line ahead of its
// response (MCP audit, 2026-10-13). Redirecting the variable, rather than
// threading a writer through every action, also covers any FUTURE stray
// print reached from a tool body.
func mcpServeStdio(ctx context.Context, in io.Reader) error {
	proto := os.Stdout
	os.Stdout = os.Stderr
	defer func() { os.Stdout = proto }()

	// The protocol framing lives in internal/mcp; the tool/prompt bodies (which
	// reach commandem's internal packages) are registered here as handlers.
	return mcp.Serve(ctx, in, proto, mcpHandlers())
}
