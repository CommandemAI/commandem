package e2e

// Mission trailer verification in scripts/git-hooks/pre-push (m-0cadd58d).
// The older binding only needed SOME valid trailer on a push. These cases pin
// the per-commit check: a trailer id must exist at that commit, and a commit
// that adds or edits a Mission file must name that Mission. Same hermetic
// scratch repo plus bare remote as prepush_test.go, real hook, real pushes.

import (
	"strings"
	"testing"
)

const missionDir = ".commandem/roadmap/missions/"

func missionToml(id, status string) string {
	return "schema = 1\norder = 1024\nid = \"" + id + "\"\ntitle = \"t " + id + "\"\nstatus = \"" + status + "\"\n"
}

// newMissionRepo returns a pushed split-roadmap repo holding m-aaaaaaaa and
// m-bbbbbbbb, so later pushes carry only the commits under test.
func newMissionRepo(t *testing.T) (home, work string) {
	t.Helper()
	home = t.TempDir()
	work = newHookRepo(t, home, "hookproj", prePushManifest)
	seedSplitHookRoadmap(t, home, work)
	mustHookGit(t, home, work, "push", "-q", "origin", "main")
	return home, work
}

func pushMain(t *testing.T, home, work string) (string, int) {
	t.Helper()
	_, errb, code := hookGit(t, home, work, nil, "push", "-q", "origin", "main")
	return errb, code
}

func TestPrePushMissionTrailerWrongMissionForCreatedFile(t *testing.T) {
	home, work := newMissionRepo(t)
	// Shape of 6b1a889fe: the commit creates m-4a6e0068 but cites m-aaaaaaaa.
	stageFile(t, home, work, missionDir+"m-4a6e0068.toml", missionToml("m-4a6e0068", "next"))
	mustHookGit(t, home, work, "commit", "-qm", "docs(roadmap): file a new Mission\n\nMission: m-aaaaaaaa")
	errb, code := pushMain(t, home, work)
	if code == 0 {
		t.Fatalf("commit creating m-4a6e0068 but tagged m-aaaaaaaa was ACCEPTED")
	}
	if !strings.Contains(errb, "Mission: m-4a6e0068") {
		t.Errorf("refusal does not name the expected id\n%s", errb)
	}
	// The right trailer is accepted.
	mustHookGit(t, home, work, "commit", "--amend", "-qm", "docs(roadmap): file a new Mission\n\nMission: m-4a6e0068")
	if errb, code := pushMain(t, home, work); code != 0 {
		t.Fatalf("correct trailer refused (exit %d)\n%s", code, errb)
	}
}

func TestPrePushMissionTrailerListsEveryTouchedMission(t *testing.T) {
	home, work := newMissionRepo(t)
	stageFile(t, home, work, missionDir+"m-aaaaaaaa.toml", missionToml("m-aaaaaaaa", "done"))
	stageFile(t, home, work, missionDir+"m-bbbbbbbb.toml", missionToml("m-bbbbbbbb", "done"))
	mustHookGit(t, home, work, "commit", "-qm", "docs(roadmap): close two\n\nMission: m-aaaaaaaa")
	errb, code := pushMain(t, home, work)
	if code == 0 {
		t.Fatalf("commit editing two Missions but naming one was ACCEPTED")
	}
	if !strings.Contains(errb, "Mission: m-bbbbbbbb") || strings.Contains(errb, "expected: Mission: m-aaaaaaaa") {
		t.Errorf("refusal must name only the missing id m-bbbbbbbb\n%s", errb)
	}
	mustHookGit(t, home, work, "commit", "--amend", "-qm", "docs(roadmap): close two\n\nMission: m-aaaaaaaa\nMission: m-bbbbbbbb")
	if errb, code := pushMain(t, home, work); code != 0 {
		t.Fatalf("both ids listed but refused (exit %d)\n%s", code, errb)
	}
}

func TestPrePushMissionTrailerUnknownIDRefusedEvenForDocs(t *testing.T) {
	home, work := newMissionRepo(t)
	// docs commits skip the older binding entirely; a typo must still fail.
	commitFile(t, home, work, "notes.md", "x\n", "docs: note\n\nMission: m-deadbeef")
	errb, code := pushMain(t, home, work)
	if code == 0 || !strings.Contains(errb, "m-deadbeef") {
		t.Fatalf("unknown id on a docs commit not refused: exit=%d\n%s", code, errb)
	}
}

func TestPrePushMissionTrailerNonRoadmapCommitWithExistingIDAccepted(t *testing.T) {
	// Shape of 9359319ff: a brief change tagged with an id that exists. The
	// check cannot know the id is the wrong Mission (no Mission file is
	// touched); it must not refuse, and this pins that stated limit.
	home, work := newMissionRepo(t)
	commitFile(t, home, work, "CLAUDE.md", "brief\n", "docs(brief): sync directives\n\nMission: m-bbbbbbbb")
	if errb, code := pushMain(t, home, work); code != 0 {
		t.Fatalf("non-roadmap commit with an existing id refused (exit %d)\n%s", code, errb)
	}
}

func TestPrePushMissionTrailerOnlyNewCommitsAndMerges(t *testing.T) {
	home, work := newMissionRepo(t)
	// A bad commit already on the remote (pushed with the escape hatch) must
	// not block a later clean push.
	stageFile(t, home, work, missionDir+"m-cccccccc.toml", missionToml("m-cccccccc", "next"))
	mustHookGit(t, home, work, "commit", "-qm", "docs(roadmap): old mistake\n\nMission: m-aaaaaaaa")
	if _, errb, code := hookGit(t, home, work, []string{"COMMANDEM_SKIP_ROADMAP_CHECK=1"}, "push", "-q", "origin", "main"); code != 0 {
		t.Fatalf("escape hatch push failed: %s", errb)
	}
	commitFile(t, home, work, "a.go", "package main\n", "fix: later\n\nMission: m-bbbbbbbb")
	if errb, code := pushMain(t, home, work); code != 0 {
		t.Fatalf("old remote history blocked a clean push (exit %d)\n%s", code, errb)
	}
	// A merge whose parent edited a Mission file is judged by its own trailer
	// only: the side commit carries the id, the merge adds none and passes.
	mustHookGit(t, home, work, "checkout", "-q", "-b", "side")
	stageFile(t, home, work, missionDir+"m-bbbbbbbb.toml", missionToml("m-bbbbbbbb", "done"))
	mustHookGit(t, home, work, "commit", "-qm", "docs(roadmap): close b\n\nMission: m-bbbbbbbb")
	mustHookGit(t, home, work, "checkout", "-q", "main")
	commitFile(t, home, work, "b.go", "package main\n", "fix: mainline\n\nMission: m-aaaaaaaa")
	mustHookGit(t, home, work, "merge", "-q", "--no-ff", "side", "-m", "Merge: land side\n\nMission: m-bbbbbbbb")
	if errb, code := pushMain(t, home, work); code != 0 {
		t.Fatalf("merge push refused (exit %d)\n%s", code, errb)
	}
	// A merge citing a nonexistent id is refused on its own trailer.
	mustHookGit(t, home, work, "checkout", "-q", "-b", "side2")
	commitFile(t, home, work, "c.go", "package main\n", "fix: side two\n\nMission: m-bbbbbbbb")
	mustHookGit(t, home, work, "checkout", "-q", "main")
	commitFile(t, home, work, "d.go", "package main\n", "fix: mainline two\n\nMission: m-bbbbbbbb")
	mustHookGit(t, home, work, "merge", "-q", "--no-ff", "side2", "-m", "Merge: land side two\n\nMission: m-feedface")
	if errb, code := pushMain(t, home, work); code == 0 || !strings.Contains(errb, "m-feedface") {
		t.Fatalf("merge with unknown id not refused: exit=%d\n%s", code, errb)
	}
}

func TestPrePushMissionTrailerAcceptsMissionCreatedAfterBranchBase(t *testing.T) {
	// 2026-12-04 twice: a branch commit cites a Mission that was created on
	// main after the branch base. The id is absent from the commit's own tree
	// but present in the pushed tip's tree once main is merged in, so it must
	// be accepted; a truly unknown id must still be refused.
	home, work := newMissionRepo(t)
	mustHookGit(t, home, work, "checkout", "-q", "-b", "side")
	commitFile(t, home, work, "a.go", "package main\n", "fix: branch work\n\nMission: m-dddddddd")
	mustHookGit(t, home, work, "checkout", "-q", "main")
	stageFile(t, home, work, missionDir+"m-dddddddd.toml", missionToml("m-dddddddd", "next"))
	mustHookGit(t, home, work, "commit", "-qm", "docs(roadmap): file a new Mission\n\nMission: m-dddddddd")
	mustHookGit(t, home, work, "checkout", "-q", "side")
	mustHookGit(t, home, work, "merge", "-q", "--no-ff", "main", "-m", "Merge: main into side\n\nMission: m-dddddddd")
	if _, errb, code := hookGit(t, home, work, nil, "push", "-q", "origin", "side"); code != 0 {
		t.Fatalf("trailer naming a Mission present in the pushed tip refused (exit %d)\n%s", code, errb)
	}
	// Control: an id absent from the tip too is still refused.
	commitFile(t, home, work, "b.go", "package main\n", "fix: typo id\n\nMission: m-deadbeef")
	if _, errb, code := hookGit(t, home, work, nil, "push", "-q", "origin", "side"); code == 0 || !strings.Contains(errb, "m-deadbeef") {
		t.Fatalf("id missing from the tip not refused: exit=%d\n%s", code, errb)
	}
}
