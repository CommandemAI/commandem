package memory

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"os"
	"reflect"
	"strings"
	"testing"
	"time"
)

func writeMemoryCompatibilityRows(t *testing.T, rows []Entry) {
	t.Helper()
	var body []byte
	for _, row := range rows {
		line, err := json.Marshal(row)
		if err != nil {
			t.Fatal(err)
		}
		body = append(append(body, line...), '\n')
	}
	if err := os.WriteFile(path(), body, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestMemoryEmbeddingCompatibilityAddBindsOnlyGeneratedVectors(t *testing.T) {
	embeddingAdmissionBaselineFixture(t)
	configured, err := CurrentEmbeddingSpace()
	if err != nil {
		t.Fatal(err)
	}
	forged, err := configured.WithDimensions(2)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_EMBED_MODEL", "")
	calls := 0
	embedFn = func(context.Context, string) ([]float32, error) { calls++; return []float32{1, 0}, nil }
	unbound, err := Add(Entry{ID: "unbound", Text: "synthetic lesson", Embedding: []float32{0, 1}, EmbeddingSpace: &forged})
	if err != nil || calls != 0 || unbound.EmbeddingSpace != nil || !reflect.DeepEqual(unbound.Embedding, []float32{0, 1}) {
		t.Fatalf("caller vector was stamped or lost: %+v calls=%d err=%v", unbound, calls, err)
	}
	t.Setenv("COMMANDEM_EMBED_MODEL", "fixture-a")
	generated, err := Add(Entry{ID: "generated", Text: "synthetic generated lesson", Embedding: []float32{0, 1}, EmbeddingSpace: &forged})
	if err != nil || calls != 1 || generated.EmbeddingSpace == nil || !generated.EmbeddingSpace.Compatible(forged) || !reflect.DeepEqual(generated.Embedding, []float32{1, 0}) {
		t.Fatalf("actual embedding did not bind provenance: %+v calls=%d err=%v", generated, calls, err)
	}
	stored, err := All()
	if err != nil || len(stored) != 2 || stored[0].EmbeddingSpace != nil || stored[1].EmbeddingSpace == nil {
		t.Fatalf("stored namespace roundtrip = %+v %v", stored, err)
	}
	raw, err := os.ReadFile(path())
	if err != nil || strings.Contains(string(raw), "unused.invalid") || strings.Contains(string(raw), "fixture-a") {
		t.Fatal("stored namespace retained raw endpoint or model name")
	}
}

func TestMemoryEmbeddingCompatibilityAddInvalidVectorsNeverLoseLesson(t *testing.T) {
	for _, configured := range []bool{false, true} {
		for _, tc := range []struct {
			name   string
			vector []float32
		}{
			{"zero", []float32{0, 0}},
			{"nan", []float32{float32(math.NaN()), 1}},
			{"infinity", []float32{float32(math.Inf(1)), 1}},
		} {
			t.Run(tc.name+map[bool]string{false: "_off", true: "_backend_invalid"}[configured], func(t *testing.T) {
				embeddingAdmissionBaselineFixture(t)
				if !configured {
					t.Setenv("COMMANDEM_EMBED_MODEL", "")
				}
				calls := 0
				embedFn = func(context.Context, string) ([]float32, error) { calls++; return tc.vector, nil }
				entry, err := Add(Entry{ID: "lesson", Text: "needle retained", Embedding: tc.vector})
				if err != nil || entry.Text != "needle retained" || len(entry.Embedding) != 0 || entry.EmbeddingSpace != nil || calls != map[bool]int{false: 0, true: 1}[configured] {
					t.Fatalf("invalid optional vector prevented lesson recording: %+v calls=%d err=%v", entry, calls, err)
				}
				rows, err := All()
				if err != nil || len(rows) != 1 || rows[0].ID != "lesson" || rows[0].EmbeddingSpace != nil || len(rows[0].Embedding) != 0 {
					t.Fatalf("invalid optional vector reached storage: %+v %v", rows, err)
				}
			})
		}
	}
}

func TestMemoryEmbeddingCompatibilityFallbackAdvicePreservesEntry(t *testing.T) {
	for _, reason := range []string{"unknown_embedding_namespace", "incompatible_embedding_namespace", "invalid_row_embedding"} {
		t.Run(reason, func(t *testing.T) {
			embeddingAdmissionBaselineFixture(t)
			row := embeddingAdmissionBaselineAdd(t, "entry", "needle")
			switch reason {
			case "unknown_embedding_namespace":
				row.EmbeddingSpace = nil
			case "incompatible_embedding_namespace":
				t.Setenv("COMMANDEM_EMBED_MODEL", "fixture-b")
				other, err := CurrentEmbeddingSpace()
				if err != nil {
					t.Fatal(err)
				}
				bound, err := other.WithDimensions(2)
				if err != nil {
					t.Fatal(err)
				}
				row.EmbeddingSpace = &bound
				t.Setenv("COMMANDEM_EMBED_MODEL", "fixture-a")
			case "invalid_row_embedding":
				row.Embedding = []float32{0, 0}
			}
			before, err := json.Marshal(row)
			if err != nil {
				t.Fatal(err)
			}
			rows, trace, err := searchPoolWithTrace("needle", []Entry{row}, 1)
			if err != nil || len(rows) != 1 || math.Abs(rows[0].Score-.16) > 1e-12 || trace.EffectiveRanker != "embedding" || trace.FallbackReason != reason || trace.RebuildCommand != "commandem recall --reindex" || trace.ModelRevision != "unknown" {
				t.Fatalf("admission fallback = %+v trace=%+v err=%v", rows, trace, err)
			}
			after, _ := json.Marshal(rows[0].Entry)
			if string(before) != string(after) {
				t.Fatal("retrieval changed the retained Entry to force fallback")
			}
			encoded, _ := json.Marshal(trace)
			if strings.Contains(string(encoded), "unused.invalid") || strings.Contains(string(encoded), "fixture-a") || strings.Contains(string(encoded), "fixture-b") {
				t.Fatal("trace retained raw embedding configuration")
			}
		})
	}
}

func TestMemoryEmbeddingCompatibilityValidUnrelatedVectorKeepsFloor(t *testing.T) {
	embeddingAdmissionBaselineFixture(t)
	row := embeddingAdmissionBaselineAdd(t, "entry", "needle")
	embedFn = func(context.Context, string) ([]float32, error) { return []float32{0, 1}, nil }
	rows, trace, err := searchPoolWithTrace("needle", []Entry{row}, 1)
	if err != nil || len(rows) != 0 || trace.EffectiveRanker != "embedding" || trace.FallbackReason != "" || trace.RebuildCommand != "" {
		t.Fatalf("valid unrelated vector became lexical fallback: %+v trace=%+v err=%v", rows, trace, err)
	}
}

func TestMemoryEmbeddingCompatibilityReindexRepairsOnlyInadmissibleRows(t *testing.T) {
	embeddingAdmissionBaselineFixture(t)
	current := embeddingAdmissionBaselineAdd(t, "current", "current")
	oldTime := time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)
	legacy := Entry{ID: "legacy", Text: "legacy", Embedding: []float32{0, 1}, CreatedAt: oldTime}
	invalid := Entry{ID: "invalid", Text: "invalid", Embedding: []float32{0, 0}, EmbeddingSpace: current.EmbeddingSpace, CreatedAt: oldTime}
	wrongDimension := Entry{ID: "wrong_dimension", Text: "wrong_dimension", Embedding: []float32{1, 0, 0}, EmbeddingSpace: current.EmbeddingSpace, CreatedAt: oldTime}
	t.Setenv("COMMANDEM_EMBED_MODEL", "fixture-b")
	mismatch := embeddingAdmissionBaselineAdd(t, "mismatch", "mismatch")
	t.Setenv("COMMANDEM_EMBED_MODEL", "fixture-a")
	failure := Entry{ID: "failure", Text: "failure", Embedding: []float32{0, 1}, CreatedAt: oldTime}
	input := []Entry{current, legacy, invalid, wrongDimension, mismatch, failure}
	writeMemoryCompatibilityRows(t, input)
	calls := 0
	embedFn = func(_ context.Context, text string) ([]float32, error) {
		calls++
		if text == "failure" {
			return nil, errors.New("PRIVATE_SYNTHETIC_BACKEND_ERROR")
		}
		return []float32{1, 0}, nil
	}
	n, err := Reindex(context.Background())
	rows, readErr := All()
	if err != nil || readErr != nil || n != 4 || calls != 5 || len(rows) != len(input) {
		t.Fatalf("reindex repaired=%d calls=%d rows=%+v err=%v readErr=%v", n, calls, rows, err, readErr)
	}
	for i := range rows {
		if rows[i].ID != input[i].ID {
			t.Fatal("reindex changed row order or identity")
		}
		if i == len(rows)-1 {
			if !reflect.DeepEqual(rows[i], failure) {
				t.Fatal("failed row evidence was changed")
			}
			continue
		}
		if rows[i].EmbeddingSpace == nil || !rows[i].EmbeddingSpace.Compatible(*current.EmbeddingSpace) || ValidateVector(rows[i].Embedding, 2) != nil {
			t.Fatalf("repaired row lacks usable configured namespace: %+v", rows[i])
		}
	}
	before, err := os.ReadFile(path())
	if err != nil {
		t.Fatal(err)
	}
	calls = 0
	n, err = Reindex(context.Background())
	after, readErr := os.ReadFile(path())
	if err != nil || readErr != nil || n != 0 || calls != 1 || string(before) != string(after) {
		t.Fatalf("healthy rows were rewritten/reembedded on retry: n=%d calls=%d err=%v readErr=%v", n, calls, err, readErr)
	}
}

func TestMemoryEmbeddingCompatibilitySemanticScopeBoostAndLimit(t *testing.T) {
	embeddingAdmissionBaselineFixture(t)
	for _, cfg := range []struct{ id, project string }{{"beta", "beta"}, {"alpha", "alpha"}, {"general", ""}, {"gamma", "gamma"}} {
		_, err := Add(Entry{ID: cfg.id, Project: cfg.project, Text: "synthetic topic", CreatedAt: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)})
		if err != nil {
			t.Fatal(err)
		}
	}
	rows, trace, err := SearchScopedWithTrace("needle", "alpha", ScopeFleet, map[string]bool{"beta": true}, 1)
	if err != nil || len(rows) != 1 || rows[0].ID != "alpha" || rows[0].Score != 1+sameProjectBoostAmount || trace.RebuildCommand != "" {
		t.Fatalf("compatible semantic fleet scope/boost/limit = %+v %+v %v", rows, trace, err)
	}
	rows, _, err = SearchScopedWithTrace("needle", "alpha", ScopeProjectGeneral, map[string]bool{"alpha": true}, 0)
	if err != nil || !reflect.DeepEqual(embeddingAdmissionBaselineIDs(rows), []string{"alpha", "general"}) {
		t.Fatalf("compatible semantic project+general scope = %+v %v", rows, err)
	}
}

func TestMemoryEmbeddingCompatibilityGraphAdvisesExplicitRebuild(t *testing.T) {
	embeddingAdmissionBaselineFixture(t)
	a := embeddingAdmissionBaselineAdd(t, "a", "first topic", "shared")
	b := embeddingAdmissionBaselineAdd(t, "b", "second topic", "shared")
	b.EmbeddingSpace = nil
	graph := BuildGraph([]Entry{a, b})
	if len(graph.Edges) != 1 || graph.Edges[0].Kind != "topic" || graph.RebuildCommand != "commandem recall --reindex" || !strings.Contains(graph.Text(), "commandem recall --reindex") {
		t.Fatalf("unbound graph fallback lacks explicit rebuild: %+v", graph)
	}
	if b.EmbeddingSpace != nil || !reflect.DeepEqual(b.Embedding, []float32{1, 0}) {
		t.Fatal("graph assigned a namespace or changed stored vector evidence")
	}
}

func TestMemoryEmbeddingCompatibilityExplicitRebuildRepairsSameConfigurationDimensions(t *testing.T) {
	embeddingAdmissionBaselineFixture(t)
	stored := embeddingAdmissionBaselineAdd(t, "entry", "needle")
	calls := 0
	embedFn = func(context.Context, string) ([]float32, error) {
		calls++
		return []float32{1, 0, 0}, nil
	}
	rows, trace, err := SearchScopedWithTrace("needle", "", ScopeFleet, nil, 0)
	if err != nil || len(rows) != 1 || math.Abs(rows[0].Score-.16) > 1e-12 || trace.FallbackReason != "incompatible_embedding_namespace" || trace.RebuildCommand != "commandem recall --reindex" {
		t.Fatalf("observed dimension mismatch was not explained: %+v %+v %v", rows, trace, err)
	}
	calls = 0
	if n, err := Reindex(context.Background()); err != nil || n != 0 || calls != 0 {
		t.Fatalf("incremental API lost its current-configuration no-op: n=%d calls=%d err=%v", n, calls, err)
	}
	n, err := Rebuild(context.Background())
	all, readErr := All()
	if err != nil || readErr != nil || n != 1 || calls != 2 || len(all) != 1 || all[0].EmbeddingSpace == nil || all[0].EmbeddingSpace.Dimensions != 3 || ValidateVector(all[0].Embedding, 3) != nil {
		t.Fatalf("explicit rebuild did not repair actual dimensions: n=%d calls=%d rows=%+v err=%v readErr=%v", n, calls, all, err, readErr)
	}
	if all[0].ID != stored.ID || all[0].Text != stored.Text || all[0].CreatedAt != stored.CreatedAt {
		t.Fatal("explicit rebuild changed lesson content or identity")
	}
	rows, trace, err = SearchScopedWithTrace("needle", "", ScopeFleet, nil, 1)
	if err != nil || len(rows) != 1 || rows[0].Score != 1 || trace.FallbackReason != "" || trace.RebuildCommand != "" {
		t.Fatalf("repaired vector did not restore compatible cosine: %+v %+v %v", rows, trace, err)
	}
}

func TestMemoryEmbeddingCompatibilitySelectiveRebuildRejectsInvalidProbeWithoutWrites(t *testing.T) {
	for _, tc := range []struct {
		name   string
		vector []float32
		err    error
	}{
		{"zero", []float32{0, 0}, nil},
		{"nan", []float32{float32(math.NaN()), 0}, nil},
		{"infinity", []float32{float32(math.Inf(1)), 0}, nil},
		{"backend_failure", nil, errors.New("PRIVATE_SYNTHETIC_BACKEND_ERROR")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			embeddingAdmissionBaselineFixture(t)
			embeddingAdmissionBaselineAdd(t, "entry", "needle")
			before, err := os.ReadFile(path())
			if err != nil {
				t.Fatal(err)
			}
			seen := []string{}
			embedFn = func(_ context.Context, text string) ([]float32, error) {
				seen = append(seen, text)
				return tc.vector, tc.err
			}
			n, err := Rebuild(context.Background())
			after, readErr := os.ReadFile(path())
			if err == nil || readErr != nil || n != 0 || !reflect.DeepEqual(seen, []string{"commandem embedding dimension probe v1"}) || string(before) != string(after) || strings.Contains(err.Error(), "PRIVATE") {
				t.Fatalf("invalid probe changed evidence or reached a lesson: n=%d calls=%q err=%v readErr=%v", n, seen, err, readErr)
			}
		})
	}
}

func TestMemoryEmbeddingCompatibilitySelectiveRebuildValidatesRowsAgainstProbe(t *testing.T) {
	embeddingAdmissionBaselineFixture(t)
	legacy := Entry{ID: "legacy", Text: "needle", Embedding: []float32{0, 1}, CreatedAt: time.Date(2000, 1, 1, 0, 0, 0, 0, time.UTC)}
	writeMemoryCompatibilityRows(t, []Entry{legacy})
	before, err := os.ReadFile(path())
	if err != nil {
		t.Fatal(err)
	}
	seen := []string{}
	embedFn = func(_ context.Context, text string) ([]float32, error) {
		seen = append(seen, text)
		if text == "commandem embedding dimension probe v1" {
			return []float32{1, 0}, nil
		}
		return []float32{1, 0, 0}, nil
	}
	n, err := Rebuild(context.Background())
	after, readErr := os.ReadFile(path())
	if err != nil || readErr != nil || n != 0 || !reflect.DeepEqual(seen, []string{"commandem embedding dimension probe v1", "needle"}) || string(before) != string(after) {
		t.Fatalf("row with dimensions different from probe was accepted: n=%d calls=%q err=%v readErr=%v", n, seen, err, readErr)
	}
}

func TestMemoryEmbeddingCompatibilitySelectiveRebuildRepairsOnlyNeededRows(t *testing.T) {
	embeddingAdmissionBaselineFixture(t)
	current := embeddingAdmissionBaselineAdd(t, "current", "current must not be embedded")
	legacy := Entry{ID: "legacy", Text: "legacy", Embedding: []float32{0, 1}, CreatedAt: current.CreatedAt}
	invalid := Entry{ID: "invalid", Text: "invalid", Embedding: []float32{0, 0}, EmbeddingSpace: current.EmbeddingSpace, CreatedAt: current.CreatedAt}
	writeMemoryCompatibilityRows(t, []Entry{current, legacy, invalid})
	seen := []string{}
	embedFn = func(_ context.Context, text string) ([]float32, error) {
		seen = append(seen, text)
		return []float32{1, 0}, nil
	}
	n, err := Rebuild(context.Background())
	rows, readErr := All()
	if err != nil || readErr != nil || n != 2 || !reflect.DeepEqual(seen, []string{"commandem embedding dimension probe v1", "legacy", "invalid"}) || len(rows) != 3 || !reflect.DeepEqual(rows[0], current) {
		t.Fatalf("selective rebuild touched compatible evidence: n=%d calls=%q rows=%+v err=%v readErr=%v", n, seen, rows, err, readErr)
	}
	for _, row := range rows[1:] {
		if row.EmbeddingSpace == nil || !row.EmbeddingSpace.Compatible(*current.EmbeddingSpace) || ValidateVector(row.Embedding, 2) != nil {
			t.Fatalf("needed row was not repaired: %+v", row)
		}
	}
}

func TestMemoryEmbeddingCompatibilityExplicitRebuildRetainsFailedRows(t *testing.T) {
	embeddingAdmissionBaselineFixture(t)
	a := embeddingAdmissionBaselineAdd(t, "a", "first")
	b := embeddingAdmissionBaselineAdd(t, "b", "failed")
	embedFn = func(_ context.Context, text string) ([]float32, error) {
		if text == "failed" {
			return nil, errors.New("PRIVATE_SYNTHETIC_FAILURE")
		}
		return []float32{0, 1, 0}, nil
	}
	n, err := Rebuild(context.Background())
	rows, readErr := All()
	if err != nil || readErr != nil || n != 1 || len(rows) != 2 || rows[0].ID != a.ID || rows[0].Text != a.Text || !reflect.DeepEqual(rows[1], b) {
		t.Fatalf("best-effort rebuild lost a failed lesson: n=%d rows=%+v err=%v readErr=%v", n, rows, err, readErr)
	}
}
