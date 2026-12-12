// Package acpagent stores named, user-declared custom ACP (Agent Client
// Protocol -- https://agentclientprotocol.com) CLI profiles: the registry
// that lets `commandem chat <pattern> --agent acp:<name>` drive an arbitrary
// ACP-speaking coding-agent CLI with NO Commandem code change per tool
// (roadmap Mission 806, the 2026 10 14 paseo superiority note (internal)).
//
// Mirrors internal/provider's providers.toml pattern deliberately (same
// shape: a small, hand-editable TOML file under the support dir, loaded
// with the same store.WithLock + store.WriteAtomic discipline). Unlike
// internal/provider, there is no secret here to reference -- an ACP CLI
// authenticates itself (its own login/API-key flow), so this file holds
// only non-secret launch metadata: which binary, which flags, which
// environment keys to forward, and the confinement posture Commandem should
// apply when it launches that binary.
package acpagent

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/BurntSushi/toml"
	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/support"
)

// Sandbox postures a profile can declare. There is no third "auto-detect"
// option: Commandem does not probe an arbitrary binary to guess what it can
// safely do, the same honesty the goose adapter already holds (see
// internal/agents/agentproxy.go's goose doc comment) -- the operator states
// the posture and Commandem enforces exactly that, nothing inferred.
const (
	// SandboxConfined launches the CLI under Commandem's seatbelt write+
	// network confinement (internal/sandbox.WrapConfined): writes confined to
	// the project working dir, network confined to loopback and routed
	// through an egress proxy that allows only EgressHosts (empty means the
	// proxy permits no outbound destinations; loopback remains reachable). The same
	// mechanism the built-in Gemini ACP adapter already uses, generalized.
	SandboxConfined = "confined"
	// SandboxNone runs the CLI unconfined, exactly like the goose adapter:
	// an explicit, disclosed choice for a CLI with no known-safe seatbelt
	// profile. Only permission requests the CLI actually emits reach the
	// shared approval/grant path; native tool coverage is not established.
	// For unattended runs, this also retains the autopilot --verify requirement
	// already applies to every non-claude agent.
	SandboxNone = "none"
)

// Profile is one declared custom ACP CLI.
type Profile struct {
	// Name is the routing id: `--agent acp:<name>` resolves this profile.
	Name string `toml:"name" json:"name"`
	// Label is a short human display name (defaults to Name when empty).
	Label string `toml:"label" json:"label"`
	// Command is the executable: an absolute path, or a bare name resolved
	// on PATH or in a standard install directory (never shell-expanded).
	Command string `toml:"command" json:"command"`
	// Args are launch flags appended verbatim on every turn. Commandem does
	// NOT vendor-translate its own permission mode (plan/default/
	// acceptEdits/bypassPermissions) into CLI flags here -- an arbitrary
	// ACP CLI's own flag vocabulary is unknown, so mode governs ONLY
	// Commandem's permission-resolution policy inside the ACP session (see
	// docs/acp-agents.md's mode-mapping table). If the CLI needs a flag to
	// even speak ACP (Gemini's own adapter needs --acp), declare it here.
	Args []string `toml:"args" json:"args"`
	// Env are extra, NON-SECRET environment entries forwarded to the child
	// (merged over the inherited process environment; a credential belongs
	// in the CLI's own native auth storage, never here -- this file is not
	// gitignored-by-convention the way a .env is, and is read back verbatim
	// by `acp ls --json`).
	Env map[string]string `toml:"env" json:"env"`
	// AccountHomeEnv optionally names the native per-process state-root variable.
	AccountHomeEnv string `toml:"account_home_env,omitempty" json:"account_home_env,omitempty"`
	// Sandbox is SandboxConfined or SandboxNone; no default (every profile
	// states its posture explicitly, same discipline as `forge`/`[hooks]`
	// in commandem.toml -- a disclosed opt-out, never a silent one).
	Sandbox string `toml:"sandbox" json:"sandbox"`
	// EgressHosts is the egress-proxy allow-list (exact host, or a leading
	// "." for a domain suffix, matching internal/egressproxy's own
	// convention) used only when Sandbox == SandboxConfined. Empty denies
	// all network from inside the sandbox.
	EgressHosts []string `toml:"egress_hosts" json:"egress_hosts"`
}

type registryFile struct {
	Agents []Profile `toml:"agents"`
}

var nameRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]*$`)
var accountHomeEnvRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// Validate rejects a profile this package or the ACP engine could not launch
// or confine safely. It never touches disk or PATH.
func (p Profile) Validate() error {
	if !nameRe.MatchString(p.Name) {
		return errors.New("acp agent name must start with a letter or digit and contain only lowercase letters, numbers, underscores or hyphens")
	}
	if strings.TrimSpace(p.Command) == "" {
		return errors.New("acp agent command must not be empty")
	}
	if strings.ContainsAny(p.Command, "\r\n") {
		return errors.New("acp agent command must not contain newlines")
	}
	switch p.Sandbox {
	case SandboxConfined, SandboxNone:
	default:
		return fmt.Errorf("acp agent sandbox must be %q or %q (no default; state the posture explicitly)", SandboxConfined, SandboxNone)
	}
	if p.Sandbox == SandboxNone && len(p.EgressHosts) > 0 {
		return errors.New("acp agent egress_hosts only applies when sandbox is \"confined\"")
	}
	if p.AccountHomeEnv != "" && !accountHomeEnvRe.MatchString(p.AccountHomeEnv) {
		return errors.New("acp agent account_home_env must name an environment variable")
	}
	for _, a := range p.Args {
		if strings.ContainsAny(a, "\r\n") {
			return errors.New("acp agent args must not contain newlines")
		}
	}
	for k, v := range p.Env {
		if k == "" || strings.ContainsAny(k, "=\r\n") || strings.ContainsAny(v, "\r\n") {
			return errors.New("invalid acp agent env entry")
		}
	}
	for _, h := range p.EgressHosts {
		if strings.TrimSpace(h) == "" || strings.ContainsAny(h, "\r\n") {
			return errors.New("invalid acp agent egress_hosts entry")
		}
	}
	return nil
}

// DisplayLabel returns Label, falling back to Name.
func (p Profile) DisplayLabel() string {
	if strings.TrimSpace(p.Label) != "" {
		return p.Label
	}
	return p.Name
}

// Path preserves the selected executable and searches standard install
// directories when a GUI process has a minimal PATH. It never runs a shell.
func (p Profile) Path() string {
	if p.Command == "" {
		return ""
	}
	if strings.ContainsRune(p.Command, os.PathSeparator) {
		if info, err := os.Stat(p.Command); err == nil && !info.IsDir() {
			return p.Command
		}
		return ""
	}
	resolved, err := exec.LookPath(p.Command)
	if err == nil {
		return resolved
	}
	for _, dir := range standardExecutableDirs() {
		candidate := filepath.Join(dir, p.Command)
		if info, err := os.Stat(candidate); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0111 != 0 {
			return candidate
		}
	}
	return ""
}

// StandardDirsEnv is a test-only seam: when set (even empty), its
// path-list value replaces the standard install folders so a host install in
// /opt/homebrew/bin or /usr/local/bin is invisible to hermetic tests. Unset,
// the product lookup below is unchanged.
const StandardDirsEnv = "COMMANDEM_STANDARD_BIN_DIRS"

func standardExecutableDirs() []string {
	if v, ok := os.LookupEnv(StandardDirsEnv); ok {
		var dirs []string
		for _, d := range filepath.SplitList(v) {
			if d != "" {
				dirs = append(dirs, d)
			}
		}
		return dirs
	}
	var dirs []string
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"))
	}
	return append(dirs, "/opt/homebrew/bin", "/usr/local/bin")
}

// LaunchEnv keeps the effective PATH, including an explicit profile override,
// then adds the selected binary's directory and standard install locations so
// a launcher using /usr/bin/env can find its runtime.
func LaunchEnv(env []string, binary string) []string {
	var path string
	result := make([]string, 0, len(env)+1)
	for _, entry := range env {
		if value, ok := strings.CutPrefix(entry, "PATH="); ok {
			path = value
		} else {
			result = append(result, entry)
		}
	}
	dirs := filepath.SplitList(path)
	fallback := append([]string{filepath.Dir(binary)}, standardExecutableDirs()...)
	fallback = append(fallback, "/usr/bin", "/bin", "/usr/sbin", "/sbin")
	for _, dir := range fallback {
		if filepath.IsAbs(dir) && !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	return append(result, "PATH="+strings.Join(dirs, string(os.PathListSeparator)))
}

// Available reports whether Path resolves to a real, runnable executable.
func (p Profile) Available() bool { return p.Path() != "" }

func path() string { return support.Path("acp_agents.toml") }

// Load reads every declared profile. A missing file is an empty registry,
// not an error, so a fresh install has no acp_agents.toml at all.
func Load() ([]Profile, error) {
	b, err := os.ReadFile(path())
	if os.IsNotExist(err) {
		return []Profile{}, nil
	}
	if err != nil {
		return nil, err
	}
	var r registryFile
	// toml.Decode's own diagnostics may quote file contents; do not forward.
	if _, err := toml.Decode(string(b), &r); err != nil {
		return nil, errors.New("cannot decode acp_agents.toml")
	}
	seen := map[string]bool{}
	for _, p := range r.Agents {
		if err := p.Validate(); err != nil {
			return nil, fmt.Errorf("acp agent %q: %w", p.Name, err)
		}
		if seen[p.Name] {
			return nil, fmt.Errorf("duplicate acp agent name %q", p.Name)
		}
		seen[p.Name] = true
	}
	if r.Agents == nil {
		r.Agents = []Profile{}
	}
	return r.Agents, nil
}

// List returns every profile sorted by name.
func List() ([]Profile, error) {
	ps, err := Load()
	sort.Slice(ps, func(i, j int) bool { return ps[i].Name < ps[j].Name })
	return ps, err
}

// Get returns one profile by exact name.
func Get(name string) (Profile, error) {
	ps, err := Load()
	if err != nil {
		return Profile{}, err
	}
	for _, p := range ps {
		if p.Name == name {
			return p, nil
		}
	}
	return Profile{}, fmt.Errorf("acp agent profile %q not found", name)
}

func write(ps []Profile) error {
	var b strings.Builder
	if err := toml.NewEncoder(&b).Encode(registryFile{ps}); err != nil {
		return err
	}
	return store.WriteAtomic(path(), []byte(b.String()), 0600)
}

func mutate(fn func([]Profile) ([]Profile, error)) error {
	if err := os.MkdirAll(support.Dir(), 0700); err != nil {
		return err
	}
	return store.WithLock(path(), func() error {
		ps, err := Load()
		if err != nil {
			return err
		}
		ps, err = fn(ps)
		if err != nil {
			return err
		}
		return write(ps)
	})
}

// Save upserts one profile under the store lock, validating it first.
func Save(p Profile) error {
	if err := p.Validate(); err != nil {
		return err
	}
	return mutate(func(ps []Profile) ([]Profile, error) {
		for i := range ps {
			if ps[i].Name == p.Name {
				ps[i] = p
				return ps, nil
			}
		}
		return append(ps, p), nil
	})
}

// Remove deletes one profile by name.
func Remove(name string) error {
	return mutate(func(ps []Profile) ([]Profile, error) {
		for i := range ps {
			if ps[i].Name == name {
				return append(ps[:i], ps[i+1:]...), nil
			}
		}
		return nil, fmt.Errorf("acp agent profile %q not found", name)
	})
}

const routingPrefix = "acp:"

// RoutingName is the `--agent` value a profile resolves under.
func RoutingName(name string) string { return routingPrefix + name }

// NameFromRouting extracts the profile name from a routing id ("acp:foo" ->
// "foo", true). Anything without the prefix, or an empty suffix, is false.
func NameFromRouting(routing string) (string, bool) {
	if !strings.HasPrefix(routing, routingPrefix) || len(routing) <= len(routingPrefix) {
		return "", false
	}
	return routing[len(routingPrefix):], true
}
