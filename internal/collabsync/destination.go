package collabsync

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"sort"
	"strings"

	basestore "github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const DestinationDefaultsSchemaVersion = 1

// DestinationMode describes product intent without naming a provider. A
// linked tracker is a saved collaboration binding; selecting a mode never
// creates an issue, promotes a Mission, or infers a provider.
type DestinationMode string

const (
	DestinationLocalOnly       DestinationMode = "local_only"
	DestinationLocalAndTracker DestinationMode = "local_and_tracker"
	DestinationTrackerOnly     DestinationMode = "tracker_only"
)

type DestinationPlan struct {
	Mode                   DestinationMode `json:"mode"`
	SyncPosture            SyncPosture     `json:"sync_posture"`
	Authority              AuthorityMode   `json:"authority,omitempty"`
	PersistLocal           bool            `json:"persist_local"`
	RequiresBinding        bool            `json:"requires_binding"`
	RequiresOutboundReview bool            `json:"requires_outbound_review"`
	CreatesRemoteObject    bool            `json:"creates_remote_object"`
}

func PlanDestination(mode DestinationMode) (DestinationPlan, error) {
	switch mode {
	case DestinationLocalOnly:
		return DestinationPlan{Mode: mode, SyncPosture: SyncPostureLocalOnly, PersistLocal: true}, nil
	case DestinationLocalAndTracker:
		return DestinationPlan{Mode: mode, SyncPosture: SyncPostureBound, Authority: AuthorityLocalPrimary, PersistLocal: true, RequiresBinding: true, RequiresOutboundReview: true}, nil
	case DestinationTrackerOnly:
		return DestinationPlan{Mode: mode, SyncPosture: SyncPostureBound, Authority: AuthorityExternalPrimary, RequiresBinding: true, RequiresOutboundReview: true}, nil
	default:
		return DestinationPlan{}, fmt.Errorf("invalid comment destination %q", mode)
	}
}

func DestinationPlans() []DestinationPlan {
	plans := make([]DestinationPlan, 0, 3)
	for _, mode := range []DestinationMode{DestinationLocalOnly, DestinationLocalAndTracker, DestinationTrackerOnly} {
		plan, _ := PlanDestination(mode)
		plans = append(plans, plan)
	}
	return plans
}

type DestinationPreferenceSource string

const (
	DestinationSourceBuiltIn DestinationPreferenceSource = "built_in"
	DestinationSourceGlobal  DestinationPreferenceSource = "global"
	DestinationSourceProject DestinationPreferenceSource = "project"
)

type DestinationResolution struct {
	Project string                      `json:"project,omitempty"`
	Mode    DestinationMode             `json:"mode"`
	Source  DestinationPreferenceSource `json:"source"`
	Plan    DestinationPlan             `json:"plan"`
}

type DestinationDefaultsState struct {
	SchemaVersion int                        `json:"schema_version"`
	Global        DestinationMode            `json:"global,omitempty"`
	Projects      map[string]DestinationMode `json:"projects,omitempty"`
}

type DestinationDefaultsStore struct{ path string }

func DefaultDestinationDefaultsStore() *DestinationDefaultsStore {
	return NewDestinationDefaultsStore(support.Path("collaboration-destinations.json"))
}

func NewDestinationDefaultsStore(path string) *DestinationDefaultsStore {
	return &DestinationDefaultsStore{path: path}
}

func (s *DestinationDefaultsStore) Path() string { return s.path }

func emptyDestinationDefaults() DestinationDefaultsState {
	return DestinationDefaultsState{SchemaVersion: DestinationDefaultsSchemaVersion}
}

func (s *DestinationDefaultsStore) Load() (DestinationDefaultsState, LoadReport, error) {
	if strings.TrimSpace(s.path) == "" {
		return DestinationDefaultsState{}, LoadReport{}, errors.New("comment destination defaults path is required")
	}
	b, err := os.ReadFile(s.path)
	if errors.Is(err, fs.ErrNotExist) {
		return emptyDestinationDefaults(), LoadReport{Missing: true}, nil
	}
	if err != nil {
		return DestinationDefaultsState{}, LoadReport{}, fmt.Errorf("read comment destination defaults: %w", err)
	}
	var state DestinationDefaultsState
	if err := json.Unmarshal(b, &state); err != nil {
		return s.quarantine(err)
	}
	if state.SchemaVersion > DestinationDefaultsSchemaVersion {
		return state, LoadReport{}, nil
	}
	if err := validateDestinationDefaults(state); err != nil {
		return s.quarantine(err)
	}
	return state, LoadReport{}, nil
}

func (s *DestinationDefaultsStore) Resolve(project string) (DestinationResolution, LoadReport, error) {
	state, report, err := s.Load()
	if err != nil {
		return DestinationResolution{}, report, err
	}
	mode, source := DestinationLocalOnly, DestinationSourceBuiltIn
	if state.Global != "" {
		mode, source = state.Global, DestinationSourceGlobal
	}
	if project = strings.TrimSpace(project); project != "" {
		if projectMode, ok := state.Projects[project]; ok {
			mode, source = projectMode, DestinationSourceProject
		}
	}
	plan, err := PlanDestination(mode)
	if err != nil {
		return DestinationResolution{}, report, err
	}
	return DestinationResolution{Project: project, Mode: mode, Source: source, Plan: plan}, report, nil
}

func (s *DestinationDefaultsStore) SetGlobal(mode DestinationMode) error {
	return s.update(func(state *DestinationDefaultsState) { state.Global = mode })
}

func (s *DestinationDefaultsStore) ClearGlobal() error {
	return s.update(func(state *DestinationDefaultsState) { state.Global = "" })
}

func (s *DestinationDefaultsStore) SetProject(project string, mode DestinationMode) error {
	project = strings.TrimSpace(project)
	if project == "" {
		return errors.New("project is required for a project comment destination default")
	}
	return s.update(func(state *DestinationDefaultsState) {
		if state.Projects == nil {
			state.Projects = map[string]DestinationMode{}
		}
		state.Projects[project] = mode
	})
}

func (s *DestinationDefaultsStore) ClearProject(project string) error {
	project = strings.TrimSpace(project)
	if project == "" {
		return errors.New("project is required for a project comment destination default")
	}
	return s.update(func(state *DestinationDefaultsState) { delete(state.Projects, project) })
}

func (s *DestinationDefaultsStore) RenameProject(oldName, newName string) (bool, error) {
	oldName, newName = strings.TrimSpace(oldName), strings.TrimSpace(newName)
	if oldName == "" || newName == "" || oldName == newName {
		return false, nil
	}
	state, _, err := s.Load()
	if err != nil {
		return false, err
	}
	if _, ok := state.Projects[oldName]; !ok {
		return false, nil
	}
	changed := false
	err = s.update(func(state *DestinationDefaultsState) {
		mode, ok := state.Projects[oldName]
		if !ok {
			return
		}
		if state.Projects == nil {
			state.Projects = map[string]DestinationMode{}
		}
		state.Projects[newName] = mode
		delete(state.Projects, oldName)
		changed = true
	})
	return changed, err
}

func (s *DestinationDefaultsStore) update(change func(*DestinationDefaultsState)) error {
	release, err := basestore.Lock(s.path)
	if err != nil {
		return err
	}
	defer release()
	state, _, err := s.Load()
	if err != nil {
		return err
	}
	if state.SchemaVersion > DestinationDefaultsSchemaVersion {
		return fmt.Errorf("collaboration-destinations.json written by a newer commandem (v%d > v%d); refusing to rewrite (run `commandem update`)", state.SchemaVersion, DestinationDefaultsSchemaVersion)
	}
	change(&state)
	state.SchemaVersion = DestinationDefaultsSchemaVersion
	if err := validateDestinationDefaults(state); err != nil {
		return err
	}
	if len(state.Projects) == 0 {
		state.Projects = nil
	}
	b, err := json.MarshalIndent(state, "", "  ")
	if err != nil {
		return fmt.Errorf("encode comment destination defaults: %w", err)
	}
	return basestore.WriteAtomic(s.path, append(b, '\n'), 0o600)
}

func (s *DestinationDefaultsStore) quarantine(cause error) (DestinationDefaultsState, LoadReport, error) {
	path, err := basestore.QuarantineCorrupt(s.path)
	if err != nil {
		return DestinationDefaultsState{}, LoadReport{}, fmt.Errorf("invalid comment destination defaults (%v); quarantine: %w", cause, err)
	}
	return emptyDestinationDefaults(), LoadReport{QuarantinedPath: path, Cause: cause.Error()}, nil
}

func validateDestinationDefaults(state DestinationDefaultsState) error {
	if state.SchemaVersion != DestinationDefaultsSchemaVersion {
		return fmt.Errorf("unsupported comment destination defaults schema version %d", state.SchemaVersion)
	}
	if state.Global != "" {
		if _, err := PlanDestination(state.Global); err != nil {
			return err
		}
	}
	projects := make([]string, 0, len(state.Projects))
	for project := range state.Projects {
		projects = append(projects, project)
	}
	sort.Strings(projects)
	for _, project := range projects {
		if strings.TrimSpace(project) == "" {
			return errors.New("comment destination project key is empty")
		}
		if _, err := PlanDestination(state.Projects[project]); err != nil {
			return fmt.Errorf("project %q: %w", project, err)
		}
	}
	return nil
}
