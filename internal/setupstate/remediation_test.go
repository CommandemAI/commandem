package setupstate

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Pure fixtures need platform-native absolute roots, like the real registry;
// the older shared /fixture helper is not absolute on Windows.
func setupRemediationProfile(t *testing.T, agent, name string) AgentProfile {
	t.Helper()
	p := testSetupProfile(agent, name)
	p.Profile.Home = filepath.Join(t.TempDir(), "synthetic-profile")
	return p
}

// Decode the existing public projection rather than naming a proposed field:
// the missing-field baseline must compile and fail semantically.
func remediationProjection(t *testing.T, profile AgentProfile, probe ProbeResult, receipts []UseEvidence, wantState string) map[string]any {
	t.Helper()
	now := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	report, err := Inventory(context.Background(), InventoryRequest{Now: now}, InventoryDependencies{
		Profiles: []AgentProfile{profile},
		Probe:    func(context.Context, AgentProfile) ProbeResult { return probe }, Receipts: receipts,
	})
	if err != nil || len(report.Items) != 1 || report.Items[0].State != wantState {
		t.Fatalf("INVALID state delivery: err=%v items=%+v want=%s", err, report.Items, wantState)
	}
	data, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	var wire struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(data, &wire); err != nil || len(wire.Items) != 1 {
		t.Fatalf("INVALID JSON delivery: %v", err)
	}
	return wire.Items[0]
}

func TestSetupRemediationSignedOutTargetsExactProfile(t *testing.T) {
	no := false
	for _, agent := range []string{"claude", "codex"} {
		for _, name := range []string{"work", "Work.1"} {
			t.Run(agent+"/"+name, func(t *testing.T) {
				profile := setupRemediationProfile(t, agent, name)
				item := remediationProjection(t, profile, ProbeResult{LoggedIn: &no}, nil, "needs_setup")
				want := "commandem account --agent " + agent + " login " + name
				if item["fix"] != want {
					t.Errorf("profile-scoped fix = %v, want %q", item["fix"], want)
				}
			})
		}
	}
}

func TestSetupRemediationLastUseTargetsOnlyFailedProfile(t *testing.T) {
	yes := true
	now := time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)
	for _, agent := range []string{"claude", "codex"} {
		for _, exact := range []bool{true, false} {
			t.Run(agent+"/exact="+map[bool]string{true: "true", false: "false"}[exact], func(t *testing.T) {
				account, state := "personal", "ok"
				if exact {
					account, state = "Work.1", "needs_attention"
				}
				item := remediationProjection(t, setupRemediationProfile(t, agent, "Work.1"), ProbeResult{LoggedIn: &yes},
					[]UseEvidence{{Agent: agent, Account: account, AccountSource: "flag", At: now, AuthFailed: true}}, state)
				if exact {
					if want := "commandem account --agent " + agent + " login Work.1"; item["fix"] != want {
						t.Errorf("attributable failure fix = %v, want %q", item["fix"], want)
					}
				} else if fix, ok := item["fix"]; ok && fix != "" {
					t.Errorf("another profile's failure manufactured fix: %v", fix)
				}
			})
		}
	}
}

func TestSetupRemediationUnknownAndHealthyNeverInventLogin(t *testing.T) {
	yes := true
	configured := true
	for _, tc := range []struct {
		name, agent, state string
		result             ProbeResult
	}{
		{"healthy", "claude", "ok", ProbeResult{LoggedIn: &yes}},
		{"unknown", "codex", "unknown", ProbeResult{}},
		{"timeout", "claude", "unknown", ProbeResult{Reason: "probe_timeout"}},
		{"cancelled", "codex", "unknown", ProbeResult{Reason: "probe_cancelled"}},
		{"failed", "claude", "unknown", ProbeResult{Reason: "probe_failed"}},
		{"unavailable", "codex", "unknown", ProbeResult{Reason: "probe_unavailable"}},
		{"invalid_output", "claude", "unknown", ProbeResult{Reason: "probe_output_invalid"}},
		{"gemini_config_only", "gemini", "unknown", ProbeResult{Configured: &configured, Reason: "profile_configured"}},
		{"unsupported_oauth", "gemini", "unknown", ProbeResult{Reason: "oauth_client_unsupported"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			item := remediationProjection(t, setupRemediationProfile(t, tc.agent, "Work.1"), tc.result, nil, tc.state)
			if fix, ok := item["fix"]; ok && fix != "" {
				t.Errorf("%s manufactured sign-in certainty: %v", tc.name, fix)
			}
		})
	}
}

func TestSetupRemediationUnsafeOrInheritedIdentityNeverTargetsLogin(t *testing.T) {
	no := false
	for _, tc := range []struct {
		name, profile, home string
		inherited           bool
	}{
		{"unsafe_space", "work profile", "/fixture/work", false},
		{"unsafe_flag", "--other", "/fixture/work", false},
		{"unsafe_shell", "work;echo", "/fixture/work", false},
		{"unknown_env", "env", "/fixture/work", false},
		{"missing_named_home", "work", "", false},
		{"inherited_default", "default", "/fixture/inherited", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			profile := setupRemediationProfile(t, "claude", tc.profile)
			profile.Profile.Home, profile.InheritedDefault = tc.home, tc.inherited
			item := remediationProjection(t, profile, ProbeResult{LoggedIn: &no}, nil, "needs_setup")
			if fix, ok := item["fix"]; ok && strings.TrimSpace(fix.(string)) != "" {
				t.Errorf("unproved/unsafe identity manufactured targeted fix: %v", fix)
			}
		})
	}
}

func TestSetupRemediationTextIsSuggestedManualAction(t *testing.T) {
	no, yes := false, true
	for _, tc := range []struct {
		name     string
		loggedIn *bool
		want     bool
	}{
		{"signed_out", &no, true},
		{"healthy", &yes, false},
		{"unknown", nil, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			report, err := Inventory(context.Background(), InventoryRequest{Now: time.Date(2026, 10, 17, 12, 0, 0, 0, time.UTC)}, InventoryDependencies{
				Profiles: []AgentProfile{setupRemediationProfile(t, "claude", "Work.1")},
				Probe:    func(context.Context, AgentProfile) ProbeResult { return ProbeResult{LoggedIn: tc.loggedIn} },
			})
			if err != nil {
				t.Fatalf("INVALID text fixture: %v", err)
			}
			line := "Suggested manual action: commandem account --agent claude login Work.1"
			if got := strings.Contains(report.Text(), line); got != tc.want {
				t.Errorf("suggested-action text present=%v, want %v", got, tc.want)
			}
			if !strings.Contains(report.Text(), "permissions and other kinds not checked") {
				t.Error("existing agent-only scope disclosure lost")
			}
		})
	}
}
