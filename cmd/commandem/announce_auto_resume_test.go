package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/support"
)

func autoResumeCLIFixture(t *testing.T) (announce.AutoResumeSpec, time.Time) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv("COMMANDEM_SUPPORT_DIR", root)
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("POLARIS_SUPPORT_DIR", "")
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("COMMANDEM_PLUGIN", "")
	t.Setenv("COMMANDEM_AGENT_RUN", "")
	now := time.Now().UTC().Truncate(time.Second)
	return announce.AutoResumeSpec{Project: "Fixture", PreferenceKey: "Fixture\x01tab-1", Binding: announce.AutoResumeBinding{
		Episode: "episode-1", OwnerAddress: "claude@11111111-1111-4111-8111-111111111111",
		SessionID: "session-1", Agent: "claude", Account: "default",
		RejectedAt: now, ResetAt: now.Add(time.Minute),
	}}, now
}

func TestAutoResumeCLIStageCheckReleaseCancelUsesSameIntent(t *testing.T) {
	spec, now := autoResumeCLIFixture(t)
	ctx := context.Background()
	staged, err := executeAutoResumeRequest(ctx, autoResumeRequest{Action: "stage", Spec: spec, LastAssistant: "Next step: check the fixture."}, nil, now)
	if err != nil || staged.ID != announce.AutoResumeID(spec) || staged.Ready || staged.Outcome != "pending" {
		t.Fatalf("stage result: %+v err=%v", staged, err)
	}
	calls := 0
	readAt := spec.Binding.ResetAt.Add(time.Second)
	reader := func(context.Context, string, string) (announce.GateObservation, error) {
		calls++
		return announce.GateObservation{Agent: "claude", Account: "default", ObservedAt: readAt,
			Windows: []announce.GateWindow{{Name: "five_hour", UsedPercent: 1}}}, nil
	}
	request := autoResumeRequest{Action: "check", ID: staged.ID, Spec: spec}
	check, err := executeAutoResumeRequest(ctx, request, reader, now)
	if err != nil || check.Ready || calls != 0 {
		t.Fatal("pre-reset command probed or released")
	}
	check, err = executeAutoResumeRequest(ctx, request, reader, readAt)
	if err != nil || !check.Ready || calls != 1 {
		t.Fatalf("check=%+v err=%v calls=%d", check, err, calls)
	}
	request.Action = "release"
	released, err := executeAutoResumeRequest(ctx, request, reader, readAt)
	if err != nil || !released.Ready || released.ID != staged.ID {
		t.Fatalf("release=%+v err=%v", released, err)
	}
	request.Action = "cancel"
	cancelled, err := executeAutoResumeRequest(ctx, request, reader, readAt)
	if err != nil || cancelled.Outcome != "cancelled" {
		t.Fatalf("cancel=%+v err=%v", cancelled, err)
	}
	named, err := announce.ListNamed()
	if err != nil || len(named) != 1 || named[0].Outcome != announce.OutcomeCancelled || named[0].Message != "" {
		t.Fatalf("named=%+v err=%v", named, err)
	}
}

func TestAutoResumeCLIRejectsMalformedEnvelope(t *testing.T) {
	for _, raw := range []string{"null", "{} {}", `{"action":"stage","unexpected":1}`, `[]`, `{`} {
		var request autoResumeRequest
		err := decodeAutoResumeRequest([]byte(raw), &request)
		if raw == "null" {
			// JSON null cannot trigger an action, even if decoding succeeds.
			if err == nil {
				_, err = executeAutoResumeRequest(context.Background(), request, nil, time.Now())
			}
		}
		if err == nil {
			t.Errorf("accepted malformed envelope %q", raw)
		}
	}
	spec, now := autoResumeCLIFixture(t)
	for _, request := range []autoResumeRequest{
		{Action: "unknown", Spec: spec}, {Action: "stage", ID: "foreign", Spec: spec},
		{Action: "stage", Spec: spec, LastAssistant: strings.Repeat("x", 2401)},
		{Action: "check", Spec: spec, LastAssistant: "not accepted here"},
	} {
		if _, err := executeAutoResumeRequest(context.Background(), request, nil, now); err == nil {
			t.Error("invalid operation accepted")
		}
	}
}

func TestAutoResumeCobraProtocolAndUnattendedRefusal(t *testing.T) {
	spec, _ := autoResumeCLIFixture(t)
	raw, err := json.Marshal(autoResumeRequest{Action: "stage", Spec: spec})
	if err != nil {
		t.Fatal(err)
	}
	command, rest, err := newRootCmd().Find([]string{"announce", "auto-resume"})
	if err != nil || len(rest) != 0 || command.Name() != "auto-resume" {
		t.Fatalf("missing registry action: %v", err)
	}
	var output, diagnostics bytes.Buffer
	command.SetContext(context.Background())
	command.SetIn(bytes.NewReader(raw))
	command.SetOut(&output)
	command.SetErr(&diagnostics)
	if code := cmdAnnounceAutoResume(command, nil); code != 0 {
		t.Fatalf("stage exit=%d diagnostics=%s", code, diagnostics.String())
	}
	var response autoResumeResponse
	if err := json.Unmarshal(output.Bytes(), &response); err != nil || response.SchemaVersion != 1 || response.Result.ID == "" {
		t.Fatalf("invalid response: %s err=%v", output.String(), err)
	}
	lookup := []byte(`{"action":"lookup","lookup":{"project":"Fixture","preference_key":"Fixture\u0001tab-1","agent":"claude","account":"default","session_id":"session-1"}}`)
	id := response.Result.ID
	command.SetIn(bytes.NewReader(lookup))
	output.Reset()
	diagnostics.Reset()
	if code := cmdAnnounceAutoResume(command, nil); code != 0 {
		t.Fatalf("lookup exit=%d diagnostics=%s", code, diagnostics.String())
	}
	response = autoResumeResponse{}
	if err := json.Unmarshal(output.Bytes(), &response); err != nil || response.SchemaVersion != 1 ||
		response.Result.Intent == nil || response.Result.Intent.ID != id ||
		response.Result.Intent.Outcome != "pending" || bytes.Contains(output.Bytes(), []byte("Proceed with the next step")) {
		t.Fatalf("invalid content-free lookup response: %s err=%v", output.String(), err)
	}
	for _, marker := range []string{"COMMANDEM_PLUGIN", "COMMANDEM_AGENT_RUN"} {
		t.Run(marker, func(t *testing.T) {
			t.Setenv(marker, "1")
			command.SetIn(bytes.NewReader(raw))
			output.Reset()
			diagnostics.Reset()
			if code := cmdAnnounceAutoResume(command, nil); code != 2 || output.Len() != 0 {
				t.Fatal("unattended request accepted")
			}
		})
	}
}

func TestAutoResumeUsageReaderDoesNotHarvestOrTreatUnreadableAsFree(t *testing.T) {
	_, _ = autoResumeCLIFixture(t)
	before, err := os.ReadDir(os.Getenv("COMMANDEM_HOME"))
	if err != nil {
		t.Fatal(err)
	}
	observation, err := autoResumeGateReader(context.Background(), "claude", "default")
	if err == nil || len(observation.Windows) != 0 || !observation.ObservedAt.IsZero() {
		t.Fatal("unreadable usage became free")
	}
	after, err := os.ReadDir(os.Getenv("COMMANDEM_HOME"))
	if err != nil || len(after) != len(before) {
		t.Fatal("read-only usage check wrote state")
	}
	_, err = executeAutoResumeRequest(context.Background(), autoResumeRequest{Action: "check", ID: "missing"},
		func(context.Context, string, string) (announce.GateObservation, error) {
			return announce.GateObservation{}, errors.New("unreadable")
		}, time.Now())
	if err == nil {
		t.Fatal("unbound request reached reader")
	}
}

func TestAutoResumeCanonicalPreferenceOffOrUnreadableRefusesBeforeUsageOrWrites(t *testing.T) {
	for _, settings := range []string{"auto_resume_after_limit = false\n", "invalid = [\n"} {
		for _, action := range []string{"stage", "check", "release"} {
			t.Run(action+settings, func(t *testing.T) {
				spec, now := autoResumeCLIFixture(t)
				request := autoResumeRequest{Action: action, Spec: spec}
				if action != "stage" {
					record, err := announce.StageAutoResume(spec, "", now)
					if err != nil {
						t.Fatal(err)
					}
					request.ID = record.ID
					now = spec.Binding.ResetAt.Add(time.Second)
				}
				before, err := announce.ListDeferred()
				if err != nil {
					t.Fatal(err)
				}
				beforeJSON, err := json.Marshal(before)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(support.SettingsPath(), []byte(settings), 0o600); err != nil {
					t.Fatal(err)
				}
				calls := 0
				_, err = executeAutoResumeRequest(context.Background(), request,
					func(context.Context, string, string) (announce.GateObservation, error) {
						calls++
						return announce.GateObservation{Agent: spec.Binding.Agent, Account: "default", ObservedAt: now,
							Windows: []announce.GateWindow{{Name: "five_hour", UsedPercent: 1}}}, nil
					}, now)
				if err == nil || calls != 0 {
					t.Fatalf("disabled/unreadable settings admitted %s: err=%v usage_calls=%d", action, err, calls)
				}
				records, err := announce.ListDeferred()
				afterJSON, marshalErr := json.Marshal(records)
				if err != nil || marshalErr != nil || !bytes.Equal(beforeJSON, afterJSON) {
					t.Fatal("refused request wrote an intent")
				}
				// Cancellation must remain available even with unreadable settings,
				// including the lost-stage-response tombstone path.
				_, err = executeAutoResumeRequest(context.Background(), autoResumeRequest{Action: "cancel", ID: announce.AutoResumeID(spec), Spec: spec}, nil, now)
				if err != nil {
					t.Fatalf("settings blocked safe cancellation: %v", err)
				}
			})
		}
	}
}

// writeAutoResumeClaudeLogin records one Claude profile's sign-in. The default
// profile keeps its file beside the home directory, which is where fingerprint
// and billing readers look for ~/.claude.
func writeAutoResumeClaudeLogin(t *testing.T, name, uuid, org, billing string) {
	t.Helper()
	path := filepath.Join(os.Getenv("HOME"), ".claude.json")
	if name != agentaccount.DefaultName {
		profile, err := agentaccount.Add("claude", name)
		if err != nil {
			t.Fatal(err)
		}
		path = filepath.Join(profile.Home, ".claude.json")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(map[string]any{"oauthAccount": map[string]any{
		"accountUuid": uuid, "organizationUuid": org, "billingType": billing,
	}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
}

func writeAutoResumeUsageCache(t *testing.T, account string, at time.Time, pct int) {
	t.Helper()
	path := agents.ClaudeRealUsagePath(account)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	limits, err := json.Marshal(map[string]any{"five_hour": map[string]any{"used_percentage": pct}})
	if err != nil {
		t.Fatal(err)
	}
	body, err := json.Marshal(claudeUsageCache{
		SchemaVersion: claudeUsageCacheVersion,
		CapturedAt:    at.UTC().Format(time.RFC3339),
		Profile:       account,
		RateLimits:    limits,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, body, 0o600); err != nil {
		t.Fatal(err)
	}
}

// autoResumeResetReader is the check/release reader used at a reset: the
// production gate reader wrapped by the post-reset probe.
func autoResumeResetReader(spec announce.AutoResumeSpec, checkAt time.Time, spawns *int) announce.GateReader {
	return autoResumeProbingReader(autoResumeGateReader, spec.Binding, func(string) error {
		*spawns++
		return nil
	}, func() time.Time { return checkAt })
}

// TestAutoResumeGateUsesSameLoginPostResetCapture is the bound-profile miss:
// default's own cache is missing or older than the reset, while another
// subscription profile with the same sign-in has a post-reset capture. The
// reset check must report that capture as default's observation. A different
// fingerprint, or a credit login, must not satisfy the gate, and a bound
// capture that is already post-reset must not be replaced.
func TestAutoResumeGateUsesSameLoginPostResetCapture(t *testing.T) {
	const sharedUUID, sharedOrg = "uuid-shared-login", "org-subscription"
	// Offsets are from ResetAt. The sibling cache is always written; the bound
	// cache is written only when writeBound is set. wantSibling selects which
	// capture the reset reader must return, still attributed to default.
	check := func(t *testing.T, sibling, siblingUUID, siblingOrg, siblingBilling string, writeBound bool, boundOffset, siblingOffset time.Duration, boundPct, siblingPct int, wantReady, wantSibling bool) {
		t.Helper()
		spec, stageAt := autoResumeCLIFixture(t)
		t.Setenv("CLAUDE_CONFIG_DIR", "")
		resetAt := spec.Binding.ResetAt
		boundAt := resetAt.Add(boundOffset)
		siblingAt := resetAt.Add(siblingOffset)
		writeAutoResumeClaudeLogin(t, agentaccount.DefaultName, sharedUUID, sharedOrg, "stripe_subscription")
		writeAutoResumeClaudeLogin(t, sibling, siblingUUID, siblingOrg, siblingBilling)
		if writeBound {
			writeAutoResumeUsageCache(t, agentaccount.DefaultName, boundAt, boundPct)
		}
		writeAutoResumeUsageCache(t, sibling, siblingAt, siblingPct)
		staged, err := announce.StageAutoResume(spec, "", stageAt)
		if err != nil {
			t.Fatal(err)
		}
		checkAt := siblingAt.Add(time.Second)
		if writeBound && boundAt.After(siblingAt) {
			checkAt = boundAt.Add(time.Second)
		}
		spawns := 0
		reader := autoResumeResetReader(spec, checkAt, &spawns)
		obs, readErr := reader(context.Background(), "claude", spec.Binding.Account)
		result, err := executeAutoResumeRequest(context.Background(), autoResumeRequest{Action: "check", ID: staged.ID, Spec: spec}, reader, checkAt)
		if err != nil {
			t.Fatal(err)
		}
		if result.Ready != wantReady {
			t.Fatalf("ready=%v reason=%q observed=%s readErr=%v", result.Ready, result.Reason, result.ObservedAt.Format(time.RFC3339), readErr)
		}
		if !wantReady && !writeBound {
			return
		}
		wantObserved, wantPercent := siblingAt, float64(siblingPct)
		if !wantSibling {
			wantObserved, wantPercent = boundAt, float64(boundPct)
		}
		if readErr != nil {
			t.Fatalf("reader: %v", readErr)
		}
		if obs.Agent != "claude" || obs.Account != agentaccount.DefaultName || !obs.ObservedAt.Equal(wantObserved) {
			t.Fatalf("observation = agent %q account %q at %s, want claude/default at %s", obs.Agent, obs.Account, obs.ObservedAt.Format(time.RFC3339), wantObserved.Format(time.RFC3339))
		}
		if len(obs.Windows) != 1 || obs.Windows[0].UsedPercent != wantPercent {
			t.Fatalf("windows = %+v, want %.0f%%", obs.Windows, wantPercent)
		}
		if !result.ObservedAt.Equal(wantObserved) {
			t.Fatalf("check observed %s, want %s", result.ObservedAt.Format(time.RFC3339), wantObserved.Format(time.RFC3339))
		}
		if wantReady {
			if !strings.Contains(result.Reason, "below threshold") {
				t.Fatalf("reason = %q", result.Reason)
			}
			if spawns != 0 {
				t.Fatalf("probe spawned %d times after a post-reset observation", spawns)
			}
		}
	}

	t.Run("stale bound cache", func(t *testing.T) {
		check(t, "share", sharedUUID, sharedOrg, "stripe_subscription", true, -30*time.Second, time.Second, 100, 11, true, true)
	})
	t.Run("absent bound cache", func(t *testing.T) {
		check(t, "share", sharedUUID, sharedOrg, "stripe_subscription", false, 0, time.Second, 0, 11, true, true)
	})
	t.Run("keeps post-reset bound observation", func(t *testing.T) {
		// Bound is already after the reset. A newer same-login capture must not
		// replace it. 11% stays under the gate on the bound reading.
		check(t, "share", sharedUUID, sharedOrg, "stripe_subscription", true, time.Second, 30*time.Second, 11, 40, true, false)
	})
	t.Run("different fingerprint", func(t *testing.T) {
		check(t, "other", "uuid-other-login", "org-other", "stripe_subscription", true, -30*time.Second, time.Second, 100, 11, false, false)
	})
	t.Run("credit login", func(t *testing.T) {
		check(t, "pay", sharedUUID, sharedOrg, "prepaid", true, -30*time.Second, time.Second, 100, 11, false, false)
	})
}

func TestAutoResumeEmergencyStopRefusesAdmissionButAllowsCancel(t *testing.T) {
	for _, action := range []string{"stage", "check", "release"} {
		t.Run(action, func(t *testing.T) {
			spec, now := autoResumeCLIFixture(t)
			request := autoResumeRequest{Action: action, Spec: spec}
			if action != "stage" {
				d, err := announce.StageAutoResume(spec, "", now)
				if err != nil {
					t.Fatal(err)
				}
				request.ID = d.ID
				now = spec.Binding.ResetAt.Add(time.Second)
			}
			before, err := announce.ListDeferred()
			if err != nil {
				t.Fatal(err)
			}
			beforeJSON, _ := json.Marshal(before)
			if err := agents.RequestStop(); err != nil {
				t.Fatal(err)
			}
			calls := 0
			_, err = executeAutoResumeRequest(context.Background(), request, func(context.Context, string, string) (announce.GateObservation, error) {
				calls++
				return announce.GateObservation{Agent: "claude", Account: "default", ObservedAt: now,
					Windows: []announce.GateWindow{{UsedPercent: 1}}}, nil
			}, now)
			if err == nil || calls != 0 {
				t.Fatalf("emergency stop admitted %s: err=%v calls=%d", action, err, calls)
			}
			after, err := announce.ListDeferred()
			if err != nil {
				t.Fatal(err)
			}
			afterJSON, _ := json.Marshal(after)
			if !bytes.Equal(beforeJSON, afterJSON) {
				t.Fatal("emergency stop mutated intent")
			}
			if _, err := executeAutoResumeRequest(context.Background(), autoResumeRequest{Action: "cancel", ID: announce.AutoResumeID(spec), Spec: spec}, nil, now); err != nil {
				t.Fatalf("emergency stop prevented safe cancellation: %v", err)
			}
		})
	}
}
