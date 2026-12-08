package admiral

import (
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/squadron"
)

// T19 no longer wakes the Admiral (the lead already holds the receipt). FromView
// still hands the rules every line, and no batch shape escalates.
func TestReportBatchNeverWakesT19(t *testing.T) {
	at := time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)
	batch := func(id string, lines ...string) squadron.View {
		return squadron.View{ID: "sq-1", Title: "job", Project: "P", Open: true,
			ReportBatches: []squadron.ReportBatch{{ID: id, At: at.Add(-time.Minute), Lines: lines}}}
	}
	t19 := func(v squadron.View) []rules.AdmiralEscalation {
		snap := rules.AdmiralSnapshot{Now: at, Squadrons: []rules.AdmSquadron{FromView(v, nil, nil)}}
		var out []rules.AdmiralEscalation
		for _, e := range rules.EvaluateAdmiral(snap) {
			if e.Trigger == "T19" {
				out = append(out, e)
			}
		}
		return out
	}
	for _, b := range []squadron.View{
		batch("mixed", "beta-docs is stale, silent 16m", "ec2-go is done (runner found)"),
		batch("stale", "beta-docs is stale, silent 16m", "x joined 21m0s ago and never beat"),
	} {
		if got := t19(b); len(got) != 0 {
			t.Fatalf("a receipt batch must not wake the Admiral: %+v", got)
		}
	}
}
