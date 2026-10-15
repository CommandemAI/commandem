package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/fleet"
	"github.com/spf13/cobra"
)

type m4RegistrationRoundTripper func(*http.Request) (*http.Response, error)

func (f m4RegistrationRoundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// Existing stdlib injection seam. No listener, DNS, subprocess provider, or real API.
func m4RegistrationIsolate(t *testing.T, roundTrip func(*http.Request) (*http.Response, error)) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	t.Setenv(managedAgentsBaseURLEnv, "https://managed-m4.invalid")
	t.Setenv("M4_SYNTHETIC_API_KEY", "synthetic-m4-key")
	original := http.DefaultTransport
	http.DefaultTransport = m4RegistrationRoundTripper(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != "managed-m4.invalid" {
			t.Errorf("unexpected request destination %s", r.URL)
			return nil, fmt.Errorf("unexpected request destination")
		}
		if r.Header.Get("x-api-key") != "synthetic-m4-key" {
			t.Error("fixture credential not delivered")
		}
		if roundTrip == nil {
			t.Errorf("unexpected HTTP request %s %s", r.Method, r.URL.Path)
			return nil, fmt.Errorf("unexpected HTTP request")
		}
		return roundTrip(r)
	})
	t.Cleanup(func() { http.DefaultTransport = original })
}

func m4RegistrationResponse(r *http.Request, status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Status: fmt.Sprintf("%d fixture", status), Header: http.Header{"Content-Type": []string{"application/json"}}, Body: io.NopCloser(strings.NewReader(body)), Request: r}
}

func m4RegistrationNodes() []fleet.Node {
	return []fleet.Node{
		{Name: "outpost", BaseURL: "https://outpost.invalid", Token: "synthetic-outpost-token", Slots: 3, AddedAt: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)},
		{Name: "hosted", Kind: fleet.KindManaged, CredentialRef: "M4_SYNTHETIC_API_KEY", EnvironmentID: "environment-fixture", MaxBudgetUSD: 1, AddedAt: time.Date(2026, 1, 2, 0, 0, 0, 0, time.UTC)},
	}
}

// Literal current schema isolates deploy/session tests from the known Add refusal.
func m4RegistrationSeed(t *testing.T, nodes []fleet.Node) []byte {
	t.Helper()
	raw, err := json.MarshalIndent(struct {
		SchemaVersion int          `json:"schema_version"`
		Nodes         []fleet.Node `json:"nodes"`
	}{3, nodes}, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	raw = append(raw, '\n')
	if err := os.MkdirAll(filepath.Dir(fleet.Path()), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(fleet.Path(), raw, 0o600); err != nil {
		t.Fatal(err)
	}
	loaded, err := fleet.List()
	if err != nil || !reflect.DeepEqual(loaded, nodes) {
		t.Fatalf("literal source not delivered: nodes=%+v err=%v", loaded, err)
	}
	return raw
}

func m4RegistrationDeploy(t *testing.T, execute, yes bool) int {
	t.Helper()
	cmd := &cobra.Command{}
	cmd.Flags().Bool("execute", execute, "")
	cmd.Flags().Bool("yes", yes, "")
	def := agentdef.New("M4 Registration Fixture")
	def.Model = agentdef.Model{ID: "claude-opus-5-5", Effort: "low"}
	return cmdAgentsDeploy(cmd, def)
}

func m4RegistrationSameBytes(t *testing.T, before []byte) {
	t.Helper()
	after, err := os.ReadFile(fleet.Path())
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Error("non-successful deploy changed nodes.json")
	}
}

func TestManagedM4RegistrationUndeployedCLI(t *testing.T) {
	calls := 0
	m4RegistrationIsolate(t, func(r *http.Request) (*http.Response, error) {
		calls++
		return m4RegistrationResponse(r, 200, `{"data":[],"has_more":false}`), nil
	})
	nodes := m4RegistrationNodes()
	m4RegistrationSeed(t, nodes[:1])
	code, out := execVerb(t, "fleet", "add", "hosted", "--kind", "managed-agents", "--credential-ref", "M4_SYNTHETIC_API_KEY", "--environment", "environment-fixture")
	if code != 0 {
		t.Fatalf("zero-to-deployed registration refused: exit=%d output=%s", code, out)
	}
	got, ok := fleet.FindNode("hosted")
	if !ok || got.AgentID != "" {
		t.Errorf("undeployed CLI surface: found=%v node=%+v", ok, got)
	}
	if !strings.Contains(strings.ToLower(out), "not deployed") {
		t.Errorf("operator lacks undeployed status and next action: %s", out)
	}
	if !strings.Contains(out, "--deploy") {
		t.Errorf("operator lacks in-product deployment next action: %s", out)
	}
	if calls != 0 {
		t.Errorf("undeployed registration made %d unnecessary HTTP calls", calls)
	}
}

func TestManagedM4RegistrationDeployLinksReturnedID(t *testing.T) {
	for _, previousID := range []string{"", "agent-previous"} {
		t.Run(map[bool]string{true: "undeployed", false: "replace-existing-default"}[previousID == ""], func(t *testing.T) {
			calls := 0
			m4RegistrationIsolate(t, func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != http.MethodPost || r.URL.Path != "/v1/agents" {
					t.Errorf("unexpected create request %s %s", r.Method, r.URL.Path)
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("create body: %v", err)
				}
				if body["name"] != "M4 Registration Fixture" || body["model"] == nil {
					t.Errorf("originated definition not delivered: %+v", body)
				}
				return m4RegistrationResponse(r, 200, `{"id":"agent-created-fixture","type":"agent","version":1}`), nil
			})
			nodes := m4RegistrationNodes()
			nodes[1].AgentID = previousID
			m4RegistrationSeed(t, nodes)
			code := m4RegistrationDeploy(t, true, true)
			if code != 0 || calls != 1 {
				t.Fatalf("create delivery: code=%d calls=%d", code, calls)
			}
			after, err := fleet.List()
			if err != nil || len(after) != len(nodes) {
				t.Fatalf("surfaces: %v %+v", err, after)
			}
			want := append([]fleet.Node(nil), nodes...)
			want[1].AgentID = "agent-created-fixture"
			if !reflect.DeepEqual(after, want) {
				t.Errorf("returned ID was not the only linked change: got=%+v want=%+v", after, want)
			}
		})
	}
}

func TestManagedM4RegistrationDeployNonSuccessPreservesSurfaces(t *testing.T) {
	for _, name := range []string{"dry-run", "owner-declined", "self-gate", "provider-error", "response-without-id", "ambiguous-surfaces"} {
		t.Run(name, func(t *testing.T) {
			calls := 0
			m4RegistrationIsolate(t, func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != http.MethodPost || r.URL.Path != "/v1/agents" {
					t.Errorf("unexpected HTTP request %s %s", r.Method, r.URL.Path)
				}
				if name == "provider-error" {
					return m4RegistrationResponse(r, 400, `{"type":"error","error":{"type":"invalid_request_error","message":"synthetic create refusal"}}`), nil
				}
				return m4RegistrationResponse(r, 200, `{"type":"agent","version":1}`), nil
			})
			nodes := m4RegistrationNodes()
			nodes[1].AgentID = "agent-previous"
			if name == "ambiguous-surfaces" {
				extra := nodes[1]
				extra.Name = "other-hosted"
				nodes = append(nodes, extra)
			}
			before := m4RegistrationSeed(t, nodes)
			if name == "self-gate" {
				t.Setenv("COMMANDEM_AGENT_RUN", "1")
			}
			if name == "owner-declined" {
				f, err := os.CreateTemp(t.TempDir(), "stdin")
				if err != nil {
					t.Fatal(err)
				}
				if _, err := f.WriteString("n\n"); err != nil {
					t.Fatal(err)
				}
				if _, err := f.Seek(0, 0); err != nil {
					t.Fatal(err)
				}
				original := os.Stdin
				os.Stdin = f
				t.Cleanup(func() { os.Stdin = original; f.Close() })
			}
			code := m4RegistrationDeploy(t, name != "dry-run", name != "owner-declined")
			wantCalls := 0
			if name == "provider-error" || name == "response-without-id" {
				wantCalls = 1
			}
			if calls != wantCalls {
				t.Errorf("request count=%d want=%d", calls, wantCalls)
			}
			if name == "dry-run" {
				if code != 0 {
					t.Errorf("dry-run exit=%d", code)
				}
			} else if code == 0 {
				t.Error("refused/failed deploy reported success")
			}
			m4RegistrationSameBytes(t, before)
		})
	}
}

func TestManagedM4RegistrationSessionRequiresLinkedAgent(t *testing.T) {
	for _, id := range []string{"", "agent-linked"} {
		t.Run(map[bool]string{true: "undeployed-no-request", false: "linked-budgeted-create"}[id == ""], func(t *testing.T) {
			calls := 0
			m4RegistrationIsolate(t, func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != http.MethodPost || r.URL.Path != "/v1/sessions" {
					t.Errorf("unexpected session request %s %s", r.Method, r.URL.Path)
				}
				var body map[string]any
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Errorf("session body: %v", err)
				}
				if body["agent"] != "agent-linked" || body["environment_id"] != "environment-fixture" || body["budget"] == nil {
					t.Errorf("linked budgeted intent not delivered: %+v", body)
				}
				return m4RegistrationResponse(r, 200, `{"id":"session-fixture","status":"running"}`), nil
			})
			nodes := m4RegistrationNodes()
			nodes[1].AgentID = id
			before := m4RegistrationSeed(t, nodes)
			store, err := agents.LoadStore()
			if err != nil {
				t.Fatal(err)
			}
			run := &agents.AgentRun{RunID: "m4-run-fixture", Project: "M4Fixture", Task: "synthetic task", Node: "hosted", Phase: agents.Executing}
			if err := store.PutRun(run); err != nil {
				t.Fatal(err)
			}
			if !runnerExecuteManaged(context.Background(), store, run, t.Logf) {
				t.Error("runner did not account for dispatch")
			}
			if id == "" {
				if calls != 0 || run.Phase != agents.Failed || !strings.Contains(run.Err, "agent_id") || run.SessionID != "" {
					t.Errorf("undeployed dispatch did not refuse before request: calls=%d run=%+v", calls, run)
				}
			} else if calls != 1 || run.Phase != agents.Done || run.SessionID != "session-fixture" {
				t.Errorf("healthy linked dispatch: calls=%d run=%+v", calls, run)
			}
			m4RegistrationSameBytes(t, before)
		})
	}
}
