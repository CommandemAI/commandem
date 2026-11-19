package main

import (
	"bytes"
	"crypto/sha256"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/sessiongraph"
)

// Existing-API controls: no production seam, provider, model asset, or native
// build. The executable is a synthetic stdin -> JSON-array shell helper.
func TestMatrixEmbeddingCacheSpaceBaselineModeChange(t *testing.T) {
	f := newMatrixEmbeddingSpaceBaseline(t)
	initialSpace := f.space(t)
	f.assertInitial(t, f.build(t))
	t.Setenv("POLARIS_EMBED_NL", "contextual")
	changedSpace := f.space(t)
	if initialSpace.SameConfiguration(changedSpace) {
		t.Fatal("INVALID_FIXTURE: requested mode did not change configured space")
	}
	second := f.build(t)
	callsAfterSecond := f.calls(t)
	// A fresh cache exercises the changed helper mode even when unchanged source
	// returned the stale cache above. Thus missing execution is not mistaken for
	// an invalid helper fixture or an unsupported changed-mode behavior.
	fresh := f.freshBuild(t)
	f.assertFreshOrthogonal(t, fresh, callsAfterSecond)
	f.assertChanged(t, second, callsAfterSecond, "MODE_CHANGE_REUSED_OLD_SPACE")
}

func TestMatrixEmbeddingCacheSpaceBaselineHelperReplacement(t *testing.T) {
	f := newMatrixEmbeddingSpaceBaseline(t)
	initialSpace := f.space(t)
	original, err := os.ReadFile(f.helper)
	if err != nil {
		t.Fatal(err)
	}
	f.assertInitial(t, f.build(t))
	f.writeHelper(t, true)
	replacement, err := os.ReadFile(f.helper)
	if err != nil {
		t.Fatal(err)
	}
	if sha256.Sum256(original) == sha256.Sum256(replacement) {
		t.Fatal("INVALID_FIXTURE: helper replacement did not change bytes")
	}
	changedSpace := f.space(t)
	if initialSpace.SameConfiguration(changedSpace) {
		t.Fatal("INVALID_FIXTURE: helper replacement did not change configured space")
	}
	second := f.build(t)
	callsAfterSecond := f.calls(t)
	fresh := f.freshBuild(t)
	f.assertFreshOrthogonal(t, fresh, callsAfterSecond)
	f.assertChanged(t, second, callsAfterSecond, "HELPER_REPLACEMENT_REUSED_OLD_SPACE")
}

func TestMatrixEmbeddingCacheSpaceBaselineUnchangedReuse(t *testing.T) {
	f := newMatrixEmbeddingSpaceBaseline(t)
	initialSpace := f.space(t)
	first := f.build(t)
	f.assertInitial(t, first)
	path := filepath.Join(f.state, "session_graph_embeddings.json")
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	second := f.build(t)
	if !initialSpace.SameConfiguration(f.space(t)) {
		t.Fatal("INVALID_FIXTURE: unchanged control changed space")
	}
	if f.calls(t) != 2 {
		t.Fatalf("unchanged configuration did not reuse both summaries: calls=%d", f.calls(t))
	}
	if second.Stats.EmbeddingHits != 2 || second.Stats.EmbeddingMisses != 0 {
		t.Fatalf("unchanged cache stats: %+v", second.Stats)
	}
	if !matrixEmbeddingBaselineHasSimilar(second) {
		t.Fatal("unchanged cached pair lost its known cosine edge")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("all-hit build rewrote the cache")
	}
}

type matrixEmbeddingSpaceBaseline struct{ root, state, helper, counter string }

func newMatrixEmbeddingSpaceBaseline(t *testing.T) *matrixEmbeddingSpaceBaseline {
	t.Helper()
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		t.Skip("synthetic helper identity control supported on Darwin/Linux only; no other-platform runtime certification")
	}
	root := t.TempDir()
	f := &matrixEmbeddingSpaceBaseline{root: root, state: filepath.Join(root, "support"), helper: filepath.Join(root, "synthetic-embed"), counter: filepath.Join(root, "calls")}
	if err := os.WriteFile(f.counter, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for key, value := range map[string]string{
		"HOME": root, "COMMANDEM_HOME": f.state, "COMMANDEM_SUPPORT_DIR": f.state, "POLARIS_HOME": "",
		"COMMANDEM_EMBED_MODEL": "apple", "POLARIS_EMBED_MODEL": "", "COMMANDEM_EMBED_HELPER": f.helper,
		"COMMANDEM_EMBED_URL": "", "COMMANDEM_LOCAL_LLM_URL": "", "COMMANDEM_EMBED_KEY": "", "COMMANDEM_LOCAL_LLM_KEY": "",
		"POLARIS_EMBED_NL": "", "MATRIX_SYNTHETIC_CALLS": f.counter,
	} {
		t.Setenv(key, value)
	}
	f.writeHelper(t, false)
	if !memory.EmbedAvailable() {
		t.Fatal("INVALID_FIXTURE: explicit synthetic helper unavailable")
	}
	return f
}

func (f *matrixEmbeddingSpaceBaseline) writeHelper(t *testing.T, forceOrthogonal bool) {
	t.Helper()
	condition := `[ "${POLARIS_EMBED_NL-}" = "contextual" ]`
	if forceOrthogonal {
		condition = `true`
	}
	script := "#!/bin/sh\nset -eu\ntext=$(/bin/cat)\nprintf 'call\\n' >> \"$MATRIX_SYNTHETIC_CALLS\"\nif " + condition + "; then\n case \"$text\" in\n  cache-a*) printf '[1,0]\\n' ;;\n  cache-b*) printf '[0,1]\\n' ;;\n  *) exit 23 ;;\n esac\nelse\n case \"$text\" in cache-a*|cache-b*) printf '[1,0]\\n' ;; *) exit 23 ;; esac\nfi\n"
	if err := os.WriteFile(f.helper, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
}

func (f *matrixEmbeddingSpaceBaseline) space(t *testing.T) memory.EmbeddingSpace {
	t.Helper()
	s, err := memory.CurrentEmbeddingSpace()
	if err != nil {
		t.Fatalf("INVALID_FIXTURE: configured metadata unavailable: %v", err)
	}
	return s
}

func (f *matrixEmbeddingSpaceBaseline) build(t *testing.T) sessiongraph.Graph {
	t.Helper()
	g := buildSessionGraph("SyntheticSpace", []sessiongraph.SessionData{
		{ID: "synthetic-a", Source: "claude", Summary: "cache-a parser tree rendering boundary"},
		{ID: "synthetic-b", Source: "codex", Summary: "cache-b scheduler graph runtime outcome"},
	}, nil, &sessiongraph.BuildStats{}, 0, 0)
	if len(g.Nodes) != 2 || g.Scorer == nil || g.Scorer.CosinePairs != 1 || g.Scorer.LexicalPairs != 0 || g.Scorer.UsableEmbeddings != 2 || len(g.Scorer.ItemFailureCauses) != 0 || len(g.Scorer.PairFallbackCauses) != 0 {
		t.Fatalf("INVALID_FIXTURE: graph did not score both valid synthetic vectors with cosine: nodes=%d scorer=%+v", len(g.Nodes), g.Scorer)
	}
	return g
}

func (f *matrixEmbeddingSpaceBaseline) freshBuild(t *testing.T) sessiongraph.Graph {
	t.Helper()
	// Only the cache location changes. Helper, mode, summaries and model remain
	// exactly the same as in the second ordinary graph build.
	fresh := filepath.Join(f.root, "fresh-support")
	t.Setenv("COMMANDEM_HOME", fresh)
	t.Setenv("COMMANDEM_SUPPORT_DIR", fresh)
	return f.build(t)
}

func (f *matrixEmbeddingSpaceBaseline) calls(t *testing.T) int {
	t.Helper()
	data, err := os.ReadFile(f.counter)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(data) == 0 {
		return 0
	}
	for _, line := range lines {
		if line != "call" {
			t.Fatal("INVALID_FIXTURE: unexpected private helper counter row")
		}
	}
	return len(lines)
}

func (f *matrixEmbeddingSpaceBaseline) assertInitial(t *testing.T, g sessiongraph.Graph) {
	t.Helper()
	if f.calls(t) != 2 || g.Stats.EmbeddingMisses != 2 || g.Stats.EmbeddingHits != 0 || !matrixEmbeddingBaselineHasSimilar(g) {
		t.Fatalf("INVALID_FIXTURE: initial helper delivery/cache/cosine edge: calls=%d stats=%+v edges=%+v", f.calls(t), g.Stats, g.Edges)
	}
}

func (f *matrixEmbeddingSpaceBaseline) assertFreshOrthogonal(t *testing.T, g sessiongraph.Graph, before int) {
	t.Helper()
	if f.calls(t)-before != 2 || g.Stats.EmbeddingMisses != 2 || g.Stats.EmbeddingHits != 0 || matrixEmbeddingBaselineHasSimilar(g) {
		t.Fatalf("INVALID_FIXTURE: changed helper mode/bytes not delivered via fresh-cache control: delta=%d stats=%+v edges=%+v", f.calls(t)-before, g.Stats, g.Edges)
	}
}

func (f *matrixEmbeddingSpaceBaseline) assertChanged(t *testing.T, g sessiongraph.Graph, calls int, reason string) {
	t.Helper()
	if calls != 4 {
		t.Errorf("%s: helper calls=%d, want four (two fresh summaries after changed space)", reason, calls)
	}
	if g.Stats.EmbeddingMisses != 2 || g.Stats.EmbeddingHits != 0 {
		t.Errorf("%s: changed-space cache stats=%+v, want two misses and zero hits", reason, g.Stats)
	}
	if matrixEmbeddingBaselineHasSimilar(g) {
		t.Errorf("%s: changed-space graph retained obsolete identical-vector cosine edge", reason)
	}
}

func matrixEmbeddingBaselineHasSimilar(g sessiongraph.Graph) bool {
	for _, edge := range g.Edges {
		if edge.Kind == "similar" {
			return true
		}
	}
	return false
}
