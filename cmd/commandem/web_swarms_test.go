package main

// Swarms S11 (web half): GET /api/swarms + GET /api/swarm are token-gated
// like every other /api read, never write a swarm record, and redact
// secrets before bounding -- the web counterpart to
// TestMCPSwarmsToolReadOnly in swarm_surfaces_test.go.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/swarm"
)

func TestWebSwarmReadErrorsDoNotExposeLocalDetails(t *testing.T) {
	const canary = "synthetic-swarm-private-path"
	for _, source := range []string{"swarm store", "run evidence", "missing ref", "ambiguous ref"} {
		t.Run(source, func(t *testing.T) {
			state := filepath.Join(t.TempDir(), canary)
			if err := os.Mkdir(state, 0700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("COMMANDEM_SUPPORT_DIR", state)
			t.Setenv("HOME", t.TempDir())
			t.Setenv("COMMANDEM_HOME", "")
			t.Setenv("POLARIS_HOME", "")
			reportRef := canary
			switch source {
			case "swarm store":
				if err := os.WriteFile(swarm.Open().Dir(), nil, 0600); err != nil {
					t.Fatal(err)
				}
			case "run evidence":
				s := swarm.New(swarm.OriginConduct, "fixture", time.Now())
				if err := swarm.Open().Create(s); err != nil {
					t.Fatal(err)
				}
				reportRef = s.ID
				if err := os.Mkdir(agents.StorePath(), 0700); err != nil {
					t.Fatal(err)
				}
			case "ambiguous ref":
				for range 2 {
					s := swarm.New(swarm.OriginConduct, "fixture", time.Now())
					s.Name = canary
					if err := swarm.Open().Create(s); err != nil {
						t.Fatal(err)
					}
				}
			}

			server := newTestWebServer(t)
			check := func(path string, status int, code, words string) {
				t.Helper()
				w := webReq(t, server, http.MethodGet, path, "test-web-token", "")
				if w.Code != status {
					t.Errorf("status=%d, want %d", w.Code, status)
				}
				if strings.Contains(w.Body.String(), canary) {
					t.Error("public error exposed the synthetic path or reference")
				}
				var got struct {
					Code  string `json:"code"`
					Error string `json:"error"`
				}
				if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil {
					t.Fatal("public error is not JSON")
				}
				if got.Code != code || got.Error != words {
					t.Error("public error did not match the stable code and safe words")
				}
			}
			switch source {
			case "swarm store", "run evidence":
				check("/api/swarms", http.StatusInternalServerError, "server", "Commandem hit an error while answering.")
				check("/api/swarm?id="+reportRef, http.StatusNotFound, "unknown", "Something went wrong.")
			case "missing ref":
				check("/api/swarm?id="+reportRef, http.StatusNotFound, "unknown", "Squadron not found.")
			case "ambiguous ref":
				check("/api/swarm?id="+reportRef, http.StatusNotFound, "unknown", "More than one squadron matches. Use the squadron ID.")
			}
		})
	}
}

// TestWebSwarmsTokenGated: no bearer token is 401 on both routes; the
// configured token is 200. Mirrors the auth-gate pattern every other
// /api/* read test uses (e.g. TestWebQueueCarriesSwarmID).
func TestWebSwarmsTokenGated(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	s := swarm.New(swarm.OriginConduct, "gate check", time.Now())
	if err := swarm.Open().Create(s); err != nil {
		t.Fatal(err)
	}
	srv := newTestWebServer(t)

	for _, path := range []string{"/api/swarms", "/api/swarm?id=" + s.ID} {
		if w := webReq(t, srv, http.MethodGet, path, "", ""); w.Code != http.StatusUnauthorized {
			t.Errorf("%s with no token = %d, want 401", path, w.Code)
		}
		if w := webReq(t, srv, http.MethodGet, path, "wrong-token", ""); w.Code != http.StatusUnauthorized {
			t.Errorf("%s with wrong token = %d, want 401", path, w.Code)
		}
		if w := webReq(t, srv, http.MethodGet, path, "test-web-token", ""); w.Code != http.StatusOK {
			t.Errorf("%s with the configured token = %d, want 200: %s", path, w.Code, w.Body.String())
		}
	}
}

// TestWebSwarmsIsReadOnly: neither route has a mutating method registered,
// so nothing can launch, stop, kill, steer, add, remove or merge a swarm
// through this surface -- a POST 404s exactly like any other unregistered
// route (matchWebRoute has no entry for it), never a 405 that would imply
// a handler exists underneath.
func TestWebSwarmsIsReadOnly(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	srv := newTestWebServer(t)
	for _, path := range []string{"/api/swarms", "/api/swarm"} {
		if w := webReq(t, srv, http.MethodPost, path, "test-web-token", "{}"); w.Code != http.StatusNotFound {
			t.Errorf("POST %s = %d, want 404 (no mutating route registered)", path, w.Code)
		}
	}
}

// TestWebSwarmsListSeededRecord seeds one swarm (one pending worker, a
// secret in the goal) and asserts /api/swarms surfaces it bounded and
// redacted -- never writing the record, exactly like the MCP tool.
func TestWebSwarmsListSeededRecord(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	secret := "ghp_" + "1234567890abcdefghijklmnopqrstuvwxyz"
	now := time.Now()
	s := swarm.New(swarm.OriginConduct, "ship it with token "+secret, now)
	s.Name = "nightly"
	if _, err := s.AddWorker(swarm.Worker{Project: "alpha", Surface: "local", Task: "use " + secret}, "owner", now); err != nil {
		t.Fatal(err)
	}
	st := swarm.Open()
	if err := st.Create(s); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(st.Dir(), s.ID+".json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	srv := newTestWebServer(t)
	w := webReq(t, srv, http.MethodGet, "/api/swarms?limit=1", "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), secret) {
		t.Errorf("secret leaked into /api/swarms output:\n%s", w.Body.String())
	}
	var list struct {
		Swarms []swarmListRow `json:"swarms"`
		Count  int            `json:"count"`
		Total  int            `json:"total"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatalf("decode: %v\n%s", err, w.Body.Bytes())
	}
	if list.Count != 1 || len(list.Swarms) != 1 || list.Swarms[0].ID != s.ID || list.Swarms[0].WorkerCounts.Pending != 1 {
		t.Errorf("list = %+v, want the one seeded swarm with one pending worker", list)
	}

	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatalf("GET /api/swarms wrote the swarm record")
	}
}

// TestWebSwarmReport exercises GET /api/swarm?id=<ref> against the same
// seeded record: a resolvable ref returns the bounded report shape
// (mcpSwarmReport's own counts), secrets stay redacted, an unknown ref is a
// clean 404 (never a silent empty record), and a missing id is a 400.
func TestWebSwarmReport(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", "")
	t.Setenv("POLARIS_HOME", "")
	secret := "ghp_" + "1234567890abcdefghijklmnopqrstuvwxyz"
	now := time.Now()
	s := swarm.New(swarm.OriginConduct, "ship it with token "+secret, now)
	s.Name = "nightly"
	if _, err := s.AddWorker(swarm.Worker{Project: "alpha", Surface: "local", Task: "use " + secret}, "owner", now); err != nil {
		t.Fatal(err)
	}
	if err := swarm.Open().Create(s); err != nil {
		t.Fatal(err)
	}

	srv := newTestWebServer(t)
	w := webReq(t, srv, http.MethodGet, "/api/swarm?id="+s.ID, "test-web-token", "")
	if w.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", w.Code, w.Body.String())
	}
	if strings.Contains(w.Body.String(), secret) {
		t.Errorf("secret leaked into /api/swarm output:\n%s", w.Body.String())
	}
	var resp struct {
		Swarm struct {
			Report struct {
				ID string `json:"id"`
			} `json:"report"`
			WorkersTotal int `json:"workers_total"`
		} `json:"swarm"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatalf("decode: %v\n%s", err, w.Body.Bytes())
	}
	if resp.Swarm.Report.ID != s.ID || resp.Swarm.WorkersTotal != 1 {
		t.Errorf("report = %+v, want id %s and workers_total 1", resp, s.ID)
	}

	// By unique name as well as by id (swarm.Resolve's contract).
	if w := webReq(t, srv, http.MethodGet, "/api/swarm?id=nightly", "test-web-token", ""); w.Code != http.StatusOK {
		t.Errorf("by name = %d, want 200: %s", w.Code, w.Body.String())
	}

	if w := webReq(t, srv, http.MethodGet, "/api/swarm?id=sw-0000000000-000000000000", "test-web-token", ""); w.Code != http.StatusNotFound {
		t.Errorf("unknown id = %d, want 404", w.Code)
	}
	if w := webReq(t, srv, http.MethodGet, "/api/swarm", "test-web-token", ""); w.Code != http.StatusBadRequest {
		t.Errorf("missing id = %d, want 400", w.Code)
	}
}
