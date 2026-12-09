package launcher

import (
	"context"
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/sandbox"
)

// Codex model hosts: the exact egress allowlist, no wildcards. Tool commands
// the agent runs can reach these hosts too, and the disclosure says so.
var codexModelHosts = []string{
	"api.openai.com",
	"chatgpt.com",
	"auth.openai.com",
}

// EngineEvent kinds the Codex app-server produces: item/commandExecution/
// requestApproval is "command", item/fileChange/requestApproval is "file_change".
const (
	codexKindCommand    = "command"
	codexKindFileChange = "file_change"
)

// Decisions the Codex bridge returns. Policy deny rules are applied by the
// injected Deny function; model output never feeds this.
var (
	codexDecisionAsk  = ApprovalDecision{Ask: true, Why: "codex approval request"}
	codexDecisionDeny = ApprovalDecision{Deny: true}
)

// CodexSandbox is the thread/turn sandbox the adapter selects for one spawn.
type CodexSandbox struct {
	Thread string         // thread/start "sandbox"
	Turn   map[string]any // turn/start "sandboxPolicy"
	// Native is true when Codex keeps its own seatbelt (no Commandem floor).
	Native bool
	Reason string
}

// CodexAdapter runs the Codex app-server inside the Commandem floor with
// Codex's own sandbox off.
type CodexAdapter struct {
	// Home is CODEX_HOME; empty means the environment, then ~/.codex.
	Home string
	// Available reports whether the seatbelt can be enforced. Nil uses
	// sandbox.Available.
	Available func() bool
	// Deny reports a policy deny-rule match for an approval event.
	Deny func(EngineEvent) bool
}

var _ EngineAdapter = (*CodexAdapter)(nil)

func (a *CodexAdapter) Name() string { return "codex" }

func (a *CodexAdapter) available() bool {
	if a.Available != nil {
		return a.Available()
	}
	return sandbox.Available()
}

// SeatbeltAvailable reports whether the Commandem seatbelt can be enforced, so
// the disclosure does not claim a wall Codex is not inside.
func (a *CodexAdapter) SeatbeltAvailable() bool { return a.available() }

func (a *CodexAdapter) home() string {
	if a.Home != "" {
		return a.Home
	}
	if h := os.Getenv("CODEX_HOME"); h != "" {
		return h
	}
	if h, err := os.UserHomeDir(); err == nil {
		return filepath.Join(h, ".codex")
	}
	return ""
}

// SandboxFor is the no-floor guard. danger-full-access is returned only when a
// non-lifted Floor exists and the seatbelt is available; anything else falls
// back to Codex's native workspace-write, so Codex never runs unconfined.
func (a *CodexAdapter) SandboxFor(f *Floor, opts agents.ChatOpts) CodexSandbox {
	switch {
	case f == nil:
		return a.native(opts, "no Commandem floor in this launch")
	case f.Lifted:
		return a.native(opts, "owner lifted the Commandem floor")
	case !a.available():
		return a.native(opts, "seatbelt unavailable on this machine")
	}
	return CodexSandbox{Thread: "danger-full-access", Turn: map[string]any{"type": "dangerFullAccess"}}
}

func (a *CodexAdapter) native(opts agents.ChatOpts, why string) CodexSandbox {
	turn := map[string]any{"type": "workspaceWrite", "writableRoots": []string{opts.WorkingDir}, "networkAccess": false, "excludeSlashTmp": true, "excludeTmpdirEnvVar": true}
	return CodexSandbox{Thread: "workspace-write", Turn: turn, Native: true, Reason: why}
}

// LaunchArgs returns the app-server argv (after the binary) and the child
// environment. The sandbox decision rides thread/start, see SandboxFor;
// approvalPolicy is "untrusted" in every mode so deny rules and cards still fire.
func (a *CodexAdapter) LaunchArgs(f *Floor, opts agents.ChatOpts) ([]string, []string, error) {
	args := []string{"app-server", "--listen", "stdio://"}
	env := []string{"CODEX_HOME=" + a.home()}
	if f == nil {
		return args, env, nil
	}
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

func (a *CodexAdapter) Bridge() ApprovalBridge { return &codexBridge{deny: a.Deny} }

// StateDirs: sessions, logs and shell snapshots are writable; the rest of the
// home is protected (see ProtectedFiles).
func (a *CodexAdapter) StateDirs() []StateDir {
	h := a.home()
	return []StateDir{
		{Path: filepath.Join(h, "sessions"), Writable: true, Create: true},
		{Path: filepath.Join(h, "log"), Writable: true, Create: true},
		{Path: filepath.Join(h, "shell_snapshots"), Writable: true, Create: true},
	}
}

// ProtectedFiles are write-denied: config, instructions, hooks, rules, skills,
// plugins, memories and the auth file.
func (a *CodexAdapter) ProtectedFiles() []string {
	h := a.home()
	var out []string
	for _, n := range []string{"config.toml", "AGENTS.md", "hooks", "hooks.json", "rules", "skills", "plugins", "memories", "auth.json"} {
		out = append(out, filepath.Join(h, n))
	}
	return out
}

// Credentials are read-denied: every other engine's default-home credentials.
// Codex's own auth.json stays readable by Codex (it is write-protected above).
func (a *CodexAdapter) Credentials() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	return []string{
		filepath.Join(home, ".claude", ".credentials.json"),
		filepath.Join(home, ".gemini", "oauth_creds.json"),
		filepath.Join(home, ".grok", "auth.json"),
	}
}

func (a *CodexAdapter) ModelHosts() []string { return append([]string(nil), codexModelHosts...) }

func (a *CodexAdapter) NativeSandboxOff() string {
	return "codex native sandbox off (danger-full-access), approvals: untrusted -> Commandem cards"
}

// Disclosure states how Codex runs, including the case where the no-floor guard
// kept Codex's own sandbox on.
func (a *CodexAdapter) Disclosure(f *Floor, opts agents.ChatOpts) []string {
	sb := a.SandboxFor(f, opts)
	var lines []string
	if sb.Native {
		lines = append(lines, "codex native sandbox ON (workspace-write): "+sb.Reason)
	} else {
		lines = append(lines, a.NativeSandboxOff())
	}
	lines = append(lines, "network: model hosts "+strings.Join(codexModelHosts, ", ")+"; tool commands can reach them")
	return lines
}

type codexBridge struct{ deny func(EngineEvent) bool }

func (b *codexBridge) Prepare(ctx context.Context, f *Floor, opts agents.ChatOpts) (BridgeConfig, error) {
	// App-server requests arrive over stdio; nothing is written to disk.
	return BridgeConfig{}, nil
}

// Decide translates an app-server approval request. Unknown methods are denied;
// a policy deny match is denied; everything else becomes one card.
func (b *codexBridge) Decide(ev EngineEvent) ApprovalDecision {
	if ev.Kind != codexKindCommand && ev.Kind != codexKindFileChange {
		d := codexDecisionDeny
		d.Why = "unknown codex approval kind"
		return d
	}
	if b.deny != nil && b.deny(ev) {
		d := codexDecisionDeny
		d.Why = "policy deny rule"
		return d
	}
	return codexDecisionAsk
}
