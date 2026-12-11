package registry

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/CommandemAI/commandem/internal/store"
)

// RoadmapLayoutResult describes a dry run or an applied layout change.
type RoadmapLayoutResult struct {
	Missions  int  `json:"missions"`
	Campaigns int  `json:"campaigns"`
	Changed   bool `json:"changed"`
	Applied   bool `json:"applied"`
}

// ChangeRoadmapLayout migrates or reverses migration. A preview reads and
// validates inputs only. Apply holds the same lock as ordinary roadmap edits.
func ChangeRoadmapLayout(repo string, split, apply bool) (RoadmapLayoutResult, error) {
	var result RoadmapLayoutResult
	if apply {
		unlock, err := LockRoadmap(repo)
		if err != nil {
			return result, err
		}
		defer unlock()
	}
	if RoadmapStoreActive(repo) {
		return result, errors.New("the roadmap lives in the configured roadmap store; layout changes apply to the in-tree copy (unset " + RoadmapStoreEnv + " and the roadmap_store pref first)")
	}
	manifest := ManifestPath(repo)
	raw, err := os.ReadFile(manifest)
	if err != nil {
		return result, err
	}
	if err := checkManifestWritable(manifest, raw); err != nil {
		return result, err
	}
	cfg, err := LoadManifest(repo)
	if err != nil {
		return result, err
	}
	if cfg.RoadmapErr != nil {
		return result, cfg.RoadmapErr
	}
	road := cfg.RoadmapValue()
	result.Missions, result.Campaigns = len(road.Missions), len(road.Campaigns)
	schema := ManifestSchemaVersion(raw)
	root := splitRoadmapRoot(repo)
	_, markerErr := os.Stat(filepath.Join(root, "roadmap.toml"))
	isSplit := markerErr == nil
	if markerErr != nil && !errors.Is(markerErr, os.ErrNotExist) {
		return result, markerErr
	}
	stripped := stripStrayRoadmapArrays(stripManagedBlock(string(raw)))
	if isSplit && (schema != 2 || stripped != string(raw)) || !isSplit && schema != 1 {
		return result, errors.New("roadmap marker, manifest schema, or inline tables disagree")
	}
	if isSplit == split {
		return result, nil
	}
	result.Changed = true

	var replacement []byte
	if split {
		if _, err := os.Lstat(root); !errors.Is(err, os.ErrNotExist) {
			return result, errors.New("split roadmap destination already exists")
		}
		for _, m := range road.Missions {
			if !validRoadmapID(m.Id, "m-") {
				return result, fmt.Errorf("Mission %q needs a durable ID before migration", m.Title)
			}
		}
		for _, c := range road.Campaigns {
			if !validRoadmapID(c.Id, "c-") {
				return result, fmt.Errorf("Campaign %q needs a durable ID before migration", c.Title)
			}
		}
		replacement, err = layoutManifest(raw, stripped, 2)
	} else {
		if err := checkSplitRemoval(root); err != nil {
			return result, err
		}

		extras := make(map[string][]string)
		for _, m := range road.Missions {
			data, err := os.ReadFile(filepath.Join(root, "missions", m.Id+".toml"))
			if err != nil {
				return result, err
			}
			// Reuse the inline extractor. Schema and order are layout metadata.
			for _, line := range extractMissionExtraLines(append([]byte("[[mission]]\n"), data...))[m.Id] {
				key, _, _ := strings.Cut(strings.TrimSpace(line), "=")
				if key = strings.TrimSpace(key); key != "schema" && key != "order" {
					extras[m.Id] = append(extras[m.Id], line)
				}
			}
		}
		inline, renderErr := renderInlineRoadmap(raw, road, extras)
		if renderErr != nil {
			return result, renderErr
		}
		replacement, err = layoutManifest(raw, string(inline), 1)
	}
	if err != nil || !apply {
		return result, err
	}

	staging, err := os.MkdirTemp(repo, ".roadmap-layout-")
	if err != nil {
		return result, err
	}
	defer os.RemoveAll(staging)
	if err := store.WriteAtomic(ManifestPath(staging), replacement, 0644); err != nil {
		return result, err
	}
	stageRoot := splitRoadmapRoot(staging)
	if split {
		if err := writeSplitRoadmapAt(stageRoot, Roadmap{}, road, extractMissionExtraLines(raw)); err != nil {
			return result, err
		}
		if err := store.WriteAtomic(filepath.Join(stageRoot, "roadmap.toml"), []byte("schema = 1\nlayout = \"split-v1\"\n"), 0644); err != nil {
			return result, err
		}
	}
	got, err := LoadManifest(staging)
	if err != nil || got.RoadmapErr != nil || !reflect.DeepEqual(road, got.RoadmapValue()) {
		return result, fmt.Errorf("roadmap migration round trip differs: %v", errors.Join(err, got.RoadmapErr))
	}
	if split {
		if err := os.MkdirAll(filepath.Dir(root), 0755); err != nil {
			return result, err
		}
		if err := os.Rename(stageRoot, root); err != nil {
			return result, err
		}
		if err := store.WriteAtomic(manifest, replacement, 0644); err != nil {
			return result, errors.Join(err, os.Rename(root, stageRoot))
		}
	} else {
		if err := store.WriteAtomic(manifest, replacement, 0644); err != nil {
			return result, err
		}
		if err := os.Rename(root, filepath.Join(staging, "previous-roadmap")); err != nil {
			return result, errors.Join(err, store.WriteAtomic(manifest, raw, 0644))
		}
	}
	result.Applied = true
	return result, nil
}

// Only remove layout files the loader owned. Keep any unrelated files intact.
func checkSplitRemoval(root string) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		switch rel {
		case ".", "missions", "campaigns":
			if entry.IsDir() {
				return nil
			}
		case "roadmap.toml":
			if entry.Type().IsRegular() {
				return nil
			}
		default:
			parent := filepath.Dir(rel)
			if entry.Type().IsRegular() && (parent == "missions" || parent == "campaigns") && filepath.Ext(rel) == ".toml" {
				return nil
			}
		}
		return fmt.Errorf("split roadmap contains an unexpected entry: %s", path)
	})
}

// Preserve the rest of the manifest semantically and leave its bytes alone
// except for the existing schema line and managed roadmap tables.
func layoutManifest(before []byte, text string, schema int) ([]byte, error) {
	lines := strings.Split(text, "\n")
	found := false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "[") {
			break
		}
		key, _, ok := strings.Cut(trimmed, "=")
		if ok && strings.TrimSpace(key) == "manifest_schema" {
			lines[i] = fmt.Sprintf("manifest_schema = %d", schema)
			found = true
			break
		}
	}
	if !found {
		lines = append([]string{fmt.Sprintf("manifest_schema = %d", schema)}, lines...)
	}
	after := strings.Join(lines, "\n")
	var oldValues, newValues map[string]any
	if _, err := toml.Decode(string(before), &oldValues); err != nil {
		return nil, err
	}
	if _, err := toml.Decode(after, &newValues); err != nil {
		return nil, err
	}
	for _, key := range []string{"manifest_schema", "mission", "campaign", "phase", "milestone"} {
		delete(oldValues, key)
		delete(newValues, key)
	}
	if !reflect.DeepEqual(oldValues, newValues) {
		return nil, errors.New("roadmap layout change would change unrelated manifest data")
	}
	return []byte(after), nil
}
