package admiral

import (
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/squadron"
)

// T19 wakes only for a done or closed report line. The producer used to pass
// only the first line, so a batch that led with a stale line and held a done
// line later never woke. FromView must hand the rules every line.
func TestReportBatchWithStaleFirstThenDoneStillWakesT19(t *testing.T) {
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
	got := t19(batch("mixed", "beta-docs is stale, silent 16m", "ec2-go is done (runner found)"))
	if len(got) != 1 {
		t.Fatalf("a stale-first batch with a later done line must wake once: %d", len(got))
	}
	if !strings.Contains(got[0].Evidence, "beta-docs is stale") {
		t.Fatalf("the stale line must ride along as context: %q", got[0].Evidence)
	}
	// Control: stale-only stays quiet through the same path.
	if got := t19(batch("stale", "beta-docs is stale, silent 16m", "x joined 21m0s ago and never beat")); len(got) != 0 {
		t.Fatalf("a stale-only batch must not wake: %+v", got)
	}
}
