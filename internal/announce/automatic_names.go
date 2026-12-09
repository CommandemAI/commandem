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
		return NameBinding{}, ErrNameLimit
	}
	sort.Slice(next, func(i, j int) bool { return next[i].Name < next[j].Name })
	data, err := json.MarshalIndent(nameRegistry{nameRegistrySchemaVersion, next}, "", "  ")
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

// WorkbenchInfix and WorkbenchNameFormat pin the lane-name format for a lane
// that runs in a registered workbench. Both mirror contract/vocab.json
// `lane_names` and are asserted against it on the Go and Swift sides.
const (
	WorkbenchInfix      = "wb"
	WorkbenchNameFormat = "@{project}-wb-{slot}"
)

// WorkbenchIdentity says which base project and pool slot a registered
// workbench project belongs to, e.g. {"Commandem", "claude-4"}.
type WorkbenchIdentity struct{ Base, Slot string }

// WorkbenchProbe resolves a registered project name to its workbench identity
// from the registry (tag or worktree path), never from the name's shape. Nil
// or ok=false means a main-checkout lane: its name is unchanged.
var WorkbenchProbe func(project string) (WorkbenchIdentity, bool)

// EnsureName allocates once per durable tab, independent of process/session or later agent switches.
func EnsureName(project, agent, key string) (NameBinding, error) {
	if !validPreferenceKey(project, key) || strings.TrimSpace(agent) == "" {
		return NameBinding{}, errors.New("announce: invalid tab identity")
	}
	key = CanonicalLaneKey(key)
	base := mainCheckoutBase(project, agent)
	wanted := ""
	if WorkbenchProbe != nil {
		if id, ok := WorkbenchProbe(project); ok && strings.TrimSpace(id.Base) != "" && strings.TrimSpace(id.Slot) != "" {
			base = workbenchBase(id)
			wanted = base
		}
	}
	return mutateNameDirectory(func(bs []NameBinding) ([]NameBinding, NameBinding, error) {
		current := -1
		for i, b := range bs {
			if b.Project == project && b.PreferenceKey == key && b.AliasFor == "" {
				current = i
				break
			}
		}
		if current >= 0 {
			b := bs[current]
			// A workbench lane takes its wb name once. Only a name this
			// command allocated moves; the old name stays an alias so a note
			// already addressed to it still routes. A hand-set name stays.
			if wanted == "" || b.Origin != "auto" || nameHasBase(b.Name, wanted) {
				return nil, b, nil
			}
			name := uniqueName(bs, wanted)
			for i := range bs {
				if bs[i].Name == b.Name || bs[i].AliasFor == b.Name {
					bs[i].AliasFor = name
				}
			}
			b.Name = name
			return append(bs, b), b, nil
		}
		// At the cap, free the groups no live tab or registered project
		// needs before refusing; a hand-set name is never reclaimed.
		if len(bs) >= MaxNames && NameReclaimProbe != nil {
			if in, ok := NameReclaimProbe(); ok {
				bs = ReclaimForAllocation(bs, in, MaxNames-1)
			}
		}
		b := NameBinding{Name: uniqueName(bs, base), Project: project, PreferenceKey: key, LaneKey: key, CreatedAt: time.Now().UTC(), Origin: "auto"}
		return append(bs, b), b, nil
	})
}

func mainCheckoutBase(project, agent string) string {
	agentSlug := nameSlug(laneProviderWord(agent))
	if len(agentSlug) > 12 {
		agentSlug = strings.TrimRight(agentSlug[:12], "-")
	}
	projectSlug := nameSlug(project)
	limit := 40 - len(agentSlug) - 1
	if len(projectSlug) > limit {
		projectSlug = strings.TrimRight(projectSlug[:limit], "-")
	}
	return projectSlug + "-" + agentSlug
}

// workbenchBase is `<project>-wb-<slot>`, trimmed to leave room for a numeric
// suffix inside the 48-character name limit.
func workbenchBase(id WorkbenchIdentity) string {
	slot := nameSlug(id.Slot)
	if len(slot) > 16 {
		slot = strings.TrimRight(slot[:16], "-")
	}
	suffix := "-" + WorkbenchInfix + "-" + slot
	project := nameSlug(id.Base)
	if limit := 44 - len(suffix); len(project) > limit {
		project = strings.TrimRight(project[:limit], "-")
	}
	return project + suffix
}

// nameHasBase reports name == base or base plus a numeric collision suffix.
func nameHasBase(name, base string) bool {
	rest, ok := strings.CutPrefix(name, base)
	if !ok {
		return false
	}
	if rest == "" {
		return true
	}
	n, found := strings.CutPrefix(rest, "-")
	if !found || n == "" {
		return false
	}
	for _, r := range n {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func uniqueName(bs []NameBinding, base string) string {
	used := map[string]bool{}
	for _, b := range bs {
		used[b.Name] = true
	}
	name := base
	for i := 2; used[name]; i++ {
		name = fmt.Sprintf("%s-%d", base, i)
	}
	return name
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
		b.Origin = "" // a rename is a choice, not an allocation
		return append(bs, b), b, nil
	})
}
