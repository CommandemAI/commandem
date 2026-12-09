package launcher

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/agents"
)

// ClaudeAdapter is the Claude engine's part of the launch floor. Claude runs
// inside Commandem's seatbelt with its own native sandbox switched off, so
// nothing nests. Construct one per spawn: Home is the selected account's
// vendor state root (opts.AgentHome); empty means CLAUDE_CONFIG_DIR, then
// ~/.claude.
type ClaudeAdapter struct {
	Home string
	// HookCommand is the PreToolUse hook command line (the existing
	// proxy/hook path). Empty installs no hook; the launch then carries no
	// approval bridge and the caller must not offer Ask cards.
	HookCommand string
	// Policy decides one event. It must be deterministic Go (internal/policy,
	// internal/rules); nil means every event asks, never allows.
	Policy func(EngineEvent) ApprovalDecision
	// UserHome overrides $HOME for tests.
	UserHome string
}

var _ EngineAdapter = (*ClaudeAdapter)(nil)

// NewClaude builds a Claude adapter for one spawn.
func NewClaude(opts agents.ChatOpts) *ClaudeAdapter {
	return &ClaudeAdapter{Home: opts.AgentHome}
}

func (a *ClaudeAdapter) Name() string { return "claude" }

func (a *ClaudeAdapter) userHome() string {
	if a.UserHome != "" {
		return a.UserHome
	}
	h, _ := os.UserHomeDir()
	return h
}

func (a *ClaudeAdapter) home() string {
	if a.Home != "" {
		return filepath.Clean(a.Home)
	}
	if d := strings.TrimSpace(os.Getenv("CLAUDE_CONFIG_DIR")); d != "" {
		return filepath.Clean(d)
	}
	return filepath.Join(a.userHome(), ".claude")
}

// claudePermissionMode maps a Commandem mode to a claude --permission-mode.
// bypassPermissions is never produced: YOLO removes cards, not the floor, and
// the floor is the wall (agent-runtime: never bypassPermissions as a flag).
func claudePermissionMode(mode string) (string, error) {
	switch mode {
	case "plan":
		return "plan", nil
	case "", "ask", "default":
		return "default", nil
	case "auto", "custom-auto", "yolo", "acceptEdits":
		return "acceptEdits", nil
	}
	return "", fmt.Errorf("launcher: claude: unknown mode %q", mode)
}

// LaunchArgs returns the engine-specific flags and env: the permission mode,
// one inline --settings value with Claude's native sandbox off (plus the
// PreToolUse hook when configured), and env that keeps the engine inside the
// floor (no self-update, scratch TMPDIR, per-chat proxy).
func (a *ClaudeAdapter) LaunchArgs(f *Floor, opts agents.ChatOpts) ([]string, []string, error) {
	if f == nil {
		return nil, nil, fmt.Errorf("launcher: claude: no floor")
	}
	mode := f.Mode
	if mode == "" {
		mode = opts.Mode
	}
	pm, err := claudePermissionMode(mode)
	if err != nil {
		return nil, nil, err
	}
	settings := map[string]any{"sandbox": map[string]any{"enabled": false}}
	if a.HookCommand != "" {
		settings["hooks"] = map[string]any{
			"PreToolUse": []any{map[string]any{
				"matcher": "*",
				"hooks":   []any{map[string]any{"type": "command", "command": a.HookCommand}},
			}},
		}
	}
	sj, err := json.Marshal(settings)
	if err != nil {
		return nil, nil, err
	}
	args := []string{"--permission-mode", pm, "--settings", string(sj)}

	// The auto-updater would write the engine binary outside the roots; deny
	// by switching it off (spec risk 5). Updates run outside the chat.
	env := []string{"DISABLE_AUTOUPDATER=1"}
	if a.Home != "" {
		env = append(env, "CLAUDE_CONFIG_DIR="+a.home())
	}
	if f.Temp != "" {
		env = append(env, "TMPDIR="+f.Temp)
	}
	if f.Network.ProxyAddr != "" {
		u := "http://" + f.Network.ProxyAddr
		if f.Network.ProxyCred != "" {
			u = "http://" + f.Network.ProxyCred + "@" + f.Network.ProxyAddr
		}
		env = append(env, "HTTPS_PROXY="+u, "HTTP_PROXY="+u, "ALL_PROXY="+u)
	}
	return args, env, nil
}

func (a *ClaudeAdapter) Bridge() ApprovalBridge { return claudeBridge{a: a} }

// StateDirs: the account profile, writable and created on demand. Protected
// files inside it are carved back out by ProtectedFiles.
func (a *ClaudeAdapter) StateDirs() []StateDir {
	return []StateDir{{Path: a.home(), Writable: true, Create: true}}
}

// ProtectedFiles are write-denied inside the state dir: settings, hooks,
// scripts and instruction files an agent could use to rewrite its own bridge.
func (a *ClaudeAdapter) ProtectedFiles() []string {
	h := a.home()
	return []string{
		filepath.Join(h, "settings.json"),
		filepath.Join(h, "settings.local.json"),
		filepath.Join(h, "hooks"),
		filepath.Join(h, "scripts"),
		filepath.Join(h, "CLAUDE.md"),
		filepath.Join(h, "agents"),
		filepath.Join(a.userHome(), ".claude.json"),
	}
}

// Credentials are read-denied: every other engine's default credential file.
// Claude's own account file stays readable.
func (a *ClaudeAdapter) Credentials() []string {
	u := a.userHome()
	return []string{
		filepath.Join(u, ".codex", "auth.json"),
		filepath.Join(u, ".gemini", "oauth_creds.json"),
		filepath.Join(u, ".grok", "auth.json"),
	}
}

// ModelHosts are exact hosts, no wildcards.
func (a *ClaudeAdapter) ModelHosts() []string {
	return []string{"api.anthropic.com"}
}

func (a *ClaudeAdapter) NativeSandboxOff() string {
	return "claude native sandbox off (settings sandbox.enabled=false)"
}

func (a *ClaudeAdapter) Disclosure(f *Floor, opts agents.ChatOpts) []string {
	pm := "default"
	if f != nil {
		if m, err := claudePermissionMode(f.Mode); err == nil {
			pm = m
		}
	}
	line := a.NativeSandboxOff() + ", permission mode " + pm
	if a.HookCommand != "" {
		line += ", approvals: PreToolUse hook -> Commandem cards"
	} else {
		line += ", no approval hook"
	}
	return []string{line + "; tool commands can reach " + strings.Join(a.ModelHosts(), ", ")}
}

type claudeBridge struct{ a *ClaudeAdapter }

// Prepare writes nothing: the hook is passed inline through --settings, so no
// bridge input lives in a path the agent can write.
func (b claudeBridge) Prepare(ctx context.Context, f *Floor, opts agents.ChatOpts) (BridgeConfig, error) {
	if b.a.HookCommand == "" {
		return BridgeConfig{}, fmt.Errorf("launcher: claude: no hook command configured")
	}
	return BridgeConfig{}, nil
}

// Decide defers to the deterministic policy function. A nil policy asks.
// A policy Deny is final and never becomes a card.
func (b claudeBridge) Decide(ev EngineEvent) ApprovalDecision {
	if b.a.Policy == nil {
		return ApprovalDecision{Ask: true, Why: "no policy configured"}
	}
	d := b.a.Policy(ev)
	if d.Deny {
		return ApprovalDecision{Deny: true, Why: d.Why}
	}
	return d
}
