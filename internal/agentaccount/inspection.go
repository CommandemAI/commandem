package agentaccount

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/CommandemAI/commandem/internal/support"
)

const inspectionRegistryLimit = 1 << 20

var errInspection = errors.New("account inspection unavailable")

// ResolveInspection shares normal profile policies but never migrates support
// state, creates files, exports environment or reads authentication credentials.
func ResolveInspection(agent, name string) (Profile, error) {
	provider, err := ProviderFor(agent)
	if err != nil {
		return Profile{}, errInspection
	}
	home, err := provider.DefaultHome()
	if err != nil {
		return Profile{}, errInspection
	}
	base := support.InspectionPath()
	if base == "" {
		return Profile{}, errInspection
	}
	relative := filepath.Join("agent-accounts", provider.Name, "accounts.json")
	if provider.Name == "codex" {
		relative = "codex_accounts.json"
	}
	r, err := readInspectionRegistry(base, relative, provider.Name)
	if err != nil {
		return Profile{}, errInspection
	}
	if strings.TrimSpace(name) == "" {
		name = DefaultName
	}
	if strings.EqualFold(name, DefaultName) {
		p := Profile{Name: DefaultName, Home: home}
		if r.DefaultDataUse != nil {
			p.DataUse = *r.DefaultDataUse
		}
		return p, nil
	}
	for _, p := range r.Profiles {
		if strings.EqualFold(p.Name, name) {
			return p, nil
		}
	}
	return Profile{}, errInspection
}

func readInspectionRegistry(base, relative, agent string) (registry, error) {
	root, err := os.OpenRoot(base)
	if errors.Is(err, os.ErrNotExist) {
		return registry{}, nil
	}
	if err != nil {
		return registry{}, errInspection
	}
	defer root.Close()
	before, err := root.Lstat(relative)
	if errors.Is(err, os.ErrNotExist) {
		return registry{}, nil
	}
	if err != nil || !before.Mode().IsRegular() || before.Mode()&os.ModeSymlink != 0 || before.Size() > inspectionRegistryLimit {
		return registry{}, errInspection
	}
	flags, ok := inspectionOpenFlags()
	if !ok {
		return registry{}, errInspection
	}
	f, err := root.OpenFile(relative, flags, 0)
	if err != nil {
		return registry{}, errInspection
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !opened.Mode().IsRegular() || !os.SameFile(before, opened) {
		return registry{}, errInspection
	}
	raw, err := io.ReadAll(io.LimitReader(f, inspectionRegistryLimit+1))
	if err != nil || len(raw) > inspectionRegistryLimit {
		return registry{}, errInspection
	}
	after, err := root.Lstat(relative)
	if err != nil || after.Mode()&os.ModeSymlink != 0 || !os.SameFile(before, after) || after.Size() != before.Size() || !after.ModTime().Equal(before.ModTime()) {
		return registry{}, errInspection
	}
	if !inspectionUniqueJSON(raw) {
		return registry{}, errInspection
	}
	return decodeRegistry(agent, raw)
}

func inspectionUniqueJSON(raw []byte) bool {
	d := json.NewDecoder(bytes.NewReader(raw))
	d.UseNumber()
	var visit func(int) bool
	visit = func(depth int) bool {
		if depth > 32 {
			return false
		}
		token, err := d.Token()
		if err != nil {
			return false
		}
		delim, compound := token.(json.Delim)
		if !compound {
			return true
		}
		switch delim {
		case '{':
			seen := map[string]bool{}
			for d.More() {
				k, e := d.Token()
				key, ok := k.(string)
				if e != nil || !ok {
					return false
				}
				var folded strings.Builder
				for _, first := range key {
					lowest := first
					for next := unicode.SimpleFold(first); next != first; next = unicode.SimpleFold(next) {
						if next < lowest {
							lowest = next
						}
					}
					folded.WriteRune(lowest)
				}
				identity := folded.String()
				if seen[identity] {
					return false
				}
				seen[identity] = true
				if !visit(depth + 1) {
					return false
				}
			}
			end, e := d.Token()
			return e == nil && end == json.Delim('}')
		case '[':
			for d.More() {
				if !visit(depth + 1) {
					return false
				}
			}
			end, e := d.Token()
			return e == nil && end == json.Delim(']')
		}
		return false
	}
	if !visit(0) {
		return false
	}
	_, err := d.Token()
	return err == io.EOF
}
