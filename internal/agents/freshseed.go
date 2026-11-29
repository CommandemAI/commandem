package agents

import (
	"os"
	"path/filepath"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/freshseed"
	"github.com/CommandemAI/commandem/internal/support"
)

// freshStartSeed returns the context block and the owner-visible notice for a
// chat that starts with no session to resume (mission m-ee802714). Both are ""
// when nothing should be carried: the chat is resuming or forking, is Incognito
// or in a non-standard privacy mode, the caller asked for no seeds (NoSeed), or
// the fresh_chat_context preference is off. requested is the resume id the
// caller asked for before any fallback (never carried back as "recent").
//
// The block rides the first user turn like the compaction re-seed, so the
// privacy gate scans it with the turn. Memory is skipped for Claude running
// under the canonical home because Claude already loads that memory itself.
func freshStartSeed(provider string, opts ChatOpts, fresh bool, requested string) (text, notice string) {
	if !fresh || opts.Fork || opts.Incognito || opts.NoSeed || ChatPrivacy(opts) != PrivacyStandard {
		return "", ""
	}
	if prefs, err := support.LoadPreferencesReadOnly(); err == nil &&
		(!prefs.FreshChatContextEnabled() || prefs.CarryOverModeResolved() == support.CarryOverModeNever) {
		// carry_over_mode never: nothing is seeded from other sessions or
		// accounts (mission m-17cf3691).
		return "", ""
	}
	o := freshseed.Options{
		WorkingDir:  opts.WorkingDir,
		Project:     opts.Project,
		ActiveHome:  opts.AgentHome,
		TitlesOnly:  provider != "claude",
		WorkingDirs: resumeCandidateDirs(opts.WorkingDir)[1:],
		Homes:       map[string]string{},
	}
	for _, id := range []string{opts.ResumeID, requested} {
		if id != "" {
			o.ExcludeSessions = append(o.ExcludeSessions, id)
		}
	}
	if profiles, err := agentaccount.StorageProfiles("claude"); err == nil {
		for _, p := range profiles {
			if p.Home != "" {
				o.Homes[filepath.Clean(p.Home)] = p.Name
			}
		}
	}
	if h, err := os.UserHomeDir(); err == nil {
		canon := filepath.Join(h, ".claude")
		o.CanonicalHome = canon
		o.SkipMemory = provider == "claude" && (opts.AgentHome == "" || filepath.Clean(opts.AgentHome) == canon)
	}
	r := freshseed.Build(o)
	return r.Text, r.Notice
}
