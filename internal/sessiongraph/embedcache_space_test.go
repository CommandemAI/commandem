package sessiongraph

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/memory"
)

func matrixCacheSpaceFixture() memory.EmbeddingSpace {
	return memory.EmbeddingSpace{SchemaVersion: 1, Backend: "remote", ModelHash: "sha256:" + strings.Repeat("a", 64), EndpointHash: "sha256:" + strings.Repeat("b", 64), ModelRevision: "unknown"}
}
func matrixCacheBound(t *testing.T, space memory.EmbeddingSpace, n int) memory.EmbeddingSpace {
	t.Helper()
	bound, err := space.WithDimensions(n)
	if err != nil {
		t.Fatal(err)
	}
	return bound
}
func matrixCacheOnlyKey(t *testing.T, c *EmbeddingCache) string {
	t.Helper()
	if len(c.Entries) != 1 {
		t.Fatalf("entries=%d", len(c.Entries))
	}
	for key := range c.Entries {
		return key
	}
	t.Fatal("no key")
	return ""
}

func TestEmbeddingCacheExplicitSpaceReusesBoundRowAcrossReload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vectors.json")
	space := matrixCacheSpaceFixture()
	calls := 0
	fn := func(string) ([]float32, memory.EmbeddingSpace, error) {
		calls++
		return []float32{1, 2}, matrixCacheBound(t, space, 2), nil
	}
	c := LoadEmbeddingCacheForSpace(path, space)
	first, err := c.EmbedWithSpace("same", fn)
	if err != nil {
		t.Fatal(err)
	}
	first[0] = 99
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	c = LoadEmbeddingCacheForSpace(path, space)
	got, err := c.EmbedWithSpace("same", fn)
	if err != nil || !reflect.DeepEqual(got, []float32{1, 2}) || calls != 1 || c.Hits != 1 || c.Misses != 0 || c.Observation().NamespaceState != "compatible" {
		t.Fatalf("got=%v err=%v calls=%d cache=%+v", got, err, calls, c.Observation())
	}
	got[0] = 88
	again, err := c.EmbedWithSpace("same", fn)
	if err != nil || again[0] != 1 {
		t.Fatalf("hit alias: %v %v", again, err)
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("hit-only rewrote cache: %v", err)
	}
}

func TestEmbeddingCacheExplicitSpaceInvalidatesKnownConfiguredChanges(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*memory.EmbeddingSpace)
	}{
		{"model", func(s *memory.EmbeddingSpace) { s.ModelHash = "sha256:" + strings.Repeat("c", 64) }},
		{"endpoint", func(s *memory.EmbeddingSpace) { s.EndpointHash = "sha256:" + strings.Repeat("d", 64) }},
		{"helper", func(s *memory.EmbeddingSpace) { s.HelperHash = "sha256:" + strings.Repeat("e", 64) }},
		{"mode", func(s *memory.EmbeddingSpace) { s.Mode = "contextual-preferred-sentence-fallback-v1" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "vectors.json")
			old := matrixCacheSpaceFixture()
			if tc.name == "helper" || tc.name == "mode" {
				old.Backend = "apple"
				old.EndpointHash = ""
				old.HelperHash = "sha256:" + strings.Repeat("f", 64)
				old.Mode = "sentence-preferred-contextual-fallback-v1"
			}
			c := LoadEmbeddingCacheForSpace(path, old)
			if _, err := c.EmbedWithSpace("same", func(string) ([]float32, memory.EmbeddingSpace, error) {
				return []float32{1, 0}, matrixCacheBound(t, old, 2), nil
			}); err != nil {
				t.Fatal(err)
			}
			if err := c.Save(); err != nil {
				t.Fatal(err)
			}
			changed := old
			tc.edit(&changed)
			calls := 0
			c = LoadEmbeddingCacheForSpace(path, changed)
			got, err := c.EmbedWithSpace("same", func(string) ([]float32, memory.EmbeddingSpace, error) {
				calls++
				return []float32{0, 1}, matrixCacheBound(t, changed, 2), nil
			})
			if err != nil || calls != 1 || c.Hits != 0 || !reflect.DeepEqual(got, []float32{0, 1}) || c.Observation().NamespaceState != "configured_space_changed" {
				t.Fatalf("got=%v err=%v calls=%d observation=%+v", got, err, calls, c.Observation())
			}
		})
	}
}

func TestEmbeddingCacheExplicitSpaceLegacyUnknownMiss(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vectors.json")
	legacy := LoadEmbeddingCache(path, "old")
	_, err := legacy.Embed("same", func(string) ([]float32, error) { return []float32{1, 0}, nil })
	if err != nil {
		t.Fatal(err)
	}
	if err := legacy.Save(); err != nil {
		t.Fatal(err)
	}
	space := matrixCacheSpaceFixture()
	c := LoadEmbeddingCacheForSpace(path, space)
	calls := 0
	if _, err := c.EmbedWithSpace("same", func(string) ([]float32, memory.EmbeddingSpace, error) {
		calls++
		return []float32{0, 1}, matrixCacheBound(t, space, 2), nil
	}); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || c.Hits != 0 || c.Observation().NamespaceState != "legacy_unknown_space" {
		t.Fatalf("calls=%d observation=%+v", calls, c.Observation())
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var disk embeddingSpaceDisk
	if err := json.Unmarshal(b, &disk); err != nil {
		t.Fatal(err)
	}
	if disk.SchemaVersion != 2 || disk.ConfiguredSpace == nil || disk.ConfiguredSpace.Dimensions != 0 || len(disk.Entries) != 1 {
		t.Fatalf("invalid v2 disk: %+v", disk)
	}
}

func TestEmbeddingCacheExplicitSpaceRejectsMalformedRowsWithoutBackendRetry(t *testing.T) {
	for _, name := range []string{"empty", "zero", "nan", "inf", "wrong_dimension", "oversized", "no_space", "other_space", "unbound_dimension"} {
		t.Run(name, func(t *testing.T) {
			space := matrixCacheSpaceFixture()
			c := LoadEmbeddingCacheForSpace(filepath.Join(t.TempDir(), "vectors.json"), space)
			_, err := c.EmbedWithSpace("same", func(string) ([]float32, memory.EmbeddingSpace, error) {
				return []float32{1, 2}, matrixCacheBound(t, space, 2), nil
			})
			if err != nil {
				t.Fatal(err)
			}
			key := matrixCacheOnlyKey(t, c)
			row := c.Entries[key]
			switch name {
			case "empty":
				row.Vector = nil
			case "zero":
				row.Vector = []float32{0, 0}
			case "nan":
				row.Vector = []float32{float32(math.NaN()), 1}
			case "inf":
				row.Vector = []float32{float32(math.Inf(1)), 1}
			case "wrong_dimension":
				row.Vector = []float32{1}
			case "oversized":
				row.Vector = make([]float32, memory.MaxEmbeddingDimensions+1)
				row.Vector[0] = 1
			case "no_space":
				row.Space = nil
			case "other_space":
				bound := *row.Space
				bound.ModelHash = "sha256:" + strings.Repeat("c", 64)
				row.Space = &bound
			case "unbound_dimension":
				bound := *row.Space
				bound.Dimensions = 0
				row.Space = &bound
			}
			c.Entries[key] = row
			calls := 0
			got, err := c.EmbedWithSpace("same", func(string) ([]float32, memory.EmbeddingSpace, error) {
				calls++
				return nil, memory.EmbeddingSpace{}, nil
			})
			if !errors.Is(err, ErrCachedEmbeddingInvalid) || got != nil || calls != 0 || c.Hits != 0 || c.Misses != 1 || c.Observation().Refusals != 1 {
				t.Fatalf("got=%v err=%v calls=%d observation=%+v", got, err, calls, c.Observation())
			}
		})
	}
}

func TestEmbeddingCacheExplicitSpaceRejectsPersistedMalformedRows(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vectors.json")
	space := matrixCacheSpaceFixture()
	c := LoadEmbeddingCacheForSpace(path, space)
	_, err := c.EmbedWithSpace("same", func(string) ([]float32, memory.EmbeddingSpace, error) {
		return []float32{1, 2}, matrixCacheBound(t, space, 2), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	key := matrixCacheOnlyKey(t, c)
	row := c.Entries[key]
	row.Vector = []float32{1}
	c.Entries[key] = row
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	c = LoadEmbeddingCacheForSpace(path, space)
	calls := 0
	_, err = c.EmbedWithSpace("same", func(string) ([]float32, memory.EmbeddingSpace, error) {
		calls++
		return nil, memory.EmbeddingSpace{}, nil
	})
	if !errors.Is(err, ErrCachedEmbeddingInvalid) || calls != 0 || c.Observation().LastRefusal != "cached_vector_invalid" {
		t.Fatalf("err=%v calls=%d observation=%+v", err, calls, c.Observation())
	}
}

func TestEmbeddingCacheExplicitSpaceRefusesUnboundOrChangedGeneration(t *testing.T) {
	for _, name := range []string{"backend", "changed_space", "unbound", "wrong_dimension", "oversized", "empty", "zero", "nan", "inf"} {
		t.Run(name, func(t *testing.T) {
			space := matrixCacheSpaceFixture()
			c := LoadEmbeddingCacheForSpace(filepath.Join(t.TempDir(), "vectors.json"), space)
			calls := 0
			_, err := c.EmbedWithSpace("same", func(string) ([]float32, memory.EmbeddingSpace, error) {
				calls++
				v := []float32{1, 2}
				bound := matrixCacheBound(t, space, 2)
				switch name {
				case "backend":
					return nil, memory.EmbeddingSpace{}, errors.New("PRIVATE_BACKEND_CANARY")
				case "changed_space":
					bound.ModelHash = "sha256:" + strings.Repeat("c", 64)
				case "unbound":
					bound.Dimensions = 0
				case "wrong_dimension":
					v = []float32{1}
				case "oversized":
					v = make([]float32, memory.MaxEmbeddingDimensions+1)
					v[0] = 1
				case "empty":
					v = nil
				case "zero":
					v = []float32{0, 0}
				case "nan":
					v = []float32{float32(math.NaN()), 1}
				case "inf":
					v = []float32{float32(math.Inf(1)), 1}
				}
				return v, bound, nil
			})
			if err == nil || strings.Contains(err.Error(), "PRIVATE") || calls != 1 || len(c.Entries) != 0 || c.Hits != 0 || c.Misses != 0 || c.Observation().Refusals != 1 {
				t.Fatalf("err=%v calls=%d observation=%+v", err, calls, c.Observation())
			}
		})
	}
}

func TestEmbeddingCacheExplicitSpaceDoesNotChooseGlobalDimension(t *testing.T) {
	space := matrixCacheSpaceFixture()
	c := LoadEmbeddingCacheForSpace(filepath.Join(t.TempDir(), "vectors.json"), space)
	for i, v := range [][]float32{{1, 0}, {1, 0, 0}} {
		text := []string{"two", "three"}[i]
		if _, err := c.EmbedWithSpace(text, func(string) ([]float32, memory.EmbeddingSpace, error) {
			return v, matrixCacheBound(t, space, len(v)), nil
		}); err != nil {
			t.Fatal(err)
		}
	}
	for _, text := range []string{"two", "three"} {
		if _, err := c.EmbedWithSpace(text, nil); err != nil {
			t.Fatal(err)
		}
	}
	if c.Hits != 2 || c.Misses != 2 || c.configuredSpace.Dimensions != 0 {
		t.Fatalf("hits=%d misses=%d space=%+v", c.Hits, c.Misses, c.configuredSpace)
	}
}

func TestEmbeddingCacheExplicitSpaceRejectsUnknownAndNonzeroConfiguration(t *testing.T) {
	for _, name := range []string{"unknown", "bound"} {
		t.Run(name, func(t *testing.T) {
			space := matrixCacheSpaceFixture()
			if name == "unknown" {
				space = memory.EmbeddingSpace{}
			} else {
				space = matrixCacheBound(t, space, 2)
			}
			c := LoadEmbeddingCacheForSpace(filepath.Join(t.TempDir(), "vectors.json"), space)
			calls := 0
			_, err := c.EmbedWithSpace("same", func(string) ([]float32, memory.EmbeddingSpace, error) {
				calls++
				return nil, memory.EmbeddingSpace{}, nil
			})
			if !errors.Is(err, ErrEmbeddingCacheSpaceUnavailable) || calls != 0 || c.Observation().NamespaceState != "configured_space_unavailable" {
				t.Fatalf("err=%v calls=%d observation=%+v", err, calls, c.Observation())
			}
		})
	}
}

func TestEmbeddingCacheExplicitObservationContainsOnlyClosedValues(t *testing.T) {
	space := matrixCacheSpaceFixture()
	c := LoadEmbeddingCacheForSpace(filepath.Join(t.TempDir(), "vectors.json"), space)
	_, _ = c.EmbedWithSpace("PRIVATE_TEXT_CANARY", func(string) ([]float32, memory.EmbeddingSpace, error) {
		return nil, memory.EmbeddingSpace{}, errors.New("PRIVATE_BACKEND_CANARY")
	})
	b, err := json.Marshal(c.Observation())
	if err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"PRIVATE", "sha256:", "model_hash", "endpoint_hash", "helper_hash", "configured-space-v2:"} {
		if bytes.Contains(b, []byte(bad)) {
			t.Fatalf("unexpected diagnostic metadata: %s", b)
		}
	}
	if c.Observation().SchemaVersion != 1 || c.Observation().LastRefusal != "backend_failed" {
		t.Fatalf("observation=%+v", c.Observation())
	}
}

func TestEmbeddingCacheExplicitSnapshotNotRecheckedOnHit(t *testing.T) {
	configured := matrixCacheSpaceFixture()
	snapshot := configured
	c := LoadEmbeddingCacheForSpace(filepath.Join(t.TempDir(), "vectors.json"), configured)
	_, err := c.EmbedWithSpace("same", func(string) ([]float32, memory.EmbeddingSpace, error) {
		return []float32{1, 0}, matrixCacheBound(t, snapshot, 2), nil
	})
	if err != nil {
		t.Fatal(err)
	}
	configured.ModelHash = "sha256:" + strings.Repeat("c", 64)
	if _, err := c.EmbedWithSpace("same", nil); err != nil || c.Hits != 1 {
		t.Fatalf("snapshot hit err=%v hits=%d", err, c.Hits)
	}
}

func TestEmbeddingCacheExplicitHeaderAdmission(t *testing.T) {
	for _, name := range []string{"future_schema", "future_schema_missing_space", "absent_space", "bound_header", "malformed_json", "absent_entries"} {
		t.Run(name, func(t *testing.T) {
			space := matrixCacheSpaceFixture()
			path := filepath.Join(t.TempDir(), "vectors.json")
			header := space
			disk := embeddingSpaceDisk{SchemaVersion: 2, ConfiguredSpace: &header, Entries: map[string]embeddingEntry{}}
			want := "cache_read_failed"
			switch name {
			case "future_schema":
				disk.SchemaVersion = 3
				want = "cache_format_changed"
			case "future_schema_missing_space":
				disk.SchemaVersion = 3
				disk.ConfiguredSpace = nil
				want = "cache_format_changed"
			case "absent_space":
				disk.ConfiguredSpace = nil
			case "bound_header":
				header.Dimensions = 2
				want = "configured_space_changed"
			case "absent_entries":
				disk.Entries = nil
			}
			b, err := json.Marshal(disk)
			if err != nil {
				t.Fatal(err)
			}
			if name == "malformed_json" {
				b = []byte("{bad-json")
			}
			if err := os.WriteFile(path, b, 0o600); err != nil {
				t.Fatal(err)
			}
			c := LoadEmbeddingCacheForSpace(path, space)
			if c.Observation().NamespaceState != want || len(c.Entries) != 0 {
				t.Fatalf("observation=%+v", c.Observation())
			}
			after, err := os.ReadFile(path)
			if err != nil || !bytes.Equal(b, after) {
				t.Fatalf("load modified refused header: %v", err)
			}
		})
	}
}

func TestEmbeddingCacheExplicitForgedMatchingDiskCannotAdmitUnknownConfiguration(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vectors.json")
	forged := matrixCacheSpaceFixture()
	forged.ModelRevision = "forged"
	disk := embeddingSpaceDisk{SchemaVersion: 2, ConfiguredSpace: &forged, Entries: map[string]embeddingEntry{}}
	b, err := json.Marshal(disk)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	c := LoadEmbeddingCacheForSpace(path, forged)
	calls := 0
	_, err = c.EmbedWithSpace("same", func(string) ([]float32, memory.EmbeddingSpace, error) { calls++; return []float32{1, 0}, forged, nil })
	if !errors.Is(err, ErrEmbeddingCacheSpaceUnavailable) || calls != 0 || c.Observation().NamespaceState != "configured_space_unavailable" || len(c.Entries) != 0 {
		t.Fatalf("err=%v calls=%d observation=%+v", err, calls, c.Observation())
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(b, after) {
		t.Fatalf("invalid configuration mutated disk: %v", err)
	}
}

func TestEmbeddingCacheExplicitDiskDoesNotEnterLegacyEmptyNamespace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vectors.json")
	space := matrixCacheSpaceFixture()
	c := LoadEmbeddingCacheForSpace(path, space)
	if _, err := c.EmbedWithSpace("same", func(string) ([]float32, memory.EmbeddingSpace, error) {
		return []float32{1, 0}, matrixCacheBound(t, space, 2), nil
	}); err != nil {
		t.Fatal(err)
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	legacy := LoadEmbeddingCache(path, "")
	if len(legacy.Entries) != 0 {
		t.Fatalf("legacy loader admitted explicit-space entries: %d", len(legacy.Entries))
	}
	calls := 0
	got, err := legacy.Embed("same", func(string) ([]float32, error) { calls++; return []float32{0, 1}, nil })
	if err != nil || calls != 1 || legacy.Hits != 0 || !reflect.DeepEqual(got, []float32{0, 1}) {
		t.Fatalf("got=%v err=%v calls=%d hits=%d", got, err, calls, legacy.Hits)
	}
}

func TestEmbeddingCacheLegacyEmptyNamespaceStillHits(t *testing.T) {
	path := filepath.Join(t.TempDir(), "vectors.json")
	c := LoadEmbeddingCache(path, "")
	calls := 0
	fn := func(string) ([]float32, error) { calls++; return []float32{1, 0}, nil }
	if _, err := c.Embed("same", fn); err != nil {
		t.Fatal(err)
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	reloaded := LoadEmbeddingCache(path, "")
	if _, err := reloaded.Embed("same", fn); err != nil {
		t.Fatal(err)
	}
	if calls != 1 || reloaded.Hits != 1 {
		t.Fatalf("calls=%d hits=%d", calls, reloaded.Hits)
	}
}
