// Package teamboard projects trusted local metadata into a shareable board.
package teamboard

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"sort"
	"strings"
	"time"
)

type Level string

const (
	States Level = "states"
	Titles Level = "titles"
	Refs   Level = "refs"

	MaxTitleChars = 120
	MaxRuns       = 20
	MaxRunAge     = 7 * 24 * time.Hour
)

// Options describes one bound project. Its spend override, when present,
// takes precedence over the member setting. Redact is the caller's existing
// secret scanner. Without it, titles are suppressed.
type Options struct {
	Level           Level
	MemberSpend     bool
	ProjectSpend    *bool
	RestrictedPaths bool
	Now             time.Time
	Redact          func(string) (string, int)
}

type Input struct {
	Missions []MissionInput
	Runs     []RunInput
	Usage    []Usage
}

type MissionInput struct {
	ID, Status, Stage, StageReason, DoneBasis, KnownBy string
	Title, Note, Comments, Design                      string
	TasksDone, TasksTotal                              int
	Steps                                              []StepInput
}

type StepInput struct {
	ID, Kind, State, Title, Note, AskExcerpt, AnswerExcerpt, Anchor string
	Asked, AnsweredAt                                               string
}

type RunInput struct {
	RunID, MissionRef, Kind, State, Agent, Model, CheckOutcome string
	Account, Task, Reason, PrivacyMode                         string
	Started, Ended                                             time.Time
	LandedSHA                                                  string
	// OnSharedRemote must come from the caller's verified ref evidence.
	OnSharedRemote bool
	CostUSD        *float64
}

type Board struct {
	SchemaVersion int       `json:"schema_version"`
	Missions      []Mission `json:"missions"`
	Runs          []Run     `json:"runs"`
	Usage         *[]Usage  `json:"usage,omitempty"`
}

type Mission struct {
	ID          string   `json:"id"`
	Status      string   `json:"status"`
	Stage       string   `json:"stage,omitempty"`
	StageReason string   `json:"stage_reason,omitempty"`
	DoneBasis   string   `json:"done_basis,omitempty"`
	KnownBy     string   `json:"known_by,omitempty"`
	TasksDone   int      `json:"tasks_done"`
	TasksTotal  int      `json:"tasks_total"`
	OpenSteps   int      `json:"open_steps"`
	Title       string   `json:"title,omitempty"`
	Steps       []Step   `json:"steps"`
	CostUSD     *float64 `json:"cost_usd,omitempty"`
}

type Step struct {
	ID         string `json:"id"`
	Kind       string `json:"step_kind,omitempty"`
	State      string `json:"state"`
	Asked      string `json:"asked,omitempty"`
	AnsweredAt string `json:"answered_at,omitempty"`
	Title      string `json:"title,omitempty"`
}

type Run struct {
	RunID        string   `json:"run_id"`
	MissionRef   string   `json:"mission_ref,omitempty"`
	Kind         string   `json:"kind,omitempty"`
	State        string   `json:"state"`
	Started      string   `json:"started,omitempty"`
	Ended        string   `json:"ended,omitempty"`
	Agent        string   `json:"agent,omitempty"`
	Model        string   `json:"model,omitempty"`
	CheckOutcome string   `json:"check_outcome,omitempty"`
	LandedSHA    string   `json:"landed_sha,omitempty"`
	CostUSD      *float64 `json:"cost_usd,omitempty"`
}

type Usage struct {
	Provider      string  `json:"provider"`
	WeeklyUsedPct float64 `json:"weekly_used_pct"`
}

// OmittedTitle identifies an omitted field without retaining its contents.
type OmittedTitle struct {
	MissionID, StepID string
}

// Project builds one project's board and a separate local-only omission list.
func Project(in Input, opts Options) (Board, []OmittedTitle, error) {
	if opts.RestrictedPaths {
		return Board{}, nil, errors.New("projects with restricted paths cannot be shared")
	}
	level := opts.Level
	if level == "" {
		level = Titles
	}
	if level != States && level != Titles && level != Refs {
		return Board{}, nil, errors.New("unknown board share level")
	}
	if opts.Now.IsZero() && len(in.Runs) != 0 {
		return Board{}, nil, errors.New("run projection requires an observation time")
	}

	spend := opts.MemberSpend
	if opts.ProjectSpend != nil {
		spend = *opts.ProjectSpend
	}
	var omitted []OmittedTitle
	title := func(text string, source OmittedTitle) string {
		if level == States || text == "" {
			return ""
		}
		// Scan before truncating so a credential crossing the limit is caught.
		if opts.Redact != nil {
			if clean, count := opts.Redact(text); count == 0 && clean == text {
				return capTitle(clean)
			}
		}
		omitted = append(omitted, source)
		return ""
	}

	board := Board{SchemaVersion: 1, Missions: make([]Mission, 0, len(in.Missions)), Runs: []Run{}}
	costs := make(map[string]float64)
	for _, input := range recentRuns(in.Runs, opts.Now) {
		run := Run{
			RunID: input.RunID, MissionRef: input.MissionRef, Kind: input.Kind,
			State: input.State, Started: utc(input.Started), Ended: utc(input.Ended),
			Agent: input.Agent, Model: input.Model, CheckOutcome: input.CheckOutcome,
		}
		if input.PrivacyMode == "standard" {
			if level == Refs && input.OnSharedRemote && fullCommitID(input.LandedSHA) {
				run.LandedSHA = strings.ToLower(input.LandedSHA)
			}
			if spend && input.CostUSD != nil && nonnegativeFinite(*input.CostUSD) {
				cost := *input.CostUSD
				run.CostUSD = &cost
				if input.MissionRef != "" {
					sum := costs[input.MissionRef] + cost
					if nonnegativeFinite(sum) {
						costs[input.MissionRef] = sum
					}
				}
			}
		}
		board.Runs = append(board.Runs, run)
	}
	for _, input := range in.Missions {
		mission := Mission{
			ID: input.ID, Status: input.Status, Stage: input.Stage, StageReason: input.StageReason,
			DoneBasis: input.DoneBasis, KnownBy: input.KnownBy, TasksDone: input.TasksDone,
			TasksTotal: input.TasksTotal, Title: title(input.Title, OmittedTitle{MissionID: input.ID}),
			Steps: make([]Step, 0, len(input.Steps)),
		}
		if cost, ok := costs[input.ID]; ok {
			mission.CostUSD = &cost
		}
		for _, inputStep := range input.Steps {
			if inputStep.State == "ask" && inputStep.AnsweredAt == "" {
				mission.OpenSteps++
			}
			mission.Steps = append(mission.Steps, Step{
				ID: inputStep.ID, Kind: inputStep.Kind, State: inputStep.State,
				Asked: inputStep.Asked, AnsweredAt: inputStep.AnsweredAt,
				Title: title(inputStep.Title, OmittedTitle{MissionID: input.ID, StepID: inputStep.ID}),
			})
		}
		sort.SliceStable(mission.Steps, func(i, j int) bool { return mission.Steps[i].ID < mission.Steps[j].ID })
		board.Missions = append(board.Missions, mission)
	}
	sort.SliceStable(board.Missions, func(i, j int) bool { return board.Missions[i].ID < board.Missions[j].ID })
	sort.SliceStable(omitted, func(i, j int) bool {
		if omitted[i].MissionID != omitted[j].MissionID {
			return omitted[i].MissionID < omitted[j].MissionID
		}
		return omitted[i].StepID < omitted[j].StepID
	})
	if spend {
		usage := make([]Usage, 0, len(in.Usage))
		for _, row := range in.Usage {
			if row.Provider != "" && nonnegativeFinite(row.WeeklyUsedPct) {
				usage = append(usage, row)
			}
		}
		sort.SliceStable(usage, func(i, j int) bool {
			if usage[i].Provider != usage[j].Provider {
				return usage[i].Provider < usage[j].Provider
			}
			return usage[i].WeeklyUsedPct < usage[j].WeeklyUsedPct
		})
		board.Usage = &usage
	}
	return board, omitted, nil
}

func capTitle(title string) string {
	count := 0
	for index := range title {
		if count == MaxTitleChars {
			return title[:index]
		}
		count++
	}
	return title
}

func runTime(run RunInput) time.Time {
	if !run.Ended.IsZero() {
		return run.Ended
	}
	return run.Started
}

func recentRuns(rows []RunInput, now time.Time) []RunInput {
	cutoff := now.Add(-MaxRunAge)
	visible := make([]RunInput, 0, len(rows))
	for _, row := range rows {
		if row.PrivacyMode != "standard" && row.PrivacyMode != "strict" {
			continue
		}
		if observed := runTime(row); !observed.IsZero() && !observed.Before(cutoff) {
			visible = append(visible, row)
		}
	}
	slices.SortStableFunc(visible, func(a, b RunInput) int {
		if cmp := runTime(b).Compare(runTime(a)); cmp != 0 {
			return cmp
		}
		return strings.Compare(a.RunID, b.RunID)
	})
	return visible[:min(len(visible), MaxRuns)]
}

func utc(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339Nano)
}

func fullCommitID(id string) bool {
	if len(id) != 40 && len(id) != 64 {
		return false
	}
	_, err := hex.DecodeString(id)
	return err == nil
}

func nonnegativeFinite(n float64) bool { return n >= 0 && !math.IsInf(n, 0) }

// Encode emits compact JSON using the board's ordered wire fields.
func Encode(board Board) ([]byte, error) { return json.Marshal(board) }
