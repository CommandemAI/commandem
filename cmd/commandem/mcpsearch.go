package main

// Mission 835: `commandem mcp search <query>` -- query the OFFICIAL MCP
// registry (registry.modelcontextprotocol.io) for published servers, so a
// user isn't limited to commandem's own small curated catalog
// (mcpcatalog.go) for discovery.
//
// Contract pinned from a DIRECT, LIVE read of the registry's own OpenAPI
// spec and several real GET /v0.1/servers requests on 2026-10-14 (see
// the 2026 10 14 plugin deepdive mcp note (internal) for the research and
// docs/plans/... Mission text) -- not assumed from docs alone:
//
//   - Base: https://registry.modelcontextprotocol.io, endpoint /v0.1/servers
//     (NOT /v0, an earlier, superseded version).
//   - `search` is a case-insensitive SUBSTRING match on the server NAME
//     ONLY, never the description -- confirmed: a query matching only
//     description text returns {"servers":[],"metadata":{"count":0}}.
//   - Anonymous read: no `security:` requirement on GET /v0.1/servers* in
//     the registry's own OpenAPI spec, confirmed against the live endpoint
//     (no auth header sent or expected). Only PUBLISH-side endpoints need a
//     bearer token; this client never sends one.
//   - `limit` is bounded [1,100] server-side (confirmed: 0 and 101 both 422).
//   - Response shape is `{"servers":[...],"metadata":{"nextCursor"?,"count"}}`
//     -- an object with a named array, never a bare array (the superseded
//     /v0 shape commandem's own --json convention also never emits).
//   - Each `servers[]` ITEM wraps the publisher-authored fields in a
//     `server` sub-object with a sibling, registry-owned `_meta` object --
//     this is the one detail the deep-dive doc's prose paraphrase flattened;
//     confirmed by reading a live response directly, not by inference.
//   - NO popularity signal exists anywhere in the registry's own schema
//     (confirmed: the only place `download_count` appears in the registry's
//     repo is as an illustrative example of what a third-party AGGREGATOR'S
//     `_meta` key MIGHT carry -- never a field the official registry itself
//     populates). So results are ranked by RELEVANCE ONLY (exact match,
//     then substring position, then alphabetical) -- never implying a
//     popularity signal that does not exist.

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// mcpRegistryBaseURL is the live, official MCP registry. COMMANDEM_MCP_REGISTRY_URL
// overrides it -- the same "named, env-overridable base URL" shape as every
// other testable HTTP client in this codebase, so tests never touch the
// real network (httptest only).
const mcpRegistryBaseURL = "https://registry.modelcontextprotocol.io"

func mcpRegistryEffectiveBaseURL() string {
	if v := strings.TrimSpace(os.Getenv("COMMANDEM_MCP_REGISTRY_URL")); v != "" {
		return v
	}
	return mcpRegistryBaseURL
}

// mcpRegistryMaxBody bounds a single response read -- the registry is a
// large public index; nothing this client does needs more than a few MB.
const mcpRegistryMaxBody = 4 << 20

const (
	mcpRegistryDefaultLimit = 10
	mcpRegistryMaxLimit     = 100
)

// --- registry wire shapes (verified against the LIVE API, 2026-10-14) -----

type mcpRegistryResponse struct {
	Servers  []mcpRegistryEntry  `json:"servers"`
	Metadata mcpRegistryMetadata `json:"metadata"`
}

type mcpRegistryMetadata struct {
	NextCursor string `json:"nextCursor,omitempty"`
	Count      int    `json:"count"`
}

// mcpRegistryEntry is one `servers[]` item. The registry wraps the
// publisher-authored description in `server` and adds its OWN `_meta`
// sibling (status/timestamps) -- NOT a single flat object, confirmed by
// direct read of a live response.
type mcpRegistryEntry struct {
	Server mcpRegistryServer    `json:"server"`
	Meta   mcpRegistryEntryMeta `json:"_meta"`
}

type mcpRegistryEntryMeta struct {
	Official *mcpRegistryOfficialMeta `json:"io.modelcontextprotocol.registry/official,omitempty"`
}

type mcpRegistryOfficialMeta struct {
	Status string `json:"status,omitempty"`
}

type mcpRegistryServer struct {
	Name        string               `json:"name"`
	Description string               `json:"description"`
	Version     string               `json:"version"`
	Repository  *mcpRegistryRepo     `json:"repository,omitempty"`
	Packages    []mcpRegistryPackage `json:"packages,omitempty"`
	Remotes     []mcpRegistryRemote  `json:"remotes,omitempty"`
}

type mcpRegistryRepo struct {
	URL    string `json:"url,omitempty"`
	Source string `json:"source,omitempty"`
}

type mcpRegistryPackage struct {
	RegistryType string `json:"registryType,omitempty"`
	Identifier   string `json:"identifier,omitempty"`
}

type mcpRegistryRemote struct {
	Type string `json:"type,omitempty"`
	URL  string `json:"url,omitempty"`
}

// mcpRegistryShortName returns the display segment after the last "/" (the
// registry's reverse-DNS-namespaced names, e.g.
// "io.github.microsoft/playwright-mcp" -> "playwright-mcp"). Used only for
// ranking/cross-reference; the full Name is still what's printed.
func mcpRegistryShortName(name string) string {
	if i := strings.LastIndex(name, "/"); i >= 0 {
		return name[i+1:]
	}
	return name
}

// mcpRegistrySearch queries baseURL for name-substring matches. baseURL is a
// parameter (not a package global) so a test points it at an httptest
// server; the real CLI path uses mcpRegistryEffectiveBaseURL().
func mcpRegistrySearch(ctx context.Context, baseURL, query string, limit int) (*mcpRegistryResponse, error) {
	return mcpRegistrySearchWithClient(ctx, http.DefaultClient, baseURL, query, limit)
}

func mcpRegistrySearchWithClient(ctx context.Context, client *http.Client, baseURL, query string, limit int) (*mcpRegistryResponse, error) {
	if limit <= 0 {
		limit = mcpRegistryDefaultLimit
	}
	if limit > mcpRegistryMaxLimit {
		limit = mcpRegistryMaxLimit
	}
	u, err := url.Parse(strings.TrimRight(baseURL, "/") + "/v0.1/servers")
	if err != nil {
		return nil, fmt.Errorf("invalid MCP registry URL. Check COMMANDEM_MCP_REGISTRY_URL and try again")
	}
	q := u.Query()
	q.Set("search", query)
	q.Set("limit", strconv.Itoa(limit))
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, fmt.Errorf("could not create the MCP registry request. Check COMMANDEM_MCP_REGISTRY_URL and try again")
	}
	// Anonymous read, by design: GET /v0.1/servers* carries no auth
	// requirement in the registry's own spec. Never attach a credential
	// here -- there is nothing commandem holds that this endpoint needs.
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("could not contact the MCP registry. Check the network connection and registry URL, then try again")
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		// The response body and reason phrase are upstream text. Use only
		// the parsed status code so opaque secrets and HTML stay upstream.
		return nil, fmt.Errorf("MCP registry returned HTTP %d. Check the registry URL or try again later", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, mcpRegistryMaxBody))
	if err != nil {
		return nil, fmt.Errorf("could not read the MCP registry response. Try again")
	}
	// Reject a bare-array response (the superseded /v0 contract) loudly
	// rather than silently decoding it into an empty Servers slice -- a
	// version reversion should be visible, not indistinguishable from "no
	// results".
	if t := bytes.TrimSpace(body); len(t) > 0 && t[0] == '[' {
		return nil, fmt.Errorf("MCP registry returned a bare array, not the {servers,metadata} object this client expects " +
			"(possible endpoint version reversion to the superseded /v0 contract)")
	}
	var out mcpRegistryResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("could not decode the MCP registry response. Check the registry URL or try again later")
	}
	return &out, nil
}

// mcpRegistryRank orders results by RELEVANCE ONLY -- there is no popularity
// signal to sort by (see the package doc comment). Exact short-name match
// first, then how early the query appears in the short name, then
// alphabetical. The registry's own ordering is not assumed stable.
func mcpRegistryRank(entries []mcpRegistryEntry, query string) []mcpRegistryEntry {
	q := strings.ToLower(strings.TrimSpace(query))
	out := append([]mcpRegistryEntry(nil), entries...)
	sort.SliceStable(out, func(i, j int) bool {
		ni := strings.ToLower(mcpRegistryShortName(out[i].Server.Name))
		nj := strings.ToLower(mcpRegistryShortName(out[j].Server.Name))
		ei, ej := ni == q, nj == q
		if ei != ej {
			return ei
		}
		pi, pj := strings.Index(ni, q), strings.Index(nj, q)
		if pi == -1 {
			pi = len(ni)
		}
		if pj == -1 {
			pj = len(nj)
		}
		if pi != pj {
			return pi < pj
		}
		return ni < nj
	})
	return out
}

// mcpCatalogMatchByRepo cross-references a registry hit against commandem's
// own curated catalog by an EXACT repository URL match (trimmed, case-
// insensitive) -- never a fuzzy name guess, so a reported match is always
// genuinely the same upstream project. Returns nil when there's no match,
// which is the common case (the catalog is small; most registry hits have
// no commandem preset yet).
func mcpCatalogMatchByRepo(repoURL string) *mcpCatalogEntry {
	r := strings.ToLower(strings.TrimRight(strings.TrimSpace(repoURL), "/"))
	if r == "" {
		return nil
	}
	for i := range mcpCatalog {
		d := strings.ToLower(strings.TrimRight(mcpCatalog[i].DocsURL, "/"))
		if d != "" && d == r {
			return &mcpCatalog[i]
		}
	}
	return nil
}

// mcpSearchResultOut is one printed/--json result row.
type mcpSearchResultOut struct {
	Name            string `json:"name"`
	Description     string `json:"description"`
	Version         string `json:"version"`
	RepositoryURL   string `json:"repository_url,omitempty"`
	Status          string `json:"status,omitempty"`
	CommandemPreset string `json:"commandem_preset,omitempty"`
}

// cmdMCPSearch handles `mcp search <query>`.
func cmdMCPSearch(query string, limit int, jsonOut bool) int {
	query = strings.TrimSpace(query)
	if query == "" {
		fmt.Fprintln(os.Stderr, "commandem: `mcp search` needs a <query>.")
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), mcpRegistryTimeout)
	defer cancel()
	resp, err := mcpRegistrySearch(ctx, mcpRegistryEffectiveBaseURL(), query, limit)
	if err != nil {
		fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
		return 1
	}
	ranked := mcpRegistryRank(resp.Servers, query)

	results := make([]mcpSearchResultOut, 0, len(ranked))
	for _, e := range ranked {
		row := mcpSearchResultOut{
			Name: e.Server.Name, Description: e.Server.Description, Version: e.Server.Version,
		}
		if e.Server.Repository != nil {
			row.RepositoryURL = e.Server.Repository.URL
			if preset := mcpCatalogMatchByRepo(e.Server.Repository.URL); preset != nil {
				row.CommandemPreset = preset.Name
			}
		}
		if e.Meta.Official != nil {
			row.Status = e.Meta.Official.Status
		}
		results = append(results, row)
	}

	if jsonOut {
		out, _ := json.MarshalIndent(map[string]any{
			"query": query, "count": len(results), "results": results,
			"registry": mcpRegistryEffectiveBaseURL(),
		}, "", "  ")
		fmt.Println(string(out))
		return 0
	}

	if len(results) == 0 {
		fmt.Printf("commandem: no MCP registry servers matched %q (name-substring only, not description).\n", query)
		return 0
	}
	fmt.Printf("MCP registry servers matching %q (%d, by relevance -- the registry carries no popularity signal):\n\n", query, len(results))
	for _, r := range results {
		fmt.Printf("  %s (v%s)\n    %s\n", r.Name, r.Version, r.Description)
		if r.RepositoryURL != "" {
			fmt.Printf("    %s\n", r.RepositoryURL)
		}
		if r.CommandemPreset != "" {
			fmt.Printf("    -> a verified commandem preset already exists: `mcp add <project> %s`\n", r.CommandemPreset)
		}
	}
	fmt.Println("\nA registry entry is the vendor's OWN description, not reviewed by commandem;" +
		" `mcp catalog` lists commandem's smaller, hand-verified set.")
	return 0
}

// mcpRegistryTimeout bounds one `mcp search` network round trip.
const mcpRegistryTimeout = 15 * time.Second
