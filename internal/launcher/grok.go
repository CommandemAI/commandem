package launcher

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/agents"
)

// Grok model hosts seed the egress allowlist. The Grok CLI does not publish
// its host list, so this seed is unverified against live traffic: the Grok
// spawn must keep network open (or learn the real hosts) until it is measured.
var grokModelHosts = []string{
	"api.x.ai",
	"grok.com",
	"accounts.x.ai",
}

// ErrGrokNoFloor is returned instead of a `--sandbox disabled` launch when
// there is no live Commandem floor: with Grok's own sandbox off, nothing else
// would confine the process.
var ErrGrokNoFloor = errors.New("grok --sandbox disabled needs the Commandem floor, and none is active for this launch")

// GrokAdapter runs Grok Build (ACP over stdio) with its own sandbox disabled
// inside the Commandem seatbelt. The ~/.grok/sandbox.toml profile is unused.
type GrokAdapter struct {
	// Home is GROK_HOME (opts.AgentHome); empty means $GROK_HOME, then ~/.grok.
	Home string
	// UserHome overrides $HOME for tests.
	UserHome string
}

var _ EngineAdapter = (*GrokAdapter)(nil)

// NewGrok builds a Grok adapter for one spawn.
func NewGrok(opts agents.ChatOpts) *GrokAdapter { return &GrokAdapter{Home: opts.AgentHome} }

func (a *GrokAdapter) Name() string { return "grok" }

func (a *GrokAdapter) userHome() string {
	if a.UserHome != "" {
		return a.UserHome
	}
	h, _ := os.UserHomeDir()
	return h
}

func (a *GrokAdapter) home() string {
	if a.Home != "" {
		return filepath.Clean(a.Home)
	}
	if h := os.Getenv("GROK_HOME"); h != "" {
		return filepath.Clean(h)
	}
	return filepath.Join(a.userHome(), ".grok")
}

// LaunchArgs returns the global `--sandbox disabled` flag (verified in
// `grok --help`: the value is a profile, or enabled / disabled) and the child
// environment. It refuses when the floor is missing or lifted.
func (a *GrokAdapter) LaunchArgs(f *Floor, opts agents.ChatOpts) ([]string, []string, error) {
	if f == nil || f.Lifted {
		return nil, nil, ErrGrokNoFloor
	}
	args := []string{"--sandbox", "disabled"}
	var env []string
	if f.Temp != "" {
		env = append(env, "TMPDIR="+f.Temp)
	}
	if f.Network.ProxyAddr != "" {
		u := "http://" + f.Network.ProxyAddr
		if f.Network.ProxyCred != "" {
			u = "http://" + f.Network.ProxyCred + "@" + f.Network.ProxyAddr
		}
		env = append(env, "HTTPS_PROXY="+u, "https_proxy="+u, "ALL_PROXY="+u, "all_proxy="+u)
	}
	if h := a.home(); h != "" {
		env = append(env, "GROK_HOME="+h)
	}
	return args, env, nil
}

// Bridge: Grok approvals arrive as ACP session/request_permission, handled by
// the existing grokacp.go path; the adapter writes no hook config.
func (a *GrokAdapter) Bridge() ApprovalBridge { return grokBridge{} }

// StateDirs: GROK_HOME stays writable (sessions, history); its settings are
// listed as protected so they are denied inside it.
func (a *GrokAdapter) StateDirs() []StateDir {
	return []StateDir{{Path: a.home(), Writable: true, Create: true}}
}

// ProtectedFiles are write-denied: the sandbox profile file, config and hooks.
func (a *GrokAdapter) ProtectedFiles() []string {
	h := a.home()
	var out []string
	for _, n := range []string{"sandbox.toml", "config.toml", "config.json", "hooks"} {
		out = append(out, filepath.Join(h, n))
	}
	return out
}

// Credentials are read-denied: every other engine's default-home credentials.
func (a *GrokAdapter) Credentials() []string {
	home := a.userHome()
	if home == "" {
		return nil
	}
	return []string{
		filepath.Join(home, ".claude", ".credentials.json"),
		filepath.Join(home, ".codex", "auth.json"),
		filepath.Join(home, ".gemini", "oauth_creds.json"),
	}
}

func (a *GrokAdapter) ModelHosts() []string { return append([]string(nil), grokModelHosts...) }

func (a *GrokAdapter) NativeSandboxOff() string { return "grok sandbox profile unused" }

func (a *GrokAdapter) Disclosure(f *Floor, opts agents.ChatOpts) []string {
	return []string{
		a.NativeSandboxOff(),
		"network: model hosts " + strings.Join(grokModelHosts, ", ") + "; tool commands can reach them",
	}
}

type grokBridge struct{}

func (grokBridge) Prepare(ctx context.Context, f *Floor, opts agents.ChatOpts) (BridgeConfig, error) {
	return BridgeConfig{}, nil
}

// Decide translates one ACP permission request. Unknown kinds are denied;
// the rest is one card.
func (grokBridge) Decide(ev EngineEvent) ApprovalDecision {
	if ev.Kind != "command" && ev.Kind != "tool" && ev.Kind != "file_change" {
		return ApprovalDecision{Deny: true, Why: "unknown grok approval kind"}
	}
	return ApprovalDecision{Ask: true, Why: "grok session/request_permission"}
}
