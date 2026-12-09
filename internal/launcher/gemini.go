package launcher

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/agents"
)

// Gemini model hosts: the exact egress allowlist, no wildcards. Tool commands
// the agent runs can reach these hosts too, and the disclosure says so.
var geminiModelHosts = []string{
	"generativelanguage.googleapis.com",
	"cloudcode-pa.googleapis.com",
	"oauth2.googleapis.com",
}

// ErrGeminiNoFloor is returned instead of a --yolo launch when there is no
// live Commandem floor. --yolo has no native sandbox, so without the floor it
// would run unconfined.
var ErrGeminiNoFloor = errors.New("gemini --yolo needs the Commandem floor, and none is active for this launch")

// GeminiAdapter runs Gemini with --yolo (no native sandbox, no -s) inside the
// Commandem seatbelt. The per-launch policy wall (internal/agents
// geminifullwall.go) is a secondary wall: owner deny rules and ask_user rules
// ride --policy, and each ask surfaces as a Commandem card. It is not the floor.
type GeminiAdapter struct {
	// Home is the Gemini state root (opts.AgentHome); empty means ~/.gemini.
	Home string
	// UserHome overrides $HOME for tests.
	UserHome string
	// WallArgs returns the --policy arguments for the secondary wall. Nil or
	// empty means the launch carries no wall.
	WallArgs func() []string
	// Deny reports a policy deny-rule match for an approval event.
	Deny func(EngineEvent) bool
}

var _ EngineAdapter = (*GeminiAdapter)(nil)

// NewGemini builds a Gemini adapter for one spawn.
func NewGemini(opts agents.ChatOpts, wall func() []string) *GeminiAdapter {
	return &GeminiAdapter{Home: opts.AgentHome, WallArgs: wall}
}

func (a *GeminiAdapter) Name() string { return "gemini" }

func (a *GeminiAdapter) userHome() string {
	if a.UserHome != "" {
		return a.UserHome
	}
	h, _ := os.UserHomeDir()
	return h
}

func (a *GeminiAdapter) home() string {
	if a.Home != "" {
		return filepath.Clean(a.Home)
	}
	return filepath.Join(a.userHome(), ".gemini")
}

// LaunchArgs returns --yolo plus the secondary wall, and the child environment.
// It refuses when the floor is missing or lifted: --yolo without the seatbelt
// is the unconfined launch the floor exists to prevent.
func (a *GeminiAdapter) LaunchArgs(f *Floor, opts agents.ChatOpts) ([]string, []string, error) {
	if f == nil || f.Lifted {
		return nil, nil, ErrGeminiNoFloor
	}
	args := []string{"-o", "stream-json", "--skip-trust", "--yolo"}
	if a.WallArgs != nil {
		args = append(args, a.WallArgs()...)
	}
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
	return args, env, nil
}

func (a *GeminiAdapter) Bridge() ApprovalBridge { return &geminiBridge{deny: a.Deny} }

// StateDirs: Gemini's tmp (chats, checkpoints) and history stay writable.
func (a *GeminiAdapter) StateDirs() []StateDir {
	h := a.home()
	return []StateDir{
		{Path: filepath.Join(h, "tmp"), Writable: true, Create: true},
		{Path: filepath.Join(h, "history"), Writable: true, Create: true},
	}
}

// ProtectedFiles are write-denied: settings, instructions and policy files.
func (a *GeminiAdapter) ProtectedFiles() []string {
	h := a.home()
	var out []string
	for _, n := range []string{"settings.json", "GEMINI.md", "policies", "extensions"} {
		out = append(out, filepath.Join(h, n))
	}
	return out
}

// Credentials are read-denied: every other engine's default-home credentials.
// Gemini's own oauth file stays readable by Gemini.
func (a *GeminiAdapter) Credentials() []string {
	home := a.userHome()
	if home == "" {
		return nil
	}
	return []string{
		filepath.Join(home, ".claude", ".credentials.json"),
		filepath.Join(home, ".codex", "auth.json"),
		filepath.Join(home, ".grok", "auth.json"),
	}
}

func (a *GeminiAdapter) ModelHosts() []string { return append([]string(nil), geminiModelHosts...) }

func (a *GeminiAdapter) NativeSandboxOff() string {
	return "gemini native sandbox off (--yolo), policy wall: secondary (asks surface as cards)"
}

func (a *GeminiAdapter) Disclosure(f *Floor, opts agents.ChatOpts) []string {
	return []string{
		a.NativeSandboxOff(),
		"network: model hosts " + strings.Join(geminiModelHosts, ", ") + "; tool commands can reach them",
	}
}

type geminiBridge struct{ deny func(EngineEvent) bool }

func (b *geminiBridge) Prepare(ctx context.Context, f *Floor, opts agents.ChatOpts) (BridgeConfig, error) {
	// The wall file is passed inline as --policy by LaunchArgs; nothing else is written.
	return BridgeConfig{}, nil
}

// Decide translates one Gemini ask_user event. Unknown kinds are denied; a
// policy deny match is denied and never reaches a card; the rest is one card.
func (b *geminiBridge) Decide(ev EngineEvent) ApprovalDecision {
	if ev.Kind != "command" && ev.Kind != "tool" && ev.Kind != "file_change" {
		return ApprovalDecision{Deny: true, Why: "unknown gemini approval kind"}
	}
	if b.deny != nil && b.deny(ev) {
		return ApprovalDecision{Deny: true, Why: "policy deny rule"}
	}
	return ApprovalDecision{Ask: true, Why: "gemini ask_user rule"}
}
