package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
)

func autoResumeCancelStoreBytes(t *testing.T) map[string]string {
	t.Helper()
	root := os.Getenv("COMMANDEM_HOME")
	out := map[string]string{}
	err := filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		relative, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		out[relative] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// A native claim can win before the owner cancels. The cancellation action
// must report the exact terminal lifecycle so the app can close its card,
// without pretending the claim was cancelled or replaying the old episode.
func TestAutoResumeCLICancelReportsExistingTerminalWithoutReadsOrWrites(t *testing.T) {
	for _, outcome := range []announce.Outcome{announce.OutcomeUncertain, announce.OutcomeDelivered, announce.OutcomeExpired} {
		t.Run(string(outcome), func(t *testing.T) {
			spec, created := autoResumeCLIFixture(t)
			staged, err := executeAutoResumeRequest(context.Background(), autoResumeRequest{Action: "stage", Spec: spec}, nil, created)
			if err != nil {
				t.Fatal(err)
			}
			now := spec.Binding.ResetAt.Add(time.Second)
			reader := func(context.Context, string, string) (announce.GateObservation, error) {
				return announce.GateObservation{Agent: spec.Binding.Agent, Account: spec.Binding.Account, ObservedAt: now, Windows: []announce.GateWindow{{Name: "five_hour", UsedPercent: 1}}}, nil
			}
			released, err := executeAutoResumeRequest(context.Background(), autoResumeRequest{Action: "release", ID: staged.ID, Spec: spec}, reader, now)
			if err != nil || !released.Ready {
				t.Fatalf("fixture release: %+v/%v", released, err)
			}
			records, err := announce.ListNamed()
			if err != nil || len(records) != 1 {
				t.Fatalf("fixture named: %v", err)
			}
			named := records[0]
			named.Outcome = outcome
			named.Message = ""
			named.Options = nil
			if outcome == announce.OutcomeExpired {
				now = named.ExpiresAt
			} else {
				named.RecipientAddress = spec.Binding.OwnerAddress
			}
			named.ResolvedAt = &now
			if err := announce.ValidateNamedRecord(named); err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(named)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(announce.NamedDir(), named.ID+".json"), raw, 0o600); err != nil {
				t.Fatal(err)
			}
			before := autoResumeCancelStoreBytes(t)
			neverReader := func(context.Context, string, string) (announce.GateObservation, error) {
				t.Fatal("cancel reconciliation invoked a usage reader")
				return announce.GateObservation{}, nil
			}
			request := autoResumeRequest{Action: "cancel", ID: staged.ID, Spec: spec}
			result, err := executeAutoResumeRequest(context.Background(), request, neverReader, now)
			if err != nil || result.Ready || result.ID != staged.ID || result.Outcome != string(outcome) || result.Reason == "" {
				t.Fatalf("cancel must report existing %s, not cancelled: result=%+v err=%v", outcome, result, err)
			}
			if !reflect.DeepEqual(before, autoResumeCancelStoreBytes(t)) {
				t.Fatal("terminal reconciliation wrote private store state")
			}
			wrong := request
			wrong.Spec.Binding.OwnerAddress = "claude@22222222-2222-4222-8222-222222222222"
			if result, err := executeAutoResumeRequest(context.Background(), wrong, neverReader, now); err == nil || result.Ready {
				t.Fatalf("mismatched owner accepted terminal outcome: %+v/%v", result, err)
			}
			if !reflect.DeepEqual(before, autoResumeCancelStoreBytes(t)) {
				t.Fatal("invalid binding reconciliation wrote private store state")
			}
		})
	}
}
