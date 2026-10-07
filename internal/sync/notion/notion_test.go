package notion

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// swapAPIBase points package-level apiBase at a test server for the
// duration of the test, restoring it afterward. Never run these
// subtests with t.Parallel() -- apiBase is shared package state.
func swapAPIBase(t *testing.T, url string) {
	orig := apiBase
	apiBase = url
	t.Cleanup(func() { apiBase = orig })
}

func TestBuildProperties(t *testing.T) {
	now := time.Date(2026, 5, 15, 12, 0, 0, 0, time.UTC)
	p := buildProperties(Row{
		Name: "Polaris", State: "attention",
		Action: "review the agent plan", WorkingDir: "/x/polaris",
	}, now)

	title := p["Name"].(map[string]any)["title"].([]any)
	if title[0].(map[string]any)["text"].(map[string]any)["content"] != "Polaris" {
		t.Errorf("Name title mismatch: %+v", p["Name"])
	}
	if p["State"].(map[string]any)["select"].(map[string]any)["name"] != "attention" {
		t.Errorf("State select mismatch: %+v", p["State"])
	}
	if got := p["Updated"].(map[string]any)["date"].(map[string]any)["start"]; got != "2026-05-15T12:00:00Z" {
		t.Errorf("Updated = %v, want RFC3339 UTC", got)
	}
	for _, k := range []string{"Name", "State", "Action", "WorkingDir", "Updated"} {
		if _, ok := p[k]; !ok {
			t.Errorf("missing property %q", k)
		}
	}
}

func TestLoadConfigEnvOverridesFile(t *testing.T) {
	dir := t.TempDir()
	// Point ConfigPath at a temp file via HOME so the test is hermetic.
	t.Setenv("HOME", dir)
	cfgDir := filepath.Join(dir, "Library", "Application Support", "commandem")
	if err := os.MkdirAll(cfgDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cfgDir, "notion.toml"),
		[]byte("token = \"file-tok\"\ndatabase_id = \"file-db\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	// File-only: both come from the file.
	t.Setenv("COMMANDEM_NOTION_TOKEN", "")
	t.Setenv("COMMANDEM_NOTION_DB", "")
	c, err := LoadConfig()
	if err != nil || c.Token != "file-tok" || c.DatabaseID != "file-db" {
		t.Fatalf("file config: %+v err=%v", c, err)
	}

	// Env overrides token, file still supplies db.
	t.Setenv("COMMANDEM_NOTION_TOKEN", "env-tok")
	c, err = LoadConfig()
	if err != nil || c.Token != "env-tok" || c.DatabaseID != "file-db" {
		t.Fatalf("env-over-file: %+v err=%v", c, err)
	}
}

func TestLoadConfigUnconfiguredErrors(t *testing.T) {
	t.Setenv("HOME", t.TempDir()) // no notion.toml there
	t.Setenv("COMMANDEM_NOTION_TOKEN", "")
	t.Setenv("COMMANDEM_NOTION_DB", "")
	if _, err := LoadConfig(); err == nil {
		t.Error("expected error when neither env nor file configured")
	}
}

func TestPushDryRunMakesNoHTTPCalls(t *testing.T) {
	var called atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called.Store(true)
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	swapAPIBase(t, srv.URL)

	cfg := Config{Token: "tok", DatabaseID: "db"}
	rows := []Row{{Name: "Alpha", State: "attention", Action: "do x", WorkingDir: "/x"}}
	var logs []string
	res, err := Push(context.Background(), cfg, rows, true, func(f string, a ...any) {
		logs = append(logs, fmt.Sprintf(f, a...))
	})
	if err != nil {
		t.Fatalf("Push dry-run returned error: %v", err)
	}
	if called.Load() {
		t.Error("dry-run made an HTTP call")
	}
	if res != (Result{}) {
		t.Errorf("dry-run Result = %+v, want zero value", res)
	}
	if len(logs) != 1 || !strings.Contains(logs[0], "Alpha") {
		t.Errorf("expected one dry-run log mentioning the row name, got %v", logs)
	}
}

func TestPushCreateRequestShape(t *testing.T) {
	var (
		gotQueryBody                   map[string]any
		gotCreateBody                  map[string]any
		gotCreatePath, gotCreateMethod string
		gotAuth, gotVersion, gotCT     string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch {
		case strings.HasSuffix(r.URL.Path, "/query"):
			_ = json.Unmarshal(body, &gotQueryBody)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"results":[]}`))
		case strings.HasSuffix(r.URL.Path, "/pages") && r.Method == http.MethodPost:
			gotCreatePath = r.URL.Path
			gotCreateMethod = r.Method
			gotAuth = r.Header.Get("Authorization")
			gotVersion = r.Header.Get("Notion-Version")
			gotCT = r.Header.Get("Content-Type")
			_ = json.Unmarshal(body, &gotCreateBody)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id":"new-page"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	swapAPIBase(t, srv.URL)

	cfg := Config{Token: "secret-tok", DatabaseID: "db-123"}
	rows := []Row{{Name: "Gamma", State: "attention", Action: "review", WorkingDir: "/z"}}
	res, err := Push(context.Background(), cfg, rows, false, func(string, ...any) {})
	if err != nil {
		t.Fatalf("Push returned error: %v", err)
	}
	if res.Created != 1 || res.Updated != 0 || res.Failed != 0 {
		t.Fatalf("Result = %+v, want Created=1/Updated=0/Failed=0", res)
	}

	filter, _ := gotQueryBody["filter"].(map[string]any)
	if filter["property"] != "Name" {
		t.Errorf("query filter.property = %v, want Name", filter["property"])
	}
	title, _ := filter["title"].(map[string]any)
	if title["equals"] != "Gamma" {
		t.Errorf("query filter.title.equals = %v, want Gamma", title["equals"])
	}
	if ps, ok := gotQueryBody["page_size"].(float64); !ok || ps != 1 {
		t.Errorf("query page_size = %v, want 1", gotQueryBody["page_size"])
	}

	if gotCreateMethod != http.MethodPost {
		t.Errorf("create method = %q, want POST", gotCreateMethod)
	}
	if !strings.HasSuffix(gotCreatePath, "/pages") {
		t.Errorf("create path = %q, want suffix /pages", gotCreatePath)
	}
	if gotAuth != "Bearer secret-tok" {
		t.Errorf("Authorization = %q, want %q", gotAuth, "Bearer secret-tok")
	}
	if gotVersion != notionVersion {
		t.Errorf("Notion-Version = %q, want %q", gotVersion, notionVersion)
	}
	if gotCT != "application/json" {
		t.Errorf("Content-Type = %q, want application/json", gotCT)
	}
	parent, _ := gotCreateBody["parent"].(map[string]any)
	if parent["database_id"] != "db-123" {
		t.Errorf("create parent.database_id = %v, want db-123", parent["database_id"])
	}
	props, ok := gotCreateBody["properties"].(map[string]any)
	if !ok {
		t.Fatal("create body missing properties")
	}
	nameProp, _ := props["Name"].(map[string]any)
	titleArr, _ := nameProp["title"].([]any)
	if len(titleArr) == 0 {
		t.Fatal("create properties.Name.title is empty")
	}
	first, _ := titleArr[0].(map[string]any)
	textObj, _ := first["text"].(map[string]any)
	if textObj["content"] != "Gamma" {
		t.Errorf("create properties.Name content = %v, want Gamma", textObj["content"])
	}
}

func TestPushUpdateRequestShape(t *testing.T) {
	const existingPageID = "existing-page-id"
	var (
		gotPatchPath, gotPatchMethod string
		gotPatchBody                 map[string]any
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch {
		case strings.HasSuffix(r.URL.Path, "/query"):
			w.WriteHeader(http.StatusOK)
			_, _ = fmt.Fprintf(w, `{"results":[{"id":%q}]}`, existingPageID)
		case r.Method == http.MethodPatch:
			gotPatchPath = r.URL.Path
			gotPatchMethod = r.Method
			_ = json.Unmarshal(body, &gotPatchBody)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	swapAPIBase(t, srv.URL)

	cfg := Config{Token: "tok", DatabaseID: "db"}
	rows := []Row{{Name: "Beta", State: "active", Action: "ship it", WorkingDir: "/y"}}
	res, err := Push(context.Background(), cfg, rows, false, func(string, ...any) {})
	if err != nil {
		t.Fatalf("Push returned error: %v", err)
	}
	if res.Updated != 1 || res.Created != 0 || res.Failed != 0 {
		t.Fatalf("Result = %+v, want Updated=1/Created=0/Failed=0", res)
	}
	if gotPatchMethod != http.MethodPatch {
		t.Errorf("update method = %q, want PATCH", gotPatchMethod)
	}
	if !strings.HasSuffix(gotPatchPath, "/pages/"+existingPageID) {
		t.Errorf("update path = %q, want suffix /pages/%s", gotPatchPath, existingPageID)
	}
	if _, hasParent := gotPatchBody["parent"]; hasParent {
		t.Error("update request body should not include a parent field")
	}
	props, ok := gotPatchBody["properties"].(map[string]any)
	if !ok {
		t.Fatal("update body missing properties")
	}
	nameProp, _ := props["Name"].(map[string]any)
	titleArr, _ := nameProp["title"].([]any)
	first, _ := titleArr[0].(map[string]any)
	textObj, _ := first["text"].(map[string]any)
	if textObj["content"] != "Beta" {
		t.Errorf("update properties.Name content = %v, want Beta", textObj["content"])
	}
}

func TestFindPageIDNoMatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"results":[]}`))
	}))
	defer srv.Close()
	swapAPIBase(t, srv.URL)

	id, err := findPageID(context.Background(), srv.Client(), Config{Token: "t", DatabaseID: "d"}, "Nope")
	if err != nil || id != "" {
		t.Fatalf("findPageID = (%q, %v), want (\"\", nil)", id, err)
	}
}

func TestFindPageIDMatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"results":[{"id":"page-1"}]}`))
	}))
	defer srv.Close()
	swapAPIBase(t, srv.URL)

	id, err := findPageID(context.Background(), srv.Client(), Config{Token: "t", DatabaseID: "d"}, "Found")
	if err != nil || id != "page-1" {
		t.Fatalf("findPageID = (%q, %v), want (\"page-1\", nil)", id, err)
	}
}

func TestFindPageIDMultipleMatchesReturnsFirst(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"results":[{"id":"page-first"},{"id":"page-second"}]}`))
	}))
	defer srv.Close()
	swapAPIBase(t, srv.URL)

	id, err := findPageID(context.Background(), srv.Client(), Config{Token: "t", DatabaseID: "d"}, "Dup")
	if err != nil || id != "page-first" {
		t.Fatalf("findPageID = (%q, %v), want (\"page-first\", nil)", id, err)
	}
}

func TestFindPageIDNon2xxError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("boom"))
	}))
	defer srv.Close()
	swapAPIBase(t, srv.URL)

	id, err := findPageID(context.Background(), srv.Client(), Config{Token: "t", DatabaseID: "d"}, "X")
	if err == nil {
		t.Fatal("expected an error on a 500 response")
	}
	if id != "" {
		t.Errorf("expected empty id on error, got %q", id)
	}
	if !strings.Contains(err.Error(), "500") || !strings.Contains(err.Error(), "boom") {
		t.Errorf("error = %v, want it to mention the status code and body", err)
	}
}

// Documented existing behavior, not a bug: do() only inspects the HTTP
// status code. A 200 whose body fails to decode is swallowed (the
// json.Unmarshal error is discarded), so findPageID degrades to "no
// match" rather than surfacing a decode error.
func TestFindPageIDMalformedJSONTreatedAsNoMatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{not valid json`))
	}))
	defer srv.Close()
	swapAPIBase(t, srv.URL)

	id, err := findPageID(context.Background(), srv.Client(), Config{Token: "t", DatabaseID: "d"}, "X")
	if err != nil || id != "" {
		t.Fatalf("findPageID = (%q, %v), want (\"\", nil) for a malformed-but-200 body", id, err)
	}
}

// Same documented behavior from the write side: createPage discards the
// decoded response body entirely, so a 200 with an unparseable body is
// still a success.
func TestCreatePageSucceedsOnMalformedResponseBody(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`not json at all`))
	}))
	defer srv.Close()
	swapAPIBase(t, srv.URL)

	err := createPage(context.Background(), srv.Client(), Config{Token: "t", DatabaseID: "d"}, map[string]any{"Name": "x"})
	if err != nil {
		t.Fatalf("createPage with malformed-but-200 response returned error: %v", err)
	}
}

func TestFindPageIDRequestTimeout(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(200 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"results":[]}`))
	}))
	defer srv.Close()
	swapAPIBase(t, srv.URL)

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Millisecond)
	defer cancel()
	if _, err := findPageID(ctx, srv.Client(), Config{Token: "t", DatabaseID: "d"}, "X"); err == nil {
		t.Fatal("expected a context-deadline error from a slow server")
	}
}

func TestConfigReqMarshalError(t *testing.T) {
	cfg := Config{Token: "t"}
	// A func value is not JSON-marshalable, exercising req()'s
	// json.Marshal error branch.
	if _, err := cfg.req(context.Background(), http.MethodPost, "http://example.invalid/x",
		map[string]any{"bad": func() {}}); err == nil {
		t.Fatal("expected a json.Marshal error for an unmarshalable body")
	}
}

func TestConfigReqNewRequestError(t *testing.T) {
	cfg := Config{Token: "t"}
	// A raw control character in the URL fails net/url's parse,
	// exercising req()'s http.NewRequestWithContext error branch.
	if _, err := cfg.req(context.Background(), http.MethodGet, "http://example.invalid/\x7f", nil); err == nil {
		t.Fatal("expected an error building the request from a malformed URL")
	}
}

func TestFindPageIDPropagatesRequestBuildError(t *testing.T) {
	// A malformed apiBase makes cfg.req() itself fail (an invalid URL),
	// exercising findPageID's req()-error propagation branch.
	swapAPIBase(t, "http://example.invalid/\x7f")
	if _, err := findPageID(context.Background(), http.DefaultClient, Config{Token: "t", DatabaseID: "d"}, "X"); err == nil {
		t.Fatal("expected findPageID to propagate a request-build error")
	}
}

func TestCreatePagePropagatesRequestBuildError(t *testing.T) {
	swapAPIBase(t, "http://example.invalid/\x7f")
	if err := createPage(context.Background(), http.DefaultClient, Config{Token: "t", DatabaseID: "d"}, map[string]any{}); err == nil {
		t.Fatal("expected createPage to propagate a request-build error")
	}
}

func TestUpdatePagePropagatesRequestBuildError(t *testing.T) {
	swapAPIBase(t, "http://example.invalid/\x7f")
	if err := updatePage(context.Background(), http.DefaultClient, "page-1", Config{Token: "t", DatabaseID: "d"}, map[string]any{}); err == nil {
		t.Fatal("expected updatePage to propagate a request-build error")
	}
}

func TestPushCreateFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/query"):
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"results":[]}`))
		case r.Method == http.MethodPost:
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("create failed"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	swapAPIBase(t, srv.URL)

	cfg := Config{Token: "tok", DatabaseID: "db"}
	rows := []Row{{Name: "Delta", State: "quiet"}}
	var logs []string
	res, err := Push(context.Background(), cfg, rows, false, func(f string, a ...any) {
		logs = append(logs, fmt.Sprintf(f, a...))
	})
	if err != nil {
		t.Fatalf("Push returned error: %v", err)
	}
	if res != (Result{Failed: 1}) {
		t.Errorf("Result = %+v, want Failed=1", res)
	}
	if len(logs) != 1 || !strings.Contains(logs[0], "Delta") || !strings.Contains(logs[0], "create") {
		t.Errorf("expected one create-failure log mentioning Delta, got %v", logs)
	}
}

func TestPushUpdateFailure(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasSuffix(r.URL.Path, "/query"):
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"results":[{"id":"page-1"}]}`))
		case r.Method == http.MethodPatch:
			w.WriteHeader(http.StatusInternalServerError)
			_, _ = w.Write([]byte("update failed"))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	swapAPIBase(t, srv.URL)

	cfg := Config{Token: "tok", DatabaseID: "db"}
	rows := []Row{{Name: "Epsilon", State: "active"}}
	var logs []string
	res, err := Push(context.Background(), cfg, rows, false, func(f string, a ...any) {
		logs = append(logs, fmt.Sprintf(f, a...))
	})
	if err != nil {
		t.Fatalf("Push returned error: %v", err)
	}
	if res != (Result{Failed: 1}) {
		t.Errorf("Result = %+v, want Failed=1", res)
	}
	if len(logs) != 1 || !strings.Contains(logs[0], "Epsilon") || !strings.Contains(logs[0], "update") {
		t.Errorf("expected one update-failure log mentioning Epsilon, got %v", logs)
	}
}

func TestPushResultAccountingAcrossBatch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		switch {
		case strings.HasSuffix(r.URL.Path, "/query"):
			var q struct {
				Filter struct {
					Title struct {
						Equals string `json:"equals"`
					} `json:"title"`
				} `json:"filter"`
			}
			_ = json.Unmarshal(body, &q)
			switch q.Filter.Title.Equals {
			case "fail-me":
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte("down"))
			case "update-me":
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"results":[{"id":"page-update-me"}]}`))
			default: // create-me
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(`{"results":[]}`))
			}
		case r.Method == http.MethodPost:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"id":"new"}`))
		case r.Method == http.MethodPatch:
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()
	swapAPIBase(t, srv.URL)

	cfg := Config{Token: "tok", DatabaseID: "db"}
	rows := []Row{
		{Name: "create-me", State: "quiet"},
		{Name: "update-me", State: "active"},
		{Name: "fail-me", State: "attention"},
	}
	var logs []string
	res, err := Push(context.Background(), cfg, rows, false, func(f string, a ...any) {
		logs = append(logs, fmt.Sprintf(f, a...))
	})
	if err != nil {
		t.Fatalf("Push returned error: %v", err)
	}
	want := Result{Created: 1, Updated: 1, Failed: 1}
	if res != want {
		t.Errorf("Result = %+v, want %+v", res, want)
	}
	if len(logs) != 1 || !strings.Contains(logs[0], "fail-me") {
		t.Errorf("expected exactly one failure log mentioning fail-me, got %v", logs)
	}
}
