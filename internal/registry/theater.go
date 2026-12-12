package registry

// Theater resolution: the shared "which projects/campaigns belong to
// theater X" primitive. Today the ONLY consumer of theaters is
// `op plan --theater` (cmd/commandem/opsource.go), which scanned every
// project's [[campaign]] entries for a matching Theater string entirely
// at the cmd layer (opKnownTheaters/opCampaignTheaters/opMissionInTheater).
// A theater is purely a derived grouping -- there is no first-class
// Theater identity, just this scan -- so promoting the scan itself to
// internal/registry is the extraction, not a new concept.
//
// Trigger: the operation runner design note (internal)'s owner decision 5 introduced
// Campaign.Theater; a later design survey
// (orchestration/evidence/theater-synergies-20261029/DESIGN.md) found four
// additional synergies (theater-as-workspace, theater progress rollups,
// theater-wide messaging, theater-scoped memory recall) all needing the
// coarser "which PROJECTS belong to theater X" primitive that op's own
// Mission-scoped helpers don't expose. Per this repo's own extraction
// doctrine ("extract when a second consumer appears" -- the
// internal/health/internal/snapshot precedent), this is that trigger.
//
// opsource.go's own opKnownTheaters/opProjectCampaigns become thin
// wrappers over the functions below; behavior is unchanged (same case-
// insensitive, trimmed matching; same manifest-fallback for a registry
// entry whose cached Campaigns are empty).

import (
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/workbenchlane"
)

// ProjectCampaigns returns p's Campaigns, falling back to a fresh
// LoadManifest read when the registry's cached copy is empty. The
// registry cache and the in-repo manifest can disagree (e.g. a project
// registered via Register() without Campaigns set, or a manifest edited
// since the last Load()); the manifest on disk is authoritative.
func ProjectCampaigns(p ProjectConfig) []Campaign {
	if len(p.Campaigns) > 0 || p.WorkingDir == "" {
		return p.Campaigns
	}
	if m, err := LoadManifest(p.WorkingDir); err == nil {
		return m.Campaigns
	}
	return nil
}

// KnownTheaters returns every distinct, non-empty Campaign.Theater value
// declared anywhere in the registry (every NON-WORKBENCH project, every
// Campaign regardless of status -- a theater is a property of Campaigns,
// not of any particular filter or Mission state), sorted. Matching for
// deduplication is case-insensitive (the first-seen casing is kept, the
// same convention every other fleet-wide name filter -- tag, group --
// already uses via containsFold).
//
// An agent-workbench lane (workbenchlane.IsLaneProject) is excluded here
// and from ProjectsInTheater/TheaterOfProject below, the same default
// hidden-by-construction treatment status/stream/projects/roadmap already
// give lanes (internal/roadmap's Options.IncludeWorkbenches, backed by the
// SAME primitive via internal/workbench.IsLaneProject). Found 2026-10-29:
// a workbench is a COPY of its base project's manifest, Campaigns
// included, so without this exclusion a lane counted as a second,
// duplicate theater member -- `op plan --theater`/`recall --scope
// theater:<name>` disagreed with `roadmap --json`'s theater_progress
// (which already excluded lanes via that other path) on the very same
// registry state.
func KnownTheaters() ([]string, error) {
	all, err := Load()
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	var out []string
	for _, p := range all {
		if workbenchlane.IsLaneProject(p.Tags, p.WorkingDir) {
			continue
		}
		for _, c := range ProjectCampaigns(p) {
			t := strings.TrimSpace(c.Theater)
			if t == "" {
				continue
			}
			key := strings.ToLower(t)
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, t)
		}
	}
	sort.Strings(out)
	return out, nil
}

// ProjectsInTheater returns the sorted, deduplicated Names of every
// registered, NON-WORKBENCH project with at least one Campaign (of any
// status) whose Theater matches theater (case-insensitive, trimmed on
// both sides). An agent-workbench lane is never a theater member (see
// KnownTheaters' doc comment) regardless of what its own copied
// Campaigns declare. An empty or all-whitespace theater matches nothing
// (returns an empty slice, not every project) -- callers that want "no
// filter" should not call this at all, mirroring op plan --theater's own
// existing unscoped/scoped split. A theater name that matches no Campaign
// anywhere returns an empty slice rather than an error; callers that need
// to distinguish "exists but empty" from "never declared" use
// KnownTheaters themselves (op plan --theater already does this, at the
// cmd layer, to produce its actionable "unknown theater" message).
func ProjectsInTheater(theater string) ([]string, error) {
	theater = strings.TrimSpace(theater)
	if theater == "" {
		return nil, nil
	}
	all, err := Load()
	if err != nil {
		return nil, err
	}
	seen := make(map[string]bool)
	var out []string
	for _, p := range all {
		if workbenchlane.IsLaneProject(p.Tags, p.WorkingDir) {
			continue
		}
		for _, c := range ProjectCampaigns(p) {
			if !strings.EqualFold(strings.TrimSpace(c.Theater), theater) {
				continue
			}
			if !seen[p.Name] {
				seen[p.Name] = true
				out = append(out, p.Name)
			}
			break
		}
	}
	sort.Strings(out)
	return out, nil
}

// TheaterOfProject returns the sorted, deduplicated set of theaters p's
// own Campaigns belong to (empty when p has no Campaigns, or none
// declare a Theater). A project can appear under more than one theater
// when its own Campaigns span theaters -- disclosed as a slice, never
// collapsed to one, since partial membership is real information
// (consumers like a future theater-progress rollup must not silently
// pick one). An agent-workbench lane is never a theater member (see
// KnownTheaters' doc comment) and always returns nil here, even though
// its own copied manifest may carry the same Campaigns as its base.
func TheaterOfProject(p ProjectConfig) []string {
	if workbenchlane.IsLaneProject(p.Tags, p.WorkingDir) {
		return nil
	}
	seen := make(map[string]bool)
	var out []string
	for _, c := range ProjectCampaigns(p) {
		t := strings.TrimSpace(c.Theater)
		if t == "" {
			continue
		}
		key := strings.ToLower(t)
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, t)
	}
	sort.Strings(out)
	return out
}
