package agents

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/log"
	"github.com/CommandemAI/commandem/internal/reseed"
	"github.com/CommandemAI/commandem/internal/sources/claude"
	"github.com/CommandemAI/commandem/internal/sources/codex"
	"github.com/CommandemAI/commandem/internal/sources/gemini"
	"github.com/CommandemAI/commandem/internal/support"
)

// Wire words for the carry-over notice, pinned by contract/vocab.json
// (chat_carry_over) and a Go test. The category rides the notice event's
// notice_category field; the app shows StartFreshLabel only on CarryNoticeCategory.
const (
	CarryNoticeCategory  = "carry_over"
	CarryChoiceCategory  = "carry_over_choice"
	CarryStartFreshLabel = "Start fresh instead"
)

// carryOverMaxBytes is a hard ceiling that sends even a short-looking session
// to its summary: a transcript this large (a few huge tool results can pass the
// message limit unnoticed) is slow to clone and replay. It matches the 150MB
// ceiling the old oversize gate used for the same reason.
const carryOverMaxBytes = 150 << 20

// carryConfig is the owner's carry-over setting (Settings, `prefs`).
type carryConfig struct {
	Mode  string // support.CarryOverMode*
	Limit int    // messages above which carry_over mode resumes from the summary
}

func loadCarryConfig() carryConfig {
	cfg := carryConfig{Mode: support.CarryOverModeCarry, Limit: support.CarryOverDefaultLimit}
	if prefs, err := support.LoadPreferencesReadOnly(); err == nil {
		cfg.Mode = prefs.CarryOverModeResolved()
		cfg.Limit = prefs.CarryOverLimitMessages()
	}
	return cfg
}

// carryPlan is what an account switch decided for one chat start. Notice is the
// ONE owner-visible disclosure for the chat: it replaces the re-seed ledger and
// fresh-seed notices, which stay quiet when Handled is true.
type carryPlan struct {
	Notice   string
	Category string // CarryNoticeCategory or CarryChoiceCategory
	Seed     string // first-turn context for a chat that starts from a summary or digest
	Handled  bool   // the chat's resume was carried, replaced or cleared by this plan
}

// planAccountResume handles a resume id the active account cannot see but a
// sibling account still holds. Each account has its own CLAUDE_CONFIG_DIR, so
// without this `--resume <id>` misses after an account switch and the spawn
// silently falls back to a fresh session (the Admiral conversation was lost
// this way on 2026-11-27, then every open chat; mission m-ee802714).
//
// Every chat is carried, not only the Admiral. By carry_over_mode:
//
//	carry_over (default): COPY the transcript and its sidecar folder into the
//	  active account (never move: the original stays as the backup) and resume it
//	  with --fork, so the copy is frozen and the chat gets a new id. Above the
//	  size limit it resumes from the session's last compaction summary instead;
//	  with no summary it falls back to the fresh-chat seed.
//	full: always copy and fork, whatever the size.
//	digest: never copy; start from a digest of the session.
//	never: copy nothing and seed nothing across accounts; the chat starts
//	  fresh and the notice says so.
//
// Nothing is copied when the id lives under several accounts with different
// content, when the target already holds different content, or when the chat is
// Incognito or in strict privacy; the notice says why and offers the choice.
// It returns a zero plan when nothing applies (the id is visible to the active
// account, or no account has it, which the missing-session fallback discloses).
func planAccountResume(opts *ChatOpts, profiles []agentaccount.Profile, cfg carryConfig) carryPlan {
	if opts.ResumeID == "" || opts.ResumeID == ResumeLatest {
		return carryPlan{}
	}
	dirs := resumeCandidateDirs(opts.WorkingDir)
	if own, _ := claude.CheckOwnership(opts.AgentHome, dirs, opts.ResumeID); own != claude.OwnershipMissing {
		return carryPlan{}
	}
	self := ""
	if root, err := claude.MatrixProjectsRoot(opts.AgentHome); err == nil {
		self = filepath.Dir(root)
	}
	var homes []string
	names := map[string]string{}
	to := opts.Account
	for _, p := range profiles {
		if p.Home == "" {
			continue
		}
		h := filepath.Clean(p.Home)
		if h == self {
			to = p.Name
			continue
		}
		homes = append(homes, h)
		names[h] = p.Name
	}
	found := claude.FindInHomes(homes, dirs, opts.ResumeID)
	if len(found) == 0 {
		return carryPlan{}
	}
	if to == "" {
		to = "default"
	}
	if cfg.Mode == support.CarryOverModeNever {
		opts.ResumeID = ""
		return carryPlan{Handled: true, Category: CarryChoiceCategory, Notice: fmt.Sprintf(
			"This session belongs to your %q account. Carry-over is set to never, so nothing was copied or carried and this chat started fresh. Switch back to %q to resume it.",
			names[found[0].Home], names[found[0].Home])}
	}
	id := opts.ResumeID
	short := id[:min(8, len(id))]

	// Copies with identical bytes are one session; differing copies are ambiguous.
	sort.SliceStable(found, func(i, j int) bool { return names[found[i].Home] < names[found[j].Home] })
	distinct := []claude.SessionLocation{found[0]}
	for _, f := range found[1:] {
		same := false
		for _, d := range distinct {
			if claude.SameTranscript(d.Path, f.Path) {
				same = true
				break
			}
		}
		if !same {
			distinct = append(distinct, f)
		}
	}
	if len(distinct) > 1 {
		var accts []string
		for _, d := range distinct {
			accts = append(accts, strconv.Quote(names[d.Home]))
		}
		opts.ResumeID = ""
		return carryPlan{Handled: true, Category: CarryChoiceCategory, Notice: fmt.Sprintf(
			"This session (%s) exists under more than one account (%s) with different content, so I did not guess which to carry. Switch the tab to the account you used for it, or keep chatting here in a new session.",
			short, strings.Join(accts, ", "))}
	}
	src := distinct[0]
	from := names[src.Home]
	msgs := claude.MessageCount(src.Path)
	size := int64(0)
	if fi, err := os.Stat(src.Path); err == nil {
		size = fi.Size()
	}

	if ChatPrivacy(*opts) != PrivacyStandard {
		opts.ResumeID = ""
		return carryPlan{Handled: true, Category: CarryChoiceCategory, Notice: fmt.Sprintf(
			"This session belongs to your %q account. %s mode does not copy sessions between accounts, so this chat started fresh. Switch back to %q to resume it.",
			from, ChatPrivacy(*opts), from)}
	}

	over := msgs > cfg.Limit || size > carryOverMaxBytes
	if cfg.Mode == support.CarryOverModeDigest || (cfg.Mode != support.CarryOverModeFull && over) {
		return summaryPlan(opts, src, from, id, msgs, cfg, over)
	}

	if _, err := claude.CarryOver(src, opts.AgentHome, opts.WorkingDir); err != nil {
		opts.ResumeID = ""
		if errors.Is(err, claude.ErrCarryConflict) {
			return carryPlan{Handled: true, Category: CarryChoiceCategory, Notice: fmt.Sprintf(
				"The %q account already holds a different copy of this session, so I did not overwrite it. Switch the tab to %q to resume it, or keep chatting here in a new session.", to, from)}
		}
		log.Warnf("RESUME-CARRYOVER failed project=%s session=%s: %v", opts.Project, short, err)
		return carryPlan{Handled: true, Category: CarryChoiceCategory, Notice: fmt.Sprintf(
			"Could not copy this session from your %q account (%v), so this chat started fresh. The original is untouched; switch back to %q to resume it.", from, err, from)}
	}
	opts.Fork = true
	log.Infof("RESUME-CARRYOVER project=%s session=%s from=%s to=%s messages=%d", opts.Project, short, from, to, msgs)
	return carryPlan{Handled: true, Category: CarryNoticeCategory, Notice: fmt.Sprintf(
		"Continued from your %q session (%s). Copied to %q; the original stays under %q as a backup.",
		from, messageCount(msgs), to, from)}
}

// summaryPlan starts the chat from the session's last compaction summary (or a
// digest of it) instead of its full history. With no summary to carry it falls
// back to the fresh-chat seed, and says so.
func summaryPlan(opts *ChatOpts, src claude.SessionLocation, from, id string, msgs int, cfg carryConfig, over bool) carryPlan {
	opts.ResumeID = ""
	why := fmt.Sprintf("over the limit of %s", formatInt(cfg.Limit))
	if !over {
		why = "digest mode"
	}
	_, hasSummary := claude.LastCompactSummaryTail(src.Path, 16<<20)
	if hasSummary || cfg.Mode == support.CarryOverModeDigest {
		if seed := reseed.ContinuationSeed(id, src.Path); seed != "" {
			head := "Resumed from its summary"
			if !hasSummary {
				head = "Started from a digest of its last exchanges"
			}
			return carryPlan{Handled: true, Category: CarryNoticeCategory, Seed: seed, Notice: fmt.Sprintf(
				"%s (%s, %s). The full session stays under your %q account.", head, messageCount(msgs), why, from)}
		}
	}
	text, note := freshStartSeed("claude", *opts, true, id)
	p := carryPlan{Handled: true, Category: CarryNoticeCategory, Seed: text}
	p.Notice = fmt.Sprintf("Your %q session (%s, %s) has no summary to carry, so this chat started fresh. ", from, messageCount(msgs), why)
	if note != "" {
		p.Notice += note
	} else {
		p.Notice += fmt.Sprintf("The full session stays under %q.", from)
	}
	return p
}

// planProviderAccountResume is the non-Claude counterpart. Codex and Gemini keep
// each account's transcripts in that account's own home and expose no verified
// way to resume a copy, so the session is NOT copied: the chat starts fresh with
// the titles-only fresh-chat seed (no transcript text crosses a provider) and the
// notice says so. It applies only when the active account cannot see the id but a
// sibling account can.
func planProviderAccountResume(provider string, opts *ChatOpts) carryPlan {
	if opts.ResumeID == "" || opts.ResumeID == ResumeLatest || (provider != "codex" && provider != "gemini") {
		return carryPlan{}
	}
	dirs := resumeCandidateDirs(opts.WorkingDir)
	check := func(home string) bool {
		if provider == "codex" {
			o, _ := codex.CheckOwnership(home, dirs, opts.ResumeID)
			return o == codex.OwnershipAllowed
		}
		o, _ := gemini.CheckOwnership(home, dirs, opts.ResumeID)
		return o == gemini.OwnershipAllowed
	}
	if check(opts.AgentHome) {
		return carryPlan{}
	}
	profiles, err := agentaccount.StorageProfiles(provider)
	if err != nil {
		return carryPlan{}
	}
	self := filepath.Clean(opts.AgentHome)
	for _, p := range profiles {
		if p.Home == "" || filepath.Clean(p.Home) == self || !check(p.Home) {
			continue
		}
		opts.ResumeID = ""
		label := strings.ToUpper(provider[:1]) + provider[1:]
		return carryPlan{Handled: true, Category: CarryNoticeCategory, Notice: fmt.Sprintf(
			"This %s session was recorded under your %q account and its transcript is not copied between accounts, so this chat started fresh. ", label, p.Name)}
	}
	return carryPlan{}
}

// messageCount renders "412 messages" with a thousands separator.
func messageCount(n int) string {
	if n == 1 {
		return "1 message"
	}
	return formatInt(n) + " messages"
}

func formatInt(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}
