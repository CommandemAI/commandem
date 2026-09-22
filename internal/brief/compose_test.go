package brief

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/memory"
)

// --- GatherFacts (C5 predicates: deterministic file checks only) -----------

func TestGatherFactsPlainRepo(t *testing.T) {
	f := GatherFacts(t.TempDir())
	if f.ICloud || f.Containers {
		t.Errorf("plain repo: facts = %+v, want all false", f)
	}
}

func TestGatherFactsContainers(t *testing.T) {
	for _, marker := range []string{"Dockerfile", "Containerfile",
		"docker-compose.yml", "compose.yaml", ".devcontainer.json"} {
		dir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dir, marker), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		if f := GatherFacts(dir); !f.Containers {
			t.Errorf("%s: Containers = false, want true", marker)
		}
	}
	// .devcontainer as a DIRECTORY counts too.
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".devcontainer"), 0o755); err != nil {
		t.Fatal(err)
	}
	if f := GatherFacts(dir); !f.Containers {
		t.Error(".devcontainer dir: Containers = false, want true")
	}
}

func TestGatherFactsICloud(t *testing.T) {
	// Path under the iCloud Drive root.
	root := t.TempDir()
	ic := filepath.Join(root, "Library", "Mobile Documents", "com~apple~CloudDocs", "Code", "p")
	if err := os.MkdirAll(ic, 0o755); err != nil {
		t.Fatal(err)
	}
	if f := GatherFacts(ic); !f.ICloud {
		t.Error("path under Mobile Documents: ICloud = false, want true")
	}

	// A top-level .nosync artifact (the directive's own redirect).
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, ".build.nosync"), 0o755); err != nil {
		t.Fatal(err)
	}
	if f := GatherFacts(dir); !f.ICloud {
		t.Error(".nosync entry: ICloud = false, want true")
	}

	// A gitdir POINTER FILE targeting .nosync (the directive's .git trick).
	dir2 := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir2, ".git"), []byte("gitdir: .git.nosync\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if f := GatherFacts(dir2); !f.ICloud {
		t.Error("gitdir->.nosync pointer: ICloud = false, want true")
	}

	// A plain WORKTREE pointer file must NOT count -- its target has no
	// .nosync; counting it would drag the iCloud directive into every
	// worktree checkout.
	dir3 := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir3, ".git"),
		[]byte("gitdir: /repo/.git/worktrees/spike\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if f := GatherFacts(dir3); f.ICloud {
		t.Error("worktree gitdir pointer: ICloud = true, want false")
	}
}

// --- FilterDirectives (C5 section gating) ----------------------------------

const filterProse = `Preamble line the filter must always keep.

## iCloud hygiene

Use the .nosync trick.

## Container runtime: OrbStack

Use OrbStack over Docker Desktop.

## Always applies

Keep commits small.`

func TestFilterDirectivesDropsInapplicable(t *testing.T) {
	got := FilterDirectives(filterProse, Facts{})
	for _, gone := range []string{"iCloud hygiene", ".nosync trick", "OrbStack"} {
		if strings.Contains(got, gone) {
			t.Errorf("plain-repo filter kept %q:\n%s", gone, got)
		}
	}
	for _, want := range []string{"Preamble line", "## Always applies", "Keep commits small."} {
		if !strings.Contains(got, want) {
			t.Errorf("filter dropped unconditional content %q:\n%s", want, got)
		}
	}
}

func TestFilterDirectivesKeepsApplicable(t *testing.T) {
	got := FilterDirectives(filterProse, Facts{ICloud: true})
	if !strings.Contains(got, ".nosync trick") || strings.Contains(got, "OrbStack") {
		t.Errorf("iCloud-only facts: got\n%s", got)
	}
	got = FilterDirectives(filterProse, Facts{Containers: true})
	if strings.Contains(got, ".nosync trick") || !strings.Contains(got, "OrbStack") {
		t.Errorf("containers-only facts: got\n%s", got)
	}
	// Everything applies -> every section survives, bodies intact.
	got = FilterDirectives(filterProse, Facts{ICloud: true, Containers: true})
	for _, want := range []string{"Preamble line", "Use the .nosync trick.",
		"Use OrbStack over Docker Desktop.", "Keep commits small."} {
		if !strings.Contains(got, want) {
			t.Errorf("all-facts filter lost %q:\n%s", want, got)
		}
	}
}

// A "## " line inside a fenced code block is content, not a section
// boundary -- splitting there would tear a section in half.
func TestFilterDirectivesRespectsFences(t *testing.T) {
	prose := "## Always applies\n\nExample:\n\n```\n## docker heading inside a fence\n```\n\ntail line."
	got := FilterDirectives(prose, Facts{})
	for _, want := range []string{"## docker heading inside a fence", "tail line."} {
		if !strings.Contains(got, want) {
			t.Errorf("fenced content lost %q:\n%s", want, got)
		}
	}
}

func TestConditionalSectionTexts(t *testing.T) {
	got := ConditionalSectionTexts("<!-- meta -->\n\n" + filterProse)
	if !strings.Contains(got["icloud"], ".nosync trick") {
		t.Errorf("icloud section text = %q", got["icloud"])
	}
	if !strings.Contains(got["containers"], "OrbStack") {
		t.Errorf("containers section text = %q", got["containers"])
	}
	if len(got) != 2 {
		t.Errorf("sections = %d, want 2 (%v)", len(got), got)
	}
}

// --- Compose (ordering, comment strip, lessons) ----------------------------

func TestComposeOrderAndCommentStrip(t *testing.T) {
	in := ComposeInput{
		Modules:    ModuleConfig{Secrets: Toggle{Enabled: true}},
		Directives: "<!-- guidance: never propagate me -->\n\n" + filterProse,
		GroupName:  "Personal",
		GroupText:  "GROUP_BODY",
		Facts:      Facts{Containers: true},
		Lessons:    []string{"newest lesson", "older lesson"},
	}
	got := Compose(in)
	if strings.Contains(got, "never propagate me") {
		t.Errorf("leading guidance comment leaked:\n%s", got)
	}
	order := []string{"## Secrets hygiene", "## Always applies",
		"## Group: Personal", "GROUP_BODY", LessonsHeading, "- newest lesson"}
	last := -1
	for _, want := range order {
		i := strings.Index(got, want)
		if i < 0 {
			t.Fatalf("Compose missing %q:\n%s", want, got)
		}
		if i < last {
			t.Errorf("%q out of order (index %d < %d):\n%s", want, i, last, got)
		}
		last = i
	}
	if strings.Contains(got, "iCloud") {
		t.Errorf("inapplicable section composed in:\n%s", got)
	}
}

func TestComposeEmpty(t *testing.T) {
	if got := Compose(ComposeInput{}); got != "" {
		t.Errorf("empty input should compose to empty, got %q", got)
	}
	// Group text without a group name (or vice versa) renders nothing.
	if got := Compose(ComposeInput{GroupText: "x"}); got != "" {
		t.Errorf("group text without name rendered: %q", got)
	}
}

func TestComposeLessonsCapAndShape(t *testing.T) {
	in := ComposeInput{Lessons: []string{
		"one\nwith\nnewlines", "two", "three", "four", "five",
	}}
	got := Compose(in)
	if !strings.HasPrefix(got, LessonsHeading) {
		t.Fatalf("lessons-only compose should start with the heading:\n%s", got)
	}
	bullets := 0
	for _, ln := range strings.Split(got, "\n") {
		if strings.HasPrefix(ln, "- ") {
			bullets++
		}
	}
	if bullets != MaxLessons {
		t.Errorf("rendered %d lessons, want cap %d:\n%s", bullets, MaxLessons, got)
	}
	if strings.Contains(got, "four") || strings.Contains(got, "five") {
		t.Errorf("cap exceeded:\n%s", got)
	}
	if !strings.Contains(got, "- one with newlines") {
		t.Errorf("multi-line lesson not collapsed to one line:\n%s", got)
	}

	// A long lesson is cut at a word boundary with an ellipsis.
	long := strings.Repeat("lengthyword ", 40)
	got = Compose(ComposeInput{Lessons: []string{long}})
	if !strings.Contains(got, "...") {
		t.Errorf("long lesson not truncated:\n%s", got)
	}
	for _, ln := range strings.Split(got, "\n") {
		if len([]rune(ln)) > maxLessonChars+10 {
			t.Errorf("lesson line over budget (%d runes): %q", len([]rune(ln)), ln)
		}
	}
}

// --- ComposeForProject (the IO gatherer: memory-backed lessons) ------------

func TestComposeForProjectLessons(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	base := time.Date(2026, 8, 1, 0, 0, 0, 0, time.UTC)
	seed := []memory.Entry{
		{Project: "proj", Text: "oldest lesson", CreatedAt: base},
		{Project: "proj", Text: "middle lesson", CreatedAt: base.Add(time.Hour)},
		{Project: "other", Text: "foreign lesson", CreatedAt: base.Add(2 * time.Hour)},
		{Project: "proj", Text: "newest lesson", CreatedAt: base.Add(3 * time.Hour)},
		{Project: "proj", Text: "docs(brief): sync generated mirrors", CreatedAt: base.Add(4 * time.Hour)},
	}
	for _, e := range seed {
		if _, err := memory.Add(e); err != nil {
			t.Fatal(err)
		}
	}

	got := ComposeForProject("proj", t.TempDir(), "", "## Always applies\n\nbody")
	if !strings.Contains(got, LessonsHeading) {
		t.Fatalf("lessons section missing:\n%s", got)
	}
	if !strings.Contains(got, "newest lesson") || strings.Contains(got, "foreign lesson") {
		t.Errorf("wrong lessons composed:\n%s", got)
	}
	if strings.Contains(got, "sync generated mirrors") {
		t.Errorf("generated brief sync must not feed itself back as a lesson:\n%s", got)
	}
	// Newest first.
	if strings.Index(got, "newest lesson") > strings.Index(got, "middle lesson") {
		t.Errorf("lessons not newest-first:\n%s", got)
	}

	// A project with NO lessons renders no section (C1: only where
	// relevant lessons exist).
	got = ComposeForProject("empty-proj", t.TempDir(), "", "## Always applies\n\nbody")
	if strings.Contains(got, LessonsHeading) {
		t.Errorf("empty memory should render no lessons section:\n%s", got)
	}
}
