package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/squadfanout"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/teambrief"
	"github.com/CommandemAI/commandem/internal/wblease"
	"github.com/CommandemAI/commandem/internal/workbench"
	"github.com/spf13/cobra"
)

type fanoutResult struct {
	DryRun     bool           `json:"dry_run"`
	Project    string         `json:"project"`
	Mission    string         `json:"mission"`
	BaseCommit string         `json:"base_commit"`
	SquadronID string         `json:"squadron_id,omitempty"`
	Members    []fanoutMember `json:"members"`
}

type fanoutMember struct {
	ID        string   `json:"id"`
	Provider  string   `json:"provider"`
	Objective string   `json:"objective"`
	Paths     []string `json:"paths"`
	Freshness string   `json:"freshness"`
	Status    string   `json:"status"`
	Slot      string   `json:"slot,omitempty"`
	Branch    string   `json:"branch,omitempty"`
	Dir       string   `json:"dir,omitempty"`
	BriefID   string   `json:"brief_id,omitempty"`

	take    takeResult
	orders  string
	started bool
}

func squadronFanout(cmd *cobra.Command, args []string) int {
	file, _ := cmd.Flags().GetString("slices")
	execute, _ := cmd.Flags().GetBool("execute")
	dryRun, _ := cmd.Flags().GetBool("dry-run")
	jsonOut, _ := cmd.Flags().GetBool("json")
	if len(args) > 1 || strings.TrimSpace(file) == "" || (execute && dryRun) {
		return squadronUsage("usage: commandem squadron fanout --slices FILE [<project>] [--dry-run|--execute]")
	}
	if execute && launchRefused() {
		return squadronErr(errors.New("squadron fanout --execute is refused from an unattended agent or plugin"))
	}
	if execute && os.Getenv(slotHeldEnv) != "" && os.Getenv("COMMANDEM_SLOT_PRIORITY") == "fast" {
		return squadronErr(errors.New("run fanout outside the fast build slot so worker checks can acquire it"))
	}
	pattern := ""
	if len(args) == 1 {
		pattern = args[0]
	}
	_, base, code := squadronBaseName(pattern)
	if base == nil {
		return code
	}
	plan, err := readFanoutPlan(file)
	if err != nil {
		return squadronErr(err)
	}
	pool := min(workbenchPoolSize(), squadfanout.MaxPerProvider)
	if err := plan.Validate(pool); err != nil {
		return squadronErr(err)
	}
	for _, slice := range plan.Slices {
		if err := checkFanoutProvider(slice.Provider); err != nil {
			return squadronErr(fmt.Errorf("slice %s: %w", slice.ID, err))
		}
	}
	mission, tasks, err := squadronMissionTasks(base, plan.Mission)
	if err != nil {
		return squadronErr(err)
	}
	trunk, err := workbench.TrunkBranch(base.WorkingDir)
	if err != nil {
		return squadronErr(err)
	}
	if trunk != "main" {
		return squadronErr(fmt.Errorf("fanout freshness checks main, but the project's workbench trunk is %s", trunk))
	}
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	checked, err := plan.CheckFresh(ctx, base.WorkingDir)
	if err != nil {
		return squadronErr(err)
	}
	result := fanoutResult{DryRun: !execute, Project: base.Name, Mission: mission, BaseCommit: checked}
	result.Members = make([]fanoutMember, 0, len(plan.Slices))
	for _, slice := range plan.Slices {
		result.Members = append(result.Members, fanoutMember{ID: slice.ID, Provider: slice.Provider, Objective: slice.Objective,
			Paths: slice.Paths, Freshness: "fresh", Status: "planned"})
	}
	if execute {
		if err := executeSquadronFanout(ctx, base, plan, pool, tasks, &result, startFanoutWorker); err != nil {
			if result.SquadronID != "" {
				fmt.Fprintf(os.Stderr, "commandem: inspect squadron %s for retained workbenches and worker status.\n", result.SquadronID)
			}
			return squadronErr(err)
		}
	}
	if jsonOut {
		return emitJSON(map[string]any{"squadron_fanout": result})
	}
	if result.DryRun {
		fmt.Printf("Dry run: %d fresh slices for %s at %s. Use --execute to start the squadron.\n", len(result.Members), result.Mission, checked)
	} else {
		fmt.Printf("Squadron %s ran %d slices for %s at %s.\n", result.SquadronID, len(result.Members), result.Mission, checked)
	}
	for _, member := range result.Members {
		fmt.Printf("  %s (%s) %s %s\n", member.ID, member.Provider, member.Status, member.Dir)
	}
	return 0
}

func checkFanoutProvider(provider string) error {
	if _, err := resolveAutopilotAgent(provider); err != nil {
		return err
	}
	if err := refuseUnverifiedSandboxEngine(provider, engineSurfaceFanout); err != nil {
		return err
	}
	return refuseToollessUnattended(provider)
}

func readFanoutPlan(path string) (squadfanout.Plan, error) {
	f, err := os.Open(path)
	if err != nil {
		return squadfanout.Plan{}, err
	}
	defer f.Close()
	return squadfanout.Read(f)
}

func preflightFanoutMain(ctx context.Context, repo, expected string) error {
	out, err := boundedGitOutput(ctx, repo, 128, "rev-parse", "--verify", "refs/heads/main^{commit}")
	if err != nil {
		return fmt.Errorf("recheck main before fanout dispatch: %w", err)
	}
	if strings.TrimSpace(out) != expected {
		return fmt.Errorf("main moved after the fanout freshness check at %s. Run fanout again", expected)
	}
	return nil
}

func renderFanoutOrders(plan squadfanout.Plan, result *fanoutResult, sq *squadron.Squadron) error {
	for i, s := range plan.Slices {
		b := teambrief.Brief{
			SchemaVersion: teambrief.SchemaVersion, Author: teambrief.Author{Kind: "squadron_launch", ID: sq.Coordinator},
			Identity: teambrief.Identity{Role: "builder", MemberID: s.ID, Tier: "worker", SquadronID: sq.ID, MissionRef: sq.MissionRef,
				Lead: &teambrief.Lead{ID: sq.Coordinator, Role: "launcher", Channel: "squadron_beat"}},
			Objective: s.Objective,
			Details:   teambrief.Details{References: []teambrief.Ref{{Kind: "commit", Value: result.BaseCommit, Note: "checked unchanged base"}}},
			Scope:     teambrief.Scope{Paths: s.Paths, DoNot: []string{"Edit only the listed paths. Leave other slices and the primary checkout alone."}},
			Gates:     []teambrief.Gate{{ID: "check", Command: s.Verify, Class: "deliverable", BaseFail: "unknown", Source: "worker_verify"}},
			Comms:     teambrief.Comms{To: sq.Coordinator, Channel: "squadron_beat", When: []string{"on_start", "on_blocked", "on_done"}, Format: teambrief.ReportFormat},
			Tools:     []string{"Use commandem slot run for builds. Coordinate so only one go test runs at a time and at most three heavy Swift builds run together."},
		}
		for _, peer := range plan.Slices {
			if peer.ID != s.ID {
				b.Team = append(b.Team, teambrief.Teammate{ID: peer.ID, Role: "builder", Agent: peer.Provider, Relation: "peer"})
			}
		}
		text, err := teambrief.Render(b, teambrief.RenderOptions{})
		if err != nil {
			return fmt.Errorf("slice %s Orders: %w", s.ID, err)
		}
		result.Members[i].orders = text
	}
	return nil
}

func executeSquadronFanout(ctx context.Context, base *registry.ProjectConfig, plan squadfanout.Plan, pool int, tasks []squadron.PlannedTask, result *fanoutResult, start fanoutStart) error {
	if load := buildslot.LoadAvg(); load > squadfanout.MaxLoad {
		return fmt.Errorf("machine load %.1f exceeds fanout capacity of %d", load, squadfanout.MaxLoad)
	}
	if err := preflightFanoutMain(ctx, base.WorkingDir, result.BaseCommit); err != nil {
		return err
	}
	now := time.Now()
	sq := squadron.New(plan.Title, base.Name, now)
	sq.MissionRef, sq.PlannedTasks, sq.Coordinator = result.Mission, tasks, "launcher"
	sq.OriginChat = strings.TrimSpace(os.Getenv("COMMANDEM_CHAT_ADDRESS"))
	if sq.OriginChat != "" {
		sq.OriginChatTab = strings.TrimSpace(os.Getenv("COMMANDEM_CHAT_PREFERENCE_KEY"))
	}
	parentSession := squadronCallerSession(sq.OriginChat)
	sq.AddEvent(now, squadron.EventCreated, sq.Coordinator, sq.Title+" at checked base "+result.BaseCommit)
	pid := os.Getpid()
	if _, err := sq.Join(squadron.JoinInput{ID: sq.Coordinator, Role: "coordinator", PID: pid, PIDStarted: agents.ProcLstart(pid),
		InProcess: true, SessionID: parentSession, ChatAddress: sq.OriginChat}, now); err != nil {
		return err
	}
	if err := renderFanoutOrders(plan, result, sq); err != nil {
		return err
	}
	defer releaseUnstartedFanout(base, sq.ID, result.Members)
	if err := takeFanoutSlots(ctx, base, sq.ID, parentSession, result, pool); err != nil {
		return err
	}
	for _, member := range result.Members {
		if _, err := sq.Join(squadron.JoinInput{ID: member.ID, Agent: member.Provider, Role: "builder", Task: member.Objective,
			Paths: member.Paths, Branch: member.Branch, Dir: member.Dir}, time.Now()); err != nil {
			return err
		}
	}
	if err := preflightFanoutMain(ctx, base.WorkingDir, result.BaseCommit); err != nil {
		return err
	}
	if err := squadron.Open().Create(sq); err != nil {
		return err
	}
	result.SquadronID = sq.ID
	return runFanoutMembers(ctx, base, plan, result, start)
}

func takeFanoutSlots(ctx context.Context, base *registry.ProjectConfig, squadID, parentSession string, result *fanoutResult, pool int) error {
	store := reservationStore(base.Name)
	if err := store.WithLock(workbench.TakeLockWait, func() error {
		if err := preflightFanoutMain(ctx, base.WorkingDir, result.BaseCommit); err != nil {
			return err
		}
		for i := range result.Members {
			member := &result.Members[i]
			lease := wblease.Lease{SchemaVersion: wblease.SchemaVersion, BaseProject: base.Name, Squadron: squadID,
				Task: member.Objective, Mission: result.Mission,
				Owner: wblease.Owner{Agent: member.Provider, ParentSession: parentSession, MemberID: member.ID}}
			code := workbenchTakeWithin(base, member.Provider, store, lease, pool, func(r takeResult) int {
				member.take = r
				member.Slot, member.Dir, member.Branch = r.Agent, r.Dir, r.Branch
				return 0
			})
			if code != 0 {
				return fmt.Errorf("could not take a workbench for slice %s", member.ID)
			}
		}
		for i := range result.Members {
			r := &result.Members[i].take
			r.Env = workbenchEnvPrepare(base, r.Agent, r.Dir)
		}
		return nil
	}); err != nil {
		return err
	}
	for i := range result.Members {
		r := &result.Members[i].take
		workbenchEnvSetup(base, r.Agent, r.Dir, r.Env)
		if r.Env != nil && (r.Env.Error != "" || r.Env.SetupError != "") {
			reportEnv(r.Env)
			return fmt.Errorf("workbench environment failed for slice %s", result.Members[i].ID)
		}
		if err := fanoutWorkbenchAtBase(ctx, *r, result.BaseCommit); err != nil {
			return err
		}
	}
	return nil
}

func fanoutWorkbenchAtBase(ctx context.Context, r takeResult, base string) error {
	head, err := boundedGitOutput(ctx, r.Dir, 128, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil || strings.TrimSpace(head) != base {
		return fmt.Errorf("workbench %s is not at the checked base %s", r.Agent, base)
	}
	status, err := boundedGitOutput(ctx, r.Dir, 4096, "status", "--porcelain")
	if err != nil || strings.TrimSpace(status) != "" {
		return fmt.Errorf("workbench %s is dirty or could not be inspected", r.Agent)
	}
	return nil
}

// Only release slots taken by this particular launch, and only without Git
// changes. A provider process that started owns its lease even if it failed.
func releaseUnstartedFanout(base *registry.ProjectConfig, squadID string, members []fanoutMember) {
	store := reservationStore(base.Name)
	for _, m := range members {
		if m.Slot == "" || m.started {
			continue
		}
		err := store.WithLock(workbench.TakeLockWait, func() error {
			lease, err := wblease.Default().Read(workbench.Slugify(base.Name), base.Name, m.Slot)
			if err != nil || lease == nil || lease.Squadron != squadID || lease.Owner.MemberID != m.ID {
				return err
			}
			state, err := workbench.LookupRequired(base.WorkingDir, m.Slot)
			if err != nil {
				return err
			}
			if state.Dirty || state.Ahead > 0 {
				return errors.New("workbench has changes and remains reserved")
			}
			return releaseWorkbenchLocked(base, store, m.Slot)
		})
		if err != nil {
			fmt.Fprintf(os.Stderr, "commandem: retained %s for slice %s: %v\n", m.Slot, m.ID, err)
		}
	}
}

type fanoutProcess struct {
	PID  int
	Wait func() error
}

type fanoutStart func(context.Context, string, string, squadfanout.Slice, fanoutMember) (fanoutProcess, error)

func startFanoutWorker(ctx context.Context, squadID, mission string, slice squadfanout.Slice, member fanoutMember) (fanoutProcess, error) {
	binary, err := os.Executable()
	if err != nil {
		return fanoutProcess{}, err
	}
	// The fast lane is a single shared build slot. All automatic fanout
	// verifiers serialize there while provider workers themselves run in parallel.
	verify := shellQuote(binary) + " slot run --priority fast --label " + shellQuote("fanout-"+slice.ID) +
		" -- sh -ec " + shellQuote(slice.Verify)
	cmd := exec.CommandContext(ctx, binary, "autopilot", "--agent", slice.Provider, "--yes", "--seed=false",
		"--on-limit", "stop", "--failover=", "--mission", mission, "--verify", verify, "--", member.take.Project, member.orders)
	cmd.Dir = member.Dir
	cmd.Cancel = func() error { return cmd.Process.Signal(os.Interrupt) }
	cmd.WaitDelay = 10 * time.Second
	cmd.Stdout, cmd.Stderr = os.Stderr, os.Stderr
	swiftJobs := 4
	if configured, err := strconv.Atoi(os.Getenv("COMMANDEM_SWIFT_JOBS")); err == nil && configured > 0 {
		swiftJobs = min(swiftJobs, configured)
	}
	cmd.Env = append(os.Environ(), slotHeldEnv+"=", "COMMANDEM_SQUADRON="+squadID,
		"COMMANDEM_SQUADRON_MEMBER="+slice.ID, "COMMANDEM_SQUADRON_TASK="+slice.Objective, "COMMANDEM_SWIFT_JOBS="+strconv.Itoa(swiftJobs))
	if member.take.Env != nil {
		cmd.Env = append(cmd.Env, member.take.Env.env...)
	}
	if err := cmd.Start(); err != nil {
		return fanoutProcess{}, err
	}
	return fanoutProcess{PID: cmd.Process.Pid, Wait: cmd.Wait}, nil
}

func runFanoutMembers(ctx context.Context, base *registry.ProjectConfig, plan squadfanout.Plan, result *fanoutResult, start fanoutStart) error {
	type completion struct {
		index int
		err   error
	}
	finished := make(chan completion, len(result.Members))
	started := 0
	var failures []error
	for i := range result.Members {
		m := &result.Members[i]
		if err := preflightFanoutMain(ctx, base.WorkingDir, result.BaseCommit); err != nil {
			failures = append(failures, err)
			break
		}
		if load := buildslot.LoadAvg(); load > squadfanout.MaxLoad {
			failures = append(failures, fmt.Errorf("machine load %.1f exceeds fanout capacity of %d", load, squadfanout.MaxLoad))
			break
		}
		if err := fanoutWorkbenchAtBase(ctx, m.take, result.BaseCommit); err != nil {
			failures = append(failures, err)
			break
		}
		proc, err := start(ctx, result.SquadronID, result.Mission, plan.Slices[i], *m)
		if err != nil {
			failures = append(failures, fmt.Errorf("start slice %s: %w", m.ID, err))
			break
		}
		m.started, m.Status = true, "running"
		started++
		if err := squadronUpdate(result.SquadronID, func(s *squadron.Squadron) error {
			_, err := s.Join(squadron.JoinInput{ID: m.ID, PID: proc.PID, PIDStarted: agents.ProcLstart(proc.PID)}, time.Now())
			return err
		}); err != nil {
			failures = append(failures, fmt.Errorf("record running slice %s: %w", m.ID, err))
		}
		go func() { finished <- completion{index: i, err: proc.Wait()} }()
	}
	for i := started; i < len(result.Members); i++ {
		m := &result.Members[i]
		m.Status = "not_started"
		if err := finishFanoutMember(result.SquadronID, m, "fanout stopped before this slice started"); err != nil {
			failures = append(failures, err)
		}
	}
	workerFailures := make([]error, started)
	for range started {
		done := <-finished
		m := &result.Members[done.index]
		reason := ""
		if done.err != nil {
			m.Status = "failed"
			reason = done.err.Error()
			workerFailures[done.index] = fmt.Errorf("slice %s ended unsuccessfully: %w", m.ID, done.err)
		} else {
			m.Status = "done"
		}
		// Record the exact scope sent to the dispatch process even when it
		// exits unsuccessfully. This is not a provider delivery receipt.
		id, err := ordersStore().Save(m.orders, result.Project, m.ID, time.Now())
		if err != nil {
			workerFailures[done.index] = errors.Join(workerFailures[done.index], fmt.Errorf("store Orders for slice %s: %w", m.ID, err))
		} else {
			m.BriefID = id
		}
		if err := finishFanoutMember(result.SquadronID, m, reason); err != nil {
			workerFailures[done.index] = errors.Join(workerFailures[done.index], err)
		}
	}
	for _, err := range workerFailures {
		if err != nil {
			failures = append(failures, err)
		}
	}
	if err := squadronUpdate(result.SquadronID, func(s *squadron.Squadron) error {
		return s.Leave(s.CurrentCoordinator(), len(failures) == 0, "fanout finished", time.Now())
	}); err != nil {
		failures = append(failures, err)
	}
	return errors.Join(failures...)
}

func finishFanoutMember(id string, m *fanoutMember, reason string) error {
	return squadronUpdate(id, func(s *squadron.Squadron) error {
		member := s.Member(m.ID)
		if member == nil {
			return fmt.Errorf("fanout member %s is missing", m.ID)
		}
		if m.BriefID != "" {
			member.BriefID = m.BriefID
		}
		if !member.Live() {
			return nil
		}
		return s.Leave(m.ID, m.Status == "done", reason, time.Now())
	})
}
