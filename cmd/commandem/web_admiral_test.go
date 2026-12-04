package main

import (
	"bytes"
	"encoding/json"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/contract"
)

const (
	admiralWebProject = "Commandem"
	admiralWebKey     = admiralWebProject + "\x01admiral"
	admiralWebSession = "99999999-8888-4777-8666-555555555555"
)

// admiralWebFixture isolates the support dir (the named store needs a short
// nofollow-safe path on macOS) and, when register is set, binds @admiral and
// writes a one-lane ledger in the given state.
func admiralWebFixture(t *testing.T, register bool, state string) {
	t.Helper()
	parent := os.TempDir()
	if runtime.GOOS == "darwin" {
		parent = "/private/var/tmp"
	}
	dir, err := os.MkdirTemp(parent, "cm-adm-web-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	t.Setenv("COMMANDEM_HOME", dir)
	t.Setenv("POLARIS_HOME", "")
	if !register {
		return
	}
	if _, err := announce.SetName(announce.NameBinding{Name: "admiral", Project: admiralWebProject,
		PreferenceKey: admiralWebKey, CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal([]map[string]any{{"pid": 4201, "lstart": "Sun Oct 25 00:00:00 2026",
		"project": admiralWebProject, "agent": "claude", "preferenceKey": admiralWebKey,
		"address": "claude@33333333-3333-4333-8333-333333333333", "session_id": admiralWebSession, "state": state}})
	if err := os.WriteFile(filepath.Join(dir, "chat_processes.json"), raw, 0o600); err != nil {
		t.Fatal(err)
	}
}

func stagedNamedNotes(t *testing.T) []announce.NamedRecord {
	t.Helper()
	entries, _ := os.ReadDir(announce.NamedDir())
	var out []announce.NamedRecord
	for _, e := range entries {
		if !strings.HasSuffix(e.Name(), ".json") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(announce.NamedDir(), e.Name()))
		if err != nil {
			continue
		}
		var n announce.NamedRecord
		if json.Unmarshal(b, &n) == nil && n.ID != "" {
			out = append(out, n)
		}
	}
	return out
}

func TestAdmiralLaneReportsIdsAndFlagsOnly(t *testing.T) {
	admiralWebFixture(t, true, "busy")
	s := newTestWebServer(t)
	w := webReq(t, s, http.MethodGet, "/api/admiral", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("GET /api/admiral = %d: %s", w.Code, w.Body.String())
	}
	var got contract.AdmiralLaneResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if !got.Registered || !got.Live || !got.Busy || got.SessionID != admiralWebSession {
		t.Fatalf("lane = %+v, want registered live busy with the session id", got)
	}
	var keys map[string]json.RawMessage
	_ = json.Unmarshal(w.Body.Bytes(), &keys)
	for k := range keys {
		switch k {
		case "schema_version", "registered", "session_id", "project", "live", "busy":
		default:
			t.Errorf("unexpected key %q: the route must carry no transcript content", k)
		}
	}
}

// The project whose chat thread holds the Admiral session rides on GET
// /api/admiral so a remote client can read that session's transcript through
// the ordinary per-project session routes.
func TestAdmiralLaneReportsProject(t *testing.T) {
	admiralWebFixture(t, true, "idle")
	s := newTestWebServer(t)
	w := webReq(t, s, http.MethodGet, "/api/admiral", "test-web-token", "")
	var got contract.AdmiralLaneResponse
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Project != admiralWebProject || got.SessionID != admiralWebSession {
		t.Fatalf("lane = %+v, want project %q with session %q", got, admiralWebProject, admiralWebSession)
	}
	admiralWebFixture(t, false, "")
	w = webReq(t, s, http.MethodGet, "/api/admiral", "test-web-token", "")
	if strings.Contains(w.Body.String(), `"project"`) {
		t.Fatalf("unregistered lane must omit project: %s", w.Body.String())
	}
}

func TestAdmiralLaneUnregisteredAndIdle(t *testing.T) {
	admiralWebFixture(t, false, "")
	s := newTestWebServer(t)
	var got contract.AdmiralLaneResponse
	w := webReq(t, s, http.MethodGet, "/api/admiral", "test-web-token", "")
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if w.Code != http.StatusOK || got.Registered || got.Live || got.Busy {
		t.Fatalf("unregistered = %d %+v", w.Code, got)
	}
	admiralWebFixture(t, true, "idle")
	w = webReq(t, s, http.MethodGet, "/api/admiral", "test-web-token", "")
	got = contract.AdmiralLaneResponse{}
	_ = json.Unmarshal(w.Body.Bytes(), &got)
	if !got.Registered || !got.Live || got.Busy {
		t.Fatalf("idle = %+v", got)
	}
}

func TestAdmiralSayStagesADeviceNoteNotAnOwnerNote(t *testing.T) {
	admiralWebFixture(t, true, "idle")
	s := newTestWebServer(t)
	token, _, err := mintDeviceToken("test phone")
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	log.SetOutput(&logs)
	defer log.SetOutput(os.Stderr)
	secretText := "ship the unreleased-codename build now"
	w := webReq(t, s, http.MethodPost, "/api/admiral/say", token, `{"text":"`+secretText+`"}`)
	if w.Code != http.StatusOK {
		t.Fatalf("say = %d: %s", w.Code, w.Body.String())
	}
	var resp contract.AdmiralSayResponse
	_ = json.Unmarshal(w.Body.Bytes(), &resp)
	if !resp.OK || resp.ID == "" || strings.Contains(w.Body.String(), "codename") {
		t.Fatalf("response must carry an id and never echo the text: %s", w.Body.String())
	}
	notes := stagedNamedNotes(t)
	if len(notes) != 1 || notes[0].Name != "admiral" || notes[0].ID != resp.ID {
		t.Fatalf("staged = %+v", notes)
	}
	n := notes[0]
	if n.FromOwner || n.From != "" || n.Role != "" {
		t.Errorf("a device note must claim no owner or agent origin: %+v", n)
	}
	if !strings.HasPrefix(n.Message, admiralSayPrefix) || !strings.HasSuffix(n.Message, secretText) {
		t.Errorf("message = %q", n.Message)
	}
	if strings.Contains(logs.String(), "codename") {
		t.Errorf("the text must never be logged: %q", logs.String())
	}
}

func TestAdmiralSayRefusals(t *testing.T) {
	admiralWebFixture(t, true, "idle")
	s := newTestWebServer(t)
	readTok, _, err := mintDeviceTokenWithScope("read phone", deviceScopeRead)
	if err != nil {
		t.Fatal(err)
	}
	long := strings.Repeat("a", admiralSayMaxBytes+1)
	cases := []struct {
		name  string
		s     *webServer
		token string
		body  string
		want  int
	}{
		{"read-scope device", s, readTok, `{"text":"hi"}`, http.StatusForbidden},
		{"allow-dispatch off", newTestWebServer(t, func(c *webConfig) { c.AllowDispatch = false }), "test-web-token", `{"text":"hi"}`, http.StatusForbidden},
		{"empty text", s, "test-web-token", `{"text":"  "}`, http.StatusBadRequest},
		{"bad json", s, "test-web-token", `{`, http.StatusBadRequest},
		{"over the cap", s, "test-web-token", `{"text":"` + long + `"}`, http.StatusRequestEntityTooLarge},
		{"no auth", s, "", `{"text":"hi"}`, http.StatusUnauthorized},
	}
	for _, c := range cases {
		if w := webReq(t, c.s, http.MethodPost, "/api/admiral/say", c.token, c.body); w.Code != c.want {
			t.Errorf("%s: status %d, want %d: %s", c.name, w.Code, c.want, w.Body.String())
		}
	}
	if n := stagedNamedNotes(t); len(n) != 0 {
		t.Errorf("a refused say must stage nothing: %+v", n)
	}
	admiralWebFixture(t, false, "")
	if w := webReq(t, s, http.MethodPost, "/api/admiral/say", "test-web-token", `{"text":"hi"}`); w.Code != http.StatusConflict {
		t.Errorf("unregistered Admiral: %d, want 409", w.Code)
	}
}
