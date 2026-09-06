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
	Category    string   `json:"category"`    // google | dev | design | data | web
	Remote      bool     `json:"remote"`      // true=http(url), false=stdio(command)
	URL         string   `json:"url,omitempty"`
	Command     []string `json:"command,omitempty"` // stdio: command + args
	NeedsToken  bool     `json:"needs_token"`       // requires --bearer (remote) or an env token
	TokenHint   string   `json:"token_hint,omitempty"`
	DocsURL     string   `json:"docs_url,omitempty"`
}

// mcpCatalog is the curated starter selection. Kept small + honest: each is a
// real, documented MCP server. URLs for authenticated remotes may need the user's
// own project/token; the marketplace surfaces TokenHint for those.
var mcpCatalog = []mcpCatalogEntry{
	{
		Name: "gemini-agent-platform", Title: "Gemini Enterprise Agent Platform",
		Description: "Google's remote MCP server (Vertex AI) exposing generate/predict/notebook/prompts toolsets.",
		Category:    "google", Remote: true,
		URL:        "https://aiplatform.googleapis.com/mcp/generate",
		NeedsToken: true,
		TokenHint:  "An access token: `gcloud auth print-access-token` (full mode) or your express API key.",
		DocsURL:    "https://docs.cloud.google.com/gemini-enterprise-agent-platform/reference/use-agent-platform-mcp",
	},
	{
		Name: "figma", Title: "Figma",
		Description: "Read Figma frames, variables, and design context (the design->code intake).",
		Category:    "design", Remote: true,
		URL:     "https://mcp.figma.com/mcp",
		DocsURL: "https://www.figma.com/developers/mcp",
	},
	{
		Name: "github", Title: "GitHub",
		Description: "Repos, issues, PRs, and code search over the official GitHub MCP server.",
		Category:    "dev", Remote: true,
		URL:        "https://api.githubcopilot.com/mcp/",
		NeedsToken: true,
		TokenHint:  "A GitHub token: `gh auth token` or a fine-grained PAT.",
		DocsURL:    "https://github.com/github/github-mcp-server",
	},
	{
		Name: "filesystem", Title: "Filesystem",
		Description: "Read/write files under a directory you grant (official reference server).",
		Category:    "dev", Remote: false,
		Command: []string{"npx", "-y", "@modelcontextprotocol/server-filesystem", "."},
		DocsURL: "https://github.com/modelcontextprotocol/servers/tree/main/src/filesystem",
	},
	{
		Name: "fetch", Title: "Fetch (web)",
		Description: "Fetch a URL and return its content as markdown (official reference server).",
		Category:    "web", Remote: false,
		Command: []string{"npx", "-y", "@modelcontextprotocol/server-fetch"},
		DocsURL: "https://github.com/modelcontextprotocol/servers/tree/main/src/fetch",
	},
	{
		Name: "context7", Title: "Context7 (library docs)",
		Description: "Up-to-date, version-specific docs + code examples for libraries.",
		Category:    "dev", Remote: true,
		URL:     "https://mcp.context7.com/mcp",
		DocsURL: "https://github.com/upstash/context7",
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

// cmdMCPCatalog handles `mcp catalog [--json]`: the marketplace's data source.
func cmdMCPCatalog(jsonOut bool) int {
	if jsonOut {
		out, _ := json.MarshalIndent(map[string]any{"servers": mcpCatalog}, "", "  ")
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
		tok := ""
		if e.NeedsToken {
			tok = "  (needs --bearer)"
		}
		fmt.Printf("    %-22s %s%s\n", e.Name, e.Description, tok)
	}
	fmt.Println()
	fmt.Println("Add one:  commandem mcp add <project> <name>" +
		"  (append --bearer <token> for the ones that need it)")
	return 0
}
