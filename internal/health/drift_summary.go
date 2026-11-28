package health

// DriftEntry is one project that is not current on the standing directives.
type DriftEntry struct {
	Name    string `json:"name"`
	State   string `json:"state"`
	Message string `json:"message"`
	FixHint string `json:"fix_hint,omitempty"`
}

// DriftReport is the additive `directive_drift` object of `health --json`:
// counts per state over every audited project plus the entries that are not
// current. Shells render it; they compute nothing.
type DriftReport struct {
	Counts   map[string]int `json:"counts"`
	Projects []DriftEntry   `json:"projects"`
}

// SummarizeDrift folds each project's directive_drift check into a DriftReport.
// Projects without the check (workbenches, missing working dir) are not counted.
func SummarizeDrift(projects []Project) DriftReport {
	rep := DriftReport{
		Counts:   map[string]int{"current": 0, "stale": 0, "deferred": 0, "missing": 0},
		Projects: []DriftEntry{},
	}
	for _, p := range projects {
		for _, c := range p.Checks {
			if c.Name != "directive_drift" || c.State == "" {
				continue
			}
			rep.Counts[c.State]++
			if c.State != "current" {
				rep.Projects = append(rep.Projects, DriftEntry{Name: p.ProjectName, State: c.State, Message: c.Message, FixHint: c.FixHint})
			}
		}
	}
	return rep
}
