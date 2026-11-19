package operation

// Treatment-only pure tests: these use the new route API and must not be
// confused with the unchanged-source command baseline.
import (
	"bytes"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/limitpolicy"
	"github.com/CommandemAI/commandem/internal/support"
)

func routeTestBinding() RouteBinding {
	return RouteBinding{Role: "worker", Agent: "claude", Model: "sonnet", Effort: "low", Account: "work", AccountSource: "role",
		ProfileBinding: routeDigest([]byte("synthetic-profile")), ModelEvidence: routeDigest([]byte("synthetic-model-entry")),
		ModelSource: "claude-cache", ModelFetchedAt: "2026-10-23T00:00:00Z", Efforts: []string{"low", "high"}}
}

func routeTestSnapshot(t *testing.T) AuthorizedRoute {
	t.Helper()
	limits, err := limitpolicy.Resolve(support.LimitsConfig{}, support.LimitsConfig{}, limitpolicy.Session{})
	if err != nil {
		t.Fatal(err)
	}
	return AuthorizedRoute{Version: RouteVersion, Mode: RouteModeFrozen, Binding: routeTestBinding(), Limits: limits}
}

func routeTestFreeze(t *testing.T, r AuthorizedRoute) AuthorizedRoute {
	t.Helper()
	out, err := r.WithRevision()
	if err != nil {
		t.Fatalf("healthy synthetic route refused: %v", err)
	}
	if err := out.Validate(); err != nil {
		t.Fatalf("WithRevision returned an invalid healthy snapshot: %v", err)
	}
	return out
}

func TestAuthorizedRouteRevisionBindsAllFrozenFields(t *testing.T) {
	base := routeTestFreeze(t, routeTestSnapshot(t))
	again := routeTestFreeze(t, base)
	if !reflect.DeepEqual(base, again) {
		t.Fatal("identical snapshot changed its revision or values")
	}
	for _, tc := range []struct {
		name string
		edit func(*AuthorizedRoute)
	}{
		{"version", func(r *AuthorizedRoute) { r.Version++ }},
		{"mode", func(r *AuthorizedRoute) { r.Mode = RouteModeResolvedAtDispatch }},
		{"role", func(r *AuthorizedRoute) { r.Binding.Role = "research" }},
		{"agent", func(r *AuthorizedRoute) { r.Binding.Agent = "codex" }},
		{"model", func(r *AuthorizedRoute) { r.Binding.Model = "opus" }},
		{"effort", func(r *AuthorizedRoute) { r.Binding.Effort = "high" }},
		{"profile", func(r *AuthorizedRoute) { r.Binding.Account = "backup" }},
		{"profile-source", func(r *AuthorizedRoute) { r.Binding.AccountSource = "flag" }},
		{"profile-binding", func(r *AuthorizedRoute) { r.Binding.ProfileBinding = routeDigest([]byte("other-profile")) }},
		{"model-evidence", func(r *AuthorizedRoute) { r.Binding.ModelEvidence = routeDigest([]byte("other-model")) }},
		{"model-source", func(r *AuthorizedRoute) { r.Binding.ModelSource = "other-cache" }},
		{"model-stamp", func(r *AuthorizedRoute) { r.Binding.ModelFetchedAt = "2026-10-24T00:00:00Z" }},
		{"inherited-default", func(r *AuthorizedRoute) { r.Binding.InheritedDefault = true }},
		{"admitted-efforts", func(r *AuthorizedRoute) { r.Binding.Efforts = append(r.Binding.Efforts, "medium") }},
		{"limits-value", func(r *AuthorizedRoute) { r.Limits.Notify = !r.Limits.Notify }},
		{"limits-source", func(r *AuthorizedRoute) { r.Limits.Sources["notify"] = "project" }},
		{"limits-revision", func(r *AuthorizedRoute) { r.Limits.Revision = routeDigest([]byte("other-limits")) }},
		{"gate-revision", func(r *AuthorizedRoute) { r.GateRevision = routeDigest([]byte("other-gate")) }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := routeTestFreeze(t, base)
			tc.edit(&r)
			if err := r.Validate(); err == nil {
				t.Fatal("tampered frozen field retained its old valid revision")
			}
		})
	}
}

func TestAuthorizedRouteRejectsInvalidFieldsWithoutTruncation(t *testing.T) {
	for _, tc := range []struct {
		name string
		edit func(*AuthorizedRoute)
	}{
		{"unknown-version", func(r *AuthorizedRoute) { r.Version = 2 }},
		{"unknown-mode", func(r *AuthorizedRoute) { r.Mode = "future-mode" }},
		{"unknown-agent", func(r *AuthorizedRoute) { r.Binding.Agent = "gemini" }},
		{"unknown-role", func(r *AuthorizedRoute) { r.Binding.Role = "future-role" }},
		{"unknown-profile-source", func(r *AuthorizedRoute) { r.Binding.AccountSource = "future-source" }},
		{"missing-model", func(r *AuthorizedRoute) { r.Binding.Model = "" }},
		{"missing-profile", func(r *AuthorizedRoute) { r.Binding.Account = "" }},
		{"missing-model-source", func(r *AuthorizedRoute) { r.Binding.ModelSource = "" }},
		{"profile-digest", func(r *AuthorizedRoute) { r.Binding.ProfileBinding = "sha256:broken" }},
		{"model-digest", func(r *AuthorizedRoute) { r.Binding.ModelEvidence = strings.Repeat("f", 64) }},
		{"control-character", func(r *AuthorizedRoute) { r.Binding.Account = "work\nprivate" }},
		{"oversized-field", func(r *AuthorizedRoute) { r.Binding.Model = strings.Repeat("m", MaxRouteStringBytes+1) }},
		{"unknown-effort", func(r *AuthorizedRoute) { r.Binding.Effort = "medium" }},
		{"duplicate-effort", func(r *AuthorizedRoute) { r.Binding.Efforts = []string{"low", "low"} }},
		{"oversized-vocabulary", func(r *AuthorizedRoute) { r.Binding.Efforts = make([]string, MaxRouteEfforts+1) }},
		{"missing-limits-revision", func(r *AuthorizedRoute) { r.Limits.Revision = "" }},
		{"invalid-limits-action", func(r *AuthorizedRoute) { r.Limits.OnExhausted = "future-action" }},
		{"invalid-limits-duration", func(r *AuthorizedRoute) { r.Limits.WaitMax = "-1s" }},
		{"invalid-limits-window", func(r *AuthorizedRoute) { r.Limits.Windows["future-window"] = limitpolicy.Stop }},
		{"invalid-near-percent", func(r *AuthorizedRoute) { r.Limits.Near.DestinationMaxUsedPct = 101 }},
		{"unknown-limits-source", func(r *AuthorizedRoute) { r.Limits.Sources["notify"] = "future-source" }},
		{"unknown-limits-source-key", func(r *AuthorizedRoute) { r.Limits.Sources["future-key"] = "built-in" }},
		{"nonclaude-without-gate", func(r *AuthorizedRoute) { r.Binding.Agent = "codex" }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := routeTestSnapshot(t)
			tc.edit(&r)
			before, _ := json.Marshal(r)
			if _, err := r.WithRevision(); err == nil {
				t.Fatal("invalid route was accepted or silently truncated")
			}
			after, _ := json.Marshal(r)
			if !bytes.Equal(before, after) {
				t.Fatal("validation changed the caller's invalid binding")
			}
		})
	}
}

func TestAuthorizedRouteOwnsDetachedFallbackAndLimitValues(t *testing.T) {
	r := routeTestSnapshot(t)
	declared := routeTestBinding()
	declared.Account = "backup"
	r.DeclaredFallback = &declared
	r.Limits, _ = limitpolicy.Resolve(support.LimitsConfig{Failover: []string{"model:opus"}}, support.LimitsConfig{}, limitpolicy.Session{})
	next := routeTestBinding()
	next.Model = "opus"
	r.Fallbacks = []RouteBinding{next}
	frozen := routeTestFreeze(t, r)
	r.Binding.Efforts[0] = "mutated"
	r.DeclaredFallback.Account = "mutated"
	r.Fallbacks[0].Account = "mutated"
	r.Fallbacks[0].Efforts[0] = "mutated"
	r.Limits.Sources["notify"] = "mutated"
	r.Limits.Failover[0] = "account:mutated"
	if err := frozen.Validate(); err != nil {
		t.Fatalf("caller aliases changed a detached frozen route: %v", err)
	}
	data, _ := json.Marshal(frozen)
	if bytes.Contains(data, []byte("mutated")) {
		t.Fatal("snapshot retained a mutable caller alias")
	}
	changed := routeTestFreeze(t, frozen)
	changed.Fallbacks[0].Model = "sonnet"
	if err := changed.Validate(); err == nil {
		t.Fatal("fallback mutation retained valid snapshot evidence")
	}
	changed = routeTestFreeze(t, frozen)
	changed.DeclaredFallback.Account = "different"
	if err := changed.Validate(); err == nil {
		t.Fatal("declared fallback mutation retained valid snapshot evidence")
	}
	missing := routeTestSnapshot(t)
	missing.Limits, _ = limitpolicy.Resolve(support.LimitsConfig{Failover: []string{"model:opus"}}, support.LimitsConfig{}, limitpolicy.Session{})
	if _, err := missing.WithRevision(); err == nil {
		t.Fatal("declared ordered failover silently disappeared")
	}
}

func TestAuthorizedRouteResolvedHintMakesNoFrozenGuarantee(t *testing.T) {
	r := AuthorizedRoute{Version: RouteVersion, Mode: RouteModeResolvedAtDispatch, Binding: RouteBinding{Agent: "gemini"}}
	healthy := routeTestFreeze(t, r)
	if healthy.Binding.Agent != "gemini" || healthy.Binding.Model != "" {
		t.Fatal("late-resolution hint changed")
	}
	for _, agent := range []string{"claude", "codex", "Claude", "CODEX"} {
		t.Run("editable-agent-"+agent, func(t *testing.T) {
			bad := r
			bad.Binding.Agent = agent
			if _, err := bad.WithRevision(); err == nil {
				t.Fatal("editable provider bypassed frozen consent via late-resolution mode")
			}
		})
	}
	for _, tc := range []struct {
		name string
		edit func(*AuthorizedRoute)
	}{
		{"model", func(r *AuthorizedRoute) { r.Binding.Model = "not-frozen" }},
		{"profile", func(r *AuthorizedRoute) { r.Binding.Account = "not-frozen" }},
		{"evidence", func(r *AuthorizedRoute) { r.Binding.ModelEvidence = routeDigest([]byte("not-frozen")) }},
		{"limits", func(r *AuthorizedRoute) { r.Limits.OnExhausted = limitpolicy.Stop }},
		{"gate", func(r *AuthorizedRoute) { r.GateRevision = routeDigest([]byte("not-frozen")) }},
		{"fallback", func(r *AuthorizedRoute) { r.Fallbacks = []RouteBinding{routeTestBinding()} }},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bad := r
			tc.edit(&bad)
			if _, err := bad.WithRevision(); err == nil {
				t.Fatal("late-resolution hint implied an unvalidated frozen field")
			}
		})
	}
}

func TestRouteSelectionRevisionExcludesOnlyProjectionAndOutcomes(t *testing.T) {
	lane := Lane{ID: "s0-l1", Project: "synthetic", MissionRef: "synthetic@m-0000000a", Task: "synthetic work", Agent: "claude", Model: "sonnet", Account: "work", State: LanePlanned}
	first := RouteSelectionRevision(lane)
	decorated := lane
	decorated.RouteRevision = first
	decorated.RouteMode = RouteModeFrozen
	decorated.AuthorizedRoute = &AuthorizedRoute{}
	decorated.RouteEscalationRefusals = 3
	decorated.State = LaneDispatched
	decorated.RunID = "synthetic-run"
	decorated.Err = "synthetic error"
	if RouteSelectionRevision(decorated) != first {
		t.Fatal("projection/authorization/outcome fields changed the draft-selection revision")
	}
	for _, tc := range []struct {
		name string
		edit func(*Lane)
	}{
		{"lane-id", func(l *Lane) { l.ID = "s0-l2" }},
		{"project", func(l *Lane) { l.Project = "other" }},
		{"mission", func(l *Lane) { l.MissionRef = "synthetic@m-0000000b" }},
		{"task", func(l *Lane) { l.Task = "other work" }},
		{"agent", func(l *Lane) { l.Agent = "codex" }},
		{"model", func(l *Lane) { l.Model = "opus" }},
		{"profile", func(l *Lane) { l.Account = "backup" }},
		{"theater", func(l *Lane) { l.Theater = "web-presence" }},
		{"gate-revision", func(l *Lane) {
			l.GateContract = &gatecontract.GateContract{Revision: routeDigest([]byte("different-gate"))}
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			other := lane
			tc.edit(&other)
			if RouteSelectionRevision(other) == first {
				t.Fatal("edited selection retained stale revision")
			}
		})
	}
}

func TestOperationFrozenRoutesValidateWithoutManufacturingLegacyEvidence(t *testing.T) {
	fresh := func() *Operation {
		op := New("synthetic route validation", "", time.Date(2026, 10, 23, 0, 0, 0, 0, time.UTC))
		op.Stages = []Stage{{Index: 0, Lanes: []Lane{{ID: "s0-l1", Project: "synthetic", MissionRef: "synthetic@m-0000000a", Task: "synthetic work", Agent: "claude", Model: "sonnet", Account: "work", State: LanePlanned}}}}
		return op
	}
	legacy := fresh()
	legacy.SchemaVersion = 4
	legacy.Status = StatusScheduled
	if err := legacy.Validate(); err != nil {
		t.Fatalf("legacy inspection no longer reads: %v", err)
	}
	data, _ := json.Marshal(legacy)
	if bytes.Contains(data, []byte("authorized_route")) || bytes.Contains(data, []byte("route_version")) || bytes.Contains(data, []byte("route_escalation_refusals")) {
		t.Fatal("legacy JSON acquired invented route evidence")
	}
	if CurrentSchemaVersion != 5 {
		t.Fatal("new route authorization lacks schema-5 downgrade ceiling")
	}
	newer := fresh()
	newer.SchemaVersion = CurrentSchemaVersion + 1
	if err := newer.Validate(); !errors.Is(err, ErrNewerSchema) {
		t.Fatalf("newer record no longer refuses execution/write: %v", err)
	}
	missing := fresh()
	missing.RouteVersion = RouteVersion
	missing.Status = StatusScheduled
	if err := missing.Validate(); err == nil {
		t.Fatal("new route authorization admitted a planned lane without snapshot")
	}
	legacyDraft := fresh()
	legacyDraft.RouteVersion = RouteVersion
	if err := legacyDraft.Validate(); err != nil {
		t.Fatalf("editable unbound draft refused: %v", err)
	}
	bound := fresh()
	bound.RouteVersion = RouteVersion
	bound.Status = StatusScheduled
	r := routeTestFreeze(t, routeTestSnapshot(t))
	lane := &bound.Stages[0].Lanes[0]
	lane.AuthorizedRoute = &r
	lane.RouteMode = RouteModeFrozen
	lane.RouteRevision = RouteSelectionRevision(*lane)
	if err := bound.Validate(); err != nil {
		t.Fatalf("valid authorized synthetic record refused: %v", err)
	}
	lane.Model = "opus"
	if err := bound.Validate(); err == nil {
		t.Fatal("changed saved selection retained stale revision")
	}
	lane.Model = "sonnet"
	lane.RouteEscalationRefusals = -1
	if err := bound.Validate(); err == nil {
		t.Fatal("negative escalation-refusal count accepted")
	}
	lane.RouteEscalationRefusals = 0
	lane.Task = strings.Repeat("x", MaxTaskBytes+1)
	lane.RouteRevision = RouteSelectionRevision(*lane)
	if err := bound.Validate(); err == nil {
		t.Fatal("frozen task could be silently truncated after validation")
	}
}
