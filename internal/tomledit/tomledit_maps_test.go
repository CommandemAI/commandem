package tomledit

import (
	"strings"
	"testing"
)

// --- stringValueComment ------------------------------------------------

func TestStringValueCommentCases(t *testing.T) {
	cases := []struct {
		name, line, want string
	}{
		{"no comment", `name = "value"`, ""},
		{"trailing comment", `name = "value"  # keep me`, "  # keep me"},
		{
			// A '#' inside the string literal is part of the value, not a
			// comment start -- it must not be extracted.
			"hash inside quotes is not a comment",
			`name = "pound#value"`,
			"",
		},
		{
			// Once a REAL '#' outside quotes starts the comment, everything
			// after it -- including quotes and hashes -- is comment text,
			// per TOML (a comment runs to end of line).
			"hash and quotes after the real comment start",
			`name = "value" # with "quoted # hash" inside`,
			` # with "quoted # hash" inside`,
		},
		{
			// An escaped quote inside the string must not be mistaken for
			// the string's closing quote.
			"escaped quote does not close the string early",
			`greeting = "say \"hi\""  # note`,
			"  # note",
		},
		{
			// An unterminated string (malformed input) must not panic; the
			// quote never closes, so no comment is ever found.
			"unterminated string never panics",
			`name = "oops`,
			"",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := stringValueComment(c.line); got != c.want {
				t.Fatalf("stringValueComment(%q) = %q, want %q", c.line, got, c.want)
			}
		})
	}
}

// --- SetStringMapInSection -----------------------------------------------

const rolesMapFixture = `# commandem.toml
name = "demo"

[monitor]
url = "http://x"

[roles]
build = "sonnet"  # pinned, do not change
review = "fable"
`

// New entries land in SORTED order (determinism), existing entries missing
// from "want" are removed, and everything outside the [roles] table -- the
// header comment, [monitor], and an unrelated key's inline comment -- stays
// untouched.
func TestSetStringMapInSectionAddsInSortedOrder(t *testing.T) {
	out := strings.Join(SetStringMapInSection(lines(rolesMapFixture), "roles",
		map[string]string{"build": "sonnet", "review": "fable", "charlie": "x", "alpha": "y"},
		map[string]string{"build": "sonnet", "review": "fable"}, ""), "\n")

	alphaIdx := strings.Index(out, "alpha")
	charlieIdx := strings.Index(out, "charlie")
	if alphaIdx < 0 || charlieIdx < 0 || alphaIdx > charlieIdx {
		t.Fatalf("new keys must be inserted in sorted order (alpha before charlie):\n%s", out)
	}
	want := strings.Replace(rolesMapFixture, "review = \"fable\"\n",
		"review = \"fable\"\nalpha = \"y\"\ncharlie = \"x\"\n", 1)
	if out != want {
		t.Fatalf("unrelated content changed.\ngot:\n%s\nwant:\n%s", out, want)
	}
}

// Updating a value preserves that line's inline comment; a value removed
// from "want" disappears entirely. Content outside [roles] is untouched.
func TestSetStringMapInSectionUpdatesPreservingCommentAndRemoves(t *testing.T) {
	out := strings.Join(SetStringMapInSection(lines(rolesMapFixture), "roles",
		map[string]string{"build": "opus"},
		map[string]string{"build": "sonnet", "review": "fable"}, ""), "\n")

	if !strings.Contains(out, `build = "opus"  # pinned, do not change`) {
		t.Fatalf("inline comment was not preserved across the update:\n%s", out)
	}
	if strings.Contains(out, "review") {
		t.Fatalf("review should have been removed (absent from want):\n%s", out)
	}
	if !strings.Contains(out, "[monitor]") || !strings.Contains(out, "# commandem.toml") {
		t.Fatalf("unrelated content was clobbered:\n%s", out)
	}
}

// A no-op call (want == have) must not touch the file at all.
func TestSetStringMapInSectionNoOpWhenUnchanged(t *testing.T) {
	src := lines(rolesMapFixture)
	out := SetStringMapInSection(src, "roles",
		map[string]string{"build": "sonnet", "review": "fable"},
		map[string]string{"build": "sonnet", "review": "fable"}, "")
	if strings.Join(out, "\n") != strings.Join(src, "\n") {
		t.Fatalf("SetStringMapInSection mutated the file when want == have")
	}
}

// --- SetIntMapInSection --------------------------------------------------

const thresholdsFixture = `# commandem.toml
name = "demo"

[limits.near.thresholds]
warn = 80
`

// An existing key is updated IN PLACE (keeping its original position); a
// brand-new key is appended after it. Sorted-insertion order governs only
// among newly-appended keys, never keys that already existed.
func TestSetIntMapInSectionAddsUpdatesAndRemoves(t *testing.T) {
	out := strings.Join(SetIntMapInSection(lines(thresholdsFixture), "limits.near.thresholds",
		map[string]int{"warn": 90, "crit": 95},
		map[string]int{"warn": 80}, ""), "\n")

	want := strings.Replace(thresholdsFixture, "warn = 80\n", "warn = 90\ncrit = 95\n", 1)
	if out != want {
		t.Fatalf("got:\n%s\nwant:\n%s", out, want)
	}
}

func TestSetIntMapInSectionRemovesKeyDroppingEmptyHeader(t *testing.T) {
	out := strings.Join(SetIntMapInSection(lines(thresholdsFixture), "limits.near.thresholds",
		map[string]int{}, map[string]int{"warn": 80}, ""), "\n")
	if strings.Contains(out, "[limits.near.thresholds]") {
		t.Fatalf("empty section header should have been dropped:\n%s", out)
	}
	if !strings.Contains(out, "# commandem.toml") || !strings.Contains(out, `name = "demo"`) {
		t.Fatalf("unrelated top-level content clobbered:\n%s", out)
	}
}
