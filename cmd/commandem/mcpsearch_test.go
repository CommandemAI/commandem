package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Mission 835. The registry contract is pinned from a direct, live read of
// https://registry.modelcontextprotocol.io/v0.1/servers on 2026-10-14 (see
// the 2026 10 14 plugin deepdive mcp note (internal)): anonymous GET, search is a
// case-insensitive substring match on the server NAME only (never
// description), and -- the detail the deep-dive doc's paraphrase flattened --
// each `servers[]` item wraps the publisher-authored fields in a `server`
// sub-object with a sibling registry-owned `_meta`, not a single flat object.
// Fixtures below are shaped exactly like real captured responses.

const mcpRegistryFixtureOK = `{
  "servers": [
    {
      "server": {
        "name": "io.github.microsoft/playwright-mcp",
        "description": "Browser automation via Playwright's accessibility tree.",
        "version": "1.2.0",
        "repository": {"url": "https://github.com/microsoft/playwright-mcp", "source": "github"},
        "packages": [{"registryType": "npm", "identifier": "@playwright/mcp"}]
      },
      "_meta": {
        "io.modelcontextprotocol.registry/official": {"status": "active"}
      }
    },
    {
      "server": {
        "name": "com.example/playwright-stealth",
        "description": "Stealth-mode browser automation.",
        "version": "0.2.2",
        "repository": {"url": "https://github.com/example/playwright-stealth"}
      },
      "_meta": {
        "io.modelcontextprotocol.registry/official": {"status": "active"}
      }
    }
  ],
  "metadata": {"nextCursor": "com.example/playwright-stealth:0.2.2", "count": 2}
}`

const mcpRegistryFixtureEmpty = `{"servers":[],"metadata":{"count":0}}`

func TestMCPRegistrySearchParsesRealShape(t *testing.T) {
	var gotPath, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.Query().Get("search")
		// Anonymous read: never attach or expect an auth header.
		if r.Header.Get("Authorization") != "" {
			t.Errorf("request carried an Authorization header; the registry's GET is anonymous")
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(mcpRegistryFixtureOK))
	}))
	defer srv.Close()

	resp, err := mcpRegistrySearch(t.Context(), srv.URL, "playwright", 10)
	if err != nil {
		t.Fatalf("mcpRegistrySearch: %v", err)
	}
	if gotPath != "/v0.1/servers" {
		t.Errorf("path = %q, want /v0.1/servers", gotPath)
	}
	if gotQuery != "playwright" {
		t.Errorf("search query = %q, want playwright", gotQuery)
	}
	if resp.Metadata.Count != 2 {
		t.Errorf("metadata.count = %d, want 2", resp.Metadata.Count)
	}
	if len(resp.Servers) != 2 {
		t.Fatalf("got %d servers, want 2", len(resp.Servers))
	}
	if resp.Servers[0].Server.Name != "io.github.microsoft/playwright-mcp" {
		t.Errorf("Server.Name = %q", resp.Servers[0].Server.Name)
	}
	if resp.Servers[0].Server.Repository.URL != "https://github.com/microsoft/playwright-mcp" {
		t.Errorf("Repository.URL not parsed: %+v", resp.Servers[0].Server.Repository)
	}
	if resp.Servers[0].Meta.Official.Status != "active" {
		t.Errorf("_meta status not parsed: %+v", resp.Servers[0].Meta)
	}
}

func TestMCPRegistrySearchEmptyResult(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(mcpRegistryFixtureEmpty))
	}))
	defer srv.Close()

	resp, err := mcpRegistrySearch(t.Context(), srv.URL, "zzzznonexistent", 10)
	if err != nil {
		t.Fatalf("mcpRegistrySearch: %v", err)
	}
	if len(resp.Servers) != 0 || resp.Metadata.Count != 0 {
		t.Errorf("expected an empty result, got %+v", resp)
	}
}

// A bare-array response is the superseded /v0 contract; rejecting it loudly
// (rather than silently returning no results) catches an endpoint reversion.
func TestMCPRegistrySearchRejectsBareArray(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"name":"x"}]`))
	}))
	defer srv.Close()

	_, err := mcpRegistrySearch(t.Context(), srv.URL, "x", 10)
	if err == nil {
		t.Fatal("expected an error for a bare-array response, got nil")
	}
	if !strings.Contains(err.Error(), "array") {
		t.Errorf("error doesn't name the bare-array mismatch: %v", err)
	}
}

func TestMCPRegistrySearchLimitClamped(t *testing.T) {
	var gotLimit string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotLimit = r.URL.Query().Get("limit")
		_, _ = w.Write([]byte(mcpRegistryFixtureEmpty))
	}))
	defer srv.Close()

	if _, err := mcpRegistrySearch(t.Context(), srv.URL, "x", 0); err != nil {
		t.Fatal(err)
	}
	if gotLimit != "10" {
		t.Errorf("limit=0 should default to 10, got %q", gotLimit)
	}

	if _, err := mcpRegistrySearch(t.Context(), srv.URL, "x", 1000); err != nil {
		t.Fatal(err)
	}
	if gotLimit != "100" {
		t.Errorf("limit=1000 should clamp to the registry's max of 100, got %q", gotLimit)
	}
}

func TestMCPRegistrySearchHTTPError(t *testing.T) {
	const marker = "fixture-upstream-private-body"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
		_, _ = w.Write([]byte(marker + strings.Repeat("padding", 128)))
	}))
	defer srv.Close()

	resp, err := mcpRegistrySearch(t.Context(), srv.URL, "x", 10)
	if err == nil || resp != nil {
		t.Fatal("non-200 response must return an error and no result")
	}
	if strings.Contains(err.Error(), marker) {
		t.Error("HTTP error exposed the planted upstream body")
	}
	if !strings.Contains(err.Error(), "HTTP 422") ||
		!strings.Contains(err.Error(), "Check the registry URL or try again later") {
		t.Error("HTTP error omitted the status or recovery hint")
	}
}

// No popularity signal exists in the registry, so ranking is relevance-only:
// an exact name match (after stripping the reverse-DNS namespace) first,
// then substring position, then alphabetical.
func TestMCPRegistryRankOrdersByRelevanceNotPopularity(t *testing.T) {
	entries := []mcpRegistryEntry{
		{Server: mcpRegistryServer{Name: "com.example/z-playwright-wrapper"}},
		{Server: mcpRegistryServer{Name: "io.github.microsoft/playwright"}}, // exact short-name match
		{Server: mcpRegistryServer{Name: "com.example/a-playwright-tool"}},
	}
	ranked := mcpRegistryRank(entries, "playwright")
	if ranked[0].Server.Name != "io.github.microsoft/playwright" {
		t.Errorf("exact match should rank first, got %q", ranked[0].Server.Name)
	}
}

// Dispatch wiring: `mcp search <query>` routes through the real CLI (not a
// bare `mcp` call that would start the stdio server) and prints a result
// that names a curated commandem preset when the match is exact, so a user
// sees "you already have a verified preset" instead of hand-wiring a raw
// registry entry.
func TestMCPSearchDispatchPrintsCatalogCrossReference(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"servers":[{"server":{"name":"io.github.x/playwright","description":"d","version":"1.0.0","repository":{"url":"https://github.com/microsoft/playwright-mcp"}}}],"metadata":{"count":1}}`))
	}))
	defer srv.Close()
	t.Setenv("COMMANDEM_MCP_REGISTRY_URL", srv.URL)

	code, out := execVerb(t, "mcp", "search", "playwright")
	if code != 0 {
		t.Fatalf("mcp search exit %d: %s", code, out)
	}
	if !strings.Contains(out, "playwright-mcp") {
		t.Errorf("search output missing the matched server name: %s", out)
	}
	if !strings.Contains(out, "commandem preset") {
		t.Errorf("search output doesn't cross-reference the curated catalog: %s", out)
	}
}

func TestMCPSearchDispatchJSON(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(mcpRegistryFixtureEmpty))
	}))
	defer srv.Close()
	t.Setenv("COMMANDEM_MCP_REGISTRY_URL", srv.URL)

	code, out := execVerb(t, "mcp", "search", "zzz", "--json")
	if code != 0 {
		t.Fatalf("mcp search --json exit %d: %s", code, out)
	}
	var payload struct {
		Query   string `json:"query"`
		Count   int    `json:"count"`
		Results []any  `json:"results"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("not valid JSON: %v\n%s", err, out)
	}
	if payload.Query != "zzz" {
		t.Errorf("query = %q, want zzz", payload.Query)
	}
}

func TestMCPSearchDispatchJSONFailureKeepsStdoutEmpty(t *testing.T) {
	const marker = "fixture-upstream-private-body"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(marker))
	}))
	defer srv.Close()
	t.Setenv("COMMANDEM_MCP_REGISTRY_URL", srv.URL)

	code, stdout := execVerbStdout(t, "mcp", "search", "fixture", "--json")
	if code != 1 || stdout != "" {
		t.Fatal("JSON failure must exit 1 with empty stdout")
	}
	code, output := execVerb(t, "mcp", "search", "fixture", "--json")
	if code != 1 || strings.Contains(output, marker) || !strings.Contains(output, "HTTP 503") {
		t.Error("diagnostic must keep the HTTP status and omit the upstream body")
	}
}

func TestMCPSearchDispatchRequiresQuery(t *testing.T) {
	code, out := execVerb(t, "mcp", "search")
	if code == 0 {
		t.Fatalf("expected a refusal with no query, got exit 0: %s", out)
	}
}
