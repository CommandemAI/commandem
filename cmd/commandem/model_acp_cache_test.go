package main

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/acpagent"
	"github.com/CommandemAI/commandem/internal/acpmodelcache"
	"github.com/CommandemAI/commandem/internal/agentaccount"
)

type acpCacheFixture struct {
	reads   int
	version string
	now     time.Time
	dir     string
	failing bool
}

func newACPCacheFixture(t *testing.T) *acpCacheFixture {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	f := &acpCacheFixture{version: "1.0.0", now: time.Date(2026, 11, 22, 10, 0, 0, 0, time.UTC), dir: filepath.Join(t.TempDir(), "acp_model_cache")}
	withACPReader(t, func(context.Context, acpagent.Profile) (acpModelCatalog, error) {
		f.reads++
		if f.failing {
			return acpModelCatalog{}, errors.New("peer did not answer")
		}
		return acpModelCatalog{Models: []string{"m-a", "m-b"}, ModelLabels: map[string]string{"m-a": "Model A"}, Current: "m-b"}, nil
	})
	acpVersionProbe = func(context.Context, string) string { return f.version }
	acpModelCache = func() acpmodelcache.Cache {
		return acpmodelcache.Cache{Dir: f.dir, Now: func() time.Time { return f.now }}
	}
	return f
}

func (f *acpCacheFixture) run(t *testing.T, account string, refresh bool) acpModelWire {
	t.Helper()
	outR, outW, _ := os.Pipe()
	oo := os.Stdout
	os.Stdout = outW
	code := cmdModelAgent("copilot", true, agentaccount.Profile{Name: account}, refresh)
	os.Stdout = oo
	_ = outW.Close()
	var w acpModelWire
	if err := json.NewDecoder(outR).Decode(&w); err != nil || code != 0 {
		t.Fatalf("exit %d decode %v", code, err)
	}
	return w
}

func TestACPModelCacheLiveAndCachedAnswersMatch(t *testing.T) {
	f := newACPCacheFixture(t)
	live := f.run(t, "", false)
	cached := f.run(t, "", false)
	if f.reads != 1 || live.CatalogSource != "live" || cached.CatalogSource != "cache" {
		t.Fatalf("reads=%d sources=%q/%q", f.reads, live.CatalogSource, cached.CatalogSource)
	}
	cached.CatalogSource = live.CatalogSource
	if !reflect.DeepEqual(live, cached) || live.FetchedAt != "2026-11-22T10:00:00Z" || live.Current != "m-b" || live.ModelLabels["m-a"] != "Model A" {
		t.Fatalf("live %+v cached %+v", live, cached)
	}
}

func TestACPModelCacheExpiresAfterTTL(t *testing.T) {
	f := newACPCacheFixture(t)
	f.run(t, "", false)
	f.now = f.now.Add(12*time.Hour - time.Minute)
	if w := f.run(t, "", false); w.CatalogSource != "cache" || f.reads != 1 {
		t.Fatalf("inside TTL: %q reads=%d", w.CatalogSource, f.reads)
	}
	f.now = f.now.Add(2 * time.Minute)
	if w := f.run(t, "", false); w.CatalogSource != "live" || f.reads != 2 || w.FetchedAt != "2026-11-22T22:01:00Z" {
		t.Fatalf("past TTL: %q reads=%d fetched=%s", w.CatalogSource, f.reads, w.FetchedAt)
	}
}

func TestACPModelCacheVersionAccountAndRefresh(t *testing.T) {
	f := newACPCacheFixture(t)
	f.run(t, "", false)
	f.version = "1.1.0"
	f.run(t, "", false)
	if f.reads != 2 {
		t.Fatalf("a new CLI version must refetch, reads=%d", f.reads)
	}
	f.run(t, "work", false)
	if f.reads != 3 {
		t.Fatalf("another account must not share an entry, reads=%d", f.reads)
	}
	f.run(t, "", true)
	if w := f.run(t, "", false); f.reads != 4 || w.CatalogSource != "cache" {
		t.Fatalf("--refresh must read live once and rewrite: reads=%d source=%q", f.reads, w.CatalogSource)
	}
}

func TestACPModelCacheUnknownVersionAndErrorsAreNotCached(t *testing.T) {
	f := newACPCacheFixture(t)
	f.version = ""
	f.run(t, "", false)
	f.run(t, "", false)
	if _, err := os.Stat(f.dir); !os.IsNotExist(err) || f.reads != 2 {
		t.Fatalf("unknown version: reads=%d dir err=%v", f.reads, err)
	}
	f.version, f.failing = "1.0.0", true
	if w := f.run(t, "", false); w.CatalogStatus != "unavailable" || w.FetchedAt != "" {
		t.Fatalf("error wire %+v", w)
	}
	f.failing = false
	if w := f.run(t, "", false); w.CatalogSource != "live" || w.CatalogStatus != "available" || f.reads != 4 {
		t.Fatalf("an error must not be cached: %+v reads=%d", w, f.reads)
	}
}

func TestACPModelCacheNewerSchemaIsLeftAlone(t *testing.T) {
	f := newACPCacheFixture(t)
	cache := acpModelCache()
	if err := os.MkdirAll(f.dir, 0o700); err != nil {
		t.Fatal(err)
	}
	future := []byte(`{"schema":2,"status":"available","models":["x"],"fetched_at":"2026-11-22T09:00:00Z"}`)
	path := cache.Path(acpmodelcache.Key{Agent: "copilot", Version: "1.0.0"})
	if err := os.WriteFile(path, future, 0o600); err != nil {
		t.Fatal(err)
	}
	if w := f.run(t, "", false); w.CatalogSource != "live" || len(w.Models) != 2 {
		t.Fatalf("wire %+v", w)
	}
	if b, _ := os.ReadFile(path); string(b) != string(future) {
		t.Fatal("a newer-schema cache file was overwritten")
	}
}
