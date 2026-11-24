package workflowingress

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func teamStore(t *testing.T) (Config, *Reviews, func(id string) string) {
	t.Helper()
	c := hardeningConfig(t)
	c.OperatorToken = nil
	h, reviews, err := Open(c)
	if err != nil {
		t.Fatal(err)
	}
	return c, reviews, func(id string) string {
		w := postEvent(h, c, id)
		if w.Code != 202 {
			t.Fatalf("stage %s: %d %s", id, w.Code, w.Body)
		}
		var got receipt
		json.Unmarshal(w.Body.Bytes(), &got)
		return got.ID
	}
}

func TestDecisionLeavesPendingAndKeepsReceipt(t *testing.T) {
	c, reviews, stage := teamStore(t)
	keep, decide := stage("keep"), stage("decide")
	at := time.Date(2026, 11, 24, 12, 0, 0, 0, time.UTC)

	got, err := reviews.Get(decide)
	if err != nil || got.Message != "private fixture" || got.Status != "pending_review" || got.EventID != "decide" {
		t.Fatalf("get: %+v %v", got, err)
	}
	if _, err := reviews.AddNote(decide, "looks real", "c@example.org", at); err != nil {
		t.Fatal(err)
	}
	got, err = reviews.Decide(decide, DecisionDismissed, "a@example.org", at)
	if err != nil || got.Status != DecisionDismissed || got.Review.By != "a@example.org" || len(got.Notes) != 1 {
		t.Fatalf("decide: %+v %v", got, err)
	}
	if _, err := reviews.Decide(decide, DecisionAccepted, "a@example.org", at); !errors.Is(err, ErrReviewDecided) {
		t.Fatalf("second decision: %v", err)
	}
	if _, err := reviews.AddNote(decide, "late", "c@example.org", at); !errors.Is(err, ErrReviewDecided) {
		t.Fatalf("note after decision: %v", err)
	}
	page, err := reviews.Pending(50, "")
	if err != nil || len(page.Reviews) != 1 || page.Reviews[0].ID != keep {
		t.Fatalf("pending after decision: %+v %v", page, err)
	}
	// An exact retry of a decided event still returns its original receipt.
	h, _, _ := Open(c)
	var again receipt
	json.Unmarshal(postEvent(h, c, "decide").Body.Bytes(), &again)
	if again.ID != decide {
		t.Fatalf("retry receipt %q, want %q", again.ID, decide)
	}
}

func TestReviewInputAndLookupBounds(t *testing.T) {
	_, reviews, stage := teamStore(t)
	id := stage("one")
	at := time.Now()
	for _, bad := range []string{"", "nope", strings.Repeat("0", 32), "../" + id} {
		if _, err := reviews.Get(bad); !errors.Is(err, ErrReviewNotFound) {
			t.Errorf("get %q: %v", bad, err)
		}
	}
	if _, err := reviews.Decide(id, "approved", "a@example.org", at); !errors.Is(err, ErrReviewInput) {
		t.Errorf("unknown decision: %v", err)
	}
	if _, err := reviews.AddNote(id, strings.Repeat("x", maxNoteBytes+1), "c@example.org", at); !errors.Is(err, ErrReviewInput) {
		t.Errorf("oversized note: %v", err)
	}
	for i := 0; i < maxReviewNotes; i++ {
		if _, err := reviews.AddNote(id, "n", "c@example.org", at); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := reviews.AddNote(id, "n", "c@example.org", at); !errors.Is(err, ErrReviewFull) {
		t.Errorf("note past the cap: %v", err)
	}
	if _, err := reviews.Decide(id, DecisionAccepted, "a@example.org", at); err != nil {
		t.Errorf("decision after full notes: %v", err)
	}
}

func TestDecisionKeepsUnknownFieldsAndQuarantinesCorrupt(t *testing.T) {
	c, reviews, stage := teamStore(t)
	id, bad := stage("future"), stage("bad")
	names, _ := filepath.Glob(filepath.Join(c.Dir, "*.json"))
	for _, name := range names {
		data, _ := os.ReadFile(name)
		if strings.Contains(string(data), id) {
			patched := strings.Replace(string(data), "{", `{"added_later":{"x":1},`, 1)
			os.WriteFile(name, []byte(patched), 0o600)
		} else {
			os.WriteFile(name, data[:len(data)/2], 0o600)
		}
	}
	if _, err := reviews.Decide(id, DecisionAccepted, "a@example.org", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err := reviews.Get(bad); !errors.Is(err, ErrReviewNotFound) {
		t.Fatalf("corrupt record: %v", err)
	}
	var kept, quarantined bool
	entries, _ := os.ReadDir(c.Dir)
	for _, e := range entries {
		data, _ := os.ReadFile(filepath.Join(c.Dir, e.Name()))
		kept = kept || strings.Contains(string(data), `"added_later":{"x":1}`) && strings.Contains(string(data), `"review"`)
		quarantined = quarantined || strings.HasSuffix(e.Name(), ".corrupt")
	}
	if !kept || !quarantined {
		t.Fatalf("unknown field kept=%v, corrupt quarantined=%v", kept, quarantined)
	}
}

// F8 of the 2026-11-24 security review: decided records used to count
// against the cap for ever, and team mode has no delete, so a busy or
// flooded store ended in a permanent 507. Only undecided records count now.
func TestDecidedRecordsDoNotCountAgainstTheCap(t *testing.T) {
	c := hardeningConfig(t)
	c.OperatorToken, c.MaxRecords = nil, 2
	h, reviews, err := Open(c)
	if err != nil {
		t.Fatal(err)
	}
	receiptOf := func(id string) string {
		var got receipt
		json.Unmarshal(postEvent(h, c, id).Body.Bytes(), &got)
		return got.ID
	}
	first := receiptOf("one")
	receiptOf("two")
	if w := postEvent(h, c, "three"); w.Code != 507 {
		t.Fatalf("third undecided record: %d, want 507", w.Code)
	}
	if _, err := reviews.Decide(first, DecisionDismissed, "a@example.org", time.Now()); err != nil {
		t.Fatal(err)
	}
	if w := postEvent(h, c, "three"); w.Code != 202 {
		t.Fatalf("intake after one record was decided: %d %s, want 202", w.Code, w.Body)
	}
	if w := postEvent(h, c, "four"); w.Code != 507 {
		t.Fatalf("cap on undecided records no longer holds: %d", w.Code)
	}
	// A record that cannot be parsed still counts: damage never loosens the cap.
	names, _ := filepath.Glob(filepath.Join(c.Dir, "*.json"))
	for _, name := range names {
		os.WriteFile(name, []byte(`{"review":`), 0o600)
	}
	if w := postEvent(h, c, "five"); w.Code != 507 {
		t.Fatalf("intake over unreadable records: %d, want 507", w.Code)
	}
}
