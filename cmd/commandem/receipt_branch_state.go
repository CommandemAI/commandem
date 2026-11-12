package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/registry"
)

// Branch disposition is measured per request, never persisted over the run's
// immutable receipt. Explicit merged/rejected decisions survive without Git;
// deletion is gone, not proof that the owner rejected it. G7 will write decisions.
type receiptBranchProbe struct {
	heads   map[string]string
	merged  map[string]bool
	dirty   map[string]bool
	unknown map[string]bool
}
type branchProbeOutput struct {
	bytes.Buffer
	overflow bool
}

func (b *branchProbeOutput) Write(p []byte) (int, error) {
	n := len(p)
	room := (1 << 20) - b.Len()
	if len(p) > room {
		p = p[:room]
		b.overflow = true
	}
	_, _ = b.Buffer.Write(p)
	return n, nil
}

func branchProbeGit(ctx context.Context, root string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", root, "-c", "core.fsmonitor=false", "-c", "core.untrackedCache=false"}, args...)...)
	for _, e := range os.Environ() {
		if !strings.HasPrefix(e, "GIT_") {
			cmd.Env = append(cmd.Env, e)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0")
	cmd.WaitDelay = 200 * time.Millisecond
	var out branchProbeOutput
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	if out.overflow {
		return "", fmt.Errorf("branch probe output exceeds 1 MiB")
	}
	return out.String(), err
}
func probeReceiptBranches(ctx context.Context, root string) *receiptBranchProbe {
	p := &receiptBranchProbe{heads: map[string]string{}, merged: map[string]bool{}, dirty: map[string]bool{}, unknown: map[string]bool{}}
	raw, err := branchProbeGit(ctx, root, "for-each-ref", "--format=%(refname)%00%(objectname)%00%(worktreepath)%00", "refs/heads/")
	if err != nil {
		return nil
	}
	fields := strings.Split(raw, "\x00")
	paths := map[string]string{}
	for i := 0; i+2 < len(fields); i += 3 {
		ref := strings.TrimPrefix(fields[i], "\n")
		if !strings.HasPrefix(ref, "refs/heads/") {
			return nil
		}
		name := strings.TrimPrefix(ref, "refs/heads/")
		p.heads[name] = fields[i+1]
		paths[name] = fields[i+2]
	}
	base := "main"
	if _, ok := p.heads[base]; !ok {
		base = "master"
	}
	if _, ok := p.heads[base]; !ok {
		return nil
	}
	raw, err = branchProbeGit(ctx, root, "for-each-ref", "--merged=refs/heads/"+base, "--format=%(refname)", "refs/heads/")
	if err != nil {
		return nil
	}
	for _, ref := range strings.Fields(raw) {
		p.merged[strings.TrimPrefix(ref, "refs/heads/")] = true
	}
	// Normally presentWorktree commits and removes a run's checkout. An error
	// can leave uncommitted work: ancestry alone must not call that merged.
	checked := 0
	names := make([]string, 0, len(paths))
	for name := range paths {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		path := paths[name]
		if path == "" || !p.merged[name] || name == base {
			continue
		}
		if checked >= 16 {
			p.unknown[name] = true
			continue
		}
		checked++
		status, err := branchProbeGit(ctx, path, "status", "--porcelain", "--untracked-files=normal")
		if err != nil {
			p.unknown[name] = true
		} else {
			p.dirty[name] = strings.TrimSpace(status) != ""
		}
	}
	return p
}

func receiptBranchStates(receipts []agents.Receipt, configs []registry.ProjectConfig) []agents.Receipt {
	out := append([]agents.Receipt(nil), receipts...)
	roots := map[string]string{}
	for _, c := range configs {
		roots[c.Name] = c.WorkingDir
	}
	probes := map[string]*receiptBranchProbe{}
	// One bounded request budget, not a timeout multiplied by receipt count.
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	for i := range out {
		r := &out[i]
		if r.Branch == "" {
			r.BranchState = ""
			continue
		}
		if r.BranchState == agents.BranchRejected || r.BranchState == agents.BranchMerged {
			continue
		}
		r.BranchState = ""
		root := roots[r.Project]
		if root == "" {
			continue
		}
		p, ok := probes[root]
		if !ok {
			p = probeReceiptBranches(ctx, root)
			probes[root] = p
		}
		if p == nil || p.unknown[r.Branch] {
			continue
		}
		if _, exists := p.heads[r.Branch]; !exists {
			r.BranchState = agents.BranchGone
		} else if p.merged[r.Branch] && !p.dirty[r.Branch] {
			r.BranchState = agents.BranchMerged
		} else {
			r.BranchState = agents.BranchOpen
		}
	}
	return out
}
