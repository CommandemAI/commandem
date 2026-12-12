package brief

// Per-project composition of the managed block: the ONE path that decides
// what `commandem brief --apply` writes into a project's CLAUDE.md. Both the
// brief verb and health's claudemd_brief currency check call Compose /
// ComposeForProject, so what health expects is BY CONSTRUCTION what brief
// writes. (They had drifted: health composed only the raw directives.md
// prose -- no modules, no group section -- and flagged every briefed repo
// "out of date" forever.)
//
// Two survey-driven features live here (the directive survey note (internal)):
//
//   - C5, conditional sections: directive sections that only apply to SOME
//     repos (iCloud hygiene, the OrbStack/container policy) render only
//     where a deterministic filesystem predicate says the repo qualifies.
//     Negative token cost fleet-wide -- most repos stop paying for prose
//     that cannot apply to them.
//   - C1, project lessons: the top few lessons recorded for THIS project in
//     commandem memory (the one artifact the measurement harness found to
//     HELP, +100pt both models) render as a per-project section. Only where
//     lessons exist; re-derived on every apply (stale-tolerant).

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/CommandemAI/commandem/internal/memory"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

// Facts are the deterministic, per-project applicability inputs for the
// conditional directive sections (C5). Each field derives from cheap
// filesystem checks in GatherFacts -- no git subprocess, no network, no
// model call -- so `brief --apply` stays fast across 40+ repos and the
// idempotence contract holds (same repo state -> same facts -> same block).
type Facts struct {
	// ICloud: the repo lives under iCloud, or already carries the iCloud
	// workarounds the directive prescribes. True when any of:
	//   - the working dir path contains the macOS iCloud Drive root
	//     ("/Library/Mobile Documents/"), directly or after resolving
	//     symlinks;
	//   - a top-level "<name>.nosync" entry exists (the .nosync redirect
	//     the directive teaches);
	//   - .git is a gitdir POINTER FILE whose target names ".nosync" (the
	//     directive's gitdir trick; a plain worktree/submodule pointer
	//     file does NOT count -- its target has no .nosync).
	ICloud bool
	// Containers: a container build file exists at the repo root --
	// Dockerfile, Containerfile, docker-compose.yml/.yaml,
	// compose.yml/.yaml -- or a .devcontainer dir / .devcontainer.json.
	Containers bool
}

// GatherFacts computes Facts for one project working dir. A repo whose
// applicability CHANGES (adds a Dockerfile, moves into iCloud) picks the
// matching section up on the next `brief --apply` -- facts are re-derived
// every run, never cached.
func GatherFacts(workingDir string) Facts {
	var f Facts

	const icloudRoot = "/Library/Mobile Documents/"
	if strings.Contains(workingDir, icloudRoot) {
		f.ICloud = true
	} else if resolved, err := filepath.EvalSymlinks(workingDir); err == nil &&
		strings.Contains(resolved, icloudRoot) {
		f.ICloud = true
	}
	if !f.ICloud {
		if entries, err := os.ReadDir(workingDir); err == nil {
			for _, e := range entries {
				if strings.HasSuffix(e.Name(), ".nosync") {
					f.ICloud = true
					break
				}
			}
		}
	}
	if !f.ICloud {
		gitPath := filepath.Join(workingDir, ".git")
		if fi, err := os.Lstat(gitPath); err == nil && fi.Mode().IsRegular() {
			if b, err := os.ReadFile(gitPath); err == nil {
				head := strings.TrimSpace(string(b))
				if strings.HasPrefix(head, "gitdir:") && strings.Contains(head, ".nosync") {
					f.ICloud = true
				}
			}
		}
	}

	for _, name := range []string{
		"Dockerfile", "Containerfile",
		"docker-compose.yml", "docker-compose.yaml",
		"compose.yml", "compose.yaml",
		".devcontainer", ".devcontainer.json",
	} {
		if _, err := os.Lstat(filepath.Join(workingDir, name)); err == nil {
			f.Containers = true
			break
		}
	}
	return f
}

// conditionalSection binds a directive-section HEADING pattern to the Facts
// predicate that gates it. Matching is on the heading text (lowercased) of
// top-level "## " sections in the user's directives.md prose -- the user
// keeps writing free prose; naming a section "iCloud hygiene" or
// "Container runtime: OrbStack" is what opts it into conditional rendering.
// Sections matching no entry render unconditionally, as before.
type conditionalSection struct {
	Name    string            // stable id, also the measure --costs label
	match   func(string) bool // heading (lowercased) -> is this that topic?
	applies func(Facts) bool  // does the section apply to this repo?
}

var conditionalSections = []conditionalSection{
	{
		Name:    "icloud",
		match:   func(h string) bool { return strings.Contains(h, "icloud") },
		applies: func(f Facts) bool { return f.ICloud },
	},
	{
		Name: "containers",
		match: func(h string) bool {
			return strings.Contains(h, "orbstack") ||
				strings.Contains(h, "container") ||
				strings.Contains(h, "docker")
		},
		applies: func(f Facts) bool { return f.Containers },
	},
}

// matchConditional returns the conditional entry for a heading, or nil.
func matchConditional(heading string) *conditionalSection {
	h := strings.ToLower(heading)
	for i := range conditionalSections {
		if conditionalSections[i].match(h) {
			return &conditionalSections[i]
		}
	}
	return nil
}

// proseSection is one "## " section of the directives prose (or the
// preamble before the first heading, with an empty heading).
type proseSection struct {
	heading string // heading text without the "## " prefix; "" = preamble
	text    string // full text including the heading line
}

// splitSections splits prose at top-level "## " headings. Lines inside
// fenced code blocks (```) are never treated as headings, so a directive
// quoting markdown in a fence can't be split mid-section.
func splitSections(prose string) []proseSection {
	var out []proseSection
	var buf []string
	cur := proseSection{}
	flush := func() {
		cur.text = strings.Join(buf, "\n")
		if strings.TrimSpace(cur.text) != "" {
			out = append(out, cur)
		}
		buf = nil
	}
	inFence := false
	for _, ln := range strings.Split(prose, "\n") {
		if strings.HasPrefix(strings.TrimSpace(ln), "```") {
			inFence = !inFence
		}
		if !inFence && strings.HasPrefix(ln, "## ") {
			flush()
			cur = proseSection{heading: strings.TrimSpace(strings.TrimPrefix(ln, "## "))}
		}
		buf = append(buf, ln)
	}
	flush()
	return out
}

// FilterDirectives drops the directive sections that do not apply to a
// project (C5). The prose is split at top-level "## " headings; a section
// whose heading names a conditional topic renders only where its Facts
// predicate holds. The preamble and every unmatched section always render.
// Within a kept section the user's prose is preserved byte-for-byte; only
// the whitespace BETWEEN sections is normalized to one blank line (the
// block render trims outer whitespace anyway).
func FilterDirectives(prose string, f Facts) string {
	var kept []string
	for _, s := range splitSections(prose) {
		if s.heading != "" {
			if cs := matchConditional(s.heading); cs != nil && !cs.applies(f) {
				continue
			}
		}
		kept = append(kept, strings.TrimSpace(s.text))
	}
	return strings.Join(kept, "\n\n")
}

// ConditionalSectionTexts returns the text of each conditional section
// present in prose, keyed by predicate name ("icloud", "containers"), so
// `measure --costs` can price exactly what conditional rendering saves a
// repo where the predicate is false.
func ConditionalSectionTexts(prose string) map[string]string {
	out := map[string]string{}
	for _, s := range splitSections(StripLeadingComment(prose)) {
		if s.heading == "" {
			continue
		}
		if cs := matchConditional(s.heading); cs != nil {
			if _, dup := out[cs.Name]; !dup {
				out[cs.Name] = strings.TrimSpace(s.text)
			}
		}
	}
	return out
}

// C1 budget constants (the context-audit doctrine: every always-on line is
// priced). At the cap -- MaxLessons single-line bullets of at most
// maxLessonChars -- the section costs ~150 tokens per repo, and it renders
// ONLY in repos that have lessons; an empty memory adds zero.
const (
	// MaxLessons is the per-project cap on rendered memory lessons.
	MaxLessons = 3
	// maxLessonChars bounds one rendered lesson line (word-boundary cut).
	maxLessonChars = 200
	// LessonsHeading names the C1 section (asserted by tests + e2e).
	LessonsHeading = "## Lessons from your own history"
)

// renderLessons renders the C1 section: up to MaxLessons single-line
// bullets distilled from this project's own commandem memory (newest first;
// see ProjectLessons). Empty input renders nothing.
func renderLessons(lessons []string) string {
	var lines []string
	for _, l := range lessons {
		l = strings.Join(strings.Fields(l), " ") // collapse newlines/runs
		if l == "" {
			continue
		}
		lines = append(lines, "- "+truncateAtWord(l, maxLessonChars))
		if len(lines) == MaxLessons {
			break
		}
	}
	if len(lines) == 0 {
		return ""
	}
	return LessonsHeading + "\n\nHistorical notes, not standing directives. Dates identify when notes were recorded; explicit supersessions are excluded.\n\n" + strings.Join(lines, "\n")
}

// truncateAtWord cuts s to at most max runes at a word boundary, marking
// the cut with an ellipsis. Deterministic, rune-safe.
func truncateAtWord(s string, max int) string {
	r := []rune(s)
	if len(r) <= max {
		return s
	}
	cut := string(r[:max])
	if i := strings.LastIndexByte(cut, ' '); i > 0 {
		cut = cut[:i]
	}
	return strings.TrimRight(cut, " ,;:") + " ..."
}

// ProjectLessons fetches the lesson texts rendered into a project's managed
// block (C1): the project's own memory entries, newest first, capped at
// MaxLessons. Re-derived on every `brief --apply` (stale-tolerant: a new or
// pruned lesson simply changes the next render; between memory changes the
// render is deterministic, so re-apply stays in-sync). Best-effort: a
// memory read error renders no section rather than failing brief.
func ProjectLessons(project string) []string {
	// Read the full project stream before applying the display cap so filtered
	// generator artifacts do not crowd out real lessons.
	entries, err := memory.TopForProject(project, 0)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if isGeneratedBriefSyncLesson(e.Text) {
			continue
		}
		out = append(out, "["+e.CreatedAt.UTC().Format("2006-01-02")+"; "+e.ID+"] "+e.Text)
		if len(out) == MaxLessons {
			break
		}
	}
	return out
}

func isGeneratedBriefSyncLesson(text string) bool {
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(text)), "docs(brief): sync ")
}

// ComposeInput carries everything project-specific the managed block
// depends on. Compose itself is pure (no IO) so composition is
// unit-testable; ComposeForProject is the IO-side gatherer.
type ComposeInput struct {
	Modules    ModuleConfig
	Directives string // raw directives.md source (leading guidance comment stripped here)
	GroupName  string // "" = no group section
	GroupText  string // already-stripped group prose ("" = none)
	Facts      Facts
	Lessons    []string // raw lesson texts, newest first (capped in render)
}

// Compose assembles ONE project's standing-directives content, in order:
// enabled modules, the conditionally filtered global prose, the group
// section, the project's memory lessons. It also strips the directives
// file's leading guidance comment HERE -- RenderBlock's own strip only
// fires when the comment leads the whole content, which it no longer does
// once modules render above the prose (that leak shipped ~60 wasted tokens
// into every briefed repo).
func Compose(in ComposeInput) string {
	var parts []string
	if std := strings.TrimSpace(in.Modules.RenderFor(in.Directives)); std != "" {
		parts = append(parts, std)
	}
	if p := strings.TrimSpace(FilterDirectives(StripLeadingComment(in.Directives), in.Facts)); p != "" {
		parts = append(parts, p)
	}
	if g := strings.TrimSpace(in.GroupText); g != "" && in.GroupName != "" {
		parts = append(parts, "## Group: "+in.GroupName+"\n\n"+g)
	}
	if l := renderLessons(in.Lessons); l != "" {
		parts = append(parts, l)
	}
	return strings.Join(parts, "\n\n")
}

// ComposeForProject gathers the per-project inputs (module config, facts,
// group directives, lessons) and composes the standing-directives content.
// directives is the already-loaded global directives.md source (callers own
// scaffolding + messaging); groupName may be "" (no group).
func ComposeForProject(name, workingDir, groupName, directives string) string {
	return composeForProject(name, workingDir, groupName, directives, ProjectLessons(name))
}

// ComposeForProjectWithoutLessons is the directive/module source projection.
// Automatic writers preserve each target's existing history snapshot; only an
// explicit brief --apply opts into refreshing that snapshot from memory.
func ComposeForProjectWithoutLessons(name, workingDir, groupName, directives string) string {
	return composeForProject(name, workingDir, groupName, directives, nil)
}

func composeForProject(name, workingDir, groupName, directives string, lessons []string) string {
	in := ComposeInput{
		Modules:    LoadModuleConfig(),
		Directives: directives,
		Facts:      GatherFacts(workingDir),
		Lessons:    lessons,
	}
	if groupName != "" {
		if gd := LoadGroupDirectives(groupName); gd != "" {
			in.GroupName, in.GroupText = groupName, gd
		}
	}
	return Compose(in)
}

// StripLeadingComment drops a single leading HTML comment (the editing
// guidance the directives scaffolds write) so it is never propagated into
// project CLAUDE.md files. Only the first, only if the trimmed content
// starts with it, and only when properly closed (an unterminated `<!--` is
// left as-is rather than silently swallowing the whole file).
func StripLeadingComment(s string) string {
	s = strings.TrimSpace(s)
	if strings.HasPrefix(s, "<!--") {
		if i := strings.Index(s, "-->"); i >= 0 {
			s = strings.TrimSpace(s[i+len("-->"):])
		}
	}
	return s
}

// GroupDirectivesPath is a group's own standing-directives file, stored
// beside the global one under groups/<slug>.directives.md. Propagated
// (when non-empty) into the CLAUDE.md of every project in that group,
// appended after the global directives.
func GroupDirectivesPath(groupName string) string {
	return support.Path("groups", registry.Slug(groupName)+".directives.md")
}

// LoadGroupDirectives reads a group's directives content (leading guidance
// comment stripped), or "" if the file is missing/empty. Never creates
// anything -- per-project propagation must have no side effects on a plain
// `commandem brief` (the scaffold lives on the explicit --group path).
func LoadGroupDirectives(groupName string) string {
	if groupName == "" {
		return ""
	}
	p := GroupDirectivesPath(groupName)
	if p == "" {
		return ""
	}
	b, err := os.ReadFile(p)
	if err != nil {
		return ""
	}
	return StripLeadingComment(string(b))
}
