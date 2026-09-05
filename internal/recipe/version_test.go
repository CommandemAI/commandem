package recipe

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestResearchReproBuiltin pins the reproducible-research STARTER: it ships as a
// builtin, lands in the starter category via the research- prefix, carries the
// gallery facets (including a version), and its body actually encodes the
// reproducibility quality bar (pinned env, seed, datasheet, regenerable
// results, PII/leak guard) rather than the a11y/Lighthouse bar the web starters
// carry.
func TestResearchReproBuiltin(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	r, err := Get("research-repro")
	if err != nil {
		t.Fatalf("research-repro builtin missing: %v", err)
	}
	if !r.Builtin {
		t.Error("research-repro should be a builtin")
	}
	if r.Category != CategoryStarter {
		t.Errorf("research-repro category = %q, want starter", r.Category)
	}
	if r.Stack != "python" || r.Level == "" || len(r.Tags) == 0 {
		t.Errorf("research-repro facets = tags:%v stack:%q level:%q", r.Tags, r.Stack, r.Level)
	}
	if r.Version != "1.0.0" {
		t.Errorf("research-repro version = %q, want 1.0.0", r.Version)
	}
	// The reproducibility bar -- each phrase must appear (case-insensitive) so a
	// future edit can't silently drop a leg of it.
	body := strings.ToLower(Render(r.Template, Vars{Project: "study", CWD: "/tmp/study", Input: "the question"}))
	for _, want := range []string{
		"lockfile",   // pinned environment
		"seed",       // seeded randomness
		"regenerate", // one command regenerates results
		"datasheet",  // datasheet for datasets / provenance
		"pii",        // PII / human-subjects guard
		"reproducib", // the stated bar
	} {
		if !strings.Contains(body, want) {
			t.Errorf("research-repro body missing reproducibility marker %q", want)
		}
	}
	// It must state that reproducibility -- not the web a11y/Lighthouse bar --
	// is the standard (the body names Lighthouse only to disclaim it).
	if !strings.Contains(body, "not a11y or lighthouse") {
		t.Error("research-repro should explicitly disclaim the web a11y/Lighthouse bar")
	}
	// The version facet must survive an export/import round-trip.
	if got := parse("research-repro", ToMarkdown(r), true); got.Version != "1.0.0" {
		t.Errorf("version did not round-trip through ToMarkdown: %q", got.Version)
	}
}

// TestContentHashIgnoresVersion proves the immutability fingerprint keys on
// content, not on the version string: the same body under different versions
// hashes identically (so a bump is an intentional new record, and an idempotent
// reinstall is recognized), while a changed body hashes differently.
func TestContentHashIgnoresVersion(t *testing.T) {
	base := Recipe{Name: "r", Description: "d", Template: "Body {{project}}.\n", Version: "1.0.0"}
	bumped := base
	bumped.Version = "2.0.0"
	if ContentHash(base) != ContentHash(bumped) {
		t.Error("ContentHash must ignore the version string")
	}
	changed := base
	changed.Template = "Different body.\n"
	if ContentHash(base) == ContentHash(changed) {
		t.Error("ContentHash must change when the body changes")
	}
}

// TestInstallVersionedImmutable is the core per-version immutability contract:
// a first install writes, an identical reinstall is an idempotent no-op, a
// same-version install with DIFFERENT content is refused (even with force), a
// NEW version installs, and the version history is queryable + retrievable.
func TestInstallVersionedImmutable(t *testing.T) {
	t.Setenv("HOME", t.TempDir())

	v1 := Recipe{Name: "study-kit", Description: "v1", Template: "Do {{project}} the v1 way.\n", Version: "1.0.0"}

	wrote, err := Install(v1, false)
	if err != nil || !wrote {
		t.Fatalf("first versioned install: wrote=%v err=%v", wrote, err)
	}

	// Idempotent: identical content + version is a no-op, not an error.
	if wrote, err := Install(v1, false); err != nil || wrote {
		t.Errorf("idempotent reinstall: wrote=%v err=%v (want false,nil)", wrote, err)
	}

	// Immutable: same version, different content is refused -- force does NOT
	// override (that is the whole point of per-version immutability).
	mutated := v1
	mutated.Template = "Do {{project}} a DIFFERENT way.\n"
	if _, err := Install(mutated, false); err == nil {
		t.Error("changing content under an existing version should be refused")
	}
	if _, err := Install(mutated, true); err == nil {
		t.Error("--force must NOT let you rewrite an immutable version")
	}

	// A new version installs and becomes the current pointer.
	v2 := Recipe{Name: "study-kit", Description: "v2", Template: "Do {{project}} the v2 way.\n", Version: "1.1.0"}
	if wrote, err := Install(v2, false); err != nil || !wrote {
		t.Fatalf("new-version install: wrote=%v err=%v", wrote, err)
	}
	cur, err := Get("study-kit")
	if err != nil {
		t.Fatal(err)
	}
	if cur.Version != "1.1.0" || !strings.Contains(cur.Template, "v2 way") {
		t.Errorf("current pointer did not advance to the new version: %+v", cur)
	}

	// Versions lists both, newest (highest) first.
	vs, err := Versions("study-kit")
	if err != nil {
		t.Fatal(err)
	}
	if len(vs) != 2 || vs[0].Version != "1.1.0" || vs[1].Version != "1.0.0" {
		t.Fatalf("Versions = %+v, want [1.1.0, 1.0.0]", vs)
	}

	// The old version is still retrievable, unchanged, from its frozen snapshot.
	got1, err := GetVersion("study-kit", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got1.Template, "v1 way") {
		t.Errorf("GetVersion 1.0.0 = %q, want the frozen v1 body", got1.Template)
	}
	if _, err := GetVersion("study-kit", "9.9.9"); err == nil {
		t.Error("GetVersion of an unrecorded version should error")
	}
}

// TestGetVersionTamperDetection proves the ledger is an integrity anchor: a
// hand-edited snapshot is caught by the hash check rather than silently served.
func TestGetVersionTamperDetection(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	r := Recipe{Name: "frozen", Template: "Original {{project}}.\n", Version: "1.0.0"}
	if _, err := Install(r, false); err != nil {
		t.Fatal(err)
	}
	snap, err := versionSnapshotPath("frozen", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(snap, []byte("+++\nversion = \"1.0.0\"\n+++\nTampered.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := GetVersion("frozen", "1.0.0"); err == nil {
		t.Error("a tampered snapshot must be reported, not served")
	}
}

// TestInstallVersionedBadVersion rejects a version string that isn't
// filename-safe (path traversal / slashes), so a snapshot can never escape the
// versions dir.
func TestInstallVersionedBadVersion(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	// An EMPTY version is not "bad" -- it means unversioned (tested separately).
	// These are non-empty but not filename-safe, so installVersioned rejects them.
	for _, bad := range []string{"../evil", "a/b", ".hidden", "  "} {
		r := Recipe{Name: "x", Template: "body\n", Version: bad}
		if _, err := Install(r, false); err == nil {
			t.Errorf("version %q should be rejected", bad)
		}
	}
}

// TestUnversionedInstallUnchanged guards back-compat: a recipe with no version
// keeps the original overwrite semantics and never creates the version ledger.
func TestUnversionedInstallUnchanged(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	r := Recipe{Name: "plain", Template: "Plain {{project}}.\n"} // no Version
	if wrote, err := Install(r, false); err != nil || !wrote {
		t.Fatalf("unversioned install: wrote=%v err=%v", wrote, err)
	}
	// Second install without force is skipped (the old contract).
	if wrote, _ := Install(r, false); wrote {
		t.Error("second unversioned install without force should skip")
	}
	// No version ledger should exist for an unversioned recipe.
	if p, _ := versionLedgerPath(); p != "" {
		if _, err := os.Stat(p); err == nil {
			t.Error("an unversioned install must not create versions.json")
		}
	}
	if vs, _ := Versions("plain"); len(vs) != 0 {
		t.Errorf("unversioned recipe should have no recorded versions, got %+v", vs)
	}
}

// TestVersionLessNumeric confirms dotted components compare numerically (2 < 10),
// with a lexical fallback and prefix-before-extension ordering.
func TestVersionLessNumeric(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"1.9.0", "1.10.0", true},  // numeric, not lexical
		{"1.10.0", "1.9.0", false}, //
		{"1.0", "1.0.1", true},     // shorter prefix sorts first
		{"2.0.0", "10.0.0", true},  //
		// Honest limitation: a non-numeric component falls back to a LEXICAL
		// compare, so pre-release ordering is not semver-accurate ("0-rc1" > "0").
		{"1.0.0-rc1", "1.0.0", false},
	}
	for _, c := range cases {
		if got := versionLess(c.a, c.b); got != c.want {
			t.Errorf("versionLess(%q,%q) = %v, want %v", c.a, c.b, got, c.want)
		}
	}
}

// TestVersionedBundleRoundTrip proves a versioned recipe survives the PRF
// export/import cycle with its version intact, and that importing it records an
// immutable version.
func TestVersionedBundleRoundTrip(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	src := Recipe{
		Name: "shared", Description: "shared one", Category: CategoryAnalysis,
		Tags: []string{"x"}, Stack: "go", Level: "advanced", Version: "3.2.1",
		Template: "Do {{project}}.\n",
	}
	rec := toRecord(src)
	if rec.Version != "3.2.1" {
		t.Fatalf("toRecord dropped the version: %+v", rec)
	}
	got := rec.ToRecipe()
	if got.Version != "3.2.1" {
		t.Fatalf("ToRecipe dropped the version: %+v", got)
	}
	// Installing the imported (versioned) record records the version.
	if wrote, err := Install(got, false); err != nil || !wrote {
		t.Fatalf("install imported versioned recipe: wrote=%v err=%v", wrote, err)
	}
	vs, _ := Versions("shared")
	if len(vs) != 1 || vs[0].Version != "3.2.1" {
		t.Errorf("imported version not recorded: %+v", vs)
	}
}

// TestVersionSnapshotPathContained is a defense-in-depth check that a snapshot
// path stays inside the user recipe dir even though the version was validated.
func TestVersionSnapshotPathContained(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	dir, err := userDir()
	if err != nil {
		t.Fatal(err)
	}
	snap, err := versionSnapshotPath("r", "1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(filepath.Clean(snap), filepath.Clean(dir)+string(filepath.Separator)) {
		t.Errorf("snapshot path %q escaped the recipe dir %q", snap, dir)
	}
}
