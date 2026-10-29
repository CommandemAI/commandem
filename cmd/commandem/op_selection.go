package main

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/operation"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
)

// opSelectedCandidates resolves every requested ref against the current
// manifest before loading any gate catalog or preparing any study. Selection
// narrows the existing opt-in; it cannot make an ineligible Mission runnable.
func opSelectedCandidates(raw []string, tag, theater string, avgCost float64) ([]operation.Candidate, error) {
	if len(raw) == 0 {
		return nil, fmt.Errorf("op --mission: empty selection; an exact Project@m-id is required")
	}
	refs := make([]roadmap.MissionRef, 0, len(raw))
	seen := map[string]bool{}
	for _, value := range raw {
		ref, ok := roadmap.ParseRef(value)
		if !ok || ref.ID == "" || value != strings.TrimSpace(value) || ref.Project != strings.TrimSpace(ref.Project) || ref.String() != value {
			return nil, fmt.Errorf("op --mission %q: invalid reference; an exact registered Project@m-id is required (no ordinal or pattern)", value)
		}
		if seen[value] {
			return nil, fmt.Errorf("op --mission %q: duplicate selection", value)
		}
		seen[value] = true
		refs = append(refs, ref)
	}
	sort.Slice(refs, func(i, j int) bool { return refs[i].String() < refs[j].String() })
	projects, err := registry.Load()
	if err != nil {
		return nil, fmt.Errorf("op --mission: load registry: %w", err)
	}
	requestedProjects := map[string]bool{}
	for _, ref := range refs {
		requestedProjects[ref.Project] = true
	}
	byName := map[string]registry.ProjectConfig{}
	for _, p := range projects {
		if _, exists := byName[p.Name]; exists && requestedProjects[p.Name] {
			return nil, fmt.Errorf("op --mission project %q: duplicate exact registered name is ambiguous", p.Name)
		}
		byName[p.Name] = p
	}
	var tagged map[string]bool
	if tag != "" {
		tagged, err = projectsMatchingTagGroup(tag, "")
		if err != nil {
			return nil, err
		}
	}
	type selectedMission struct {
		project registry.ProjectConfig
		mission registry.Mission
		tier    operation.Tier
		// theater is the mission's own Campaign.Theater -- computed
		// unconditionally below (not only when --theater scopes the
		// selection), same as opCandidates's unscoped threading, so a
		// --mission-selected plan still routes a themed Mission through
		// its theater's role binding.
		theater string
	}
	var selected []selectedMission
	fresh := map[string]registry.ProjectConfig{}
	eligibility := map[string][]string{}
	for _, ref := range refs {
		p, ok := byName[ref.Project]
		if !ok {
			return nil, fmt.Errorf("op --mission %s: unknown registered project", ref.String())
		}
		if tag != "" && !tagged[p.Name] {
			return nil, fmt.Errorf("op --mission %s: project excluded by --tag", ref.String())
		}
		m, ok := fresh[p.Name]
		if !ok {
			m, err = registry.LoadManifest(p.WorkingDir)
			if err != nil {
				return nil, fmt.Errorf("op --mission %s: current manifest unavailable: %w", ref.String(), err)
			}
			fresh[p.Name] = m
			eligibility[p.Name] = opEligibleMissionRefs(p.WorkingDir)
		}
		index, ok := ref.Resolve(m.Missions)
		if !ok {
			return nil, fmt.Errorf("op --mission %s: stale or unknown Mission in current manifest", ref.String())
		}
		matches := 0
		for _, candidate := range m.Missions {
			if candidate.Id == ref.ID {
				matches++
			}
		}
		if matches != 1 {
			return nil, fmt.Errorf("op --mission %s: ambiguous Mission identity in current manifest", ref.String())
		}
		mission := m.Missions[index]
		if !opMissionEligible(mission, index, eligibility[p.Name]) {
			return nil, fmt.Errorf("op --mission %s: not opted in through [op].missions", ref.String())
		}
		tier, ok := opMissionTier(mission.Status)
		if !ok {
			return nil, fmt.Errorf("op --mission %s: status %q is not now or next", ref.String(), mission.Status)
		}
		byCampaignTitle := opCampaignTheaters(m.Campaigns)
		if strings.TrimSpace(theater) != "" && !opMissionInTheater(mission, byCampaignTitle, strings.TrimSpace(theater)) {
			return nil, fmt.Errorf("op --mission %s: excluded by --theater %q", ref.String(), theater)
		}
		selected = append(selected, selectedMission{p, mission, tier, byCampaignTitle[mission.Campaign]})
	}
	out := make([]operation.Candidate, 0, len(selected))
	now := time.Now()
	// Resolve a selected project's complete catalog once. A malformed contract in
	// that catalog remains an error, including one not attached to this Mission.
	for _, p := range projects {
		var own []selectedMission
		for _, s := range selected {
			if s.project.Name == p.Name {
				own = append(own, s)
			}
		}
		if len(own) == 0 {
			continue
		}
		catalog, err := opLoadGateCatalog(p)
		if err != nil {
			return nil, err
		}
		resourceClass := ""
		for _, t := range p.Tags {
			if t == "native-build" || t == "swift" {
				resourceClass = t
				break
			}
		}
		for _, s := range own {
			ref := roadmap.MissionRef{Project: p.Name, ID: s.mission.Id}.String()
			gate, err := opMissionGate(catalog, p.Name, ref, now)
			if err != nil {
				return nil, err
			}
			out = append(out, operation.Candidate{Project: p.Name, MissionRef: ref, Title: s.mission.Title, Tier: s.tier, Priority: s.mission.Priority, DependsOn: append([]string(nil), s.mission.DependsOn...), Provider: opDefaultProvider(p.Agent), Agent: p.Agent, ResourceClass: resourceClass, Theater: s.theater, EstCostUSD: avgCost, GateContract: gate})
		}
	}
	return out, nil
}
