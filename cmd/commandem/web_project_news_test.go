package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/activity"
	"github.com/CommandemAI/commandem/internal/cache"
	"github.com/CommandemAI/commandem/internal/contract"
	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

// Map-only baseline: compiles against the actual main before new types/routes.
// The same assertions become matching controls after a reviewed treatment.
func TestWebProjectNewsBaselineRealRoute(t *testing.T) {
	home := t.TempDir()
	for _, name := range []string{"HOME", "USERPROFILE", "COMMANDEM_HOME", "POLARIS_HOME"} {
		t.Setenv(name, home)
	}
	for _, name := range []string{"news-target", "news-target-extra"} {
		dir := filepath.Join(home, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: dir}); err != nil {
			t.Fatal(err)
		}
	}
	// Real existing project handler consumes this fresh synthetic cache rather
	// than fan out to live Git/gh/provider sources for its healthy opposite.
	if err := cache.Write(&cache.Entry{Projects: []project.Project{
		{Name: "news-target", WorkingDir: filepath.Join(home, "news-target")},
		{Name: "news-target-extra", WorkingDir: filepath.Join(home, "news-target-extra")},
	}}); err != nil {
		t.Fatal(err)
	}
	raw := []byte(fmt.Sprintf("{\"project\":\"news-target\",\"finished_at\":%q,\"kind\":\"build\",\"reason\":\"done\"}\n"+
		"{\"project\":\"news-target-extra\",\"finished_at\":%q,\"kind\":\"build\",\"reason\":\"done\"}\n", recentTS(1), recentTS(2)))
	path := support.Path("receipts.jsonl")
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		got, err := os.ReadFile(path)
		if err != nil || !bytes.Equal(got, raw) {
			t.Errorf("synthetic receipts changed: err=%v", err)
		}
	})
	s := newTestWebServer(t)
	t.Run("authenticated_project_news", func(t *testing.T) {
		w := webReq(t, s, http.MethodGet, "/api/project/news?name=news-target", "test-web-token", "")
		t.Logf("actual ServeHTTP status=%d, delivered source target=1 foreign=1 bytes=%d, response=%q", w.Code, len(raw), w.Body.String())
		if w.Code != http.StatusOK {
			t.Fatalf("authenticated project-news route = %d; want 200", w.Code)
		}
		var got map[string]json.RawMessage
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		var name string
		if err := json.Unmarshal(got["project"], &name); err != nil || name != "news-target" {
			t.Fatalf("canonical project not delivered")
		}
		var events []struct {
			Project string `json:"project"`
		}
		if err := json.Unmarshal(got["events"], &events); err != nil || len(events) != 1 || events[0].Project != "news-target" {
			t.Fatalf("exact target events missing or foreign: %s", got["events"])
		}
	})
	t.Run("existing_project_healthy", func(t *testing.T) {
		w := webReq(t, s, http.MethodGet, "/api/project?name=news-target", "test-web-token", "")
		if w.Code != http.StatusOK {
			t.Fatalf("existing project route =%d: %s", w.Code, w.Body.String())
		}
		var got struct {
			Name string `json:"name"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || got.Name != "news-target" {
			t.Fatalf("existing project fixture not delivered: %s", w.Body.String())
		}
	})
	t.Run("authentication_opposites", func(t *testing.T) {
		for _, path := range []string{"/api/project?name=news-target", "/api/project/news?name=news-target"} {
			for _, token := range []string{"", "invalid-synthetic-token"} {
				w := webReq(t, s, http.MethodGet, path, token, "")
				if w.Code != http.StatusUnauthorized {
					t.Errorf("unauthorized path=%s status=%d", path, w.Code)
				}
			}
		}
	})
}

func TestWebProjectNewsUnavailableBodyCeiling(t *testing.T) {
	// Actual default error path, deliberately escaped canonical identity. This
	// boundary must not emit a successful prefix or exceed the success ceiling.
	w := httptest.NewRecorder()
	projectNewsFailure(w, http.StatusServiceUnavailable, strings.Repeat("<", projectNewsResponseCap/6+100), "source_unavailable")
	if len(w.Body.Bytes()) > projectNewsResponseCap {
		t.Fatalf("unavailable response bytes=%d exceeds ceiling=%d", w.Body.Len(), projectNewsResponseCap)
	}
	var got map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if w.Code != http.StatusServiceUnavailable || got["reason_code"] != "source_unavailable" || got["events"] != nil || got["snapshot_id"] != nil {
		t.Fatalf("not a complete safe unavailable envelope")
	}
}

// recentTS formats a timestamp hoursAgo in the past, well within Project
// News' 7-day staleness window (activity.StaleRunWindow). News fixtures use
// this instead of a fixed past date: a fixed date eventually ages past the
// window and DropStaleRuns would silently empty the fixture out from under
// an unrelated test.
func recentTS(hoursAgo int) string {
	return time.Now().UTC().Add(-time.Duration(hoursAgo) * time.Hour).Format(time.RFC3339)
}

func newsFixture(t *testing.T, names ...string) *webServer {
	t.Helper()
	home := t.TempDir()
	for _, key := range []string{"HOME", "USERPROFILE", "COMMANDEM_HOME", "POLARIS_HOME"} {
		t.Setenv(key, home)
	}
	for _, name := range names {
		dir := filepath.Join(home, name)
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: dir}); err != nil {
			t.Fatal(err)
		}
	}
	return newTestWebServer(t)
}

func decodeNews(t *testing.T, w *httptest.ResponseRecorder) contract.ProjectNewsResponse {
	t.Helper()
	if w.Code != http.StatusOK {
		t.Fatalf("news status=%d body=%s", w.Code, w.Body.String())
	}
	var got contract.ProjectNewsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("news missing no-store")
	}
	return got
}

func TestWebProjectNewsFiniteSourceSample(t *testing.T) {
	s := newsFixture(t, "news-target", "news-target-extra")
	raw := []byte(fmt.Sprintf("{\"project\":\"news-target\",\"finished_at\":%q,\"kind\":\"build\",\"reason\":\"done\",\"task\":\"DETAIL-CANARY\"}\n"+
		"{\"project\":\"news-target-extra\",\"finished_at\":%q,\"kind\":\"build\",\"reason\":\"done\"}\n", recentTS(1), recentTS(2)))
	if err := os.WriteFile(support.Path("receipts.jsonl"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	got := decodeNews(t, webReq(t, s, http.MethodGet, "/api/project/news?name=news-target", "test-web-token", ""))
	if got.Count != 1 || got.Limit != 5 || got.GitCommitLimit != 10 || got.Older != "not_supported" || got.Coverage != "recent_retained_snapshot" || got.RefreshMS != 15000 || len(got.SnapshotID) != 64 || got.ObservedFrom.IsZero() || got.ObservedAt.Before(got.ObservedFrom) {
		t.Fatalf("wrong bounded snapshot metadata: %+v", got)
	}
	if len(got.Events) != 1 || got.Events[0].Project != "news-target" {
		t.Fatal("foreign or missing source")
	}
	w := webReq(t, s, http.MethodGet, "/api/project/news?name=news-target", "test-web-token", "")
	if strings.Contains(w.Body.String(), "DETAIL-CANARY") || strings.Contains(w.Body.String(), "comments") || strings.Contains(w.Body.String(), "has_more") {
		t.Fatal("private detail or unsupported coverage field leaked")
	}
	if err := os.WriteFile(support.Path("history.jsonl"), []byte("{INVALID-CANARY"), 0o600); err != nil {
		t.Fatal(err)
	}
	w = webReq(t, s, http.MethodGet, "/api/project/news?name=news-target", "test-web-token", "")
	var unavailable contract.ProjectNewsUnavailable
	if err := json.Unmarshal(w.Body.Bytes(), &unavailable); err != nil {
		t.Fatal(err)
	}
	if w.Code != 503 || unavailable.ReasonCode != "source_unavailable" || strings.Contains(w.Body.String(), "CANARY") || strings.Contains(w.Body.String(), "events") || strings.Contains(w.Body.String(), "snapshot_id") {
		t.Fatal("source failure not safe unavailable")
	}
	if err := os.Remove(support.Path("history.jsonl")); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(support.Path("receipts.jsonl")); err != nil {
		t.Fatal(err)
	}
	empty := decodeNews(t, webReq(t, s, http.MethodGet, "/api/project/news?name=news-target", "test-web-token", ""))
	if empty.Events == nil || len(empty.Events) != 0 || empty.Count != 0 {
		t.Fatal("missing stores must be nonnull empty")
	}
}

func TestWebProjectNewsQueryAndReadScope(t *testing.T) {
	s := newsFixture(t, "news-target")
	calls := 0
	s.news.gather = func(context.Context, registry.ProjectConfig, int) ([]activity.Event, error) { calls++; return nil, nil }
	invalid := []string{"", "name=news-target&name=news-target", "name=news-target&limit=0", "name=news-target&limit=51", "name=news-target&limit=", "name=news-target&limit=1&limit=2", "name=news-target&before=1", "name=news-target&cursor=x", "name=news-target&limit=%ZZ", "name=news-target;ignored=x"}
	for _, query := range invalid {
		r := httptest.NewRequest(http.MethodGet, "/api/project/news", nil)
		r.URL.RawQuery = query
		r.Header.Set("Authorization", "Bearer test-web-token")
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != 400 {
			t.Errorf("invalid query %q status=%d", query, w.Code)
		}
	}
	for _, name := range []string{"news", "NEWS-TARGET", "news-target-extra"} {
		w := webReq(t, s, http.MethodGet, "/api/project/news?name="+name, "test-web-token", "")
		if w.Code != 404 {
			t.Errorf("noncanonical %q status=%d", name, w.Code)
		}
	}
	if calls != 0 {
		t.Fatalf("rejected queries invoked reader %d times", calls)
	}
	readToken, _, err := mintDeviceTokenWithScope("synthetic-news-reader", deviceScopeRead)
	if err != nil {
		t.Fatal(err)
	}
	got := decodeNews(t, webReq(t, s, http.MethodGet, "/api/project/news?name=news-target&limit=50", readToken, ""))
	if got.Limit != 50 || calls != 1 {
		t.Fatal("read-scoped canonical request not delivered")
	}
}

// TestWebProjectNewsSignificanceAndKindQueryParams proves the HTTP endpoint
// mirrors the CLI's --significance/--kind filters as optional query params
// (significance/kind are additive to the existing name/limit allowlist, and
// an unrelated unknown param is still rejected).
func TestWebProjectNewsSignificanceAndKindQueryParams(t *testing.T) {
	s := newsFixture(t, "news-target")
	raw := []byte(fmt.Sprintf("{\"project\":\"news-target\",\"finished_at\":%q,\"kind\":\"build\",\"reason\":\"done\"}\n"+
		"{\"project\":\"news-target\",\"finished_at\":%q,\"kind\":\"build\",\"reason\":\"killed\"}\n", recentTS(1), recentTS(2)))
	if err := os.WriteFile(support.Path("receipts.jsonl"), raw, 0o600); err != nil {
		t.Fatal(err)
	}

	unfiltered := decodeNews(t, webReq(t, s, http.MethodGet, "/api/project/news?name=news-target", "test-web-token", ""))
	if len(unfiltered.Events) != 2 {
		t.Fatalf("expected 2 unfiltered events, got %d: %+v", len(unfiltered.Events), unfiltered.Events)
	}

	attentionOnly := decodeNews(t, webReq(t, s, http.MethodGet, "/api/project/news?name=news-target&significance=attention", "test-web-token", ""))
	if len(attentionOnly.Events) != 1 || attentionOnly.Events[0].Significance != "attention" {
		t.Fatalf("significance=attention should return exactly one attention event, got %+v", attentionOnly.Events)
	}

	checkOnly := decodeNews(t, webReq(t, s, http.MethodGet, "/api/project/news?name=news-target&kind=check", "test-web-token", ""))
	if len(checkOnly.Events) != 0 {
		t.Fatalf("kind=check should drop both run events, got %+v", checkOnly.Events)
	}

	// An unrelated unknown query param is still rejected -- adding
	// significance/kind did not loosen the allowlist in general.
	r := httptest.NewRequest(http.MethodGet, "/api/project/news", nil)
	r.URL.RawQuery = "name=news-target&other=x"
	r.Header.Set("Authorization", "Bearer test-web-token")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	if w.Code != http.StatusBadRequest {
		t.Errorf("unrelated unknown query param should 400, got %d", w.Code)
	}
}

// ungroupedRows wraps plain events as GroupedRow with no fold applied
// (Count 0), the shape projectNewsProjection now takes -- this test exercises
// the projection/identity-hash logic directly, independent of GroupEvents.
func ungroupedRows(events []activity.Event) []activity.GroupedRow {
	rows := make([]activity.GroupedRow, len(events))
	for i, e := range events {
		rows[i] = activity.GroupedRow{Event: e}
	}
	return rows
}

func TestWebProjectNewsSnapshotDuplicatesAndIdentity(t *testing.T) {
	ts := time.Date(2026, 10, 18, 1, 0, 0, 0, time.UTC)
	source := []activity.Event{{ID: "duplicate", Project: "news-target", Kind: activity.KindRun, TS: ts, Title: "first", Detail: "secret-detail", Comments: []activity.Comment{{Text: "secret-comment"}}}, {ID: "duplicate", Project: "news-target", Kind: activity.KindRun, TS: ts, Title: "second"}}
	a := projectNewsProjection("news-target", 5, ungroupedRows(source), ts, ts, 0)
	b := projectNewsProjection("news-target", 5, ungroupedRows(source), ts.Add(time.Second), ts.Add(2*time.Second), 0)
	if a.SnapshotID != b.SnapshotID || len(a.Events) != 2 || a.Events[0].ID != a.Events[1].ID || a.Events[0].Title != "first" || a.Events[1].Title != "second" {
		t.Fatal("observation time changed identity or duplicate rows lost")
	}
	source[0], source[1] = source[1], source[0]
	c := projectNewsProjection("news-target", 5, ungroupedRows(source), ts, ts, 0)
	if c.SnapshotID == a.SnapshotID {
		t.Fatal("ordered projection change did not change snapshot")
	}
	d := projectNewsProjection("news-target", 6, ungroupedRows(source), ts, ts, 0)
	if d.SnapshotID == c.SnapshotID {
		t.Fatal("coverage limit change not represented")
	}
	e := projectNewsProjection("news-target", 5, ungroupedRows(source), ts, ts, 3)
	if e.SnapshotID == a.SnapshotID {
		t.Fatal("StaleRunsDropped change did not change snapshot")
	}
	if e.StaleRunsDropped != 3 {
		t.Fatalf("StaleRunsDropped = %d, want 3", e.StaleRunsDropped)
	}
	raw, _ := json.Marshal(a)
	if bytes.Contains(raw, []byte("secret-")) {
		t.Fatal("detail/comment crossed projection")
	}
}

func TestWebProjectNewsProcessWideAdmissionUntilClosure(t *testing.T) {
	names := []string{"admit-0", "admit-1", "admit-2", "admit-3", "admit-4"}
	a := newsFixture(t, names...)
	b := newTestWebServer(t)
	entered := make(chan string, 8)
	release := make(chan struct{})
	done := make(chan int, 4)
	var releaseOnce sync.Once
	unblock := func() { releaseOnce.Do(func() { close(release) }) }
	waiting := 4
	defer func() {
		unblock()
		for waiting > 0 {
			select {
			case <-done:
				waiting--
			case <-time.After(3 * time.Second):
				t.Error("cleanup could not join an owned read")
				return
			}
		}
	}()
	gather := func(_ context.Context, cfg registry.ProjectConfig, _ int) ([]activity.Event, error) {
		entered <- cfg.Name
		<-release
		return nil, nil
	}
	a.news.gather = gather
	b.news.gather = gather
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for i := 0; i < 4; i++ {
		i := i
		go func() {
			r := httptest.NewRequest(http.MethodGet, "/api/project/news?name="+names[i], nil)
			r.Header.Set("Authorization", "Bearer test-web-token")
			if i == 0 {
				r = r.WithContext(ctx)
			}
			w := httptest.NewRecorder()
			if i%2 == 0 {
				a.ServeHTTP(w, r)
			} else {
				b.ServeHTTP(w, r)
			}
			done <- w.Code
		}()
	}
	for i := 0; i < 4; i++ {
		select {
		case name := <-entered:
			t.Logf("owned read entered %s", name)
		case <-time.After(3 * time.Second):
			t.Fatal("four shared-server read inputs not delivered")
		}
	}
	assertBusy := func(name string) {
		t.Helper()
		w := webReq(t, b, http.MethodGet, "/api/project/news?name="+name, "test-web-token", "")
		var got contract.ProjectNewsUnavailable
		_ = json.Unmarshal(w.Body.Bytes(), &got)
		if w.Code != 503 || got.ReasonCode != "busy" {
			t.Fatalf("read admitted before actual closure: status=%d reason=%s", w.Code, got.ReasonCode)
		}
	}
	assertBusy(names[0])
	assertBusy(names[4])
	cancel()
	assertBusy(names[4])
	select {
	case name := <-entered:
		t.Fatalf("rejected read entered gather: %s", name)
	default:
	}
	unblock()
	cancelled := 0
	for i := 0; i < 4; i++ {
		select {
		case code := <-done:
			waiting--
			if code == 503 {
				cancelled++
			}
			if code != 200 && code != 503 {
				t.Errorf("owned closure status=%d", code)
			}
		case <-time.After(3 * time.Second):
			t.Fatal("owned read did not close after explicit release")
		}
	}
	if cancelled != 1 {
		t.Fatalf("cancelled read outcomes=%d, want exactly the delivered cancelled owner", cancelled)
	}
	got := decodeNews(t, webReq(t, b, http.MethodGet, "/api/project/news?name="+names[4], "test-web-token", ""))
	if got.Count != 0 {
		t.Fatal("healthy post-release read changed")
	}
	select {
	case name := <-entered:
		if name != names[4] {
			t.Fatal("wrong post-release input")
		}
	default:
		t.Fatal("post-release opposite not delivered")
	}
	defaultProjectNewsAdmission.mu.Lock()
	remaining := len(defaultProjectNewsAdmission.active)
	defaultProjectNewsAdmission.mu.Unlock()
	if remaining != 0 {
		t.Fatalf("owned default admission leaked %d slots", remaining)
	}
}

func TestWebProjectNewsSuccessBodyCeiling(t *testing.T) {
	s := newsFixture(t, "news-target")
	s.news.gather = func(context.Context, registry.ProjectConfig, int) ([]activity.Event, error) {
		return []activity.Event{{ID: "size-control", Project: "news-target", Kind: activity.KindRun, TS: time.Now().UTC(), Title: strings.Repeat("<", projectNewsResponseCap/6+100)}}, nil
	}
	w := webReq(t, s, http.MethodGet, "/api/project/news?name=news-target", "test-web-token", "")
	var got contract.ProjectNewsUnavailable
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if w.Code != 503 || got.ReasonCode != "response_refused" || w.Body.Len() > projectNewsResponseCap {
		t.Fatal("oversize success not refused atomically")
	}
}

func TestWebProjectNewsPerProjectAdmissionBelowGlobalCeiling(t *testing.T) {
	a := newsFixture(t, "one-active", "distinct-healthy")
	b := newTestWebServer(t)
	entered := make(chan string, 4)
	release := make(chan struct{})
	done := make(chan int, 1)
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	joined := false
	defer func() {
		unblock()
		if !joined {
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Error("cleanup did not join the single owned read")
			}
		}
	}()
	var mu sync.Mutex
	calls := map[string]int{}
	gather := func(_ context.Context, cfg registry.ProjectConfig, _ int) ([]activity.Event, error) {
		mu.Lock()
		calls[cfg.Name]++
		ordinal := calls[cfg.Name]
		mu.Unlock()
		entered <- cfg.Name
		// A broken per-project guard's second call returns normally, so that
		// mutant yields observable 200 rather than deadlocking the harness.
		if cfg.Name == "one-active" && ordinal == 1 {
			<-release
		}
		return nil, nil
	}
	a.news.gather, b.news.gather = gather, gather
	go func() { done <- webReqNoTest(a, "/api/project/news?name=one-active").Code }()
	select {
	case name := <-entered:
		if name != "one-active" {
			t.Fatal("wrong first input")
		}
	case <-time.After(3 * time.Second):
		t.Fatal("single owned input not delivered")
	}
	duplicate := webReq(t, b, http.MethodGet, "/api/project/news?name=one-active", "test-web-token", "")
	var unavailable contract.ProjectNewsUnavailable
	_ = json.Unmarshal(duplicate.Body.Bytes(), &unavailable)
	if duplicate.Code != 503 || unavailable.ReasonCode != "busy" {
		t.Fatal("same-project duplicate admitted below global ceiling")
	}
	decodeNews(t, webReq(t, b, http.MethodGet, "/api/project/news?name=distinct-healthy", "test-web-token", ""))
	select {
	case name := <-entered:
		if name != "distinct-healthy" {
			t.Fatal("duplicate reached gather")
		}
	default:
		t.Fatal("healthy distinct project was not delivered")
	}
	unblock()
	select {
	case code := <-done:
		joined = true
		if code != 200 {
			t.Errorf("owned read closure status=%d", code)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("single owned read did not close")
	}
}

func webReqNoTest(s *webServer, path string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.Header.Set("Authorization", "Bearer test-web-token")
	w := httptest.NewRecorder()
	s.ServeHTTP(w, r)
	return w
}
