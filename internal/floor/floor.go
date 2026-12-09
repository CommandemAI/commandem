// Package floor is the engine-neutral confinement every agent engine launches
// inside: one Commandem seatbelt profile, computed once per spawn. It sits
// below internal/agents so engines (Grok, Gemini, Codex) can use it without an
// import cycle; internal/launcher aliases these types for its adapters. See
// the engine adapter spec (2026-12-08), section 1.
package floor

import (
	"errors"
	"fmt"

	"github.com/CommandemAI/commandem/internal/sandbox"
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
	Sockets       []string // exact unix sockets still reachable under a network wall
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

// ErrNoFloor is returned by Wrap when there is no live, unlifted floor.
var ErrNoFloor = errors.New("no Commandem floor is active for this launch")

// Wrap returns the argv that runs name+args under the floor's seatbelt profile
// (sandbox.WrapWithApprovedSockets, the socket-aware form of
// WrapWithApprovedPatterns; it refuses to start when the seatbelt is
// unavailable). Network is loopback-only when a per-chat proxy is pinned; with
// network open the profile confines writes only. A nil or lifted floor is
// refused: a caller that accepts a lift must say so itself.
func (f *Floor) Wrap(name string, args []string) (string, []string, error) {
	if f == nil || f.Lifted {
		return "", nil, ErrNoFloor
	}
	loopbackOnly := f.Network.Mode != "open" && f.Network.ProxyAddr != ""
	n, a, err := sandbox.WrapWithApprovedSockets(name, args, nil, f.Roots, f.Files, f.Protected,
		f.Entries, f.Patterns, f.Sockets, f.AllowPatterns, loopbackOnly, f.ReadDenials...)
	if err != nil {
		return "", nil, fmt.Errorf("floor: %w", err)
	}
	return n, a, nil
}

// Env returns the child environment the floor pins: TMPDIR at the scratch
// directory and the per-chat egress proxy variables when one is running.
func (f *Floor) Env() []string {
	if f == nil {
		return nil
	}
	var env []string
	if f.Temp != "" {
		env = append(env, "TMPDIR="+f.Temp)
	}
	if f.Network.ProxyAddr != "" {
		u := "http://commandem:" + f.Network.ProxyCred + "@" + f.Network.ProxyAddr
		for _, k := range []string{"HTTPS_PROXY", "HTTP_PROXY", "ALL_PROXY", "https_proxy", "http_proxy", "all_proxy"} {
			env = append(env, k+"="+u)
		}
	}
	return env
}
