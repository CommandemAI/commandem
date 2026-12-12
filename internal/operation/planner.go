// Planner: a pure function from already-resolved roadmap/inbox/quota DATA to
// a draft Operation. It performs no I/O of its own -- reading the live
// roadmap, the inbox, and provider quota state is a cmd/commandem concern
// deferred until the owner's CLI-noun-shape decision lands (`commandem week
// plan` will assemble a []Candidate the way `saturate.go`'s
// computeSaturation already assembles its own candidate list today, plus one
// []AccountBudget per touched account/provider). Keeping this package pure
// is what makes "planner ordering respects dependencies and quota caps" a
// deterministic, no-registry, no-provider unit test instead of an
// integration test.
package operation

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/gatecontract"
	"github.com/CommandemAI/commandem/internal/roadmap"
)

// Tier is a candidate's priority band (the operation runner design note (internal)
// section 4 step 2): carryover first (it already slipped once), then
// explicit weekly commitments, then roadmap "now" Missions, then "next".
type Tier int

const (
	TierCarryover Tier = iota
	TierCommitted
	TierNow
	TierNext
)

func (t Tier) String() string {
	switch t {
	case TierCarryover:
		return "carryover"
	case TierCommitted:
		return "committed"
	case TierNow:
		return "now"
	case TierNext:
		return "next"
	default:
		return "unknown"
	}
}

// Candidate is one already-resolved roadmap Mission (or inbox-derived item)
// the caller proposes for this week's plan. Every field is DATA: the
// planner reads no registry, no roadmap file, no provider API. MissionRef
// and DependsOn use the same canonical "<project>@m-xxxxxxxx" form
// roadmap.MissionRef.String() already produces, so CanonicalizeRef'd
// Mission.DependsOn edges plug in unchanged.
type Candidate struct {
	Project    string
	MissionRef string
	Title      string
	Tier       Tier
	// Priority mirrors registry.Mission.Priority: lower is more urgent
	// (P0 highest), nil is unspecified and sorts after any explicit
	// priority within the same Tier.
	Priority      *int
	DependsOn     []string
	Account       string
	Provider      string
	Agent         string
	Model         string
	ResourceClass string
	// Theater is the Mission's own Campaign.Theater (registry.Campaign.
	// Theater), if any -- set regardless of whether the plan itself was
	// scoped with --theater, since a Mission's theater membership is a
	// property of its own Campaign, never ambiguous (a Campaign names
	// exactly one theater). Threaded onto the resulting Lane unchanged
	// (theater synergy #5) so op start's role resolution
	// (roles.ResolveForTheater) can route a lane through its theater's
	// declared binding without the project needing its own override.
	Theater      string
	EstCostUSD   float64
	MaxTurns     int
	MaxBudgetUSD float64
	Verify       string
	GateContract *gatecontract.GateContract `json:"gate_contract,omitempty"`
	// Task overrides the planner's default synthesized prompt when set.
	Task string

	// Explicit already-resolved DATA; no planner policy or I/O.
	StudyIntents []StudyIntent
}

// AccountBudget bounds how many operation lanes may draw on one account this
// week. Passed in as DATA by the caller -- the planner itself polls no
// provider; a future `week plan` resolves this from saturate's headroom
// heuristic for claude and the quota view for other providers (section 4
// step 4, section 5.1). An account/provider with NO entry here is treated as
// UNCONSTRAINED: the planner invents no limit the caller did not supply.
type AccountBudget struct {
	// Account is matched first; Provider is the fallback key when a
	// candidate has no explicit Account (a project's role-resolved default).
	Account  string
	Provider string
	// MaxRuns caps the lane COUNT this week may place on this account. nil
	// means "no cap on run count for this account" (rely on MaxCostUSD
	// alone, or neither); a non-nil *0 is a real, deliberate "zero headroom
	// left" that must defer every lane on this account -- a pointer, not a
	// bare int, specifically so an exhausted account (0) can never be
	// confused with "the caller didn't say" (the bare-int version of this
	// field made that confusion a real bug, caught by
	// TestPlanCascadesDeferralAcrossDependency).
	MaxRuns *int
	// MaxCostUSD caps the conservative estimated spend on this account. nil
	// means "no cap on cost for this account"; the same zero-vs-unset
	// distinction as MaxRuns applies.
	MaxCostUSD *float64
	// HeadroomPct/Source are carried through for display only (the renderer
	// shows "claude: 42% headroom (exact (statusLine harvest))"); they do
	// not themselves gate admission -- MaxRuns/MaxCostUSD are the resolved
	// numbers the caller already derived from the percentage (the
	// saturate.headroomToRuns pattern).
	HeadroomPct int
	Source      string
}

func (b AccountBudget) key() string { return budgetKey(b.Account, b.Provider) }

func budgetKey(account, provider string) string {
	switch {
	case account != "":
		return "account:" + account
	case provider != "":
		return "provider:" + provider
	default:
		return ""
	}
}

// PlanWarning names something the owner should see before authorizing the
// plan: a cycle, an out-of-batch or invalid dependency, or a candidate
// deferred by quota. Never a silent drop -- every excluded/deferred
// candidate has exactly one of these.
type PlanWarning struct {
	MissionRef string
	Kind       string // "cycle" | "invalid_candidate" | "out_of_batch_dependency" | "quota_deferred" | "blocked_by_dependency" | "vacuous_gate" | "gate_excluded"
	Detail     string
}

// PlanInput bundles every input the planner needs, all of it already
// resolved data (see the package doc).
type PlanInput struct {
	Name string
	Week string
	// Theater, when set, names the cross-project THEATER this plan was
	// scoped to (owner decision 5; `op plan --theater <name>`). The planner
	// itself does no filtering on it -- the caller (opsource.go) has
	// already narrowed Candidates to that theater's Campaigns' Missions
	// before calling Plan(); this field is carried through purely so the
	// resulting draft Operation records what scoped it (frozen into the
	// record exactly like Name/Week), for display and for a later reader
	// (`op show`/`op plan --json`) to see without re-deriving it.
	Theater    string
	Candidates []Candidate
	// RequireSelectedDependencies is set only for an explicit exact-selection
	// preview. Unselected prerequisites defer lanes; legacy fleet behavior stays off.
	RequireSelectedDependencies bool
	Budgets                     []AccountBudget
	// RunsPerWindow, when > 0, sizes the dry-run renderer's "likely spans N
	// windows" estimate (section 4 step 5); it changes no admission decision.
	RunsPerWindow int
	Fanout        int // per-stage concurrency; 0 defaults to 3 (the fleet-wide fan-out ceiling convention)
	Now           time.Time
}

// PlanResult is the planner's full, inspectable output: the draft Operation
// ready for Store.Create, plus every warning and exclusion so a dry-run
// preview never has to guess why a candidate is missing.
type PlanResult struct {
	Operation *Operation
	Warnings  []PlanWarning
	// Excluded holds candidates a dependency CYCLE removed from consideration
	// entirely (never stageed, never sized).
	Excluded []Candidate
	// Deferred holds candidates that survived dependency validation and
	// stageing but did not make it into the plan: quota-capped, or blocked
	// because a dependency itself was deferred/excluded.
	Deferred []Candidate
	// RunsPerWindow carries PlanInput.RunsPerWindow through to Render, which
	// uses it to disclose "this plan will likely span ~N x 5-hour windows."
	// 0 means the caller did not supply a rate; Render then omits the line
	// rather than inventing a number.
	RunsPerWindow int
}

// Plan proposes a draft Operation from in. Pure: identical input always
// produces an identical output (including the generated ID, which the
// caller may overwrite before Store.Create if determinism down to the ID
// matters to a test).
func Plan(in PlanInput) PlanResult {
	now := in.Now
	if now.IsZero() {
		now = time.Now()
	}
	fanout := in.Fanout
	if fanout <= 0 {
		fanout = 3
	}

	var warnings []PlanWarning
	var excluded []Candidate

	valid := make([]Candidate, 0, len(in.Candidates))
	for _, c := range in.Candidates {
		if strings.TrimSpace(c.Project) == "" || strings.TrimSpace(c.Title) == "" {
			warnings = append(warnings, PlanWarning{MissionRef: c.MissionRef, Kind: "invalid_candidate", Detail: "missing project or title"})
			excluded = append(excluded, c)
			continue
		}
		if _, ok := roadmap.ParseRef(c.MissionRef); !ok {
			warnings = append(warnings, PlanWarning{MissionRef: c.MissionRef, Kind: "invalid_candidate", Detail: fmt.Sprintf("malformed mission ref %q", c.MissionRef)})
			excluded = append(excluded, c)
			continue
		}
		if err := validateLaneGate(Lane{Project: c.Project, MissionRef: c.MissionRef, GateContract: c.GateContract}); err != nil {
			warnings = append(warnings, PlanWarning{MissionRef: c.MissionRef, Kind: "invalid_candidate", Detail: err.Error()})
			excluded = append(excluded, c)
			continue
		}
		valid = append(valid, c)
	}

	survivors, cycleWarnings, cycleExcluded := removeCyclicCandidates(valid)
	warnings = append(warnings, cycleWarnings...)
	excluded = append(excluded, cycleExcluded...)

	byRef := make(map[string]*Candidate, len(survivors))
	for i := range survivors {
		byRef[survivors[i].MissionRef] = &survivors[i]
	}
	for i := range survivors {
		for _, dep := range survivors[i].DependsOn {
			if _, ok := byRef[dep]; !ok && !in.RequireSelectedDependencies {
				warnings = append(warnings, PlanWarning{
					MissionRef: survivors[i].MissionRef, Kind: "out_of_batch_dependency",
					Detail: fmt.Sprintf("depends on %s, which is not in this batch -- not chased", dep),
				})
			}
		}
	}

	stageOf := assignStructuralStages(survivors, byRef)

	order := append([]Candidate(nil), survivors...)
	sort.SliceStable(order, func(i, j int) bool {
		gi, gj := stageOf[order[i].MissionRef], stageOf[order[j].MissionRef]
		if gi != gj {
			return gi < gj
		}
		return lessByPriority(order[i], order[j])
	})

	budgets := make(map[string]AccountBudget, len(in.Budgets))
	for _, b := range in.Budgets {
		if k := b.key(); k != "" {
			budgets[k] = b
		}
	}
	type usage struct {
		count int
		cost  float64
	}
	used := make(map[string]usage)
	admitted := make(map[string]bool, len(order))
	var deferred []Candidate

	for _, c := range order {
		blocked := false
		for _, dep := range c.DependsOn {
			if _, inBatch := byRef[dep]; !inBatch && in.RequireSelectedDependencies {
				blocked = true
				warnings = append(warnings, PlanWarning{MissionRef: c.MissionRef, Kind: "unselected_dependency", Detail: fmt.Sprintf("depends on %s, which is outside this exact selection; deferred, not added", dep)})
				break
			}
			if _, inBatch := byRef[dep]; inBatch && !admitted[dep] {
				blocked = true
				warnings = append(warnings, PlanWarning{
					MissionRef: c.MissionRef, Kind: "blocked_by_dependency",
					Detail: fmt.Sprintf("depends on %s, which was not admitted into this week's plan", dep),
				})
				break
			}
		}
		if blocked {
			deferred = append(deferred, c)
			continue
		}

		key := budgetKey(c.Account, c.Provider)
		if key == "" {
			admitted[c.MissionRef] = true
			continue
		}
		budget, hasBudget := budgets[key]
		if !hasBudget {
			admitted[c.MissionRef] = true
			continue
		}
		u := used[key]
		newCount := u.count + 1
		newCost := u.cost + c.EstCostUSD
		over := (budget.MaxRuns != nil && newCount > *budget.MaxRuns) ||
			(budget.MaxCostUSD != nil && newCost > *budget.MaxCostUSD)
		if over {
			warnings = append(warnings, PlanWarning{
				MissionRef: c.MissionRef, Kind: "quota_deferred",
				Detail: fmt.Sprintf("%s has no remaining headroom for this lane (cap: %s runs / %s)", key, intPtrStr(budget.MaxRuns), usdPtrStr(budget.MaxCostUSD)),
			})
			deferred = append(deferred, c)
			continue
		}
		used[key] = usage{count: newCount, cost: newCost}
		admitted[c.MissionRef] = true
	}

	stages := buildStages(order, admitted, stageOf)

	camp := New(in.Name, in.Week, now)
	if camp.Name == "" {
		camp.Name = "Week of " + in.Week
	}
	camp.Theater = in.Theater
	camp.Stages = stages
	camp.Caps = Caps{Fanout: fanout}
	camp.Status = StatusDraft
	warnings = append(warnings, GateWarnings(camp)...)

	return PlanResult{Operation: camp, Warnings: warnings, Excluded: excluded, Deferred: deferred, RunsPerWindow: in.RunsPerWindow}
}

// lessByPriority orders two candidates within the same structural stage:
// Tier first (carryover < committed < now < next), then explicit Priority
// (lower = more urgent, nil sorts last), then Project/Title for a fully
// deterministic tie-break.
func lessByPriority(a, b Candidate) bool {
	if a.Tier != b.Tier {
		return a.Tier < b.Tier
	}
	switch {
	case a.Priority != nil && b.Priority != nil:
		if *a.Priority != *b.Priority {
			return *a.Priority < *b.Priority
		}
	case a.Priority != nil:
		return true
	case b.Priority != nil:
		return false
	}
	if a.Project != b.Project {
		return a.Project < b.Project
	}
	return a.Title < b.Title
}

// removeCyclicCandidates reuses internal/roadmap's existing cycle detector
// (roadmap.AnnotateDependencyIssues, the same Tarjan-style walk the roadmap
// board already runs over Mission.DependsOn) rather than re-implementing
// cycle detection. A candidate on a cycle is excluded with a named warning;
// everything else survives, including a candidate with an unrelated
// out-of-batch or malformed dependency (handled separately -- not exclusion).
func removeCyclicCandidates(candidates []Candidate) (survivors []Candidate, warnings []PlanWarning, excluded []Candidate) {
	if len(candidates) == 0 {
		return nil, nil, nil
	}
	cards := make([]roadmap.MissionCard, len(candidates))
	for i, c := range candidates {
		ref, _ := roadmap.ParseRef(c.MissionRef) // already validated by the caller
		cards[i] = roadmap.MissionCard{
			Project:   ref.Project,
			ID:        ref.ID,
			Index:     i + 1,
			Title:     c.Title,
			DependsOn: append([]string(nil), c.DependsOn...),
		}
	}
	annotated := roadmap.AnnotateDependencyIssues(cards)
	for i, card := range annotated {
		cyclic := false
		for _, issue := range card.DependencyIssues {
			if strings.HasPrefix(issue, "dependency cycle:") {
				cyclic = true
				warnings = append(warnings, PlanWarning{MissionRef: candidates[i].MissionRef, Kind: "cycle", Detail: issue})
			}
		}
		if cyclic {
			excluded = append(excluded, candidates[i])
		} else {
			survivors = append(survivors, candidates[i])
		}
	}
	return survivors, warnings, excluded
}

// assignStructuralStages is the topological pass of docs/
// design-operation-runner.md section 4 step 3: a candidate with no in-batch
// dependency starts in stage 0; a candidate depending on one in stage K is
// placed no earlier than stage K+1. Safe against unbounded recursion because
// removeCyclicCandidates already guarantees the surviving graph is acyclic.
func assignStructuralStages(survivors []Candidate, byRef map[string]*Candidate) map[string]int {
	stageOf := make(map[string]int, len(survivors))
	var resolve func(ref string) int
	resolve = func(ref string) int {
		if g, ok := stageOf[ref]; ok {
			return g
		}
		c := byRef[ref]
		maxDep := -1
		for _, dep := range c.DependsOn {
			if _, ok := byRef[dep]; !ok {
				continue // out-of-batch or excluded; not chased
			}
			if dg := resolve(dep); dg > maxDep {
				maxDep = dg
			}
		}
		g := maxDep + 1
		stageOf[ref] = g
		return g
	}
	for i := range survivors {
		resolve(survivors[i].MissionRef)
	}
	return stageOf
}

// buildStages lays out the admitted candidates (in `order`, already
// stage-then-priority sorted) into dense Stage records: a structural stage
// with zero admitted candidates is dropped rather than persisted empty, and
// the remaining stages are renumbered 0..N-1 so Operation.Stages has no gaps
// for the scheduler (P5) to special-case.
func buildStages(order []Candidate, admitted map[string]bool, stageOf map[string]int) []Stage {
	type bucket struct {
		structuralIndex int
		lanes           []Lane
	}
	var buckets []*bucket
	byStructural := make(map[int]*bucket)
	for _, c := range order {
		if !admitted[c.MissionRef] {
			continue
		}
		si := stageOf[c.MissionRef]
		b, ok := byStructural[si]
		if !ok {
			b = &bucket{structuralIndex: si}
			byStructural[si] = b
			buckets = append(buckets, b)
		}
		b.lanes = append(b.lanes, Lane{
			Project:       c.Project,
			MissionRef:    c.MissionRef,
			Title:         c.Title,
			Task:          taskFor(c),
			DependsOn:     append([]string(nil), c.DependsOn...),
			StudyIntents:  append([]StudyIntent(nil), c.StudyIntents...),
			ResourceClass: c.ResourceClass,
			Account:       c.Account,
			Agent:         c.Agent,
			Model:         c.Model,
			Theater:       c.Theater,
			MaxTurns:      c.MaxTurns,
			MaxBudgetUSD:  c.MaxBudgetUSD,
			EstCostUSD:    c.EstCostUSD,
			Verify:        c.Verify,
			GateContract:  cloneGateContract(c.GateContract),
			State:         LanePlanned,
		})
	}
	sort.Slice(buckets, func(i, j int) bool { return buckets[i].structuralIndex < buckets[j].structuralIndex })

	stages := make([]Stage, 0, len(buckets))
	for gi, b := range buckets {
		for li := range b.lanes {
			b.lanes[li].ID = fmt.Sprintf("s%d-l%d", gi, li+1)
		}
		stages = append(stages, Stage{
			Index:  gi,
			Lanes:  b.lanes,
			Status: StagePending,
		})
	}
	return stages
}

// taskFor returns the candidate's explicit Task, or the default synthesized
// prompt (the same voice `saturate`'s computeSaturation already uses, so a
// operation lane and a saturate-staged run read identically to whoever
// reviews the queue).
func taskFor(c Candidate) string {
	if strings.TrimSpace(c.Task) != "" {
		return c.Task
	}
	return fmt.Sprintf(
		"Advance the roadmap Mission %q. Make concrete, verifiable progress toward it. "+
			"When you complete or materially advance it, update the roadmap via `commandem roadmap`. "+
			"If the Mission is already done or cannot be advanced honestly, say so and stop.",
		c.Title)
}

// intPtrStr/usdPtrStr render an optional cap for a warning Detail string:
// "unset" when the caller declared no cap on that dimension (nil), the
// value otherwise -- so a quota_deferred warning never prints a misleading
// "0" for a dimension nobody capped.
func intPtrStr(p *int) string {
	if p == nil {
		return "unset"
	}
	return fmt.Sprintf("%d", *p)
}

func usdPtrStr(p *float64) string {
	if p == nil {
		return "unset"
	}
	return fmt.Sprintf("$%.2f", *p)
}
