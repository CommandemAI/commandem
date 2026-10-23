package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/contextmanifest"
	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/registry"
)

// Only loopback synthetic embeddings/private git and lesson stores. No real
// model, helper, registered owner project, or owner reindex is used.
func embeddingSpaceCLIFixture(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	state := filepath.Join(home, "state")
	for k, v := range map[string]string{"HOME": home, "COMMANDEM_HOME": state, "COMMANDEM_SUPPORT_DIR": state, "POLARIS_HOME": "", "COMMANDEM_EMBED_MODEL": "", "COMMANDEM_EMBED_URL": "", "COMMANDEM_LOCAL_LLM_URL": "", "COMMANDEM_EMBED_KEY": "", "COMMANDEM_LOCAL_LLM_KEY": ""} {
		t.Setenv(k, v)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "mutex.go"), []byte("package fixture\n// mutex lock serializes work\n"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "mutex.go"}} {
		if b, e := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); e != nil {
			t.Fatalf("private git: %v %s", e, b)
		}
	}
	if _, err := registry.Register(registry.ProjectConfig{Name: "EmbeddingFixture", WorkingDir: dir}); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model string `json:"model"`
			Input string `json:"input"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
		}
		if r.Header.Get("Authorization") != "" {
			t.Error("unexpected credential in fake request")
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []any{map[string]any{"embedding": []float32{1, 0}}}})
	}))
	t.Cleanup(server.Close)
	t.Setenv("COMMANDEM_EMBED_MODEL", "synthetic-a")
	t.Setenv("COMMANDEM_EMBED_URL", server.URL)
	return state
}
func embeddingSpaceCLIInvoke(t *testing.T, verb string, args ...string) (int, string, string) {
	t.Helper()
	root := newRootCmd()
	cmd, _, err := root.Find([]string{verb})
	if err != nil || cmd == root {
		t.Fatal(err)
	}
	if err := cmd.ParseFlags(args); err != nil {
		t.Fatal(err)
	}
	oldOut, oldErr := os.Stdout, os.Stderr
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	er, ew, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	os.Stdout, os.Stderr = w, ew
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
	read := func(f *os.File) <-chan string {
		ch := make(chan string, 1)
		go func() { b, _ := io.ReadAll(f); _ = f.Close(); ch <- string(b) }()
		return ch
	}
	out, diag := read(r), read(er)
	code := 0
	if verb == "context" {
		code = cmdContext(cmd, cmd.Flags().Args())
	} else {
		code = cmdRecall(cmd, cmd.Flags().Args())
	}
	_ = w.Close()
	_ = ew.Close()
	return code, <-out, <-diag
}
func TestEmbeddingSpaceCLIContextRefusalAndExplicitRebuild(t *testing.T) {
	embeddingSpaceCLIFixture(t)
	code, out, diag := embeddingSpaceCLIInvoke(t, "context", "EmbeddingFixture", "mutex", "--json")
	var first map[string]any
	if err := json.Unmarshal([]byte(out), &first); err != nil {
		t.Fatalf("code=%d %s %s %v", code, out, diag, err)
	}
	if code != 0 || first["semantic"] != true {
		t.Fatalf("healthy context %s %s", out, diag)
	}
	t.Setenv("COMMANDEM_EMBED_MODEL", "synthetic-b")
	for _, jsonOut := range []bool{true, false} {
		args := []string{"EmbeddingFixture", "mutex"}
		if jsonOut {
			args = append(args, "--json")
		}
		code, out, diag = embeddingSpaceCLIInvoke(t, "context", args...)
		if code != 0 || !strings.Contains(out, "--reindex") || !strings.Contains(out, "cache_space_mismatch") {
			t.Fatalf("silent cache refusal code=%d out=%s stderr=%s", code, out, diag)
		}
		if jsonOut {
			var got map[string]any
			if err := json.Unmarshal([]byte(out), &got); err != nil {
				t.Fatal(err)
			}
			if got["semantic"] != false || got["fallback_reason"] == "" {
				t.Fatalf("bad refusal %s", out)
			}
		}
	}
	code, out, diag = embeddingSpaceCLIInvoke(t, "context", "EmbeddingFixture", "mutex", "--reindex", "--json")
	var rebuilt map[string]any
	_ = json.Unmarshal([]byte(out), &rebuilt)
	if code != 0 || rebuilt["semantic"] != true || rebuilt["fallback_reason"] != "" {
		t.Fatalf("fake rebuild failed %s %s", out, diag)
	}
}
func TestEmbeddingSpaceCLIRecallLegacyHintsAndManifest(t *testing.T) {
	state := embeddingSpaceCLIFixture(t)
	// Legacy vector is intentionally unbound; a query may never guess its model.
	b, err := json.Marshal(memory.Entry{ID: "legacy", Text: "mutex", Embedding: []float32{1, 0}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(state, "memory.jsonl"), append(b, '\n'), 0600); err != nil {
		t.Fatal(err)
	}
	for _, jsonOut := range []bool{true, false} {
		args := []string{"mutex", "--scope=fleet"}
		if jsonOut {
			args = append(args, "--json")
		}
		code, out, diag := embeddingSpaceCLIInvoke(t, "recall", args...)
		if code != 0 || !strings.Contains(out, "mutex") {
			t.Fatalf("lost lexical lesson %s %s", out, diag)
		}
		text := out + diag
		if !strings.Contains(text, "commandem recall --reindex") {
			t.Fatalf("missing exact rebuild command %s", text)
		}
		if jsonOut {
			var got struct {
				Trace memory.SearchTrace `json:"retrieval_trace"`
			}
			if err := json.Unmarshal([]byte(out), &got); err != nil {
				t.Fatal(err)
			}
			if got.Trace.FallbackReason == "" || got.Trace.RebuildCommand == "" {
				t.Fatalf("no refusal provenance %s", out)
			}
		} else if !strings.Contains(diag, "commandem: recall scope: fleet (") {
			t.Fatalf("scope disclosure changed %s", diag)
		}
	}
	trace := buildMemorySeedTrace("EmbeddingFixture", "mutex", 1, 2)
	if trace.Trace == nil || trace.Trace.RebuildCommand == "" {
		t.Fatalf("seed lost rebuild command %+v", trace)
	}
	m := contextmanifest.New("embedding-space", "", 1, "EmbeddingFixture", "", "", "", "", 0)
	appendSeedContext(&m, turnContextCapture{Memory: trace, FirstTask: "mutex", Project: "EmbeddingFixture"}, roleRow{})
	found := false
	for _, entry := range m.Entries {
		if entry.Kind == "search_result" {
			found = true
			if entry.Retrieval == nil || entry.Retrieval.RankingTrace == nil || entry.Retrieval.RankingTrace.RebuildCommand != "commandem recall --reindex" {
				t.Fatalf("manifest lost optional rebuild hint %+v", entry.Retrieval)
			}
		}
	}
	if !found {
		t.Fatal("no actual seed result delivered to manifest")
	}

}

func TestEmbeddingSpaceCLIRecallMaintenanceHelp(t *testing.T) {
	root := newRootCmd()
	cmd, _, err := root.Find([]string{"recall"})
	if err != nil {
		t.Fatal(err)
	}
	f := cmd.Flags().Lookup("reindex")
	if f == nil || !strings.Contains(f.Usage, "Probe configured dimensions") || !strings.Contains(f.Usage, "incompatible or invalid") {
		t.Fatalf("maintenance help hides selective rebuild: %+v", f)
	}
}
