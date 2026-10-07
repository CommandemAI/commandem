package tomledit

import (
	"reflect"
	"strings"
	"testing"
)

// --- top-level key editing --------------------------------------------------

const topLevelFixture = `# commandem.toml for demo project
# name identifies the registered project.
name = "demo"
check_command = "go test ./..." # keep this comment

[monitor]
url = "http://localhost:1234"

# >>> commandem roadmap (managed) >>>
[[phase]]
  title = "Ship it"
  status = "now"
# <<< commandem roadmap <<<
`

func TestBoundFindsFirstSectionHeader(t *testing.T) {
	src := lines(topLevelFixture)
	got := Bound(src)
	if src[got] != "[monitor]" {
		t.Fatalf("Bound landed on line %d = %q, want [monitor]", got, src[got])
	}
}

func TestBoundWithNoSectionsReturnsLen(t *testing.T) {
	src := lines("name = \"demo\"\ncheck_command = \"go test\"\n")
	if got := Bound(src); got != len(src) {
		t.Fatalf("Bound = %d, want len(lines) = %d", got, len(src))
	}
}

// A comment that happens to start with "[" must never be mistaken for a
// section header, or every commented-out section-looking line would wrongly
// truncate the top-level key region.
func TestBoundIgnoresBracketLookingComment(t *testing.T) {
	src := lines("name = \"demo\"\n# [not a real section]\ncheck_command = \"go test\"\n\n[monitor]\n")
	got := Bound(src)
	if src[got] != "[monitor]" {
		t.Fatalf("Bound landed on %q, want [monitor] (comment line wrongly treated as a header)", src[got])
	}
}

// SetKey must edit only the target line; every comment (standalone and
// inline), blank line, other section, and the managed roadmap block must
// come through byte-for-byte. This is the negative control: it fails if
// the editor ever gets sloppier and clobbers anything outside its target.
func TestSetKeyUpdatesInPlacePreservingEverythingElse(t *testing.T) {
	out := strings.Join(SetKey(lines(topLevelFixture), "check_command", EncString("go test -run Foo ./...")), "\n")
	want := strings.Replace(topLevelFixture,
		`check_command = "go test ./..." # keep this comment`,
		`check_command = "go test -run Foo ./..."`, 1)
	if out != want {
		t.Fatalf("SetKey changed more than the target line.\ngot:\n%s\nwant:\n%s", out, want)
	}
}

// A new key is inserted right after the last non-blank line of the top-level
// region, before the blank separator line that precedes the first section --
// never after it, which would wedge the key against the section header.
func TestSetKeyAppendsBeforeTrailingBlankLine(t *testing.T) {
	fixture := "name = \"demo\"\n\n[monitor]\nurl = \"http://x\"\n"
	out := SetKey(lines(fixture), "check_command", EncString("go test"))
	want := []string{`name = "demo"`, `check_command = "go test"`, "", "[monitor]", `url = "http://x"`, ""}
	if !reflect.DeepEqual(out, want) {
		t.Fatalf("got %#v\nwant %#v", out, want)
	}
}

const templateFixture = `name = "demo"
# run_command = "./default.sh" (template; set to enable)
run_command = "./start.sh"

[monitor]
url = "http://x"
`

// RemoveKey deletes only the ACTIVE assignment and must leave a commented-out
// template line with the same key completely untouched -- the documented
// contract (isActiveKeyLine vs isKeyLine) that keeps scaffolding intact.
func TestRemoveKeyLeavesCommentedTemplateIntact(t *testing.T) {
	out := strings.Join(RemoveKey(lines(templateFixture), "run_command"), "\n")
	want := strings.Replace(templateFixture, "run_command = \"./start.sh\"\n", "", 1)
	if out != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
	if !strings.Contains(out, `# run_command = "./default.sh" (template; set to enable)`) {
		t.Fatalf("commented template line was removed:\n%s", out)
	}
}

// RemoveKey on a key that never appears is a no-op: not an error, not a
// mutation.
func TestRemoveKeyNoOpWhenAbsent(t *testing.T) {
	src := lines(topLevelFixture)
	out := RemoveKey(src, "no_such_key")
	if strings.Join(out, "\n") != strings.Join(src, "\n") {
		t.Fatalf("RemoveKey mutated the file for an absent key")
	}
}

const duplicateKeyFixture = `name = "demo"
check_command = "first"
check_command = "second"

[monitor]
`

// Two active assignments of the same key is invalid TOML, but this editor
// works on raw lines rather than a validating parser, so it must not panic
// on the malformed input and must have a documented answer for which line
// wins: SetKey/RemoveKey only ever touch the FIRST match found scanning
// top-down, leaving later duplicates alone.
func TestSetKeyOnlyTouchesFirstOccurrenceOfDuplicateKey(t *testing.T) {
	out := strings.Join(SetKey(lines(duplicateKeyFixture), "check_command", EncString("updated")), "\n")
	want := strings.Replace(duplicateKeyFixture, `check_command = "first"`, `check_command = "updated"`, 1)
	if out != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
	if !strings.Contains(out, `check_command = "second"`) {
		t.Fatalf("second duplicate was lost:\n%s", out)
	}
}

func TestRemoveKeyOnlyRemovesFirstOccurrenceOfDuplicateKey(t *testing.T) {
	out := strings.Join(RemoveKey(lines(duplicateKeyFixture), "check_command"), "\n")
	want := strings.Replace(duplicateKeyFixture, "check_command = \"first\"\n", "", 1)
	if out != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
	if !strings.Contains(out, `check_command = "second"`) {
		t.Fatalf("second duplicate was lost:\n%s", out)
	}
}

// A neighboring malformed line (an unterminated string, on a DIFFERENT key)
// must not panic the editor and must be left completely untouched -- this
// package does surgical key edits on raw lines, not TOML validation, so it
// has no business "fixing" or further corrupting content it isn't asked to
// touch.
func TestSetKeyToleratesUnterminatedStringOnAnotherLine(t *testing.T) {
	fixture := "name = \"demo\nagent = \"claude\"\n\n[monitor]\n"
	out := strings.Join(SetKey(lines(fixture), "agent", EncString("codex")), "\n")
	want := strings.Replace(fixture, `agent = "claude"`, `agent = "codex"`, 1)
	if out != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
	if !strings.Contains(out, "name = \"demo\n") {
		t.Fatalf("malformed neighboring line was altered:\n%s", out)
	}
}

// --- encoding ----------------------------------------------------------

func TestEncStringEscapesSpecialCharacters(t *testing.T) {
	cases := []struct {
		name, in, want string
	}{
		{"empty", "", `""`},
		{"plain", "plain", `"plain"`},
		{"quotes", `has "quotes"`, `"has \"quotes\""`},
		{"backslash", `back\slash`, `"back\\slash"`},
		{"newline", "line\nbreak", `"line\nbreak"`},
		{"tab", "a\ttab", `"a\ttab"`},
		{"carriage-return", "a\rb", `"a\rb"`},
		{"unicode passthrough", "café", `"café"`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := EncString(c.in); got != c.want {
				t.Fatalf("EncString(%q) = %s, want %s", c.in, got, c.want)
			}
		})
	}
}

func TestEncInt(t *testing.T) {
	cases := []struct {
		in   int
		want string
	}{
		{0, "0"},
		{42, "42"},
		{-7, "-7"},
	}
	for _, c := range cases {
		if got := EncInt(c.in); got != c.want {
			t.Fatalf("EncInt(%d) = %s, want %s", c.in, got, c.want)
		}
	}
}

// --- section-scoped negative control -------------------------------------

const editRegionFixture = `# commandem.toml
name = "demo"
check_command = "go test ./..." # keep this comment

[monitor]
url = "http://localhost:1234"

[policy]
ask = ["docker push"]
deny = ["ssh"] # never lift this

# >>> commandem roadmap (managed) >>>
[[phase]]
  title = "Ship it"
  status = "now"
# <<< commandem roadmap <<<
`

// The mission's required negative control: editing ONE key in ONE section
// must leave the top-level comments, an unrelated [monitor] section, an
// inline comment on a sibling [policy] key, and the entire managed roadmap
// block byte-for-byte untouched. This fails if the editor ever gets
// sloppier and clobbers something outside its target.
func TestEditingOneSectionKeyLeavesEverythingElseByteIdentical(t *testing.T) {
	const managed = "# >>>"
	out := strings.Join(SetKeyInSection(lines(editRegionFixture), "policy", "allow", `["echo"]`, managed), "\n")
	want := strings.Replace(editRegionFixture,
		"deny = [\"ssh\"] # never lift this\n",
		"deny = [\"ssh\"] # never lift this\nallow = [\"echo\"]\n", 1)
	if out != want {
		t.Fatalf("editing [policy].allow damaged unrelated content.\ngot:\n%s\nwant:\n%s", out, want)
	}
}

// Creating a brand-new section with no managed block in the file appends it
// at EOF without disturbing any existing content.
func TestSetKeyInSectionCreatesAtEOFWhenNoManagedPrefix(t *testing.T) {
	fixture := "name = \"demo\"\n\n[monitor]\nurl = \"http://x\"\n"
	out := SetKeyInSection(lines(fixture), "limits.windows", "daily", `"50"`, "")
	want := []string{"name = \"demo\"", "", "[monitor]", "url = \"http://x\"", "", "", "[limits.windows]", "daily = \"50\""}
	if !reflect.DeepEqual(out, want) {
		t.Fatalf("got %#v\nwant %#v", out, want)
	}
}
