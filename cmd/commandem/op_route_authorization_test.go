package main

// This instrument uses only pre-treatment APIs. New route metadata is inspected
// through JSON so absent authorization evidence is a semantic failure, not a
// missing-type compiler failure. All provider/model/Profile evidence is private.
import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/llm"
	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/provider"
	claudesrc "github.com/CommandemAI/commandem/internal/sources/claude"
	codexsrc "github.com/CommandemAI/commandem/internal/sources/codex"
	"github.com/CommandemAI/commandem/internal/swarm"
)

type opRouteAuthFixture struct {
	root, claudeHome, codexHome, marker string
	queryCalls                          *int
}

func opRouteAuthFixtureNew(t *testing.T) opRouteAuthFixture {
	t.Helper()
	opGateFixtureEnv(t)
	f := opRouteAuthFixture{claudeHome: t.TempDir(), codexHome: t.TempDir()}
	queryCalls := 0
	f.queryCalls = &queryCalls
	oldQuery := routeRoleProvider
	routeRoleProvider = func(roleRow) (llm.Provider, error) {
		queryCalls++
		return nil, errors.New("fixture query provider must not resolve at authorization")
	}
	t.Cleanup(func() { routeRoleProvider = oldQuery })
	t.Setenv("CLAUDE_CONFIG_DIR", f.claudeHome)
	t.Setenv("CODEX_HOME", f.codexHome)
	f.root = opGateFixtureProject(t, "routeauth", "m-0000000a", "Route authorization control", "")
	f.marker = filepath.Join(t.TempDir(), "provider-was-invoked")
	fake := filepath.Join(t.TempDir(), "provider-tripwire")
	quoted := "'" + strings.ReplaceAll(f.marker, "'", "'\"'\"'") + "'"
	if err := os.WriteFile(fake, []byte("#!/bin/sh\n: > "+quoted+"\nexit 91\n"), 0700); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"COMMANDEM_CLAUDE_BIN", "COMMANDEM_CODEX_BIN", "COMMANDEM_GEMINI_BIN"} {
		t.Setenv(key, fake)
	}
	opRouteAuthCatalog(t, "claude", f.claudeHome, "healthy")
	opRouteAuthCatalog(t, "codex", f.codexHome, "healthy")
	return f
}

func opRouteAuthCatalog(t *testing.T, agent, home, state string) {
	t.Helper()
	path := filepath.Join(home, "models_cache.json")
	healthy := `{"fetched_at":"2026-10-23T00:00:00Z","models":[{"slug":"fixture-codex","visibility":"list","supported_reasoning_levels":[{"effort":"low"},{"effort":"high"}]}]}`
	if agent == "claude" {
		path = filepath.Join(home, "cache", "model-catalog", "fixture-cc.json")
		healthy = `{"version":2,"fetchedAt":1792713600000,"catalog":{"surface":"cc","config":{"models":[{"short_name":"Opus","section":"main","thinking":{"type":"effort","effort_options":[{"id":"low"},{"id":"high"}]}},{"short_name":"Sonnet","section":"main","thinking":{"type":"effort","effort_options":[{"id":"low"},{"id":"high"}]}}]}}}`
	}
	if state == "missing" {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
	} else {
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		body := healthy
		if state == "malformed" {
			body = "{broken JSON"
		}
		if err := os.WriteFile(path, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	// Admit the fixture through the real vendor-cache parser, never the shape
	// of the handwritten JSON alone. Missing/malformed must not supply a model.
	var models []string
	var err error
	if agent == "claude" {
		var cat claudesrc.ModelCatalog
		cat, err = claudesrc.ModelsAt(home)
		models = cat.Models
	} else {
		var cat codexsrc.ModelCatalog
		cat, err = codexsrc.ModelsAt(home)
		models = cat.Models
	}
	if state == "healthy" {
		want := "fixture-codex"
		if agent == "claude" {
			want = "sonnet"
		}
		found := false
		for _, model := range models {
			found = found || model == want
		}
		if err != nil || !found {
			t.Fatalf("SETUP_INVALID: private %s catalog did not admit %q: models=%v err=%v", agent, want, models, err)
		}
	} else if len(models) != 0 {
		t.Fatalf("SETUP_INVALID: %s %s catalog still supplies models=%v", agent, state, models)
	}
}

func opRouteAuthNamedProfile(t *testing.T, agent, name, home string) {
	t.Helper()
	path := filepath.Join(os.Getenv("COMMANDEM_HOME"), "agent-accounts", agent, "accounts.json")
	if agent == "codex" {
		path = filepath.Join(os.Getenv("COMMANDEM_HOME"), "codex_accounts.json")
	}
	body, err := json.Marshal(map[string]any{"profiles": []agentaccount.Profile{{Name: name, Home: home}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	profile, err := agentaccount.Resolve(agent, strings.ToUpper(name))
	if err != nil || profile.Name != name || profile.Home != home {
		t.Fatalf("SETUP_INVALID: actual Profile readback=%+v err=%v", profile, err)
	}
}

func (f opRouteAuthFixture) draft(t *testing.T, agent, model, account string, reviewedGate bool, mixed bool) *operation.Operation {
	t.Helper()
	lane := operation.Lane{ID: "s0-l1", Project: "routeauth", MissionRef: "routeauth@m-0000000a", Task: "Route authorization control", Agent: agent, Model: model, Account: account, State: operation.LanePlanned}
	if reviewedGate {
		contract := opGateFixtureContract(t, f.root, "routeauth", "m-0000000a", "outcome.json", "test -f outcome.txt")
		lane.GateContract = &contract
	}
	op := operation.New("Route authorization controls", "2026-W43", time.Now())
	op.Stages = []operation.Stage{{Index: 0, Status: operation.StagePending, Lanes: []operation.Lane{lane}}}
	if mixed {
		healthy := lane
		healthy.ID, healthy.Agent, healthy.Model, healthy.Account = "s0-l0", "claude", "sonnet", "default"
		op.Stages[0].Lanes = append([]operation.Lane{healthy}, lane)
	}
	if err := operation.Open().Create(op); err != nil {
		t.Fatal(err)
	}
	loaded, err := operation.Open().Load(op.ID)
	if err != nil || loaded.Status != operation.StatusDraft || len(loaded.Stages[0].Lanes) != len(op.Stages[0].Lanes) {
		t.Fatalf("SETUP_INVALID: actual persisted draft=%+v err=%v", loaded, err)
	}
	return op
}

func (f opRouteAuthFixture) noDispatch(t *testing.T) {
	t.Helper()
	opExperimentAssertNoDispatch(t, f.marker)
	if f.queryCalls == nil || *f.queryCalls != 0 {
		t.Errorf("authorization attempted a query provider instead of local route validation: %v", f.queryCalls)
	}
	rows, err := swarm.Open().List()
	if err != nil || len(rows) != 0 {
		t.Errorf("authorization published a swarm before any execution: count=%d err=%v", len(rows), err)
	}
}

func TestOpRouteAuthorizationInvalidBindingsAreAtomic(t *testing.T) {
	for _, tc := range []struct {
		name, agent, model, account, catalog string
		gate                                 bool
		causes                               []string
	}{
		{"unknown_agent", "not-an-unattended-agent", "sonnet", "default", "healthy", false, []string{"agent"}},
		{"unknown_api_profile", "api:missing-route-profile", "fixture-api", "default", "healthy", true, []string{"profile", "agent"}},
		{"unknown_claude_model", "claude", "not-in-private-catalog", "default", "healthy", false, []string{"model"}},
		{"unknown_codex_model", "codex", "not-in-private-catalog", "default", "healthy", true, []string{"model"}},
		{"unknown_claude_profile", "claude", "sonnet", "missing-profile", "healthy", false, []string{"profile", "account"}},
		{"unknown_codex_profile", "codex", "fixture-codex", "missing-profile", "healthy", true, []string{"profile", "account"}},
		{"missing_claude_catalog", "claude", "sonnet", "default", "missing", false, []string{"catalog", "model"}},
		{"missing_codex_catalog", "codex", "fixture-codex", "default", "missing", true, []string{"catalog", "model"}},
		{"malformed_claude_catalog", "claude", "sonnet", "default", "malformed", false, []string{"catalog", "model"}},
		{"malformed_codex_catalog", "codex", "fixture-codex", "default", "malformed", true, []string{"catalog", "model"}},
		{"inherited_model_without_evidence", "claude", "", "default", "missing", false, []string{"catalog", "model"}},
		{"codex_without_reviewed_gate", "codex", "fixture-codex", "default", "healthy", false, []string{"gate", "verif"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := opRouteAuthFixtureNew(t)
			if tc.catalog != "healthy" {
				home := f.claudeHome
				if tc.agent == "codex" {
					home = f.codexHome
				}
				opRouteAuthCatalog(t, tc.agent, home, tc.catalog)
			}
			op := f.draft(t, tc.agent, tc.model, tc.account, tc.gate, false)
			before := opGateCompatBytes(t, op.ID)
			code, out := execVerb(t, "op", "start", op.ID, "--yes", "--json")
			if code == 0 {
				t.Errorf("ROUTE_AUTH_REFUSAL_MISSING: invalid %s route was authorized: %s", tc.name, out)
			} else {
				named := false
				for _, cause := range tc.causes {
					named = named || strings.Contains(strings.ToLower(out), cause)
				}
				if !named {
					t.Errorf("refusal did not name the route category %v: %s", tc.causes, out)
				}
			}
			if after := opGateCompatBytes(t, op.ID); !bytes.Equal(before, after) {
				t.Error("ROUTE_AUTH_NOT_ATOMIC: refusal changed stored bytes/status/events or partly froze a lane")
			}
			loaded, err := operation.Open().Load(op.ID)
			if err != nil {
				t.Fatal(err)
			}
			if loaded.Status != operation.StatusDraft {
				t.Errorf("invalid route status=%s, want draft", loaded.Status)
			}
			for _, event := range loaded.Events {
				if event.Kind == operation.EventAuthorized {
					t.Error("invalid route appended an authorization event")
				}
			}
			f.noDispatch(t)
		})
	}
}

func TestOpRouteAuthorizationMixedBatchCannotPartlyAuthorize(t *testing.T) {
	f := opRouteAuthFixtureNew(t)
	op := f.draft(t, "claude", "not-in-private-catalog", "default", false, true)
	before := opGateCompatBytes(t, op.ID)
	code, out := execVerb(t, "op", "start", op.ID, "--yes", "--json")
	if code == 0 {
		t.Errorf("ROUTE_AUTH_MIXED_BATCH: one invalid lane authorized the whole batch: %s", out)
	}
	if after := opGateCompatBytes(t, op.ID); !bytes.Equal(before, after) {
		t.Error("mixed-valid-invalid authorization changed operation bytes or partially bound the healthy lane")
	}
	f.noDispatch(t)
}

func TestOpRouteAuthorizationHealthyCalibration(t *testing.T) {
	for _, tc := range []struct {
		name, agent, model, account string
		gate                        bool
	}{
		{"claude_inherited_default", "claude", "", "", false},
		{"claude_explicit_named_profile", "claude", "sonnet", "review", false},
		{"codex_reviewed_gate", "codex", "fixture-codex", "default", true},
		{"api_declared_noneditable_route", "api:route-fixture", "fixture-api", "", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := opRouteAuthFixtureNew(t)
			var apiCalls atomic.Int32
			if strings.HasPrefix(tc.agent, "api:") {
				endpoint := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					apiCalls.Add(1)
					http.Error(w, "fixture endpoint must not be requested at authorization", http.StatusServiceUnavailable)
				}))
				t.Cleanup(endpoint.Close)
				t.Setenv("OP_ROUTE_AUTH_NO_CREDENTIAL", "")
				profile := provider.Profile{Name: "route-fixture", Family: "openai-compatible", BaseURL: endpoint.URL + "/v1", CredentialRef: "OP_ROUTE_AUTH_NO_CREDENTIAL", Models: []string{"fixture-api"}, DefaultModel: "fixture-api"}
				if err := provider.Save(profile); err != nil {
					t.Fatalf("SETUP_INVALID: private API Profile declaration failed: %v", err)
				}
				got, err := provider.Get("route-fixture")
				if err != nil || got.Name != profile.Name || got.BaseURL != profile.BaseURL || got.DefaultModel != profile.DefaultModel {
					t.Fatalf("SETUP_INVALID: private API Profile readback=%+v err=%v", got, err)
				}
			}
			if tc.account == "review" {
				opRouteAuthNamedProfile(t, tc.agent, "Review", f.claudeHome)
			}
			op := f.draft(t, tc.agent, tc.model, tc.account, tc.gate, false)
			code, out := execVerb(t, "op", "start", op.ID, "--yes", "--json")
			if code != 0 {
				t.Fatalf("HEALTHY_ROUTE_REFUSED: exit=%d %s", code, out)
			}
			loaded, err := operation.Open().Load(op.ID)
			if err != nil {
				t.Fatal(err)
			}
			if loaded.Status != operation.StatusScheduled {
				t.Errorf("healthy status=%s, want scheduled", loaded.Status)
			}
			n := 0
			for _, event := range loaded.Events {
				if event.Kind == operation.EventAuthorized {
					n++
				}
			}
			if n != 1 {
				t.Errorf("healthy authorization events=%d, want exactly one", n)
			}
			f.noDispatch(t)
			if apiCalls.Load() != 0 {
				t.Errorf("authorization queried the private API endpoint %d time(s)", apiCalls.Load())
			}
		})
	}
}

func TestOpRouteAuthorizationPersistsClosedSnapshotWithoutHome(t *testing.T) {
	for _, named := range []bool{false, true} {
		name := "default"
		if named {
			name = "named_profile"
		}
		t.Run(name, func(t *testing.T) {
			f := opRouteAuthFixtureNew(t)
			account := "default"
			if named {
				account = "Review"
				opRouteAuthNamedProfile(t, "claude", account, f.claudeHome)
			}
			op := f.draft(t, "claude", "sonnet", account, false, false)
			if code, out := execVerb(t, "op", "start", op.ID, "--yes", "--json"); code != 0 {
				t.Fatalf("HEALTHY_ROUTE_REFUSED before snapshot check: exit=%d %s", code, out)
			}
			var saved struct {
				Stages []struct {
					Lanes []struct {
						AuthorizedRoute json.RawMessage `json:"authorized_route"`
					} `json:"lanes"`
				} `json:"stages"`
			}
			data := opGateCompatBytes(t, op.ID)
			if err := json.Unmarshal(data, &saved); err != nil {
				t.Fatal(err)
			}
			if len(saved.Stages) != 1 || len(saved.Stages[0].Lanes) != 1 {
				t.Fatal("saved healthy lane identity changed")
			}
			raw := bytes.TrimSpace(saved.Stages[0].Lanes[0].AuthorizedRoute)
			var binding map[string]json.RawMessage
			if len(raw) == 0 || bytes.Equal(raw, []byte("null")) || json.Unmarshal(raw, &binding) != nil || len(binding) == 0 {
				t.Errorf("ROUTE_AUTH_SNAPSHOT_MISSING: scheduled editable lane lacks a closed authorized_route object: %s", raw)
			}
			if bytes.Contains(data, []byte(f.claudeHome)) || bytes.Contains(data, []byte(f.codexHome)) {
				t.Error("raw private Profile home leaked into durable operation JSON")
			}
			f.noDispatch(t)
		})
	}
}
