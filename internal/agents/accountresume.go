package agents

import (
	"errors"
	"fmt"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/sources/claude"
)

// accountResumeNotice handles a resume id the active account cannot see but a
// sibling account still holds. Each account has its own CLAUDE_CONFIG_DIR, so
// after an account switch `--resume <id>` would miss and the spawn would fall
// back to a fresh session without saying why (the Admiral conversation was
// lost this way on 2026-11-27). It returns a user-facing notice, or "" when
// nothing applies (the id is visible to the active account, or no account has
// it, which the existing missing-session fallback already discloses).
//
// Ordinary chats: the notice names the owning account, ResumeID is cleared
// and nothing is copied. The Admiral tab (opts.CarryOverSession): the
// transcript is COPIED (never moved) into the active account and resumed,
// and the copy is disclosed. Ambiguity (several accounts hold the id) or a
// failed copy degrades to the ordinary notice.
func accountResumeNotice(opts *ChatOpts, profiles []agentaccount.Profile) string {
	if opts.ResumeID == "" {
		return ""
	}
	dirs := resumeCandidateDirs(opts.WorkingDir)
	if own, _ := claude.CheckOwnership(opts.AgentHome, dirs, opts.ResumeID); own != claude.OwnershipMissing {
		return ""
	}
	self := ""
	if root, err := claude.MatrixProjectsRoot(opts.AgentHome); err == nil {
		self = filepath.Dir(root)
	}
	var homes []string
	names := map[string]string{}
	to := opts.Account
	for _, p := range profiles {
		h := filepath.Clean(p.Home)
		if p.Home == "" {
			continue
		}
		if h == self {
			to = p.Name
			continue
		}
		homes = append(homes, h)
		names[h] = p.Name
	}
	found := claude.FindInHomes(homes, dirs, opts.ResumeID)
	if len(found) == 0 {
		return ""
	}
	short := opts.ResumeID[:min(8, len(opts.ResumeID))]
	if to == "" {
		to = "default"
	}
	if len(found) == 1 {
		from := names[found[0].Home]
		if opts.CarryOverSession {
			_, err := claude.CarryOver(found[0], opts.AgentHome, opts.WorkingDir)
			if err == nil {
				log.Infof("RESUME-CARRYOVER project=%s session=%s from=%s to=%s", opts.Project, short, from, to)
				return fmt.Sprintf("This conversation was recorded under the \"%s\" account, so I copied it to the \"%s\" account and resumed it. The original stays under \"%s\" as a backup.", from, to, from)
			}
			if !errors.Is(err, claude.ErrCarryConflict) {
				log.Warnf("RESUME-CARRYOVER failed project=%s session=%s: %v", opts.Project, short, err)
			}
		}
		opts.ResumeID = ""
		return fmt.Sprintf("This conversation belongs to the \"%s\" account. Switch back to \"%s\" to resume it, or keep chatting here in a new session (session %s).", from, from, short)
	}
	opts.ResumeID = ""
	return fmt.Sprintf("This conversation exists under more than one account, so I did not guess which to resume. Switch back to the account you used for it, or keep chatting here in a new session (session %s).", short)
}
