package health

import (
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/CommandemAI/commandem/internal/support"
)

const fullSuiteCheck = "full_suite"

// fullSuiteStaleAfter is how old last_green may get before the nightly is
// called stale: the 03:00 run plus one missed night and half a day.
const fullSuiteStaleAfter = 36 * time.Hour

// checkFullSuite reports the nightly full suite as a HEALTH signal, not a
// push gate (owner decision 2026-12-10: pre-push tests only what is pushed).
// Trigger: a push was refused on a 124 h stale full suite under load. Change:
// the push hook no longer refuses on it; a red, stale or inconclusive nightly
// shows here (and so on the Bridge) instead. Reads the ledger written by
// scripts/git-hooks/background-suite.sh; skips when there is none.
func checkFullSuite(dir string) Result {
	return checkFullSuiteAt(dir, support.Path("prepush-full-suite.json"), time.Now())
}

func checkFullSuiteAt(dir, ledger string, now time.Time) Result {
	r := Result{Name: fullSuiteCheck, Status: StatusSkip}
	if _, err := os.Stat(dir + "/scripts/git-hooks/background-suite.sh"); err != nil {
		r.StatusReason = ReasonNotConfigured
		r.Message = "no full-suite ledger for this project"
		return r
	}
	raw, err := os.ReadFile(ledger)
	if err != nil {
		r.StatusReason = ReasonStale
		r.Message = "no full-suite run recorded yet"
		return r
	}
	var d struct {
		LastGreen *struct {
			At string `json:"at"`
		} `json:"last_green"`
		LastRun *struct {
			Result string `json:"result"`
			At     string `json:"at"`
			Log    string `json:"log"`
		} `json:"last_run"`
	}
	if json.Unmarshal(raw, &d) != nil {
		r.Message = "full-suite ledger unreadable"
		return r
	}
	hint := "see the nightly log; pushes are not blocked by this (they test only what they push)"
	if d.LastRun != nil && d.LastRun.Result == "fail" {
		r.Status = StatusFail
		r.Message = "latest full suite run FAILED (" + d.LastRun.At + ")"
		if d.LastRun.Log != "" {
			r.Message += ": " + d.LastRun.Log
		}
		r.FixHint = hint
		return r
	}
	if d.LastRun != nil && d.LastRun.Result == "inconclusive" {
		r.StatusReason = ReasonStale
		r.Message = "latest full suite run was inconclusive (killed or no verdict) (" + d.LastRun.At + ")"
		r.FixHint = hint
		return r
	}
	if d.LastGreen == nil {
		r.StatusReason = ReasonStale
		r.Message = "no green full suite run recorded"
		r.FixHint = hint
		return r
	}
	at, err := time.Parse(time.RFC3339, d.LastGreen.At)
	if err != nil {
		r.Message = "full-suite last_green time unreadable"
		return r
	}
	if age := now.Sub(at); age > fullSuiteStaleAfter {
		r.StatusReason = ReasonStale
		r.Message = fmt.Sprintf("last green full suite is %dh old (limit %dh)", int(age.Hours()), int(fullSuiteStaleAfter.Hours()))
		r.FixHint = hint
		return r
	}
	r.Status = StatusPass
	r.Message = "full suite green " + d.LastGreen.At
	return r
}
