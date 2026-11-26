package teambrief

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"strings"
)

// RenderOptions tunes one render. MaxChars is the total cap on the rendered
// text: 0 means DefaultMaxChar; values above MaxTotalChars are refused. The
// preference range (2,000 to 16,000) is enforced where the pref is read; a
// pool entry may pass a lower cap here.
type RenderOptions struct {
	MaxChars int
}

// sectionTags are the tag names authored text may not reproduce.
var sectionTags = []string{
	"commandem_orders", "role", "lead_role", "objective", "instruction_details",
	"scope", "team", "gates", "comms", "useful_skills_tools_mcp",
	"report", "did", "checked", "not_checked", "next",
}

// tagLike matches `<` (tolerating spaces, `/` and case) followed by a name
// from sectionTags. Other angle brackets (List<string>, a < b) pass through.
var tagLike = regexp.MustCompile(`(?i)<([\s/]*(?:` + strings.Join(sectionTags, "|") + `))\b`)

// escape rewrites the `<` of any tag-like sequence to &lt; so authored text
// cannot close a section early or open a fake one.
func escape(s string) string {
	return tagLike.ReplaceAllString(s, "&lt;$1")
}

const idPrefix = "tb-"

// idAttr is the placeholder-free form of the opening tag used to compute the
// ID: the hash covers the text as rendered WITHOUT the id attribute.
func openTag(id string) string {
	if id == "" {
		return `<commandem_orders version="1">`
	}
	return `<commandem_orders version="1" id="` + id + `">`
}

func hashID(textWithoutID string) string {
	sum := sha256.Sum256([]byte(textWithoutID))
	return idPrefix + hex.EncodeToString(sum[:])[:12]
}

// TextID returns the ID a rendered text carries and whether it verifies:
// ok is true only when the id attribute equals the hash of the text with that
// attribute removed. A receipt can therefore prove which bytes a lane got.
func TextID(text string) (id string, ok bool) {
	m := regexp.MustCompile(`^<commandem_orders version="1" id="(tb-[0-9a-f]{12})">`).FindStringSubmatch(text)
	if m == nil {
		return "", false
	}
	id = m[1]
	bare := openTag("") + strings.TrimPrefix(text, openTag(id))
	return id, hashID(bare) == id
}

const (
	gateDeliverable = "run it on the unchanged base first and report that it fails; then make it pass; passing alone is not verified"
	gateInvariant   = "must hold before and after"
	noGates         = "none: this task has no check, so its result can be reported but never graded verified"
	reportSkeleton  = "closing report, exactly this shape:\n" +
		"<report status=\"done|blocked|partial\">\n" +
		"<did>what you changed</did>\n" +
		"<checked>gate id: what you ran and saw</checked>\n" +
		"<not_checked>what you did not check</not_checked>\n" +
		"<next>what should happen next</next>\n" +
		"</report>"
)

func moreLine(n int, squadronID string) string {
	if squadronID != "" {
		return fmt.Sprintf("and %d more: commandem squadron show %s", n, squadronID)
	}
	return fmt.Sprintf("and %d more", n)
}

func refLine(r Ref) string {
	s := r.Kind + ": " + r.Value
	if r.Note != "" {
		s += " (" + r.Note + ")"
	}
	return s
}

func section(sb *strings.Builder, tag, body string) {
	if !strings.Contains(body, "\n") {
		sb.WriteString("<" + tag + ">" + body + "</" + tag + ">\n")
		return
	}
	sb.WriteString("<" + tag + ">\n" + body + "\n</" + tag + ">\n")
}

// dash keeps team columns in fixed positions when a value is unset.
func dash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}

// Render validates b and returns the prompt text, byte-identical for every
// engine. The brief's ID field is ignored: the ID is computed from the text
// and written into the opening tag. CreatedAt, Author and Provenance are
// bookkeeping and never appear in the text. Over-cap authored fields and an
// over-cap total are refused, never truncated; computed lists (team,
// references) truncate with a pointer to the full list.
func Render(b Brief, opt RenderOptions) (string, error) {
	max := opt.MaxChars
	if max == 0 {
		max = DefaultMaxChar
	}
	if max < 0 || max > MaxTotalChars {
		return "", fieldErr("max_chars", "%d is outside 1 to %d", max, MaxTotalChars)
	}
	if err := b.Validate(); err != nil {
		return "", err
	}
	var sb strings.Builder
	sb.WriteString(openTag("") + "\n")

	id := b.Identity
	role := id.Role
	if role == "" {
		role = "agent"
	}
	where := ""
	if id.SquadronID != "" {
		where += " in squadron " + id.SquadronID
	}
	if id.MissionRef != "" {
		where += " for Mission " + id.MissionRef
	}
	if id.TaskRef != "" {
		where += " task " + id.TaskRef
	}
	meta := []string{}
	if id.MemberID != "" {
		meta = append(meta, "member "+id.MemberID)
	}
	if id.PersonaRole != "" {
		meta = append(meta, "persona "+id.PersonaRole)
	}
	if id.Tier != "" {
		meta = append(meta, "tier: "+id.Tier)
	}
	line := role
	if len(meta) > 0 {
		line += " (" + strings.Join(meta, ", ") + ")"
	}
	section(&sb, "role", escape(line+where))

	if l := id.Lead; l != nil {
		lr := l.Role
		if lr == "" {
			lr = "lead"
		}
		s := lr
		if l.ID != "" {
			s += ` "` + l.ID + `"`
		}
		if l.Channel != "" {
			s += " (reports via " + strings.ReplaceAll(l.Channel, "_", " ") + ")"
		}
		section(&sb, "lead_role", escape(s))
	}

	section(&sb, "objective", escape(b.Objective))

	var det []string
	if c := strings.TrimSpace(b.Details.Context); c != "" {
		det = append(det, escape(c))
	}
	for _, r := range b.Details.Inputs {
		det = append(det, escape("input "+refLine(r)))
	}
	refs := b.Details.References
	extra := 0
	if len(refs) > MaxListItems {
		extra = len(refs) - MaxListItems
		refs = refs[:MaxListItems]
	}
	for _, r := range refs {
		det = append(det, escape("reference "+refLine(r)))
	}
	if extra > 0 {
		det = append(det, moreLine(extra, id.SquadronID))
	}
	if len(det) > 0 {
		section(&sb, "instruction_details", strings.Join(det, "\n"))
	}

	ro := "no"
	if b.Scope.ReadOnly {
		ro = "yes"
	}
	var sc []string
	if len(b.Scope.Do) > 0 {
		sc = append(sc, "do: "+escape(strings.Join(b.Scope.Do, "; ")))
	}
	if len(b.Scope.DoNot) > 0 {
		sc = append(sc, "do not: "+escape(strings.Join(b.Scope.DoNot, "; ")))
	}
	if len(b.Scope.Paths) > 0 {
		sc = append(sc, "paths: "+escape(strings.Join(b.Scope.Paths, ", ")))
	}
	sc = append(sc, "read-only: "+ro)
	section(&sb, "scope", strings.Join(sc, "\n"))

	if len(b.Team) > 0 {
		team := b.Team
		more := 0
		if len(team) > MaxListItems {
			more = len(team) - MaxListItems
			team = team[:MaxListItems]
		}
		var lines []string
		for _, t := range team {
			l := "- " + dash(t.ID) + " | " + dash(t.Role) + " | " + dash(t.Agent) + " | " + dash(t.Relation)
			if t.Ask != "" {
				l += " | " + t.Ask
			}
			lines = append(lines, escape(l))
		}
		if more > 0 {
			lines = append(lines, moreLine(more, id.SquadronID))
		}
		section(&sb, "team", strings.Join(lines, "\n"))
	}

	if len(b.Gates) == 0 {
		section(&sb, "gates", noGates)
	} else {
		var lines []string
		for _, g := range b.Gates {
			words := gateInvariant
			if g.Class == "deliverable" {
				words = gateDeliverable
			}
			bf := g.BaseFail
			if bf == "" {
				bf = "unknown"
			}
			lines = append(lines, escape(fmt.Sprintf("- %s | %s | %s | base: %s | %s", g.ID, g.Command, g.Class, bf, words)))
		}
		section(&sb, "gates", strings.Join(lines, "\n"))
	}

	c := b.Comms
	cl := "to: " + c.To + " | channel: " + c.Channel
	if len(c.When) > 0 {
		cl += " | when: " + strings.Join(c.When, ", ")
	}
	body := escape(cl)
	if c.Format == "" || c.Format == ReportFormat {
		body += "\n" + reportSkeleton
	}
	section(&sb, "comms", body)

	if len(b.Tools) > 0 {
		var lines []string
		for _, t := range b.Tools {
			lines = append(lines, escape("- "+t))
		}
		section(&sb, "useful_skills_tools_mcp", strings.Join(lines, "\n"))
	}
	sb.WriteString("</commandem_orders>\n")

	bare := sb.String()
	newID := hashID(bare)
	out := strings.Replace(bare, openTag(""), openTag(newID), 1)
	if n := chars(out); n > max {
		return "", fieldErr("total", "rendered text is %d characters, over the %d cap; shorten authored fields (nothing is truncated for you)", n, max)
	}
	return out, nil
}
