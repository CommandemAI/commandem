package e2e

// `usage --fleet --json --cached` is what the app's shared usage store calls.
// It must answer from caches alone: no provider process, no estimate
// recompute, no write. An empty or stale cache is labelled, never zero.
import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

type usageFleetCachedWire struct {
	SchemaVersion int `json:"schema_version"`
	Cache         *struct {
		State string `json:"state"`
		AsOf  string `json:"as_of"`
	} `json:"cache"`
	Rows []struct {
		Provider   string   `json:"provider"`
		Account    string   `json:"account"`
		Kind       string   `json:"kind"`
		Window     string   `json:"window"`
		UsedPct    *float64 `json:"used_pct"`
		LimitState string   `json:"limit_state"`
		CacheState string   `json:"cache_state"`
	} `json:"rows"`
}

func usageFleetCachedFixture(t *testing.T, c *cli, age time.Duration) {
	t.Helper()
	at := time.Now().Add(-age)
	raw, _ := json.Marshal(map[string]any{
		"schema_version": 1, "captured_at": at.UTC().Format(time.RFC3339), "profile": "default",
		"rate_limits": map[string]any{
			"five_hour": map[string]any{"used_percentage": 41.0, "resets_at": time.Now().Add(3 * time.Hour).Unix()},
			"seven_day": map[string]any{"used_percentage": 97.0, "resets_at": time.Now().Add(72 * time.Hour).Unix()},
		},
	})
	path := supportPath(c.home, "claude_usage.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func TestUsageFleetCachedBinary(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		age       time.Duration
		seed      bool
		wantCache string
	}{
		{name: "empty-cache", wantCache: "empty"},
		{name: "stale-cache", age: 40 * time.Minute, seed: true, wantCache: "stale"},
		{name: "fresh-cache", age: 30 * time.Second, seed: true, wantCache: "fresh"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newCLI(t)
			if tc.seed {
				usageFleetCachedFixture(t, c, tc.age)
			}
			// A signed-in Codex home plus a codex binary that records being
			// started and then hangs: the uncached verb would start it and wait
			// out its 6 s probe deadline. The cached verb must never touch it.
			if err := os.MkdirAll(filepath.Join(c.home, ".codex"), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(c.home, ".codex", "auth.json"), []byte("{}"), 0o600); err != nil {
				t.Fatal(err)
			}
			marker := filepath.Join(c.home, "codex-started")
			wrapper := filepath.Join(c.home, "fake-codex")
			if err := os.WriteFile(wrapper, []byte("#!/bin/sh\necho started > '"+marker+"'\nsleep 30\n"), 0o700); err != nil {
				t.Fatal(err)
			}
			env := []string{"COMMANDEM_CODEX_BIN=" + wrapper}

			var stdout, stderr string
			var code int
			elapsed := make([]time.Duration, 0, 3)
			for i := 0; i < 3; i++ {
				start := time.Now()
				stdout, stderr, code = c.runEnv(env, "usage", "--fleet", "--json", "--cached")
				elapsed = append(elapsed, time.Since(start))
				if code != 0 {
					t.Fatalf("cached read call %d failed: code=%d stderr=%s", i+1, code, stderr)
				}
			}
			t.Logf("USAGE_FLEET_CACHED samples=%v case=%s", elapsed, tc.name)
			if code != 0 {
				t.Fatalf("cached read failed: code=%d stderr=%s", code, stderr)
			}
			if err := usageFleetCachedLatencyViolation(elapsed); err != nil {
				t.Error(err)
			}
			if _, err := os.Stat(marker); !os.IsNotExist(err) {
				t.Error("cached read started the codex binary")
			}
			for _, name := range []string{"usage_fleet_codex.json", "usage_fleet_tokens.json"} {
				if _, err := os.Stat(supportPath(c.home, name)); !os.IsNotExist(err) {
					t.Errorf("cached read wrote %s", name)
				}
			}
			var wire usageFleetCachedWire
			if err := json.Unmarshal([]byte(stdout), &wire); err != nil {
				t.Fatalf("decode: %v stdout=%q", err, stdout)
			}
			if wire.SchemaVersion != 1 || wire.Cache == nil || wire.Cache.State != tc.wantCache {
				t.Fatalf("cache label = %+v, want %q; stdout=%s", wire.Cache, tc.wantCache, stdout)
			}
			seen := false
			for _, row := range wire.Rows {
				if row.LimitState == "" {
					t.Errorf("row without limit_state: %+v", row)
				}
				if row.Provider == "codex" && row.Kind == "subscription" && (row.UsedPct != nil || row.CacheState != "empty") {
					t.Errorf("unprobed codex row is not labelled empty: %+v", row)
				}
				if row.Provider != "claude" || row.Kind != "subscription" || row.Window != "7d" {
					continue
				}
				seen = true
				if !tc.seed {
					// Empty is a label. It is never a zero and never "ok".
					if row.UsedPct != nil || row.CacheState != "empty" || row.LimitState != "unknown" {
						t.Errorf("empty cache row: %+v", row)
					}
					continue
				}
				if row.UsedPct == nil || *row.UsedPct != 97 || row.LimitState != "at" || row.CacheState != tc.wantCache {
					t.Errorf("seeded row: %+v want 97%% at %s", row, tc.wantCache)
				}
			}
			if !seen {
				t.Fatalf("no claude 7d row: %s", stdout)
			}
		})
	}
}
