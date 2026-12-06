package usagefleet

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/grokbin"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	grokUsageCooldown        = 15 * time.Minute
	grokUsageFailureCooldown = 30 * time.Minute
	grokUsageMaxSessions     = 16
)

var grokUsageSessionID = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_-]{0,127}$`)

// GrokSessionTotals reports observed counters for the account's recorded lane
// sessions. Missing counters stay null. A counter absent from some sessions is
// a lower bound, as qualified by FieldCoverage.
type GrokSessionTotals struct {
	InputTokens      *int64         `json:"input_tokens"`
	OutputTokens     *int64         `json:"output_tokens"`
	CachedReadTokens *int64         `json:"cached_read_tokens"`
	ReasoningTokens  *int64         `json:"reasoning_tokens"`
	TotalTokens      *int64         `json:"total_tokens"`
	ModelCalls       *int64         `json:"model_calls"`
	TurnCount        *int64         `json:"turn_count"`
	FieldCoverage    map[string]int `json:"field_coverage"`
	Sessions         int            `json:"sessions"`
	RecordedSessions int            `json:"recorded_sessions"`
	Source           string         `json:"source"`
	AsOf             string         `json:"as_of"`
}

type grokSessionCounters struct {
	InputTokens      *int64 `json:"inputTokens"`
	OutputTokens     *int64 `json:"outputTokens"`
	CachedReadTokens *int64 `json:"cachedReadTokens"`
	ReasoningTokens  *int64 `json:"reasoningTokens"`
	TotalTokens      *int64 `json:"totalTokens"`
	ModelCalls       *int64 `json:"modelCalls"`
	TurnCount        *int64 `json:"turnCount"`
}

func (t *GrokSessionTotals) add(s grokSessionCounters) {
	for _, f := range []struct {
		name  string
		dst   **int64
		value *int64
	}{
		{"input_tokens", &t.InputTokens, s.InputTokens},
		{"output_tokens", &t.OutputTokens, s.OutputTokens},
		{"cached_read_tokens", &t.CachedReadTokens, s.CachedReadTokens},
		{"reasoning_tokens", &t.ReasoningTokens, s.ReasoningTokens},
		{"total_tokens", &t.TotalTokens, s.TotalTokens},
		{"model_calls", &t.ModelCalls, s.ModelCalls},
		{"turn_count", &t.TurnCount, s.TurnCount},
	} {
		if f.value == nil || *f.value < 0 {
			continue
		}
		if *f.dst == nil {
			*f.dst = new(int64)
		}
		if **f.dst <= math.MaxInt64-*f.value {
			**f.dst += *f.value
			t.FieldCoverage[f.name]++
		}
	}
}

func grokSessionsByAccount() map[string][]string {
	snapshot, err := chatlanes.Read(support.InspectionPath("chat_processes.json"))
	if err != nil {
		return nil
	}
	owners := map[string]string{}
	for _, lane := range snapshot.Lanes {
		if lane.Agent == nil || *lane.Agent != "grok" || lane.SessionID == nil ||
			!grokUsageSessionID.MatchString(*lane.SessionID) {
			continue
		}
		account := ""
		if lane.Account != nil {
			account = strings.TrimSpace(*lane.Account)
		}
		if prior, seen := owners[*lane.SessionID]; seen && prior != account {
			account = ""
		}
		owners[*lane.SessionID] = account
	}
	result := map[string][]string{}
	for id, account := range owners {
		if account != "" {
			result[account] = append(result[account], id)
		}
	}
	for _, ids := range result {
		slices.Sort(ids)
	}
	return result
}

type grokSessionUsageCache struct {
	SessionsHash string             `json:"sessions_hash"`
	NextLookup   time.Time          `json:"next_lookup"`
	Totals       *GrokSessionTotals `json:"totals,omitempty"`
}

func readGrokSessionTotals(ctx context.Context, p agentaccount.Profile, ids []string, cached bool, now time.Time) *GrokSessionTotals {
	if len(ids) == 0 {
		return nil
	}
	path := support.InspectionPath(fmt.Sprintf("usage_fleet_grok_%x.json", sha256.Sum256([]byte(p.Name+"\x00"+p.Home))))
	hash := fmt.Sprintf("%x", sha256.Sum256([]byte(strings.Join(ids, "\x00"))))
	read := func() grokSessionUsageCache {
		var entry grokSessionUsageCache
		if raw, err := os.ReadFile(path); err == nil {
			_ = json.Unmarshal(raw, &entry)
		}
		return entry
	}
	entry := read()
	result := func() *GrokSessionTotals {
		if entry.SessionsHash != hash {
			return nil
		}
		return entry.Totals
	}
	if cached || now.Before(entry.NextLookup) || ctx.Err() != nil {
		return result()
	}
	bin := grokbin.Path()
	if bin == "" {
		return result()
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return result()
	}
	unlock, ok, err := store.TryLock(path)
	if err != nil || !ok {
		return result()
	}
	defer unlock()
	entry = read()
	if now.Before(entry.NextLookup) {
		return result()
	}

	// Debit before spawning so repeated concurrent commands and failed lookups
	// cannot run outside the account's cooldown.
	entry.NextLookup = now.Add(grokUsageFailureCooldown)
	save := func() error {
		raw, err := json.Marshal(entry)
		if err != nil {
			return err
		}
		return store.WriteAtomic(path, raw, 0600)
	}
	if err := save(); err != nil {
		return result()
	}
	env, err := grokbin.EnvAt(bin, p.Home)
	if err != nil {
		return result()
	}
	totals := &GrokSessionTotals{
		Source:           "Grok CLI session usage; chat_processes.json (resumed or forked histories can overlap)",
		AsOf:             now.UTC().Format(time.RFC3339),
		RecordedSessions: len(ids),
		FieldCoverage:    map[string]int{},
	}
	for _, id := range ids[:min(len(ids), grokUsageMaxSessions)] {
		if ctx.Err() != nil {
			break
		}
		if counters, ok := runGrokSessionUsage(ctx, bin, env, id); ok {
			totals.add(counters)
			totals.Sessions++
		}
	}
	if len(totals.FieldCoverage) == 0 {
		return result()
	}
	entry.SessionsHash, entry.Totals = hash, totals
	entry.NextLookup = now.Add(grokUsageCooldown)
	_ = save()
	return totals
}

type grokUsageOutput struct{ bytes.Buffer }

func (w *grokUsageOutput) Write(p []byte) (int, error) {
	if len(p) > (4<<20)-w.Len() {
		return 0, fmt.Errorf("Grok usage output exceeded its limit")
	}
	return w.Buffer.Write(p)
}

func runGrokSessionUsage(ctx context.Context, bin string, env []string, id string) (grokSessionCounters, bool) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, "usage", id)
	cmd.Env = env
	cmd.WaitDelay = time.Second
	out := &grokUsageOutput{}
	cmd.Stdout = out
	var report struct {
		SessionID string               `json:"sessionId"`
		Session   *grokSessionCounters `json:"session"`
	}
	if cmd.Run() != nil || json.Unmarshal(out.Bytes(), &report) != nil || report.Session == nil || report.SessionID != id {
		return grokSessionCounters{}, false
	}
	return *report.Session, true
}
