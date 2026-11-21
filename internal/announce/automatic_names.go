package announce

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/CommandemAI/commandem/internal/support"
	"sort"
	"strings"
	"time"
)

// mutateNameDirectory shares SetName's lock and bounded, atomic storage.
func mutateNameDirectory(change func([]NameBinding) ([]NameBinding, NameBinding, error)) (NameBinding, error) {
	path := support.Path("announce_names.json")
	if path == "" {
		return NameBinding{}, errors.New("announce: support directory unavailable")
	}
	release, err := namedLock(path + ".lck")
	if err != nil {
		return NameBinding{}, err
	}
	defer release()
	bindings, err := readNames(path)
	if err != nil {
		return NameBinding{}, err
	}
	next, result, err := change(bindings)
	if err != nil {
		return NameBinding{}, err
	}
	if next == nil {
		return result, nil
	}
	if len(next) > MaxNames {
		return NameBinding{}, errors.New("announce: lane name limit reached (old aliases are retained for delivery)")
	}
	sort.Slice(next, func(i, j int) bool { return next[i].Name < next[j].Name })
	data, err := json.MarshalIndent(nameRegistry{NamedSchemaVersion, next}, "", "  ")
	if err != nil {
		return NameBinding{}, err
	}
	if len(data) > maxNamesBytes {
		return NameBinding{}, errors.New("announce: lane name registry exceeds size limit")
	}
	return result, namedWriteAtomic(path, data)
}
func nameSlug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			b.WriteRune(r)
		} else if b.Len() > 0 && !strings.HasSuffix(b.String(), "-") {
			b.WriteByte('-')
		}
	}
	s = strings.Trim(b.String(), "-")
	if s == "" {
		s = "project"
	}
	if s[0] < 'a' || s[0] > 'z' {
		s = "project-" + s
	}
	return s
}

// EnsureName allocates once per durable tab, independent of process/session or later agent switches.
func EnsureName(project, agent, key string) (NameBinding, error) {
	if !validPreferenceKey(project, key) || strings.TrimSpace(agent) == "" {
		return NameBinding{}, errors.New("announce: invalid tab identity")
	}
	agentSlug := nameSlug(laneProviderWord(agent))
	if len(agentSlug) > 12 {
		agentSlug = strings.TrimRight(agentSlug[:12], "-")
	}
	projectSlug := nameSlug(project)
	limit := 40 - len(agentSlug) - 1
	if len(projectSlug) > limit {
		projectSlug = strings.TrimRight(projectSlug[:limit], "-")
	}
	base := projectSlug + "-" + agentSlug
	return mutateNameDirectory(func(bs []NameBinding) ([]NameBinding, NameBinding, error) {
		used := map[string]bool{}
		for _, b := range bs {
			used[b.Name] = true
			if b.Project == project && b.PreferenceKey == key && b.AliasFor == "" {
				return nil, b, nil
			}
		}
		name := base
		for i := 2; used[name]; i++ {
			name = fmt.Sprintf("%s-%d", base, i)
		}
		b := NameBinding{Name: name, Project: project, PreferenceKey: key, CreatedAt: time.Now().UTC()}
		return append(bs, b), b, nil
	})
}

// RenameName retains old aliases, so queued records remain valid and old names never rebind.
func RenameName(old, name string) (NameBinding, error) {
	if !ValidName(old) || !ValidName(name) {
		return NameBinding{}, errors.New("announce: names must start with a lowercase letter and contain only lowercase letters, digits and hyphens (48 characters maximum)")
	}
	return mutateNameDirectory(func(bs []NameBinding) ([]NameBinding, NameBinding, error) {
		index := -1
		for i, b := range bs {
			if b.Name == name && old != name {
				return nil, NameBinding{}, errors.New("announce: name is already in use")
			}
			if b.Name == old {
				index = i
			}
		}
		if index < 0 {
			return nil, NameBinding{}, errors.New("announce: unknown lane name")
		}
		b := bs[index]
		if b.AliasFor != "" {
			return nil, NameBinding{}, errors.New("announce: this name was already renamed; use its current name")
		}
		if old == name {
			return nil, b, nil
		}
		for i := range bs {
			if bs[i].Name == old || bs[i].AliasFor == old {
				bs[i].AliasFor = name
			}
		}
		b.Name = name
		return append(bs, b), b, nil
	})
}
