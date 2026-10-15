package main

// PRIVATE baseline target: cmd/commandem/managed_m4_export_cli_test.go.
// Production Cobra flags/dispatch, isolated local state, no HTTP server/bind.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/fleet"
)

func TestManagedM4ExportCLIWarnsWithoutChangingSource(t *testing.T) {
	for _, mode := range []string{"stdout export", "file export", "deploy preview"} {
		t.Run(mode, func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			projectDir := t.TempDir()
			registerForTest(t, "m4-export-fixture", projectDir)
			def := agentdef.New("M4 fixture")
			def.Model = agentdef.Model{ID: "claude-opus-5-5"}
			if mode != "deploy preview" {
				var err error
				def, err = agentdef.ImportManaged([]byte(`{"name":"M4 fixture","model":"claude-opus-5-5","mcp_servers":[{"type":"url","name":"hosted","url":"https://hosted.invalid/mcp","future":{"keep":true}},{"type":"future_transport","future":[]}],"future_root":null}`), agentdef.FormatJSON)
				if err != nil {
					t.Fatal(err)
				}
			} else {
				def.MCPServers = []agentdef.MCPServer{{Name: "hosted", URL: "https://hosted.invalid/mcp"}}
			}
			def.MCPServers = append(def.MCPServers, agentdef.MCPServer{Name: "local-commandem", Commandem: true, Tools: []string{"status"}})
			data, err := agentdef.Encode(def, agentdef.FormatJSON)
			if err != nil {
				t.Fatal(err)
			}
			store := agentdef.OpenProject(projectDir)
			if err := store.SaveProjectFormat(def.Slug, data, agentdef.FormatJSON); err != nil {
				t.Fatal(err)
			}
			source := filepath.Join(store.Dir(), def.Slug+".json")
			before, err := os.ReadFile(source)
			if err != nil {
				t.Fatal(err)
			}
			requests := 0
			oldTransport := http.DefaultTransport
			http.DefaultTransport = managedM4ExportTransport(func(*http.Request) (*http.Response, error) {
				requests++
				return nil, fmt.Errorf("unexpected HTTP during export/preview")
			})
			t.Cleanup(func() { http.DefaultTransport = oldTransport })
			args := []string{"m4-export-fixture", "--export", def.Slug, "--to", "managed-agents"}
			output := filepath.Join(t.TempDir(), "export.json")
			if mode == "file export" {
				args = append(args, "--output", output)
			}
			if mode == "deploy preview" {
				args = append(args, "--deploy")
			}
			code, stdout, stderr := managedM4ExportCLI(t, args...)
			if code != 0 {
				t.Fatalf("D4 CLI omission/warning path refused exit%d: %s", code, stderr)
			}
			warning := strings.ToLower(stderr)
			if !strings.Contains(warning, "omitted") || !strings.Contains(warning, "stdio") || !strings.Contains(warning, "local-commandem") {
				t.Fatalf("successful CLI output lacks visible named stdio omission warning: stderr=%q", stderr)
			}
			if requests != 0 {
				t.Fatalf("export/preview made%d HTTP requests", requests)
			}
			payload := []byte(stdout)
			if mode == "file export" {
				payload, err = os.ReadFile(output)
				if err != nil {
					t.Fatal(err)
				}
			} else if mode == "deploy preview" {
				start := strings.Index(stdout, "{")
				if start < 0 {
					t.Fatal("deploy preview contains no object")
				}
				payload = []byte(stdout[start:])
			}
			var object map[string]any
			if err := json.Unmarshal(payload, &object); err != nil {
				t.Fatalf("warning contaminated Managed JSON payload: %v", err)
			}
			entries, _ := object["mcp_servers"].([]any)
			if len(entries) == 0 {
				t.Fatal("unrelated hosted MCP entry was removed")
			}
			for _, entry := range entries {
				if server, ok := entry.(map[string]any); ok && server["name"] == "local-commandem" {
					t.Fatal("local stdio server remains in Managed payload")
				}
			}
			after, err := os.ReadFile(source)
			if err != nil || !bytes.Equal(before, after) {
				t.Fatal("export/preview modified the source definition")
			}
		})
	}
}

func managedM4ExportCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	root := newRootCmd()
	cmd, _, err := root.Find([]string{"agents"})
	if err != nil || cmd == root {
		t.Fatalf("find agents: %v", err)
	}
	if err := cmd.ParseFlags(args); err != nil {
		t.Fatal(err)
	}
	out, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	errOut, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	defer errOut.Close()
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = out, errOut
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
	code := cmdAgentsDispatch(cmd, cmd.Flags().Args())
	read := func(f *os.File) string {
		t.Helper()
		if _, err := f.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(f)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	return code, read(out), read(errOut)
}

type managedM4ExportTransport func(*http.Request) (*http.Response, error)

func (f managedM4ExportTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

// Integrate after registration/linking. This is test-only coverage for the
// existing warning path through full Cobra execution, not a new RED claim.
func TestManagedM4ExportExecuteWarnsWithoutChangingSource(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	t.Setenv("COMMANDEM_PLUGIN", "")
	t.Setenv("COMMANDEM_M4_EXPORT_TEST_KEY", "synthetic-export-coverage-fixture")
	t.Setenv(managedAgentsBaseURLEnv, "https://managed-export-execute.invalid")
	projectDir := t.TempDir()
	registerForTest(t, "m4-execute-fixture", projectDir)
	def := agentdef.New("M4 execute fixture")
	def.Model = agentdef.Model{ID: "claude-opus-5-5"}
	def.MCPServers = []agentdef.MCPServer{
		{Name: "hosted", Type: "url", URL: "https://hosted.invalid/mcp"},
		{Name: "local-commandem", Commandem: true, Tools: []string{"status"}},
	}
	data, err := agentdef.Encode(def, agentdef.FormatJSON)
	if err != nil {
		t.Fatal(err)
	}
	store := agentdef.OpenProject(projectDir)
	if err := store.SaveProjectFormat(def.Slug, data, agentdef.FormatJSON); err != nil {
		t.Fatal(err)
	}
	source := filepath.Join(store.Dir(), def.Slug+".json")
	before, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	if err := fleet.Add(fleet.Node{
		Name: "m4-export", Kind: fleet.KindManaged,
		CredentialRef: "COMMANDEM_M4_EXPORT_TEST_KEY", EnvironmentID: "env_export_fixture",
		AgentID: "agent_previous_fixture", MaxBudgetUSD: 1.2,
	}); err != nil {
		t.Fatalf("seed valid managed surface: %v", err)
	}
	requests := 0
	var requestBody []byte
	original := http.DefaultTransport
	http.DefaultTransport = managedM4ExportTransport(func(r *http.Request) (*http.Response, error) {
		requests++
		recorder := httptest.NewRecorder()
		recorder.Header().Set("Content-Type", "application/json")
		if r.URL.Host != "managed-export-execute.invalid" || r.Method != http.MethodPost || r.URL.Path != "/v1/agents" {
			t.Errorf("unexpected fixture request: %s %s", r.Method, r.URL)
			recorder.WriteHeader(http.StatusNotFound)
			return recorder.Result(), nil
		}
		var readErr error
		requestBody, readErr = io.ReadAll(r.Body)
		if readErr != nil {
			t.Errorf("read create request: %v", readErr)
		}
		json.NewEncoder(recorder).Encode(map[string]any{"id": "agent_export_fixture", "type": "agent", "version": 1})
		return recorder.Result(), nil
	})
	t.Cleanup(func() { http.DefaultTransport = original })
	code, stdout, stderr := managedM4ExportRootCLI(t,
		"agents", "m4-execute-fixture", "--export", def.Slug, "--to", "managed-agents", "--deploy", "--execute", "--yes")
	if code != 0 || requests != 1 {
		t.Fatalf("execute failed or did not create exactly once: code=%d requests=%d stdout=%s stderr=%s", code, requests, stdout, stderr)
	}
	warning := strings.ToLower(stderr)
	if strings.Count(warning, "omitted commandem stdio mcp server") != 1 || !strings.Contains(warning, "local-commandem") {
		t.Errorf("execute lacks one named stdio omission warning on stderr: %q", stderr)
	}
	if strings.Contains(strings.ToLower(stdout), "warning:") || strings.Contains(strings.ToLower(stdout), "omitted") {
		t.Errorf("warning contaminated execute stdout: %q", stdout)
	}
	if !strings.Contains(stdout, "created Managed Agents agent") || !strings.Contains(stdout, "agent_export_fixture") {
		t.Errorf("execute did not report the created agent: %q", stdout)
	}
	var payload map[string]any
	if err := json.Unmarshal(requestBody, &payload); err != nil {
		t.Fatalf("warning contaminated outbound Managed JSON: %v body=%q", err, requestBody)
	}
	if payload["name"] != def.Name {
		t.Errorf("wrong create payload identity: %#v", payload)
	}
	entries, ok := payload["mcp_servers"].([]any)
	if !ok || len(entries) != 1 {
		t.Fatalf("execute must retain exactly the hosted server: %#v", payload["mcp_servers"])
	}
	hosted, ok := entries[0].(map[string]any)
	if !ok || hosted["type"] != "url" || hosted["name"] != "hosted" || hosted["url"] != "https://hosted.invalid/mcp" {
		t.Errorf("hosted server changed or local stdio leaked into request: %#v", entries)
	}
	after, err := os.ReadFile(source)
	if err != nil || !bytes.Equal(before, after) {
		t.Error("execute modified the source definition")
	}
	linked, found := fleet.FindNode("m4-export")
	if !found || linked.AgentID != "agent_export_fixture" || linked.EnvironmentID != "env_export_fixture" || linked.MaxBudgetUSD != 1.2 {
		t.Errorf("post-registration execute did not link returned ID while retaining surface metadata: found=%v node=%+v", found, linked)
	}
}

func managedM4ExportRootCLI(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	out, err := os.CreateTemp(t.TempDir(), "stdout")
	if err != nil {
		t.Fatal(err)
	}
	defer out.Close()
	errOut, err := os.CreateTemp(t.TempDir(), "stderr")
	if err != nil {
		t.Fatal(err)
	}
	defer errOut.Close()
	originalOut, originalErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = out, errOut
	defer func() { os.Stdout, os.Stderr = originalOut, originalErr }()
	root := newRootCmd()
	root.SetArgs(args)
	runErr := root.Execute()
	code := 0
	if runErr != nil {
		code = 1
		var exit *exitErr
		if errors.As(runErr, &exit) {
			code = exit.code
		}
	}
	read := func(file *os.File) string {
		t.Helper()
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(file)
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}
	return code, read(out), read(errOut)
}
