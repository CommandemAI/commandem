package main

// opsource.go is the I/O half of `op plan`: it reads the real registry,
// roadmap, and quota signals and turns them into the already-resolved
// operation.Candidate/operation.AccountBudget DATA that internal/operation's
// pure Plan() takes as input. internal/operation itself does no I/O (see its
// package doc) -- this is where that boundary is crossed, the same split
// `saturate.go`'s computeSaturation already draws between candidateProjects
// (I/O) and the pure sizing math.

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
	"github.com/CommandemAI/commandem/internal/workbench"
)

// opManifestEligibility is the decode target for the project-level [op]
// table. It is read with a SEPARATE, minimal toml.DecodeFile against the
// project's commandem.toml -- deliberately NOT a new field on
// registry.ProjectConfig/tomlProject.
//
// Why: ProjectConfig's on-disk shape is a wire struct (tomlProject) copied
// field-by-field into ProjectConfig at three call sites (fields.go,
// manifest.go, registry.go) plus the rename/managed-block machinery in
// rename.go -- real, cross-referenced surface a dozen other in-flight
// lanes are actively touching on this same repo right now (confirmed via
// `git stash list` showing 90+ concurrent workbench stashes mid-session).
// A second, independent decode of the same file costs one extra bounded
// file read per project (toml.DecodeFile on a small manifest) and touches
// NONE of that shared struct family, so adding op eligibility can never
// conflict with a parallel lane's registry change. BurntSushi's decoder
// ignores TOML keys this struct doesn't declare, so reading only `[op]`
// out of a file full of other tables is exactly as safe as it looks.
//
// Shape on disk:
//
//	[op]
//	missions = ["m-0000000a", "m-0000000b"]
//
// Entries are either a durable Mission id ("m-xxxxxxxx") or a legacy
// 1-based position ("3"); both forms round-trip with `commandem roadmap
// --set`'s own id/position duality (internal/roadmap's MissionRef).
type opManifestEligibility struct {
	Op struct {
		Missions []string `toml:"missions"`
	} `toml:"op"`
}

// opEligibleMissionRefs reads a project's [op] table and returns the raw
// entries. A missing manifest or missing [op] table is NOT an error --
// it means the project opted into nothing (eligibility is additive/opt-in,
// per the owner's selection decision).
func opEligibleMissionRefs(workingDir string) []string {
	var cfg opManifestEligibility
	if _, err := toml.DecodeFile(registry.ManifestPath(workingDir), &cfg); err != nil {
		return nil
	}
	return cfg.Op.Missions
}

// opMissionEligible reports whether mission (at its 0-based index) was
// named by the project's [op] table: by durable id, or by legacy 1-based
// position for a mission that has not yet been assigned one.
func opMissionEligible(mission registry.Mission, index int, eligible []string) bool {
	for _, raw := range eligible {
		raw = strings.TrimSpace(raw)
		if raw == "" {
			continue
		}
		if mission.Id != "" && raw == mission.Id {
			return true
		}
		if n, err := strconv.Atoi(raw); err == nil && n == index+1 {
			return true
		}
	}
	return false
}

// opMissionTier maps a roadmap status to the planner's priority Tier.
// "done"/"later" are excluded entirely (mirrors saturate's own now-before-
// next exclusion: a saturating/operation plan advances CURRENT work, it
// does not resurrect finished Missions or pull in speculative ones).
func opMissionTier(status string) (operation.Tier, bool) {
	switch status {
	case "now":
		return operation.TierNow, true
	case "next":
		return operation.TierNext, true
	default:
		return 0, false
	}
}

// opDefaultProvider is the project's own dispatch default: its manifest
// `agent =` override, else "claude" (the fleet-wide default `open`/
// `autopilot` already fall back to). Candidates get this as their quota
// PROVIDER (never a specific Account -- that stays role-resolved at
// dispatch time, Lane.Account's existing "" meaning), so the real claude
// weekly-headroom budget below actually constrains the common case instead
// of silently applying to nothing.
func opDefaultProvider(agent string) string {
	if agent == "" {
		return "claude"
	}
	return agent
}

// opProjectCampaigns is a thin wrapper over registry.ProjectCampaigns (the
// extracted, package-level primitive -- see opKnownTheaters's doc comment
// and orchestration/evidence/theater-synergies-20261029/DESIGN.md's
// "cross-cutting dependency" section). Kept as a cmd-layer alias so every
// existing call site below is untouched; behavior is unchanged (same
// registry-cache-then-manifest-fallback resolution as before the
// extraction).
func opProjectCampaigns(p registry.ProjectConfig) []registry.Campaign {
	return registry.ProjectCampaigns(p)
}

// opKnownTheaters is a thin wrapper over registry.KnownTheaters, extracted
// 2026-10-29 so synergies that are not Mission-scoped (theater-as-
// workspace, theater-wide messaging, theater-scoped role routing and
// memory recall -- see the design survey referenced above) can read
// "which theaters exist" without depending on this op-specific file.
// Behavior is unchanged: `op plan --theater <name>`'s actionable
// unknown-theater error still reads this.
func opKnownTheaters() ([]string, error) {
	return registry.KnownTheaters()
}

// opCampaignTheaters indexes a project's Campaigns by Title -> Theater, for
// resolving a Mission's Campaign (a title string, registry.Mission.Campaign)
// to the theater it belongs to. A Campaign with no Theater, or a Mission
// naming no Campaign (or one that does not exist), simply has no entry --
// opMissionInTheater treats that as "not in this theater" rather than an
// error (a Mission outside any theater is excluded by a theater filter, not
// a failure).
func opCampaignTheaters(campaigns []registry.Campaign) map[string]string {
	out := make(map[string]string, len(campaigns))
	for _, c := range campaigns {
		if c.Title != "" && c.Theater != "" {
			out[c.Title] = c.Theater
		}
	}
	return out
}

// opMissionInTheater reports whether mission's own Campaign belongs to
// theater (case-insensitive, matching containsFold's convention for every
// other fleet-wide name filter: --tag, --group).
func opMissionInTheater(mission registry.Mission, byCampaignTitle map[string]string, theater string) bool {
	if mission.Campaign == "" {
		return false
	}
	return strings.EqualFold(byCampaignTitle[mission.Campaign], theater)
}

// opGateExclusion is one eligible Mission opCandidates' fleet sweep found
// but could not admit, because its OWN gate attachment is broken or stale
// (ambiguous, wrong project, mismatched MissionRef, an unsupported schema,
// or unpreflighted/stale evidence -- see opMissionGate). Before 2026-10-29
// any ONE such Mission, anywhere in the registry, made opMissionGate's
// error abort opCandidates entirely -- so a single stale gate on one lane
// in one project failed a BARE `op plan` for the whole fleet. Explicit
// `--mission Project@m-id` selection (op_selection.go's opSelectedCandidates)
// is UNCHANGED and still refuses outright on the same problem: the user
// asked for that exact Mission, and CLAUDE.md's op section documents
// "unknown, stale or ineligible refs refuse the preview" for that path.
// The unscoped/tag/theater sweep behind bare `op plan` has no such
// per-Mission intent to honor, and operation.Plan() already has an
// established, non-fatal vocabulary for "this one candidate couldn't be
// admitted" (PlanResult.Excluded + a matching PlanWarning, e.g. its own
// "invalid_candidate" kind) -- opGateExclusion feeds that SAME vocabulary
// instead of inventing a second one. Authorization (`op start`) and every
// later dispatch/resume/integration recheck still hard-refuse a stale gate
// exactly as before (opCheckGateBindings, unaffected by this type).
type opGateExclusion struct {
	Candidate operation.Candidate
	Warning   operation.PlanWarning
}

// opCandidates gathers every ELIGIBLE, now/next-status Mission across the
// registry (optionally filtered to one tag, and -- composing with that
// filter as an INTERSECTION, never a replacement -- to one named cross-
// project theater) into the Candidate shape Plan() consumes. Read-only: it
// proposes, it spends and stages nothing.
//
// theater == "" is the default, unscoped behavior (every eligible Mission
// regardless of which Campaign/theater it belongs to, exactly as before
// this parameter existed). theater != "" additionally requires the
// Mission's own Campaign (registry.Mission.Campaign, a title) to name a
// Campaign whose Theater field (registry.Campaign.Theater, owner decision
// 5) equals theater -- so a Mission with no Campaign, or whose Campaign has
// no Theater, or whose Campaign is in a DIFFERENT theater, is excluded. An
// unknown theater name (one that matches no Campaign anywhere in the
// registry) is an error, not a silently empty plan, so a typo is caught
// immediately rather than producing a confusing "0 candidates."
//
// A Mission whose own gate attachment is broken or stale is EXCLUDED (see
// opGateExclusion's doc comment), not a hard failure of the whole sweep --
// the caller (opPlan) merges the returned exclusions into the same
// PlanResult.Excluded/Warnings a dependency cycle or quota cap already use.
func opCandidates(tag, theater string, avgCost float64) ([]operation.Candidate, []opGateExclusion, error) {
	theater = strings.TrimSpace(theater)
	if theater != "" {
		known, err := opKnownTheaters()
		if err != nil {
			return nil, nil, fmt.Errorf("op: load registry: %w", err)
		}
		if !containsFold(known, theater) {
			if len(known) == 0 {
				return nil, nil, fmt.Errorf("op: unknown theater %q (no project's commandem.toml declares a `theater = \"...\"` on any [[campaign]] yet)", theater)
			}
			return nil, nil, fmt.Errorf("op: unknown theater %q (known theaters: %s)", theater, strings.Join(known, ", "))
		}
	}
	projects, err := candidateProjects("", tag)
	if err != nil {
		return nil, nil, fmt.Errorf("op: load registry: %w", err)
	}
	var out []operation.Candidate
	var excluded []opGateExclusion
	now := time.Now()
	for _, p := range projects {
		// An agent-workbench lane is a COPY of its base project's manifest
		// (Campaigns/Missions included), never a distinct source of
		// roadmap work -- excluded here the same way registry's theater
		// primitives now exclude it (internal/workbenchlane.IsLaneProject,
		// the SAME check status/stream/projects/roadmap already apply via
		// internal/workbench.IsLaneProject). Found 2026-10-29: without
		// this, a workbench lane doubled its base project's Missions as a
		// second op candidate source, and a theater's lane copy inflated
		// `op plan --theater`'s lane count past roadmap's own, correctly
		// excluded, count.
		if workbench.IsLaneProject(p.Tags, p.WorkingDir) {
			continue
		}
		eligible := opEligibleMissionRefs(p.WorkingDir)
		if len(eligible) == 0 {
			continue // not opted in; additive/opt-in by design
		}
		missions := p.Missions
		if len(missions) == 0 && p.WorkingDir != "" {
			if m, err := registry.LoadManifest(p.WorkingDir); err == nil {
				missions = m.Missions
			}
		}
		// Computed unconditionally (not only when --theater scopes the
		// plan): a Mission's own theater membership feeds Candidate.Theater
		// below regardless of filtering, so an UNSCOPED plan still routes a
		// themed Mission through its theater's role binding (theater
		// synergy #5). Cheap -- a small in-memory map over this project's
		// own Campaigns, no new I/O.
		byCampaignTitle := opCampaignTheaters(opProjectCampaigns(p))
		catalog, err := opLoadGateCatalog(p)
		if err != nil {
			// A malformed catalog (an unreadable file, an unsafe symlink)
			// is project-level corruption, not a routine per-Mission stale
			// gate -- out of scope for the 2026-10-29 exclusion fix above;
			// it stays a hard failure of the whole sweep.
			return nil, nil, err
		}
		provider := opDefaultProvider(p.Agent)
		var resourceClass string
		for _, t := range p.Tags {
			if t == "native-build" || t == "swift" {
				resourceClass = t
				break
			}
		}
		for i, mission := range missions {
			if !opMissionEligible(mission, i, eligible) {
				continue
			}
			tier, ok := opMissionTier(mission.Status)
			if !ok {
				continue
			}
			if mission.Id == "" {
				continue // no durable id yet; can't form a stable MissionRef
			}
			if theater != "" && !opMissionInTheater(mission, byCampaignTitle, theater) {
				continue
			}
			ref := roadmap.MissionRef{Project: p.Name, ID: mission.Id}
			contract, err := opMissionGate(catalog, p.Name, ref.String(), now)
			if err != nil {
				// ONLY a stale-evidence readiness problem (opGateStaleError
				// -- see its doc comment) is excluded: this ONE Mission's
				// gate was fine, reviewed and once preflighted, just no
				// longer current, so it is excluded (opGateExclusion) rather
				// than failing the whole fleet sweep over a routine re-
				// preflight need. Every OTHER gate error here (ambiguous,
				// wrong project/Mission, unsupported schema, invalid
				// content, never reviewed, never preflighted) is an
				// UNUSABLE attachment -- an authoring mistake, not routine
				// drift -- and keeps refusing the whole sweep exactly as
				// before (TestOpMissionGatePlanRefusesUnusableAttachments).
				var staleErr *opGateStaleError
				if !errors.As(err, &staleErr) {
					return nil, nil, err
				}
				excluded = append(excluded, opGateExclusion{
					Candidate: operation.Candidate{Project: p.Name, MissionRef: ref.String(), Title: mission.Title},
					Warning:   operation.PlanWarning{MissionRef: ref.String(), Kind: "gate_excluded", Detail: err.Error()},
				})
				continue
			}
			out = append(out, operation.Candidate{
				Project:       p.Name,
				MissionRef:    ref.String(),
				Title:         mission.Title,
				Tier:          tier,
				Priority:      mission.Priority,
				DependsOn:     append([]string(nil), mission.DependsOn...),
				Provider:      provider,
				Agent:         p.Agent,
				ResourceClass: resourceClass,
				Theater:       byCampaignTitle[mission.Campaign],
				EstCostUSD:    avgCost,
				GateContract:  contract,
			})
		}
	}
	return out, excluded, nil
}

// opBudgets resolves the quota data Plan() sizes against. v1 (P2) carries
// the ONE provider every unmarked candidate resolves to by default:
// claude's own weekly headroom, read the identical way `saturate`'s
// weeklyHeadroom/headroomToRuns already do (exact statusLine harvest >
// weekly traffic light > a disclosed conservative assumption). A
// non-claude provider (codex/gemini) gets no entry here and is therefore
// UNCONSTRAINED in this phase -- honestly so: this package has no per-
// provider headroom reader yet (that is internal/operation's own section
// 5.1 "honest limit", not invented here).
func opBudgets(runsPerWeek int) []operation.AccountBudget {
	pct, src := weeklyHeadroom()
	runs := headroomToRuns(pct, runsPerWeek)
	return []operation.AccountBudget{{
		Provider: "claude", MaxRuns: &runs, HeadroomPct: pct, Source: src,
	}}
}
