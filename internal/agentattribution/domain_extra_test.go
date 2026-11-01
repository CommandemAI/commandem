package agentattribution

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
)

func extraObservation(raw string, version VersionEvidence) Observation {
	return NewObservation(Claude, User, Installed, version, Snapshot{
		location: LocationID{nonce: [32]byte{1}},
		token:    SnapshotToken{nonce: [32]byte{2}},
		state:    FilePresent, document: []byte(raw),
	})
}

func extraApplyRequest() ApplyRequest {
	return ApplyRequest{Agent: Claude, Scope: User, AgentExplicit: true, ScopeExplicit: true}
}

func TestExtraAttributionDomainForgedSupportDoesNotAdmitVersion(t *testing.T) {
	for _, tc := range []struct {
		name    string
		version VersionEvidence
	}{
		{"old", VersionEvidence{State: Known, Version: Version{2, 0, 61}, Support: Supported}},
		{"unknown", VersionEvidence{State: Unknown, Version: Version{99, 0, 0}, Support: Supported}},
		{"prerelease", VersionEvidence{State: Known, Version: Version{99, 0, 0}, Prerelease: true, Support: Supported}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			p, err := NewService().Plan(context.Background(), extraApplyRequest(), extraObservation(`{"attribution":{"commit":"text","pr":"text"}}`, tc.version))
			if err == nil && p.Disposition != PlanRefused {
				t.Fatalf("caller-supplied supported flag admitted unverified version: disposition=%s", p.Disposition)
			}
		})
	}
}

func TestExtraAttributionDomainWholeFalseBoundaryOpposites(t *testing.T) {
	for _, tc := range []struct {
		version   string
		unchanged bool
	}{
		{"2.1.280", false}, {"2.1.281", true}, {"3.0.0", true}, {"unknown", false},
	} {
		t.Run(tc.version, func(t *testing.T) {
			raw := "{\n  \"attribution\": false, \"opaque\":900719925474099312345678901\n}\n"
			p, err := NewService().Plan(context.Background(), extraApplyRequest(), extraObservation(raw, ParseVersion([]byte(tc.version))))
			if tc.unchanged {
				if err != nil || p.Disposition != AlreadyDisabled || len(p.ChangedKeys) != 0 {
					t.Fatalf("supported whole false must remain unchanged: disposition=%s err=%v", p.Disposition, err)
				}
				if len(p.plan.replacement) != 0 && string(p.plan.replacement) != raw {
					t.Fatal("whole false no-op rewrote original bytes")
				}
			} else if err == nil && p.Disposition != PlanRefused {
				t.Fatalf("unverified whole false shape admitted: %s", p.Disposition)
			}
		})
	}
}

func TestExtraAttributionDomainOpaqueSpansSurvivePlan(t *testing.T) {
	const raw = "{\n\t\"opaque\": {\"large\":900719925474099312345678901,\"exponent\":1.2300e+99,\"negativeZero\":-0},\n\t\"attribution\": {\"sessionUrl\":false,\"commit\":\"PRIVATE_COMMIT_SENTINEL\",\"pr\":\"PRIVATE_PR_SENTINEL\",\"future\":[\"OPAQUE_VALUE\",42]},\n\t\"includeCoAuthoredBy\":true\n}\n"
	p, err := NewService().Plan(context.Background(), extraApplyRequest(), extraObservation(raw, ParseVersion([]byte("2.1.281"))))
	if err != nil || p.Disposition != WouldChange {
		t.Fatalf("valid selected plan refused: disposition=%s err=%v", p.Disposition, err)
	}
	want := strings.ReplaceAll(strings.ReplaceAll(raw, "PRIVATE_COMMIT_SENTINEL", ""), "PRIVATE_PR_SENTINEL", "")
	if string(p.plan.replacement) != want {
		t.Fatal("plan changed bytes outside the two selected string spans")
	}
	if len(p.ChangedKeys) != 2 {
		t.Fatalf("expected two fixed changed-key names, got %v", p.ChangedKeys)
	}
	for _, key := range p.ChangedKeys {
		if key != "attribution.commit" && key != "attribution.pr" {
			t.Fatalf("unexpected changed key %q", key)
		}
	}
}

func TestExtraAttributionDomainReportNeverExportsOpaqueValues(t *testing.T) {
	const raw = `{"attribution":{"commit":"PRIVATE_TEXT_SENTINEL","pr":"/synthetic/private/SECRET_PATH"},"apiKey":"SECRET_TOKEN_SENTINEL"}`
	obs := extraObservation(raw, ParseVersion([]byte("2.1.281")))
	report, err := NewService().Observe(context.Background(), Request{Agents: []Agent{Claude}, Scope: User}, []Observation{obs})
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"PRIVATE_TEXT_SENTINEL", "/synthetic/private", "SECRET_PATH", "SECRET_TOKEN_SENTINEL", "apiKey"} {
		if strings.Contains(string(b), secret) {
			t.Fatalf("public report exposed private value/key %q", secret)
		}
	}
	if len(report.Items) != 1 || report.Items[0].Commit.Configured != ConfigCustom || report.Items[0].PR.Configured != ConfigCustom {
		t.Fatal("private values must be classified as custom without being exported")
	}
	if report.Items[0].Commit.Effective != EffectiveUnknown || report.Items[0].PR.Effective != EffectiveUnknown {
		t.Fatal("configured observations cannot establish effective behavior")
	}
}

type extraStoreSpy struct{ commits int }

func (*extraStoreSpy) Read(context.Context, LocationID, ReadLimits) (Snapshot, error) {
	panic("unexpected read")
}
func (s *extraStoreSpy) Commit(context.Context, EditPlan) (ApplyOutcome, error) {
	s.commits++
	return ApplyOutcome{State: Applied}, nil
}

func TestExtraAttributionDomainPublicPlanCannotReachStore(t *testing.T) {
	for _, result := range []PlanResult{
		{}, {Disposition: WouldChange, ChangedKeys: []string{"attribution.commit"}},
		{Disposition: AlreadyDisabled},
	} {
		store := &extraStoreSpy{}
		out, err := NewService().Apply(context.Background(), store, result)
		if store.commits != 0 || (err == nil && out.State != Refused) {
			t.Fatalf("public result forged a store transaction: commits=%d state=%s", store.commits, out.State)
		}
	}
}
