// Package admiral gathers a read-only snapshot for the master orchestrator
// and evaluates the deterministic triggers in internal/rules. It makes no
// model calls. Gather is read-only; the watch loop (watch.go) owns the files.
package admiral

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/lanelive"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/writewindow"
)

// Label is the one user-facing name of the orchestrator.
const Label = "Admiral"

// StateDirName is the folder under the support directory the watch will own.
const StateDirName = "admiral"

// State values of the status object.
const (
	StateWatching = "watching"
	StatePaused   = "paused"
	StateOffline  = "offline"
	StateNoQuota  = "no_quota"
)

// Escalation is the wire shape of one firing trigger.
type Escalation = rules.AdmiralEscalation

// SourceRow says honestly whether one source was read.
type SourceRow struct {
	Name  string `json:"name"`
	OK    bool   `json:"ok"`
	Error string `json:"error,omitempty"`
}

// Status is the object under the top-level "admiral" key. Fields are
// additive only; another lane renders them.
type Status struct {
	State       string       `json:"state"`
	GeneratedAt time.Time    `json:"generated_at"`
	LastTick    *time.Time   `json:"last_tick"`
	NextWake    *time.Time   `json:"next_wake"`
	LandedToday int          `json:"landed_today"`
	Escalations []Escalation `json:"escalations"`
	Sources     []SourceRow  `json:"sources"`
	// Additive, from the watch's state file; omitted when no watch has run.
	WakeSeq      int    `json:"wake_seq,omitempty"`
	DeliveredSeq int    `json:"delivered_seq,omitempty"`
	LastSkip     *Skip  `json:"last_skip,omitempty"`
	Muted        []Mute `json:"muted,omitempty"`
	// BuildSlots is the effective build-slot limit the watch last saw and when
	// it last changed (load-adaptive slots).
	BuildSlots        *SlotsInfo     `json:"build_slots,omitempty"`
	WriteWindows      *[]WriteWindow `json:"write_windows,omitempty"`
	ObservedChatLanes *int           `json:"observed_chat_lanes,omitempty"`
}

// Mute is one trigger silenced until a time.
type Mute struct {
	Trigger string    `json:"trigger"`
	Until   time.Time `json:"until"`
}

// Sources injects every read so the gather is testable without a machine.
// A nil func is reported as an unavailable source, never as an empty one.
type Sources struct {
	CLIBehind       func(time.Time) ([]rules.AdmCLIBehind, error)
	Now             func() time.Time
	SupportDir      string
	LaneLiveMinutes int
	Squadrons       func() ([]rules.AdmSquadron, error)
	WriteWindows    func(time.Time) ([]writewindow.Lease, error)
	ChatLanes       func() ([]chatlanes.Entry, error)
	ProcessMatches  func(int, string) bool
	Usage           func() ([]rules.AdmAccount, error)
	Load            func() (loadPerCore float64, heavyBusy int, err error)
	// Slots reports the effective build-slot limit; optional.
	Slots    func() *SlotsInfo
	Verifier func() ([]rules.AdmVerifierRecord, error)
	// AnsweredSteps lists owner steps the owner answered whose lane has not
	// received the answer (T11).
	AnsweredSteps func() ([]rules.AdmAnsweredStep, error)
	// StrandedAsks lists the next owner step whose post reached the Admiral
	// chat without being recorded (T12).
	StrandedAsks func() ([]rules.AdmStrandedAsk, error)
	// EmptySteps lists empty owner steps already returned to their lane the
	// bounded number of times (T13).
	EmptySteps func() ([]rules.AdmEmptyStep, error)
	// GateRegressions is optional and shares the read-only squadron snapshot.
	GateRegressions func() ([]rules.AdmGateRegression, error)
	// DoneGaps lists done/READY handoffs with no covering test receipt.
	DoneGaps func() ([]rules.AdmDoneGap, error)
	// Ops feeds the fleet-metrics triggers (T14, T16 to T18); optional.
	Ops func() (*rules.OpsSnapshot, error)
	// IdleLanes and ReadyWork feed the idle-lane trigger; both are needed.
	// IdleLaneMinutes is its threshold (0 = rules.AdmIdleLaneMinutes).
	IdleLanes       func() ([]rules.AdmIdleLane, error)
	ReadyWork       func() ([]rules.AdmReadyWork, error)
	IdleLaneMinutes int
	// DeadOwnerVMs lists running VMs whose every recorded owner is gone
	// (internal/vmowner); it feeds TriggerVMDeadOwner. Optional.
	DeadOwnerVMs func() ([]rules.AdmDeadOwnerVM, error)
	// Unavailable names why a source cannot be read yet (Name -> reason),
	// used for sources whose backing store does not exist in this slice.
	Unavailable map[string]string
}

// Gather reads every source, evaluates the triggers and returns the status.
// A failing source is listed with its error and the rest still evaluate.
func Gather(src Sources) Status {
	now := time.Now()
	if src.Now != nil {
		now = src.Now()
	}
	snap := rules.AdmiralSnapshot{Now: now, LaneLiveMinutes: src.LaneLiveMinutes}
	var rows []SourceRow
	note := func(name string, err error) {
		r := SourceRow{Name: name, OK: err == nil}
		if err != nil {
			r.Error = err.Error()
		}
		rows = append(rows, r)
	}
	missing := func(name string) {
		reason := src.Unavailable[name]
		if reason == "" {
			reason = "no reader wired"
		}
		note(name, fmt.Errorf("%s", reason))
	}
	if src.Squadrons != nil {
		v, err := src.Squadrons()
		snap.Squadrons = v
		note("squadrons", err)
	} else {
		missing("squadrons")
	}
	if src.Usage != nil {
		v, err := src.Usage()
		snap.LimitedAccounts = v
		note("usage", err)
	} else {
		missing("usage")
	}
	if src.Load != nil {
		l, h, err := src.Load()
		snap.LoadPerCore, snap.HeavyBusy = l, h
		note("load", err)
	} else {
		missing("load")
	}
	if src.Verifier != nil {
		v, err := src.Verifier()
		snap.Verifier = v
		note("verifier", err)
	} else {
		missing("verifier")
	}
	// No reader exists for these yet; the triggers stay quiet and say why.
	missing("landing_policy")
	if src.AnsweredSteps != nil {
		v, err := src.AnsweredSteps()
		snap.AnsweredSteps = v
		note("owner_step_delivery", err)
	} else {
		missing("owner_step_delivery")
	}

	if src.StrandedAsks != nil {
		v, err := src.StrandedAsks()
		snap.StrandedAsks = v
		note("owner_step_post", err)
	} else {
		missing("owner_step_post")
	}

	if src.EmptySteps != nil {
		v, err := src.EmptySteps()
		snap.EmptySteps = v
		note("owner_step_returns", err)
	} else {
		missing("owner_step_returns")
	}

	if src.Ops != nil {
		v, err := src.Ops()
		snap.Ops = v
		note("ops_metrics", err)
	} else {
		missing("ops_metrics")
	}

	if src.CLIBehind != nil {
		v, err := src.CLIBehind(now)
		snap.CLIBehind = v
		note("agent_cli_release_lag", err)
	}

	st := Status{GeneratedAt: now.UTC(), Escalations: rules.EvaluateAdmiral(snap), Sources: rows}
	var holds []writewindow.Lease
	var lanes []chatlanes.Entry
	if src.WriteWindows != nil {
		v, err := src.WriteWindows(now)
		holds = v
		note("write_windows", err)
	}
	if src.ChatLanes != nil {
		v, err := src.ChatLanes()
		lanes = v
		note("chat_lanes", err)
	}
	windows, laneCount := observeCoordination(holds, lanes, src.ProcessMatches)
	if src.WriteWindows != nil {
		st.WriteWindows = &windows
	}
	if src.ChatLanes != nil {
		st.ObservedChatLanes = &laneCount
	}
	if src.GateRegressions != nil {
		v, err := src.GateRegressions()
		st.Escalations = append(st.Escalations, rules.GateRegressionTriggers(v)...)
		note("squadron_gate_regressions", err)
	}
	if src.DoneGaps != nil {
		v, err := src.DoneGaps()
		st.Escalations = append(st.Escalations, rules.DoneReceiptTriggers(v)...)
		note("done_test_receipts", err)
	}
	if src.IdleLanes != nil && src.ReadyWork != nil {
		lanes, lerr := src.IdleLanes()
		work, werr := src.ReadyWork()
		err := lerr
		if err == nil {
			err = werr
		}
		if err == nil {
			st.Escalations = append(st.Escalations, rules.IdleLaneTriggers(now, src.IdleLaneMinutes, lanes, work)...)
		}
		note("idle_lane_ready_work", err)
	}
	if src.DeadOwnerVMs != nil {
		vms, err := src.DeadOwnerVMs()
		if err == nil {
			st.Escalations = append(st.Escalations, rules.DeadOwnerVMTriggers(now, vms)...)
		}
		note("vm_dead_owner", err)
	}
	if st.Escalations == nil {
		st.Escalations = []Escalation{}
	}
	st.State = StateOffline
	if src.SupportDir != "" {
		readState(filepath.Join(src.SupportDir, StateDirName), &st, note)
	}
	st.Sources = rows
	return st
}

// readState reads the watch's state file if one exists. It never writes or
// quarantines: status is read-only.
func readState(dir string, st *Status, note func(string, error)) {
	f, _, err := LoadState(dir, false)
	if err != nil {
		note("state", err)
		return
	}
	if _, serr := os.Stat(filepath.Join(dir, stateFileName)); os.IsNotExist(serr) {
		return
	}
	note("state", nil)
	switch f.State {
	case StateWatching, StatePaused, StateNoQuota:
		st.State = f.State
	default:
		st.State = StateWatching
	}
	st.LastTick, st.NextWake, st.LandedToday = f.LastTick, f.NextWake, f.LandedToday
	st.WakeSeq, st.DeliveredSeq = f.Seq, f.DeliveredSeq
	st.LastSkip = f.LastSkip
	st.BuildSlots = f.BuildSlots
	now := st.GeneratedAt
	for tr, until := range f.Mutes {
		if until.After(now) {
			st.Muted = append(st.Muted, Mute{Trigger: tr, Until: until})
		}
	}
	sort.Slice(st.Muted, func(i, j int) bool { return st.Muted[i].Trigger < st.Muted[j].Trigger })
}

// FromView converts a derived squadron view into the trigger input.
func FromView(v squadron.View, lanes []chatlanes.Entry, processMatches func(int, string) bool) rules.AdmSquadron {
	coordinator := v.CurrentCoordinator // the latest hand-off; a view without one falls back to the creator
	if coordinator == "" {
		coordinator = v.Coordinator
	}
	q := rules.AdmSquadron{
		ID: v.ID, Title: v.Title, Project: v.Project, Open: v.Open, Standing: v.Standing, StaleMinutes: v.StaleMinutes,
		Coordinator: coordinator, CoordinatorSilentSeconds: v.CoordinatorSilentSeconds,
	}
	if v.Queue != nil {
		q.ConsecutiveFailures = v.Queue.ConsecutiveFailures
		if v.Queue.PausedAt != nil {
			q.QueuePaused, q.PausedAt = true, *v.Queue.PausedAt
		}
		q.PauseReason = v.Queue.PauseReason
	}
	claims := map[string][]string{}
	for _, t := range v.PlannedTasks {
		q.Tasks = append(q.Tasks, rules.AdmTask{Ref: t.Ref, Title: t.Title, State: string(t.State), Attempts: t.Attempts, Result: t.Result})
		if t.State == squadron.TaskClaimed && t.ClaimedBy != "" {
			claims[t.ClaimedBy] = append(claims[t.ClaimedBy], t.Ref)
		}
	}
	for _, b := range v.ReportBatches {
		summary := fmt.Sprintf("%d update(s)", len(b.Lines))
		if len(b.Lines) > 0 {
			summary += ": " + b.Lines[0]
		}
		q.RecentReports = append(q.RecentReports, rules.AdmReport{ID: b.ID, At: b.At, Summary: summary, Lines: b.Lines})
	}
	activityBySession := map[string]lanelive.Activity{}
	// In-process joins record the parent tab's session, so a member whose
	// session equals the coordinator's is the coordinator's own chat, not a
	// separate peer (Lookout wake 32, 2026-11-29).
	coordinatorSession := ""
	for _, m := range v.Members {
		if m.ID == q.Coordinator {
			coordinatorSession = m.SessionID
		}
	}
	for _, m := range v.Members {
		am := rules.AdmMember{
			ID: m.ID, Agent: m.Agent, Account: m.Account, Live: m.Live() && !m.Dismissed,
			Status: string(m.Status), Staleness: string(m.Staleness), SilentSeconds: m.SilentSeconds,
			WaitingBuildSlot: m.Status == squadron.StatusWaitingBuildSlot, Claims: claims[m.ID],
			NeverBeat: m.NeverBeat(), SubAgent: m.InProcess || m.SubagentKey != "",
		}
		// Off duty only on a standing squadron, and never while holding a
		// claim: standby must not hide stuck work.
		am.OffDuty = v.Standing && m.OffDuty() && len(claims[m.ID]) == 0
		if m.Status == squadron.StatusBlocked {
			am.BlockedSince = statusSince(v.Events, m.ID, squadron.StatusBlocked)
		}
		// The effective status becomes stopped when the process dies. Keep
		// the last owner-wait beat so the rules can escalate that death.
		if m.ReportedStatus == squadron.StatusWaitingOwner {
			am.Status = string(squadron.StatusWaitingOwner)
			am.OwnerWaitingSince = m.Member.OwnerWaitStart(v.Events)
			if am.OwnerWaitingSince.IsZero() {
				am.OwnerWaitingSince = m.HeartbeatAt
			}
		}
		isCoordinator := m.ID == q.Coordinator
		if am.Live && (isCoordinator || (m.Status != squadron.StatusDone && m.Status != squadron.StatusStopped)) {
			// In-process joins record the parent tab's exact session as SessionID.
			activity, observed := activityBySession[m.SessionID]
			if !observed {
				activity = lanelive.Observe(m.SessionID, lanes, processMatches)
				activityBySession[m.SessionID] = activity
			}
			if isCoordinator {
				q.CoordinatorActivity = activity
				q.CoordinatorSession = m.SessionID
			} else {
				am.SessionVerified = activity.Verified && (coordinatorSession == "" || m.SessionID != coordinatorSession)
			}
		}
		q.Members = append(q.Members, am)
	}
	return q
}

// statusSince returns the last status change time if it matches the current status.
func statusSince(events []squadron.Event, member string, status squadron.Status) time.Time {
	var at time.Time
	var detail string
	for _, e := range events {
		if e.Kind == squadron.EventStatusChange && e.Member == member && !e.At.Before(at) {
			at, detail = e.At, e.Detail
		}
	}
	if detail != string(status) {
		return time.Time{}
	}
	return at
}

// Text renders the short human summary.
func Text(st Status) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s: %s\n", Label, st.State)
	if st.LastTick == nil {
		b.WriteString("  no watch has run yet (status reads the triggers once, now)\n")
	} else {
		fmt.Fprintf(&b, "  last tick %s, landed today %d\n", st.LastTick.Local().Format(time.RFC3339), st.LandedToday)
	}
	if len(st.Escalations) == 0 {
		b.WriteString("  no escalations firing\n")
	}
	for _, e := range st.Escalations {
		fmt.Fprintf(&b, "  %s L%d %s %s: %s\n", e.Trigger, e.Level, orDash(e.Project), e.Subject, e.Evidence)
	}
	if st.ObservedChatLanes != nil {
		fmt.Fprintf(&b, "  observed chat sessions: %d\n", *st.ObservedChatLanes)
	}
	if st.WriteWindows != nil {
		for _, hold := range *st.WriteWindows {
			expiry := "expiry unknown"
			if !hold.ExpiresAt.IsZero() {
				expiry = "expires " + hold.ExpiresAt.Format(time.RFC3339)
			}
			fmt.Fprintf(&b, "  write window held for %s (%s, holder %s)\n", hold.Project, expiry, hold.HolderStatus)
		}
	}
	var bad []string
	for _, s := range st.Sources {
		if !s.OK {
			bad = append(bad, s.Name+" ("+s.Error+")")
		}
	}
	sort.Strings(bad)
	if len(bad) > 0 {
		fmt.Fprintf(&b, "  partial: %d of %d sources not read: %s\n", len(bad), len(st.Sources), strings.Join(bad, "; "))
	} else {
		fmt.Fprintf(&b, "  all %d sources read\n", len(st.Sources))
	}
	return b.String()
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
