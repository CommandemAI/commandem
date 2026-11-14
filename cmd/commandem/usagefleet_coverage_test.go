package main

import (
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/support"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestFleetPassiveLaneCoverageRequiresBothFreshCompleteSources(t *testing.T) {
	for _, mode := range []string{"complete", "mounts-missing", "mounts-invalid", "ledger-stale", "mounts-stale", "ledger-warning"} {
		t.Run(mode, func(t *testing.T) {
			fleetCachedTestEnv(t)
			now := time.Date(2026, 11, 13, 14, 0, 0, 0, time.UTC)
			ledger := support.Path("chat_processes.json")
			mounts := support.Path("chat_open_tabs")
			if e := os.MkdirAll(filepath.Dir(ledger), 0700); e != nil {
				t.Fatal(e)
			}
			raw := `[{"pid":9101,"lstart":"Fri Nov 13 10:00:00 2026","project":"Harbor","agent":"claude","preferenceKey":"Harbor","state":"idle","account":"default"}]`
			if mode == "ledger-warning" {
				raw = `[{"pid":9101,"lstart":"Fri Nov 13 10:00:00 2026","project":"Harbor","agent":"claude","preferenceKey":"Harbor","state":"idle","account":"default"},{"agent":"claude","preferenceKey":"unknown-account"}]`
			}
			if e := os.WriteFile(ledger, []byte(raw), 0600); e != nil {
				t.Fatal(e)
			}
			ledgerTime := now
			if mode == "ledger-stale" {
				ledgerTime = now.Add(-chatlanes.OpenPresenceMaxAge - time.Second)
			}
			if e := os.Chtimes(ledger, ledgerTime, ledgerTime); e != nil {
				t.Fatal(e)
			}
			if mode != "mounts-missing" {
				if e := os.Mkdir(mounts, 0700); e != nil {
					t.Fatal(e)
				}
				if mode == "mounts-invalid" {
					if e := os.WriteFile(filepath.Join(mounts, "1.invalid.json"), []byte(`{`), 0600); e != nil {
						t.Fatal(e)
					}
				}
				at := now
				if mode == "mounts-stale" {
					at = now.Add(-chatlanes.OpenPresenceMaxAge - time.Second)
				}
				if e := os.Chtimes(mounts, at, at); e != nil {
					t.Fatal(e)
				}
			}
			chats, _, status := readFleetChatsOnAccountsWithCoverage(now)
			if len(chats) != 1 || chats[0].Account != "default" {
				t.Fatal("coverage qualification erased readable known lane evidence")
			}
			if (status == chatlanes.SourceAvailable) != (mode == "complete") {
				t.Fatalf("incomplete/stale passive source falsely complete: mode=%s status=%s", mode, status)
			}
		})
	}
}

func TestFleetLimitedLaneCoverageIncludesQuotaFreshnessWithoutLosingPositiveRows(t *testing.T) {
	now := time.Date(2026, 11, 13, 14, 0, 0, 0, time.UTC)
	pct := 97.0
	age := int64(10)
	row := fleetUsageRow{Provider: "codex", Account: "work", Kind: "subscription", UsedPct: &pct, LimitState: fleetLimitAt, Freshness: &age, CacheState: fleetCacheFresh}
	chats := []fleetChatOnAccount{{Provider: "codex", Account: "work", Key: "Harbor"}}
	for _, mode := range []string{"fresh", "stale", "nil-percent", "unknown-state", "unknown-age", "missing-account", "partial-source", "future-source"} {
		t.Run(mode, func(t *testing.T) {
			r := row
			rows := []fleetUsageRow{r}
			status := chatlanes.SourceAvailable
			switch mode {
			case "stale":
				r.CacheState = fleetCacheStale
				r.Freshness = nil
			case "nil-percent":
				r.UsedPct = nil
				r.LimitState = fleetLimitUnknown
			case "unknown-state":
				r.LimitState = fleetLimitUnknown
			case "unknown-age":
				r.Freshness = nil
			case "missing-account":
				rows = nil
			case "partial-source":
				status = "partial"
			case "future-source":
				r.AsOf = fleetStamp(now.Add(time.Minute))
			}
			if rows != nil {
				rows[0] = r
			}
			got := fleetLanesAtLimitCoverage(rows, chats, status, now)
			if (got == chatlanes.SourceAvailable) != (mode == "fresh") {
				t.Fatalf("quota/source uncertainty was presented as complete: mode=%s status=%s", mode, got)
			}
			if mode == "stale" || mode == "unknown-age" || mode == "partial-source" || mode == "future-source" {
				limited := foldLanesAtLimit(rows, chats)
				if len(limited) != 1 || limited[0].Tabs != 1 {
					t.Fatal("qualification silently lost known limited account records")
				}
			}
		})
	}
}
