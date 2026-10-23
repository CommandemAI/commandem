package main

import (
	"bytes"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/BurntSushi/toml"
	core "github.com/CommandemAI/commandem/internal/matrixtraining"
	"github.com/CommandemAI/commandem/internal/matrixtraining/participation"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

const (
	matrixLearningMaxProjects         = 10000
	matrixLearningMaxRequiredProjects = 34
	matrixLearningMaxSettingsBytes    = 1 << 20
	matrixLearningMaxManifestBytes    = 8 << 20
	matrixLearningMaxInputBytes       = 64 << 20
	matrixLearningMaxGroups           = 256
	matrixLearningMaxGroupBytes       = 64 << 10
)

type matrixLearningParticipationError struct{ Cause string }

func (e *matrixLearningParticipationError) Error() string {
	return "matrix learning participation unavailable: " + e.Cause
}
func matrixLearningParticipationRefused(cause string) error {
	return &matrixLearningParticipationError{Cause: cause}
}

type matrixLearningGlobalConfig struct {
	Matrix struct {
		Include []string `toml:"include,omitempty"`
		Exclude []string `toml:"exclude,omitempty"`
	} `toml:"matrix"`
}
type matrixLearningProjectConfig struct {
	Matrix struct {
		Participate *bool `toml:"participate,omitempty"`
	} `toml:"matrix"`
}

// matrixLearningParticipation is a read-only recorder-admission adapter. It does
// not change Matrix's existing default participation policy: this NEW recorder
// additionally requires literal authoritative per-project participate=true.
// Callers must apply their retention gate BEFORE calling, as reads occur here.
// Only required projects' manifests are read. The returned map contains exactly
// required names, never an assertion that unread projects opted into recording.
func matrixLearningParticipation(configs []registry.ProjectConfig, requiredProjects []string) (string, map[string]bool, error) {
	refuse := func(cause string) (string, map[string]bool, error) {
		return "", nil, matrixLearningParticipationRefused(cause)
	}
	if runtime.GOOS != "darwin" && runtime.GOOS != "linux" {
		return refuse("unsupported_platform")
	}
	if len(configs) == 0 || len(configs) > matrixLearningMaxProjects || len(requiredProjects) == 0 || len(requiredProjects) > matrixLearningMaxRequiredProjects {
		return refuse("inventory_bound")
	}
	byName := map[string]registry.ProjectConfig{}
	folded := map[string]bool{}
	for _, cfg := range configs {
		if !matrixLearningIdentity(cfg.Name) || folded[strings.ToLower(cfg.Name)] || len(cfg.Tags) > 128 {
			return refuse("ambiguous_inventory")
		}
		for _, tag := range cfg.Tags {
			if !matrixLearningIdentity(tag) {
				return refuse("invalid_inventory")
			}
		}
		folded[strings.ToLower(cfg.Name)] = true
		byName[cfg.Name] = cfg
	}
	required := map[string]bool{}
	for _, name := range requiredProjects {
		if !matrixLearningIdentity(name) || required[name] {
			return refuse("invalid_required_projects")
		}
		if _, ok := byName[name]; !ok {
			return refuse("unknown_required_project")
		}
		required[name] = true
	}
	remaining := matrixLearningMaxInputBytes
	read := func(path string, limit int, optional bool) ([]byte, error) {
		if path == "" {
			return nil, matrixLearningParticipationRefused("state_unavailable")
		}
		if limit > remaining {
			limit = remaining
		}
		if limit <= 0 {
			return nil, matrixLearningParticipationRefused("input_bound")
		}
		// Existing platform-specific helper opens final files NOFOLLOW and
		// NONBLOCK, then fstats the same descriptor before bounded allocation.
		// No parent-path containment/authenticity or mutation guarantee implied.
		raw, err := readClisCapabilityFile(path, limit)
		if optional && errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, matrixLearningParticipationRefused("input_unavailable")
		}
		remaining -= len(raw)
		return raw, nil
	}
	settings, err := read(support.InspectionPath("settings.toml"), matrixLearningMaxSettingsBytes, true)
	if err != nil {
		return "", nil, err
	}
	var global matrixLearningGlobalConfig
	md, err := toml.Decode(string(settings), &global)
	if err != nil || matrixLearningUnknownMatrix(md) {
		return refuse("invalid_global_matrix")
	}
	if len(global.Matrix.Include)+len(global.Matrix.Exclude) > 256 {
		return refuse("selector_bound")
	}
	// Parse all selectors through the existing closed resolver below. Read the
	// static group registry only when a global group selector actually needs it.
	needsGroups := false
	for _, selector := range append(append([]string{}, global.Matrix.Include...), global.Matrix.Exclude...) {
		if _, literalProject := byName[selector]; !literalProject && strings.HasPrefix(selector, "group:") {
			needsGroups = true
		}
	}
	groupByProject := map[string]string{}
	groupEvidence := []matrixLearningStaticGroup{}
	if needsGroups {
		groups, groupErr := matrixLearningReadGroups(support.InspectionPath("groups"), byName, read)
		if groupErr != nil {
			return "", nil, groupErr
		}
		groupEvidence = groups
		selectedGroups := map[string]bool{}
		for _, selector := range append(append([]string{}, global.Matrix.Include...), global.Matrix.Exclude...) {
			if _, literalProject := byName[selector]; !literalProject && strings.HasPrefix(selector, "group:") {
				selectedGroups[strings.ToLower(strings.TrimPrefix(selector, "group:"))] = true
			}
		}
		for _, g := range groups {
			if g.Filter != "" {
				if selectedGroups[strings.ToLower(g.Name)] {
					return refuse("smart_group_selector")
				}
				continue
			}
			for _, member := range g.Members {
				if _, duplicate := groupByProject[member]; duplicate {
					return refuse("ambiguous_group_membership")
				}
				groupByProject[member] = g.Name
			}
		}
	}
	var settingsCopy bytes.Buffer
	if err := toml.NewEncoder(&settingsCopy).Encode(global); err != nil {
		return refuse("invalid_global_matrix")
	}
	snapshot := participation.Snapshot{SettingsTOML: settingsCopy.String()}
	requiredRoots := map[string]string{}
	names := make([]string, 0, len(configs))
	for name := range byName {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		cfg := byName[name]
		tags := append([]string{}, cfg.Tags...)
		sort.Strings(tags)
		project := participation.Project{Name: name, Tags: tags, Group: groupByProject[name]}
		if required[name] {
			root := support.ExpandHome(cfg.WorkingDir)
			if !filepath.IsAbs(root) {
				return refuse("invalid_project_root")
			}
			requiredRoots[name] = filepath.Clean(root)
			raw, readErr := read(filepath.Join(root, registry.ManifestName), matrixLearningMaxManifestBytes, false)
			if readErr != nil {
				return "", nil, readErr
			}
			var parsed matrixLearningProjectConfig
			md, decodeErr := toml.Decode(string(raw), &parsed)
			if decodeErr != nil || matrixLearningUnknownMatrix(md) {
				return refuse("invalid_project_matrix")
			}
			if parsed.Matrix.Participate == nil || !*parsed.Matrix.Participate {
				return refuse("recorder_not_explicitly_enabled")
			}
			var copied bytes.Buffer
			if err := toml.NewEncoder(&copied).Encode(parsed); err != nil {
				return refuse("invalid_project_matrix")
			}
			project.ManifestTOML = copied.String()
		}
		snapshot.Projects = append(snapshot.Projects, project)
	}
	resolved, err := participation.Resolve(snapshot)
	if err != nil {
		return refuse("selector_resolution_refused")
	}
	included := map[string]bool{}
	sortedRequired := make([]string, 0, len(required))
	for name := range required {
		if !resolved.Participation[name] {
			return refuse("project_excluded")
		}
		included[name] = true
		sortedRequired = append(sortedRequired, name)
	}
	sort.Strings(sortedRequired)
	hash, err := core.Digest(struct {
		Contract      string                      `json:"contract"`
		Resolution    participation.Resolution    `json:"resolution"`
		Required      []string                    `json:"required"`
		Groups        []matrixLearningStaticGroup `json:"static_groups"`
		RequiredRoots map[string]string           `json:"authoritative_roots"`
	}{"recorder-explicit-project-opt-in-v1", resolved, sortedRequired, groupEvidence, requiredRoots})
	if err != nil {
		return refuse("invalid_frozen_resolution")
	}
	return hash, included, nil
}

func matrixLearningIdentity(s string) bool {
	return s != "" && len(s) <= 256 && s == strings.TrimSpace(s) && utf8.ValidString(s) && !strings.ContainsFunc(s, unicode.IsControl)
}
func matrixLearningUnknownMatrix(md toml.MetaData) bool {
	for _, key := range md.Undecoded() {
		if len(key) > 0 && key[0] == "matrix" {
			return true
		}
	}
	return false
}

type matrixLearningStaticGroup struct {
	Name    string   `toml:"name" json:"name"`
	Members []string `toml:"members" json:"members"`
	Filter  string   `toml:"filter" json:"filter,omitempty"`
}

func matrixLearningReadGroups(dir string, projects map[string]registry.ProjectConfig, read func(string, int, bool) ([]byte, error)) ([]matrixLearningStaticGroup, error) {
	fail := func(c string) ([]matrixLearningStaticGroup, error) { return nil, matrixLearningParticipationRefused(c) }
	if dir == "" {
		return fail("state_unavailable")
	}
	before, err := os.Lstat(dir)
	if errors.Is(err, os.ErrNotExist) {
		return []matrixLearningStaticGroup{}, nil
	}
	if err != nil || !before.IsDir() || before.Mode()&os.ModeSymlink != 0 {
		return fail("group_registry_unavailable")
	}
	// OpenRoot uses directory-descriptor admission, so a swapped FIFO cannot
	// block this directory open. Check identity before using the bounded list.
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fail("group_registry_unavailable")
	}
	defer root.Close()
	after, err := root.Stat(".")
	if err != nil || !os.SameFile(before, after) {
		return fail("group_registry_changed")
	}
	file, err := root.Open(".")
	if err != nil {
		return fail("group_registry_unavailable")
	}
	defer file.Close()
	entries, err := file.ReadDir(matrixLearningMaxGroups + 1)
	if err != nil && err != io.EOF {
		return fail("group_registry_unavailable")
	}
	if len(entries) > matrixLearningMaxGroups {
		return fail("group_registry_bound")
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	groups := []matrixLearningStaticGroup{}
	seen := map[string]bool{}
	for _, entry := range entries {
		if filepath.Ext(entry.Name()) != ".toml" {
			continue
		}
		raw, err := read(filepath.Join(dir, entry.Name()), matrixLearningMaxGroupBytes, false)
		if err != nil {
			return nil, err
		}
		var parsed struct {
			Name          string   `toml:"name"`
			Members       []string `toml:"members"`
			Filter        string   `toml:"filter"`
			Emoji         string   `toml:"emoji"`
			Description   string   `toml:"description"`
			RoadmapSource string   `toml:"roadmap_source"`
		}
		md, err := toml.Decode(string(raw), &parsed)
		if err != nil || len(md.Undecoded()) > 0 || !matrixLearningIdentity(parsed.Name) || seen[strings.ToLower(parsed.Name)] || len(parsed.Members) > matrixLearningMaxProjects {
			return fail("invalid_group_registry")
		}
		seen[strings.ToLower(parsed.Name)] = true
		members := append([]string{}, parsed.Members...)
		sort.Strings(members)
		for i, name := range members {
			if _, exists := projects[name]; !exists || i > 0 && members[i-1] == name {
				return fail("invalid_group_membership")
			}
		}
		groups = append(groups, matrixLearningStaticGroup{Name: parsed.Name, Members: members, Filter: parsed.Filter})
	}
	sort.Slice(groups, func(i, j int) bool { return groups[i].Name < groups[j].Name })
	return groups, nil
}
