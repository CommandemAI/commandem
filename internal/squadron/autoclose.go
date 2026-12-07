package squadron

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/gitro"
	"github.com/CommandemAI/commandem/internal/safegit"
	"github.com/CommandemAI/commandem/internal/wblease"
)

// AutoCloseBlocker identifies the member whose work or state keeps a board open.
type AutoCloseBlocker struct {
	Member string `json:"member"`
	Reason string `json:"reason"`
}

// MayAutoClose screens out empty, active, and unfinished boards before a
// maintenance pass touches Git. A newly allocated slot may already look landed
// in Git, even though its member has only just started.
func (s *Squadron) MayAutoClose() bool {
	if s.Standing || s.Closed() || len(s.Members) == 0 || !s.queueTerminal() {
		return false
	}
	for _, m := range s.Members {
		if m.Live() && m.Status != StatusDone {
			return false
		}
	}
	return true
}

func deriveAutoClose(s *Squadron, observe func(Member) string) (bool, []AutoCloseBlocker) {
	if s.Standing || s.Closed() || len(s.Members) == 0 || observe == nil {
		return false, nil
	}
	var blockers []AutoCloseBlocker
	for _, m := range s.Members {
		reason := "member is still active"
		if !m.Live() || m.Status == StatusDone {
			reason = observe(m)
		}
		if reason != "" {
			blockers = append(blockers, AutoCloseBlocker{Member: m.ID, Reason: reason})
		}
	}
	return len(blockers) == 0, blockers
}

// AutoCloseProbe verifies immutable head IDs within the squadron's registered
// repository. Lease state is supplied by the same L5 projection used by show.
type AutoCloseProbe struct {
	ctx             context.Context
	repo            string
	common          os.FileInfo
	leaseState      func(GitState) wblease.State
	checkoutMatches func(Member, string) bool
}

func NewAutoCloseProbe(ctx context.Context, repo string, leaseState func(GitState) wblease.State, checkoutMatches func(Member, string) bool) AutoCloseProbe {
	p := AutoCloseProbe{ctx: ctx, repo: repo, leaseState: leaseState, checkoutMatches: checkoutMatches}
	if repo != "" {
		p.common = p.commonDir(repo)
	}
	return p
}

func (p AutoCloseProbe) git(dir string, args ...string) (string, error) {
	cmd := safegit.Command(p.ctx, dir, append([]string{"--no-replace-objects"}, args...)...)
	out, err := gitro.Apply(cmd).Output()
	return strings.TrimSpace(string(out)), err
}

func (p AutoCloseProbe) commonDir(dir string) os.FileInfo {
	prefix, err := p.git(dir, "rev-parse", "--show-prefix")
	if err != nil || prefix != "" {
		return nil
	}
	name, err := p.git(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil || name == "" {
		return nil
	}
	info, _ := os.Stat(name)
	return info
}

func fullCommitID(head string) bool {
	if len(head) != 40 && len(head) != 64 {
		return false
	}
	_, err := hex.DecodeString(head)
	return err == nil
}

// checkoutHead protects against dirty or moved worktrees, arbitrary folders,
// and worktrees in another repo reporting an unrelated clean head on main.
func (p AutoCloseProbe) checkoutHead(m Member) (string, string) {
	if p.common == nil || m.WorkbenchDir == "" {
		return "", "workbench head is unverified"
	}
	common := p.commonDir(m.WorkbenchDir)
	if common == nil || !os.SameFile(p.common, common) {
		return "", "workbench head is unverified in this project"
	}
	branch, err := p.git(m.WorkbenchDir, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "", "workbench branch is unverified"
	}
	if (m.Branch != "" && branch != m.Branch) || (p.checkoutMatches != nil && !p.checkoutMatches(m, branch)) {
		return "", "workbench checkout no longer matches the member"
	}
	head, err := p.git(m.WorkbenchDir, "rev-parse", "--verify", "HEAD^{commit}")
	if err != nil || !fullCommitID(head) {
		return "", "workbench head is unverified"
	}
	status, err := p.git(m.WorkbenchDir, "status", "--porcelain", "--untracked-files=all", "--ignore-submodules=none")
	if err != nil {
		return "", "workbench status is unverified"
	}
	if status != "" {
		return "", "workbench has uncommitted changes"
	}
	if after, err := p.git(m.WorkbenchDir, "rev-parse", "--verify", "HEAD^{commit}"); err != nil || after != head {
		return "", "workbench head changed during observation"
	}
	return head, ""
}

// DepartureHead records a clean workbench head before the slot can be removed
// or reused. This preserves a verifiable revision, not a claimed status.
func (p AutoCloseProbe) DepartureHead(m Member) string {
	head, _ := p.checkoutHead(m)
	return head
}

func (p AutoCloseProbe) reachable(head string) string {
	if p.common == nil || !fullCommitID(head) {
		return "workbench head is unverified"
	}
	refs, err := p.git(p.repo, "for-each-ref", "--format=%(refname)", "--contains="+head, "refs/heads/main", "refs/heads/keep/")
	if err != nil {
		return "workbench head ancestry is unverified"
	}
	for _, ref := range strings.Fields(refs) {
		if ref == "refs/heads/main" || strings.HasPrefix(ref, "refs/heads/keep/") {
			return ""
		}
	}
	return "workbench head is not on main or a keep branch"
}

// Reason reports why this member cannot auto-close, or empty when both the
// member's disposition and its Git ancestry are established.
//
// When the probe's time budget ran out, the blocker says so: on a busy host a git
// call is killed or never started, which reads as "unverified" and cannot be told
// from a workbench that really cannot be verified.
func (p AutoCloseProbe) Reason(m Member) string {
	started := time.Now()
	reason := p.reason(m)
	if reason != "" && p.ctx != nil && p.ctx.Err() != nil {
		return reason + " (the check ran out of its time budget on a busy host; retry)"
	}
	if reason != "" && strings.Contains(reason, "unverified") {
		// A git probe failed without the budget expiring: say how long the
		// probe ran so a load flake can be told from a real unverifiable head.
		return fmt.Sprintf("%s (probe ran %s, budget not exhausted)", reason, time.Since(started).Round(time.Millisecond))
	}
	return reason
}

func (p AutoCloseProbe) reason(m Member) string {
	if m.Status != StatusDone {
		g, ok := observeGit(p.ctx, m.WorkbenchDir)
		if !ok || p.leaseState == nil || p.leaseState(g) != wblease.Landed {
			return "the member has not reported done and its workbench is not verified landed"
		}
	}
	if m.DepartureHead != "" {
		if reason := p.reachable(m.DepartureHead); reason != "" {
			return reason
		}
		if _, err := os.Stat(m.WorkbenchDir); errors.Is(err, os.ErrNotExist) {
			return ""
		}
	}
	head, reason := p.checkoutHead(m)
	if reason != "" {
		return reason
	}
	if head == m.DepartureHead {
		return ""
	}
	return p.reachable(head)
}
