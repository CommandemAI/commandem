// Package sandbox wraps a command in a macOS seatbelt profile that denies all
// NON-loopback network egress -- the OS half of "provably safe" egress
// isolation. A process run under LoopbackOnlyProfile can still reach a local
// egress proxy on 127.0.0.1 (internal/egressproxy), but cannot open any direct
// outbound connection: `ssh host`, `nc host`, a raw socket to github.com all
// fail at the kernel, by construction, regardless of how the command is named
// or wrapped (closing the name-matcher's ~48.6% wrapper-evasion gap for the
// egress category).
//
// It generalizes the plugin sandbox (cmd/commandem/plugin.go), which denies ALL
// network -- that works for plugins but would break an AGENT, which needs the
// model API. Loopback-only + a whitelisting proxy is the agent-safe form.
//
// macOS-only (sandbox-exec). Available() reports feasibility; the caller owns
// the fail-closed decision (refuse vs. warn-and-run) so it can match the
// plugin doctrine.
package sandbox

import (
	"os"
	"runtime"
)

const sandboxExecPath = "/usr/bin/sandbox-exec"

// LoopbackOnlyProfile denies outbound network except to loopback. Single-line
// (seatbelt accepts concatenated s-expressions), matching the plugin sandbox's
// `-p` usage. `(allow default)` keeps file/mach/exec working; only
// network-outbound is constrained.
// seatbelt's `remote ip` accepts only `*` or `localhost` as the host (a numeric
// IP is rejected), but `localhost` matches the loopback interface including a
// numeric 127.0.0.1 connection -- which is what the egress proxy listens on.
const LoopbackOnlyProfile = `(version 1)(allow default)(deny network-outbound)` +
	`(allow network-outbound (remote ip "localhost:*"))`

// Available reports whether the loopback sandbox can be enforced here: macOS
// with sandbox-exec present.
func Available() bool {
	if runtime.GOOS != "darwin" {
		return false
	}
	fi, err := os.Stat(sandboxExecPath)
	return err == nil && !fi.IsDir()
}

// WrapLoopbackOnly returns the argv that runs name+args under the loopback-only
// sandbox, and whether the wrap was applied. When Available() is false it
// returns the original (name, args) and ok=false, leaving the fail-closed policy
// to the caller (refuse the run, or run unconfined with a logged override).
func WrapLoopbackOnly(name string, args []string) (string, []string, bool) {
	if !Available() {
		return name, args, false
	}
	return sandboxExecPath, append([]string{"-p", LoopbackOnlyProfile, name}, args...), true
}
