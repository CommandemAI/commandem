package main

import (
	"errors"
	"fmt"
	"time"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/squadron"
)

// Staging is not delivery. The durable claim supplies the identity and routing
// fields; the app later writes the transport receipt for that exact record.
var squadronReportSend = func(p squadron.PendingReport) error {
	return announce.Write(announce.Record{ID: p.NoteID, Project: p.Project,
		To: p.Address, Message: p.Text, CreatedAt: p.CreatedAt})
}

// LookupReceipt omits the recipient identity, so use validated routing receipts
// instead. Missing, pruned, negative or mismatched evidence leaves the claim
// pending; neither a stage file nor a successful Write proves delivery.
func squadronReportDelivered(p *squadron.PendingReport, now time.Time) (time.Time, error) {
	receipts, err := announce.ListReceipts(0)
	if err != nil {
		return time.Time{}, err
	}
	for _, r := range receipts {
		if r.ID == p.NoteID && r.Project == p.Project && r.To == p.Address &&
			r.StagedAt.Equal(p.CreatedAt) && r.Outcome == announce.OutcomeDelivered &&
			r.Reason == announce.ReasonLiveLaneAccepted && r.MatchingLanes == 1 &&
			!r.ResolvedAt.Before(p.CreatedAt) && !r.ResolvedAt.After(now) {
			return r.ResolvedAt, nil
		}
	}
	return time.Time{}, nil
}

// squadronReportSkipped reports whether the app wrote a skipped, no-matching-lane
// receipt for exactly this claim. That is proof the note was not delivered and
// will not be: nothing was routed. A drafted, stored, uncertain or missing
// receipt is NOT proof (a draft may still deliver later), so those keep the
// claim pending, as before.
func squadronReportSkipped(p *squadron.PendingReport) bool {
	receipts, err := announce.ListReceipts(0)
	if err != nil {
		return false
	}
	for _, r := range receipts {
		if r.ID == p.NoteID && r.Project == p.Project && r.To == p.Address &&
			r.StagedAt.Equal(p.CreatedAt) && r.Outcome == announce.OutcomeSkipped &&
			r.Reason == announce.ReasonNoMatchingLiveLane && r.MatchingLanes == 0 {
			return true
		}
	}
	return false
}

// squadronCloseWithReceipt records a direct close receipt inside the same
// store update as the close, so a sweep cannot claim it first. The caller
// address must come from authenticated chat process ancestry.
func squadronCloseWithReceipt(s *squadron.Squadron, now time.Time, deps squadron.Deps, callerAddress string, force bool) (live, forced []string, receipt string, err error) {
	live, forced, err = s.CloseChecked(now, deps, force)
	if err != nil || callerAddress == "" {
		return live, forced, "", err
	}
	leadAddress, _, why := squadronLeadAddress(s)
	if why != "" || leadAddress != callerAddress {
		return live, forced, "", nil
	}
	items := squadron.PendingReports(s, squadron.Derive(s, now, deps), now)
	if len(items) == 0 {
		return live, forced, "", nil
	}
	// The lead receives all unconfirmed events locally, superseding any claim.
	s.PendingReport = nil
	s.RecordReport(items, now)
	return live, forced, squadron.RenderReport(s, items), nil
}

// squadronFlushReports reserves before staging, then reconciles transport
// evidence. Only the flusher that persisted a new claim may stage it. A crash
// between the claim and staging sacrifices automatic retry, not at-most-once.
func squadronFlushReports(id string, now time.Time, deps squadron.Deps) (sent bool, err error) {
	st := squadron.Open()
	var pending *squadron.PendingReport
	var stage bool
	var routeErr error
	err = st.Update(id, func(cur *squadron.Squadron) error {
		// A claim the app skipped is released, not kept forever: nothing was
		// delivered, and its events were never recorded, so they re-queue with
		// any newer ones against a freshly resolved lead address.
		released := false
		if cur.PendingReport != nil {
			if !squadronReportSkipped(cur.PendingReport) {
				pending = cur.PendingReport
				return squadron.ErrSkipWrite
			}
			cur.PendingReport, released = nil, true
		}
		keep := func() error { // persist a release even when nothing is due yet
			if released {
				return nil
			}
			return squadron.ErrSkipWrite
		}
		items := squadron.PendingReports(cur, squadron.Derive(cur, now, deps), now)
		if !squadron.ReportDue(items, now) {
			return keep()
		}
		address, _, why := squadronLeadAddress(cur)
		if why != "" {
			routeErr = fmt.Errorf("coordinator route: %s", why)
			return keep()
		}
		if !announce.ValidLaneAddress(address) {
			return fmt.Errorf("coordinator route returned an invalid address")
		}
		var err error
		pending, err = cur.PrepareReport(items, address, now)
		stage = pending != nil
		return err
	})
	if err != nil || pending == nil {
		return false, errors.Join(err, routeErr)
	}
	if stage {
		if err := squadronReportSend(*pending); err != nil {
			// An error may follow a successful atomic stage. Keep the claim intact.
			return false, err
		}
	}
	deliveredAt, err := squadronReportDelivered(pending, now)
	if err != nil || deliveredAt.IsZero() {
		return false, err
	}
	err = st.Update(id, func(cur *squadron.Squadron) error {
		sent = cur.ConfirmReport(pending.NoteID, deliveredAt)
		if !sent {
			return squadron.ErrSkipWrite
		}
		return nil
	})
	return sent && err == nil, err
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
		if s.SchemaVersion > squadron.CurrentSchemaVersion || (s.Closed() && now.Sub(*s.ClosedAt) > time.Hour && s.PendingReport == nil) {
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
