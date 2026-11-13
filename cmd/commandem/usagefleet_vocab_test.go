package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// usage --fleet's limit_state and cache_state cross to the Swift menu, which
// mirrors them as UsageLimitStateVocab / UsageCacheStateVocab (WireVocabTests).
func TestUsageFleetVocabMatchesContract(t *testing.T) {
	var v struct {
		Limit []string `json:"usage_limit_states"`
		Cache []string `json:"usage_cache_states"`
	}
	b, err := os.ReadFile(filepath.Join("..", "..", "contract", "vocab.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	assertSetEqual(t, "usage_limit_states", []string{fleetLimitOK, fleetLimitNear, fleetLimitAt, fleetLimitUnknown}, v.Limit)
	assertSetEqual(t, "usage_cache_states", []string{fleetCacheFresh, fleetCacheStale, fleetCacheEmpty}, v.Cache)
}
