package main

// `commandem squadron new|fanout|join|beat|leave|ls|show|stop|close` is the verb over
// internal/squadron: a group of agent lanes working one job, visible whether or
// not Commandem launched them. Lanes write themselves in with plain shell calls
// (a Claude subagent has only Bash), so identity is the --squadron and --as
// pair (or COMMANDEM_SQUADRON / COMMANDEM_SQUADRON_MEMBER), never the cwd.
//
// new, join, beat, leave, ls, show and close only REPORT and are allowed inside
// an unattended run or plugin. stop changes dispatch and is refused there.
// Stop uses a linked launcher's brake, targets a recorded pid (verified by
// its start time), or writes a stop note for an in-process lane. It never
// pattern-kills. See the squadron view design note (internal).

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/applife"
	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/chatlanes"
	"github.com/CommandemAI/commandem/internal/laneid"
	"github.com/CommandemAI/commandem/internal/missiongrade"
	"github.com/CommandemAI/commandem/internal/missionstep"
	"github.com/CommandemAI/commandem/internal/process"
	"github.com/CommandemAI/commandem/internal/pushaudit"
	"github.com/CommandemAI/commandem/internal/readyreport"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/squadron"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/swarm"
	"github.com/CommandemAI/commandem/internal/workbench"
)

func squadronUnattended() bool {
	return os.Getenv("COMMANDEM_AGENT_RUN") == "1" || os.Getenv("COMMANDEM_PLUGIN") == "1"
}

func squadronErr(err error) int {
	fmt.Fprintf(os.Stderr, "commandem: %v\n", err)
	return 1
}

func squadronUsage(msg string) int {
	fmt.Fprintf(os.Stderr, "commandem: %s\n", msg)
	return 2
}

func cmdSquadron(cmd *cobra.Command, args []string) int {
	if len(args) == 0 {
		args = []string{"ls"}
	}
	action, rest := args[0], args[1:]
	if cmd.Flags().Changed("ready") && action != "beat" {
		return squadronUsage("--ready requires squadron beat.")
	}
	if (action != "bind" && cmd.Flags().Changed("confirm")) ||
		(action != "bind" && action != "join" && cmd.Flags().Changed("lane-key")) {
		return squadronUsage("--confirm requires squadron bind; --lane-key requires squadron bind or join.")
	}
	switch action {
	case "new":
		return squadronNew(cmd, rest)
	case "fanout":
		return squadronFanout(cmd, rest)
	case "join":
		return squadronJoin(cmd, rest)
	case "beat":
		return squadronBeat(cmd, rest)
	case "leave":
		return squadronLeave(cmd, rest)
	case "ls", "list":
		return squadronLs(cmd, rest)
	case "show":
		return squadronShow(cmd, rest)
	case "stop":
		return squadronStop(cmd, rest)
	case "close":
		return squadronClose(cmd, rest)
	case "link":
		return squadronLink(cmd, rest)
	case "rename":
		return squadronRename(cmd, rest)
	case "handoff":
		return squadronHandoff(cmd, rest)
	case "bind":
		return squadronBind(cmd, rest)
	case "duty":
		return squadronDuty(cmd, rest)
	case "claim", "done":
		return squadronClaimOrDone(cmd, rest, action == "done")
	case "queue", "release":
		return squadronQueueControl(cmd, rest, action == "release")
	case "messages":
		return squadronMessages(cmd, rest)
	}
	return squadronUsage(fmt.Sprintf("unknown squadron action %q (new, fanout, join, beat, leave, ls, show, stop, close, link, rename, handoff, bind, duty, claim, done, queue, release, messages)", action))
}

// squadronBaseName resolves a project pattern to its BASE project name: a
// workbench is an attribute of its base (the DECISIONS note (internal) 2).
// An empty pattern infers the project from the cwd.
func squadronBaseName(pattern string) (string, *registry.ProjectConfig, int) {
	cfg, code := workbenchBase(pattern)
	if cfg == nil {
		return "", nil, code
	}
	base, _ := normalizeWorkbenchSender(cfg.Name)
	if base != cfg.Name {
		if bc, c2 := resolveConfig(base); bc != nil {
			return base, bc, 0
		} else if c2 != 0 {
			return cfg.Name, cfg, 0
		}
	}
	return cfg.Name, cfg, 0
}

// squadronCwdLane names the workbench slot the cwd sits in, if any: the member
// name and directory used when --as / --dir are absent.
func squadronCwdLane() (name, dir string) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", ""
	}
	configs, err := registry.Load()
	if err != nil {
		return "", ""
	}
	best := -1
	for i, c := range configs {
		if c.WorkingDir == "" || !workbench.IsLaneProject(c.Tags, c.WorkingDir) {
			continue
		}
		if strings.HasPrefix(cwd+string(filepath.Separator), c.WorkingDir+string(filepath.Separator)) &&
			(best < 0 || len(c.WorkingDir) > len(configs[best].WorkingDir)) {
			best = i
		}
	}
	if best < 0 {
		return "", ""
	}
	c := configs[best]
	base, wb := normalizeWorkbenchSender(c.Name)
	if wb == "" {
		return "", ""
	}
	return strings.TrimPrefix(wb, base+"-"), c.WorkingDir
}

type squadronIdent struct {
	sq     *squadron.Squadron
	member string
}

// squadronResolveRef loads the squadron named by --squadron, the positional id
// or COMMANDEM_SQUADRON.
func squadronResolveRef(cmd *cobra.Command, positionalID string) (*squadron.Squadron, int) {
	ref := positionalID
	if ref == "" {
		ref, _ = cmd.Flags().GetString("squadron")
	}
	if ref == "" {
		ref = os.Getenv("COMMANDEM_SQUADRON")
	}
	if ref == "" {
		return nil, squadronUsage("a squadron id, handle or name is required (--squadron REF or COMMANDEM_SQUADRON)")
	}
	sq, err := squadron.Open().Resolve(ref)
	if err != nil {
		return nil, squadronErr(err)
	}
	return sq, 0
}

func squadronMemberName(cmd *cobra.Command) string {
	if v, _ := cmd.Flags().GetString("as"); v != "" {
		return v
	}
	if v := os.Getenv("COMMANDEM_SQUADRON_MEMBER"); v != "" {
		return v
	}
	n, _ := squadronCwdLane()
	return n
}

// squadronCheckProject verifies an optional project pattern names the
// squadron's own project.
func squadronCheckProject(pattern string, sq *squadron.Squadron) int {
	if pattern == "" {
		return 0
	}
	base, _, code := squadronBaseName(pattern)
	if base == "" {
		return code
	}
	if base != sq.Project {
		return squadronErr(fmt.Errorf("squadron %s belongs to project %s, not %s", sq.ID, sq.Project, base))
	}
	return 0
}

func squadronJSONWarnings(ws []squadron.ClaimWarning) []map[string]any {
	out := []map[string]any{}
	for _, w := range ws {
		out = append(out, map[string]any{
			"kind": w.Kind, "value": w.Value, "holder": w.Holder,
			"holder_status": string(w.HolderStatus), "holder_age_seconds": int(w.HolderAge.Seconds()),
		})
	}
	return out
}

// squadronWarn prints claim warnings on stderr (never stdout) unless the owner
// already answered "proceed, always". The claim itself is already recorded.
func squadronWarn(cmd *cobra.Command, ws []squadron.ClaimWarning) {
	if len(ws) == 0 {
		return
	}
	prefs, _ := support.LoadPreferences()
	if always, _ := cmd.Flags().GetBool("always"); always && !prefs.SquadronClaimOverlapProceed {
		prefs.SquadronClaimOverlapProceed = true
		if err := support.SavePreferences(prefs); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: could not save the answer: %v\n", err)
		} else {
			fmt.Fprintln(os.Stderr, "commandem: remembered: claim overlaps proceed without a warning (commandem prefs --set squadron_claim_overlap_proceed false to undo).")
		}
		return
	}
	if prefs.SquadronClaimOverlapProceed {
		return
	}
	for _, w := range ws {
		fmt.Fprintf(os.Stderr, "commandem: warning: %s\n", w)
	}
	fmt.Fprintln(os.Stderr, "commandem: proceeding; the overlap is recorded. Add --always to stop being warned (saved preference).")
}

// ---- derivation -----------------------------------------------------------

// squadronDeps wires the real observations into squadron.Derive. Each is lazy
// and cached for the one command invocation, so `ls` over many squadrons costs
// at most one process inventory, one receipts read and one git read per dir.
func squadronDeps() squadron.Deps { return squadronDepsFor(false) }

// gitEntry is one dir's cached git observation.
type gitEntry struct {
	once  sync.Once
	state squadron.GitState
	ok    bool
}

// squadronPrefetchWorkers bounds the concurrent git observations of one list.
const squadronPrefetchWorkers = 4

// squadronPrefetchGit observes the distinct dirs in a bounded pool so the
// serial derivation that follows reads only warm cache entries. Lanes, cwds,
// waiters and receipts are likewise read once per list, not once per squadron.
func squadronPrefetchGit(git func(string) (squadron.GitState, bool), dirs []string) {
	work := make(chan string)
	var wg sync.WaitGroup
	for i := 0; i < min(squadronPrefetchWorkers, len(dirs)); i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for d := range work {
				git(d)
			}
		}()
	}
	for _, d := range dirs {
		work <- d
	}
	close(work)
	wg.Wait()
}

// squadronObserveGit is the git observer behind the squadron views; tests
// swap it to count calls.
var squadronObserveGit = squadron.ObserveGit

// squadronDepsFor is squadronDeps; brief skips git observation (the slow part
// of `ls`), so git-derived fields are absent from the output.
func squadronDepsFor(brief bool) squadron.Deps {
	prefs, _ := support.LoadPreferences()
	var (
		laneOnce sync.Once
		lanes    []chatlanes.Entry
		lanesOK  bool
		cwdOnce  sync.Once
		cwds     []string
		cwdsOK   bool
		gitMu    sync.Mutex
		gitCache = map[string]*gitEntry{}
		waitOnce sync.Once
		waiters  []squadron.Waiter
		rcptOnce sync.Once
		receipts []agents.Receipt
	)
	gitOf := func(dir string) (squadron.GitState, bool) {
		if brief {
			return squadron.GitState{}, false
		}
		// One entry per dir, so distinct dirs observe concurrently and the
		// same dir is read once.
		gitMu.Lock()
		e, ok := gitCache[dir]
		if !ok {
			e = &gitEntry{}
			gitCache[dir] = e
		}
		gitMu.Unlock()
		e.once.Do(func() { e.state, e.ok = squadronObserveGit(dir) })
		return e.state, e.ok
	}
	readLanes := func() {
		laneOnce.Do(func() {
			if snap, err := chatlanes.Read(support.InspectionPath("chat_processes.json")); err == nil {
				lanes = snap.Lanes
				lanesOK = snap.SourceStatus == chatlanes.SourceAvailable && len(snap.Warnings) == 0
			}
		})
	}
	readCwds := func() {
		cwdOnce.Do(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
			defer cancel()
			rows, err := workbench.RunningCwdsChecked(ctx)
			cwds, cwdsOK = rows, err == nil
		})
	}
	return squadron.Deps{
		StaleMinutes: prefs.SquadronStaleMinutes,
		PIDAlive: func(pid int, started string) bool {
			if !agents.PIDAlive(pid) {
				return false
			}
			if started != "" {
				if now := agents.ProcLstart(pid); now != "" && now != started {
					return false // the pid was reused by another process
				}
			}
			return true
		},
		SessionAlive: func(m squadron.Member) (int, bool) {
			readLanes()
			return squadronSessionProcess(lanes, m, agents.PIDAlive, agents.ProcLstart)
		},
		DirBusy: func(dir string) bool {
			readCwds()
			return workbench.IsBusy(dir, cwds)
		},
		ClaimInventoryKnown: func(m squadron.Member) bool {
			hasDir := m.WorkbenchDir != ""
			hasSession := m.LaneKey != "" || m.SessionID != "" || m.ChatAddress != ""
			if hasDir {
				readCwds()
			}
			if hasSession {
				readLanes()
			}
			return (hasDir || hasSession) && (!hasDir || cwdsOK) && (!hasSession || lanesOK)
		},
		Git: gitOf,
		AppDisruption: func() time.Time {
			return applife.Disruption(filepath.Join(support.Dir(), "app_lifecycle_state.json"))
		},
		ProjectLanes: func(project string) []squadron.LaneTouch {
			if brief {
				return nil // brief views skip git; outside lanes need it
			}
			return projectLanes(project, gitOf)
		},
		SlotWait: func(m squadron.Member) (int, int, bool) {
			waitOnce.Do(func() { waiters = squadron.ReadWaiters(squadron.DefaultWaitersDir(), agents.PIDAlive) })
			return squadron.WaitFor(waiters, m)
		},
		Receipts: func(m squadron.Member) (squadron.Grade, bool) {
			rcptOnce.Do(func() { receipts, _ = agents.RecentReceipts(500) })
			branch := m.Branch
			if branch == "" && m.WorkbenchDir != "" {
				if g, ok := gitOf(m.WorkbenchDir); ok {
					branch = g.Branch
				}
			}
			var best missiongrade.TrustResult
			n, cost, found := 0, 0.0, false
			for _, r := range receipts {
				if !((m.RunID != "" && r.RunID == m.RunID) || (branch != "" && r.Branch == branch)) {
					continue
				}
				n++
				cost += r.CostUSD
				t := missionstep.ReceiptTrust(r)
				if !found || missiongrade.TrustStrength(t.State) > missiongrade.TrustStrength(best.State) {
					best, found = t, true
				}
			}
			if n == 0 {
				return squadron.Grade{}, false
			}
			// A receipt's gate ran on the work only, so this never yields
			// "verified"; fail-first is "seen" only on a verifier base arm.
			return squadron.Grade{
				State: string(best.State), Label: best.Label, KnownBy: best.KnownBy,
				FailFirstSeen: best.State == missiongrade.TrustStateVerified, Receipts: n, CostUSD: cost,
			}, true
		},
	}
}

func squadronView(sq *squadron.Squadron) squadron.View {
	squadronMigrateLaneKeys(sq)
	return squadronLaneView(squadron.Derive(sq, time.Now(), squadronDeps()))
}

// squadronShowView is the `show` view: squadronView plus the per-member
// workspace facts the expanded squadron view renders.
func squadronShowView(ctx context.Context, sq *squadron.Squadron) squadron.View {
	d := squadronDeps()
	now := time.Now()
	d.Workspace = true
	d.Build = squadronBuildProbe()
	d.WorkbenchState = squadronWorkspaceLeaseState(sq.Project, now)
	squadronMigrateLaneKeys(sq)
	return squadronLaneView(deriveSquadronCloseView(sq, now, d, func() context.Context { return ctx }))
}

// squadronBuildProbe reads the build slots once and reports a running job whose
// label matches the member's BuildLabel or whose cwd is inside its workbench.
func squadronBuildProbe() func(m squadron.Member) (string, bool) {
	var (
		once   sync.Once
		states []buildslot.SlotState
	)
	return func(m squadron.Member) (string, bool) {
		once.Do(func() {
			n, _, _ := resolveBuildSlotsScale()
			states, _ = buildslot.Status(n)
		})
		for _, s := range states {
			h := s.Holder
			if !s.Busy || h == nil {
				continue
			}
			inDir := m.WorkbenchDir != "" && (h.CWD == m.WorkbenchDir || strings.HasPrefix(h.CWD, strings.TrimSuffix(m.WorkbenchDir, "/")+"/"))
			if inDir || (m.BuildLabel != "" && h.Label == m.BuildLabel) {
				return h.Label, true
			}
		}
		return m.BuildLabel, false
	}
}

// The origin's live writer can upgrade an address-only board before it
// records its next change. Other lanes cannot claim the legacy origin.
func squadronUpdate(id string, mutate func(*squadron.Squadron) error) error {
	address := strings.TrimSpace(os.Getenv("COMMANDEM_CHAT_ADDRESS"))
	tab := strings.TrimSpace(os.Getenv("COMMANDEM_CHAT_PREFERENCE_KEY"))
	return squadron.Open().Update(id, func(s *squadron.Squadron) error {
		prior := s.OriginChatTab
		migrated := squadronMigrateLaneKeys(s)
		if address != "" && tab != "" {
			_ = s.UpgradeOrigin(address, tab)
		}
		err := mutate(s)
		if (migrated || s.OriginChatTab != prior) && errors.Is(err, squadron.ErrSkipWrite) {
			return nil
		}
		return err
	})
}

// ---- actions --------------------------------------------------------------

func squadronNew(cmd *cobra.Command, rest []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	title, _ := cmd.Flags().GetString("title")
	missionArg, _ := cmd.Flags().GetString("mission")
	swarmID, _ := cmd.Flags().GetString("swarm")
	pattern := ""
	if len(rest) > 1 {
		return squadronUsage("usage: commandem squadron new [<project>] --title T [--mission M] [--swarm ID] [--as NAME]")
	}
	if len(rest) == 1 {
		pattern = rest[0]
	}
	standing, _ := cmd.Flags().GetBool("standing")
	if strings.TrimSpace(title) == "" && !standing {
		return squadronUsage("squadron new needs --title")
	}
	if strings.TrimSpace(title) == "" {
		title = "Standing squadron"
	}
	base, cfg, code := squadronBaseName(pattern)
	if base == "" {
		return code
	}
	if standing {
		unlock, err := store.Lock(filepath.Join(squadron.Open().Dir(), "standing-new"))
		if err != nil {
			return squadronErr(err)
		}
		defer unlock()
		if existing, err := squadronOpenStanding(base); err != nil {
			return squadronErr(err)
		} else if existing != nil {
			return squadronEmitNew(existing, jsonOut)
		}
	}
	now := time.Now()
	sq := squadron.New(title, base, now)
	sq.Standing = standing
	sq.SwarmID = swarmID
	sq.OriginChat = strings.TrimSpace(os.Getenv("COMMANDEM_CHAT_ADDRESS"))
	chatAddress, _ := cmd.Flags().GetString("chat-address")
	if sq.OriginChat == "" {
		sq.OriginChat = strings.TrimSpace(chatAddress)
	} else {
		sq.OriginChatTab = strings.TrimSpace(os.Getenv("COMMANDEM_CHAT_PREFERENCE_KEY"))
	}
	if missionArg == "" {
		fmt.Fprintln(os.Stderr, "commandem: warning: this squadron has no Mission (--mission); its work will not link to the roadmap.")
	} else {
		ref, tasks, err := squadronMissionTasks(cfg, missionArg)
		if err != nil {
			return squadronErr(err)
		}
		sq.MissionRef, sq.PlannedTasks = ref, tasks
	}
	if coord, _ := cmd.Flags().GetString("as"); coord != "" {
		sq.Coordinator = coord
	} else if v := os.Getenv("COMMANDEM_SQUADRON_MEMBER"); v != "" {
		sq.Coordinator = v
	}
	sq.AddEvent(now, squadron.EventCreated, sq.Coordinator, sq.Title)
	if sq.Coordinator != "" {
		ci := squadron.JoinInput{ID: sq.Coordinator, Role: "coordinator", ChatAddress: sq.OriginChat}
		if chatAddress != "" {
			ci.ChatAddress = chatAddress
		}
		ci.SessionID = squadronCallerSession(ci.ChatAddress)
		ci.LaneKey = verifiedSquadronLaneKey()
		if ci.LaneKey != "" {
			if _, err := squadronResolveProjectLane(sq.Project, ci.LaneKey); err != nil {
				return squadronErr(err)
			}
			if _, err := sq.JoinWithVerifiedLane(ci, ci.LaneKey, now); err != nil {
				return squadronErr(err)
			}
			if err := sq.BindCoordinator(ci.ID, ci.LaneKey, now); err != nil {
				return squadronErr(err)
			}
		} else if _, err := sq.Join(ci, now); err != nil {
			return squadronErr(err)
		}
	}
	if err := squadron.Open().Create(sq); err != nil {
		return squadronErr(err)
	}
	return squadronEmitNew(sq, jsonOut)
}

func squadronEmitNew(sq *squadron.Squadron, jsonOut bool) int {
	if jsonOut {
		return emitJSON(map[string]any{"squadron": squadronView(sq)})
	}
	fmt.Println(sq.ID)
	if n := len(sq.PlannedTasks); n > 0 {
		fmt.Fprintf(os.Stderr, "commandem: squadron %s created with %d open Mission task(s) to assign (join --task-ref N).\n", sq.ID, n)
	} else {
		fmt.Fprintf(os.Stderr, "commandem: squadron %s created. Lanes join with `commandem squadron join --squadron %s --as NAME --role R --task \"...\"`.\n", sq.ID, sq.ID)
	}
	return 0
}

// squadronMissionTasks resolves a Mission reference (Project@m-id, m-id, or
// legacy Project#N) and returns its durable ref plus one planned task per OPEN
// task (not done, not skipped), the launch-from-a-Mission fill.
func squadronMissionTasks(cfg *registry.ProjectConfig, raw string) (string, []squadron.PlannedTask, error) {
	raw = strings.TrimSpace(raw)
	// The registry index does not carry Missions; read the manifest itself.
	mf, err := registry.LoadManifest(cfg.WorkingDir)
	if err != nil {
		return "", nil, fmt.Errorf("cannot read %s manifest: %w", cfg.Name, err)
	}
	cfg = &mf
	if !strings.ContainsAny(raw, "@#") {
		raw = cfg.Name + "@" + raw
	}
	ref, ok := roadmap.CanonicalizeRef(cfg.Name, raw, cfg.Missions)
	if !ok {
		return "", nil, fmt.Errorf("Mission %q not found in %s (use Project@m-id or an m-id)", raw, cfg.Name)
	}
	idx, _ := ref.Resolve(cfg.Missions)
	var tasks []squadron.PlannedTask
	for i, t := range cfg.Missions[idx].Tasks {
		if t.Done || t.TaskState() == "skip" || t.TaskState() == "done" {
			continue
		}
		tasks = append(tasks, squadron.PlannedTask{Ref: strconv.Itoa(i + 1), TaskID: t.Id, Title: t.Title})
	}
	return ref.String(), tasks, nil
}

// squadronCallerSession binds only the current chat, never a guessed lane: an
// address other than the caller's own is never resolved.
func squadronCallerSession(address string) string {
	if address == "" || address != strings.TrimSpace(os.Getenv("COMMANDEM_CHAT_ADDRESS")) {
		return ""
	}
	return laneid.Caller().SessionID
}

func squadronJoinFromFlags(cmd *cobra.Command, member string) squadron.JoinInput {
	str := func(n string) string { v, _ := cmd.Flags().GetString(n); return v }
	claims, _ := cmd.Flags().GetStringArray("claim")
	paths, _ := cmd.Flags().GetStringArray("paths")
	pid, _ := cmd.Flags().GetInt("pid")
	inProc, _ := cmd.Flags().GetBool("in-process")
	in := squadron.JoinInput{
		ID: member, Role: str("role"), Agent: str("agent"), Model: str("model"), Account: str("account"),
		ChatAddress: str("chat-address"),
		Dir:         str("dir"), SessionID: str("session"), Task: str("task"), TaskRef: str("task-ref"), BuildLabel: str("build-label"),
		Claims: claims, Paths: paths, InProcess: inProc, Status: squadron.Status(str("status")),
	}
	if pid > 0 {
		in.PID, in.PIDStarted = pid, agents.ProcLstart(pid)
	}
	// A launcher that cannot pass flags (heavy.sh's auto-join) names the lane
	// through the environment. An explicit flag always wins.
	envDefault := func(dst *string, name string) {
		if *dst == "" {
			*dst = strings.TrimSpace(os.Getenv(name))
		}
	}
	envDefault(&in.Agent, "COMMANDEM_SQUADRON_AGENT")
	envDefault(&in.Model, "COMMANDEM_SQUADRON_MODEL")
	envDefault(&in.ChatAddress, "COMMANDEM_CHAT_ADDRESS")
	if in.SessionID == "" {
		in.SessionID = squadronCallerSession(in.ChatAddress)
	}
	if in.Account == "" {
		if snap, err := chatlanes.Read(support.InspectionPath("chat_processes.json")); err == nil {
			in.Account = squadronLaneAccount(snap.Lanes, in.SessionID, in.ChatAddress)
		}
	}
	if in.Dir == "" {
		if _, d := squadronCwdLane(); d != "" {
			in.Dir = d
		}
	}
	return in
}

// squadronLaneAccount returns the account the lane's chat was started on, from
// the lane ledger, matched by exact session and then by address. It returns ""
// when the ledger has no row, the row records no account, or the rows disagree.
func squadronLaneAccount(lanes []chatlanes.Entry, session, address string) string {
	match := func(ok func(chatlanes.Entry) bool) string {
		account := ""
		for _, l := range lanes {
			if !ok(l) {
				continue
			}
			if l.Account == nil || *l.Account == "" || (account != "" && account != *l.Account) {
				return ""
			}
			account = *l.Account
		}
		return account
	}
	if session != "" {
		if a := match(func(l chatlanes.Entry) bool { return l.SessionID != nil && *l.SessionID == session }); a != "" {
			return a
		}
	}
	if address != "" {
		return match(func(l chatlanes.Entry) bool { return l.Address != nil && *l.Address == address })
	}
	return ""
}

func squadronJoin(cmd *cobra.Command, rest []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	if len(rest) > 1 {
		return squadronUsage("usage: commandem squadron join [<project>] --squadron ID --as NAME --role R --task \"...\"")
	}
	pattern := ""
	if len(rest) == 1 {
		pattern = rest[0]
	}
	var sq *squadron.Squadron
	if ref, _ := cmd.Flags().GetString("squadron"); ref == "" && os.Getenv("COMMANDEM_SQUADRON") == "" && pattern != "" {
		// A lane enrolls by project alone: the project's single open squadron.
		base, _, c := squadronBaseName(pattern)
		if base == "" {
			return c
		}
		var why string
		if sq, why = soleOpenSquadron(squadron.Open(), base); sq == nil {
			if ifOpen, _ := cmd.Flags().GetBool("if-open"); ifOpen {
				if jsonOut {
					return emitJSON(map[string]any{"outside_squadron": true, "reason": why})
				}
				fmt.Fprintf(os.Stderr, "commandem: outside any squadron (%s).\n", why)
				return 0
			}
			return squadronErr(errors.New(why))
		}
	}
	if sq == nil {
		var code int
		if sq, code = squadronResolveRef(cmd, ""); sq == nil {
			return code
		}
	}
	if c := squadronCheckProject(pattern, sq); c != 0 {
		return c
	}
	member := squadronMemberName(cmd)
	if member == "" {
		return squadronUsage("a member name is required (--as NAME, COMMANDEM_SQUADRON_MEMBER, or run from a workbench)")
	}
	in := squadronJoinFromFlags(cmd, member)
	in.EnrolledBy = "manual"
	if v, _ := cmd.Flags().GetString("enrolled-by"); v != "" {
		switch v {
		case "dispatch", "fanout", "manual":
			in.EnrolledBy = v
		default:
			return squadronUsage("--enrolled-by must be dispatch, fanout or manual")
		}
	}
	var warns []squadron.ClaimWarning
	err := squadronUpdate(sq.ID, func(s *squadron.Squadron) error {
		var err error
		if err := squadronJoinLane(cmd, s, &in); err != nil {
			return err
		}
		observe := verifiedSquadronLaneKey
		if cmd.Flags().Changed("lane-key") {
			observe = func() string { return in.LaneKey }
		}
		warns, err = joinSquadronMember(s, in, time.Now(), observe)
		return err
	})
	if err != nil {
		return squadronErr(err)
	}
	squadronWarn(cmd, warns)
	return squadronEmitMember(sq.ID, member, warns, jsonOut, "joined")
}

func squadronEmitMember(id, member string, warns []squadron.ClaimWarning, jsonOut bool, verb string) int {
	sq, err := squadron.Open().Load(id)
	if err != nil {
		return squadronErr(err)
	}
	v := squadronView(sq)
	for _, m := range v.Members {
		if m.ID == member {
			if jsonOut {
				return emitJSON(map[string]any{"member": m, "squadron_id": id, "squadron_handle": sq.Handle, "warnings": squadronJSONWarnings(warns)})
			}
			fmt.Printf("%s %s %s (%s)\n", member, verb, id, m.Status)
			return 0
		}
	}
	return squadronErr(fmt.Errorf("member %q missing after write", member))
}

func squadronBeat(cmd *cobra.Command, rest []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	if len(rest) > 1 {
		return squadronUsage("usage: commandem squadron beat [<project>] --squadron ID --as NAME [--task \"...\"] [--status S] [--blocked \"reason\"]")
	}
	pattern := ""
	if len(rest) == 1 {
		pattern = rest[0]
	}
	sq, code := squadronResolveRef(cmd, "")
	if sq == nil {
		return code
	}
	if c := squadronCheckProject(pattern, sq); c != 0 {
		return c
	}
	member := squadronMemberName(cmd)
	if member == "" {
		return squadronUsage("a member name is required (--as NAME, COMMANDEM_SQUADRON_MEMBER, or run from a workbench)")
	}
	f := cmd.Flags()
	in := squadron.BeatInput{ID: member}
	status, _ := f.GetString("status")
	in.Status = squadron.Status(status)
	if f.Changed("task") {
		v, _ := f.GetString("task")
		in.Task = &v
	}
	if f.Changed("task-ref") {
		v, _ := f.GetString("task-ref")
		in.TaskRef = &v
	}
	if f.Changed("blocked") {
		v, _ := f.GetString("blocked")
		in.Blocked = &v
	}
	if f.Changed("fail-first-seen") {
		v, _ := f.GetString("fail-first-seen")
		in.FailFirst = &v
	}
	if f.Changed("build-label") {
		v, _ := f.GetString("build-label")
		in.BuildLabel = &v
	}
	if f.Changed("tokens") {
		v, _ := f.GetInt64("tokens")
		in.Tokens = &v
	}
	if f.Changed("cost") {
		v, _ := f.GetFloat64("cost")
		in.CostUSD = &v
	}
	if f.Changed("session") {
		v, _ := f.GetString("session")
		in.SessionID = &v
	}
	for _, a := range []struct {
		flag string
		dst  **string
	}{{"agent", &in.Agent}, {"model", &in.Model}, {"account", &in.Account}, {"chat-address", &in.ChatAddress}} {
		if f.Changed(a.flag) {
			v, _ := f.GetString(a.flag)
			*a.dst = &v
		}
	}
	if in.SessionID == nil {
		address := strings.TrimSpace(os.Getenv("COMMANDEM_CHAT_ADDRESS"))
		if in.ChatAddress != nil {
			address = *in.ChatAddress
		}
		if session := squadronCallerSession(address); session != "" {
			in.SessionID = &session
			in.ChatAddress = &address
		}
	}
	if pid, _ := f.GetInt("pid"); pid > 0 {
		in.PID, in.PIDStarted = pid, agents.ProcLstart(pid)
	}
	in.Claims, _ = f.GetStringArray("claim")
	in.Paths, _ = f.GetStringArray("paths")
	autoJoin, _ := f.GetBool("auto-join")
	var mission *string
	if f.Changed("mission") {
		value, _ := f.GetString("mission")
		mission = &value
	}
	var dir string
	if m := sq.Member(member); m != nil {
		dir = m.WorkbenchDir
	} else if autoJoin {
		dir = squadronJoinFromFlags(cmd, member).Dir
	}
	now := time.Now()
	readyFile, _ := f.GetString("ready")
	hasReady := f.Changed("ready")
	leaseEdit, err := planSquadronLeaseBeat(sq, member, dir, in, mission, now, hasReady)
	if err != nil {
		return squadronErr(err)
	}
	var submission *readyreport.Report
	if hasReady {
		submission, err = planSquadronReady(sq.Project, dir, readyFile, leaseEdit)
		if err != nil {
			return squadronErr(err)
		}
	}
	// The owner check runs before the member update. A failed check must not
	// leave a report that workbench land would publish.
	if submission != nil {
		if err := leaseEdit.checkReadyOwner(); err != nil {
			return squadronErr(err)
		}
	}
	if submission != nil && submission.Head != "" {
		head := submission.Head
		in.ReadyHead = &head
		rendered, err := readyreport.Render(*submission)
		if err != nil {
			return squadronErr(err)
		}
		report := string(rendered)
		in.ReadyReport = &report
	}
	var warns []squadron.ClaimWarning
	wrote := true
	err = squadronUpdate(sq.ID, func(s *squadron.Squadron) error {
		now = time.Now()
		defer func() {
			if current := s.Member(member); current == nil || current.WorkbenchDir != dir {
				leaseEdit = nil
			}
		}()
		if autoJoin && s.Member(member) == nil && !s.Closed() {
			ji := squadronJoinFromFlags(cmd, member)
			if err := squadronJoinLane(cmd, s, &ji); err != nil {
				return err
			}
			if in.Task != nil {
				ji.Task = *in.Task
			}
			if in.Blocked != nil {
				ji.Status = squadron.StatusBlocked
			}
			var jerr error
			warns, jerr = s.Join(ji, now)
			return jerr
		}
		if submission != nil {
			current := s.Member(member)
			if current == nil || current.WorkbenchDir != dir {
				return fmt.Errorf("squadron member's workbench changed before READY could be saved")
			}
		}
		if m := s.Member(member); m != nil && m.LaneKey != "" {
			if caller := verifiedSquadronLaneKey(); caller != m.LaneKey {
				return fmt.Errorf("member %q can only beat from lane key %q", member, m.LaneKey)
			}
			lane, err := squadronResolveProjectLane(s.Project, m.LaneKey)
			if err != nil {
				return err
			}
			in.ChatAddress, in.SessionID = lane.Address, lane.SessionID
		}
		changed, w, err := s.Beat(in, now)
		warns = w
		if err != nil {
			return err
		}
		if !changed {
			wrote = false
			return squadron.ErrSkipWrite
		}
		return nil
	})
	if err != nil {
		return squadronErr(err)
	}
	if leaseEdit != nil {
		leaseEdit.now = now
		if err := leaseEdit.save(); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: squadron beat recorded but lease progress could not be saved: %v\n", err)
		}
	}
	squadronWarn(cmd, warns)
	if !wrote {
		if jsonOut {
			return emitJSON(map[string]any{"member": nil, "squadron_id": sq.ID, "squadron_handle": sq.Handle, "changed": false, "warnings": squadronJSONWarnings(nil)})
		}
		fmt.Println("no change")
		return 0
	}
	return squadronEmitMember(sq.ID, member, warns, jsonOut, "beat")
}

func squadronLeave(cmd *cobra.Command, rest []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	if len(rest) > 1 {
		return squadronUsage("usage: commandem squadron leave [<project>] --squadron ID --as NAME [--done | --stopped \"reason\"]")
	}
	pattern := ""
	if len(rest) == 1 {
		pattern = rest[0]
	}
	sq, code := squadronResolveRef(cmd, "")
	if sq == nil {
		return code
	}
	if c := squadronCheckProject(pattern, sq); c != 0 {
		return c
	}
	member := squadronMemberName(cmd)
	if member == "" {
		return squadronUsage("a member name is required (--as NAME)")
	}
	done, _ := cmd.Flags().GetBool("done")
	reason, _ := cmd.Flags().GetString("stopped")
	if done && cmd.Flags().Changed("stopped") {
		return squadronUsage("leave takes --done or --stopped, not both")
	}
	if !done && !cmd.Flags().Changed("stopped") {
		return squadronUsage("leave needs --done or --stopped \"reason\"")
	}
	if err := squadronUpdate(sq.ID, func(s *squadron.Squadron) error {
		return squadronLeaveWithAutoClose(s, member, done, reason, time.Now())
	}); err != nil {
		return squadronErr(err)
	}
	return squadronEmitMember(sq.ID, member, nil, jsonOut, "left")
}

func squadronSplit(rest []string) (project, id string) {
	switch len(rest) {
	case 0:
		return "", ""
	case 1:
		// Every verb that splits needs a squadron, so a lone argument is the
		// squadron's id, handle or name.
		return "", rest[0]
	}
	return rest[0], rest[1]
}

func squadronLs(cmd *cobra.Command, rest []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	all, _ := cmd.Flags().GetBool("all")
	brief, _ := cmd.Flags().GetBool("brief")
	closedLimit, _ := cmd.Flags().GetInt("closed-limit")
	if cmd.Flags().Changed("closed-limit") && (!all || closedLimit < 1 || closedLimit > 256) {
		return squadronUsage("--closed-limit requires --all and a value from 1 to 256")
	}
	if len(rest) > 1 {
		return squadronUsage("usage: commandem squadron ls [<project>] [--all] [--brief] [--json]")
	}
	base := ""
	if len(rest) == 1 {
		b, _, code := squadronBaseName(rest[0])
		if b == "" {
			return code
		}
		base = b
	}
	list, err := squadron.Open().List()
	if err != nil {
		return squadronErr(err)
	}
	recentClosed := make(map[string]bool)
	if closedLimit > 0 {
		closed := make([]*squadron.Squadron, 0)
		for _, sq := range list {
			if sq.Closed() && (base == "" || sq.Project == base) {
				closed = append(closed, sq)
			}
		}
		sort.SliceStable(closed, func(i, j int) bool { return closed[i].ClosedAt.After(*closed[j].ClosedAt) })
		for _, sq := range closed[:min(len(closed), closedLimit)] {
			recentClosed[sq.ID] = true
		}
	}
	views := squadronLsViews(list, base, all, brief, closedLimit, recentClosed)
	if jsonOut {
		return emitJSON(map[string]any{"squadrons": views})
	}
	if len(views) == 0 {
		fmt.Println("No squadron is running.")
		return 0
	}
	for _, v := range views {
		fmt.Println(squadronHeadline(v))
	}
	return 0
}

func squadronHeadline(v squadron.View) string {
	state := "open"
	if !v.Open {
		state = "closed"
	}
	mission := v.MissionRef
	if mission == "" {
		mission = "(no Mission)"
	}
	var parts []string
	add := func(n int, label string) {
		if n > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", n, label))
		}
	}
	s := v.Summary
	add(s.Running, "running")
	add(s.Waiting, "waiting build slot")
	add(s.Owner, "waiting owner")
	add(s.Blocked, "blocked")
	add(s.Done, "done")
	add(s.Stale, "stale")
	add(s.Dead, "stopped (process ended)")
	mix := strings.Join(parts, ", ")
	if mix == "" {
		mix = "no members"
	}
	line := fmt.Sprintf("%s  %s  %s  %s  %s  %d member(s): %s", v.ID, v.Title, v.Project, mission, state, s.Members, mix)
	if v.Handle != "" {
		line = fmt.Sprintf("%s  %s", v.ID, v.Handle) + strings.TrimPrefix(line, v.ID)
	}
	if s.Overlap > 0 {
		line += fmt.Sprintf("  ! %d overlap(s)", s.Overlap)
	}
	return line
}

func squadronShow(cmd *cobra.Command, rest []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	pattern, id := squadronSplit(rest)
	if id == "" {
		return squadronUsage("usage: commandem squadron show [<project>] <id|handle|name> [--json]")
	}
	sq, code := squadronResolveRef(cmd, id)
	if sq == nil {
		return code
	}
	if c := squadronCheckProject(pattern, sq); c != 0 {
		return c
	}
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	v := squadronShowView(ctx, sq)
	if err := ctx.Err(); err != nil {
		return squadronErr(err)
	}
	deferred := squadronCloseDeferred(v)
	landingTimes := squadronReadyLandingTimes(sq)
	if jsonOut {
		return emitJSON(map[string]any{"squadron": struct {
			squadron.View
			AutoCloseDeferred *squadronCloseDeferral   `json:"auto_close_deferred,omitempty"`
			ReadyLandingTimes []pushaudit.ReadyLanding `json:"ready_landing_times,omitempty"`
		}{View: v, AutoCloseDeferred: deferred, ReadyLandingTimes: landingTimes}})
	}
	fmt.Println(squadronHeadline(v))
	for _, timing := range landingTimes {
		fmt.Printf("  %s: %ds from READY to origin/main observation (%s)\n", timing.Branch, timing.Seconds, timing.Source)
	}
	if v.CurrentCoordinator != "" && v.CurrentCoordinator != v.Coordinator {
		fmt.Printf("  coordinator: %s (created by %s)\n", v.CurrentCoordinator, v.Coordinator)
	}
	if v.CoordinatorSilent != "" {
		fmt.Println(v.CoordinatorSilent)
	}
	if v.AutoCloseAttention != "" {
		fmt.Println("  attention: " + v.AutoCloseAttention)
	}
	if v.AutoCloseAbandoned {
		fmt.Println("  auto-close: " + v.AutoCloseReason)
	}
	if v.Queue != nil {
		switch {
		case v.Queue.FinishedAt != nil:
			fmt.Println("  task queue finished")
		case !v.Queue.Enabled:
			fmt.Println("  task queue off")
		case v.Queue.PausedAt != nil:
			fmt.Printf("  task queue paused: %s\n", v.Queue.PauseReason)
		default:
			fmt.Println("  task queue ready")
		}
	}
	for _, t := range v.PlannedTasks {
		if v.Queue == nil {
			fmt.Printf("  planned task %s: %s\n", t.Ref, t.Title)
			continue
		}
		fmt.Printf("  task %s: %s (%s", t.Ref, t.Title, t.EffectiveState())
		if t.ClaimedBy != "" {
			fmt.Printf(", %s", t.ClaimedBy)
		}
		if t.Attempts > 0 {
			fmt.Printf(", attempt %d", t.Attempts)
		}
		fmt.Println(")")
	}
	for _, m := range v.Members {
		status := string(m.Status)
		if m.Status == squadron.StatusWaitingBuildSlot && m.WaitPosition > 0 {
			status = fmt.Sprintf("waiting slot %d of %d", m.WaitPosition, m.WaitOf)
		}
		if m.Staleness == squadron.StalenessStale {
			status = "STALE"
		}
		if m.ClaimedDone && m.Grade != nil {
			status = fmt.Sprintf("done (%s)", m.Grade.Label)
		}
		commit := "none"
		if m.LastCommit != nil {
			commit = m.LastCommit.SHA
		}
		fmt.Printf("  %-9s %-12s %-18s %-22s %-40s %s\n", m.Role, m.ID, strings.Trim(m.Agent+"/"+m.Model, "/"), status, m.Task, commit)
		if m.Leader {
			fmt.Println("            Squad leader")
		}
		if m.Loadout != "" {
			fmt.Printf("            Loadout: %q\n", m.Loadout)
		}
		if m.Why != "" {
			fmt.Printf("            %s\n", m.Why)
		}
		if m.BlockedReason != "" {
			fmt.Printf("            blocked: %s\n", m.BlockedReason)
		}
		if m.FailFirst == "claimed" {
			fmt.Printf("            fail-first: claimed, not seen\n")
		}
		if m.Workspace != nil && m.Workspace.State != "" {
			fmt.Printf("            workbench state: %s\n", m.Workspace.State)
		}
	}
	if v.AutoCloseQueuePending {
		fmt.Println("  auto-close waiting for unfinished planned tasks")
	}
	if deferred != nil {
		if deferred.WholeTick {
			fmt.Printf("  auto-close deferred when Lookout skipped the whole tick at %.1f per core (tick limit %.1f, reconciliation limit %.1f)\n",
				deferred.LoadPerCore, deferred.TickLimitPerCore, deferred.ReconciliationLimitPerCore)
		} else {
			fmt.Printf("  auto-close deferred by the latest Lookout tick at %.1f per core (reconciliation limit %.1f)\n",
				deferred.LoadPerCore, deferred.ReconciliationLimitPerCore)
		}
	}
	for _, b := range v.AutoCloseBlockers {
		fmt.Printf("  auto-close waiting for %s: %s\n", b.Member, b.Reason)
	}
	for _, o := range v.Overlaps {
		if o.Reason != "" {
			fmt.Printf("  ! OVERLAP %s\n", o.Reason)
			continue
		}
		fmt.Printf("  ! OVERLAP %s: claims %v paths %v reserved %v\n", strings.Join(o.Members, " and "), o.Claims, o.Paths, o.Reserved)
	}
	return 0
}

func squadronClose(cmd *cobra.Command, rest []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	pattern, id := squadronSplit(rest)
	if id == "" {
		return squadronUsage("usage: commandem squadron close [<project>] <id>")
	}
	sq, code := squadronResolveRef(cmd, id)
	if sq == nil {
		return code
	}
	if c := squadronCheckProject(pattern, sq); c != 0 {
		return c
	}
	force, _ := cmd.Flags().GetBool("force")
	var leftLive, forcedLive []string
	var localReceipt string
	caller, _ := laneid.AuthenticatedCaller()
	deps := squadronDepsFor(true)
	if err := squadronUpdate(sq.ID, func(s *squadron.Squadron) error {
		var err error
		leftLive, forcedLive, localReceipt, err = squadronCloseWithReceipt(s, time.Now(), deps, caller.Address, force)
		return err
	}); err != nil {
		return squadronErr(err)
	}
	if len(leftLive) > 0 {
		// Owner decision 2026-11-30: a close never stops a live process.
		fmt.Fprintf(os.Stderr, "commandem: warning: %d member(s) still have a live process and were left running: %s\n", len(leftLive), strings.Join(leftLive, ", "))
	}
	if len(forcedLive) > 0 {
		fmt.Fprintf(os.Stderr, "commandem: --force finalized %d live member(s): %s\n", len(forcedLive), strings.Join(forcedLive, ", "))
	}
	if localReceipt == "" {
		if _, err := squadronFlushReports(sq.ID, time.Now(), deps); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: warning: close receipt to the lead not delivered: %v\n", err)
		}
	}
	closed, err := squadron.Open().Load(sq.ID)
	if err != nil {
		return squadronErr(err)
	}
	if jsonOut {
		out := map[string]any{"squadron": squadronView(closed)}
		if len(forcedLive) > 0 {
			out["finalized_live"] = forcedLive
		}
		return emitJSON(out)
	}
	v := squadronView(closed)
	if localReceipt != "" {
		fmt.Print(localReceipt)
	}
	fmt.Printf("closed %s: %d member(s), %d done, %d stale, %d stopped\n", v.ID, v.Summary.Members, v.Summary.Done, v.Summary.Stale, v.Summary.Stopped+v.Summary.Dead)
	return 0
}

// ---- stop -----------------------------------------------------------------

type squadronStopResult struct {
	Member string `json:"member"`
	Action string `json:"action"` // killed | already_ended | note | refused
	Detail string `json:"detail,omitempty"`
	PID    int    `json:"pid,omitempty"`
}

func squadronStop(cmd *cobra.Command, rest []string) int {
	if squadronUnattended() {
		fmt.Fprintln(os.Stderr, "commandem: squadron stop changes dispatch and is refused inside an unattended agent run or plugin.")
		return 1
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	dry, _ := cmd.Flags().GetBool("dry-run")
	yes, _ := cmd.Flags().GetBool("yes")
	always, _ := cmd.Flags().GetBool("always")
	all, _ := cmd.Flags().GetBool("all")
	member, _ := cmd.Flags().GetString("member")
	pattern, id := squadronSplit(rest)
	if id == "" {
		return squadronUsage("usage: commandem squadron stop [<project>] <id> (--member NAME | --all) [--dry-run]")
	}
	if all == (member != "") {
		return squadronUsage("squadron stop needs exactly one of --member NAME or --all")
	}
	sq, code := squadronResolveRef(cmd, id)
	if sq == nil {
		return code
	}
	if c := squadronCheckProject(pattern, sq); c != 0 {
		return c
	}
	linked := all && sq.SwarmID != ""
	var targets []squadron.Member
	if all {
		for _, m := range sq.Members {
			if m.Live() {
				targets = append(targets, m)
			}
		}
	} else {
		m := sq.Member(member)
		if m == nil {
			return squadronErr(fmt.Errorf("%w: %q is not in %s", squadron.ErrNoMember, member, sq.ID))
		}
		targets = []squadron.Member{*m}
	}
	deps := squadronDeps()
	plan := make([]squadronStopResult, 0, len(targets))
	for _, m := range targets {
		plan = append(plan, squadronPlanStop(m, deps))
	}
	if dry {
		if linked {
			return squadronStopLinkedSwarm(sq, true, jsonOut)
		}
		return squadronEmitStop(sq, plan, true, false, jsonOut)
	}
	if all && !yes {
		prefs, _ := support.LoadPreferences()
		if !prefs.SquadronStopWithoutAsking {
			if linked {
				fmt.Fprintf(os.Stderr, "Stop workers for %s in linked swarm %s? [y/N] ", sq.Project, sq.SwarmID)
			} else {
				fmt.Fprintf(os.Stderr, "Stop all %d live member(s) of %s (%s)? It closes only when every lane has ended or left. [y/N] ", len(targets), sq.ID, sq.Title)
			}
			if !confirmStdin() {
				fmt.Fprintln(os.Stderr, "commandem: not confirmed; nothing was stopped.")
				return 1
			}
			if always {
				prefs.SquadronStopWithoutAsking = true
				if err := support.SavePreferences(prefs); err != nil {
					fmt.Fprintf(os.Stderr, "commandem: could not save the answer: %v\n", err)
				} else {
					fmt.Fprintln(os.Stderr, "commandem: remembered: squadron stop --all will not ask again (commandem prefs --set squadron_stop_without_asking false to undo).")
				}
			}
		}
	}
	if all {
		if err := squadronUpdate(sq.ID, func(current *squadron.Squadron) error {
			if current.Closed() || current.Queue == nil || !current.Queue.Enabled {
				return squadron.ErrSkipWrite
			}
			return current.SetPause(time.Now().UTC(), "Stopped by the owner")
		}); err != nil {
			return squadronErr(err)
		}
	}
	if linked {
		return squadronStopLinkedSwarm(sq, false, jsonOut)
	}
	// Carry out the plan: kill recorded pids, write notes for in-process lanes.
	for i := range plan {
		r := &plan[i]
		switch r.Action {
		case "killed":
			if err := squadronKillTree(r.PID); err != nil {
				r.Action, r.Detail = "refused", err.Error()
			}
		case "note":
			r.Detail = squadronSendStopNote(sq, r.Member)
		}
	}
	now := time.Now()
	closeAfter := all
	for _, r := range plan {
		if r.Action != "killed" && r.Action != "already_ended" {
			closeAfter = false
		}
	}
	err := squadronUpdate(sq.ID, func(s *squadron.Squadron) error {
		for _, r := range plan {
			switch r.Action {
			case "killed":
				_ = s.RecordStop(r.Member, fmt.Sprintf("process %d stopped", r.PID), true, now)
			case "already_ended":
				_ = s.RecordStop(r.Member, "process had already ended", true, now)
			case "note":
				_ = s.RecordStop(r.Member, "stop note: "+r.Detail, false, now)
			}
		}
		// Owner decision 2026-11-19: close only when every member actually ended
		// or left. A recorded request is not a stop, so the squadron stays open
		// until the lanes comply and leave.
		if closeAfter && !s.Closed() {
			return s.Close(now)
		}
		return nil
	})
	if err != nil {
		return squadronErr(err)
	}
	return squadronEmitStop(sq, plan, false, closeAfter, jsonOut)
}

// A linked launcher owns the pending-work brake and observes targeted run
// stops at turn boundaries. Its PID is shared and must never be signaled here.
func squadronStopLinkedSwarm(sq *squadron.Squadron, dry, jsonOut bool) int {
	st := swarm.Open()
	linked, err := st.Load(sq.SwarmID)
	if err != nil {
		return squadronErr(fmt.Errorf("load linked swarm: %w", err))
	}
	belongs, shared := false, false
	for _, worker := range linked.Workers {
		if worker.Project == sq.Project {
			belongs = true
		} else {
			shared = true
		}
	}
	if !belongs {
		return squadronErr(fmt.Errorf("linked swarm %s has no workers for %s", linked.ID, sq.Project))
	}
	r := squadronStopResult{Member: linked.ID, Action: "would request stop",
		Detail: "Scoped to workers for " + sq.Project}
	if !dry {
		now := time.Now().UTC()
		if err := st.Update(linked.ID, func(current *swarm.Swarm) error {
			// Recheck under the launcher lock: a worker may have been added
			// since the initial lookup, including one in another project.
			for _, worker := range current.Workers {
				if worker.Project != sq.Project {
					shared = true
					break
				}
			}
			if !shared {
				current.RequestStop("owner", now)
				return nil
			}
			for _, worker := range current.Workers {
				if worker.Project == sq.Project && worker.State == swarm.WorkerPending {
					if err := current.RemoveWorker(worker.ID, "owner", now); err != nil {
						return err
					}
				}
			}
			return nil
		}); err != nil {
			return squadronErr(fmt.Errorf("record linked swarm stop: %w", err))
		}
		// Read after the pending-work brake is recorded so any already
		// registered runs are included.
		runs, err := agents.LoadStore()
		if err != nil {
			return squadronErr(err)
		}
		killed, err := markSwarmRunsKilled(runs, st, linked.ID, sq.Project, "killed via commandem squadron stop", now)
		if err != nil {
			return squadronErr(err)
		}
		r.Action = "stop requested"
		r.Detail = fmt.Sprintf("%d local run(s) marked stopped for %s. Workers halt at their next turn boundary.", killed, sq.Project)
	}
	if jsonOut {
		return emitJSON(map[string]any{"stop": map[string]any{"squadron_id": sq.ID, "squadron_handle": sq.Handle,
			"dry_run": dry, "closed": false, "linked_swarm_id": linked.ID, "members": []squadronStopResult{r}}})
	}
	fmt.Printf("%s %s: %s\n", r.Action, r.Member, r.Detail)
	return 0
}

// squadronPlanStop classifies one member. Only a recorded pid whose start time
// still matches is ever killed; anything else gets a note, never a pattern kill.
func squadronPlanStop(m squadron.Member, d squadron.Deps) squadronStopResult {
	r := squadronStopResult{Member: m.ID}
	if m.InProcess || m.PID <= 0 {
		r.Action = "note"
		r.Detail = "no process of its own is recorded; a stop note goes to the coordinator, naming only this lane"
		return r
	}
	r.PID = m.PID
	if !agents.PIDAlive(m.PID) {
		r.Action, r.Detail = "already_ended", "the recorded process is not running"
		return r
	}
	if m.PIDStarted == "" {
		r.Action, r.Detail = "refused", "no start time was recorded for this pid, so it cannot be told apart from a reused pid"
		return r
	}
	if now := agents.ProcLstart(m.PID); now != m.PIDStarted {
		r.Action, r.Detail = "refused", "the pid now belongs to a different process (start time changed); not killing it"
		return r
	}
	r.Action, r.Detail = "killed", "process tree of the recorded pid"
	return r
}

func squadronEmitStop(sq *squadron.Squadron, plan []squadronStopResult, dry, closed, jsonOut bool) int {
	id := sq.ID
	if jsonOut {
		return emitJSON(map[string]any{"stop": map[string]any{"squadron_id": id, "squadron_handle": sq.Handle, "dry_run": dry, "closed": closed, "members": plan}})
	}
	verb := "stopped"
	if dry {
		verb = "would stop"
	}
	for _, r := range plan {
		fmt.Printf("%s %s: %s", verb, r.Member, r.Action)
		if r.Detail != "" {
			fmt.Printf(" (%s)", r.Detail)
		}
		fmt.Println()
	}
	if closed {
		fmt.Printf("closed %s\n", id)
	} else if !dry {
		kept := 0
		for _, r := range plan {
			if r.Action != "killed" && r.Action != "already_ended" {
				kept++
			}
		}
		if kept > 0 {
			fmt.Printf("kept %s open: %d lane(s) have not ended or left; stop requests are recorded, not carried out\n", id, kept)
		}
	}
	return 0
}

// squadronSendStopNote stages an exact stop notice. The stop request is
// recorded independently even when the coordinator cannot be reached.
func squadronSendStopNote(sq *squadron.Squadron, member string) string {
	// Confirmation can outlive a handoff. Refresh before resolving the address.
	current, err := squadron.Open().Load(sq.ID)
	if err != nil || current.SchemaVersion > squadron.CurrentSchemaVersion {
		return "recorded in the squadron only; the current coordinator could not be verified, so it was not delivered"
	}
	address, project, bound, why := squadronLeadRoute(current)
	if why != "" {
		return why
	}
	text := fmt.Sprintf("Owner stop request for squadron %s: stop only lane %q. The other lanes keep going.", current.ID, member)
	exe, err := os.Executable()
	if err != nil {
		return "recorded in the squadron only; could not locate commandem to deliver it"
	}
	out, err := exec.Command(exe, "announce", "--to", address, "--yes", project, text).CombinedOutput()
	if err != nil {
		return "recorded in the squadron; delivery to the coordinator failed: " + strings.TrimSpace(string(out))
	}
	if bound {
		return "staged for the coordinator at " + address
	}
	return "delivered to the coordinator at " + address
}

// squadronLeadAddress resolves a durable key on every delivery. Address
// attributes from earlier sessions never authorize a destination.
func squadronLeadAddress(current *squadron.Squadron) (address string, bound bool, why string) {
	address, _, bound, why = squadronLeadRoute(current)
	return address, bound, why
}

// squadronLeadRoute is squadronLeadAddress that also returns the project the
// lane is registered under, which is what announce checks the address against.
func squadronLeadRoute(current *squadron.Squadron) (address, project string, bound bool, why string) {
	bound = current.CoordinatorBinding != nil
	key := current.VerifiedCoordinatorLaneKey()
	if !bound {
		if coord := current.Member(current.CurrentCoordinator()); coord != nil {
			key = coord.LaneKey
			if key == "" {
				key = squadronLegacyLaneKey(squadronLedgerLanes(), *coord, current.Project)
			}
		}
	}
	if key == "" {
		return "", "", bound, "recorded in the squadron only; the coordinator lane key is unresolved, so it was not delivered"
	}
	lane, err := squadronResolveProjectLane(current.Project, key)
	if err != nil {
		return "", "", bound, "recorded in the squadron only; " + err.Error() + ", so it was not delivered"
	}
	// announce refuses a lane addressed under a project other than its own, and
	// a workbench lane's project is the workbench, not the squadron's base.
	project = current.Project
	if lane.Project != nil && *lane.Project != "" {
		project = *lane.Project
	}
	return *lane.Address, project, bound, ""
}

// squadronKillTree ends pid and its descendants, leaf first, SIGTERM then
// SIGKILL for survivors. It refuses pid 0/1, this process and its ancestors, so
// a stop can never take down the caller or the coordinator that ran it.
func squadronKillTree(pid int) error {
	if pid <= 1 || pid == os.Getpid() {
		return fmt.Errorf("refusing to stop pid %d", pid)
	}
	parent, err := squadronProcTable()
	if err != nil {
		return err
	}
	for p := os.Getpid(); p > 1; p = parent[p] {
		if p == pid {
			return fmt.Errorf("pid %d is an ancestor of this command; not stopping it", pid)
		}
		if parent[p] == 0 {
			break
		}
	}
	children := map[int][]int{}
	for c, p := range parent {
		children[p] = append(children[p], c)
	}
	var order []int
	var walk func(int)
	walk = func(p int) {
		for _, c := range children[p] {
			walk(c)
		}
		order = append(order, p)
	}
	walk(pid)
	for _, p := range order {
		_ = process.Signal(p, syscall.SIGTERM)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		alive := false
		for _, p := range order {
			if agents.PIDAlive(p) {
				alive = true
			}
		}
		if !alive {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	for _, p := range order {
		if agents.PIDAlive(p) {
			_ = process.Signal(p, syscall.SIGKILL)
		}
	}
	return nil
}

// squadronProcTable maps pid to ppid from `ps`.
func squadronProcTable() (map[int]int, error) {
	out, err := exec.Command("ps", "-A", "-o", "pid=,ppid=").Output()
	if err != nil {
		return nil, fmt.Errorf("process table unavailable: %w", err)
	}
	m := map[int]int{}
	for _, line := range strings.Split(string(out), "\n") {
		f := strings.Fields(line)
		if len(f) != 2 {
			continue
		}
		a, e1 := strconv.Atoi(f[0])
		b, e2 := strconv.Atoi(f[1])
		if e1 == nil && e2 == nil {
			m[a] = b
		}
	}
	return m, nil
}

// ---- workbench take auto-join (owner decision 6) --------------------------

// squadronEnrollment is how a dispatched lane relates to its project's
// squadrons: joined to one, or outside every squadron (with the reason).
type squadronEnrollment struct {
	Squadron string // the squadron joined; empty when none
	Outside  bool   // true when no single open squadron applied
}

// soleOpenSquadron returns the project's one open squadron. With none or
// several it returns nil and a one-line reason (several is never guessed).
func soleOpenSquadron(st *squadron.Store, project string) (*squadron.Squadron, string) {
	all, _ := st.List()
	var open []*squadron.Squadron
	for _, s := range all {
		if s.Project == project && !s.Closed() {
			open = append(open, s)
		}
	}
	switch len(open) {
	case 0:
		return nil, "no open squadron in " + project
	case 1:
		return open[0], ""
	}
	return nil, fmt.Sprintf("%d open squadrons in %s; set COMMANDEM_SQUADRON or use `commandem squadron join --squadron ID`", len(open), project)
}

// squadronJoinOnTake enrolls the taker of a workbench slot, named after the
// slot. The squadron is COMMANDEM_SQUADRON when set; otherwise the project's
// single open squadron (a lane started in a project with an open squadron
// inherits it), else the dispatch says it is outside any squadron. Enrollment
// is a courtesy: it never fails the take.
func squadronJoinOnTake(baseName string, r takeResult) squadronEnrollment {
	st := squadron.Open()
	ref := os.Getenv("COMMANDEM_SQUADRON")
	var sq *squadron.Squadron
	if ref == "" {
		var why string
		if sq, why = soleOpenSquadron(st, baseName); sq == nil {
			fmt.Fprintf(os.Stderr, "commandem: note: %s is outside any squadron (%s).\n", r.Agent, why)
			return squadronEnrollment{Outside: true}
		}
	} else {
		var err error
		if sq, err = st.Resolve(ref); err != nil {
			fmt.Fprintf(os.Stderr, "commandem: note: COMMANDEM_SQUADRON=%s was not joined: %v\n", ref, err)
			return squadronEnrollment{Outside: true}
		}
	}
	if sq.Project != baseName {
		fmt.Fprintf(os.Stderr, "commandem: note: squadron %s belongs to %s, not %s; %s was not joined.\n", sq.ID, sq.Project, baseName, r.Agent)
		return squadronEnrollment{Outside: true}
	}
	by := "fanout"
	if ref == "" {
		by = "dispatch"
	}
	in := squadron.JoinInput{EnrolledBy: by, SessionID: strings.TrimSpace(os.Getenv("COMMANDEM_SESSION_ID")), ChatAddress: strings.TrimSpace(os.Getenv("COMMANDEM_CHAT_ADDRESS")), ID: r.Agent, Agent: r.Provider, Model: strings.TrimSpace(os.Getenv("COMMANDEM_SQUADRON_MODEL")), Dir: r.Dir, Branch: r.Branch, Role: os.Getenv("COMMANDEM_SQUADRON_ROLE"), Task: os.Getenv("COMMANDEM_SQUADRON_TASK")}
	if err := st.Update(sq.ID, func(s *squadron.Squadron) error {
		_, err := s.Join(in, time.Now())
		return err
	}); err != nil {
		fmt.Fprintf(os.Stderr, "commandem: note: %s was not joined to %s: %v\n", r.Agent, sq.ID, err)
		return squadronEnrollment{Outside: true}
	}
	fmt.Fprintf(os.Stderr, "commandem: joined squadron %s as %s.\n", sq.ID, r.Agent)
	return squadronEnrollment{Squadron: sq.ID}
}

// squadronSessionProcess finds a live chat process for a member's stable
// identity in the chat lane ledger (the source `announce --lanes` reads). A
// row counts only when its pid is alive and, when the ledger recorded a start
// time, that start time still matches (pid reuse).
func squadronSessionProcess(lanes []chatlanes.Entry, m squadron.Member, alive func(int) bool, lstart func(int) string) (int, bool) {
	if m.LaneKey == "" {
		m.LaneKey = squadronLegacyLaneKey(lanes, m, "")
	}
	if m.LaneKey != "" {
		lane, ok := laneid.ResolveKey(m.LaneKey, lanes, func(pid int, birth string) bool {
			return alive(pid) && strings.Join(strings.Fields(lstart(pid)), " ") == strings.Join(strings.Fields(birth), " ")
		})
		if !ok {
			return 0, false
		}
		return int(*lane.PID), true
	}

	for _, e := range lanes {
		match := (m.SessionID != "" && e.SessionID != nil && *e.SessionID == m.SessionID) ||
			(m.ChatAddress != "" && e.Address != nil && *e.Address == m.ChatAddress) ||
			(m.SessionID != "" && e.Address != nil && *e.Address == m.SessionID)
		if !match || e.PID == nil || *e.PID <= 0 {
			continue
		}
		pid := int(*e.PID)
		if !alive(pid) || (e.Lstart != nil && *e.Lstart != "" && lstart(pid) != *e.Lstart) {
			continue
		}
		return pid, true
	}
	return 0, false
}

// ---- link, rename ---------------------------------------------------------

func squadronLink(cmd *cobra.Command, rest []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	missionArg, _ := cmd.Flags().GetString("mission")
	tab, _ := cmd.Flags().GetString("chat")
	tab = strings.TrimSpace(tab)
	pattern, id := squadronSplit(rest)
	if len(rest) > 2 || id == "" || (strings.TrimSpace(missionArg) == "") == (tab == "") {
		return squadronUsage("usage: commandem squadron link [<project>] <id|handle|name> (--mission M | --chat TAB)")
	}
	sq, code := squadronResolveRef(cmd, id)
	if sq == nil {
		return code
	}
	if c := squadronCheckProject(pattern, sq); c != 0 {
		return c
	}
	if tab != "" {
		return squadronLinkChat(cmd, sq, tab, jsonOut)
	}
	_, cfg, ccode := squadronBaseName(sq.Project)
	if cfg == nil {
		return ccode
	}
	ref, tasks, err := squadronMissionTasks(cfg, missionArg)
	if err != nil {
		return squadronErr(err)
	}
	if err := squadronUpdate(sq.ID, func(s *squadron.Squadron) error { return s.LinkMission(ref, tasks) }); err != nil {
		return squadronErr(err)
	}
	linked, err := squadron.Open().Load(sq.ID)
	if err != nil {
		return squadronErr(err)
	}
	if jsonOut {
		return emitJSON(map[string]any{"squadron": squadronView(linked)})
	}
	fmt.Printf("linked %s to %s with %d open task(s) to assign\n", linked.ID, ref, len(linked.PlannedTasks))
	return 0
}

// squadronTabLabel names a chat from the parts after the project in its
// stable key. Keys can carry several \x01 parts (a secondary-pane chat is
// "<project>\x01secondary\x01tab:1"); labels never carry the separator.
func squadronTabLabel(suffix string) string {
	parts := strings.Split(suffix, "\x01")
	label := parts[len(parts)-1]
	if n, ok := strings.CutPrefix(label, "tab:"); ok {
		label = "Tab " + n
	}
	if len(parts) > 1 && parts[0] == "secondary" {
		label = "Secondary " + label
	}
	return label
}

func squadronLinkChat(cmd *cobra.Command, sq *squadron.Squadron, tab string, jsonOut bool) int {
	if squadronUnattended() {
		return squadronUsage("Move a squadron to another chat from an attended session.")
	}
	project, suffix, hasTab := strings.Cut(tab, "\x01")
	if project == "" {
		return squadronUsage("--chat needs the destination chat's stable tab identity")
	}
	if code := squadronCheckProject(project, sq); code != 0 {
		return code
	}
	label, _ := cmd.Flags().GetString("chat-label")
	if strings.TrimSpace(label) == "" {
		label = "Main chat"
		if hasTab {
			label = squadronTabLabel(suffix)
		}
	}
	address, _ := cmd.Flags().GetString("chat-address")
	if address == "" && tab == os.Getenv("COMMANDEM_CHAT_PREFERENCE_KEY") {
		address = os.Getenv("COMMANDEM_CHAT_ADDRESS")
	}
	if err := squadronUpdate(sq.ID, func(current *squadron.Squadron) error {
		return current.RebindOrigin(tab, label, strings.TrimSpace(address), time.Now().UTC())
	}); err != nil {
		return squadronErr(err)
	}
	if jsonOut {
		current, err := squadron.Open().Load(sq.ID)
		if err != nil {
			return squadronErr(err)
		}
		return emitJSON(map[string]any{"squadron": squadron.Derive(current, time.Now(), squadronDepsFor(true))})
	}
	fmt.Printf("Linked %s to %s.\n", sq.ID, label)
	return 0
}

func squadronRename(cmd *cobra.Command, rest []string) int {
	jsonOut, _ := cmd.Flags().GetBool("json")
	title, _ := cmd.Flags().GetString("title")
	pattern, id := squadronSplit(rest)
	if id == "" || strings.TrimSpace(title) == "" {
		return squadronUsage("usage: commandem squadron rename [<project>] <id|handle|name> --title NEW")
	}
	sq, code := squadronResolveRef(cmd, id)
	if sq == nil {
		return code
	}
	if c := squadronCheckProject(pattern, sq); c != 0 {
		return c
	}
	st := squadron.Open()
	if err := squadronUpdate(sq.ID, func(s *squadron.Squadron) error { return s.Rename(title, st.OpenHandles(s.ID)) }); err != nil {
		return squadronErr(err)
	}
	renamed, err := st.Load(sq.ID)
	if err != nil {
		return squadronErr(err)
	}
	if jsonOut {
		return emitJSON(map[string]any{"squadron": squadronView(renamed)})
	}
	fmt.Printf("renamed %s: %q, handle %s\n", renamed.ID, renamed.Title, renamed.Handle)
	return 0
}

// squadronHandoff passes the coordinator role to another live member. It moves
// who Lookout holds accountable for the board, so an unattended agent run or
// plugin must not do it: a lane could otherwise hand the role to a quiet lane
// to silence the coordinator-silent escalation. The record is additive: the
// creation-time coordinator stays, and the change is appended to handoffs.
func squadronHandoff(cmd *cobra.Command, rest []string) int {
	if squadronUnattended() {
		fmt.Fprintln(os.Stderr, "commandem: squadron handoff changes who coordinates the squadron and is refused inside an unattended agent run or plugin.")
		return 1
	}
	jsonOut, _ := cmd.Flags().GetBool("json")
	to, _ := cmd.Flags().GetString("to")
	if len(rest) > 1 || strings.TrimSpace(to) == "" {
		return squadronUsage("usage: commandem squadron handoff [<project>] --squadron ID --to MEMBER")
	}
	pattern := ""
	if len(rest) == 1 {
		pattern = rest[0]
	}
	sq, code := squadronResolveRef(cmd, "")
	if sq == nil {
		return code
	}
	if c := squadronCheckProject(pattern, sq); c != 0 {
		return c
	}
	var handoff squadron.Handoff
	err := squadronUpdate(sq.ID, func(s *squadron.Squadron) error {
		if err := handOffSquadron(s, to, time.Now()); err != nil {
			return err
		}
		handoff = s.Handoffs[len(s.Handoffs)-1]
		return nil
	})
	if err != nil {
		return squadronErr(err)
	}
	if jsonOut {
		return emitJSON(map[string]any{"handoff": map[string]any{
			"squadron": sq.ID, "from": handoff.From, "to": handoff.To, "at": handoff.At,
		}})
	}
	fmt.Printf("%s: coordinator %s -> %s\n", sq.ID, handoff.From, handoff.To)
	return 0
}

// squadronCoordinatorBeat refreshes the coordinator's heartbeat from a verb the
// coordinator runs anyway (workbench land, announce). It acts only when
// COMMANDEM_SQUADRON_MEMBER names the squadron's coordinator, so a builder's
// verb never beats for the coordinator. Best-effort; lock contention is disclosed.
func squadronCoordinatorBeat() {
	ref, member := strings.TrimSpace(os.Getenv("COMMANDEM_SQUADRON")), os.Getenv("COMMANDEM_SQUADRON_MEMBER")
	if ref == "" || member == "" {
		return
	}
	st := squadron.Open()
	// The ref may be an id, handle or name, as at the other call sites. Resolve
	// it read-only: Resolve/Load backfill handles on older records under a
	// blocking lock, and this runs before an announce is staged.
	id, rerr := st.ResolveID(ref)
	if rerr != nil {
		return
	}
	err := st.TryUpdate(id, func(s *squadron.Squadron) error {
		if s.Closed() || s.CurrentCoordinator() != member || s.Member(member) == nil {
			return squadron.ErrSkipWrite
		}
		changed, _, err := s.Beat(squadron.BeatInput{ID: member}, time.Now())
		if err != nil || !changed {
			return squadron.ErrSkipWrite
		}
		return nil
	})
	if errors.Is(err, squadron.ErrStoreBusy) {
		fmt.Fprintln(os.Stderr, "commandem: coordinator heartbeat skipped: squadron record is locked; announce staging can continue, provider delivery is not confirmed.")
	}
}

// squadronLsViews derives the listed views. The observation deps are built once
// for the whole list, so a worktree shared by many squadrons is read from git
// once, not once per squadron.
func squadronLsViews(list []*squadron.Squadron, base string, all, brief bool, closedLimit int, recentClosed map[string]bool) []squadron.View {
	views := []squadron.View{}
	deps := squadronDepsFor(brief)
	if !brief {
		squadronPrefetchGit(deps.Git, squadronPrefetchDirs(list, base, all, closedLimit, recentClosed, outsideLaneDirs))
	}
	for _, sq := range list {
		if base != "" && sq.Project != base {
			continue
		}
		if sq.Closed() && (!all || (closedLimit > 0 && !recentClosed[sq.ID])) {
			continue
		}
		if brief {
			views = append(views, squadron.Derive(sq, time.Now(), deps))
		} else {
			views = append(views, squadronCloseView(sq, time.Now(), deps))
		}
	}
	return views
}

// squadronPrefetchDirs lists the dirs Derive will read from git: every member
// dir of a listed squadron (deriveMember reads them whatever the status), and
// a project's outside-lane dirs (capped) only when a listed squadron of it has
// a live, non-dismissed member (OutsideOverlaps returns early otherwise).
func squadronPrefetchDirs(list []*squadron.Squadron, base string, all bool, closedLimit int, recentClosed map[string]bool, outside func(string) []string) []string {
	seen := map[string]bool{}
	var dirs []string
	add := func(d string) {
		if d != "" && !seen[d] {
			seen[d] = true
			dirs = append(dirs, d)
		}
	}
	projects := map[string]bool{}
	for _, sq := range list {
		if base != "" && sq.Project != base {
			continue
		}
		if sq.Closed() && (!all || (closedLimit > 0 && !recentClosed[sq.ID])) {
			continue
		}
		for _, m := range sq.Members {
			add(m.WorkbenchDir)
			if m.Live() && !m.Dismissed {
				projects[sq.Project] = true
			}
		}
	}
	for project := range projects {
		lanes := outside(project)
		for _, d := range lanes[:min(maxOutsideLanes, len(lanes))] {
			add(d)
		}
	}
	return dirs
}
