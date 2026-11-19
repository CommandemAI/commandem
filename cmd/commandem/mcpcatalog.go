package main

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
)

// mcpCatalogEntry is one curated, well-known MCP server the app marketplace lists
// and `mcp add <proj> <preset>` can wire in one step. Route-never-rebuild: these
// are pointers to OTHER people's MCP servers, not commandem re-implementations.
type mcpCatalogEntry struct {
	Name        string   `json:"name"`        // preset id (the `mcp add` name)
	Title       string   `json:"title"`       // display label
	Description string   `json:"description"` // one line
	Category    string   `json:"category"`    // google | dev | design | data | database | project-management | monitoring | web
	Remote      bool     `json:"remote"`      // true=http(url), false=stdio(command)
	URL         string   `json:"url,omitempty"`
	Command     []string `json:"command,omitempty"` // stdio: command + args
	NeedsToken  bool     `json:"needs_token"`       // requires --bearer/--header (remote) or an env token
	TokenHint   string   `json:"token_hint,omitempty"`
	// EnvVars is the declared set of env var NAMES a stdio preset needs (e.g.
	// Slack's SLACK_BOT_TOKEN). `mcp add` never reads or stores a VALUE for
	// these -- see mcpEnvRefsFromFlags in mcpattach.go. A value lives only in
	// the user's own shell/agent-launch environment; .mcp.json carries just a
	// "${NAME}" reference.
	EnvVars []string `json:"env_vars,omitempty"`
	// ReadOnly marks this preset as the restricted variant of a server that
	// also ships a write-capable one under a different preset name (e.g.
	// github-readonly vs github). Informational -- it does not change what
	// mcp add writes.
	ReadOnly bool `json:"read_only,omitempty"`
	// Source names who maintains the server this preset points at:
	// "official" (the vendor/project itself) or "community" (a third-party
	// server standing in for one, e.g. Slack's archived reference server).
	// Always set, never inferred -- a catalog entry should say this plainly
	// rather than leaving a reader to guess from the URL/command.
	Source  string `json:"source"`
	DocsURL string `json:"docs_url,omitempty"`
}

// mcpHostPlaceholder marks a preset whose URL is per-instance, not a fixed
// vendor endpoint (e.g. a self-managed GitLab). `mcp add` requires an
// explicit --host to fill it in; see requiresHost and validMCPHost
// (mcpattach.go). Detected from the URL itself -- never a separate bool --
// so the two can't drift apart.
const mcpHostPlaceholder = "{{host}}"

// requiresHost reports whether this preset needs a --host substitution
// before its URL is usable.
func (e *mcpCatalogEntry) requiresHost() bool {
	return strings.Contains(e.URL, mcpHostPlaceholder)
}

// transport reports the wire shape for --json consumers: "http" for a
// remote server addressed by URL, "stdio" for a local command. Derived from
// Remote, never stored twice.
func (e *mcpCatalogEntry) transport() string {
	if e.Remote {
		return "http"
	}
	return "stdio"
}

// authRequirement is a short machine-readable tag summarizing what `mcp add`
// needs before this preset will work, for a --json consumer that wants to
// filter/sort by auth shape without parsing TokenHint prose. The prose
// itself (TokenHint) stays the source of truth for the specifics (e.g.
// Sentry's non-standard header scheme); this is only a coarse category.
func (e *mcpCatalogEntry) authRequirement() string {
	switch {
	case e.NeedsToken && len(e.EnvVars) > 0:
		return "token+env"
	case e.NeedsToken:
		return "token"
	case len(e.EnvVars) > 0:
		return "env"
	default:
		return "none"
	}
}

// mcpCatalog is the curated starter selection. Kept small + honest: each is a
// real, documented MCP server. URLs for authenticated remotes may need the user's
// own project/token; the marketplace surfaces TokenHint for those.
// Pins below are bumped deliberately (look up the version, review the changelog,
// update here), never by floating on @latest. TestMCPCatalogCommandsArePinned
// enforces it.
var mcpCatalog = []mcpCatalogEntry{
	{
		Name: "gemini-agent-platform", Title: "Gemini Enterprise Agent Platform",
		Description: "Google's remote MCP server (Vertex AI) exposing generate/predict/notebook/prompts toolsets.",
		Category:    "google", Remote: true, Source: "official",
		URL:        "https://aiplatform.googleapis.com/mcp/generate",
		NeedsToken: true,
		TokenHint:  "An access token: `gcloud auth print-access-token` (full mode) or your express API key.",
		DocsURL:    "https://docs.cloud.google.com/gemini-enterprise-agent-platform/reference/use-agent-platform-mcp",
	},
	{
		Name: "figma", Title: "Figma",
		Description: "Read Figma frames, variables, and design context (the design->code intake).",
		Category:    "design", Remote: true, Source: "official",
		URL:     "https://mcp.figma.com/mcp",
		DocsURL: "https://www.figma.com/developers/mcp",
	},
	{
		Name: "github", Title: "GitHub",
		Description: "Repos, issues, PRs, and code search over the official GitHub MCP server -- full read/write toolset. Prefer `github-readonly` unless the agent needs to push/merge/comment.",
		Category:    "dev", Remote: true, Source: "official",
		URL:        "https://api.githubcopilot.com/mcp/",
		NeedsToken: true,
		TokenHint:  "A GitHub token: `gh auth token` or a fine-grained PAT.",
		DocsURL:    "https://github.com/github/github-mcp-server",
	},
	{
		Name: "github-readonly", Title: "GitHub (read-only)",
		Description: "Read-only GitHub: repos, issues, PRs, actions, code search -- no write/mutate tools exposed. The safer default; use `github` only when the agent needs to write.",
		Category:    "dev", Remote: true, Source: "official", ReadOnly: true,
		URL:        "https://api.githubcopilot.com/mcp/readonly",
		NeedsToken: true,
		TokenHint:  "A GitHub token: `gh auth token` or a fine-grained PAT.",
		DocsURL:    "https://github.com/github/github-mcp-server/blob/main/README.md#read-only-mode",
	},
	{
		Name: "filesystem", Title: "Filesystem",
		Description: "Read/write files under a directory you grant (official reference server).",
		Category:    "dev", Remote: false, Source: "official",
		Command: []string{"npx", "-y", "@modelcontextprotocol/server-filesystem@2.4.0", "."},
		DocsURL: "https://github.com/modelcontextprotocol/servers/tree/main/src/filesystem",
	},
	{
		Name: "fetch", Title: "Fetch (web)",
		Description: "Fetch a URL and return its content as markdown (official reference server).",
		Category:    "web", Remote: false, Source: "official",
		Command: []string{"uvx", "mcp-server-fetch==2026.11.18"},
		DocsURL: "https://github.com/modelcontextprotocol/servers/tree/main/src/fetch",
	},
	{
		Name: "context7", Title: "Context7 (library docs)",
		Description: "Up-to-date, version-specific docs + code examples for libraries.",
		Category:    "dev", Remote: true, Source: "official",
		URL:       "https://mcp.context7.com/mcp",
		TokenHint: "Works unauthenticated at IP-based rate limits. A free key (context7.com/dashboard) raises the limit and unlocks private-repo indexing -- optional, not required (pass it via --header 'Authorization: Bearer <key>').",
		DocsURL:   "https://github.com/upstash/context7",
	},
	{
		Name: "playwright", Title: "Playwright (browser automation)",
		Description: "Drive and inspect a real browser via Playwright's accessibility tree (clicks, forms, navigation, screenshots, network). Not a security boundary: browser_run_code_unsafe runs arbitrary JS in the server process, and navigating to an untrusted page feeds its content into agent context.",
		Category:    "dev", Remote: false, Source: "official",
		Command: []string{"npx", "-y", "@playwright/mcp@0.0.86"},
		DocsURL: "https://github.com/microsoft/playwright-mcp",
	},
	{
		Name: "chrome-devtools", Title: "Chrome DevTools (perf + debugging)",
		Description: "Control a live Chrome: performance traces/Core Web Vitals, network/console inspection, Lighthouse audits, screenshots. Sends opt-out usage telemetry to Google by default (set CHROME_DEVTOOLS_MCP_NO_USAGE_STATISTICS=1 to disable).",
		Category:    "dev", Remote: false, Source: "official",
		Command: []string{"npx", "-y", "chrome-devtools-mcp@1.13.0"},
		DocsURL: "https://github.com/ChromeDevTools/chrome-devtools-mcp",
	},
	{
		Name: "linear-readonly", Title: "Linear (read-only)",
		Description: "Read Linear issues, projects, and comments live during chat -- no create/update/comment tools exposed. The safer default; use `linear` only when the agent needs to write.",
		Category:    "project-management", Remote: true, Source: "official", ReadOnly: true,
		URL:        "https://mcp.linear.app/mcp/readonly",
		NeedsToken: true,
		TokenHint:  "First connection opens a browser OAuth prompt against your Linear workspace.",
		DocsURL:    "https://linear.app/docs/mcp",
	},
	{
		Name: "linear", Title: "Linear",
		Description: "Linear issues, projects, and comments -- read AND write live during chat. Distinct from the one-way `commandem sync linear` (status push out only); prefer `linear-readonly` unless the agent needs to write.",
		Category:    "project-management", Remote: true, Source: "official",
		URL:        "https://mcp.linear.app/mcp",
		NeedsToken: true,
		TokenHint:  "First connection opens a browser OAuth prompt against your Linear workspace.",
		DocsURL:    "https://linear.app/docs/mcp",
	},
	{
		Name: "gitlab", Title: "GitLab",
		Description: "GitLab issues, merge requests, and pipelines on your own GitLab instance (gitlab.com or self-managed). Also reaches GitLab Duo Agent Platform sessions (start_duo_session) through the same server -- a second orchestrator reachable through this preset. Needs --host (no fixed vendor URL).",
		Category:    "dev", Remote: true, Source: "official",
		URL:        "https://" + mcpHostPlaceholder + "/api/v4/mcp",
		NeedsToken: true,
		TokenHint:  "A fine-grained personal access token with the 'MCP tool' resource + Execute permission (Settings > Access Tokens). Legacy/classic PATs and project/group tokens are rejected (403).",
		DocsURL:    "https://docs.gitlab.com/user/model_context_protocol/mcp_server/",
	},
	{
		Name: "supabase", Title: "Supabase",
		Description: "Supabase database, auth, storage, and edge functions -- read-only by default. execute_sql/apply_migration run arbitrary SQL/DDL against a real project, so write access is deliberately not the default here.",
		Category:    "database", Remote: true, Source: "official", ReadOnly: true,
		URL:        "https://mcp.supabase.com/mcp?read_only=true",
		NeedsToken: true,
		TokenHint:  "First connection opens a browser OAuth prompt. For project-scoped/local use, create a Personal Access Token at supabase.com/dashboard/account/tokens.",
		DocsURL:    "https://supabase.com/docs/guides/getting-started/mcp",
	},
	{
		Name: "sentry", Title: "Sentry",
		Description: "Sentry error tracking: inspect issues, traces, and releases. Stack traces/breadcrumbs can carry PII into agent context; *:write scopes let a compromised token mutate alerting rules.",
		Category:    "monitoring", Remote: true, Source: "official",
		URL:        "https://mcp.sentry.dev/mcp",
		NeedsToken: true,
		TokenHint:  "Create a User Auth Token at sentry.io/settings/account/api/auth-tokens/ with org:read, project:read, team:read (add *:write only to let the agent mutate Sentry state). Sentry's header is NOT standard Bearer -- pass --header 'Authorization: Sentry-Bearer <token>', not --bearer.",
		DocsURL:    "https://mcp.sentry.dev",
	},
	{
		Name: "slack", Title: "Slack",
		Description: "Slack channels, messages, and users. Community-maintained successor to Anthropic's archived reference Slack server (the official one is retired). Channel history is user-authored free text read into agent context; posting is visible to the whole workspace.",
		Category:    "web", Remote: false, Source: "community",
		Command: []string{"npx", "-y", "@zencoderai/slack-mcp-server@0.0.1"},
		EnvVars: []string{"SLACK_BOT_TOKEN", "SLACK_TEAM_ID"},
		DocsURL: "https://github.com/zencoderai/slack-mcp-server",
	},
}

// mcpCatalogLookup returns the preset by name (case-insensitive), or nil.
func mcpCatalogLookup(name string) *mcpCatalogEntry {
	for i := range mcpCatalog {
		if strings.EqualFold(mcpCatalog[i].Name, name) {
			return &mcpCatalog[i]
		}
	}
	return nil
}

// mcpCatalogTarget turns a preset into the `mcpSpecFor` target args (a URL for a
// remote, or command+args for stdio).
func (e *mcpCatalogEntry) target() []string {
	if e.Remote {
		return []string{e.URL}
	}
	return e.Command
}

// mcpCatalogEntryOut is the --json shape: the entry plus fields derived at
// display time (never stored twice on mcpCatalogEntry itself, so they can't
// drift from the data they're computed from).
type mcpCatalogEntryOut struct {
	mcpCatalogEntry
	Transport    string `json:"transport"`
	Auth         string `json:"auth"`
	RequiresHost bool   `json:"requires_host,omitempty"`
}

func mcpCatalogForJSON() []mcpCatalogEntryOut {
	out := make([]mcpCatalogEntryOut, len(mcpCatalog))
	for i, e := range mcpCatalog {
		out[i] = mcpCatalogEntryOut{
			mcpCatalogEntry: e,
			Transport:       e.transport(),
			Auth:            e.authRequirement(),
			RequiresHost:    e.requiresHost(),
		}
	}
	return out
}

// cmdMCPCatalog handles `mcp catalog [--json]`: the marketplace's data source.
func cmdMCPCatalog(jsonOut bool) int {
	if jsonOut {
		out, _ := json.MarshalIndent(map[string]any{"servers": mcpCatalogForJSON()}, "", "  ")
		fmt.Println(string(out))
		return 0
	}
	cat := append([]mcpCatalogEntry(nil), mcpCatalog...)
	sort.Slice(cat, func(i, j int) bool {
		if cat[i].Category != cat[j].Category {
			return cat[i].Category < cat[j].Category
		}
		return cat[i].Name < cat[j].Name
	})
	fmt.Println("MCP servers you can add (commandem mcp add <project> <name>):")
	fmt.Println()
	lastCat := ""
	for _, e := range cat {
		if e.Category != lastCat {
			fmt.Printf("  [%s]\n", e.Category)
			lastCat = e.Category
		}
		var tags []string
		if e.NeedsToken {
			tags = append(tags, "needs --bearer")
		}
		if len(e.EnvVars) > 0 {
			tags = append(tags, "needs --env "+strings.Join(e.EnvVars, ", --env "))
		}
		if e.requiresHost() {
			tags = append(tags, "needs --host")
		}
		if e.ReadOnly {
			tags = append(tags, "read-only")
		}
		if e.Source == "community" {
			tags = append(tags, "community")
		}
		tag := ""
		if len(tags) > 0 {
			tag = "  (" + strings.Join(tags, "; ") + ")"
		}
		fmt.Printf("    %-22s %s%s\n", e.Name, e.Description, tag)
		// Show TokenHint whenever it's set, not only when NeedsToken is true --
		// an "optional but beneficial" credential (e.g. Context7's free-tier
		// key) deserves the same visible nudge a required one gets, and today
		// it was invisible outside --json.
		if e.TokenHint != "" {
			fmt.Printf("    %-22s %s\n", "", e.TokenHint)
		}
	}
	fmt.Println()
	fmt.Println("Add one:  commandem mcp add <project> <name>" +
		"  (append --bearer <token> / --env <NAME> / --host <hostname> for the ones that need it)")
	return 0
}
