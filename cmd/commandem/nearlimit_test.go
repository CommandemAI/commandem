package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/limitpolicy"
	"github.com/CommandemAI/commandem/internal/support"
)

type nearLimitReaderFunc func(context.Context, roleRow, time.Time, time.Duration) limitpolicy.UsageSignal

func (f nearLimitReaderFunc) read(ctx context.Context, row roleRow, now time.Time, maxAge time.Duration) limitpolicy.UsageSignal {
	return f(ctx, row, now, maxAge)
}

func TestEvaluateNearLimitAtBoundaryUsesExactDeclaredProfiles(t *testing.T) {
	now := time.Date(2026, 9, 28, 12, 0, 0, 0, time.UTC)
	rule, err := limitpolicy.Resolve(support.LimitsConfig{}, support.LimitsConfig{
		Failover: []string{"agent:codex@spare"}, Near: support.NearLimitsConfig{Action: "prepare"},
	}, limitpolicy.Session{})
	if err != nil {
		t.Fatal(err)
	}
	reset5, reset7 := now.Add(time.Hour).Unix(), now.Add(24*time.Hour).Unix()
	reader := quotaSignalReader{
		loadClaude: func(account string) (map[string]agents.RateWindowUsage, time.Time, bool) {
			if account != "primary" {
				t.Fatalf("claude account = %q", account)
			}
			return map[string]agents.RateWindowUsage{
				"five_hour": {UsedPercentage: 92, ResetsAt: reset5},
				"seven_day": {UsedPercentage: 40, ResetsAt: reset7},
			}, now.Add(-time.Minute), true
		},
		readCodex: func(_ context.Context, home string) (agents.CodexQuotaReport, error) {
			if home != "/profiles/spare" {
				t.Fatalf("codex home = %q", home)
			}
			five, seven := 300, 10080
			return agents.CodexQuotaReport{CheckedAt: now.Add(-30 * time.Second), RateLimits: &agents.CodexQuotaSnapshot{
				Primary:   &agents.CodexQuotaWindow{UsedPercent: 25, WindowDurationMins: &five, ResetsAt: &reset5},
				Secondary: &agents.CodexQuotaWindow{UsedPercent: 45, WindowDurationMins: &seven, ResetsAt: &reset7},
			}}, nil
		},
	}
	decision := evaluateNearLimitAtBoundary(context.Background(), rule,
		roleRow{Agent: "claude", Account: "primary"},
		[]roleRow{{Agent: "codex", Account: "spare", accountHome: "/profiles/spare"}}, now, reader)
	if decision.State != "prepared" || decision.SourceIdentity != "claude@primary" || decision.DestinationIdentity != "codex@spare" {
		t.Fatalf("decision = %+v", decision)
	}
	route := nearLimitRoute(decision)
	if route == nil || route.DestinationSignalRevision == "" || route.RuleRevision != rule.Revision {
		t.Fatalf("route = %+v", route)
	}
}

func TestEvaluateNearLimitSkipsModelOnlyDestinationAndUnknownEvidence(t *testing.T) {
	now := time.Date(2026, 9, 28, 12, 0, 0, 0, time.UTC)
	rule, _ := limitpolicy.Resolve(support.LimitsConfig{}, support.LimitsConfig{
		Failover: []string{"model:other"}, Near: support.NearLimitsConfig{Action: "prepare"},
	}, limitpolicy.Session{})
	reader := quotaSignalReader{
		loadClaude: func(string) (map[string]agents.RateWindowUsage, time.Time, bool) {
			return map[string]agents.RateWindowUsage{
				"five_hour": {UsedPercentage: 99, ResetsAt: now.Add(time.Hour).Unix()},
				"seven_day": {UsedPercentage: 99, ResetsAt: now.Add(time.Hour).Unix()},
			}, now, true
		},
		readCodex: func(context.Context, string) (agents.CodexQuotaReport, error) {
			t.Fatal("model-only destination must not read quota")
			return agents.CodexQuotaReport{}, nil
		},
	}
	decision := evaluateNearLimitAtBoundary(context.Background(), rule,
		roleRow{Agent: "claude", Account: "primary"},
		[]roleRow{{Agent: "claude", Account: "primary", Model: "other"}}, now, reader)
	if decision.Reason != "no_declared_destination" || nearLimitRoute(decision) != nil {
		t.Fatalf("decision = %+v", decision)
	}
}

func TestQuotaSignalReaderRejectsUnrelatedCodexBucket(t *testing.T) {
	reader := quotaSignalReader{
		readCodex: func(context.Context, string) (agents.CodexQuotaReport, error) {
			return agents.CodexQuotaReport{CheckedAt: time.Now(), RateLimits: &agents.CodexQuotaSnapshot{
				LimitID: "credits", Primary: &agents.CodexQuotaWindow{UsedPercent: 1},
			}}, nil
		},
	}
	signal := reader.read(context.Background(), roleRow{Agent: "codex", Account: "work"}, time.Now(), time.Minute)
	if signal.Bound || signal.Revision != "" || len(signal.Windows) != 0 {
		t.Fatalf("unrelated bucket became routing evidence: %+v", signal)
	}
}

func TestExactQuotaRoleMapsManagedExplicitDefaultAndRejectsUnmanagedHome(t *testing.T) {
	for _, tc := range []struct {
		agent string
		env   string
	}{{"claude", "CLAUDE_CONFIG_DIR"}, {"codex", "CODEX_HOME"}} {
		t.Run(tc.agent+"_managed", func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			profile, err := agentaccount.Add(tc.agent, "spare")
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv(tc.env, profile.Home)
			got, ok := exactQuotaRole(roleRow{Agent: tc.agent, Account: "default", AccountSource: accountSourceFlag, accountHome: profile.Home})
			if !ok || got.Account != "spare" || got.accountHome != profile.Home {
				t.Fatalf("managed explicit default = %+v ok=%t", got, ok)
			}
		})
		t.Run(tc.agent+"_unmanaged", func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			home := filepath.Join(t.TempDir(), "unmanaged")
			t.Setenv(tc.env, home)
			if got, ok := exactQuotaRole(roleRow{Agent: tc.agent, Account: "default", AccountSource: accountSourceFlag, accountHome: home}); ok {
				t.Fatalf("unmanaged explicit default was accepted: %+v", got)
			}
		})
	}
}

func TestQuotaSignalReaderBindsExplicitDefaultToManagedClaudeAndCodexProfiles(t *testing.T) {
	now := time.Date(2026, 9, 28, 12, 0, 0, 0, time.UTC)
	reset := now.Add(time.Hour).Unix()
	for _, tc := range []struct {
		agent string
		env   string
	}{{"claude", "CLAUDE_CONFIG_DIR"}, {"codex", "CODEX_HOME"}} {
		t.Run(tc.agent, func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			profile, err := agentaccount.Add(tc.agent, "spare")
			if err != nil {
				t.Fatal(err)
			}
			t.Setenv(tc.env, profile.Home)
			calls := 0
			reader := quotaSignalReader{
				loadClaude: func(account string) (map[string]agents.RateWindowUsage, time.Time, bool) {
					calls++
					if account != "spare" {
						t.Fatalf("Claude profile = %q", account)
					}
					return map[string]agents.RateWindowUsage{
						"five_hour": {UsedPercentage: 20, ResetsAt: reset},
					}, now, true
				},
				readCodex: func(_ context.Context, home string) (agents.CodexQuotaReport, error) {
					calls++
					if home != profile.Home {
						t.Fatalf("Codex profile home = %q", home)
					}
					return agents.CodexQuotaReport{CheckedAt: now, RateLimits: &agents.CodexQuotaSnapshot{
						Primary: &agents.CodexQuotaWindow{UsedPercent: 20, ResetsAt: &reset},
					}}, nil
				},
			}
			signal := reader.read(context.Background(), roleRow{
				Agent: tc.agent, Account: "default", AccountSource: accountSourceFlag, accountHome: profile.Home,
			}, now, time.Minute)
			if calls != 1 || !signal.Bound || signal.Identity != tc.agent+"@spare" {
				t.Fatalf("signal = %+v calls=%d", signal, calls)
			}
		})
	}
}

func TestQuotaSignalReaderDoesNotReadUnmanagedExplicitDefault(t *testing.T) {
	for _, tc := range []struct {
		agent string
		env   string
	}{{"claude", "CLAUDE_CONFIG_DIR"}, {"codex", "CODEX_HOME"}} {
		t.Run(tc.agent, func(t *testing.T) {
			t.Setenv("COMMANDEM_HOME", t.TempDir())
			home := filepath.Join(t.TempDir(), "unmanaged")
			t.Setenv(tc.env, home)
			reader := quotaSignalReader{
				loadClaude: func(string) (map[string]agents.RateWindowUsage, time.Time, bool) {
					t.Fatal("unmanaged Claude root must not be read")
					return nil, time.Time{}, false
				},
				readCodex: func(context.Context, string) (agents.CodexQuotaReport, error) {
					t.Fatal("unmanaged Codex root must not be read")
					return agents.CodexQuotaReport{}, nil
				},
			}
			signal := reader.read(context.Background(), roleRow{
				Agent: tc.agent, Account: "default", AccountSource: accountSourceFlag, accountHome: home,
			}, time.Now(), time.Minute)
			if signal.Bound || signal.Revision != "" {
				t.Fatalf("unmanaged signal = %+v", signal)
			}
		})
	}
}

func TestCachedQuotaSignalReaderReusesFreshExactProfileEvidence(t *testing.T) {
	now := time.Date(2026, 9, 28, 12, 0, 0, 0, time.UTC)
	reset := now.Add(time.Hour).Unix()
	reads := 0
	reader := &cachedQuotaSignalReader{reader: quotaSignalReader{
		readCodex: func(context.Context, string) (agents.CodexQuotaReport, error) {
			reads++
			return agents.CodexQuotaReport{CheckedAt: now, RateLimits: &agents.CodexQuotaSnapshot{
				Primary: &agents.CodexQuotaWindow{UsedPercent: 20, ResetsAt: &reset},
			}}, nil
		},
	}, cache: make(map[string]limitpolicy.UsageSignal)}
	row := roleRow{Agent: "codex", Account: "spare", accountHome: "/profiles/spare"}
	first := reader.read(context.Background(), row, now, 2*time.Minute)
	second := reader.read(context.Background(), row, now.Add(10*time.Second), 2*time.Minute)
	if reads != 1 || first.Revision == "" || second.Revision != first.Revision {
		t.Fatalf("fresh cache reads=%d first=%+v second=%+v", reads, first, second)
	}
	_ = reader.read(context.Background(), row, now.Add(3*time.Minute), 2*time.Minute)
	if reads != 2 {
		t.Fatalf("stale cache reads=%d, want 2", reads)
	}
}

func TestCachedQuotaSignalReaderCoalescesConcurrentMisses(t *testing.T) {
	now := time.Now().UTC()
	reset := now.Add(time.Hour).Unix()
	entered := make(chan struct{}, 1)
	release := make(chan struct{})
	var mu sync.Mutex
	reads := 0
	reader := &cachedQuotaSignalReader{reader: quotaSignalReader{
		readCodex: func(context.Context, string) (agents.CodexQuotaReport, error) {
			mu.Lock()
			reads++
			mu.Unlock()
			entered <- struct{}{}
			<-release
			return agents.CodexQuotaReport{CheckedAt: now, RateLimits: &agents.CodexQuotaSnapshot{
				Primary: &agents.CodexQuotaWindow{UsedPercent: 20, ResetsAt: &reset},
			}}, nil
		},
	}, cache: make(map[string]limitpolicy.UsageSignal)}
	row := roleRow{Agent: "codex", Account: "spare", accountHome: "/profiles/spare"}
	var wg sync.WaitGroup
	wg.Add(2)
	for range 2 {
		go func() {
			defer wg.Done()
			_ = reader.read(context.Background(), row, now, 2*time.Minute)
		}()
	}
	<-entered
	close(release)
	wg.Wait()
	mu.Lock()
	defer mu.Unlock()
	if reads != 1 {
		t.Fatalf("concurrent cache misses launched %d provider reads, want 1", reads)
	}
}

func TestEvaluateNearLimitUsesReadCompletionClock(t *testing.T) {
	boundary := time.Now().UTC()
	rule := nearRuleForCommand(t, "notify")
	reader := nearLimitReaderFunc(func(_ context.Context, row roleRow, _ time.Time, _ time.Duration) limitpolicy.UsageSignal {
		signal := quotaFixtureSignal(failoverIdentity(row), "delayed", 99, boundary)
		signal.ObservedAt = boundary.Add(2 * time.Second)
		return signal
	})
	decision := evaluateNearLimitAtBoundary(context.Background(), rule,
		roleRow{Agent: "codex", Account: "primary", accountHome: "/primary"}, nil, boundary, reader)
	if decision.State != "notify" || decision.Reason != "source_near_limit" {
		t.Fatalf("slow successful read was rejected: %+v", decision)
	}
}

func TestEvaluateNearLimitSharesOneDeadlineAcrossDestinationChain(t *testing.T) {
	boundary := time.Now().UTC()
	rule := nearRuleForCommand(t, "prepare")
	reads := 0
	reader := nearLimitReaderFunc(func(ctx context.Context, row roleRow, _ time.Time, _ time.Duration) limitpolicy.UsageSignal {
		reads++
		if row.Account == "primary" {
			return quotaFixtureSignal(failoverIdentity(row), "source", 99, boundary)
		}
		<-ctx.Done()
		return limitpolicy.UsageSignal{Identity: failoverIdentity(row)}
	})
	ctx, cancel := context.WithTimeout(context.Background(), 25*time.Millisecond)
	defer cancel()
	started := time.Now()
	decision := evaluateNearLimitAtBoundary(ctx, rule,
		roleRow{Agent: "codex", Account: "primary", accountHome: "/primary"},
		[]roleRow{{Agent: "codex", Account: "one", accountHome: "/one"}, {Agent: "codex", Account: "two", accountHome: "/two"}},
		boundary, reader)
	if elapsed := time.Since(started); elapsed > 250*time.Millisecond {
		t.Fatalf("destination chain accumulated timeouts: %s", elapsed)
	}
	if reads != 2 || decision.State != "unavailable" {
		t.Fatalf("reads=%d decision=%+v", reads, decision)
	}
}

func TestUnmanagedStatusLineCannotContaminateDefaultNearLimitEvidence(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	unmanaged := filepath.Join(t.TempDir(), "unmanaged")
	t.Setenv("CLAUDE_CONFIG_DIR", unmanaged)
	now := time.Now().UTC()
	in := statusLineInput{RateLimits: json.RawMessage(`{"five_hour":{"used_percentage":99,"resets_at":4102444800}}`)}
	cacheClaudeStatusLineUsage(in)
	if _, err := os.Stat(agents.ClaudeRealUsagePath("default")); !os.IsNotExist(err) {
		t.Fatalf("unmanaged status line wrote shared default cache: %v", err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	reader := quotaSignalReader{loadClaude: agents.LoadBoundRealUsage}
	signal := reader.read(context.Background(), roleRow{Agent: "claude", Account: "default"}, now, time.Minute)
	if signal.Bound || signal.Revision != "" {
		t.Fatalf("cross-process unmanaged cache became default routing evidence: %+v", signal)
	}
}

func TestEvaluateNearLimitStopsAfterFirstEligibleDestination(t *testing.T) {
	now := time.Date(2026, 9, 28, 12, 0, 0, 0, time.UTC)
	rule := nearRuleForCommand(t, "prepare")
	reads := []string{}
	reader := nearLimitReaderFunc(func(_ context.Context, row roleRow, _ time.Time, _ time.Duration) limitpolicy.UsageSignal {
		reads = append(reads, row.Account)
		used := 20.0
		if row.Account == "primary" {
			used = 99
		}
		return quotaFixtureSignal(failoverIdentity(row), row.Account, used, now)
	})
	decision := evaluateNearLimitAtBoundary(context.Background(), rule,
		roleRow{Agent: "codex", Account: "primary", accountHome: "/primary"},
		[]roleRow{{Agent: "codex", Account: "spare", accountHome: "/spare"}, {Agent: "claude", Account: "third", accountHome: "/third"}},
		now, reader)
	if decision.State != "prepared" || decision.DestinationIdentity != "codex@spare" {
		t.Fatalf("decision = %+v", decision)
	}
	if len(reads) != 2 || reads[0] != "primary" || reads[1] != "spare" {
		t.Fatalf("reads = %v; later destination should not be queried", reads)
	}
}

func TestStageNearLimitRoutePersistsExactEvidenceIntoRunAndReceipt(t *testing.T) {
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	now := time.Date(2026, 9, 28, 12, 0, 0, 0, time.UTC)
	store, err := agents.LoadStoreAt(filepath.Join(t.TempDir(), "agents.json"))
	if err != nil {
		t.Fatal(err)
	}
	run := &agents.AgentRun{RunID: "near-stage", Phase: agents.Executing}
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	logs := []string{}
	reader := nearLimitReaderFunc(func(_ context.Context, row roleRow, _ time.Time, _ time.Duration) limitpolicy.UsageSignal {
		used, revision := 99.0, "source-revision"
		if row.Account == "spare" {
			used, revision = 20, "destination-revision"
		}
		return quotaFixtureSignal(failoverIdentity(row), revision, used, now)
	})
	rule := nearRuleForCommand(t, "prepare")
	stageNearLimitRouteUsing(context.Background(), rule,
		roleRow{Agent: "claude", Account: "primary"},
		[]roleRow{{Agent: "codex", Account: "spare", accountHome: "/spare"}}, run, store,
		func(message string) { logs = append(logs, message) }, now, reader)
	stageNearLimitRouteUsing(context.Background(), rule,
		roleRow{Agent: "claude", Account: "primary"},
		[]roleRow{{Agent: "codex", Account: "spare", accountHome: "/spare"}}, run, store,
		func(message string) { logs = append(logs, message) }, now, reader)
	persisted := store.GetRun(run.RunID)
	if persisted == nil || persisted.NearLimitRoute == nil || persisted.NearLimitRoute.State != "prepared" {
		t.Fatalf("persisted route = %+v", persisted)
	}
	signal := persisted.NearLimitRoute.SourceSignal
	if signal.Identity != "claude@primary" || signal.Provenance != "test_profile" ||
		!signal.Bound || signal.Windows["five_hour"].ResetAt.IsZero() || len(logs) != 1 ||
		persisted.NearLimitRoute.DestinationSignal == nil ||
		persisted.NearLimitRoute.DestinationSignal.Windows["seven_day"].UsedPct != 20 {
		t.Fatalf("durable exact evidence = %+v logs=%v", signal, logs)
	}
	if err := agents.AppendReceipt(agents.Receipt{Project: "fixture", RunID: run.RunID, Reason: "verified", NearLimitRoute: persisted.NearLimitRoute}); err != nil {
		t.Fatal(err)
	}
	receipts, err := agents.RecentReceipts(1)
	if err != nil || len(receipts) != 1 || receipts[0].NearLimitRoute == nil ||
		receipts[0].NearLimitRoute.DestinationSignal == nil ||
		receipts[0].NearLimitRoute.DestinationSignal.Revision != "destination-revision" {
		t.Fatalf("receipt evidence = %+v err=%v", receipts, err)
	}
}

func TestStageNearLimitNotifyNeedsNoChain(t *testing.T) {
	now := time.Date(2026, 9, 28, 12, 0, 0, 0, time.UTC)
	store, err := agents.LoadStoreAt(filepath.Join(t.TempDir(), "agents.json"))
	if err != nil {
		t.Fatal(err)
	}
	run := &agents.AgentRun{RunID: "near-notify", Phase: agents.Executing}
	if err := store.PutRun(run); err != nil {
		t.Fatal(err)
	}
	reader := nearLimitReaderFunc(func(_ context.Context, row roleRow, _ time.Time, _ time.Duration) limitpolicy.UsageSignal {
		return quotaFixtureSignal(failoverIdentity(row), "notify-revision", 99, now)
	})
	stageNearLimitRouteUsing(context.Background(), nearRuleForCommand(t, "notify"),
		roleRow{Agent: "claude", Account: "primary"}, nil, run, store, nil, now, reader)
	if run.NearLimitRoute == nil || run.NearLimitRoute.State != "notify" || run.NearLimitRoute.DestinationSignal != nil {
		t.Fatalf("no-chain notify route = %+v", run.NearLimitRoute)
	}
}

func nearRuleForCommand(t *testing.T, action string) limitpolicy.Resolved {
	t.Helper()
	rule, err := limitpolicy.Resolve(support.LimitsConfig{}, support.LimitsConfig{
		Failover: []string{"account:spare"}, Near: support.NearLimitsConfig{Action: action},
	}, limitpolicy.Session{})
	if err != nil {
		t.Fatal(err)
	}
	return rule
}

func quotaFixtureSignal(identity, revision string, used float64, now time.Time) limitpolicy.UsageSignal {
	return limitpolicy.UsageSignal{
		Identity: identity, Revision: revision, Provenance: "test_profile", Bound: true, ObservedAt: now,
		Windows: map[string]limitpolicy.UsageWindow{
			"five_hour": {UsedPct: used, ResetAt: now.Add(time.Hour)},
			"seven_day": {UsedPct: used, ResetAt: now.Add(24 * time.Hour)},
		},
	}
}
