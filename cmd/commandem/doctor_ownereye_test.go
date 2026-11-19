package main

// Mission m-ac920c5c task t-3c348eb0 ("one number for needs you"): the owner
// saw the menubar bell badge read 99+/146 while the Review Inbox pane read
// 43 at the same moment. MEASURING every surface's count source (see this
// unit's commit body for the full table) found the bell is a genuinely
// BROADER, client-local-filtered union (approvals + non-approval inbox
// items + uncovered project attention + fleet runs + update/denial sources,
// then filtered by locally dismissed/seen state and per-category
// preferences no Go process can see) -- not the same count as `commandem
// inbox`'s actionable review queue by a different name. Converging them
// into one number would be dishonest about what each counts.
//
// What WAS a real, closeable gap: nothing guaranteed the two
// independently-computed Go numbers that SHOULD agree -- `status --json`'s
// new summary.review_total (cmd/commandem/inbox.go's reviewQueueTotal) and
// `commandem inbox --json`'s total -- actually stayed in lockstep as each
// evolves. gatherOwnerEyeCountClaims' new "status:summary.review_total_vs_
// inbox.total" claim (doctor_ownereye.go) is that render-sentinel style
// regression gate, reusing the EXISTING doctor --owner-eye count/list
// disagreement mechanism (internal/ownereye.ScoreCountConsistency) CLAUDE.md
// already documents rather than inventing a parallel one.
//
// TestGatherOwnerEyeCountClaims_ReviewTotalVsInboxTotal is the fixture this
// test file was missing entirely (no cmd/commandem/doctor_ownereye_test.go
// existed before this unit -- only the pure internal/ownereye scorers had
// direct tests; the impure gathering layer here did not).

import (
	"strconv"
	"testing"

	"github.com/CommandemAI/commandem/internal/ownereye"
)

func TestGatherOwnerEyeCountClaims_ReviewTotalVsInboxTotal(t *testing.T) {
	statusJSON := func(reviewTotal int) []byte {
		return []byte(`{"summary":{"attention":1,"attention_projects":["Commandem"],"review_total":` +
			strconv.Itoa(reviewTotal) + `}}`)
	}
	inboxJSON := `{"total":4,"by_kind":{"blocked":3,"killed":1},"items":[` +
		`{"kind":"blocked","project":"Commandem"},` +
		`{"kind":"blocked","project":"Commandem"},` +
		`{"kind":"blocked","project":"Pathem-codex"},` +
		`{"kind":"killed","project":"Pathem"}` +
		`]}`

	t.Run("GREEN: status.review_total matches inbox.total", func(t *testing.T) {
		surfaces := []ownerEyeSurface{
			{name: "status", raw: statusJSON(4)},
			{name: "inbox", raw: []byte(inboxJSON)},
		}
		claims := gatherOwnerEyeCountClaims(surfaces)
		claim := findClaim(t, claims, "status", "summary.review_total_vs_inbox.total")
		if claim.Claimed != 4 || claim.Actual != 4 {
			t.Fatalf("claim = %+v, want Claimed=Actual=4", claim)
		}
		findings := ownereye.ScoreCountConsistency(claims)
		for _, f := range findings {
			if f.Name == "status:summary.review_total_vs_inbox.total" && f.Status != ownereye.StatusPass {
				t.Fatalf("matching review_total/inbox.total should PASS: %+v", f)
			}
		}
	})

	t.Run("RED: status.review_total drifts from inbox.total", func(t *testing.T) {
		// 99 mirrors the shape of the owner's real report (a bell-sized
		// number far above the inbox's 43) -- not a magic number, a stand-in
		// for "one of the two call sites changed its cutoff/kind/noPRs
		// without the other" producing exactly the symptom reported.
		surfaces := []ownerEyeSurface{
			{name: "status", raw: statusJSON(99)},
			{name: "inbox", raw: []byte(inboxJSON)},
		}
		claims := gatherOwnerEyeCountClaims(surfaces)
		claim := findClaim(t, claims, "status", "summary.review_total_vs_inbox.total")
		if claim.Claimed != 99 || claim.Actual != 4 {
			t.Fatalf("claim = %+v, want Claimed=99 Actual=4", claim)
		}
		findings := ownereye.ScoreCountConsistency(claims)
		found := false
		for _, f := range findings {
			if f.Name != "status:summary.review_total_vs_inbox.total" {
				continue
			}
			found = true
			if f.Status != ownereye.StatusFail {
				t.Fatalf("a drifted review_total/inbox.total should FAIL: %+v", f)
			}
			if f.Fix == "" {
				t.Fatal("failing finding carries no fix")
			}
		}
		if !found {
			t.Fatal("expected a status:summary.review_total_vs_inbox.total finding")
		}
	})

	t.Run("status surface absent: no cross-surface claim, inbox self-claims still run", func(t *testing.T) {
		surfaces := []ownerEyeSurface{
			{name: "inbox", raw: []byte(inboxJSON)},
		}
		claims := gatherOwnerEyeCountClaims(surfaces)
		for _, c := range claims {
			if c.Surface == "status" {
				t.Fatalf("no status surface was gathered; unexpected claim %+v", c)
			}
		}
		findClaim(t, claims, "inbox", "total_vs_items")
		findClaim(t, claims, "inbox", "total_vs_by_kind")
	})
}

func findClaim(t *testing.T, claims []ownereye.CountClaim, surface, field string) ownereye.CountClaim {
	t.Helper()
	for _, c := range claims {
		if c.Surface == surface && c.Field == field {
			return c
		}
	}
	t.Fatalf("no claim found for surface=%q field=%q in %+v", surface, field, claims)
	return ownereye.CountClaim{}
}
