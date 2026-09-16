package brief

import (
	"strings"
	"testing"
)

func TestRenderBlockContainsContract(t *testing.T) {
	b := RenderBlock("Be tidy.")
	for _, want := range []string{StartMarker, EndMarker, "commandem.toml",
		"Standing directives", "Be tidy."} {
		if !strings.Contains(b, want) {
			t.Errorf("RenderBlock missing %q", want)
		}
	}
	// Empty directives still renders a valid, marked block.
	e := RenderBlock("   ")
	if !strings.Contains(e, StartMarker) || !strings.Contains(e, EndMarker) ||
		!strings.Contains(e, "none yet") {
		t.Errorf("empty-directives block malformed: %q", e)
	}
}

// A leading HTML comment in the directives source is file-editing
// guidance (the scaffold writes one) and must NOT leak into the
// propagated block; the real directive content after it must remain.
func TestRenderBlockStripsLeadingFileComment(t *testing.T) {
	src := "<!-- editor guidance: edit this file, do not propagate me -->\n\n" +
		"## iCloud hygiene\n\nExclude churny dirs via .nosync."
	got := RenderBlock(src)
	if strings.Contains(got, "editor guidance") || strings.Contains(got, "do not propagate me") {
		t.Errorf("leading file-meta comment leaked into the block:\n%s", got)
	}
	for _, want := range []string{"iCloud hygiene", "Exclude churny dirs via .nosync."} {
		if !strings.Contains(got, want) {
			t.Errorf("real directive content lost (missing %q)", want)
		}
	}

	// Comment-only source -> no content -> placeholder, not the comment.
	only := RenderBlock("<!-- just meta, nothing else -->")
	if strings.Contains(only, "just meta") || !strings.Contains(only, "none yet") {
		t.Errorf("comment-only should yield the placeholder, got:\n%s", only)
	}

	// No leading comment -> untouched (a comment LATER stays).
	mid := RenderBlock("## Real\n\nbody <!-- inline note kept -->")
	if !strings.Contains(mid, "inline note kept") || !strings.Contains(mid, "## Real") {
		t.Errorf("non-leading comment must be preserved: %q", mid)
	}

	// Unterminated `<!--` is NOT stripped (don't swallow the whole file).
	bad := RenderBlock("<!-- oops never closed\n## Still Here\nkeep this")
	if !strings.Contains(bad, "Still Here") || !strings.Contains(bad, "keep this") {
		t.Errorf("unterminated comment must leave content intact: %q", bad)
	}
}

func TestMergeCreate(t *testing.T) {
	blk := RenderBlock("D")
	got, act := Merge("", blk)
	if act != ActionCreate || got != blk+"\n" {
		t.Errorf("empty CLAUDE.md: act=%v got=%q", act, got)
	}
	got, act = Merge("   \n\t", blk)
	if act != ActionCreate {
		t.Errorf("whitespace-only CLAUDE.md should be create, got %v", act)
	}
}

func TestMergeAppendPreservesProse(t *testing.T) {
	prose := "# My project\n\nHand-written guidance the user owns.\n"
	blk := RenderBlock("D1")
	got, act := Merge(prose, blk)
	if act != ActionAppend {
		t.Fatalf("act=%v want append", act)
	}
	if !strings.HasPrefix(got, prose) {
		t.Error("existing prose must be preserved verbatim at the top")
	}
	if !strings.Contains(got, StartMarker) || !strings.HasSuffix(got, "\n") {
		t.Error("block not appended cleanly")
	}
}

func TestMergeUpdateAndInSyncIdempotent(t *testing.T) {
	prose := "# Proj\n\nUser notes.\n"
	v1 := RenderBlock("old directive")
	withV1, act := Merge(prose, v1)
	if act != ActionAppend {
		t.Fatalf("setup: %v", act)
	}

	// Re-merging the SAME block is a no-op (idempotent).
	again, act := Merge(withV1, v1)
	if act != ActionInSync || again != withV1 {
		t.Errorf("identical re-merge must be in-sync/no-op, got %v", act)
	}

	// A changed directive updates ONLY the block; prose preserved,
	// nothing duplicated.
	v2 := RenderBlock("new directive")
	updated, act := Merge(withV1, v2)
	if act != ActionUpdate {
		t.Fatalf("act=%v want update", act)
	}
	if !strings.HasPrefix(updated, prose) {
		t.Error("prose must survive an update")
	}
	if strings.Count(updated, StartMarker) != 1 || strings.Count(updated, EndMarker) != 1 {
		t.Errorf("update must not duplicate the block: %q", updated)
	}
	if !strings.Contains(updated, "new directive") || strings.Contains(updated, "old directive") {
		t.Error("update must replace block contents, not stack them")
	}
}

func TestMergePreservesContentAfterBlock(t *testing.T) {
	blk := RenderBlock("X")
	// Block in the MIDDLE, user content after it.
	doc := "intro\n\n" + blk + "\n\n## Appendix\nuser tail\n"
	out, act := Merge(doc, RenderBlock("Y"))
	if act != ActionUpdate {
		t.Fatalf("act=%v", act)
	}
	if !strings.HasPrefix(out, "intro\n\n") || !strings.HasSuffix(out, "## Appendix\nuser tail\n") {
		t.Errorf("content before AND after the block must be byte-preserved: %q", out)
	}
}

func TestMergeMalformedMarkersRefused(t *testing.T) {
	blk := RenderBlock("D")
	for name, doc := range map[string]string{
		"start only": "a\n" + StartMarker + "\nstuff\n",
		"end only":   "a\n" + EndMarker + "\n",
		"reversed":   "a\n" + EndMarker + "\nx\n" + StartMarker + "\n",
		// F1: prose QUOTES the literal marker (e.g. CLAUDE.md/SPEC
		// documenting how `brief` works) BEFORE the real block. Blind
		// first-occurrence surgery would delete everything between the
		// prose mention and the real block. Must refuse.
		"prose quotes marker then real block": "Docs: the block is delimited by " +
			StartMarker + " ... " + EndMarker + ".\n\nuser prose here\n\n" +
			StartMarker + "\nold block\n" + EndMarker + "\n",
		"duplicate end": "x\n" + StartMarker + "\nb\n" + EndMarker + "\nmore " + EndMarker + "\n",
	} {
		got, act := Merge(doc, blk)
		if act != ActionSkip || got != doc {
			t.Errorf("%s: must be skipped & unchanged, got act=%v", name, act)
		}
	}
}

// C3: prose that QUOTES the literal markers must NOT be treated as the
// managed block -- blind surgery would delete everything between the
// prose mention and the real block. Merge refuses (ActionSkip) and
// returns the input byte-for-byte.
func TestMergeAdversarialMarkerInProse(t *testing.T) {
	block := RenderBlock("hello directive")

	// (a) Prose mentions the start marker, plus a real managed block:
	// two start markers -> ambiguous -> refuse, preserve.
	existing := "# My notes\n\nI use " + StartMarker + " to delimit the block.\n\n" +
		StartMarker + "\nold managed body\n" + EndMarker + "\n"
	got, action := Merge(existing, block)
	if action != ActionSkip {
		t.Errorf("prose-quoting-marker + real block: action = %q, want ActionSkip", action)
	}
	if got != existing {
		t.Error("ActionSkip must return the input unchanged (byte-for-byte)")
	}

	// (b) Prose mentions the start marker only (no end): malformed pair
	// -> also refuse, never half-write.
	proseOnly := "See " + StartMarker + " in the commandem docs.\n"
	got2, action2 := Merge(proseOnly, block)
	if action2 != ActionSkip || got2 != proseOnly {
		t.Errorf("lone prose marker: action = %q (want Skip), changed = %v", action2, got2 != proseOnly)
	}
}

// C3: a CLAUDE.md with CRLF line endings must round-trip byte-for-byte in
// the preserved (user-authored) region -- brief --apply writes into real
// committed files, so it must never silently rewrite line endings.
func TestMergeCRLFProsePreserved(t *testing.T) {
	block := RenderBlock("d")
	existing := "# Title\r\n\r\nLine one.\r\nLine two.\r\n"
	got, action := Merge(existing, block)
	if action != ActionAppend {
		t.Fatalf("action = %q, want ActionAppend", action)
	}
	// Every original byte (CRLFs included) must survive as a prefix.
	if !strings.HasPrefix(got, existing) {
		t.Errorf("CRLF prose not preserved byte-for-byte:\n got: %q", got)
	}
}

// A CLAUDE.md written with the pre-rename markers must be FOUND and upgraded to
// the current markers (the block always carries the new pair), never orphaned.
func TestMergeUpgradesLegacyMarkers(t *testing.T) {
	legacy := "# My project\n\nSome prose.\n\n" +
		legacyStartMarker + "\nold directives\n" + legacyEndMarker + "\n"
	block := StartMarker + "\nnew directives\n" + EndMarker
	out, action := Merge(legacy, block)
	if action != ActionUpdate {
		t.Fatalf("legacy block should update, got %v", action)
	}
	if strings.Contains(out, legacyStartMarker) {
		t.Errorf("legacy marker should be replaced by the new one:\n%s", out)
	}
	if !strings.Contains(out, StartMarker) || !strings.Contains(out, "new directives") {
		t.Errorf("new managed block missing:\n%s", out)
	}
	if !strings.Contains(out, "Some prose.") {
		t.Errorf("user prose outside the block must be preserved:\n%s", out)
	}
}
