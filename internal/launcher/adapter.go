// Package launcher is the one launch floor for every agent engine. Commandem's
// seatbelt profile (internal/sandbox) is the only kernel wall; each engine runs
// in its own no-sandbox mode inside it, so nothing nests. Per-engine code is an
// EngineAdapter and nothing else. See the engine adapter spec (2026-12-08).
package launcher

import (
	"context"
	"sort"
	"sync"

	"github.com/CommandemAI/commandem/internal/agents"
)

// Floor is the engine-neutral confinement computed once per spawn. Adapters
// read it; they never widen it.
type Floor struct {
	Mode          string   // plan|ask|auto|custom-auto|yolo
	Roots         []string // canonical writable subpaths
	Files         []string // exact writable files
	Protected     []string // write-denied paths
	Entries       []string // immutable directory entries (.git etc.)
	Patterns      []string // regex write denies
	AllowPatterns []string // regex write allows (claude cwd files in /tmp)
	ReadDenials   []string // read-denied private paths
	Network       NetworkPin
	Lifted        bool // owner lifted the floor (global policy mode = off)
	Setting       SandboxSetting
	Temp          string // per-chat scratch dir, TMPDIR points here
}

// NetworkPin is the per-chat network posture pinned at spawn.
type NetworkPin struct {
	Mode       string // off|allowlist|open
	ProxyAddr  string
	ProxyCred  string
	AllowHosts []string
}

// SandboxSetting is the owner setting snapshot read from the global policy
// file once per spawn. Source names where it came from for disclosure.
type SandboxSetting struct {
	Mode       string // on|off
	Network    string // off|allowlist|open
	AllowHosts []string
	Source     string
}

// StateDir is a directory the engine needs for its own state.
type StateDir struct {
	Path     string
	Writable bool
	Create   bool
}

// EngineEvent is one engine-native approval request, already decoded to the
// fields the shared card model needs. Raw keeps the wire payload.
type EngineEvent struct {
	Kind    string // "command", "file_change", "tool"
	Tool    string
	Command string
	Path    string
	Raw     []byte
}

// ApprovalDecision is the bridge's answer for one event.
type ApprovalDecision struct {
	Allow bool
	Ask   bool   // surface a Commandem card instead of answering directly
	Deny  bool   // policy deny, never reaches a card
	Why   string // short reason for the receipt
}

// BridgeConfig is what Prepare produced: args and env to add at launch, plus
// files written before spawn (outside protected dirs) and a cleanup.
type BridgeConfig struct {
	Args    []string
	Env     []string
	Files   []string
	Cleanup func()
}

// ApprovalBridge translates an engine's approval wire to Commandem cards.
// Deterministic policy (internal/policy, internal/rules) stays the decision
// maker; the bridge only translates shapes. No model output feeds it.
type ApprovalBridge interface {
	Prepare(ctx context.Context, f *Floor, opts agents.ChatOpts) (BridgeConfig, error)
	Decide(ev EngineEvent) ApprovalDecision
}

// EngineAdapter is everything engine-specific the floor needs.
type EngineAdapter interface {
	Name() string // "claude","codex","gemini","antigravity","grok"
	// LaunchArgs returns args and env that put the engine in its own
	// NO-SANDBOX mode, given the Floor and the Commandem mode.
	LaunchArgs(f *Floor, opts agents.ChatOpts) (args []string, env []string, err error)
	Bridge() ApprovalBridge
	StateDirs() []StateDir
	ProtectedFiles() []string // write-deny: engine settings, hooks, instructions
	Credentials() []string    // read-deny: other accounts' credentials
	ModelHosts() []string     // exact egress allowlist seed, no wildcards
	NativeSandboxOff() string // human fragment for the disclosure line
	Disclosure(f *Floor, opts agents.ChatOpts) []string
}

var (
	regMu    sync.RWMutex
	registry = map[string]EngineAdapter{}
)

// Register adds an adapter under its Name. A second registration of the same
// name replaces the first (tests rely on it).
func Register(a EngineAdapter) {
	regMu.Lock()
	defer regMu.Unlock()
	registry[a.Name()] = a
}

// Lookup returns the adapter for an engine name.
func Lookup(name string) (EngineAdapter, bool) {
	regMu.RLock()
	defer regMu.RUnlock()
	a, ok := registry[name]
	return a, ok
}

// Names lists registered engines, sorted.
func Names() []string {
	regMu.RLock()
	defer regMu.RUnlock()
	out := make([]string, 0, len(registry))
	for n := range registry {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
