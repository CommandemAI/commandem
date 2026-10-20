package participation

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	core "github.com/CommandemAI/commandem/internal/matrixtraining"
)

type Resolution struct {
	Scope         string                 `json:"scope"`
	ConfigHash    string                 `json:"config_hash"`
	Decisions     []core.ProjectDecision `json:"decisions"`
	Participation map[string]bool        `json:"-"`
}

func identity(s string) bool {
	return s != "" && len(s) <= 256 && s == strings.TrimSpace(s) && utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}

// Resolve implements the coordinator-confirmed 2026-10-20 contract, flagged
// OWNER_REVIEW_PENDING: Project3 floor > project override > global exclude >
// nonempty global include allowlist > default include. The amendment already
// specifies the floor, override and privacy-inert default; collision/allowlist
// semantics are new decisions, not observations of historical behavior.
func Resolve(snapshot Snapshot) (Resolution, error) {
	if len(snapshot.Projects) == 0 || len(snapshot.Projects) > 10000 {
		return Resolution{}, invalid()
	}
	include, exclude, err := globalConfig(snapshot.SettingsTOML)
	if err != nil {
		return Resolution{}, err
	}
	byName := make(map[string]int, len(snapshot.Projects))
	tags := map[string][]int{}
	groups := map[string][]int{}
	overrides := make([]*bool, len(snapshot.Projects))
	for i, project := range snapshot.Projects {
		if !identity(project.Name) || (project.Group != "" && !identity(project.Group)) || len(project.Tags) > 128 {
			return Resolution{}, invalid()
		}
		if _, duplicate := byName[project.Name]; duplicate {
			return Resolution{}, invalid()
		}
		byName[project.Name] = i
		seenTags := map[string]bool{}
		for _, tag := range project.Tags {
			if !identity(tag) {
				return Resolution{}, invalid()
			}
			tag = strings.ToLower(tag)
			if !seenTags[tag] {
				tags[tag] = append(tags[tag], i)
				seenTags[tag] = true
			}
		}
		if project.Group != "" {
			groups[strings.ToLower(project.Group)] = append(groups[strings.ToLower(project.Group)], i)
		}
		overrides[i], err = projectConfig(project.ManifestTOML)
		if err != nil {
			return Resolution{}, err
		}
	}
	selected := func(selectors []string) (map[int]string, error) {
		result := map[int]string{}
		for _, selector := range selectors {
			if !identity(selector) {
				return nil, invalid()
			}
			var matches []int
			reason := "project"
			if index, found := byName[selector]; found {
				matches = []int{index}
			} else if strings.HasPrefix(selector, "tag:") {
				reason, matches = "tag", tags[strings.ToLower(strings.TrimPrefix(selector, "tag:"))]
			} else if strings.HasPrefix(selector, "group:") {
				reason, matches = "group", groups[strings.ToLower(strings.TrimPrefix(selector, "group:"))]
			}
			if len(matches) == 0 {
				return nil, invalid()
			}
			for _, index := range matches {
				// Stable reason precedence does not depend on selector order.
				if old, exists := result[index]; !exists || reason < old {
					result[index] = reason
				}
			}
		}
		return result, nil
	}
	included, err := selected(include)
	if err != nil {
		return Resolution{}, err
	}
	excluded, err := selected(exclude)
	if err != nil {
		return Resolution{}, err
	}
	hash, err := core.Digest(snapshot)
	if err != nil {
		return Resolution{}, invalid()
	}
	result := Resolution{Scope: "training_config_before_holdout", ConfigHash: hash,
		Decisions: []core.ProjectDecision{}, Participation: map[string]bool{}}
	for i, project := range snapshot.Projects {
		decision := core.ProjectDecision{Project: project.Name, Included: len(include) == 0, Reason: "default_include"}
		if len(include) > 0 {
			decision.Reason = "global_include_unmatched"
		}
		if kind, found := included[i]; found {
			decision.Included, decision.Reason = true, "global_include_"+kind
		}
		if kind, found := excluded[i]; found {
			decision.Included, decision.Reason = false, "global_exclude_"+kind
		}
		if overrides[i] != nil {
			decision.Included, decision.Reason = *overrides[i], "project_override_include"
			if !decision.Included {
				decision.Reason = "project_override_exclude"
			}
		}
		// Match the existing core admission floor, including copied path-like
		// identities. This is a reporting/map floor, not a second admission API.
		projectBase := strings.TrimRight(strings.ReplaceAll(project.Name, "\\", "/"), "/")
		if at := strings.LastIndex(projectBase, "/"); at >= 0 {
			projectBase = projectBase[at+1:]
		}
		if strings.EqualFold(projectBase, "Project3") {
			decision.Included, decision.Reason = false, "Project3_hard_exclusion"
		}
		result.Participation[project.Name] = decision.Included
		result.Decisions = append(result.Decisions, decision)
	}
	sort.Slice(result.Decisions, func(i, j int) bool { return result.Decisions[i].Project < result.Decisions[j].Project })
	return result, nil
}
