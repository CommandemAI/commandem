package e2e

// Deferred to coordinator: opens a loopback httptest listener and builds the
// real CLI through existing TestMain. Bind refusal is INVALID, never semantic RED.
import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
)

func m4RegistrationE2EState(t *testing.T, c *cli, base string) ([]string, string, []byte) {
	t.Helper()
	project := c.gitRepo("m4-registration")
	writeDeployableAgentDef(t, project, "valid-bot", nil, "plan")
	state := filepath.Join(c.home, "m4-private-state")
	env := []string{"COMMANDEM_HOME=" + state, "COMMANDEM_MANAGED_AGENTS_BASE_URL=" + base, "M4_REGISTRATION_KEY=synthetic-m4-key"}
	if out, stderr, code := c.runEnv(env, "add", project); code != 0 {
		t.Fatalf("register private project: %d %s %s", code, out, stderr)
	}
	path := filepath.Join(state, "nodes.json")
	before := []byte("{\"schema_version\":3,\"nodes\":[{\"name\":\"outpost\",\"base_url\":\"https://outpost.invalid\",\"token\":\"synthetic-outpost-token\",\"slots\":3,\"added_at\":\"2026-01-01T00:00:00Z\"}]}\n")
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, before, 0o600); err != nil {
		t.Fatal(err)
	}
	return env, path, before
}

func m4RegistrationE2ERaw(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func m4RegistrationE2ENodes(t *testing.T, raw []byte) []map[string]any {
	t.Helper()
	var disk struct {
		Nodes []map[string]any `json:"nodes"`
	}
	if err := json.Unmarshal(raw, &disk); err != nil {
		t.Fatal(err)
	}
	return disk.Nodes
}

func TestManagedM4RegistrationE2EZeroToLinked(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	fake := newFakeManagedAPI()
	srv := fake.server(t)
	env, path, original := m4RegistrationE2EState(t, c, srv.URL)
	out, stderr, code := c.runEnv(env, "fleet", "add", "hosted", "--kind", "managed-agents", "--credential-ref", "M4_REGISTRATION_KEY", "--environment", "environment-fixture")
	if code != 0 || !strings.Contains(out, "not deployed") {
		t.Fatalf("undeployed registration: %d %s %s", code, out, stderr)
	}
	fake.mu.Lock()
	requests := fake.requests
	fake.mu.Unlock()
	if requests != 0 {
		t.Fatalf("undeployed registration made %d HTTP requests", requests)
	}
	registered := m4RegistrationE2ERaw(t, path)
	before := m4RegistrationE2ENodes(t, registered)
	if len(before) != 2 || before[1]["agent_id"] != nil {
		t.Fatalf("not deliberately undeployed: %+v", before)
	}
	if !reflect.DeepEqual(before[0], m4RegistrationE2ENodes(t, original)[0]) {
		t.Error("registration changed existing Outpost")
	}
	args := []string{"agents", "m4-registration", "--export", "valid-bot", "--to", "managed-agents", "--deploy"}
	if out, stderr, code := c.runEnv(env, args...); code != 0 {
		t.Fatalf("preview: %d %s %s", code, out, stderr)
	}
	if string(m4RegistrationE2ERaw(t, path)) != string(registered) {
		t.Error("preview rewrote surfaces")
	}
	fake.mu.Lock()
	requests = fake.requests
	fake.mu.Unlock()
	if requests != 0 {
		t.Fatalf("preview made %d HTTP requests", requests)
	}
	if out, stderr, code := c.runEnv(env, append(args, "--execute", "--yes")...); code != 0 {
		t.Fatalf("deploy: %d %s %s", code, out, stderr)
	}
	postCount, body := fake.agentSnapshot()
	if postCount != 1 || body["name"] != "Valid Bot" || body["model"] == nil {
		t.Fatalf("create treatment delivery: count=%d body=%+v", postCount, body)
	}
	after := m4RegistrationE2ENodes(t, m4RegistrationE2ERaw(t, path))
	want := m4RegistrationE2ENodes(t, registered)
	want[1]["agent_id"] = "agent_1"
	if !reflect.DeepEqual(after, want) {
		t.Errorf("deploy did not link only returned ID: after=%+v want=%+v", after, want)
	}
	sessions, _, _ := fake.snapshot()
	if sessions != 0 {
		t.Errorf("registration/deploy created %d spending sessions", sessions)
	}
}

func TestManagedM4RegistrationE2EFailedDeployPreservesBytes(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"provider-error", "response-without-id", "response-with-blank-id"} {
		t.Run(name, func(t *testing.T) {
			c := newCLI(t)
			var mu sync.Mutex
			calls := 0
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				mu.Lock()
				calls++
				mu.Unlock()
				if r.Method != http.MethodPost || r.URL.Path != "/v1/agents" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
					http.Error(w, "unexpected route", 400)
					return
				}
				if r.Header.Get("x-api-key") != "synthetic-m4-key" {
					t.Error("synthetic credential not delivered")
				}
				w.Header().Set("Content-Type", "application/json")
				if name == "provider-error" {
					w.WriteHeader(400)
					_, _ = w.Write([]byte(`{"type":"error","error":{"type":"invalid_request_error","message":"synthetic refusal"}}`))
					return
				}
				if name == "response-with-blank-id" {
					_, _ = w.Write([]byte(`{"id":"  ","type":"agent","version":1}`))
					return
				}
				_, _ = w.Write([]byte(`{"type":"agent","version":1}`))
			}))
			t.Cleanup(srv.Close)
			env, path, _ := m4RegistrationE2EState(t, c, srv.URL)
			if out, stderr, code := c.runEnv(env, "fleet", "add", "hosted", "--kind", "managed-agents", "--credential-ref", "M4_REGISTRATION_KEY", "--environment", "environment-fixture"); code != 0 {
				t.Fatalf("undeployed fixture registration: %d %s %s", code, out, stderr)
			}
			before := m4RegistrationE2ERaw(t, path)
			out, stderr, code := c.runEnv(env, "agents", "m4-registration", "--export", "valid-bot", "--to", "managed-agents", "--deploy", "--execute", "--yes")
			if code == 0 {
				t.Errorf("failed create reported success: %s %s", out, stderr)
			}
			mu.Lock()
			got := calls
			mu.Unlock()
			if got != 1 {
				t.Errorf("create request count=%d want=1", got)
			}
			if string(m4RegistrationE2ERaw(t, path)) != string(before) {
				t.Error("failed create rewrote registered surfaces")
			}
		})
	}
}
