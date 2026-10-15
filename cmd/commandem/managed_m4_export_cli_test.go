package main

// PRIVATE baseline target: cmd/commandem/managed_m4_export_cli_test.go.
// Production Cobra flags/dispatch, isolated local state, no HTTP server/bind.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentdef"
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
