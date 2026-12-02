package main

// GET /api/bots: the read-only Bots list (squadron templates + Loadout names)
// the phone and web clients render. Token-gated, never writes, and a bad
// Loadouts file never blanks the templates.

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/contract"
)

func botsFixture(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	sup := filepath.Join(home, "support")
	if err := os.MkdirAll(sup, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_SUPPORT_DIR", sup)
	return sup
}

func TestWebBotsTokenGatedAndReadOnly(t *testing.T) {
	botsFixture(t)
	srv := newTestWebServer(t)
	if w := webReq(t, srv, http.MethodGet, "/api/bots", "", ""); w.Code != http.StatusUnauthorized {
		t.Errorf("no token = %d, want 401", w.Code)
	}
	if w := webReq(t, srv, http.MethodGet, "/api/bots", "test-web-token", ""); w.Code != http.StatusOK {
		t.Errorf("token = %d, want 200: %s", w.Code, w.Body.String())
	}
	if w := webReq(t, srv, http.MethodPost, "/api/bots", "test-web-token", "{}"); w.Code != http.StatusNotFound {
		t.Errorf("POST = %d, want 404 (no mutating route)", w.Code)
	}
}

func TestWebBotsListsBuiltinsAndLoadouts(t *testing.T) {
	sup := botsFixture(t)
	lo := `{"schema_version":1,"loadouts":[{"id":"l1","name":"Careful","agent":"claude","account":"secret-acct","model":"opus"}]}`
	if err := os.WriteFile(filepath.Join(sup, "loadouts.json"), []byte(lo), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := newTestWebServer(t)
	w := webReq(t, srv, http.MethodGet, "/api/bots", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	var got contract.BotsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Templates) == 0 {
		t.Fatalf("no templates, want the shipped built-ins: %s", w.Body.String())
	}
	for _, tpl := range got.Templates {
		if !tpl.Builtin || tpl.Version != 1 || tpl.Name == "" {
			t.Errorf("template %+v, want a named built-in at version 1", tpl)
		}
	}
	if len(got.Loadouts) != 1 || got.Loadouts[0].Name != "Careful" || got.Loadouts[0].Agent != "claude" {
		t.Errorf("loadouts = %+v", got.Loadouts)
	}
	if body := w.Body.String(); json.Valid([]byte(body)) && (strings.Contains(body, "secret-acct") || strings.Contains(body, "opus")) {
		t.Errorf("account or model leaked: %s", body)
	}
}

func TestWebBotsCorruptLoadoutsKeepsTemplates(t *testing.T) {
	sup := botsFixture(t)
	path := filepath.Join(sup, "loadouts.json")
	if err := os.WriteFile(path, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := newTestWebServer(t)
	w := webReq(t, srv, http.MethodGet, "/api/bots", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	var got contract.BotsResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	// Fixed text only: the raw error carries the file path and the parser's words.
	if got.LoadoutsError != botsLoadoutsUnreadable || strings.Contains(got.LoadoutsError, path) || strings.Contains(w.Body.String(), "invalid character") {
		t.Errorf("loadouts_error = %q, want the fixed message (no raw error text or paths)", got.LoadoutsError)
	}
	if len(got.Templates) == 0 || got.LoadoutsError == "" || got.Loadouts == nil {
		t.Errorf("got %+v, want templates kept, loadouts_error set, loadouts a non-nil empty list", got)
	}
	if b, _ := os.ReadFile(path); string(b) != "{not json" {
		t.Errorf("the corrupt file was rewritten: %q", b)
	}
}
