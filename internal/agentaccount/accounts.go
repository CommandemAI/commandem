// Package agentaccount stores named CLI identities without reading or copying
// credentials. Each supported agent declares the vendor-owned state root that
// isolates authentication, sessions, settings, model metadata, and usage.
package agentaccount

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

type Provider struct {
	Name        string
	Environment string
	DefaultHome func() (string, error)
	ManagedHome func(string) string
}

type Profile struct {
	Name      string    `json:"name"`
	Home      string    `json:"home"`
	Managed   bool      `json:"managed"`
	CreatedAt time.Time `json:"created_at,omitempty"`
}

// RuntimeHome is the state root to export when spawning the provider CLI.
// The inherited default is represented by an empty value unless the parent
// already selected a root through the provider's environment variable. This
// distinction is observable for Claude: exporting CLAUDE_CONFIG_DIR=$HOME/.claude
// selects a different credential namespace than leaving the variable unset,
// even though `claude auth status` prints the same config directory for both.
func (p Profile) RuntimeHome(agent string) string {
	if !strings.EqualFold(p.Name, DefaultName) {
		return p.Home
	}
	provider, err := ProviderFor(agent)
	if err != nil || strings.TrimSpace(os.Getenv(provider.Environment)) == "" {
		return ""
	}
	return p.Home
}

type registry struct {
	Profiles []Profile `json:"profiles"`
}

var validName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,47}$`)

func homeDir() (string, error) { return os.UserHomeDir() }

func geminiDefaultHome() (string, error) {
	if value := strings.TrimSpace(os.Getenv("GEMINI_CLI_HOME")); value != "" {
		if !filepath.IsAbs(value) {
			return "", errors.New("GEMINI_CLI_HOME must be an absolute path")
		}
		return filepath.Clean(value), nil
	}
	return homeDir()
}

func envOrDefault(env, suffix string) func() (string, error) {
	return func() (string, error) {
		if value := strings.TrimSpace(os.Getenv(env)); value != "" {
			if !filepath.IsAbs(value) {
				return "", fmt.Errorf("%s must be an absolute path", env)
			}
			return filepath.Clean(value), nil
		}
		home, err := homeDir()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, suffix), nil
	}
}

var providers = map[string]Provider{
	"codex": {
		Name: "codex", Environment: "CODEX_HOME", DefaultHome: envOrDefault("CODEX_HOME", ".codex"),
		// Preserve the phase-494 path so existing named profiles migrate without moving secrets.
		ManagedHome: func(name string) string { return support.Path("codex-accounts", name) },
	},
	"claude": {
		Name: "claude", Environment: "CLAUDE_CONFIG_DIR", DefaultHome: envOrDefault("CLAUDE_CONFIG_DIR", ".claude"),
		ManagedHome: func(name string) string { return support.Path("agent-accounts", "claude", name) },
	},
	"gemini": {
		Name: "gemini", Environment: "GEMINI_CLI_HOME",
		// Gemini treats GEMINI_CLI_HOME as a replacement user home and appends .gemini.
		DefaultHome: geminiDefaultHome,
		ManagedHome: func(name string) string { return support.Path("agent-accounts", "gemini", name) },
	},
}

func ProviderFor(agent string) (Provider, error) {
	p, ok := providers[strings.ToLower(strings.TrimSpace(agent))]
	if !ok {
		return Provider{}, fmt.Errorf("isolated account profiles are unavailable for agent %q", agent)
	}
	return p, nil
}

func Supports(agent string) bool { _, err := ProviderFor(agent); return err == nil }

func registryPath(agent string) string {
	if agent == "codex" {
		return support.Path("codex_accounts.json")
	}
	return support.Path("agent-accounts", agent, "accounts.json")
}

func load(agent string) ([]Profile, error) {
	b, err := os.ReadFile(registryPath(agent))
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var r registry
	if json.Unmarshal(b, &r) != nil {
		return nil, fmt.Errorf("cannot decode %s account registry", agent)
	}
	seen := map[string]bool{}
	for _, p := range r.Profiles {
		if !validName.MatchString(p.Name) || strings.EqualFold(p.Name, DefaultName) || !filepath.IsAbs(p.Home) {
			return nil, fmt.Errorf("%s account registry contains an invalid profile", agent)
		}
		folded := strings.ToLower(p.Name)
		if seen[folded] {
			return nil, fmt.Errorf("%s account registry contains a duplicate profile", agent)
		}
		seen[folded] = true
	}
	return r.Profiles, nil
}

func List(agent string) ([]Profile, error) {
	p, err := ProviderFor(agent)
	if err != nil {
		return nil, err
	}
	home, err := p.DefaultHome()
	if err != nil {
		return nil, err
	}
	ps, err := load(p.Name)
	if err != nil {
		return nil, err
	}
	sort.Slice(ps, func(i, j int) bool { return strings.ToLower(ps[i].Name) < strings.ToLower(ps[j].Name) })
	return append([]Profile{{Name: DefaultName, Home: home}}, ps...), nil
}

// StorageProfiles returns every configured on-disk account root, independent
// of the provider root selected in the current process environment. List must
// retain that inherited-environment behavior for launches and account status,
// but history discovery also needs the physical default root when commandem is
// itself running inside a named profile.
func StorageProfiles(agent string) ([]Profile, error) {
	p, err := ProviderFor(agent)
	if err != nil {
		return nil, err
	}
	home, err := homeDir()
	if err != nil {
		return nil, err
	}
	switch p.Name {
	case "codex":
		home = filepath.Join(home, ".codex")
	case "claude":
		home = filepath.Join(home, ".claude")
	case "gemini":
		// Gemini's explicit profile root is a replacement user home; its
		// readers append .gemini themselves.
	default:
		return nil, fmt.Errorf("isolated account profiles are unavailable for agent %q", agent)
	}
	ps, err := load(p.Name)
	if err != nil {
		return nil, err
	}
	sort.Slice(ps, func(i, j int) bool { return strings.ToLower(ps[i].Name) < strings.ToLower(ps[j].Name) })
	return append([]Profile{{Name: DefaultName, Home: home}}, ps...), nil
}

func Resolve(agent, name string) (Profile, error) {
	if strings.TrimSpace(name) == "" {
		name = DefaultName
	}
	ps, err := List(agent)
	if err != nil {
		return Profile{}, err
	}
	for _, p := range ps {
		if strings.EqualFold(p.Name, name) {
			return p, nil
		}
	}
	return Profile{}, fmt.Errorf("%s account %q not found", agent, name)
}

func Add(agent, name string) (Profile, error) {
	p, err := ProviderFor(agent)
	if err != nil {
		return Profile{}, err
	}
	name = strings.TrimSpace(name)
	if strings.EqualFold(name, DefaultName) || !validName.MatchString(name) {
		return Profile{}, errors.New("account name must be 1-48 letters, numbers, dots, underscores or hyphens, and cannot be default")
	}
	home := p.ManagedHome(name)
	path := registryPath(p.Name)
	if home == "" || path == "" {
		return Profile{}, errors.New("Commandem support directory is unavailable")
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return Profile{}, err
	}
	var created Profile
	err = store.WithLock(path, func() error {
		ps, err := load(p.Name)
		if err != nil {
			return err
		}
		for _, existing := range ps {
			if strings.EqualFold(existing.Name, name) {
				return fmt.Errorf("%s account %q already exists", p.Name, name)
			}
		}
		if err := os.MkdirAll(home, 0700); err != nil {
			return err
		}
		if err := os.Chmod(home, 0700); err != nil {
			return err
		}
		// Codex must use its file credential store: a keyring entry is process-global
		// and therefore cannot distinguish simultaneous profile homes.
		if p.Name == "codex" {
			config := filepath.Join(home, "config.toml")
			if _, err := os.Stat(config); os.IsNotExist(err) {
				if err := store.WriteAtomic(config, []byte("# Managed account boundary for Commandem.\ncli_auth_credentials_store = \"file\"\n"), 0600); err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
		}
		if p.Name == "gemini" {
			if err := os.MkdirAll(filepath.Join(home, ".gemini"), 0700); err != nil {
				return err
			}
		}
		created = Profile{Name: name, Home: home, Managed: true, CreatedAt: time.Now().UTC()}
		ps = append(ps, created)
		b, err := json.MarshalIndent(registry{Profiles: ps}, "", "  ")
		if err != nil {
			return err
		}
		return store.WriteAtomic(path, append(b, '\n'), 0600)
	})
	return created, err
}

// Remove forgets metadata but preserves vendor-owned credentials and history.
func Remove(agent, name string) error {
	p, err := ProviderFor(agent)
	if err != nil {
		return err
	}
	if name == "" || strings.EqualFold(name, DefaultName) {
		return fmt.Errorf("the inherited default %s account cannot be removed", p.Name)
	}
	path := registryPath(p.Name)
	return store.WithLock(path, func() error {
		ps, err := load(p.Name)
		if err != nil {
			return err
		}
		for i, existing := range ps {
			if !strings.EqualFold(existing.Name, name) {
				continue
			}
			ps = append(ps[:i], ps[i+1:]...)
			b, err := json.MarshalIndent(registry{Profiles: ps}, "", "  ")
			if err != nil {
				return err
			}
			return store.WriteAtomic(path, append(b, '\n'), 0600)
		}
		return fmt.Errorf("%s account %q not found", p.Name, name)
	})
}

// ApplyEnv replaces only the provider's documented profile-root variable.
func ApplyEnv(env []string, agent, home string) ([]string, error) {
	p, err := ProviderFor(agent)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		if !strings.HasPrefix(kv, p.Environment+"=") {
			out = append(out, kv)
		}
	}
	if home != "" {
		out = append(out, p.Environment+"="+home)
	}
	return out, nil
}
