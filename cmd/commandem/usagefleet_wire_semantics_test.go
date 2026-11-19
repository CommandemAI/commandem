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

func TestFleetFrozenLaneSourceStatusSurvivesIncompleteCoverage(t *testing.T) {
	for _, mode := range []string{"unknown-quota", "ledger-stale", "mounts-missing", "unknown-account"} {
		t.Run(mode, func(t *testing.T) {
			fleetCachedTestEnv(t)
			now := time.Now()
			ledger := support.Path("chat_processes.json")
			if err := os.MkdirAll(filepath.Dir(ledger), 0700); err != nil {
				t.Fatal(err)
			}
			account := `,"account":"default"`
			if mode == "unknown-account" {
				account = ""
			}
			raw := `[{"pid":9101,"lstart":"Fri Nov 13 10:00:00 2026","project":"Harbor","agent":"claude","preferenceKey":"Harbor","state":"idle"` + account + `}]`
			if err := os.WriteFile(ledger, []byte(raw), 0600); err != nil {
				t.Fatal(err)
			}
			at := now
			if mode == "ledger-stale" {
				at = now.Add(-chatlanes.OpenPresenceMaxAge - time.Minute)
			}
			if err := os.Chtimes(ledger, at, at); err != nil {
				t.Fatal(err)
			}
			if mode != "mounts-missing" {
				mounts := support.Path("chat_open_tabs")
				if err := os.Mkdir(mounts, 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(mounts, now, now); err != nil {
					t.Fatal(err)
				}
			}
			code, text := execVerb(t, "usage", "--fleet", "--cached", "--json")
			if code != 0 {
				t.Fatal(text)
			}
			var wire map[string]json.RawMessage
			if err := json.Unmarshal([]byte(text), &wire); err != nil {
				t.Fatal(err, text)
			}
			var status, coverage string
			if err := json.Unmarshal(wire["lanes_at_limit_status"], &status); err != nil {
				t.Fatal(err)
			}
			if status != chatlanes.SourceAvailable {
				t.Errorf("FROZEN_LANE_SOURCE_MEANING_CHANGED: mode=%s source=%q; a readable chat_processes ledger remains available", mode, status)
			}
			value, present := wire["lanes_at_limit_coverage"]
			if !present {
				t.Errorf("ADDITIVE_LANE_COVERAGE_MISSING: mode=%s needs its own optional wire field", mode)
			} else if err := json.Unmarshal(value, &coverage); err != nil {
				t.Error(err)
			} else if coverage == "available" || coverage == "" {
				t.Errorf("INCOMPLETE_LANE_COVERAGE_CLAIMED_COMPLETE: mode=%s coverage=%q", mode, coverage)
			}
		})
	}
}

func TestFleetFrozenLaneSourceStatusReportsMissingAndInvalid(t *testing.T) {
	for _, mode := range []string{"missing", "invalid"} {
		t.Run(mode, func(t *testing.T) {
			fleetCachedTestEnv(t)
			if mode == "invalid" {
				path := support.Path("chat_processes.json")
				if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(`{`), 0600); err != nil {
					t.Fatal(err)
				}
			}
			code, text := execVerb(t, "usage", "--fleet", "--cached", "--json")
			if code != 0 {
				t.Fatal(text)
			}
			var wire struct {
				Status string `json:"lanes_at_limit_status"`
			}
			if err := json.Unmarshal([]byte(text), &wire); err != nil {
				t.Fatal(err)
			}
			if wire.Status != mode {
				t.Fatalf("legacy source readability: got %q want %q", wire.Status, mode)
			}
		})
	}
}
