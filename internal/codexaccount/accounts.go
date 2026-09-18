// Package codexaccount stores named Codex CLI identities without ever reading
// or copying their credentials. Each profile owns a CODEX_HOME; Codex itself
// owns auth.json and token refresh inside that directory.
package codexaccount

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

const DefaultName = "default"

type Profile struct {
	Name      string    `json:"name"`
	Home      string    `json:"home"`
	Managed   bool      `json:"managed"`
	CreatedAt time.Time `json:"created_at,omitempty"`
}

type registry struct {
	Profiles []Profile `json:"profiles"`
}

var validName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,47}$`)

func registryPath() string { return support.Path("codex_accounts.json") }

func defaultHome() (string, error) {
	if home := strings.TrimSpace(os.Getenv("CODEX_HOME")); home != "" {
		if !filepath.IsAbs(home) {
			return "", errors.New("CODEX_HOME must be an absolute path")
		}
		return filepath.Clean(home), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".codex"), nil
}

func load() ([]Profile, error) {
	b, err := os.ReadFile(registryPath())
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var r registry
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, errors.New("cannot decode codex_accounts.json")
	}
	seen := map[string]bool{}
	for _, p := range r.Profiles {
		if !validName.MatchString(p.Name) || strings.EqualFold(p.Name, DefaultName) || !filepath.IsAbs(p.Home) {
			return nil, errors.New("codex_accounts.json contains an invalid profile")
		}
		folded := strings.ToLower(p.Name)
		if seen[folded] {
			return nil, errors.New("codex_accounts.json contains a duplicate profile")
		}
		seen[folded] = true
	}
	return r.Profiles, nil
}

// List always includes the inherited default identity first. Named profiles
// follow in stable name order. Credential contents never cross this contract.
func List() ([]Profile, error) {
	home, err := defaultHome()
	if err != nil {
		return nil, err
	}
	ps, err := load()
	if err != nil {
		return nil, err
	}
	sort.Slice(ps, func(i, j int) bool { return ps[i].Name < ps[j].Name })
	return append([]Profile{{Name: DefaultName, Home: home}}, ps...), nil
}

func Resolve(name string) (Profile, error) {
	if strings.TrimSpace(name) == "" {
		name = DefaultName
	}
	ps, err := List()
	if err != nil {
		return Profile{}, err
	}
	for _, p := range ps {
		if strings.EqualFold(p.Name, name) {
			return p, nil
		}
	}
	return Profile{}, fmt.Errorf("Codex account %q not found", name)
}

// Add creates an empty, private CODEX_HOME. The file credential store is
// deliberate: OS keyring entries are process-global and cannot reliably
// distinguish two simultaneous Codex homes. Codex writes auth.json itself.
func Add(name string) (Profile, error) {
	name = strings.TrimSpace(name)
	if strings.EqualFold(name, DefaultName) || !validName.MatchString(name) {
		return Profile{}, errors.New("account name must be 1-48 letters, numbers, dots, underscores or hyphens, and cannot be default")
	}
	home := support.Path("codex-accounts", name)
	if home == "" {
		return Profile{}, errors.New("Commandem support directory is unavailable")
	}
	if err := os.MkdirAll(filepath.Dir(registryPath()), 0700); err != nil {
		return Profile{}, err
	}
	var created Profile
	err := store.WithLock(registryPath(), func() error {
		ps, err := load()
		if err != nil {
			return err
		}
		for _, p := range ps {
			if strings.EqualFold(p.Name, name) {
				return fmt.Errorf("Codex account %q already exists", name)
			}
		}
		if err := os.MkdirAll(home, 0700); err != nil {
			return err
		}
		if err := os.Chmod(home, 0700); err != nil {
			return err
		}
		config := filepath.Join(home, "config.toml")
		if _, err := os.Stat(config); os.IsNotExist(err) {
			if err := store.WriteAtomic(config, []byte("# Managed account boundary for Commandem.\ncli_auth_credentials_store = \"file\"\n"), 0600); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
		created = Profile{Name: name, Home: home, Managed: true, CreatedAt: time.Now().UTC()}
		ps = append(ps, created)
		b, err := json.MarshalIndent(registry{Profiles: ps}, "", "  ")
		if err != nil {
			return err
		}
		return store.WriteAtomic(registryPath(), append(b, '\n'), 0600)
	})
	return created, err
}

// Remove forgets the profile but preserves its CODEX_HOME. Deleting cached
// credentials is destructive and belongs to the native `codex logout` flow.
func Remove(name string) error {
	if name == "" || name == DefaultName {
		return errors.New("the inherited default Codex account cannot be removed")
	}
	return store.WithLock(registryPath(), func() error {
		ps, err := load()
		if err != nil {
			return err
		}
		for i, p := range ps {
			if !strings.EqualFold(p.Name, name) {
				continue
			}
			ps = append(ps[:i], ps[i+1:]...)
			b, err := json.MarshalIndent(registry{Profiles: ps}, "", "  ")
			if err != nil {
				return err
			}
			return store.WriteAtomic(registryPath(), append(b, '\n'), 0600)
		}
		return fmt.Errorf("Codex account %q not found", name)
	})
}
