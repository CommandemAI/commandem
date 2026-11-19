// Package notion implements ROADMAP phase 12: a STRICTLY ONE-WAY
// push of commandem's current per-project status into a Notion
// database. This is contractual (SPEC §6, ROADMAP anti-goals):
// Notion is a downstream sink, never a source. Nothing here ever
// reads project state back from Notion; commandem remains the system
// of record, local-first.
//
// stdlib net/http only — no Notion SDK dependency. Decoupled from
// the core: callers pass []Row (mapped from project.Project), so
// this package imports neither cmd/commandem nor internal/project.
package notion

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/support"
)

const notionVersion = "2022-06-28"

// apiBase is a package var (not const) so tests can point it at an
// httptest server; production code never reassigns it.
var apiBase = "https://api.notion.com/v1"

// Row is one project's pushable status. Mapped from project.Project
// by the caller so this package stays core-agnostic.
type Row struct {
	Name       string
	State      string // attention | active | quiet (rules.Bucket)
	Action     string // rules.Suggest
	WorkingDir string
}

// Config is the Notion integration token + target database id.
type Config struct {
	Token      string `toml:"token"`
	DatabaseID string `toml:"database_id"`
}

// ConfigPath is the on-disk fallback location.
func ConfigPath() string { return support.Path("notion.toml") }

// LoadConfig resolves config: env (COMMANDEM_NOTION_TOKEN /
// COMMANDEM_NOTION_DB) takes precedence over the notion.toml file so a
// shell can override without editing files. Returns a friendly error
// if neither yields both fields.
func LoadConfig() (Config, error) {
	c := Config{
		Token:      os.Getenv("COMMANDEM_NOTION_TOKEN"),
		DatabaseID: os.Getenv("COMMANDEM_NOTION_DB"),
	}
	if c.Token == "" || c.DatabaseID == "" {
		if p := ConfigPath(); p != "" {
			var fc Config
			if _, err := toml.DecodeFile(p, &fc); err == nil {
				if c.Token == "" {
					c.Token = fc.Token
				}
				if c.DatabaseID == "" {
					c.DatabaseID = fc.DatabaseID
				}
			}
		}
	}
	if c.Token == "" || c.DatabaseID == "" {
		return Config{}, fmt.Errorf(
			"notion not configured: set COMMANDEM_NOTION_TOKEN + COMMANDEM_NOTION_DB, "+
				"or write token/database_id to %s", ConfigPath())
	}
	return c, nil
}

// buildProperties maps a Row to Notion page properties. Pure +
// unit-tested. The target database must have these properties (see
// SPEC §6): Name (title), State (select), Action (rich_text),
// WorkingDir (rich_text), Updated (date).
func buildProperties(r Row, now time.Time) map[string]any {
	rich := func(s string) any {
		return map[string]any{
			"rich_text": []any{
				map[string]any{"text": map[string]any{"content": s}},
			},
		}
	}
	return map[string]any{
		"Name": map[string]any{
			"title": []any{
				map[string]any{"text": map[string]any{"content": r.Name}},
			},
		},
		"State":      map[string]any{"select": map[string]any{"name": r.State}},
		"Action":     rich(r.Action),
		"WorkingDir": rich(r.WorkingDir),
		"Updated": map[string]any{
			"date": map[string]any{"start": now.UTC().Format(time.RFC3339)},
		},
	}
}

// Result summarizes a Push for the CLI.
type Result struct {
	Created int
	Updated int
	Failed  int
}

// Push upserts every row into the Notion database: find the page
// whose Name matches (one-way query for idempotency, NOT reading
// state back), PATCH if present else create. Rows that error are
// counted and reported but don't abort the rest. dryRun prints the
// intended operations and makes no network calls.
func Push(ctx context.Context, cfg Config, rows []Row, dryRun bool, log func(string, ...any)) (Result, error) {
	var res Result
	now := time.Now()
	cl := &http.Client{Timeout: 20 * time.Second}

	for _, r := range rows {
		if dryRun {
			log("would upsert %q (state=%s)", r.Name, r.State)
			continue
		}
		pageID, err := findPageID(ctx, cl, cfg, r.Name)
		if err != nil {
			log("query %q failed: %v", r.Name, err)
			res.Failed++
			continue
		}
		props := buildProperties(r, now)
		if pageID == "" {
			if err := createPage(ctx, cl, cfg, props); err != nil {
				log("create %q failed: %v", r.Name, err)
				res.Failed++
				continue
			}
			res.Created++
		} else {
			if err := updatePage(ctx, cl, pageID, cfg, props); err != nil {
				log("update %q failed: %v", r.Name, err)
				res.Failed++
				continue
			}
			res.Updated++
		}
	}
	return res, nil
}

func (c Config) req(ctx context.Context, method, url string, body any) (*http.Request, error) {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, url, rdr)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	req.Header.Set("Notion-Version", notionVersion)
	req.Header.Set("Content-Type", "application/json")
	return req, nil
}

func do(cl *http.Client, req *http.Request) (map[string]any, error) {
	resp, err := cl.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body) // partial read still useful for error reporting
	if resp.StatusCode >= 300 {
		return nil, fmt.Errorf("notion %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var out map[string]any
	if len(raw) > 0 {
		_ = json.Unmarshal(raw, &out) // partial decode OK; caller checks status code first
	}
	return out, nil
}

// findPageID queries the DB for a page whose Name title equals name.
// This is the only read commandem does against Notion and it is purely
// for upsert idempotency — it never maps Notion data back into
// commandem state.
func findPageID(ctx context.Context, cl *http.Client, cfg Config, name string) (string, error) {
	body := map[string]any{
		"filter": map[string]any{
			"property": "Name",
			"title":    map[string]any{"equals": name},
		},
		"page_size": 1,
	}
	req, err := cfg.req(ctx, http.MethodPost, apiBase+"/databases/"+cfg.DatabaseID+"/query", body)
	if err != nil {
		return "", err
	}
	out, err := do(cl, req)
	if err != nil {
		return "", err
	}
	results, _ := out["results"].([]any)
	if len(results) == 0 {
		return "", nil
	}
	first, _ := results[0].(map[string]any)
	id, _ := first["id"].(string)
	return id, nil
}

func createPage(ctx context.Context, cl *http.Client, cfg Config, props map[string]any) error {
	body := map[string]any{
		"parent":     map[string]any{"database_id": cfg.DatabaseID},
		"properties": props,
	}
	req, err := cfg.req(ctx, http.MethodPost, apiBase+"/pages", body)
	if err != nil {
		return err
	}
	_, err = do(cl, req)
	return err
}

func updatePage(ctx context.Context, cl *http.Client, pageID string, cfg Config, props map[string]any) error {
	req, err := cfg.req(ctx, http.MethodPatch, apiBase+"/pages/"+pageID,
		map[string]any{"properties": props})
	if err != nil {
		return err
	}
	_, err = do(cl, req)
	return err
}
