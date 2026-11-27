package admiral

import (
	"crypto/sha256"
	"fmt"
	"path/filepath"
	"time"

	"github.com/CommandemAI/commandem/internal/admiral/playbook"
	"github.com/CommandemAI/commandem/internal/admiral/triage"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/ownerask"
	"github.com/CommandemAI/commandem/internal/rules"
)

// Recheck sources only for eligible pending escalations. The initial read
// identified what was firing. An exact, newer observation can show that the
// coordinator already acted or that the answer already reached its lane.
func (w *Watch) triagePending(pending []Escalation, open map[string]OpenEsc, now time.Time, liveMinutes int, observed []rules.AdmSquadron, readSquadrons func() ([]rules.AdmSquadron, error)) []Escalation {
	var squads []rules.AdmSquadron
	var answers ownerask.AnswersFile
	readT7, readT11 := false, false
	ledger := triage.NewLedger(filepath.Dir(w.Dir))
	res := pending[:0]
	for _, e := range pending {
		snap := playbook.Snapshot{Now: now, LaneLiveMinutes: liveMinutes, RelayGrace: RelayGrace}
		var auditEvidence string
		switch e.Trigger {
		case "T7":
			if !readT7 && readSquadrons != nil {
				readT7 = true
				if fresh, err := readSquadrons(); err == nil {
					squads = fresh
				}
			}
			old, fresh := coordinatorFor(e, observed), coordinatorFor(e, squads)
			if old != nil && fresh != nil && old.Coordinator == fresh.Coordinator && old.CoordinatorSession == fresh.CoordinatorSession {
				snap.Class = playbook.Routine
				snap.Coordinator = &playbook.Coordinator{
					SquadronID: old.ID, Project: old.Project, RecordedSession: old.CoordinatorSession,
					ObservedSession: fresh.CoordinatorSession, Activity: fresh.CoordinatorActivity,
				}
				auditEvidence = "exact coordinator session verified with a recent turn"
			}
		case "T11":
			if !readT11 {
				readT11 = true
				answers = ownerask.ReadAnswers()
			}
			snap.Relay = settledRelayFor(e, answers)
			if snap.Relay != nil {
				snap.Class = playbook.Routine
				auditEvidence = "exact owner-step answer already reached its lane"
			}
		}
		d := playbook.Evaluate(e, snap)
		if d.Verdict != playbook.Dismiss {
			res = append(res, e)
			continue
		}
		item := open[e.ID]
		// The first observation time keeps an ongoing dismissal idempotent
		// while a fresh evaluation on each tick can still allow a real wake.
		key := sha256.Sum256([]byte(e.Project + "\x00" + e.ID + "\x00" + item.FirstSeen.Format(time.RFC3339Nano) + "\x00" + d.Rule))
		err := ledger.Record(triage.AuditRecord{
			ID: fmt.Sprintf("wake-dismiss-%x", key[:16]), ItemID: e.ID, At: item.FirstSeen,
			Rule: d.Rule, Verdict: triage.AuditDismiss, Evidence: auditEvidence,
		})
		if err != nil {
			log.Warnf("admiral triage audit unavailable for trigger %s: %v", e.Trigger, err)
			res = append(res, e)
		}
	}
	return res
}

func coordinatorFor(e Escalation, rows []rules.AdmSquadron) *rules.AdmSquadron {
	var match *rules.AdmSquadron
	for i := range rows {
		q := &rows[i]
		if q.Project != e.Project || "squadron:"+q.ID+"/coordinator" != e.SourceRef || !q.Open || q.CoordinatorSession == "" {
			continue
		}
		if match != nil {
			return nil
		}
		for _, m := range q.Members {
			if m.ID == q.Coordinator && m.Live && m.Status != "waiting_owner" && m.Status != "done" &&
				m.Status != "stopped" && m.Staleness != "dead" {
				if match != nil {
					return nil
				}
				match = q
			}
		}
	}
	return match
}

func settledRelayFor(e Escalation, file ownerask.AnswersFile) *playbook.Relay {
	if file.SchemaVersion != ownerask.AnswersSchema {
		return nil
	}
	var found *playbook.Relay
	for _, answer := range file.Answers {
		r := answer.Relay
		if !answer.Answered || r == nil || r.Project != e.Project || "step:"+r.TaskID != e.SourceRef {
			continue
		}
		answered, err := time.Parse(time.RFC3339Nano, r.AnsweredAt)
		if err != nil || !answered.Equal(e.Since) {
			continue
		}
		delivered, err := time.Parse(time.RFC3339Nano, r.DeliveredAt)
		if err != nil || found != nil {
			return nil
		}
		found = &playbook.Relay{Project: r.Project, StepID: r.TaskID, AnsweredAt: answered, DeliveredAt: delivered}
	}
	return found
}
