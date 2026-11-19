package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/continuationrelay"
	"github.com/CommandemAI/commandem/internal/limitpolicy"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestOpRouteFrozenFallbackAgentProcess(t *testing.T) {
	if os.Getenv("CM_OP_ROUTE_FALLBACK_CHILD") != "1" {
		return
	}
	fail := func(cause string) { fmt.Fprintln(os.Stderr, cause); t.Fatal(cause) }
	root, home, state := os.Getenv("CM_OP_ROUTE_ROOT"), os.Getenv("CM_OP_ROUTE_HOME"), os.Getenv("CM_OP_ROUTE_SUPPORT")
	cr, er := filepath.EvalSymlinks(root)
	ct, et := filepath.EvalSymlinks(os.TempDir())
	rel, err := filepath.Rel(ct, cr)
	if er != nil || et != nil || err != nil || !filepath.IsAbs(root) || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || home != filepath.Join(root, "home") || state != filepath.Join(root, "support", "commandem") {
		fail("INSTRUMENT_INVALID_FROZEN_FALLBACK_ROOT")
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", state)
	if !sameHome(support.Dir(), state) || !strings.Contains(strings.Join(os.Args, "\n"), "op-route-one") {
		fail("INSTRUMENT_INVALID_FROZEN_FALLBACK_DELIVERY")
	}
	store, err := agents.LoadStore()
	if err != nil {
		fail("INSTRUMENT_INVALID_FROZEN_FALLBACK_STORE")
	}
	var run *agents.AgentRun
	for _, candidate := range store.ListRuns() {
		if candidate.Task == "op-route-one" {
			if run != nil {
				fail("INSTRUMENT_INVALID_FROZEN_FALLBACK_DUPLICATE_RUN")
			}
			run = candidate
		}
	}
	if run == nil || run.RunID == "" || run.Phase != agents.Executing || run.SwarmID != "" || run.SwarmWorker != "" {
		fail("INSTRUMENT_INVALID_FROZEN_FALLBACK_PRESPAWN")
	}
	selected := os.Getenv("CLAUDE_CONFIG_DIR")
	arm := "unexpected"
	if sameHome(selected, os.Getenv("CM_OP_FALLBACK_PRIMARY")) {
		arm = "primary"
	}
	if sameHome(selected, os.Getenv("CM_OP_FALLBACK_BACKUP")) {
		arm = "backup"
	}
	cwd, err := os.Getwd()
	if err != nil {
		fail("INSTRUMENT_INVALID_FROZEN_FALLBACK_CWD")
	}
	witness := opRouteWitness{Args: append([]string(nil), os.Args...), Home: selected, WorkingDir: cwd, Run: *run}
	data, err := json.Marshal(witness)
	if err != nil {
		fail("INSTRUMENT_INVALID_FROZEN_FALLBACK_JSON")
	}
	f, err := os.OpenFile(filepath.Join(root, "evidence", "fallback-"+arm+".json"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		fail("INSTRUMENT_INVALID_FROZEN_FALLBACK_REPEAT_OR_CREATE")
	}
	_, writeErr := f.Write(data)
	closeErr := f.Close()
	if writeErr != nil || closeErr != nil {
		fail("INSTRUMENT_INVALID_FROZEN_FALLBACK_WRITE")
	}
	if arm == "unexpected" {
		fail("FROZEN_FALLBACK_UNAUTHORIZED_PROFILE")
	}
	enc := json.NewEncoder(os.Stdout)
	if enc.Encode(map[string]any{"type": "system", "subtype": "init", "session_id": "frozen-fallback-" + arm}) != nil {
		fail("INSTRUMENT_INVALID_FROZEN_FALLBACK_INIT")
	}
	if arm == "primary" {
		// The same error-result shape used by TestNudgeOutcomeLine's quota
		// fixture. No reset timestamp means this test has no clock dependency.
		if enc.Encode(map[string]any{"type": "result", "is_error": true, "result": "usage limit"}) != nil {
			fail("INSTRUMENT_INVALID_FROZEN_FALLBACK_QUOTA_FRAME")
		}
		return
	}
	if enc.Encode(map[string]any{"type": "result", "subtype": "success", "result": "AUTOPILOT_DONE", "session_id": "frozen-fallback-backup", "total_cost_usd": 0.01}) != nil {
		fail("INSTRUMENT_INVALID_FROZEN_FALLBACK_RESULT")
	}
}

func TestOpRouteFrozenOrderedFallbackIgnoresLaterPolicyAndRole(t *testing.T) {
	f := newOpRouteFixture(t)
	f.operation.Stages[0].Lanes = f.operation.Stages[0].Lanes[:1]
	lane := f.operation.Stages[0].Lanes[0]
	if err := support.MutatePreferences(func(p *support.Preferences) error {
		p.Limits = support.LimitsConfig{OnExhausted: "failover", Failover: []string{"account:op-route-second"}, Then: "stop"}
		p.Limits.Near.Action = "ignore"
		p.Limits.Handback.Mode = "off"
		return nil
	}); err != nil {
		t.Fatal("INSTRUMENT_INVALID_FROZEN_FALLBACK_POLICY:", err)
	}
	prefs, err := support.LoadPreferences()
	if err != nil || prefs.Limits.OnExhausted != "failover" || strings.Join(prefs.Limits.Failover, ",") != "account:op-route-second" {
		t.Fatalf("INSTRUMENT_INVALID_FROZEN_FALLBACK_POLICY_READBACK: %+v %v", prefs.Limits, err)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(f.root, "fake-claude-ordered-fallback")
	if err := os.WriteFile(bin, []byte("#!/bin/sh\nexec "+opRouteQuote(self)+" -test.run='^TestOpRouteFrozenFallbackAgentProcess$' -- \"$@\"\n"), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CM_OP_ROUTE_FALLBACK_CHILD", "1")
	t.Setenv("CM_OP_FALLBACK_PRIMARY", f.homes[lane.Account])
	t.Setenv("CM_OP_FALLBACK_BACKUP", f.homes["op-route-second"])
	t.Setenv("COMMANDEM_CLAUDE_BIN", bin)
	authorized := f.authorize(t)
	snapshot := authorized.Stages[0].Lanes[0].AuthorizedRoute
	if snapshot == nil || snapshot.Mode != "frozen" || snapshot.Binding.Account != lane.Account || snapshot.Binding.Model != lane.Model || snapshot.Binding.Effort != "low" || snapshot.Limits.OnExhausted != limitpolicy.Failover || len(snapshot.Fallbacks) != 1 || snapshot.Fallbacks[0].Account != "op-route-second" || snapshot.Fallbacks[0].Model != lane.Model || snapshot.Fallbacks[0].Effort != "low" {
		t.Fatalf("INSTRUMENT_INVALID_FROZEN_FALLBACK_SNAPSHOT: %+v", snapshot)
	}
	// Change actual persisted settings after authorization. Neither the new
	// stop policy, replacement fallback nor unrelated role may rewrite consent.
	if err := support.MutatePreferences(func(p *support.Preferences) error {
		p.Limits.OnExhausted = "stop"
		p.Limits.Failover = []string{"account:op-route-drift"}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	f.setRole(t, "haiku", "op-route-drift")
	prefs, err = support.LoadPreferences()
	if err != nil {
		t.Fatal(err)
	}
	live, err := limitpolicy.Resolve(prefs.Limits, f.projects[0].Limits, limitpolicy.Session{})
	if err != nil || live.OnExhausted != limitpolicy.Stop || live.Revision == snapshot.Limits.Revision || strings.Join(live.Failover, ",") != "account:op-route-drift" {
		t.Fatalf("INSTRUMENT_INVALID_FROZEN_FALLBACK_DRIFT_NOT_DELIVERED: %+v %v", live, err)
	}
	results := f.dispatch(t, authorized)
	if len(results) != 1 {
		t.Fatalf("single-lane result count=%d", len(results))
	}
	var calls []opRouteWitness
	for _, arm := range []string{"primary", "backup"} {
		data, err := os.ReadFile(filepath.Join(f.root, "evidence", "fallback-"+arm+".json"))
		if err != nil {
			t.Fatalf("FROZEN_FALLBACK_ACTUAL_CALL_MISSING: %s: %v", arm, err)
		}
		var witness opRouteWitness
		if err := json.Unmarshal(data, &witness); err != nil {
			t.Fatal(err)
		}
		calls = append(calls, witness)
	}
	entries, err := os.ReadDir(filepath.Join(f.root, "evidence"))
	if err != nil || len(entries) != 2 {
		t.Errorf("actual fallback calls/witnesses=%d, want exactly primary+backup; err=%v", len(entries), err)
	}
	for i, call := range calls {
		account := lane.Account
		if i == 1 {
			account = "op-route-second"
		}
		opRouteAssertDelivered(t, call, lane.Model, account, f.homes[account], lane.MissionRef)
		if call.Run.RunID != results[0].RunID || call.Run.Effort != "low" || call.Run.LimitRuleRevision != snapshot.Limits.Revision {
			t.Errorf("actual fallback pre-spawn run lost frozen route/policy: arm%d run=%+v", i, call.Run)
		}
		args := "\n" + strings.Join(call.Args, "\n") + "\n"
		if !strings.Contains(args, "\n--effort\nlow\n") || strings.Contains(args, "\n--resume\n") {
			t.Errorf("actual fallback argv lost frozen effort or incorrectly resumed a foreign session: arm%d args=%v", i, call.Args)
		}
		if len(call.Run.FailoverHistory) != i {
			t.Errorf("switch not persisted before actual spawn: arm%d history=%+v", i, call.Run.FailoverHistory)
		}
	}
	store, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	finished := store.GetRun(results[0].RunID)
	if finished == nil || finished.Phase != agents.Done || finished.Account != "op-route-second" || finished.Model != lane.Model || finished.Effort != "low" || len(finished.FailoverHistory) != 1 {
		t.Fatalf("finished run lost authorized fallback: %+v", finished)
	}
	history := finished.FailoverHistory[0]
	if history.FromAgent != "claude" || history.ToAgent != "claude" || history.FromAccount != lane.Account || history.ToAccount != "op-route-second" || history.FromModel != lane.Model || history.ToModel != lane.Model || history.Reason != "quota_exhausted" || history.ContextPolicy != continuationrelay.PolicyTaskOnly || history.SourceSessionID != "frozen-fallback-primary" || history.DestinationSessionID != "frozen-fallback-backup" {
		t.Errorf("actual ordered fallback history differs from delivered provider calls: %+v", history)
	}
	receipts, err := agents.RecentReceipts(0)
	if err != nil {
		t.Fatal(err)
	}
	matched := 0
	for _, receipt := range receipts {
		if receipt.RunID != results[0].RunID {
			continue
		}
		matched++
		if receipt.Agent != "claude" || receipt.Account != "op-route-second" || receipt.Model != lane.Model || receipt.Effort != "low" || receipt.Reason != "sentinel" || receipt.Turns != 1 || receipt.SessionID != "frozen-fallback-backup" || receipt.MissionRef != lane.MissionRef || receipt.LimitRuleRevision != snapshot.Limits.Revision || strings.Join(receipt.LimitFailover, ",") != "account:op-route-second" || len(receipt.FailoverHistory) != 1 || receipt.FailoverHistory[0].ToAccount != "op-route-second" {
			t.Errorf("finished receipt recaptured live policy or lost actual fallback: %+v", receipt)
		}
	}
	if matched != 1 {
		t.Errorf("fallback run has %d receipts, want one", matched)
	}
	if _, err := os.Stat(filepath.Join(f.root, "unexpected-provider")); !os.IsNotExist(err) {
		t.Errorf("unrelated provider wrapper invoked: %v", err)
	}
}
