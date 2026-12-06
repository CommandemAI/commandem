package rules

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/lanelive"
)

// Deterministic escalation triggers T1 to T13 for the master orchestrator
// (design-master-orchestrator section 6.1). Everything here is pure over a
// snapshot a caller gathered; no model output feeds it and it reads nothing.
// Each escalation carries a stable episode ID so a later watch can dedup.

// Trigger thresholds. Named so a fixture and the doc cite the same numbers.
const (
	AdmiralQueueFailureLimit = 3                // T1: consecutive failed or reclaimed tasks
	AdmiralTaskAttemptLimit  = 2                // T2: attempts before a task is failed for good
	AdmiralStaleFactor       = 2                // T3: times squadron_stale_minutes
	AdmiralReportWake        = 30 * time.Minute // T19: how long a sent receipt stays a wake source
	AdmiralVerifierRepeats   = 2                // T4: bad verifier outcomes per Mission
	AdmiralBlockedFor        = 30 * time.Minute // T5
	AdmiralOwnerWaitLimit    = 12 * time.Hour   // T5 and T7
	AdmiralFingerprintLanes  = 2                // T8: lanes sharing one failing check
	AdmiralFingerprintWindow = 24 * time.Hour   // T8
	AdmiralLoadPerCoreLine   = 2.5              // T10: the watch backoff line
	AdmiralHeavyBusy         = 3                // T10: more than this many busy heavy slots
	// T13: an empty owner step sent back to its lane this many times is still
	// empty; it waits this long after the last return for the lane to answer.
	AdmiralEmptyStepReturns = 2
	AdmiralEmptyStepWait    = 30 * time.Minute
	// T12: how long a post may sit unrecorded. The app records a post within
	// seconds (a few retries); ten minutes means the record is not coming.
	AdmiralStrandedAskGrace = 10 * time.Minute
)

// AdmTask is one planned task on a squadron board.
type AdmTask struct {
	Ref      string
	Title    string
	State    string // pending | claimed | done | failed
	Attempts int
	Result   string
}

// AdmMember is one lane of a squadron.
type AdmMember struct {
	ID                string
	Agent             string
	Account           string
	Live              bool
	SessionVerified   bool   // the member's exact recorded chat session has a verified process
	Status            string // running | waiting_build_slot | blocked | ...
	Staleness         string // fresh | quiet | stale | dead
	SilentSeconds     int
	BlockedSince      time.Time // zero when unknown
	OwnerWaitingSince time.Time // zero when unknown
	WaitingBuildSlot  bool
	Claims            []string // planned task refs this member holds
	NeverBeat         bool     // joined and never beat (T3 wakes without a claim)
}

// AdmReport is one batched receipt the lead was sent; it wakes the Lookout once.
type AdmReport struct {
	ID      string
	At      time.Time
	Summary string
}

// AdmSquadron is the slice of a squadron view the triggers read.
type AdmSquadron struct {
	ID, Title, Project       string
	Open                     bool
	Standing                 bool
	StaleMinutes             int
	QueuePaused              bool
	PauseReason              string
	PausedAt                 time.Time
	ConsecutiveFailures      int
	Tasks                    []AdmTask
	Members                  []AdmMember
	Coordinator              string // member id; empty when none
	CoordinatorSession       string // exact session observed by FromView
	CoordinatorSilentSeconds int
	CoordinatorActivity      lanelive.Activity
	// CoordinatorBuildSlot is true while the coordinator's session holds or
	// waits on a build slot: a long build or test is work, not silence.
	CoordinatorBuildSlot bool
	// RecentReports are receipts sent to the lead lately (T19).
	RecentReports []AdmReport
}

// AdmVerifierRecord is one verifier outcome for a Mission's check.
type AdmVerifierRecord struct {
	ID, Project, MissionRef, Lane string
	Outcome                       string // failed | not_discriminating | tampered | ...
	CheckFingerprint              string
	At                            time.Time
}

// AdmAccount names an account at its limit.
type AdmAccount struct{ Agent, Account string }

// AdmLandable is a unit the landing policy passes (T9). The policy is S4.
type AdmLandable struct{ Project, Lane, Unit, Evidence string }

// AdmAnsweredStep is an owner step the owner answered whose asking lane has
// not received the answer (T11).
type AdmAnsweredStep struct {
	Project, StepID, Title, Lane string
	AnsweredAt                   time.Time
}

// AdmStrandedAsk is the next owner step to ask whose post reached the Admiral
// chat (its marker is in the transcript) but was never recorded as asked. PostedAt
// is the transcript time of that post; zero means unknown.
type AdmStrandedAsk struct {
	Project, StepID, Title string
	PostedAt               time.Time
}

// AdmEmptyStep is an owner step with no options and no note that was sent back
// to its raising lane Returns times; LastReturnAt is the latest send (T13).
type AdmEmptyStep struct {
	Project, StepID, Title string
	Returns                int
	LastReturnAt           time.Time
}

// AdmiralSnapshot is everything the triggers read. A field a source could
// not supply stays empty, so its triggers stay quiet rather than guess.
type AdmiralSnapshot struct {
	Now             time.Time
	LaneLiveMinutes int
	Squadrons       []AdmSquadron
	Verifier        []AdmVerifierRecord
	LimitedAccounts []AdmAccount
	Landable        []AdmLandable
	AnsweredSteps   []AdmAnsweredStep
	StrandedAsks    []AdmStrandedAsk
	EmptySteps      []AdmEmptyStep
	LoadPerCore     float64
	HeavyBusy       int
	// Ops feeds the fleet-metrics triggers T14 to T18; nil skips them.
	Ops *OpsSnapshot
}

// AdmiralEscalation is one trigger that fires now.
type AdmiralEscalation struct {
	ID        string    `json:"id"`
	Trigger   string    `json:"trigger"`
	Level     int       `json:"level"`
	Project   string    `json:"project"`
	Subject   string    `json:"subject"`
	Evidence  string    `json:"evidence"`
	Since     time.Time `json:"since"`
	SourceRef string    `json:"source_ref"`
}

// EvaluateAdmiral returns every trigger firing in the snapshot, ordered by
// trigger then ID so the output is stable.
func EvaluateAdmiral(s AdmiralSnapshot) []AdmiralEscalation {
	var out []AdmiralEscalation
	liveWindow := lanelive.Window(s.LaneLiveMinutes)
	add := func(trig string, level int, project, subject, evidence string, since time.Time, ref string) {
		if since.IsZero() {
			since = s.Now
		}
		since = since.UTC()
		out = append(out, AdmiralEscalation{
			ID: trig + ":" + ref, Trigger: trig, Level: level, Project: project,
			Subject: subject, Evidence: evidence, Since: since, SourceRef: ref,
		})
	}
	limited := map[string]bool{}
	for _, a := range s.LimitedAccounts {
		if a.Account != "" {
			limited[a.Agent+"\x00"+a.Account] = true
		}
	}
	for _, q := range s.Squadrons {
		// T19: a batched receipt went to the lead lane; wake once for it. A
		// closed board still wakes for its close receipt.
		for _, r := range q.RecentReports {
			if age := s.Now.Sub(r.At); age >= 0 && age <= AdmiralReportWake {
				add("T19", 0, q.Project, q.Title, "receipt sent to the lead: "+orNone(r.Summary), r.At, "squadron:"+q.ID+"/report:"+r.ID)
			}
		}
		if !q.Open {
			continue
		}
		sref := "squadron:" + q.ID
		// T1: the queue paused itself after repeated failures.
		if q.QueuePaused && q.ConsecutiveFailures >= AdmiralQueueFailureLimit {
			add("T1", 1, q.Project, q.Title, fmt.Sprintf("queue auto-paused after %d failed or reclaimed tasks in a row (%s)", q.ConsecutiveFailures, orNone(q.PauseReason)), q.PausedAt, sref)
		}
		holder := map[string]string{} // task ref -> member
		for _, m := range q.Members {
			for _, r := range m.Claims {
				holder[r] = m.ID
			}
		}
		for _, t := range q.Tasks {
			// T2: a task used its attempts and failed.
			if t.State == "failed" && t.Attempts >= AdmiralTaskAttemptLimit {
				add("T2", 1, q.Project, t.Ref+" "+t.Title, fmt.Sprintf("failed after %d attempts: %s", t.Attempts, orNone(t.Result)), time.Time{}, sref+"/"+t.Ref)
			}
		}
		stale := time.Duration(AdmiralStaleFactor*staleMinutes(q.StaleMinutes)) * time.Minute
		verifiedPeers := 0
		for _, m := range q.Members {
			if m.ID != q.Coordinator && m.Live && m.SessionVerified && m.Status != "done" && m.Status != "stopped" {
				verifiedPeers++
			}
		}
		coordinatorWaiting := false
		for _, m := range q.Members {
			if !m.Live {
				continue
			}
			mref := sref + "/" + m.ID
			silent := time.Duration(m.SilentSeconds) * time.Second
			// T3: a claim holder gone quiet past twice the stale threshold.
			if len(m.Claims) > 0 && (m.Staleness == "stale" || m.Staleness == "dead") && silent > stale && !m.WaitingBuildSlot && m.Status != "waiting_build_slot" {
				add("T3", 0, q.Project, m.ID, fmt.Sprintf("%s for %s holding %s (threshold %s)", m.Staleness, dur(silent), strings.Join(m.Claims, ","), dur(stale)), s.Now.Add(-silent), mref)
			} else if len(m.Claims) == 0 && m.NeverBeat && m.ID != q.Coordinator && silent > stale && m.Status != "done" && m.Status != "stopped" {
				// A member that joined and never beat holds no claim to show it
				// is working; it wakes on the same clock.
				add("T3", 0, q.Project, m.ID, fmt.Sprintf("joined %s ago and never beat (threshold %s)", dur(silent), dur(stale)), s.Now.Add(-silent), mref)
			}
			// A reported owner wait has its own deadline. Keep T5 and T7
			// quiet until it expires or the process is known dead.
			if m.Status == "waiting_owner" {
				coordinator := m.ID == q.Coordinator
				coordinatorWaiting = coordinatorWaiting || coordinator
				since := m.OwnerWaitingSince
				if since.IsZero() {
					since = s.Now.Add(-silent)
				}
				evidence := ""
				if m.Staleness == "dead" {
					evidence = "process died while waiting for the owner"
				} else if elapsed := s.Now.Sub(since); elapsed > AdmiralOwnerWaitLimit {
					evidence = fmt.Sprintf("waiting for the owner for %s (limit %s)", dur(elapsed), dur(AdmiralOwnerWaitLimit))
				}
				if evidence != "" {
					add("T5", 0, q.Project, m.ID, evidence, since, mref)
					if coordinator && verifiedPeers > 0 {
						add("T7", 0, q.Project, q.Title, fmt.Sprintf("coordinator (%s): %s with %s", m.ID, evidence, liveMemberCount(verifiedPeers)), since, sref+"/coordinator")
					}
				}
			}
			// T5: blocked too long.
			if m.Status == "blocked" && !m.BlockedSince.IsZero() && s.Now.Sub(m.BlockedSince) > AdmiralBlockedFor {
				add("T5", 0, q.Project, m.ID, fmt.Sprintf("blocked for %s", dur(s.Now.Sub(m.BlockedSince))), m.BlockedSince, mref)
			}
			// T6: a claim holder's account cannot act.
			if len(m.Claims) > 0 && limited[m.Agent+"\x00"+m.Account] {
				add("T6", 1, q.Project, m.ID, fmt.Sprintf("holds %s on %s account %q, which is at its limit", strings.Join(m.Claims, ","), m.Agent, m.Account), time.Time{}, mref)
			} else if !q.Standing && len(m.Claims) == 0 && m.ID != q.Coordinator && m.Account != "" && limited[m.Agent+"\x00"+m.Account] &&
				m.Status != "done" && m.Status != "stopped" {
				// The lane holds no claim, but it cannot act on a spent account.
				add("T6", 1, q.Project, m.ID, fmt.Sprintf("is on %s account %q, which is at its limit, so it cannot act", m.Agent, m.Account), time.Time{}, mref)
			}
		}
		// T7 gives the coordinator the same window to report progress or act
		// in chat. A beat defers escalation without establishing chat liveness.
		// A coordinator that ended its turn to wait on a working member is
		// legitimately waiting (Lookout wake #29, sq-550f25ad, 2026-11-28), so
		// a working peer (a fresh beat or a build-slot wait) holds T7 unless the coordinator cannot act: its
		// process is dead or its account is at its limit.
		silent := time.Duration(q.CoordinatorSilentSeconds) * time.Second
		if q.Coordinator != "" && !coordinatorWaiting && !q.CoordinatorBuildSlot && verifiedPeers > 0 && silent > liveWindow &&
			!q.CoordinatorActivity.Live(s.Now, liveWindow) {
			working := 0
			coordDead, coordLimited := false, false
			for _, m := range q.Members {
				if m.ID == q.Coordinator {
					coordDead = m.Staleness == "dead"
					coordLimited = m.Account != "" && limited[m.Agent+"\x00"+m.Account]
					continue
				}
				if m.Live && m.SessionVerified && m.Status != "done" && m.Status != "stopped" &&
					(m.Staleness == "fresh" || m.WaitingBuildSlot || m.Status == "waiting_build_slot") {
					working++
				}
			}
			why := ""
			switch {
			case coordDead:
				why = "the coordinator process is dead"
			case coordLimited:
				why = "the coordinator account is at its limit"
			case working == 0 && !q.Standing:
				why = "none working: members finished or idle, waiting on the coordinator"
			}
			if why != "" {
				add("T7", 0, q.Project, q.Title, fmt.Sprintf("coordinator (%s) silent %s with %s; %s", q.Coordinator, dur(silent), liveMemberCount(verifiedPeers), why), s.Now.Add(-silent), sref+"/coordinator")
			}
		}
	}
	out = append(out, verifierTriggers(s)...)
	// T9: a unit passes the landing policy.
	for _, l := range s.Landable {
		add("T9", 0, l.Project, l.Unit, "ready to land from "+l.Lane+": "+l.Evidence, time.Time{}, "landable:"+l.Project+"/"+l.Lane+"/"+l.Unit)
	}
	// T10: heavy work piling onto a loaded machine.
	if s.LoadPerCore > AdmiralLoadPerCoreLine && s.HeavyBusy > AdmiralHeavyBusy {
		add("T10", 0, "", "machine load", fmt.Sprintf("load %.1f per core (line %.1f) with %d heavy slots busy (limit %d)", s.LoadPerCore, AdmiralLoadPerCoreLine, s.HeavyBusy, AdmiralHeavyBusy), time.Time{}, "load")
	}
	// T11: an answered owner step never reached its lane.
	for _, a := range s.AnsweredSteps {
		add("T11", 0, a.Project, a.Title, "owner answered; "+orNone(a.Lane)+" has not received it", a.AnsweredAt, "step:"+a.StepID)
	}
	// T12: a posted owner step was never recorded, so the queue skips it
	// after the grace. Quiet while the record can still land (inside the grace) and
	// when the post time is unknown.
	for _, a := range s.StrandedAsks {
		if a.PostedAt.IsZero() || s.Now.Sub(a.PostedAt) <= AdmiralStrandedAskGrace {
			continue
		}
		add("T12", 0, a.Project, a.Title, fmt.Sprintf("posted to the Admiral chat %s ago but never recorded as asked; the queue skips it so the other owner steps continue", dur(s.Now.Sub(a.PostedAt))), a.PostedAt, "step:"+a.StepID)
	}
	// T13: an empty step was returned to its lane the bounded number of times
	// and is still empty, so the queue holds it with nobody left to fix it.
	for _, e := range s.EmptySteps {
		if e.Returns < AdmiralEmptyStepReturns || e.LastReturnAt.IsZero() || s.Now.Sub(e.LastReturnAt) <= AdmiralEmptyStepWait {
			continue
		}
		add("T13", 0, e.Project, e.Title, fmt.Sprintf("owner step has no options and no note; sent back to its lane %d times and still empty, so it is held from you. Add options or a note, or close it", e.Returns), e.LastReturnAt, "step:"+e.StepID)
	}
	evaluateOps(s, add)
	sort.SliceStable(out, func(i, j int) bool {
		if ti, tj := trigNum(out[i].Trigger), trigNum(out[j].Trigger); ti != tj {
			return ti < tj
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func liveMemberCount(count int) string {
	if count == 1 {
		return "1 live member"
	}
	return fmt.Sprintf("%d live members", count)
}

func verifierTriggers(s AdmiralSnapshot) []AdmiralEscalation {
	var out []AdmiralEscalation
	bad := func(o string) bool { return o == "failed" || o == "not_discriminating" || o == "tampered" }
	perMission := map[string][]AdmVerifierRecord{}
	fp := map[string]map[string]time.Time{} // fingerprint -> lane -> latest
	fpProject := map[string]string{}
	for _, r := range s.Verifier {
		if !bad(r.Outcome) {
			continue
		}
		if r.MissionRef != "" {
			k := r.Project + "/" + r.MissionRef
			perMission[k] = append(perMission[k], r)
		}
		if r.CheckFingerprint != "" && r.Lane != "" && s.Now.Sub(r.At) <= AdmiralFingerprintWindow && !r.At.After(s.Now) {
			if fp[r.CheckFingerprint] == nil {
				fp[r.CheckFingerprint] = map[string]time.Time{}
			}
			if r.At.After(fp[r.CheckFingerprint][r.Lane]) {
				fp[r.CheckFingerprint][r.Lane] = r.At
			}
			fpProject[r.CheckFingerprint] = r.Project
		}
	}
	for k, rs := range perMission {
		if len(rs) < AdmiralVerifierRepeats {
			continue
		}
		sort.Slice(rs, func(i, j int) bool { return rs[i].At.Before(rs[j].At) })
		last := rs[len(rs)-1]
		out = append(out, AdmiralEscalation{
			ID: "T4:" + k, Trigger: "T4", Level: 1, Project: rs[0].Project, Subject: rs[0].MissionRef,
			Evidence: fmt.Sprintf("verifier outcome %s, %d bad outcomes for this Mission", last.Outcome, len(rs)),
			Since:    rs[0].At, SourceRef: "verifier:" + last.ID,
		})
	}
	for f, lanes := range fp {
		if len(lanes) < AdmiralFingerprintLanes {
			continue
		}
		names := make([]string, 0, len(lanes))
		var first time.Time
		for l, at := range lanes {
			names = append(names, l)
			if first.IsZero() || at.Before(first) {
				first = at
			}
		}
		sort.Strings(names)
		out = append(out, AdmiralEscalation{
			ID: "T8:" + f, Trigger: "T8", Level: 1, Project: fpProject[f], Subject: "check " + f,
			Evidence: fmt.Sprintf("the same failing check on %d lanes in 24h: %s", len(names), strings.Join(names, ", ")),
			Since:    first, SourceRef: "check:" + f,
		})
	}
	return out
}

func staleMinutes(m int) int {
	if m <= 0 {
		return 10 // squadron.DefaultStaleMins; kept literal so rules imports no squadron
	}
	return m
}

func orNone(s string) string {
	if strings.TrimSpace(s) == "" {
		return "no reason recorded"
	}
	return s
}

func trigNum(t string) int {
	n := 0
	for _, c := range strings.TrimPrefix(t, "T") {
		n = n*10 + int(c-'0')
	}
	return n
}

// dur renders a duration in whole minutes ("81m"), never "1h21m0s".
func dur(d time.Duration) string { return fmt.Sprintf("%dm", int(d.Round(time.Minute)/time.Minute)) }
