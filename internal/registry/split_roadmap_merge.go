package registry

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/CommandemAI/commandem/internal/safegit"
	"github.com/CommandemAI/commandem/internal/store"
)

const SplitRoadmapMarker = ".commandem/roadmap/roadmap.toml"

type roadmapRecord = map[string]any

// MergeSplitRoadmapRecord merges one complete record, leaving substantive
// conflicts for the caller. Whole comments are identified by timestamp and text.
func MergeSplitRoadmapRecord(base, ours, theirs []byte) ([]byte, error) {
	var records [3]roadmapRecord
	for i, raw := range [][]byte{base, ours, theirs} {
		if _, err := toml.Decode(string(raw), &records[i]); err != nil {
			return nil, err
		}
	}
	merged, err := mergeRoadmapFields(records[0], records[1], records[2], true)
	if err != nil {
		return nil, err
	}
	var out bytes.Buffer
	if err := toml.NewEncoder(&out).Encode(merged); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

func mergeRoadmapFields(base, ours, theirs roadmapRecord, collections bool) (roadmapRecord, error) {
	keys := make(map[string]bool)
	for _, record := range []roadmapRecord{base, ours, theirs} {
		for key := range record {
			keys[key] = true
		}
	}
	var names []string
	for key := range keys {
		names = append(names, key)
	}
	sort.Strings(names)
	out := make(roadmapRecord)
	var failures []error
	for _, key := range names {
		b, o, t := base[key], ours[key], theirs[key]
		var value any
		var err error
		switch {
		case reflect.DeepEqual(o, t), reflect.DeepEqual(t, b):
			value = o
		case reflect.DeepEqual(o, b):
			value = t
		case collections && (key == "comment" || key == "task"):
			value, err = mergeRoadmapCollection(key, b, o, t)
		default:
			err = errors.New("both sides changed the field")
		}
		if err != nil {
			failures = append(failures, fmt.Errorf("%s: %w", key, err))
		} else if value != nil {
			out[key] = value
		}
	}
	return out, errors.Join(failures...)
}

func mergeRoadmapCollection(kind string, inputs ...any) ([]roadmapRecord, error) {
	var ordered []string
	seen := make(map[string]bool)
	var sets [3]map[string]roadmapRecord
	for i, input := range inputs {
		rows, ok := input.([]map[string]any)
		if input != nil && !ok {
			return nil, fmt.Errorf("expected %s tables", kind)
		}
		sets[i] = make(map[string]roadmapRecord)
		for _, row := range rows {
			var key string
			if kind == "comment" {
				key = fmt.Sprintf("%q/%q", fmt.Sprint(row["at"]), fmt.Sprint(row["text"]))
			} else if id, ok := row["id"].(string); ok && validRoadmapID(id, "t-") {
				key = id
			} else {
				return nil, errors.New("task needs a durable ID")
			}
			if _, duplicate := sets[i][key]; duplicate && kind == "task" {
				return nil, fmt.Errorf("duplicate task %s", key)
			}
			sets[i][key] = row
			if !seen[key] {
				ordered, seen[key] = append(ordered, key), true
			}
		}
	}
	var out []roadmapRecord
	for _, key := range ordered {
		b, o, t := sets[0][key], sets[1][key], sets[2][key]
		var row roadmapRecord
		switch {
		case reflect.DeepEqual(o, t), reflect.DeepEqual(t, b):
			row = o
		case reflect.DeepEqual(o, b):
			row = t
		case o != nil && t != nil && b != nil:
			var err error
			row, err = mergeRoadmapFields(b, o, t, false)
			if err != nil {
				return nil, fmt.Errorf("%s: %w", key, err)
			}
		default:
			return nil, fmt.Errorf("%s was changed incompatibly", key)
		}
		if row != nil {
			out = append(out, row)
		}
	}
	return out, nil
}

// ResolveSplitRoadmapConflicts reads Git's three index stages. Only ordinary
// split row blobs with all three stages present are eligible for resolution.
func ResolveSplitRoadmapConflicts(repo string) (int, error) {
	unlock, err := LockRoadmap(repo)
	if err != nil {
		return 0, err
	}
	defer unlock()
	raw, err := safegit.Command(nil, repo, "ls-files", "-u", "-z", "--", ".commandem/roadmap").Output()
	if err != nil {
		return 0, err
	}
	stages := make(map[string]map[string]string)
	for _, entry := range strings.Split(string(raw), "\x00") {
		header, path, ok := strings.Cut(entry, "\t")
		if !ok {
			continue
		}
		fields := strings.Fields(header)
		if len(fields) != 3 || fields[0] != "100644" || !splitConflictRow(path) {
			return 0, fmt.Errorf("resolve %s by hand: expected an ordinary Mission or Campaign record", path)
		}
		if stages[path] == nil {
			stages[path] = make(map[string]string)
		}
		stages[path][fields[2]] = fields[1]
	}
	planned := make(map[string][]byte)
	for path, versions := range stages {
		var content [3][]byte
		for i, stage := range []string{"1", "2", "3"} {
			oid, ok := versions[stage]
			if !ok {
				return 0, fmt.Errorf("resolve %s by hand: creation/deletion conflict", path)
			}
			content[i], err = safegit.Command(nil, repo, "cat-file", "blob", oid).Output()
			if err != nil {
				return 0, fmt.Errorf("read %s stage %s: %w", path, stage, err)
			}
		}
		data, err := MergeSplitRoadmapRecord(content[0], content[1], content[2])
		if err != nil {
			return 0, fmt.Errorf("resolve %s by hand: %w", path, err)
		}
		planned[path] = data
	}
	var paths []string
	for path, data := range planned {
		full := filepath.Join(repo, filepath.FromSlash(path))
		info, err := os.Lstat(full)
		if err != nil || !info.Mode().IsRegular() {
			return 0, fmt.Errorf("resolve %s: working file is unavailable or not regular", path)
		}
		if err := store.WriteAtomic(full, data, info.Mode().Perm()); err != nil {
			return 0, err
		}
		paths = append(paths, path)
	}
	if len(paths) == 0 {
		return 0, nil
	}
	if err := safegit.Command(nil, repo, append([]string{"add", "--"}, paths...)...).Run(); err != nil {
		return 0, err
	}
	return len(paths), nil
}

func splitConflictRow(path string) bool {
	dir, name := filepath.ToSlash(filepath.Dir(path)), filepath.Base(path)
	if !strings.HasSuffix(name, ".toml") {
		return false
	}
	id := strings.TrimSuffix(name, ".toml")
	return dir == ".commandem/roadmap/missions" && validRoadmapID(id, "m-") ||
		dir == ".commandem/roadmap/campaigns" && validRoadmapID(id, "c-")
}
