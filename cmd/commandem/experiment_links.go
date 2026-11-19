package main

// Read-only planning projection of the canonical experiment declarations.
// No status, receipt, board message or manifest is written by these helpers.
import (
	"fmt"
	"io"
	"math"
	"sort"
	"strings"

	"github.com/CommandemAI/commandem/internal/experiment"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
)

type experimentPlanningLink struct {
	Project       string                        `json:"project"`
	Name          string                        `json:"name"`
	Ref           string                        `json:"ref"`
	Status        string                        `json:"status"`
	StatusSource  string                        `json:"status_source,omitempty"`
	MissionID     string                        `json:"mission_id,omitempty"`
	MissionRef    string                        `json:"mission_ref,omitempty"`
	CampaignID    string                        `json:"campaign_id,omitempty"`
	CampaignTitle string                        `json:"campaign_title,omitempty"`
	CapUSD        *float64                      `json:"cap_usd"`
	SpendUSD      *float64                      `json:"spend_usd"`
	SpendSource   string                        `json:"spend_source,omitempty"`
	Findings      []experiment.LifecycleFinding `json:"findings"`
	NextStep      string                        `json:"next_step,omitempty"`
	InspectArgs   []string                      `json:"inspect_args"`
}

type experimentCampaignRollup struct {
	Project    string                      `json:"project"`
	CampaignID string                      `json:"campaign_id"`
	Title      string                      `json:"title"`
	Summary    experiment.LifecycleSummary `json:"summary"`
}

type experimentLinksProjection struct {
	Experiments       []experimentPlanningLink          `json:"experiments"`
	Campaigns         []experimentCampaignRollup        `json:"experiment_campaigns"`
	SourceErrors      []experiment.FleetManifestError   `json:"experiment_source_errors,omitempty"`
	RepositoryAliases []experiment.FleetRepositoryAlias `json:"experiment_repository_aliases,omitempty"`
}

func emptyExperimentLinks() experimentLinksProjection {
	return experimentLinksProjection{Experiments: []experimentPlanningLink{}, Campaigns: []experimentCampaignRollup{}}
}

// Core/shared CLI collection owns manifest reads and alias policy. Scope every
// returned row, error and alias before projecting it onto planning surfaces.
// nil means all projects; a nonnil empty set means none.
func loadExperimentLinks(members map[string]bool) experimentLinksProjection {
	ledger := loadExperimentLifecycleLedger("")
	rows := make([]experiment.LifecycleRow, 0, len(ledger.Experiments))
	for _, row := range ledger.Experiments {
		if members == nil || members[row.Project] {
			rows = append(rows, row)
		}
	}
	errors := []experiment.FleetManifestError{}
	for _, source := range ledger.SourceErrors {
		if members == nil || members[source.Project] {
			errors = append(errors, source)
		}
	}
	aliases := []experiment.FleetRepositoryAlias{}
	for _, alias := range ledger.RepositoryAliases {
		if members == nil || members[alias.Project] {
			aliases = append(aliases, alias)
		}
	}
	projects, err := registry.Load()
	if err != nil {
		out := projectExperimentLinks(rows, nil)
		out.SourceErrors = append(errors, experiment.FleetManifestError{Error: "cannot resolve current experiment roadmap projects"})
		out.RepositoryAliases = aliases
		return out
	}
	byName := map[string]registry.ProjectConfig{}
	for _, project := range projects {
		byName[project.Name] = project
	}
	// Only the roadmap half is loaded here, fresh and once per canonical
	// project with scoped rows. No lifecycle file is independently decoded.
	current := map[string]registry.ProjectConfig{}
	seen := map[string]bool{}
	for _, row := range rows {
		if seen[row.Project] {
			continue
		}
		seen[row.Project] = true
		project, ok := byName[row.Project]
		if !ok {
			continue
		}
		cfg, loadErr := registry.LoadManifest(project.WorkingDir)
		if loadErr != nil {
			errors = append(errors, experiment.FleetManifestError{Project: row.Project, Path: registry.ManifestPath(project.WorkingDir), Error: "cannot resolve current experiment roadmap"})
			continue
		}
		current[row.Project] = cfg
	}
	out := projectExperimentLinks(rows, current)
	out.SourceErrors = errors
	out.RepositoryAliases = aliases
	return out
}

// Pure exact-ID join. A title/position can never substitute for a Mission ID.
func projectExperimentLinks(rows []experiment.LifecycleRow, current map[string]registry.ProjectConfig) experimentLinksProjection {
	out := emptyExperimentLinks()
	type campaignGroup struct {
		project, id, title string
		rows               []experiment.LifecycleRow
	}
	groups := map[string]*campaignGroup{}
	for _, row := range rows {
		link := experimentPlanningLink{Project: row.Project, Name: row.Name, Ref: row.Project + "::" + row.Name,
			Status: row.Status, StatusSource: row.StatusSource, MissionID: row.MissionID,
			CapUSD: experimentLinkMoney(row.CapUSD), SpendUSD: experimentLinkMoney(row.SpendUSD), SpendSource: row.SpendSource,
			Findings: append([]experiment.LifecycleFinding{}, row.Findings...), NextStep: row.NextStep,
			InspectArgs: []string{"experiment", "--show", row.Project + "::" + row.Name, "--json"}}
		addFinding := func(code, field, message string) {
			link.Findings = append(link.Findings, experiment.LifecycleFinding{Code: code, Field: field, Message: message})
		}
		if row.MissionID != "" {
			cfg, found := current[row.Project]
			ref, valid := roadmap.ParseRef(row.Project + "@" + row.MissionID)
			var matches []registry.Mission
			for _, m := range cfg.Missions {
				if m.Id == row.MissionID {
					matches = append(matches, m)
				}
			}
			switch {
			case !valid || ref.ID != row.MissionID:
				addFinding("invalid_mission_link", "mission_id", "declared Mission ID is not a durable local reference")
			case !found || len(matches) == 0:
				addFinding("missing_mission_link", "mission_id", "declared Mission ID is absent from the current project roadmap")
			case len(matches) != 1:
				addFinding("ambiguous_mission_link", "mission_id", "declared Mission ID is duplicated in the current project roadmap")
			default:
				link.MissionRef = ref.String()
				if title := matches[0].Campaign; title != "" {
					var campaigns []registry.Campaign
					for _, c := range cfg.Campaigns {
						if c.Title == title {
							campaigns = append(campaigns, c)
						}
					}
					switch {
					case len(campaigns) == 0:
						addFinding("missing_campaign_link", "mission_id", "linked Mission names no current Campaign")
					case len(campaigns) != 1:
						addFinding("ambiguous_campaign_link", "mission_id", "linked Mission's Campaign title is not unique")
					default:
						campaign := campaigns[0]
						identityCount := 0
						for _, c := range cfg.Campaigns {
							if c.Id == campaign.Id {
								identityCount++
							}
						}
						if !validExperimentCampaignID(campaign.Id) || identityCount != 1 {
							addFinding("ambiguous_campaign_identity", "mission_id", "Campaign has no unique durable current ID")
						} else {
							link.CampaignID, link.CampaignTitle = campaign.Id, campaign.Title
							key := row.Project + "\x00" + campaign.Id
							if groups[key] == nil {
								groups[key] = &campaignGroup{project: row.Project, id: campaign.Id, title: campaign.Title}
							}
							groups[key].rows = append(groups[key].rows, row)
						}
					}
				}
			}
		}
		out.Experiments = append(out.Experiments, link)
	}
	sort.Slice(out.Experiments, func(i, j int) bool {
		a, b := out.Experiments[i], out.Experiments[j]
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		return a.Name < b.Name
	})
	for _, group := range groups {
		out.Campaigns = append(out.Campaigns, experimentCampaignRollup{Project: group.project, CampaignID: group.id, Title: group.title, Summary: experiment.SummarizeLifecycle(group.rows)})
	}
	sort.Slice(out.Campaigns, func(i, j int) bool {
		a, b := out.Campaigns[i], out.Campaigns[j]
		if a.Project != b.Project {
			return a.Project < b.Project
		}
		return a.CampaignID < b.CampaignID
	})
	return out
}

func attachExperimentLinks(out map[string]any, links experimentLinksProjection) {
	if links.Experiments == nil {
		links.Experiments = []experimentPlanningLink{}
	}
	if links.Campaigns == nil {
		links.Campaigns = []experimentCampaignRollup{}
	}
	out["experiments"] = links.Experiments
	out["experiment_campaigns"] = links.Campaigns
	if len(links.SourceErrors) > 0 {
		out["experiment_source_errors"] = links.SourceErrors
	}
	if len(links.RepositoryAliases) > 0 {
		out["experiment_repository_aliases"] = links.RepositoryAliases
	}
}

func validExperimentCampaignID(id string) bool {
	if len(id) != 10 || !strings.HasPrefix(id, "c-") {
		return false
	}
	for _, r := range id[2:] {
		if !((r >= '0' && r <= '9') || (r >= 'a' && r <= 'f')) {
			return false
		}
	}
	return true
}

func experimentLinkMoney(value *float64) *float64 {
	if value == nil || *value < 0 || math.IsNaN(*value) || math.IsInf(*value, 0) {
		return nil
	}
	copied := *value
	return &copied
}

func experimentMoneyText(value *float64) string {
	if value == nil {
		return "unknown"
	}
	return fmt.Sprintf("$%.2f", *value)
}

func renderExperimentLinks(w io.Writer, p experimentLinksProjection) {
	if len(p.Experiments) == 0 && len(p.SourceErrors) == 0 {
		return
	}
	fmt.Fprintln(w, "\nExperiments:")
	for _, link := range p.Experiments {
		status := link.Status
		if status == "" {
			status = "unknown"
		}
		spend := "unknown"
		if link.SpendUSD != nil && (link.SpendSource == "reported" || link.SpendSource == "estimate") {
			spend = link.SpendSource + " " + experimentMoneyText(link.SpendUSD)
		}
		fmt.Fprintf(w, "  %s  %s  spend %s / recorded cap %s\n", link.Ref, status, spend, experimentMoneyText(link.CapUSD))
	}
	if len(p.SourceErrors) > 0 {
		fmt.Fprintf(w, "  %d experiment source(s) unavailable; inspect --json errors.\n", len(p.SourceErrors))
	}
}
