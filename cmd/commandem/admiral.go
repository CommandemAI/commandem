package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/admiral"
	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/donereceipt"
	"github.com/CommandemAI/commandem/internal/opsmetrics"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/sysmon"
	"github.com/CommandemAI/commandem/internal/usagefleet"
	"github.com/CommandemAI/commandem/internal/vmowner"
	"github.com/CommandemAI/commandem/internal/writewindow"
)

// cmdAdmiral is the thin verb: wiring only. Gathering, the triggers and the
// watch live in internal/admiral and internal/rules.
func cmdAdmiral(cmd *cobra.Command, args []string) int {
	action := "status"
	if len(args) > 0 {
		action = args[0]
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	bad := func(format string, a ...any) int {
		fmt.Fprintf(os.Stderr, "commandem: "+format+"\n", a...)
		return 2
	}
	if msg := admiralAlertFlagMisuse(cmd, action); msg != "" {
		return bad("%s", msg)
	}
	if action == "staff" {
		return admiralStaffStart(cmd.Context(), args[1:], jsonOut)
	}
	max := map[string]int{"status": 1, "pause": 1, "resume": 1, "wakes": 1, "tick": 1, "mute": 2, "ack": 2, "deliver": 2, "steps": 1, "asked": 2, "relay": 1, "register": 1, "alerts": 1, "resolve": 3}
	n, known := max[action]
	if !known {
		return bad("unknown %s action %q (status, pause, resume, wakes, ack, resolve, deliver, mute, tick, steps, asked, relay, register, staff, alerts)", admiral.Label, action)
	}
	if len(args) > n {
		return bad("%s %s takes %d argument(s)", admiral.Label, action, n-1)
	}
	w := admiralWatch()
	if action == "deliver" && len(args) == 1 {
		d, err := w.DeliverState()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if jsonOut {
			return emitJSON(map[string]any{"admiral_deliver": d})
		}
		fmt.Printf("%s: wake delivery %s (watch %s, wake %d, delivered %d)\n", admiral.Label, onOff(d.On), d.State, d.Seq, d.DeliveredSeq)
		return 0
	}
	switch action {
	case "alerts":
		return admiralAlerts(cmd, jsonOut)
	case "steps":
		return admiralSteps(jsonOut)
	case "asked":
		anchor, _ := cmd.Flags().GetString("anchor")
		chat, _ := cmd.Flags().GetString("chat")
		return admiralAsked(args, anchor, chat, jsonOut)
	case "relay":
		if handled, _ := cmd.Flags().GetString("handled"); handled != "" {
			note, _ := cmd.Flags().GetString("note")
			return admiralRelayHandled(handled, note, jsonOut)
		}
		dry, _ := cmd.Flags().GetBool("dry-run")
		return admiralRelay(dry, jsonOut)
	case "register":
		chat, _ := cmd.Flags().GetString("chat")
		return admiralRegister(chat, jsonOut)
	case "status":
		st := admiral.Gather(admiralSources(false))
		if jsonOut {
			return emitJSON(map[string]any{"admiral": st})
		}
		fmt.Print(admiral.Text(st))
		return 0
	case "pause", "resume", "mute", "deliver":
		// These change what the Admiral may do, so an unattended agent run or
		// a plugin may not call them.
		if ownerStepsUnattended() {
			fmt.Fprintf(os.Stderr, "commandem: admiral %s is refused inside an unattended agent run or a plugin; it changes dispatch and is the owner's call.\n", action)
			return 1
		}
	}
	switch action {
	case "pause", "resume":
		var err error
		if action == "pause" {
			err = w.Pause()
		} else {
			err = w.Resume()
		}
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		state := admiral.StateWatching
		if action == "pause" {
			state = admiral.StatePaused
		}
		if jsonOut {
			return emitJSON(map[string]any{"admiral_control": map[string]any{"state": state}})
		}
		fmt.Printf("%s: %s\n", admiral.Label, state)
		return 0
	case "ack":
		if len(args) < 2 {
			return bad("admiral ack needs the wake seq to record as delivered")
		}
		seq, err := strconv.Atoi(args[1])
		if err != nil || seq <= 0 {
			return bad("admiral ack needs a positive wake seq, got %q", args[1])
		}
		cur, err := w.Ack(seq)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if jsonOut {
			return emitJSON(map[string]any{"admiral_ack": map[string]any{"delivered_seq": cur}})
		}
		fmt.Printf("%s: wakes delivered through %d\n", admiral.Label, cur)
		return 0
	case "deliver":
		on := strings.ToLower(args[1])
		if on != "on" && on != "off" {
			return bad("admiral deliver takes on or off, got %q", args[1])
		}
		if err := w.SetDeliver(on == "on"); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if jsonOut {
			return emitJSON(map[string]any{"admiral_deliver": map[string]any{"on": on == "on"}})
		}
		fmt.Printf("%s: wake delivery %s\n", admiral.Label, on)
		return 0
	case "mute":
		if len(args) < 2 {
			return bad("admiral mute needs a trigger (T1 to T13 or %s) and --for DURATION", rules.TriggerRegressedAfterPass)
		}
		forStr, _ := cmd.Flags().GetString("for")
		d, err := time.ParseDuration(forStr)
		if forStr == "" || err != nil {
			return bad("admiral mute needs --for DURATION (for example 2h), got %q", forStr)
		}
		trigger := strings.ToLower(args[1])
		if !admiral.ValidTrigger(trigger) {
			trigger = strings.ToUpper(args[1])
		}
		until, err := w.Mute(trigger, d)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if jsonOut {
			return emitJSON(map[string]any{"mute": map[string]any{"trigger": trigger, "until": until}})
		}
		fmt.Printf("%s: %s muted until %s\n", admiral.Label, trigger, until.Local().Format(time.RFC3339))
		return 0
	case "resolve":
		// Roadmap 1305.12: mark a wake acted on or dismissed, so the
		// Lookout's false-positive rate is measured, not proxied.
		if len(args) != 3 {
			return bad("admiral resolve needs a wake seq and acted or dismissed")
		}
		seq, err := strconv.Atoi(args[1])
		if err != nil || seq <= 0 {
			return bad("admiral resolve needs a positive wake seq, got %q", args[1])
		}
		d, err := w.DeliverState()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		by := verifiedSquadronLaneKey()
		if by == "" {
			by = "terminal"
		}
		o := admiral.WakeOutcome{Seq: seq, Outcome: strings.ToLower(args[2]), By: by}
		if err := admiral.RecordWakeOutcome(w.Dir, o, d.Seq, time.Now()); err != nil {
			return bad("%v", err)
		}
		all, _ := admiral.ReadWakeOutcomes(w.Dir)
		dismissed, resolved := admiral.FalsePositiveRate(all)
		if jsonOut {
			return emitJSON(map[string]any{"admiral_resolve": map[string]any{"seq": seq, "outcome": o.Outcome, "by": by,
				"dismissed": dismissed, "resolved": resolved}})
		}
		fmt.Printf("%s: wake %d marked %s; %d of %d resolved wakes dismissed\n", admiral.Label, seq, o.Outcome, dismissed, resolved)
		return 0
	case "wakes":
		since, _ := cmd.Flags().GetInt("since")
		ws, err := admiral.ReadWakes(w.Dir, since)
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if jsonOut {
			return emitJSON(map[string]any{"wakes": ws})
		}
		fmt.Print(admiral.WakesText(ws))
		return 0
	default: // tick
		if once, _ := cmd.Flags().GetBool("once"); !once {
			return bad("admiral tick runs one tick in the foreground; pass --once (the loop runs in `commandem daemon --admiral`)")
		}
		res, err := w.Tick()
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
			return 1
		}
		if jsonOut {
			return emitJSON(map[string]any{"tick": res})
		}
		fmt.Print(admiral.TickText(res))
		return 0
	}
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}

// admiralWatch wires Lookout to this machine.
func admiralWatch() *admiral.Watch {
	return &admiral.Watch{
		Dir:                filepath.Join(support.Dir(), admiral.StateDirName),
		Sources:            func() admiral.Sources { return admiralSources(true) },
		Relay:              admiralRelayQuiet,
		Nudge:              admiralNudge,
		ReconcileSquadrons: func() { squadronAutoCloseSweep(); squadronReportSweep() },
	}
}

// admiralStepProject is the project whose roadmap holds Admiral's own owner
// steps. COMMANDEM_ADMIRAL_STEP_PROJECT overrides it (tests, other setups).
func admiralStepProject() string {
	if p := os.Getenv("COMMANDEM_ADMIRAL_STEP_PROJECT"); p != "" {
		return p
	}
	return "Commandem"
}

func admiralProcessMatches(pid int, birth string) bool {
	return agents.PIDAlive(pid) && agents.ProcLstart(pid) == birth
}

func admiralSources(recordOps bool) admiral.Sources {
	boards := sync.OnceValues(func() ([]*squadron.Squadron, error) {
		all, skipped, err := squadron.Open().ListReadOnly()
		if err == nil && skipped > 0 {
			err = fmt.Errorf("%d squadron file(s) unreadable and skipped", skipped)
		}
		return all, err
	})
	lanes := sync.OnceValues(func() ([]chatlanes.Entry, error) {
		snapshot, err := chatlanes.Read(support.InspectionPath("chat_processes.json"))
		if err == nil && snapshot.SourceStatus != chatlanes.SourceAvailable {
			err = fmt.Errorf("chat lane ledger is %s", snapshot.SourceStatus)
		}
		if err == nil && len(snapshot.Warnings) > 0 {
			err = fmt.Errorf("chat lane ledger has %d field or row warnings", len(snapshot.Warnings))
		}
		return snapshot.Lanes, err
	})
	slotSessions := sync.OnceValue(func() map[string]bool {
		n, _ := resolveBuildSlots()
		return buildslot.ActiveSessions(n)
	})
	prefs, prefsErr := support.LoadPreferencesReadOnly()
	return admiral.Sources{
		CLIBehind: func(now time.Time) ([]rules.AdmCLIBehind, error) {
			if prefsErr != nil {
				return nil, prefsErr
			}
			return admiralCLIReleaseLag(now, prefs)
		},
		WriteWindows:    writewindow.New(support.InspectionPath("write-windows")).ActiveLeases,
		ChatLanes:       lanes,
		ProcessMatches:  admiralProcessMatches,
		SupportDir:      support.Dir(),
		LaneLiveMinutes: prefs.LaneLiveMinutes,
		Squadrons: func() ([]rules.AdmSquadron, error) {
			all, err := boards()
			deps, now := squadronDepsFor(true), time.Now()
			chatEntries, _ := lanes()
			var out []rules.AdmSquadron
			activeSlots := slotSessions()
			for _, sq := range all {
				if sq.Closed() && !squadronHasRecentReport(sq, now) {
					continue
				}
				q := admiral.FromView(squadron.Derive(sq, now, deps), chatEntries, admiralProcessMatches)
				q.CoordinatorBuildSlot = q.CoordinatorSession != "" && activeSlots[q.CoordinatorSession]
				out = append(out, q)
			}
			return out, err
		},
		IdleLanes:       admiralIdleLanes(lanes, boards, slotSessions),
		ReadyWork:       admiralReadyWork,
		IdleLaneMinutes: admiralIdleLaneMinutes(prefs.IdleLaneMinutes),
		DeadOwnerVMs:    admiralDeadOwnerVMs,
		GateRegressions: func() ([]rules.AdmGateRegression, error) {
			all, err := boards()
			return admiral.GateRegressions(all), err
		},
		DoneGaps: func() ([]rules.AdmDoneGap, error) {
			var out []rules.AdmDoneGap
			for _, r := range donereceipt.OpenGaps(time.Now()) {
				out = append(out, rules.AdmDoneGap{Project: r.Project, Branch: r.Branch, Head: r.Head, Worktree: r.Worktree, Missing: r.Missing, At: r.At})
			}
			return out, nil
		},
		Usage: func() ([]rules.AdmAccount, error) {
			now := time.Now()
			rows := readFleetUsageNoProbe(now).Rows
			return admiralLimitedAccounts(rows, now, opsmetrics.SignInFingerprints(usagefleet.SameAccount())), nil
		},
		Ops: func() (*rules.OpsSnapshot, error) { return admiralOpsSource(recordOps) },
		Load: func() (float64, int, error) {
			// Test seam: pin the load per core the tick sees, so a test does
			// not depend on how busy the host is. The skip rule still applies
			// to the pinned value. Unset in production.
			if raw := os.Getenv("COMMANDEM_TEST_ADMIRAL_LOAD_PER_CORE"); raw != "" {
				if pinned, perr := strconv.ParseFloat(raw, 64); perr == nil && pinned >= 0 {
					return pinned, 0, nil
				}
			}
			snap := sysmon.Read(0)
			n, _ := resolveBuildSlots()
			states, err := buildslot.Status(n)
			if err != nil {
				return snap.LoadPerCore, 0, err
			}
			busy := 0
			for _, s := range states {
				if s.Busy {
					busy++
				}
			}
			return snap.LoadPerCore, busy, nil
		},
		Slots: func() *admiral.SlotsInfo {
			n, _, sc := resolveBuildSlotsScale()
			info := &admiral.SlotsInfo{Effective: n, Base: n}
			if sc != nil {
				info.Base, info.Adaptive, info.LoadPerCore = sc.Base, true, sc.LoadPerCore
				if !sc.ChangedAt.IsZero() {
					t := sc.ChangedAt
					info.ChangedAt = &t
				}
			}
			return info
		},
		AnsweredSteps: admiralAnsweredSteps,
		StrandedAsks:  admiralStrandedAsks,
		EmptySteps:    admiralEmptySteps,
		Unavailable: map[string]string{
			"verifier":       "verifier records have no readable store yet (journal stage); T4 and T8 cannot fire",
			"landing_policy": "landing policy is slice S4; T9 cannot fire",
		},
	}
}

// admiralUsageMaxAge bounds how old a usage row may be and still count as
// "at its limit". A row from 2026-11-27 once kept T6 firing two days later.
const admiralUsageMaxAge = 6 * time.Hour

// admiralLimitedAccounts lists the accounts whose subscription row says at
// limit. A row older than admiralUsageMaxAge, or whose window already reset, is
// not evidence about now.
func admiralLimitedAccounts(rows []usagefleet.Row, now time.Time, fingerprints map[string]string) []rules.AdmAccount {
	var out []rules.AdmAccount
	for _, r := range rows {
		if !admiralAccountAtLimit(r, now) {
			continue
		}
		pct := 0.0
		if r.UsedPct != nil {
			pct = *r.UsedPct
		}
		out = append(out, rules.AdmAccount{
			Agent: r.Provider, Account: r.Account, UsedPct: pct,
			Fingerprint: fingerprints[strings.ToLower(r.Provider)+"/"+r.Account],
		})
	}
	return out
}

func admiralAccountAtLimit(r usagefleet.Row, now time.Time) bool {
	if r.Kind != "subscription" || r.Account == "" || r.LimitState != fleetLimitAt {
		return false
	}
	if r.Freshness != nil && time.Duration(*r.Freshness)*time.Second > admiralUsageMaxAge {
		return false
	}
	if at, err := time.Parse(time.RFC3339, r.AsOf); err == nil && now.Sub(at) > admiralUsageMaxAge {
		return false
	}
	if reset, err := time.Parse(time.RFC3339, r.ResetsAt); err == nil && !reset.After(now) {
		return false
	}
	return true
}

// admiralDeadOwnerVMs feeds the Lookout's vm_dead_owner trigger from the same
// bounded tart listing and owner records the capacity view uses. A failed
// listing is an error (shown as a failed source), never an empty fleet.
func admiralDeadOwnerVMs() ([]rules.AdmDeadOwnerVM, error) {
	vms, err := planCapacityVMs(context.Background(), support.InspectionPath())
	if err != nil {
		return nil, err
	}
	dead := map[string]bool{}
	for _, name := range vmowner.DeadOwnerVMs(vms) {
		dead[name] = true
	}
	var out []rules.AdmDeadOwnerVM
	for _, v := range vms {
		if dead[v.VM] {
			out = append(out, rules.AdmDeadOwnerVM{VM: v.VM, Label: v.Label})
		}
	}
	return out, nil
}
