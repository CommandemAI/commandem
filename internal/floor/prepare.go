package floor

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/CommandemAI/commandem/internal/egressproxy"
	"github.com/CommandemAI/commandem/internal/policy"
	"github.com/CommandemAI/commandem/internal/sandbox"
	"github.com/CommandemAI/commandem/internal/support"
)

type floorKey struct{}

// available is the seatbelt probe; tests replace it to prove Prepare refuses to
// start rather than run unconfined.
var available = sandbox.Available

// AuditRow is one sandbox decision for the policy audit log. The caller owns
// the writer (internal/agents), so this package does not import it.
type AuditRow struct {
	Project  string
	Tool     string // "launcher_sandbox" | "launcher_network"
	Decision string // "lifted" | "refused"
	Agent    string
	Mode     string
	Reason   string
}

// Input is the engine-neutral subset of a chat's options that Prepare needs.
// It replaces agents.ChatOpts so this package stays below internal/agents.
type Input struct {
	Engine     string // "grok", "gemini", ...
	Mode       string // plan|ask|auto|custom-auto|yolo
	WorkingDir string
	// StateDirs are the engine's own writable state directories (transcripts,
	// sessions). Created private (0700) when missing; symlinks are refused.
	StateDirs []string
	// Protected are write-denied paths (engine settings, hooks, instructions).
	Protected []string
	// ReadDenials are read-denied private paths (other accounts' credentials).
	ReadDenials []string
	// ExtraRoots, ExtraFiles, Entries and Patterns are caller-computed grants
	// and guards (lane stores, git guards); Prepare validates the roots.
	ExtraRoots, ExtraFiles, Entries, Patterns []string
	// ModelHosts seed the egress allowlist (exact hosts, or a leading-dot
	// suffix); the owner's allow_hosts are added when network=allowlist.
	ModelHosts []string
	// Audit writes one audit row and must fail when the row cannot be written:
	// a lift or an open network nobody can audit is refused. Required.
	Audit func(AuditRow) error
	// OnDeny is told about each host the egress proxy refuses. Optional.
	OnDeny func(host string)
}

// Prepare computes the Floor once for a spawn from a snapshot of the owner's
// global policy and returns the context carrying it (see FromContext), the
// Floor and a cleanup the caller runs when the chat ends. A lifted floor is
// audited first; if the row cannot be written the spawn is refused.
func Prepare(ctx context.Context, in Input) (context.Context, *Floor, func(), error) {
	noop := func() {}
	if runtime.GOOS != "darwin" {
		return ctx, nil, noop, errors.New("the Commandem floor needs macOS Seatbelt (sandbox-exec)")
	}
	if in.Audit == nil {
		return ctx, nil, noop, errors.New("floor: an audit writer is required")
	}
	s := policy.SnapshotClaudeSandbox(in.WorkingDir)
	setting := SandboxSetting{Mode: s.Mode, Network: s.Network, AllowHosts: append([]string(nil), s.AllowHosts...), Source: s.Source}
	if s.Lifted() {
		if err := in.Audit(AuditRow{Project: in.WorkingDir, Tool: "launcher_sandbox", Decision: "lifted",
			Agent: in.Engine, Mode: in.Mode, Reason: "owner lift: " + s.Source}); err != nil {
			return ctx, nil, noop, fmt.Errorf("sandbox lift refused: cannot write the policy audit row: %w", err)
		}
		f := &Floor{Mode: in.Mode, Lifted: true, Setting: setting}
		return context.WithValue(ctx, floorKey{}, f), f, noop, nil
	}
	if !available() {
		return ctx, nil, noop, errors.New("the Commandem floor needs macOS Seatbelt (sandbox-exec)")
	}
	workspace, err := filepath.EvalSymlinks(in.WorkingDir)
	if err != nil {
		return ctx, nil, noop, fmt.Errorf("resolve workspace: %w", err)
	}
	supportRoot, err := filepath.EvalSymlinks(support.Dir())
	if err != nil {
		return ctx, nil, noop, fmt.Errorf("canonicalize the Commandem support directory: %w", err)
	}
	f := &Floor{Mode: in.Mode, Setting: setting, Network: NetworkPin{Mode: s.Network}}
	for _, dir := range in.StateDirs {
		if _, err := os.Lstat(dir); os.IsNotExist(err) {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return ctx, nil, noop, fmt.Errorf("create %s state: %w", in.Engine, err)
			}
		}
		if info, err := os.Lstat(dir); err != nil || !info.IsDir() {
			return ctx, nil, noop, fmt.Errorf("%s state must be a real directory", in.Engine)
		}
		real, err := filepath.EvalSymlinks(dir)
		if err != nil {
			return ctx, nil, noop, fmt.Errorf("canonicalize %s state: %w", in.Engine, err)
		}
		if contains(workspace, real) || contains(real, workspace) {
			return ctx, nil, noop, fmt.Errorf("%s state and the workspace must be separate roots", in.Engine)
		}
		f.Roots = append(f.Roots, real)
	}
	temp, err := os.MkdirTemp("", "commandem-"+in.Engine+"-")
	if err != nil {
		return ctx, nil, noop, fmt.Errorf("create scratch: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(temp) }
	fail := func(err error) (context.Context, *Floor, func(), error) { cleanup(); return ctx, nil, noop, err }
	if f.Temp, err = filepath.EvalSymlinks(temp); err != nil {
		return fail(fmt.Errorf("canonicalize scratch: %w", err))
	}
	if in.Mode == "plan" && contains(workspace, f.Temp) {
		return fail(errors.New("Plan requires scratch outside the workspace"))
	}
	f.Roots = append(f.Roots, f.Temp)
	if in.Mode != "plan" {
		f.Roots = append(f.Roots, workspace)
		f.Roots = append(f.Roots, in.ExtraRoots...)
		f.Files = append(f.Files, in.ExtraFiles...)
	}
	// policy.toml stays write-protected so a chat cannot lift its own floor
	// before its next spawn; engine settings and hooks run in the owner's
	// unconfined terminal engine, so they are protected too.
	f.Protected = append(append(f.Protected, filepath.Join(supportRoot, "policy.toml")), in.Protected...)
	f.ReadDenials = append(f.ReadDenials, in.ReadDenials...)
	f.Entries = append(f.Entries, in.Entries...)
	f.Patterns = append(f.Patterns, in.Patterns...)
	if err := sandbox.ValidateApprovedRoots(f.Roots); err != nil {
		return fail(err)
	}
	if s.Network == "open" {
		if err := in.Audit(AuditRow{Project: in.WorkingDir, Tool: "launcher_network", Decision: "lifted",
			Agent: in.Engine, Mode: in.Mode, Reason: "owner network=open: " + s.Source}); err != nil {
			return fail(fmt.Errorf("network lift refused: cannot write the policy audit row: %w", err))
		}
		return context.WithValue(ctx, floorKey{}, f), f, cleanup, nil
	}
	hosts := append([]string(nil), in.ModelHosts...)
	if s.Network == "allowlist" {
		f.Network.AllowHosts = append([]string(nil), s.AllowHosts...)
		hosts = append(hosts, f.Network.AllowHosts...)
	}
	secret := make([]byte, 24)
	if _, err := rand.Read(secret); err != nil {
		return fail(fmt.Errorf("create proxy credential: %w", err))
	}
	f.Network.ProxyCred = hex.EncodeToString(secret)
	proxy, err := egressproxy.NewWithOptions(egressproxy.Options{Allow: hosts, Credential: f.Network.ProxyCred, OnDeny: func(host string) {
		if in.OnDeny != nil {
			in.OnDeny(host)
		}
	}})
	if err != nil {
		return fail(fmt.Errorf("start egress proxy: %w", err))
	}
	f.Network.ProxyAddr = proxy.Addr()
	inner := cleanup
	cleanup = func() { _ = proxy.Close(); inner() }
	return context.WithValue(ctx, floorKey{}, f), f, cleanup, nil
}

// FromContext returns the floor Prepare pinned in ctx, so a provider respawn
// inside the same chat reuses it.
func FromContext(ctx context.Context) (*Floor, bool) {
	f, ok := ctx.Value(floorKey{}).(*Floor)
	return f, ok && f != nil
}

func contains(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
