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
	if strings.TrimSpace(name) == "" {
		name = DefaultName
	}
	// Only explicit named Grok inspection is independent of the ambient
	// default. Keep the existing bounded, non-migrating registry reader.
	home := ""
	if provider.Name != "grok" || strings.EqualFold(name, DefaultName) {
		home, err = provider.DefaultHome()
		if err != nil {
			return Profile{}, errInspection
		}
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

// ResolveAmbientInspection reports a unique named Profile only when the
// provider environment explicitly selects its canonical directory. An unset
// environment retains the inherited default; an unmatched environment retains
// the default Profile with its environment-selected Home. The caller can label
// that latter case as env without inventing a registered name. This function
// performs no migration, credential read, environment export or write.
func ResolveAmbientInspection(agent string) (Profile, error) {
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
	// One checked registry snapshot supplies both default policy and the entire
	// candidate set; do not call a second, migrating or separately read resolver.
	r, err := readInspectionRegistry(base, relative, provider.Name)
	if err != nil {
		return Profile{}, errInspection
	}
	defaultProfile := Profile{Name: DefaultName, Home: home}
	if r.DefaultDataUse != nil {
		defaultProfile.DataUse = *r.DefaultDataUse
	}
	if strings.TrimSpace(os.Getenv(provider.Environment)) == "" {
		return defaultProfile, nil
	}
	canonicalHome, err := filepath.EvalSymlinks(home)
	if err != nil || !filepath.IsAbs(canonicalHome) {
		return Profile{}, errInspection
	}
	info, err := os.Stat(canonicalHome)
	if err != nil || !info.IsDir() {
		return Profile{}, errInspection
	}
	var found *Profile
	for _, p := range r.Profiles {
		canonical, err := filepath.EvalSymlinks(p.Home)
		if os.IsNotExist(err) {
			// A missing/dangling home cannot be a live alias of the admitted
			// existing environment directory. Do not globally deny other Profiles.
			continue
		}
		if err != nil || !filepath.IsAbs(canonical) {
			return Profile{}, errInspection
		}
		candidateInfo, err := os.Stat(canonical)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return Profile{}, errInspection
		}
		// SameFile is exact filesystem identity, not case-folded or fuzzy
		// name matching. It also covers case-only directory spellings on a
		// case-insensitive volume that EvalSymlinks leaves textually distinct.
		if !os.SameFile(info, candidateInfo) {
			continue
		}
		if found != nil {
			return Profile{}, errInspection
		}
		copy := p
		found = &copy
	}
	if found != nil {
		return *found, nil
	}
	return defaultProfile, nil
}
