package agents

import (
	"fmt"

	"github.com/CommandemAI/commandem/internal/sources/codex"
	"github.com/CommandemAI/commandem/internal/sources/gemini"
)

// Refuse only positive attribution to a foreign directory in the selected
// account. Missing/uncertain metadata retains the existing vendor resume path.
func verifyProviderResumeOwnership(provider string, opts *ChatOpts) (note, clearedID string) {
	if opts.ResumeID == "" || opts.ResumeID == ResumeLatest {
		return "", ""
	}
	var foreign bool
	switch provider {
	case "codex":
		ownership, _ := codex.CheckOwnership(opts.AgentHome, resumeCandidateDirs(opts.WorkingDir), opts.ResumeID)
		foreign = ownership == codex.OwnershipForeign
	case "gemini":
		ownership, _ := gemini.CheckOwnership(opts.AgentHome, resumeCandidateDirs(opts.WorkingDir), opts.ResumeID)
		foreign = ownership == gemini.OwnershipForeign
	}
	if !foreign {
		return "", ""
	}
	id := opts.ResumeID
	opts.ResumeID = ""
	return fmt.Sprintf("The saved %s session belongs to a different project directory. Started a new chat instead; use History to choose this project's own session.", provider), id
}
