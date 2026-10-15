package main

// opsource.go is the I/O half of `op plan`: it reads the real registry,
// roadmap, and quota signals and turns them into the already-resolved
// operation.Candidate/operation.AccountBudget DATA that internal/operation's
// pure Plan() takes as input. internal/operation itself does no I/O (see its
// package doc) -- this is where that boundary is crossed, the same split
// `saturate.go`'s computeSaturation already draws between candidateProjects
// (I/O) and the pure sizing math.

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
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

// opCandidates gathers every ELIGIBLE, now/next-status Mission across the
// registry (optionally filtered to one tag) into the Candidate shape
// Plan() consumes. Read-only: it proposes, it spends and stages nothing.
func opCandidates(tag string, avgCost float64) ([]operation.Candidate, error) {
	projects, err := candidateProjects("", tag)
	if err != nil {
		return nil, fmt.Errorf("op: load registry: %w", err)
	}
	var out []operation.Candidate
	now := time.Now()
	for _, p := range projects {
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
		catalog, err := opLoadGateCatalog(p)
		if err != nil {
			return nil, err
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
			ref := roadmap.MissionRef{Project: p.Name, ID: mission.Id}
			contract, err := opMissionGate(catalog, p.Name, ref.String(), now)
			if err != nil {
				return nil, err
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
				EstCostUSD:    avgCost,
				GateContract:  contract,
			})
		}
	}
	return out, nil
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
