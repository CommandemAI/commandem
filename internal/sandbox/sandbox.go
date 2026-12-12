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
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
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
func WrapLoopbackOnly(name string, args []string, privateReads ...string) (string, []string, bool) {
	if !Available() {
		return name, args, false
	}
	return sandboxExecPath, append([]string{"-p", denyAgentReads(LoopbackOnlyProfile, privateReads), name}, args...), true
}

// WriteConfinedProfile denies all filesystem writes EXCEPT under the given
// allow-subpaths (plus /dev, which a shell/toolchain needs for tty/null).
// It is the write half of unattended-run confinement (phase 347 spike): an
// agent in bypassPermissions can `sh -c "echo x > $HOME/.zshrc"` -- a wrapper
// the deny-by-name floor cannot catch -- but under this profile the kernel
// refuses any write outside the worktree, by construction, regardless of how
// the command is named or nested.
//
// MEASURED (2026-09-11, the sandbox spike note (internal)): writes inside the subpath
// succeed (including a full `git init/add/commit`), writes to /tmp and $HOME
// are denied, an `sh -c` wrapper is denied at the kernel, and `claude` runs a
// full turn under it. IMPORTANT paths must be RESOLVED (pwd -P / EvalSymlinks):
// on macOS a $TMPDIR worktree is under /private/var, and the unresolved
// /var/... subpath does NOT match, silently denying the agent's own writes.
//
// CAVEAT, recorded not hidden: seatbelt confines the spawned process TREE, not
// work done on the agent's behalf by an ALREADY-RUNNING or detached helper.
// Under a profile that denies ~/.claude directly, a claude turn still wrote its
// transcript there -- claude's transcript writer is not in the confined tree.
// So this profile confines the AGENT's writes; a complete guarantee also needs
// the egress proxy (network half) and awareness that IPC to unconfined helpers
// is out of scope for seatbelt alone.
func WriteConfinedProfile(writable []string) string {
	var b strings.Builder
	b.WriteString(`(version 1)(allow default)(deny file-write*)`)
	// /dev is always needed (tty, null, urandom) and is not a data-exfil path.
	b.WriteString(`(allow file-write* (subpath "/dev"))`)
	for _, p := range writable {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if rp, err := filepath.EvalSymlinks(p); err == nil {
			p = rp
		}
		fmt.Fprintf(&b, `(allow file-write* (subpath %q))`, p)
	}
	return b.String()
}

// WrapWriteConfined returns the argv that runs name+args under a profile that
// permits writes only under the writable subpaths. ok=false (original argv)
// when the sandbox is unavailable, leaving the fail-closed decision to the
// caller, exactly like WrapLoopbackOnly.
func WrapWriteConfined(name string, args, writable []string) (string, []string, bool) {
	return WrapWriteConfinedWithProtectedFiles(name, args, writable, nil)
}

// WrapWriteConfinedWithProtectedFiles adds exact, already-resolved deny paths
// inside the otherwise-writable roots. Callers resolve and validate patterns
// before launch so a missing protection fails before reaching this seam.
func WrapWriteConfinedWithProtectedFiles(name string, args, writable, protected []string, privateReads ...string) (string, []string, bool) {
	if !Available() {
		return name, args, false
	}
	prof := augmentProfileWithProtectedPaths(WriteConfinedProfile(writable), protected)
	return sandboxExecPath, append([]string{"-p", denyAgentReads(prof, privateReads), name}, args...), true
}

// ConfinedProfile is BOTH walls in one seatbelt profile (phase 347
// productionization): writes confined to the given subpaths (plus /dev) AND
// network confined to loopback -- so a run under it can reach only the local
// egress proxy (which whitelists the model API) and can write only its own
// worktree. The two denials compose without interaction: file-write* and
// network-outbound are independent seatbelt operation families, each with its
// own re-allow list (measured in the sandbox spike note (internal); probe-tested here).
func ConfinedProfile(writable []string) string {
	return WriteConfinedProfile(writable) +
		`(deny network-outbound)(allow network-outbound (remote ip "localhost:*"))`
}

// WrapConfined returns the argv running name+args under ConfinedProfile.
// ok=false (original argv) when the sandbox is unavailable; the caller owns
// fail-closed, exactly like the sibling wrappers.
func WrapConfined(name string, args, writable []string, privateReads ...string) (string, []string, bool) {
	return WrapConfinedWithProtectedFiles(name, args, writable, nil, privateReads...)
}

// WrapConfinedWithProtectedFiles composes the full file/network sandbox with
// exact protected paths. Denies are part of the same OS profile, so a shell or
// nested subprocess cannot bypass them by choosing another write mechanism.
func WrapConfinedWithProtectedFiles(name string, args, writable, protected []string, privateReads ...string) (string, []string, bool) {
	if !Available() {
		return name, args, false
	}
	prof := augmentProfileWithProtectedPaths(ConfinedProfile(writable), protected)
	return sandboxExecPath, append([]string{"-p", denyAgentReads(prof, privateReads), name}, args...), true
}

// CaptureProfile is the DENY-DEFAULT seatbelt profile for the run-capture
// boundary (docs/architecture/17): read anywhere, write only the scratch
// subpath (and /dev/null), no network at all (loopback included) and no mach
// services. Unlike ConfinedProfile it does not start from (allow default):
// probed, the pasteboard service is reachable under allow-default and not
// here. scratch must be a path Commandem owns, outside the run tree, /tmp and
// $TMPDIR; it is resolved so a symlinked /var does not silently deny the
// process its own scratch.
func CaptureProfile(scratch string) string { return CaptureProfileDenying(scratch) }

// CaptureProfileDenying is CaptureProfile plus read denies. SBPL is last-match
// wins, so the denies follow the broad file-read allow: each path (a file or a
// directory subtree) becomes unreadable to the confined process. The capture
// step needs to read the run tree and the owner's objects, never credentials.
func CaptureProfileDenying(scratch string, deny ...string) string {
	return captureProfileDenying("", false, scratch, deny...)
}

// CaptureNoChildrenProfileDenying retains CaptureProfileDenying's file, network
// and IPC boundary but denies child creation. executable is the canonical,
// trusted native Git path: sandbox-exec needs an exec allowance for its initial
// handoff. The same literal also permits same-PID re-exec into that binary;
// this is not a first-exec-only rule. No alternate executable is allowed.
func CaptureNoChildrenProfileDenying(executable, scratch string, deny ...string) string {
	return captureProfileDenying(executable, true, scratch, deny...)
}

func captureProfileDenying(executable string, noChildren bool, scratch string, deny ...string) string {
	if rp, err := filepath.EvalSymlinks(scratch); err == nil {
		scratch = rp
	}
	var b strings.Builder
	b.WriteString(`(version 1)(deny default)`)
	if noChildren {
		b.WriteString(`(deny process-fork)`)
		fmt.Fprintf(&b, `(allow process-exec (literal %q))`, executable)
	} else {
		// The original policy remains for read-side consumers and explicit
		// permissive controls. Production capture uses the no-children wrapper.
		b.WriteString(`(allow process-fork)(allow process-exec)`)
	}
	b.WriteString(`(allow signal (target same-sandbox))(allow sysctl-read)(allow file-read*)`)
	fmt.Fprintf(&b, `(allow file-write* (subpath %q))`, scratch)
	b.WriteString(`(allow file-write-data (literal "/dev/null") (literal "/dev/dtracehelper"))`)
	b.WriteString(`(allow file-ioctl (literal "/dev/null") (literal "/dev/dtracehelper"))`)
	for _, d := range deny {
		if d == "" {
			continue
		}
		if rp, err := filepath.EvalSymlinks(d); err == nil {
			d = rp
		}
		fmt.Fprintf(&b, `(deny file-read* (subpath %q))`, d)
	}
	// Scratch stays readable even when a deny covers a parent of it (the support
	// directory is denied and holds the scratch root).
	fmt.Fprintf(&b, `(allow file-read* (subpath %q))`, scratch)
	// "<scratch>.out" is the trusted side's hand-back directory: readable (the
	// index snapshot is listed inside the confinement from there), never writable.
	fmt.Fprintf(&b, `(allow file-read* (subpath %q))`, scratch+".out")
	// git resolves every ancestor of its GIT_DIR (lstat); a denied ancestor
	// would fail the step with "Invalid path ... Operation not permitted". Only
	// the metadata of each ancestor is allowed back, never its contents.
	for d := filepath.Dir(scratch); d != "/" && d != "." && d != ""; d = filepath.Dir(d) {
		fmt.Fprintf(&b, `(allow file-read-metadata (literal %q))`, d)
	}
	return b.String()
}

// WrapCapture returns the argv that runs name+args under CaptureProfile.
// ok=false (original argv) when the sandbox is unavailable; the caller owns
// fail-closed (the capture is refused rather than run unconfined).
func WrapCapture(name string, args []string, scratch string) (string, []string, bool) {
	return WrapCaptureDenying(name, args, scratch)
}

// WrapCaptureDenying is WrapCapture with read denies (see CaptureProfileDenying).
func WrapCaptureDenying(name string, args []string, scratch string, deny ...string) (string, []string, bool) {
	if !Available() {
		return name, args, false
	}
	return sandboxExecPath, append([]string{"-p", CaptureProfileDenying(scratch, deny...), name}, args...), true
}

// WrapCaptureNoChildrenDenying confines every production capture phase to the
// same no-child policy. The exact resolved executable is both the initial
// command and its sole exec allowance. Resolution failure never widens policy.
func WrapCaptureNoChildrenDenying(name string, args []string, scratch string, deny ...string) (string, []string, bool) {
	if !Available() || !filepath.IsAbs(name) {
		return name, args, false
	}
	executable, err := filepath.EvalSymlinks(name)
	if err != nil {
		return name, args, false
	}
	profile := CaptureNoChildrenProfileDenying(executable, scratch, deny...)
	return sandboxExecPath, append([]string{"-p", profile, executable}, args...), true
}
