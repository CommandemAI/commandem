//go:build darwin || linux

package agents

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/privacyrecovery"
)

// These controls exercise the real queued send and RPC-result/final-emitter
// boundaries with owned fakes. No vendor process or real account is involved.
func TestPrivacyRecoveryCodexHeldResultReachesFinalWire(t *testing.T) {
	for _, scenario := range []string{"privacy", "disconnect", "reject"} {
		t.Run(scenario, func(t *testing.T) {
			calls, _ := recoveryPublisherControl(t)
			events, trace := runCodexSteeringProxy(t, scenario)
			recoveries := 0
			for _, e := range events {
				if e.PrivacyRecovery == nil && e.PrivacyRecoveryItem == nil {
					continue
				}
				recoveries++
				if scenario != "privacy" || e.Event != "steer_failed" || e.UserMessageID != "correction" || e.Privacy == nil || e.Privacy.Phase != "steer" || e.PrivacyRecovery == nil || e.PrivacyRecoveryItem == nil || e.PrivacyRecovery.Descriptor.Scope != privacyrecovery.Steer || e.PrivacyRecoveryItem.Ref != e.PrivacyRecovery.Descriptor.ID {
					t.Fatal("typed privacy failure was lost or attached to an ordinary held/queued result")
				}
				body, err := json.Marshal(e)
				if err != nil || strings.Contains(string(body), "AKIA") {
					t.Fatal("final recovery wire contains rejected correction text")
				}
			}
			if scenario == "privacy" {
				if recoveries != 1 || *calls != 1 || strings.Count(trace, `"Method":"turn/start"`) != 1 || strings.Contains(trace, `"Method":"turn/steer"`) {
					t.Fatal("privacy refusal did not preserve one recovery and zero correction provider writes")
				}
			} else if recoveries != 0 || *calls != 0 {
				t.Fatal("non-privacy held/queued transport outcome acquired recovery authority")
			}
		})
	}
}

func TestPrivacyRecoveryClaudeMixedQueueKeepsOneBatchInEitherOrder(t *testing.T) {
	for _, steerFirst := range []bool{false, true} {
		name := "ordinary-first"
		if steerFirst {
			name = "steer-first"
		}
		t.Run(name, func(t *testing.T) {
			calls, _ := recoveryPublisherControl(t)
			opts, _ := runtimeOverrideFixture(t, "categories = [\"customer_data\"]\n", true)
			var notices bytes.Buffer
			opts.privacyOverrideStderr = io.Discard
			opts, _ = preparePrivacyOverrideOutput(opts, &notices)
			queued := func(id string, steer bool) []byte {
				input, err := claudeUserMessage("PRIVATE_BATCH_CANARY", nil)
				if err != nil {
					t.Fatal(err)
				}
				wire := privacyQueuedClaudeInput{Input: input, Privacy: &privacyQueuedOrigin{Origin: "automatic", MessageID: id}}
				if steer {
					wire.ID = id
				}
				body, err := json.Marshal(wire)
				if err != nil {
					t.Fatal(err)
				}
				return body
			}
			batch := [][]byte{queued("ordinary", false), queued("correction", true)}
			if steerFirst {
				batch[0], batch[1] = batch[1], batch[0]
			}
			pipe := &runtimePrivacyPipe{}
			events := runtimeDispatch(t, opts, batch, pipe)
			if pipe.writes != 0 || *calls != 1 {
				t.Fatal("mixed refusal wrote the provider or published more than one batch")
			}
			id := ""
			recoveries := 0
			ordinary, steer := false, false
			for _, e := range events {
				if e.PrivacyRecovery == nil {
					continue
				}
				recoveries++
				if e.PrivacyRecovery.Descriptor.Scope != privacyrecovery.Mixed || e.PrivacyRecoveryItem == nil {
					t.Fatal("actual queued batch was relabeled by emission order")
				}
				if id != "" && id != e.PrivacyRecovery.Descriptor.ID {
					t.Fatal("one actual gate refusal produced multiple recovery IDs")
				}
				id = e.PrivacyRecovery.Descriptor.ID
				if e.Event == "error" && e.Privacy.Phase == "turn" {
					ordinary = true
				}
				if e.Event == "steer_failed" && e.Privacy.Phase == "steer" && e.UserMessageID == "correction" {
					steer = true
				}
				body, _ := json.Marshal(e.PrivacyRecovery)
				if strings.Contains(string(body), "PRIVATE_BATCH_CANARY") || strings.Contains(string(body), "correction") || strings.Contains(string(body), "ordinary") {
					t.Fatal("batch origin content or IDs entered the recovery record")
				}
			}
			if recoveries != 2 || !ordinary || !steer {
				t.Fatal("mixed batch lost an origin's existing disposition")
			}
		})
	}
}
