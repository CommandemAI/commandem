package agents

import "strings"

// ReceiptCompleted reports whether a run's stop reason means it FINISHED its
// goal (the AUTOPILOT_DONE sentinel / a passed --verify / an --until check)
// vs. hit a cap or was killed. Best-effort over the free-text reason.
//
// This is the ONE success definition every Receipt.Reason consumer should
// share. It used to live only as cmd/commandem's unexported
// `receiptCompleted` (queue --receipts' completed count); internal/activity's
// Gather/GatherProject and cmd/commandem's remote fleet-receipt fold-in each
// re-derived their OWN, narrower check (`Reason == "done"` exact-match) for
// the feed's `ok`/`significance` fields. Moved here so all three read the
// same definition (Mission: m-6719091c, committee audit 2026-10-29): a real
// receipts.jsonl sample measured "verified" at 44.4% of finished runs and
// literal "done" at only 2.6%, so the exact-match check was mislabeling the
// overwhelming majority of real completions as attention-worthy failures in
// the activity feed and project news.
//
// NOT the same contract as cmd/commandem's `weekReceiptCompleted` (the
// weekly-digest "verified completions" rollup): that one additionally
// excludes a Graded=="fail" receipt and matches Reason by EXACT value
// ("completed"/"sentinel"/"verified"), a deliberately stricter classifier
// for a different, already-tested surface. Left alone here; unifying it is
// a separate, owner-reviewed decision, not folded into this fix.
func ReceiptCompleted(reason string) bool {
	r := strings.ToLower(reason)
	return strings.Contains(r, "done") || strings.Contains(r, "verified") ||
		strings.Contains(r, "until") || strings.Contains(r, "goal met")
}
