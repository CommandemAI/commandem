// Package agentaccount stores named CLI identities without reading or copying
// credentials. Providers declare their state-root conventions. A root record
// alone does not establish native authentication or state isolation.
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

	"github.com/CommandemAI/commandem/internal/acpagent"
	"github.com/CommandemAI/commandem/internal/antigravitybin"
	privacydata "github.com/CommandemAI/commandem/internal/privacy"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
	"github.com/CommandemAI/commandem/internal/wiretime"
)

const DefaultName = "default"

type Provider struct {
	Name        string
	Environment string
	DefaultHome func() (string, error)
	ManagedHome func(string) string
}

type Profile struct {
	Name      string         `json:"name"`
	Home      string         `json:"home"`
	Managed   bool           `json:"managed"`
	CreatedAt time.Time      `json:"created_at,omitempty"`
	DataUse   DataUseBinding `json:"data_use,omitempty"`
}

// MarshalJSON omits CreatedAt when zero -- the struct tag already said
// `,omitempty`, which never fires for a plain time.Time field.
func (p Profile) MarshalJSON() ([]byte, error) {
	type wire Profile
	return json.Marshal(struct {
		wire
		CreatedAt *time.Time `json:"created_at,omitempty"`
	}{
		wire:      wire(p),
		CreatedAt: wiretime.Ptr(p.CreatedAt),
	})
}

// DataUseBinding stores only non-secret operator metadata. Effective posture
// is always re-derived from the current provider-policy registry.
type DataUseBinding struct {
	ProductFamily string             `json:"product_family,omitempty"`
	Attestation   privacydata.Status `json:"attestation,omitempty"`
	AttestedAt    time.Time          `json:"attested_at,omitempty"`
	ValidUntil    time.Time          `json:"valid_until,omitempty"`
}

// MarshalJSON omits AttestedAt/ValidUntil when zero -- both struct tags
// already said `,omitempty`, which never fires for a plain time.Time field.
func (d DataUseBinding) MarshalJSON() ([]byte, error) {
	type wire DataUseBinding
	return json.Marshal(struct {
		wire
		AttestedAt *time.Time `json:"attested_at,omitempty"`
		ValidUntil *time.Time `json:"valid_until,omitempty"`
	}{
		wire:       wire(d),
		AttestedAt: wiretime.Ptr(d.AttestedAt),
		ValidUntil: wiretime.Ptr(d.ValidUntil),
	})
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
	if err != nil {
		return ""
	}
	// Grok's default root is always a concrete directory (GROK_HOME or
	// ~/.grok), and the adapter requires one, so deliver it.
	if provider.Name == "antigravity" {
		// HOME is always set; the default passes no override at all.
		return ""
	}
	if provider.Name != "grok" && strings.TrimSpace(os.Getenv(provider.Environment)) == "" {
		return ""
	}
	return p.Home
}

type registry struct {
	Profiles       []Profile       `json:"profiles"`
	DefaultDataUse *DataUseBinding `json:"default_data_use,omitempty"`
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

// grokDefaultHome follows Grok's own documented default: GROK_HOME when set,
// else ~/.grok (grok user-guide/05-configuration.md, "GROK_HOME ... default:
// ~/.grok"). A malformed explicit value (relative, filesystem root) still
// refuses rather than falling back to a different directory.
func grokDefaultHome() (string, error) {
	home := strings.TrimSpace(os.Getenv("GROK_HOME"))
	if home == "" {
		user, err := homeDir()
		if err != nil || !filepath.IsAbs(user) {
			return "", errors.New("Grok state directory unavailable; set GROK_HOME to an absolute path")
		}
		home = filepath.Join(user, ".grok")
	}
	if err := validateGrokRoot(home); err != nil {
		return "", err
	}
	return filepath.Clean(home), nil
}

// validateGrokRoot is metadata admission only. Missing roots are allowed, and
// existing roots are inspected without repairs or credential reads. It checks
// the final path and mode bits, not ancestor ownership, ACLs or containment.
func validateGrokRoot(home string) error {
	clean := filepath.Clean(home)
	if !filepath.IsAbs(home) || filepath.Dir(clean) == clean {
		return errors.New("GROK_HOME requires an explicit absolute provider state directory")
	}
	info, err := os.Lstat(clean)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		return errors.New("Grok state directory unavailable")
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("Grok state directory %s must be a real directory, not a symlink or file", clean)
	}
	if info.Mode().Perm()&0077 != 0 {
		// The directory holds the sign-in token and session transcripts, so
		// the 0700 requirement stays; the owner applies the fix themselves.
		return fmt.Errorf("Grok state directory %s is readable by other users (it holds your sign-in and session transcripts); run: chmod 700 %s", clean, clean)
	}
	return nil
}

// prepareGrokDirectory creates missing private directories but never chmods an
// existing provider root or registry directory to make an unsafe root pass.
func prepareGrokDirectory(home string) error {
	if err := validateGrokRoot(home); err != nil {
		return err
	}
	if err := os.MkdirAll(home, 0700); err != nil {
		return errors.New("Grok state directory unavailable")
	}
	return validateGrokRoot(home)
}

var providers = map[string]Provider{
	"copilot": {
		Name: "copilot", Environment: "COPILOT_HOME", DefaultHome: envOrDefault("COPILOT_HOME", ".copilot"),
		ManagedHome: func(name string) string { return support.Path("agent-accounts", "copilot", name) },
	},
	"grok": {
		// State-profile metadata only; native use remains unqualified.
		Name: "grok", Environment: "GROK_HOME", DefaultHome: grokDefaultHome,
		ManagedHome: func(name string) string { return support.Path("agent-accounts", "grok", name) },
	},
	"codex": {
		Name: "codex", Environment: "CODEX_HOME", DefaultHome: envOrDefault("CODEX_HOME", ".codex"),
		// Preserve the phase-494 path so existing named profiles migrate without moving secrets.
		ManagedHome: func(name string) string { return support.Path("codex-accounts", name) },
	},
	"claude": {
		Name: "claude", Environment: "CLAUDE_CONFIG_DIR", DefaultHome: envOrDefault("CLAUDE_CONFIG_DIR", ".claude"),
		ManagedHome: func(name string) string { return support.Path("agent-accounts", "claude", name) },
	},
	"antigravity": {
		// agy has no config-dir flag or variable; it keeps its state under
		// $HOME/.gemini, so a named profile replaces HOME. The default passes no
		// override. Sign-in separation is unverified (see docs).
		Name: "antigravity", Environment: "HOME", DefaultHome: homeDir,
		ManagedHome: func(name string) string { return support.Path("agent-accounts", "antigravity", name) },
	},
	"gemini": {
		Name: "gemini", Environment: "GEMINI_CLI_HOME",
		// Gemini treats GEMINI_CLI_HOME as a replacement user home and appends .gemini.
		DefaultHome: geminiDefaultHome,
		ManagedHome: func(name string) string { return support.Path("agent-accounts", "gemini", name) },
	},
}

func ProviderFor(agent string) (Provider, error) {
	key := strings.ToLower(strings.TrimSpace(agent))
	if key == "acp:copilot" {
		key = "copilot"
	}
	if p, ok := providers[key]; ok {
		return p, nil
	}
	if name, ok := acpagent.NameFromRouting(key); ok {
		profile, err := acpagent.Get(name)
		if err == nil && profile.AccountHomeEnv != "" {
			root := filepath.Join("acp", name)
			return Provider{
				Name: root, Environment: profile.AccountHomeEnv,
				DefaultHome: func() (string, error) {
					home := strings.TrimSpace(os.Getenv(profile.AccountHomeEnv))
					if home != "" && !filepath.IsAbs(home) {
						return "", fmt.Errorf("%s must be an absolute path", profile.AccountHomeEnv)
					}
					return home, nil
				},
				ManagedHome: func(account string) string { return support.Path("agent-accounts", root, account) },
			}, nil
		}
	}
	return Provider{}, fmt.Errorf("isolated account profiles are unavailable for agent %q", agent)
}

func Supports(agent string) bool { _, err := ProviderFor(agent); return err == nil }

func registryPath(agent string) string {
	if agent == "codex" {
		return support.Path("codex_accounts.json")
	}
	return support.Path("agent-accounts", agent, "accounts.json")
}

func readRegistry(agent string) (registry, error) {
	b, err := os.ReadFile(registryPath(agent))
	if os.IsNotExist(err) {
		return registry{}, nil
	}
	if err != nil {
		return registry{}, err
	}
	return decodeRegistry(agent, b)
}

// decodeRegistry is the shared policy for ordinary and passive account readers.
func decodeRegistry(agent string, b []byte) (registry, error) {
	var r registry
	if json.Unmarshal(b, &r) != nil {
		return registry{}, fmt.Errorf("cannot decode %s account registry", agent)
	}
	seen := map[string]bool{}
	for _, p := range r.Profiles {
		if !validName.MatchString(p.Name) || strings.EqualFold(p.Name, DefaultName) || !filepath.IsAbs(p.Home) {
			return registry{}, fmt.Errorf("%s account registry contains an invalid profile", agent)
		}
		if agent == "grok" {
			if err := validateGrokRoot(p.Home); err != nil {
				return registry{}, fmt.Errorf("%s account registry contains an invalid state root: %w", agent, err)
			}
		}
		folded := strings.ToLower(p.Name)
		if seen[folded] {
			return registry{}, fmt.Errorf("%s account registry contains a duplicate profile", agent)
		}
		if err := validateDataUseBinding(agent, p.DataUse); err != nil {
			return registry{}, fmt.Errorf("%s account %q: %w", agent, p.Name, err)
		}
		seen[folded] = true
	}
	if r.DefaultDataUse != nil {
		if err := validateDataUseBinding(agent, *r.DefaultDataUse); err != nil {
			return registry{}, fmt.Errorf("default %s account: %w", agent, err)
		}
	}
	return r, nil
}

func load(agent string) ([]Profile, error) {
	r, err := readRegistry(agent)
	return r.Profiles, err
}

func List(agent string) ([]Profile, error) {
	p, err := ProviderFor(agent)
	if err != nil {
		return nil, err
	}
	// Grok has no inherited default; named metadata remains listable without
	// selecting one. A nonempty malformed explicit default still refuses.
	home := ""
	if p.Name != "grok" || strings.TrimSpace(os.Getenv(p.Environment)) != "" {
		home, err = p.DefaultHome()
		if err != nil {
			return nil, err
		}
	}
	r, err := readRegistry(p.Name)
	if err != nil {
		return nil, err
	}
	ps := r.Profiles
	sort.Slice(ps, func(i, j int) bool { return strings.ToLower(ps[i].Name) < strings.ToLower(ps[j].Name) })
	if p.Name == "grok" && home == "" {
		return ps, nil
	}
	defaultProfile := Profile{Name: DefaultName, Home: home}
	if r.DefaultDataUse != nil {
		defaultProfile.DataUse = *r.DefaultDataUse
	}
	return append([]Profile{defaultProfile}, ps...), nil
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
	case "copilot":
		home = filepath.Join(home, ".copilot")
	case "gemini":
		// Gemini's explicit profile root is a replacement user home; its
		// readers append .gemini themselves.
	case "antigravity":
		// The default root is the real user home (HOME is replaced per profile).
	default:
		home, err = p.DefaultHome()
		if err != nil {
			return nil, err
		}
	}
	r, err := readRegistry(p.Name)
	if err != nil {
		return nil, err
	}
	ps := r.Profiles
	sort.Slice(ps, func(i, j int) bool { return strings.ToLower(ps[i].Name) < strings.ToLower(ps[j].Name) })
	defaultProfile := Profile{Name: DefaultName, Home: home}
	if r.DefaultDataUse != nil {
		defaultProfile.DataUse = *r.DefaultDataUse
	}
	return append([]Profile{defaultProfile}, ps...), nil
}

func Resolve(agent, name string) (Profile, error) {
	if strings.TrimSpace(name) == "" {
		name = DefaultName
	}
	// Exact named Grok selection must not evaluate an absent or malformed
	// ambient default. Other providers retain their existing List policy.
	if strings.EqualFold(strings.TrimSpace(agent), "grok") {
		home := ""
		if strings.EqualFold(name, DefaultName) {
			var err error
			home, err = grokDefaultHome()
			if err != nil {
				return Profile{}, err
			}
		}
		r, err := readRegistry("grok")
		if err != nil {
			return Profile{}, err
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
		return Profile{}, fmt.Errorf("grok account %q not found", name)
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
	if p.Name == "grok" {
		if err := prepareGrokDirectory(filepath.Dir(path)); err != nil {
			return Profile{}, err
		}
	} else if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return Profile{}, err
	}
	var created Profile
	err = store.WithLock(path, func() error {
		r, err := readRegistry(p.Name)
		if err != nil {
			return err
		}
		ps := r.Profiles
		for _, existing := range ps {
			if strings.EqualFold(existing.Name, name) {
				return fmt.Errorf("%s account %q already exists", p.Name, name)
			}
		}
		if p.Name == "grok" {
			if err := prepareGrokDirectory(home); err != nil {
				return err
			}
		} else {
			if err := os.MkdirAll(home, 0700); err != nil {
				return err
			}
			if err := os.Chmod(home, 0700); err != nil {
				return err
			}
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
		if p.Name == "antigravity" {
			if err := antigravitybin.EnsureHome(home); err != nil {
				return err
			}
		}
		created = Profile{Name: name, Home: home, Managed: true, CreatedAt: time.Now().UTC()}
		r.Profiles = append(ps, created)
		b, err := json.MarshalIndent(r, "", "  ")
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
		r, err := readRegistry(p.Name)
		if err != nil {
			return err
		}
		ps := r.Profiles
		for i, existing := range ps {
			if !strings.EqualFold(existing.Name, name) {
				continue
			}
			r.Profiles = append(ps[:i], ps[i+1:]...)
			b, err := json.MarshalIndent(r, "", "  ")
			if err != nil {
				return err
			}
			return store.WriteAtomic(path, append(b, '\n'), 0600)
		}
		return fmt.Errorf("%s account %q not found", p.Name, name)
	})
}

func ProductFamilies(agent string) []string {
	switch strings.ToLower(strings.TrimSpace(agent)) {
	case "claude":
		return []string{"consumer", "commercial"}
	case "codex":
		return []string{"consumer", "business", "api"}
	case "gemini":
		return []string{"unpaid_api", "paid_api"}
	default:
		return nil
	}
}

func DefaultProductFamily(agent string) string {
	families := ProductFamilies(agent)
	if len(families) == 0 {
		return ""
	}
	return families[0]
}

func authFamily(agent, productFamily string) string {
	switch strings.ToLower(agent) + "/" + productFamily {
	case "claude/consumer", "codex/consumer":
		return "subscription"
	case "claude/commercial", "codex/api", "gemini/unpaid_api", "gemini/paid_api":
		return "api_key"
	case "codex/business":
		return "managed"
	default:
		return ""
	}
}

func policyProvider(agent string) string {
	switch strings.ToLower(strings.TrimSpace(agent)) {
	case "claude":
		return "anthropic"
	case "codex":
		return "openai"
	default:
		return strings.ToLower(strings.TrimSpace(agent))
	}
}

func validateDataUseBinding(agent string, binding DataUseBinding) error {
	if binding.ProductFamily == "" && binding.Attestation == "" && binding.AttestedAt.IsZero() && binding.ValidUntil.IsZero() {
		return nil
	}
	family := binding.ProductFamily
	if family == "" {
		family = DefaultProductFamily(agent)
	}
	validFamily := false
	for _, candidate := range ProductFamilies(agent) {
		if family == candidate {
			validFamily = true
			break
		}
	}
	if !validFamily {
		return fmt.Errorf("unknown product family %q", family)
	}
	switch binding.Attestation {
	case "":
		if !binding.AttestedAt.IsZero() || !binding.ValidUntil.IsZero() {
			return errors.New("attestation timestamps require an attestation")
		}
	case privacydata.StatusAttestedNoTraining, privacydata.StatusTrainingEligible:
		if binding.AttestedAt.IsZero() || binding.ValidUntil.IsZero() || !binding.AttestedAt.Before(binding.ValidUntil) {
			return errors.New("attestation requires a valid recorded_at and valid_until window")
		}
	default:
		return fmt.Errorf("invalid data-use attestation %q", binding.Attestation)
	}
	return nil
}

// EffectiveDataUse derives a Profile's current posture from versioned provider
// evidence plus a bounded operator attestation. An attestation never upgrades
// stale or unrecognized provider evidence.
func EffectiveDataUse(agent string, profile Profile, now time.Time) privacydata.Posture {
	family := profile.DataUse.ProductFamily
	if family == "" {
		family = DefaultProductFamily(agent)
	}
	auth := authFamily(strings.ToLower(strings.TrimSpace(agent)), family)
	posture := privacydata.Evaluate(policyProvider(agent), family, auth, now)
	if posture.Status != privacydata.StatusUnknown || posture.Reason != "current_policy_evidence" {
		return posture
	}
	binding := profile.DataUse
	if binding.Attestation == "" {
		posture.Reason = "account_attestation_missing"
		return posture
	}
	if now.UTC().Before(binding.AttestedAt.UTC()) || !now.UTC().Before(binding.ValidUntil.UTC()) {
		posture.Reason = "account_attestation_expired"
		posture.AttestedAt = binding.AttestedAt.UTC().Format(time.RFC3339)
		posture.ValidUntil = binding.ValidUntil.UTC().Format(time.RFC3339)
		return posture
	}
	posture.Status = binding.Attestation
	posture.Reason = "current_account_attestation"
	posture.AttestedAt = binding.AttestedAt.UTC().Format(time.RFC3339)
	posture.ValidUntil = binding.ValidUntil.UTC().Format(time.RFC3339)
	return posture
}

// SetDataUse binds non-secret privacy metadata to a named or inherited Profile.
// attestation accepts unknown (clear), no_training, or training_eligible.
func SetDataUse(agent, name, productFamily, attestation string, validity time.Duration, now time.Time) (Profile, error) {
	provider, err := ProviderFor(agent)
	if err != nil {
		return Profile{}, err
	}
	if strings.TrimSpace(name) == "" {
		name = DefaultName
	}
	productFamily = strings.ToLower(strings.TrimSpace(productFamily))
	if productFamily == "" {
		productFamily = DefaultProductFamily(provider.Name)
	}
	binding := DataUseBinding{ProductFamily: productFamily}
	switch strings.ToLower(strings.TrimSpace(attestation)) {
	case "", "unknown", "clear":
	case "no_training", string(privacydata.StatusAttestedNoTraining):
		binding.Attestation = privacydata.StatusAttestedNoTraining
	case string(privacydata.StatusTrainingEligible):
		binding.Attestation = privacydata.StatusTrainingEligible
	default:
		return Profile{}, fmt.Errorf("invalid attestation %q (use unknown, no_training, or training_eligible)", attestation)
	}
	if binding.Attestation != "" {
		if validity < time.Hour || validity > 365*24*time.Hour {
			return Profile{}, errors.New("attestation validity must be between 1h and 8760h")
		}
		binding.AttestedAt = now.UTC()
		binding.ValidUntil = now.UTC().Add(validity)
	}
	if err := validateDataUseBinding(provider.Name, binding); err != nil {
		return Profile{}, err
	}
	if authFamily(provider.Name, productFamily) == "" {
		return Profile{}, fmt.Errorf("unknown product family %q for %s", productFamily, provider.Name)
	}
	baseline := privacydata.Evaluate(policyProvider(provider.Name), productFamily, authFamily(provider.Name, productFamily), now)
	if binding.Attestation != "" && (baseline.Reason != "current_policy_evidence" || baseline.Status != privacydata.StatusUnknown) {
		return Profile{}, fmt.Errorf("%s/%s posture is %s from provider policy; an account attestation cannot override it", provider.Name, productFamily, baseline.Status)
	}

	path := registryPath(provider.Name)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return Profile{}, err
	}
	var updated Profile
	err = store.WithLock(path, func() error {
		r, err := readRegistry(provider.Name)
		if err != nil {
			return err
		}
		if strings.EqualFold(name, DefaultName) {
			r.DefaultDataUse = &binding
			home, err := provider.DefaultHome()
			if err != nil {
				return err
			}
			updated = Profile{Name: DefaultName, Home: home, DataUse: binding}
		} else {
			found := false
			for i := range r.Profiles {
				if strings.EqualFold(r.Profiles[i].Name, name) {
					r.Profiles[i].DataUse = binding
					updated = r.Profiles[i]
					found = true
					break
				}
			}
			if !found {
				return fmt.Errorf("%s account %q not found", provider.Name, name)
			}
		}
		b, err := json.MarshalIndent(r, "", "  ")
		if err != nil {
			return err
		}
		return store.WriteAtomic(path, append(b, '\n'), 0600)
	})
	return updated, err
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
