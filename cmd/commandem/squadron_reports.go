package main

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/squadron"
)

// Squadron reports (Mission m-fbb93b26): member done, stale, never-beat and
// squadron close reach the lead lane's chat as ONE batched receipt per flush.
// Each recorded receipt is also the Lookout's single wake for that batch (T19).
// Beats never message the lead.

// squadronReportSend delivers one receipt to the lead lane's chat. A variable
// so tests count deliveries without spawning commandem.
var squadronReportSend = func(address, project, text string) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	out, err := exec.Command(exe, "announce", "--to", address, "--yes", project, text).CombinedOutput()
	if err != nil {
		return fmt.Errorf("%v: %s", err, strings.TrimSpace(string(out)))
	}
	return nil
}

// squadronCloseWithReceipt records a direct close receipt inside the same
// store update as the close, so a sweep cannot claim it first. The caller
// address must come from authenticated chat process ancestry.
func squadronCloseWithReceipt(s *squadron.Squadron, now time.Time, deps squadron.Deps, callerAddress string) ([]string, string, error) {
	live, err := s.CloseWith(now, deps)
	if err != nil || callerAddress == "" {
		return live, "", err
	}
	leadAddress, _, why := squadronLeadAddress(s)
	if why != "" || leadAddress != callerAddress {
		return live, "", nil
	}
	items := squadron.PendingReports(s, squadron.Derive(s, now, deps), now)
	if len(items) == 0 {
		return live, "", nil
	}
	s.RecordReport(items, now)
	return live, squadron.RenderReport(s, items), nil
}

// squadronFlushReports sends the unreported events of one squadron as a single
// receipt when due. The batch is recorded under the store lock before the send
// (at most once across racing flushers) and reopened if the send fails.
func squadronFlushReports(id string, now time.Time, deps squadron.Deps) (sent bool, err error) {
	st := squadron.Open()
	sq, err := st.Load(id)
	if err != nil || sq.SchemaVersion > squadron.CurrentSchemaVersion {
		return false, err
	}
	if items := squadron.PendingReports(sq, squadron.Derive(sq, now, deps), now); !squadron.ReportDue(items, now) {
		return false, nil
	}
	address, _, why := squadronLeadAddress(sq)
	if why != "" {
		return false, nil // no reachable lead; keep the events pending
	}
	var batch squadron.ReportBatch
	var text string
	err = st.Update(id, func(cur *squadron.Squadron) error {
		items := squadron.PendingReports(cur, squadron.Derive(cur, now, deps), now)
		if !squadron.ReportDue(items, now) {
			return squadron.ErrSkipWrite
		}
		batch = cur.RecordReport(items, now)
		text = squadron.RenderReport(cur, items)
		return nil
	})
	if err != nil || batch.ID == "" {
		return false, err
	}
	if err := squadronReportSend(address, sq.Project, text); err != nil {
		_ = st.Update(id, func(cur *squadron.Squadron) error {
			cur.UnrecordReport(batch.ID)
			return nil
		})
		return false, err
	}
	return true, nil
}

// squadronReportSweep runs in the Lookout tick: it flushes receipts that waited
// out the window on open boards and on boards closed within the last hour.
func squadronReportSweep() {
	st := squadron.Open()
	boards, _, err := st.ListReadOnly()
	if err != nil {
		log.Warnf("squadron reports: list boards: %v", err)
		return
	}
	now, deps := time.Now(), squadronDepsFor(true)
	for _, s := range boards {
		if s.SchemaVersion > squadron.CurrentSchemaVersion || (s.Closed() && now.Sub(*s.ClosedAt) > time.Hour) {
			continue
		}
		if _, err := squadronFlushReports(s.ID, now, deps); err != nil {
			log.Warnf("squadron reports %s: %v", s.ID, err)
		}
	}
}

// squadronHasRecentReport keeps a closed board in the Lookout's source while
// its close receipt is still a wake.
func squadronHasRecentReport(s *squadron.Squadron, now time.Time) bool {
	for _, b := range s.ReportBatches {
		if now.Sub(b.At) <= 30*time.Minute {
			return true
		}
	}
	return false
}
