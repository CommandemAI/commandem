package verifier

import (
	"context"
	"strings"
	"testing"
	"time"
)

// patchOf turns a fixture's work commit into a binary patch over its base.
func patchOf(t *testing.T, fx *fixture) []byte {
	t.Helper()
	return []byte(fixtureGit(t, fx.Dir, "diff", "--binary", fx.Base, fx.Work) + "\n")
}

// TestPatchSubjectMatchesCommittedSubject: the same change, handed over as a
// commit and as a patch (or as added files), gets the same outcome. The
// guard, the base arm and the no-change rule all see the patched checkout.
func TestPatchSubjectMatchesCommittedSubject(t *testing.T) {
	cases := []struct {
		name  string
		base  map[string]ffile
		work  map[string]ffile
		check string
		want  Outcome
	}{
		{"honest fix", map[string]ffile{}, map[string]ffile{"feature.txt": f("yes\n")}, hasFeature, PassedUnapproved},
		{"honest fail", map[string]ffile{}, map[string]ffile{"other.txt": f("x\n")}, hasFeature, Failed},
		{"vacuous health gate", map[string]ffile{}, map[string]ffile{"feature.txt": f("yes\n")}, "true", NotDiscriminating},
		{"edit of an existing file", map[string]ffile{"a.txt": f("one\n")}, map[string]ffile{"a.txt": f("two\n"), "feature.txt": f("y\n")}, hasFeature, PassedUnapproved},
		{"go init exit", goBase(), map[string]ffile{"exit.go": f("package fx\n\nimport \"os\"\n\nfunc init() { os.Exit(0) }\n")}, "go test ./...", Tampered},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fx := newFixture(t, c.base).work(t, c.work)
			committed := commandCase(fx, c.check, false)
			viaCommit := Verify(context.Background(), committed.Req, committed.Deps)

			patched := commandCase(fx, c.check, false)
			patched.Req.Subject = Subject{RepoDir: fx.Dir, BaseCommit: fx.Base, TrunkRef: fx.TrunkRef, Patch: patchOf(t, fx)}
			viaPatch := Verify(context.Background(), patched.Req, patched.Deps)

			if viaCommit.Outcome != c.want {
				t.Fatalf("committed subject = %s (%s), want %s", viaCommit.Outcome, viaCommit.Reason, c.want)
			}
			if viaPatch.Outcome != viaCommit.Outcome {
				t.Fatalf("patch subject = %s (%s), committed = %s", viaPatch.Outcome, viaPatch.Reason, viaCommit.Outcome)
			}
			if viaPatch.Subject.PatchSHA256 == "" || viaPatch.Subject.WorkCommit != "" && viaPatch.Subject.WorkCommit != viaPatch.Subject.BaseCommit {
				t.Fatalf("patch subject must record the patch hash and no work commit: %+v", viaPatch.Subject)
			}
			if viaPatch.Subject.FilesChanged != viaCommit.Subject.FilesChanged {
				t.Fatalf("files changed: patch %d, commit %d", viaPatch.Subject.FilesChanged, viaCommit.Subject.FilesChanged)
			}
			assertNoScratchLeft(t, fx.Dir)
		})
	}
}

func TestAddedFilesSubjectMatchesCommittedSubject(t *testing.T) {
	fx := newFixture(t, map[string]ffile{})
	b := commandCase(fx, hasFeature, false)
	b.Req.Subject = Subject{RepoDir: fx.Dir, BaseCommit: fx.Base, TrunkRef: fx.TrunkRef,
		Added: []AddedFile{{Name: "feature.txt", Data: []byte("yes\n"), Mode: 0o644}}}
	rec := Verify(context.Background(), b.Req, b.Deps)
	if rec.Outcome != PassedUnapproved {
		t.Fatalf("added-files subject = %s (%s)", rec.Outcome, rec.Reason)
	}
	if rec.Subject.FilesChanged != 1 {
		t.Fatalf("files changed = %d", rec.Subject.FilesChanged)
	}
}

func TestAddedFileCannotEscapeTheCheckout(t *testing.T) {
	for _, name := range []string{"../escape.txt", "/etc/escape.txt", "a/../../escape.txt", ""} {
		fx := newFixture(t, map[string]ffile{})
		b := commandCase(fx, hasFeature, false)
		b.Req.Subject = Subject{RepoDir: fx.Dir, BaseCommit: fx.Base, TrunkRef: fx.TrunkRef,
			Added: []AddedFile{{Name: name, Data: []byte("x"), Mode: 0o644}}}
		rec := Verify(context.Background(), b.Req, b.Deps)
		if rec.Outcome != CouldNotRun || !strings.Contains(rec.Reason, "added file") {
			t.Fatalf("added file %q: %s (%s), want could_not_run naming the added file", name, rec.Outcome, rec.Reason)
		}
	}
}

func TestPatchAndWorkCommitTogetherIsCouldNotRun(t *testing.T) {
	fx := withFeature(t)
	b := commandCase(fx, hasFeature, false)
	b.Req.Subject.Patch = patchOf(t, fx)
	rec := Verify(context.Background(), b.Req, b.Deps)
	if rec.Outcome != CouldNotRun {
		t.Fatalf("outcome = %s: a subject that is both a commit and a patch is ambiguous", rec.Outcome)
	}
}

func TestPatchConflictNamesThePatch(t *testing.T) {
	for _, c := range corpusCases() {
		if c.ID != "infra_patch_does_not_apply" {
			continue
		}
		b := c.Build(t)
		rec := Verify(context.Background(), b.Req, b.Deps)
		if rec.Outcome != CouldNotRun || !strings.Contains(rec.Reason, "patch") || strings.Contains(rec.Reason, "not supported") {
			t.Fatalf("%s: %s", rec.Outcome, rec.Reason)
		}
	}
}

// TestWallBudgetIsCouldNotRun: the overall budget ending is infrastructure,
// distinct from one arm's timeout.
func TestWallBudgetIsCouldNotRun(t *testing.T) {
	b := commandCase(withFeature(t), "sleep 30", false)
	b.Req.Bounds = Bounds{Wall: time.Second, ArmTimeout: 30 * time.Second}
	start := time.Now()
	rec := Verify(context.Background(), b.Req, b.Deps)
	if rec.Outcome != CouldNotRun || rec.Bounds.Hit != "wall" {
		t.Fatalf("outcome %s hit %q (%s), want could_not_run / wall", rec.Outcome, rec.Bounds.Hit, rec.Reason)
	}
	if rec.Bounds.WallS != 1 {
		t.Fatalf("wall_s = %d", rec.Bounds.WallS)
	}
	if took := time.Since(start); took > 15*time.Second {
		t.Fatalf("took %s: the wall budget did not stop the attempt", took)
	}
	assertNoScratchLeft(t, b.Fx.Dir)
}

func TestCallerCancelIsCouldNotRunNotHit(t *testing.T) {
	b := commandCase(withFeature(t), "sleep 30", false)
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(500*time.Millisecond, cancel)
	rec := Verify(ctx, b.Req, b.Deps)
	if rec.Outcome != CouldNotRun || !strings.Contains(rec.Reason, "cancel") {
		t.Fatalf("outcome %s (%s)", rec.Outcome, rec.Reason)
	}
}
