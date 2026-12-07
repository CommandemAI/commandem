package agents

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/CommandemAI/commandem/internal/sandbox"
	"github.com/CommandemAI/commandem/internal/support"
)

type claudeChatSandboxKey struct{}

type claudeChatSandbox struct {
	roots []string
	temp  string
}

// PrepareClaudeChatSandbox sets the macOS interactive launcher posture for this
// chat, including any later provider respawn. Its caller owns the scratch
// directory until Chat returns.
func PrepareClaudeChatSandbox(ctx context.Context, opts ChatOpts) (context.Context, func(), error) {
	if runtime.GOOS != "darwin" {
		return ctx, func() {}, nil
	}
	if !sandbox.Available() {
		return ctx, nil, errors.New("Claude chat requires macOS Seatbelt (sandbox-exec)")
	}
	workspace, err := filepath.EvalSymlinks(opts.WorkingDir)
	if err != nil {
		return ctx, nil, fmt.Errorf("resolve Claude workspace: %w", err)
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ctx, nil, fmt.Errorf("resolve Claude user home: %w", err)
	}
	home, err = filepath.EvalSymlinks(home)
	if err != nil {
		return ctx, nil, fmt.Errorf("canonicalize Claude user home: %w", err)
	}
	profile := opts.AgentHome
	if profile == "" {
		profile = filepath.Join(home, ".claude")
		if err := os.Mkdir(profile, 0700); err != nil && !os.IsExist(err) {
			return ctx, nil, fmt.Errorf("create Claude provider state: %w", err)
		}
	}
	// A profile symlink must never silently widen the writable root.
	if info, err := os.Lstat(profile); err != nil || !info.IsDir() {
		return ctx, nil, errors.New("Claude provider state must be a real directory")
	}
	profile, err = filepath.EvalSymlinks(profile)
	if err != nil {
		return ctx, nil, fmt.Errorf("canonicalize Claude provider state: %w", err)
	}
	supportRoot, err := filepath.EvalSymlinks(support.Dir())
	if err != nil {
		return ctx, nil, fmt.Errorf("canonicalize Commandem support directory: %w", err)
	}
	contains := func(root, path string) bool {
		rel, err := filepath.Rel(root, path)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
	}
	if contains(workspace, home) || contains(workspace, supportRoot) ||
		contains(profile, home) || contains(profile, supportRoot) ||
		contains(profile, workspace) || contains(workspace, profile) {
		return ctx, nil, errors.New("Claude chat requires separate workspace, provider state, and Commandem support roots")
	}
	temp, err := os.MkdirTemp("", "commandem-claude-chat-")
	if err != nil {
		return ctx, nil, fmt.Errorf("create Claude chat scratch: %w", err)
	}
	cleanup := func() { _ = os.RemoveAll(temp) }
	resolved, err := filepath.EvalSymlinks(temp)
	if err != nil {
		cleanup()
		return ctx, nil, fmt.Errorf("canonicalize Claude chat scratch: %w", err)
	}
	if opts.Mode == "plan" && contains(workspace, resolved) {
		cleanup()
		return ctx, nil, errors.New("Claude Plan requires scratch outside the workspace")
	}
	roots := []string{profile, resolved}
	if opts.Mode != "plan" {
		roots = append(roots, workspace)
	}
	if err := sandbox.ValidateApprovedRoots(roots); err != nil {
		cleanup()
		return ctx, nil, err
	}
	return context.WithValue(ctx, claudeChatSandboxKey{}, claudeChatSandbox{roots: roots, temp: resolved}), cleanup, nil
}
