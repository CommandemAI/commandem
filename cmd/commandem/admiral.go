package main

import (
	"fmt"
	"github.com/CommandemAI/commandem/internal/usagefleet"
	"os"
	"os/exec"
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
	"github.com/CommandemAI/commandem/internal/outbox"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/rules"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/sysmon"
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
	if action == "staff" {
		return admiralStaffStart(cmd.Context(), args[1:], jsonOut)
	}
	max := map[string]int{"status": 1, "pause": 1, "resume": 1, "wakes": 1, "tick": 1, "mute": 2, "ack": 2, "deliver": 2, "steps": 1, "asked": 2, "relay": 1, "register": 1}
	n, known := max[action]
	if !known {
		return bad("unknown %s action %q (status, pause, resume, wakes, ack, deliver, mute, tick, steps, asked, relay, register, staff)", admiral.Label, action)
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
		st := admiral.Gather(admiralSources())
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

// admiralWatch is the Lookout wired to this machine. The owner step and the
// notification of the frequency alert use the existing paths: a Mission task
// in state ask, and the notification outbox.
func admiralWatch() *admiral.Watch {
	return &admiral.Watch{
		Dir:           filepath.Join(support.Dir(), admiral.StateDirName),
		Sources:       admiralSources,
		Quota:         admiralQuotaLine,
		FileOwnerStep: admiralFileOwnerStep,
		Relay:         admiralRelayQuiet,
		Notify: func(title, body string) error {
			return routeNote(outbox.KindAdmiral, title, body, "")
		},

		ReconcileSquadrons: squadronAutoCloseSweep,
	}
}

// admiralQuotaLine names the subscription accounts' used percentage from the
// cached (no probe) fleet usage, for the frequency alert.
func admiralQuotaLine() string {
	var parts []string
	for _, r := range readFleetUsageNoProbe(time.Now()).Rows {
		if r.Kind != "subscription" || r.UsedPct == nil {
			continue
		}
		name := r.Provider
		if r.Account != "" {
			name += " " + r.Account
		}
		parts = append(parts, fmt.Sprintf("%s %.0f%% %s", name, *r.UsedPct, r.Window))
	}
	if len(parts) == 0 {
		return "unknown (no cached usage)"
	}
	if len(parts) > 4 {
		parts = parts[:4]
	}
	return strings.Join(parts, ", ")
}

// admiralStepProject is the project whose roadmap holds Admiral's own owner
// steps. COMMANDEM_ADMIRAL_STEP_PROJECT overrides it (tests, other setups).
func admiralStepProject() string {
	if p := os.Getenv("COMMANDEM_ADMIRAL_STEP_PROJECT"); p != "" {
		return p
	}
	return "Commandem"
}

// admiralFileOwnerStep adds one Mission task in state ask to the step
// project's current Mission (status now, else the first open one), through the
// roadmap verb so every existing rule on owner steps applies.
func admiralFileOwnerStep(title, note string) error {
	p, code := resolveProject(admiralStepProject())
	if p == nil {
		return fmt.Errorf("owner step project %q not found (exit %d)", admiralStepProject(), code)
	}
	cfg, err := registry.LoadManifest(p.WorkingDir)
	if err != nil {
		return fmt.Errorf("read roadmap of %s: %w", p.Name, err)
	}
	idx := -1
	for i, m := range cfg.Missions {
		if m.Status == "now" {
			idx = i
			break
		}
		if idx < 0 && m.Status != "done" {
			idx = i
		}
	}
	if idx < 0 {
		return fmt.Errorf("%s has no open Mission to hold the owner step", p.Name)
	}
	bin, err := os.Executable()
	if err != nil {
		return err
	}
	return admiralRunOwnerStepRoadmap(exec.Command(bin, "roadmap", p.Name, "--set", strconv.Itoa(idx+1), "--expect-id", cfg.Missions[idx].Id,
		"--add-task", title, "--task-note", note, "--task-state", "ask"))
}

func admiralRunOwnerStepRoadmap(cmd *exec.Cmd) error {
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("roadmap write failed (%s). Review the owner step in Plan and try again", subprocessFailureCategory(err))
	}
	return nil
}

func admiralProcessMatches(pid int, birth string) bool {
	return agents.PIDAlive(pid) && agents.ProcLstart(pid) == birth
}

func admiralSources() admiral.Sources {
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
	prefs, _ := support.LoadPreferencesReadOnly()
	return admiral.Sources{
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
				if sq.Closed() {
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
			return admiralLimitedAccounts(readFleetUsageNoProbe(now).Rows, now), nil
		},
		Load: func() (float64, int, error) {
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
func admiralLimitedAccounts(rows []usagefleet.Row, now time.Time) []rules.AdmAccount {
	var out []rules.AdmAccount
	for _, r := range rows {
		if !admiralAccountAtLimit(r, now) {
			continue
		}
		out = append(out, rules.AdmAccount{Agent: r.Provider, Account: r.Account})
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
