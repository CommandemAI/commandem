package registry

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"
	"github.com/CommandemAI/commandem/internal/gitbin"
	"github.com/CommandemAI/commandem/internal/safegit"
	"github.com/CommandemAI/commandem/internal/store"
)

// PortSplitRoadmap prepares a merge in a clean linked workbench. The owner can
// inspect and commit it with ordinary hooks. All policy and roadmap decisions
// are planned from committed blobs before Git touches the workbench.
func PortSplitRoadmap(repo, onto string) error {
	git := func(args ...string) ([]byte, error) {
		return safegit.Command(nil, repo, args...).Output()
	}
	ref, err := git("rev-parse", "--verify", "--end-of-options", onto+"^{commit}")
	if err != nil {
		return fmt.Errorf("resolve port target %q: %w", onto, err)
	}
	target := strings.TrimSpace(string(ref))
	common, err := git("rev-parse", "--git-common-dir")
	if err != nil {
		return err
	}
	private, err := git("rev-parse", "--git-dir")
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(common)) == strings.TrimSpace(string(private)) {
		return errors.New("roadmap port requires a linked workbench")
	}
	unlock, err := LockRoadmap(repo)
	if err != nil {
		return err
	}
	defer unlock()
	status, err := git("status", "--porcelain")
	if err != nil || len(status) != 0 {
		return errors.New("roadmap port requires a clean workbench with its edits committed")
	}
	if _, err := git("rev-parse", "--verify", "MERGE_HEAD"); err == nil {
		return errors.New("finish the existing merge before porting")
	}
	baseRaw, err := git("merge-base", "HEAD", target)
	if err != nil {
		return err
	}
	base := strings.TrimSpace(string(baseRaw))
	var manifests [3][]byte
	for i, rev := range []string{base, "HEAD", target} {
		manifests[i], err = git("show", rev+":"+ManifestName)
		if err != nil {
			return fmt.Errorf("read manifest at %s: %w", rev, err)
		}
	}
	marker, err := git("show", target+":"+SplitRoadmapMarker)
	if err != nil || ManifestSchemaVersion(manifests[2]) != 2 {
		return errors.New("port target must have a committed split roadmap")
	}
	if ManifestSchemaVersion(manifests[0]) != 1 || ManifestSchemaVersion(manifests[1]) != 1 {
		return errors.New("roadmap port requires an inline-layout branch and merge base")
	}
	stage, err := os.MkdirTemp("", "commandem-roadmap-port-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(stage)
	manifest, err := mergePortManifest(stage, manifests)
	if err != nil {
		return err
	}
	rawNames, err := git("ls-tree", "-r", "--name-only", "-z", target, "--", ".commandem/roadmap")
	if err != nil {
		return err
	}
	mainRows := make(map[string][]byte)
	for _, path := range strings.Split(string(rawNames), "\x00") {
		if !splitConflictRow(path) {
			continue
		}
		mainRows[path], err = git("show", target+":"+path)
		if err != nil {
			return err
		}
	}
	changes, err := planPortRows(manifests[0], manifests[1], mainRows)
	if err != nil {
		return err
	}
	if err := store.WriteAtomic(ManifestPath(stage), manifest, 0644); err != nil {
		return err
	}
	if err := store.WriteAtomic(filepath.Join(stage, SplitRoadmapMarker), marker, 0644); err != nil {
		return err
	}
	for path, data := range mainRows {
		if changed, ok := changes[path]; ok {
			if changed == nil {
				continue
			}
			data = changed
		}
		if err := store.WriteAtomic(filepath.Join(stage, path), data, 0644); err != nil {
			return err
		}
	}
	for path, data := range changes {
		if _, exists := mainRows[path]; !exists && data != nil {
			if err := store.WriteAtomic(filepath.Join(stage, path), data, 0644); err != nil {
				return err
			}
		}
	}
	cfg, err := LoadManifest(stage)
	if err != nil || cfg.RoadmapErr != nil {
		return fmt.Errorf("validate port plan: %w", errors.Join(err, cfg.RoadmapErr))
	}

	merge := safegit.Command(nil, repo, "merge", "--no-commit", "--no-ff", "--no-overwrite-ignore", target)
	output, mergeErr := merge.CombinedOutput()
	if _, err := git("rev-parse", "--verify", "MERGE_HEAD"); err != nil {
		return fmt.Errorf("could not open port merge: %v: %s", mergeErr, strings.TrimSpace(string(output)))
	}
	abort := func(cause error) error {
		_, abortErr := git("merge", "--abort")
		return errors.Join(cause, abortErr)
	}
	conflicts, err := git("diff", "--name-only", "--diff-filter=U", "-z")
	if err != nil {
		return abort(err)
	}
	for _, path := range strings.Split(string(conflicts), "\x00") {
		if path != "" && path != ManifestName {
			return abort(fmt.Errorf("non-roadmap path %s conflicts; port merge aborted", path))
		}
	}
	if err := store.WriteAtomic(ManifestPath(repo), manifest, 0644); err != nil {
		return abort(err)
	}
	if _, err := git("add", "--", ManifestName); err != nil {
		return abort(err)
	}
	for path, next := range changes {
		if next == nil {
			if _, err := git("rm", "--", path); err != nil {
				return abort(err)
			}
			continue
		}
		if err := store.WriteAtomic(filepath.Join(repo, path), next, 0644); err != nil {
			return abort(err)
		}
		if _, err := git("add", "--", path); err != nil {
			return abort(err)
		}
	}
	return nil
}

func mergePortManifest(stage string, manifests [3][]byte) ([]byte, error) {
	var paths [3]string
	for i, raw := range manifests {
		body := stripStrayRoadmapArrays(stripManagedBlock(string(raw)))
		stripped, err := layoutManifest(raw, body, 2)
		if err != nil {
			return nil, err
		}
		paths[i] = filepath.Join(stage, fmt.Sprintf("manifest-%d.toml", i))
		if err := os.WriteFile(paths[i], stripped, 0600); err != nil {
			return nil, err
		}
	}
	git, err := gitbin.Path()
	if err != nil {
		return nil, err
	}
	data, err := exec.Command(git, "merge-file", "-p", paths[1], paths[0], paths[2]).Output()
	if err != nil {
		return nil, errors.New("non-roadmap manifest fields conflict; workbench left untouched")
	}
	return data, nil
}

func inlinePortRows(raw []byte) (map[string]roadmapRecord, []string, error) {
	var doc roadmapRecord
	if _, err := toml.Decode(string(raw), &doc); err != nil {
		return nil, nil, err
	}
	out := make(map[string]roadmapRecord)
	var paths []string
	for _, kind := range []string{"mission", "campaign"} {
		rows, _ := doc[kind].([]map[string]any)
		for _, row := range rows {
			id, _ := row["id"].(string)
			path := ".commandem/roadmap/" + kind + "s/" + id + ".toml"
			if !splitConflictRow(path) || out[path] != nil {
				return nil, nil, fmt.Errorf("invalid or repeated %s ID %q", kind, id)
			}
			out[path], paths = row, append(paths, path)
		}
	}
	return out, paths, nil
}

func planPortRows(base, lane []byte, mainRows map[string][]byte) (map[string][]byte, error) {
	before, beforePaths, err := inlinePortRows(base)
	if err != nil {
		return nil, err
	}
	after, paths, err := inlinePortRows(lane)
	if err != nil {
		return nil, err
	}
	for _, path := range beforePaths {
		if after[path] == nil {
			paths = append(paths, path)
		}
	}
	main := make(map[string]roadmapRecord)
	maxOrder := make(map[string]int64)
	for path, data := range mainRows {
		var entry roadmapRecord
		if _, err := toml.Decode(string(data), &entry); err != nil {
			return nil, fmt.Errorf("read port target %s: %w", path, err)
		}
		order, _ := entry["order"].(int64)
		dir := filepath.Dir(path)
		maxOrder[dir] = max(maxOrder[dir], order)
		main[path] = entry
	}
	out := make(map[string][]byte)
	for _, path := range paths {
		b, l, m := before[path], after[path], main[path]
		if reflect.DeepEqual(b, l) {
			continue
		}
		if m == nil && b != nil {
			if l == nil {
				continue
			}
			return nil, fmt.Errorf("cannot attach a port conflict comment to a row deleted on trunk: %s", path)
		}
		merged, err := portRow(b, l, m)
		if err != nil {
			return nil, fmt.Errorf("port %s: %w", path, err)
		}
		if merged == nil {
			out[path] = nil
			continue
		}
		if m == nil {
			dir := filepath.Dir(path)
			maxOrder[dir] += splitOrderStep
			merged["order"] = maxOrder[dir]
			merged["schema"] = int64(splitRoadmapSchema)
		}
		var buf bytes.Buffer
		if err := toml.NewEncoder(&buf).Encode(merged); err != nil {
			return nil, err
		}
		out[path] = buf.Bytes()
	}
	return out, nil
}

func portRow(base, lane, trunk roadmapRecord) (roadmapRecord, error) {
	if trunk == nil {
		return lane, nil
	}
	current := make(roadmapRecord)
	for key, value := range trunk {
		if key != "schema" && key != "order" {
			current[key] = value
		}
	}
	if lane == nil && reflect.DeepEqual(base, current) {
		return nil, nil
	}
	out, _ := mergeRoadmapFields(base, current, lane, true)
	var notes []string
	if lane == nil {
		out = current
		notes = append(notes, "The old workbench removed this row. Trunk retained it.")
	} else {
		keys := make(map[string]bool)
		for _, row := range []roadmapRecord{base, current, lane} {
			for key := range row {
				keys[key] = true
			}
		}
		for key := range keys {
			// Missing output on a genuinely conflicting key is the signal
			// returned by mergeRoadmapFields.
			if _, ok := out[key]; ok || reflect.DeepEqual(current[key], lane[key]) ||
				reflect.DeepEqual(base[key], current[key]) || reflect.DeepEqual(base[key], lane[key]) {
				continue
			}
			if v := current[key]; v != nil {
				out[key] = v
			}
			notes = append(notes, fmt.Sprintf("Port kept trunk's %s. Workbench value: %v", key, lane[key]))
		}
	}
	sort.Strings(notes)
	comments, _ := out["comment"].([]map[string]any)
	for _, note := range notes {
		comments = append(append([]map[string]any(nil), comments...), roadmapRecord{"at": time.Now().UTC().Format(time.RFC3339), "text": note})
	}
	if len(notes) > 0 {
		out["comment"] = comments
	}
	out["schema"], out["order"] = trunk["schema"], trunk["order"]
	return out, nil
}
