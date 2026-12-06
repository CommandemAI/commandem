package agents

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/announce"
	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/sandbox"
	"github.com/CommandemAI/commandem/internal/squadron"
)

type antigravitySeatbeltKey struct{}

type antigravitySeatbelt struct {
	writable []string
	temp     string
}

func prepareAntigravitySeatbelt(ctx context.Context, home, dir, mode string) (context.Context, func(), error) {
	if !sandbox.Available() {
		return ctx, nil, errors.New("Antigravity workers require macOS seatbelt (sandbox-exec)")
	}
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return ctx, nil, fmt.Errorf("resolve Antigravity account home: %w", err)
		}
	}
	if !filepath.IsAbs(home) || !filepath.IsAbs(dir) {
		return ctx, nil, errors.New("Antigravity seatbelt requires absolute account and workspace directories")
	}
	home, err := filepath.EvalSymlinks(home)
	if err != nil {
		return ctx, nil, fmt.Errorf("resolve Antigravity account home: %w", err)
	}
	workspace, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return ctx, nil, fmt.Errorf("resolve Antigravity workspace: %w", err)
	}
	state := filepath.Join(home, ".gemini")
	if filepath.Dir(workspace) == workspace || antigravityRootsOverlap(workspace, state) {
		return ctx, nil, errors.New("Antigravity seatbelt requires a workspace separate from provider state")
	}
	if err := os.Mkdir(state, 0700); err != nil && !errors.Is(err, os.ErrExist) {
		return ctx, nil, fmt.Errorf("create Antigravity provider state: %w", err)
	}
	if info, err := os.Lstat(state); err != nil || !info.IsDir() {
		return ctx, nil, errors.New("Antigravity provider state must be a real directory")
	}
	temp, err := os.MkdirTemp("", "commandem-agy-worker-")
	if err != nil {
		return ctx, nil, fmt.Errorf("create Antigravity worker scratch: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(temp) }
	resolvedTemp, err := filepath.EvalSymlinks(temp)
	if err != nil {
		cleanup()
		return ctx, nil, fmt.Errorf("resolve Antigravity worker scratch: %w", err)
	}
	if mode == "plan" && antigravityRootsOverlap(workspace, resolvedTemp) {
		cleanup()
		return ctx, nil, errors.New("Antigravity seatbelt requires Plan scratch outside the workspace")
	}
	writable := []string{state, resolvedTemp}
	if mode != "plan" {
		writable = append(writable, workspace)
		// A lane in a linked worktree (workbench) keeps its git metadata in
		// the primary repository. Grant only its own worktree gitdir, objects
		// and own branch namespace so it can commit; never hooks, config,
		// main or another bench (see linkedWorktreeGitRoots).
		writable = append(writable, linkedWorktreeGitRoots(workspace)...)
		for _, storeDir := range []string{
			announce.Dir(),
			announce.AckDir(),
			announce.NamedDir(),
			squadron.DefaultDir(),
			buildslot.Dir(),
		} {
			if storeDir == "" {
				continue
			}
			if err := os.MkdirAll(storeDir, 0700); err != nil {
				cleanup()
				return ctx, nil, fmt.Errorf("create Antigravity store subpath %s: %w", storeDir, err)
			}
			resolvedStore, err := filepath.EvalSymlinks(storeDir)
			if err != nil {
				cleanup()
				return ctx, nil, fmt.Errorf("resolve Antigravity store subpath %s: %w", storeDir, err)
			}
			writable = append(writable, resolvedStore)
		}
	}
	return context.WithValue(ctx, antigravitySeatbeltKey{}, antigravitySeatbelt{writable, resolvedTemp}), cleanup, nil
}

// selectAntigravitySpawnPosture evaluates the shared sandbox.SpawnOptions
// contract for Antigravity. Discloses ApprovalGate "none" (unproven hook),
// keeps interactive Full access confined under seatbelt (fail closed), and
// refuses unconfined YOLO under COMMANDEM_AGENT_RUN or COMMANDEM_PLUGIN.
func selectAntigravitySpawnPosture(opts ChatOpts, writableRoots []string, confinementAvailable bool) (sandbox.SpawnDisclosure, bool, error) {
	mode := opts.Mode
	if mode == "" {
		mode = "default"
	}
	agentRun := opts.Unattended ||
		strings.TrimSpace(os.Getenv("COMMANDEM_AGENT_RUN")) == "1" ||
		strings.TrimSpace(os.Getenv("COMMANDEM_PLUGIN")) == "1"
	so := sandbox.SpawnOptions{
		Mode:                 mode,
		Profile:              "seatbelt",
		ApprovalGate:         "none",
		WritableRoots:        writableRoots,
		ConfinementAvailable: confinementAvailable,
		YOLO:                 opts.YOLO,
		AllowUnconfinedYOLO:  opts.AllowUnconfinedYOLO,
		Watched:              opts.InteractiveApproval && !opts.Unattended,
		Plan:                 mode == "plan",
		AgentRun:             agentRun,
	}
	disc, err := so.Select()
	if err != nil {
		return sandbox.SpawnDisclosure{}, false, err
	}
	return disc, disc.Profile == sandbox.NoSandbox, nil
}

func antigravityRootsOverlap(a, b string) bool {
	contains := func(root, candidate string) bool {
		rel, err := filepath.Rel(root, candidate)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
	return contains(a, b) || contains(b, a)
}

func confineAntigravityCommand(ctx context.Context, cmd *exec.Cmd) *exec.Cmd {
	profile, required := ctx.Value(antigravitySeatbeltKey{}).(antigravitySeatbelt)
	if !required || cmd.Err != nil {
		return cmd
	}
	protected, protectedRequested := protectedFiles(ctx)
	if protectedRequested && len(protected) == 0 {
		cmd.Err = errors.New("Antigravity seatbelt requires canonical protected file paths")
		return cmd
	}
	name, args, ok := sandbox.WrapWriteConfinedWithProtectedFiles(cmd.Path, cmd.Args[1:], profile.writable,
		protected, terminalSandboxReadDenials()...)
	if !ok {
		cmd.Err = errors.New("Antigravity worker seatbelt unavailable at spawn")
		return cmd
	}
	wrapped := exec.CommandContext(ctx, name, args...)
	wrapped.Dir = cmd.Dir
	wrapped.Env = withEnvVar(cmd.Env, "TMPDIR", profile.temp)
	return wrapped
}
