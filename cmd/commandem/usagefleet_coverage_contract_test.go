package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/support"
)

// Tests-first uses existing APIs and raw contract decoding: a missing domain
// fails at runtime, not because a future enum or helper does not compile.
func laneCoverageContractForTest(t *testing.T) []string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	var object map[string]json.RawMessage
	if err := json.Unmarshal(raw, &object); err != nil {
		t.Fatal(err)
	}
	var values []string
	if raw, ok := object["usage_lane_coverage_states"]; !ok {
		t.Fatal("LANE_COVERAGE_DOMAIN_MISSING: passive lane coverage must have its own Go/Swift contract")
	} else if err := json.Unmarshal(raw, &values); err != nil {
		t.Fatal(err)
	}
	return values
}

func TestUsageLaneCoverageContractDeclaresCurrentProducerStates(t *testing.T) {
	assertSetEqual(t, "usage_lane_coverage_states", []string{"available", "missing", "invalid", "partial", "stale"}, laneCoverageContractForTest(t))
}

func TestUsageLaneCoverageProducerResultsBelongToCanonicalDomain(t *testing.T) {
	values := laneCoverageContractForTest(t)
	admitted := map[string]bool{}
	for _, value := range values {
		admitted[value] = true
	}
	now := time.Date(2026, 11, 13, 14, 0, 0, 0, time.UTC)
	for _, mode := range []string{"available", "missing", "invalid", "partial", "stale"} {
		t.Run(mode, func(t *testing.T) {
			fleetCachedTestEnv(t)
			ledger := support.Path("chat_processes.json")
			mounts := support.Path("chat_open_tabs")
			if err := os.MkdirAll(filepath.Dir(ledger), 0700); err != nil {
				t.Fatal(err)
			}
			if mode != "missing" {
				raw := []byte("[]")
				if mode == "invalid" {
					raw = []byte("{")
				}
				if err := os.WriteFile(ledger, raw, 0600); err != nil {
					t.Fatal(err)
				}
				stamp := now
				if mode == "stale" {
					stamp = now.Add(-chatlanes.OpenPresenceMaxAge - time.Second)
				}
				if err := os.Chtimes(ledger, stamp, stamp); err != nil {
					t.Fatal(err)
				}
			}
			if mode != "partial" {
				if err := os.Mkdir(mounts, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(mounts, now, now); err != nil {
					t.Fatal(err)
				}
			}
			_, _, got := readFleetChatsOnAccountsWithCoverage(now)
			if got != mode {
				t.Fatalf("coverage control did not reach %s: got %s", mode, got)
			}
			if !admitted[got] {
				t.Fatalf("UNCONTRACTED_LANE_COVERAGE: %s", got)
			}
		})
	}
}
