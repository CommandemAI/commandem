package recipehub

// The SKILL registry kind -- the third artifact the marketplace serves, beside
// recipes (recipehub.go) and plugins (plugin.go). A skill is a .claude/skills
// package (SKILL.md + an optional eval.toml measurement contract), moderated
// like a recipe: it lands PENDING and is installable only once approved. It is
// stored in its own index (skills.json) so the three kinds never collide.
//
// The differentiator over a plain pile is the additive Verdict: an admin-set,
// per-model MEASURED lift (from `commandem measure --skill`) that the storefront
// ranks by. It is omitempty -- an unmeasured skill is still valid, just shown as
// "measurable" rather than carrying a verdict.

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/CommandemAI/commandem/internal/store"
	"github.com/CommandemAI/commandem/internal/wiretime"
)

// SkillVerdict is a measured lift record for one model, mirroring the
// internal/ctxeval Stat fields the measure harness produces.
type SkillVerdict struct {
	Model      string    `json:"model"`
	Delta      float64   `json:"delta_pts"`  // with-rate minus without-rate, in points
	Verdict    string    `json:"verdict"`    // HELPS | INERT | HURTS | UNDERPOWERED | NO-DATA
	Pairs      int       `json:"pairs"`      // discordant pairs (the McNemar n)
	CtxTokens  int       `json:"ctx_tokens"` // the skill's context tax
	MeasuredAt time.Time `json:"measured_at"`
}

// SkillEntry is one submitted skill. Additive to the recipe/plugin entries; a
// separate index keeps the kinds isolated.
type SkillEntry struct {
	Slug              string        `json:"slug"`
	Description       string        `json:"description"`
	SkillMD           string        `json:"skill_md"`       // the SKILL.md, served on install
	Eval              string        `json:"eval,omitempty"` // eval.toml (the measurable contract)
	Submitter         string        `json:"submitter,omitempty"`
	SubmitterVerified bool          `json:"submitter_verified,omitempty"`
	Status            Status        `json:"status"`
	SubmittedAt       time.Time     `json:"submitted_at"`
	ModeratedAt       time.Time     `json:"moderated_at,omitempty"`
	Downloads         int           `json:"downloads"`
	RejectNote        string        `json:"reject_note,omitempty"`
	Verdict           *SkillVerdict `json:"verdict,omitempty"`
}

// MarshalJSON omits ModeratedAt when zero -- the struct tag already said
// `,omitempty`, which never fires for a plain time.Time field.
func (s SkillEntry) MarshalJSON() ([]byte, error) {
	type wire SkillEntry
	return json.Marshal(struct {
		wire
		ModeratedAt *time.Time `json:"moderated_at,omitempty"`
	}{
		wire:        wire(s),
		ModeratedAt: wiretime.Ptr(s.ModeratedAt),
	})
}

// Measurable reports whether the skill declares an eval (the measured-DB gate).
func (e SkillEntry) Measurable() bool { return strings.TrimSpace(e.Eval) != "" }

func (s *Store) skillIndexPath() string { return filepath.Join(s.dir, "skills.json") }

func (s *Store) loadSkills() (map[string]SkillEntry, error) {
	data, err := os.ReadFile(s.skillIndexPath())
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return map[string]SkillEntry{}, nil
		}
		return nil, err
	}
	var m map[string]SkillEntry
	if err := json.Unmarshal(data, &m); err != nil {
		if _, qerr := store.QuarantineCorrupt(s.skillIndexPath()); qerr == nil {
			return map[string]SkillEntry{}, nil
		}
		return nil, fmt.Errorf("recipehub: parse skills index: %w", err)
	}
	if m == nil {
		m = map[string]SkillEntry{}
	}
	return m, nil
}

func (s *Store) saveSkills(m map[string]SkillEntry) error {
	data, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return err
	}
	return store.WriteAtomic(s.skillIndexPath(), data, 0o644)
}

func (s *Store) mutateSkills(fn func(m map[string]SkillEntry) error) error {
	return store.WithLock(s.skillIndexPath(), func() error {
		m, err := s.loadSkills()
		if err != nil {
			return err
		}
		if err := fn(m); err != nil {
			return err
		}
		return s.saveSkills(m)
	})
}

// SubmitSkill records a new skill submission (or re-submits a slug back into the
// queue). It parses the description from the SKILL.md frontmatter server-side,
// always lands PENDING, and preserves a prior download count. now is injected
// for tests.
func (s *Store) SubmitSkill(name, skillMD, eval, submitter string, verified bool, now time.Time) (SkillEntry, error) {
	slug := sanitizeSlug(name)
	if slug == "" {
		return SkillEntry{}, errors.New("skill name is required")
	}
	if strings.TrimSpace(skillMD) == "" {
		return SkillEntry{}, errors.New("SKILL.md body is required")
	}
	desc := skillDescription(skillMD)
	var out SkillEntry
	err := s.mutateSkills(func(m map[string]SkillEntry) error {
		e := SkillEntry{
			Slug:              slug,
			Description:       desc,
			SkillMD:           skillMD,
			Eval:              strings.TrimSpace(eval),
			Submitter:         strings.TrimSpace(submitter),
			SubmitterVerified: verified,
			Status:            StatusPending,
			SubmittedAt:       now,
		}
		if prev, ok := m[slug]; ok {
			e.Downloads = prev.Downloads
			// Measurement describes these exact inputs. Changed content must
			// be measured again or explicitly approved as unmeasured by owner.
			if prev.SkillMD == e.SkillMD && prev.Eval == e.Eval {
				e.Verdict = prev.Verdict
			}
		}
		m[slug] = e
		out = e
		return nil
	})
	return out, err
}

// ErrUnmeasuredSkill is the publish gate (measured skills DB, phase 296b):
// approving an UNMEASURED or measured-HURTS skill needs an explicit override,
// the plugin-lint --override-lint precedent -- moderation fatigue must not
// rubber-stamp a skill the measurement pipeline has never seen (or has seen
// hurt). INERT/UNDERPOWERED stay approvable: the storefront's honest verdict
// badge does the ranking; the gate enforces "measured, not stockpiled", it
// does not censor inert.
var ErrUnmeasuredSkill = errors.New("unmeasured skill")

// ModerateSkill approves or rejects a pending skill. Approval is gated on the
// measured verdict (see ErrUnmeasuredSkill); overrideUnmeasured lifts the gate
// explicitly. Reject is never gated.
func (s *Store) ModerateSkill(slug string, approve, overrideUnmeasured bool, note string, now time.Time) (SkillEntry, error) {
	var out SkillEntry
	err := s.mutateSkills(func(m map[string]SkillEntry) error {
		e, ok := m[slug]
		if !ok {
			return fmt.Errorf("no skill submission %q", slug)
		}
		if approve {
			if !overrideUnmeasured {
				if e.Verdict == nil {
					return fmt.Errorf("%w: %q has no measured verdict -- run `commandem measure --skill %s --execute --post`, or approve with override_unmeasured", ErrUnmeasuredSkill, slug, slug)
				}
				if e.Verdict.Verdict == "HURTS" {
					return fmt.Errorf("%w: %q measured HURTS (%+.1fpt on %s) -- approving a measured-harmful skill needs override_unmeasured", ErrUnmeasuredSkill, slug, e.Verdict.Delta, e.Verdict.Model)
				}
			}
			e.Status = StatusApproved
			e.RejectNote = ""
		} else {
			e.Status = StatusRejected
			e.RejectNote = strings.TrimSpace(note)
		}
		e.ModeratedAt = now
		m[slug] = e
		out = e
		return nil
	})
	return out, err
}

// SetSkillVerdict records a measured verdict on a skill (admin action, from
// `commandem measure --skill`). Additive: it never changes moderation state.
func (s *Store) SetSkillVerdict(slug string, v SkillVerdict) (SkillEntry, error) {
	var out SkillEntry
	err := s.mutateSkills(func(m map[string]SkillEntry) error {
		e, ok := m[slug]
		if !ok {
			return fmt.Errorf("no skill %q", slug)
		}
		vc := v
		e.Verdict = &vc
		m[slug] = e
		out = e
		return nil
	})
	return out, err
}

// GetSkill returns one skill entry.
func (s *Store) GetSkill(slug string) (SkillEntry, bool, error) {
	m, err := s.loadSkills()
	if err != nil {
		return SkillEntry{}, false, err
	}
	e, ok := m[slug]
	return e, ok, nil
}

// ListSkills returns entries filtered by status (empty = any) and a free-text
// query (name/description/SKILL.md). Sorted by MEASURED LIFT first (a HELPS with
// a bigger delta ranks above an INERT/unmeasured skill), then downloads, then
// name -- the "measured, not piled" ranking made concrete.
func (s *Store) ListSkills(status Status, query string) ([]SkillEntry, error) {
	m, err := s.loadSkills()
	if err != nil {
		return nil, err
	}
	q := strings.ToLower(strings.TrimSpace(query))
	var out []SkillEntry
	for _, e := range m {
		if status != "" && e.Status != status {
			continue
		}
		if q != "" && !skillMatches(e, q) {
			continue
		}
		out = append(out, e)
	}
	sort.Slice(out, func(i, j int) bool {
		li, lj := skillRank(out[i]), skillRank(out[j])
		if li != lj {
			return li > lj
		}
		if out[i].Downloads != out[j].Downloads {
			return out[i].Downloads > out[j].Downloads
		}
		return out[i].Slug < out[j].Slug
	})
	return out, nil
}

// skillRank scores an entry for the measured-first ordering: a confirmed HELPS
// ranks by its delta; everything else sorts below any HELPS.
func skillRank(e SkillEntry) float64 {
	if e.Verdict != nil && e.Verdict.Verdict == "HELPS" {
		return e.Verdict.Delta // positive points
	}
	return -1 // unmeasured / inert / underpowered all rank below any confirmed help
}

func skillMatches(e SkillEntry, q string) bool {
	return strings.Contains(strings.ToLower(e.Slug), q) ||
		strings.Contains(strings.ToLower(e.Description), q) ||
		strings.Contains(strings.ToLower(e.SkillMD), q)
}

// IncSkillDownload bumps an approved skill's counter and returns its SKILL.md.
func (s *Store) IncSkillDownload(slug string) (SkillEntry, error) {
	var out SkillEntry
	err := s.mutateSkills(func(m map[string]SkillEntry) error {
		e, ok := m[slug]
		if !ok {
			return fmt.Errorf("no skill %q", slug)
		}
		if e.Status != StatusApproved {
			return fmt.Errorf("skill %q is not approved", slug)
		}
		e.Downloads++
		m[slug] = e
		out = e
		return nil
	})
	return out, err
}

// skillDescription pulls the `description:` value from a SKILL.md YAML
// frontmatter, joining a folded/literal block scalar. Narrow by design -- no
// YAML dependency, matching the internal/skill + gallery parsers.
func skillDescription(md string) string {
	if !strings.HasPrefix(md, "---") {
		return ""
	}
	end := strings.Index(md[3:], "\n---")
	if end < 0 {
		return ""
	}
	lines := strings.Split(md[3:3+end], "\n")
	for i, ln := range lines {
		if !strings.HasPrefix(ln, "description:") {
			continue
		}
		v := strings.TrimSpace(strings.TrimPrefix(ln, "description:"))
		if v == ">" || v == ">-" || v == "|" || v == "|-" {
			var parts []string
			for _, cont := range lines[i+1:] {
				if cont != "" && !strings.HasPrefix(cont, " ") && !strings.HasPrefix(cont, "\t") {
					break
				}
				if t := strings.TrimSpace(cont); t != "" {
					parts = append(parts, t)
				}
			}
			return strings.Join(parts, " ")
		}
		return strings.Trim(v, `"'`)
	}
	return ""
}

// PackageSHA256 is the content identity of the package the install endpoint
// serves: sha256 over each file's relative name, a NUL, its bytes and a NUL,
// files in sorted order (SKILL.md, then eval.toml when non-blank). It matches
// the CLI's hashSkillDir over the materialized package, so a client verifies
// what it wrote against what the registry attested.
func (e SkillEntry) PackageSHA256() string {
	h := sha256.New()
	add := func(name, body string) {
		io.WriteString(h, name)
		h.Write([]byte{0})
		io.WriteString(h, body)
		h.Write([]byte{0})
	}
	add("SKILL.md", e.SkillMD)
	if strings.TrimSpace(e.Eval) != "" {
		add("eval.toml", e.Eval)
	}
	return hex.EncodeToString(h.Sum(nil))
}
