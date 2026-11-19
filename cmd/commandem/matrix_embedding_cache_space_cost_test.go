package main

import (
	"bytes"
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/memory"
)

// Optional bounded synthetic observation, not a throughput benchmark or a
// latency acceptance threshold. Run in an owned bounded child process.
func TestMatrixEmbeddingCacheSpaceSyntheticAllHitCost(t *testing.T) {
	if os.Getenv("COMMANDEM_MATRIX_EMBEDDING_CACHE_COST") != "1" {
		t.Skip("opt-in synthetic 1MiB all-hit cache metadata cost; COMMANDEM_MATRIX_EMBEDDING_CACHE_COST=1")
	}
	f := newMatrixEmbeddingSpaceBaseline(t)
	const helperBytes = 1 << 20
	if helperBytes > memory.MaxEmbeddingHelperBytes {
		t.Fatal("INVALID_FIXTURE: helper exceeds supported identity cap")
	}
	body, err := os.ReadFile(f.helper)
	if err != nil {
		t.Fatal(err)
	}
	if len(body)+2 > helperBytes {
		t.Fatal("INVALID_FIXTURE: helper body too large for exact padding")
	}
	body = append(body, '#')
	body = append(body, bytes.Repeat([]byte{'x'}, helperBytes-len(body)-1)...)
	body = append(body, '\n')
	if len(body) != helperBytes {
		t.Fatal("INVALID_FIXTURE: helper padding arithmetic")
	}
	if err := os.WriteFile(f.helper, body, 0o700); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(f.helper); err != nil || st.Size() != helperBytes {
		t.Fatalf("INVALID_FIXTURE: padded size err=%v", err)
	}
	data := matrixEmbeddingSpaceIntegrationData()
	start := time.Now()
	first := matrixEmbeddingSpaceIntegrationBuild(data)
	seedUS := time.Since(start).Microseconds()
	matrixEmbeddingSpaceIntegrationAssertHealthy(t, first, 3, 0)
	if f.calls(t) != 3 {
		t.Fatalf("INVALID_FIXTURE: seed helper calls=%d, want3", f.calls(t))
	}
	snapshot := f.space(t)
	if err := os.WriteFile(f.counter, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	type row struct {
		Iteration            int   `json:"iteration"`
		MetadataResolutionUS int64 `json:"metadata_resolution_us"`
		AllHitGraphUS        int64 `json:"all_hit_graph_us"`
	}
	rows := make([]row, 0, 5)
	for i := 0; i < 5; i++ {
		start = time.Now()
		current, err := memory.CurrentEmbeddingSpace()
		metadataUS := time.Since(start).Microseconds()
		if err != nil || !snapshot.SameConfiguration(current) || current.Dimensions != 0 {
			t.Fatalf("INVALID_FIXTURE: metadata resolution differs err=%v", err)
		}
		start = time.Now()
		got := matrixEmbeddingSpaceIntegrationBuild(data)
		graphUS := time.Since(start).Microseconds()
		matrixEmbeddingSpaceIntegrationAssertHealthy(t, got, 0, 3)
		if f.calls(t) != 0 {
			t.Fatalf("all-hit observation executed helper: calls=%d", f.calls(t))
		}
		rows = append(rows, row{i + 1, metadataUS, graphUS})
	}
	payload := struct {
		HelperBytes          int    `json:"helper_bytes"`
		Nodes                int    `json:"nodes"`
		SeedUS               int64  `json:"seed_us"`
		HelperCallsAfterSeed int    `json:"helper_calls_after_seed"`
		Observations         []row  `json:"observations"`
		Scope                string `json:"scope"`
	}{helperBytes, 3, seedUS, f.calls(t), rows, "warm-cache synthetic; metadata admission includes bounded helper read/hash; graph includes metadata and cache/graph I/O; no constant-I/O or general latency claim"}
	encoded, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	t.Log(string(encoded))
}
