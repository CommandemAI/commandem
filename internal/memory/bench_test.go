package memory

// Benchmarks for recall at a realistic scale (D10 part 2, 2026-10-15). A
// subprocess wall-clock measurement of `commandem recall` against the real
// memory.jsonl is reported in the retrieval quality note (internal) as INDICATIVE only
// (load-noisy -- measured p50/p95 on a busy dev machine, run from /tmp); the
// counts/allocations these benchmarks report are the SOLID measure, per the
// owner's instruction, because they are deterministic regardless of what
// else the machine is doing.
//
// The synthetic corpus below is sized to match the real store observed
// 2026-10-15 (2196 entries, 167 registered projects) so b.N/op figures are
// comparable to the real-world latency numbers in the doc, not an
// unrepresentative toy size.

import (
	"bytes"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
)

// writeBenchCorpus writes pool directly to the memory.jsonl path, bypassing
// Add's per-insert "does this ID already exist" full-file scan -- that scan
// is O(n) per Add, making a loop of n Adds O(n^2) setup cost that would
// dwarf the actual benchmark at this corpus size. A benchmark's SETUP cost
// is not what's being measured; this keeps b.ResetTimer() honest.
func writeBenchCorpus(b *testing.B, pool []Entry) {
	b.Helper()
	var buf bytes.Buffer
	for _, e := range pool {
		line, err := json.Marshal(e)
		if err != nil {
			b.Fatal(err)
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	if err := store.WriteAtomic(path(), buf.Bytes(), 0o644); err != nil {
		b.Fatal(err)
	}
}

const benchEntryCount = 2200
const benchProjectCount = 170

func seedBenchCorpus(b *testing.B) []Entry {
	b.Helper()
	words := []string{
		"retry", "mutex", "deadlock", "race", "condition", "backoff", "cache",
		"invalidation", "purge", "endpoint", "signing", "key", "rotate",
		"revoke", "render", "storm", "swiftui", "observable", "quarantine",
		"json", "additive", "state", "queue", "drain", "flock", "stdin",
	}
	pool := make([]Entry, benchEntryCount)
	now := time.Now()
	for i := 0; i < benchEntryCount; i++ {
		project := fmt.Sprintf("project-%d", i%benchProjectCount)
		text := fmt.Sprintf("%s %s %s the %s %s under %s load",
			words[i%len(words)], words[(i*3+1)%len(words)], words[(i*5+2)%len(words)],
			words[(i*7+3)%len(words)], words[(i*11+4)%len(words)], words[(i*13+5)%len(words)])
		pool[i] = Entry{
			ID: fmt.Sprintf("bench-%d", i), Project: project, Kind: KindNote,
			Text: text, CreatedAt: now.AddDate(0, 0, -(i % 400)),
		}
	}
	return pool
}

// BenchmarkSearchPoolTermOverlap benchmarks the term-overlap ranking core
// directly (searchPool, which both Search and SearchScoped funnel through)
// over a realistic-sized pool, isolating the SCORING cost from the
// store-read/JSON-decode cost Search/SearchScoped also pay.
func BenchmarkSearchPoolTermOverlap(b *testing.B) {
	pool := make([]Entry, benchEntryCount)
	words := []string{"retry", "mutex", "deadlock", "race", "condition"}
	now := time.Now()
	for i := range pool {
		pool[i] = Entry{
			ID: fmt.Sprintf("bench-%d", i), Project: fmt.Sprintf("project-%d", i%benchProjectCount),
			Kind: KindNote, Text: fmt.Sprintf("%s lesson number %d about something", words[i%len(words)], i),
			CreatedAt: now.AddDate(0, 0, -(i % 400)),
		}
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := searchPool("retry mutex deadlock race condition", pool, 10); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkSearchScopedFleetWithSameProjectBoost benchmarks the FULL
// SearchScoped path (including the D10 part-2 same-project boost and
// re-sort) at ScopeFleet with a known caller project -- the path
// `commandem recall` exercises when run from inside a tracked repo.
func BenchmarkSearchScopedFleetWithSameProjectBoost(b *testing.B) {
	b.Setenv("HOME", b.TempDir())
	pool := seedBenchCorpus(b)
	writeBenchCorpus(b, pool)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := SearchScoped("retry mutex deadlock race condition", "project-0", ScopeFleet, nil, 10); err != nil {
			b.Fatal(err)
		}
	}
}

// BenchmarkSearchScopedProjectGeneral benchmarks ScopeProjectGeneral, which
// pre-filters the pool before ranking (a smaller per-call working set than
// fleet-wide).
func BenchmarkSearchScopedProjectGeneral(b *testing.B) {
	b.Setenv("HOME", b.TempDir())
	pool := seedBenchCorpus(b)
	writeBenchCorpus(b, pool)
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := SearchScoped("retry mutex deadlock race condition", "project-0", ScopeProjectGeneral, nil, 10); err != nil {
			b.Fatal(err)
		}
	}
}
