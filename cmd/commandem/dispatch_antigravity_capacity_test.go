package main

import (
	"context"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/autopilot"
	"github.com/CommandemAI/commandem/internal/modelpool"
)

func TestAntigravityDispatchSkipsRecordedLimitedProfile(t *testing.T) {
	root := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", root)
	t.Setenv("COMMANDEM_HOME", root)
	limited, err := agentaccount.Add("antigravity", "limited")
	if err != nil {
		t.Fatal(err)
	}
	// Registry order would choose this first, but a profile name is not
	// evidence of sign-in. Only the signed-in catalog fixture qualifies.
	if _, err := agentaccount.Add("antigravity", "a-unknown"); err != nil {
		t.Fatal(err)
	}
	alternate, err := agentaccount.Add("antigravity", "b-verified")
	if err != nil {
		t.Fatal(err)
	}
	const model = "gemini-4-neon-medium"
	modelpool.BeginAntigravityCatalogObservation(alternate)([]string{model})
	now := time.Now()
	if !agents.RecordAntigravityLimit(limited.Name, "Individual quota reached. Resets in 15m", now) {
		t.Fatal("could not record synthetic capacity refusal")
	}
	var accounts, audit []string
	turn, state := withDeclaredOrCapacityFailover(roleRow{Agent: "antigravity", Account: limited.Name, Model: model, accountHome: limited.RuntimeHome("antigravity")}, true,
		func(row roleRow) autopilot.TurnFunc {
			return func(_ context.Context, _, resume string) (string, string, float64, error) {
				accounts = append(accounts, row.Account)
				if row.Account == alternate.Name && (!slices.Contains(audit, "recorded") || resume != "") {
					t.Fatalf("alternate started before receipt or inherited session: receipts=%v resume=%q", audit, resume)
				}
				return "fixture done", "fixture destination", 0, nil
			}
		}, func(from, to roleRow, reset string, tr agents.FailoverTransition) error {
			if from.Account != limited.Name || to.Account != alternate.Name || reset == "" || tr.SourceSessionID != "old session" {
				t.Fatalf("incorrect switch receipt: %q -> %q reset=%q transition=%+v", from.Account, to.Account, reset, tr)
			}
			audit = append(audit, "recorded")
			return nil
		}, func(msg string) { audit = append(audit, msg) })
	if _, _, _, err := turn(t.Context(), "fixture task", "old session"); err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(accounts, ","); got != alternate.Name {
		t.Fatalf("only the signed-in alternate should start; got %q", got)
	}
	if state.Account != alternate.Name || state.accountHome != alternate.RuntimeHome("antigravity") || state.FailoverFrom != limited.Name || !strings.Contains(strings.Join(audit, "\n"), alternate.Name) {
		t.Fatalf("switch not attributed and disclosed: state=%+v audit=%v", state, audit)
	}
}
