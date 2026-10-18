// Fixture controls for the actual command's pure sentinel assembly.
// The instrument was qualified before treatment; no live gather is invoked.
package main

import (
	"reflect"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/ownereye"
)

func TestOwnerEyeRenderSentinelsGatherWarning(t *testing.T) {
	fixed := time.Date(2026, 10, 18, 0, 0, 0, 0, time.UTC)
	t.Run("healthy_no_gather_errors", func(t *testing.T) {
		prior := ownereye.ScoreRenderSentinels(nil, nil)
		got := ownerEyeRenderSentinels(nil, nil, nil)
		if !reflect.DeepEqual(got, prior) || ownereye.BuildReport(fixed, got).Status != ownereye.StatusPass {
			t.Fatalf("healthy assembly changed: before=%+v after=%+v", prior, got)
		}
	})
	t.Run("delivered_warning_rolls_up", func(t *testing.T) {
		got := ownerEyeRenderSentinels(nil, nil, []string{"synthetic gather unavailable"})
		if len(got.Findings) != 1 || got.Findings[0].Name != "gather" || got.Findings[0].Status != ownereye.StatusWarn || got.Findings[0].Message != "synthetic gather unavailable" {
			t.Fatalf("INVALID warning delivery: %+v", got)
		}
		if got.Status != ownereye.StatusWarn || ownereye.BuildReport(fixed, got).Status != ownereye.StatusWarn || got.Message != "1 warning, 0 passing" {
			t.Errorf("delivered gather warning omitted from verdict/summary: %+v", got)
		}
	})
	t.Run("sentinel_failure_and_evidence_retained", func(t *testing.T) {
		claims := []ownereye.CountClaim{{Surface: "synthetic", Field: "count", Claimed: 2, Actual: 1}}
		prior := ownereye.ScoreRenderSentinels(nil, claims)
		got := ownerEyeRenderSentinels(nil, claims, []string{"synthetic partial gather"})
		if len(prior.Findings) != 1 || len(got.Findings) != 2 || !reflect.DeepEqual(got.Findings[:1], prior.Findings) {
			t.Fatalf("existing sentinel evidence lost/mutated: prior=%+v got=%+v", prior, got)
		}
		if got.Status != ownereye.StatusFail || ownereye.BuildReport(fixed, got).Status != ownereye.StatusFail || got.Message != "1 failing, 1 warning, 0 passing" {
			t.Errorf("failure precedence or mixed summary changed: %+v", got)
		}
	})
	t.Run("independent_check_failure_stays_failed", func(t *testing.T) {
		got := ownerEyeRenderSentinels(nil, nil, []string{"synthetic partial gather"})
		other := ownereye.Check{Name: "synthetic_notification", Status: ownereye.StatusFail, Message: "synthetic failure", Findings: []ownereye.Finding{{Name: "synthetic", Status: ownereye.StatusFail, Message: "synthetic failure"}}}
		report := ownereye.BuildReport(fixed, other, got)
		if got.Status != ownereye.StatusWarn || report.Status != ownereye.StatusFail || !reflect.DeepEqual(report.Checks[0], other) {
			t.Errorf("sentinel warning or independent failure misreported: %+v", report)
		}
	})
	t.Run("multiple_warning_order_and_count", func(t *testing.T) {
		got := ownerEyeRenderSentinels(nil, nil, []string{"synthetic first", "synthetic second"})
		if len(got.Findings) != 2 || got.Findings[0].Message != "synthetic first" || got.Findings[1].Message != "synthetic second" {
			t.Fatalf("INVALID multiple-warning delivery/order: %+v", got)
		}
		if got.Status != ownereye.StatusWarn || ownereye.BuildReport(fixed, got).Status != ownereye.StatusWarn || got.Message != "2 warning, 0 passing" {
			t.Errorf("multiple-warning verdict/summary stale: %+v", got)
		}
	})
	t.Run("passing_surface_findings_retained", func(t *testing.T) {
		surfaces := []ownereye.SurfaceJSON{{Surface: "synthetic", JSON: []byte(`{"title":"synthetic known name"}`)}}
		prior := ownereye.ScoreRenderSentinels(surfaces, nil)
		got := ownerEyeRenderSentinels(surfaces, nil, []string{"synthetic partial gather"})
		if len(prior.Findings) != 1 || len(got.Findings) != 2 || !reflect.DeepEqual(got.Findings[:1], prior.Findings) {
			t.Fatalf("passing scorer evidence changed: prior=%+v got=%+v", prior, got)
		}
		if got.Status != ownereye.StatusWarn || ownereye.BuildReport(fixed, got).Status != ownereye.StatusWarn || got.Message != "1 warning, 1 passing" {
			t.Errorf("mixed passing/warning summary stale: %+v", got)
		}
	})
}
