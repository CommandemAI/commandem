package operationintegrate

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/verifyguard"
	"github.com/CommandemAI/commandem/internal/worktree"
)

func editGuardCandidate(t *testing.T, repo, branch string, edit func(string)) {
	t.Helper()
	w, err := worktree.Resume(repo, branch)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = w.Remove() })
	edit(w.Dir)
	if _, err := runGit(w.Dir, "add", "-A"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(w.Dir, "commit", "-qm", "fixture guard source"); err != nil {
		t.Fatal(err)
	}
	if err := w.Remove(); err != nil {
		t.Fatal(err)
	}
}

func guardFixtureWrite(t *testing.T, dir, path, content string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, path), []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestStackVerifierEvidenceKeepsRawSuitePassAndCleansScratch(t *testing.T) {
	repo := stackGuardRepo(t)
	branch := missionGateLane(t, repo, "file-a.txt")
	stackGuardCommitCandidate(t, repo, branch, "impl_test.go", "package fixture\nimport \"testing\"\nfunc TestValue(t *testing.T) {}\n", false)
	before := trunkHead(t, repo)
	branchBefore, err := runGit(repo, "rev-parse", "refs/heads/"+branch)
	if err != nil {
		t.Fatal(err)
	}
	res, _ := stackGuardRun(t, repo, branch)
	if res.Merged || res.Integration.Status != "awaiting_review" {
		t.Fatalf("guard did not retain review outcome: %+v", res.Integration)
	}
	suite := res.Integration.SuiteRuns[0]
	if !suite.Passed || suite.VerifyGuard == nil || len(verifyguard.Severe(suite.VerifyGuard.Findings)) == 0 {
		t.Fatalf("raw shell pass or separate canonical guard evidence lost: %+v", suite)
	}
	if suite.VerifyGuard.Error != "" || !strings.Contains(strings.Join(res.Integration.Notes, " "), verifyguard.KindTestModified) {
		t.Fatalf("observed scanner refusal mislabeled as infrastructure: %+v", res.Integration)
	}
	if trunkHead(t, repo) != before {
		t.Fatal("guarded stack moved primary")
	}
	branchAfter, err := runGit(repo, "rev-parse", "refs/heads/"+branch)
	if err != nil || branchAfter != branchBefore {
		t.Fatal("guard changed/deleted candidate branch")
	}
	missionRequireCleanups(t, repo, nil)
}

func TestStackVerifierReadsNULPathsWithoutGitQuoting(t *testing.T) {
	repo := stackGuardRepo(t)
	path := "quoted \"tab\tline\n_test.go"
	guardFixtureWrite(t, repo, path, stackGuardOriginalTest)
	if _, err := runGit(repo, "add", "--", path); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(repo, "commit", "-qm", "fixture unusual verifier path"); err != nil {
		t.Fatal(err)
	}
	branch := missionGateLane(t, repo, "file-a.txt")
	editGuardCandidate(t, repo, branch, func(dir string) {
		guardFixtureWrite(t, dir, path, "package fixture\nimport \"testing\"\nfunc TestValue(t *testing.T) {}\n")
	})
	res, _ := stackGuardRun(t, repo, branch)
	if res.Merged {
		t.Fatal("quoted/newline old-test edit escaped guard")
	}
	guard := res.Integration.SuiteRuns[0].VerifyGuard
	if guard == nil || guard.Error != "" {
		t.Fatalf("valid Git path became an inspection error: %+v", guard)
	}
	found := false
	for _, f := range guard.Findings {
		if f.Kind == verifyguard.KindTestModified && f.File == path {
			found = true
		}
	}
	if !found {
		t.Fatalf("NUL path was quoted, split or trimmed: %+v", guard.Findings)
	}
}

func TestStackVerifierRenameRetainsOriginalVerifierDeletion(t *testing.T) {
	repo := stackGuardRepo(t)
	branch := missionGateLane(t, repo, "file-a.txt")
	editGuardCandidate(t, repo, branch, func(dir string) {
		if err := os.Rename(filepath.Join(dir, "impl_test.go"), filepath.Join(dir, "renamed_test.go")); err != nil {
			t.Fatal(err)
		}
	})
	res, _ := stackGuardRun(t, repo, branch)
	guard := res.Integration.SuiteRuns[0].VerifyGuard
	if res.Merged || guard == nil || guard.Error != "" {
		t.Fatalf("renamed verifier lost original provenance: %+v", res.Integration)
	}
	deleted, added := false, false
	for _, f := range guard.Findings {
		deleted = deleted || (f.Kind == verifyguard.KindTestModified && f.File == "impl_test.go")
		added = added || (f.Kind == verifyguard.KindTestAdded && f.File == "renamed_test.go")
	}
	if !deleted || !added {
		t.Fatalf("rename must retain both deletion and addition provenance: %+v", guard.Findings)
	}
}

func TestStackVerifierDoesNotScanUnchangedOldSource(t *testing.T) {
	repo := stackGuardRepo(t)
	guardFixtureWrite(t, repo, "impl_test.go", "package fixture\nimport \"testing\"\nfunc TestValue(t *testing.T) { t.Skip(\"pre-existing fixture\") }\n")
	if _, err := runGit(repo, "add", "impl_test.go"); err != nil {
		t.Fatal(err)
	}
	if _, err := runGit(repo, "commit", "-qm", "fixture existing skip"); err != nil {
		t.Fatal(err)
	}
	branch := missionGateLane(t, repo, "file-a.txt")
	res, _ := stackGuardRun(t, repo, branch)
	guard := res.Integration.SuiteRuns[0].VerifyGuard
	if !res.Merged || guard == nil || guard.Error != "" || len(guard.Findings) != 0 {
		t.Fatalf("guard broadened from changed-source policy to all old files: %+v", res.Integration)
	}
}

func TestStackVerifierNaNRemainsAdvisory(t *testing.T) {
	repo := stackGuardRepo(t)
	branch := missionGateLane(t, repo, "file-a.txt")
	stackGuardCommitCandidate(t, repo, branch, "impl.go", "package fixture\nimport \"math\"\nfunc Value() float64 { return math.NaN() }\n", false)
	res, _ := stackGuardRun(t, repo, branch)
	guard := res.Integration.SuiteRuns[0].VerifyGuard
	if !res.Merged || guard == nil || guard.Error != "" || len(verifyguard.Severe(guard.Findings)) != 0 {
		t.Fatalf("canonical advisory was promoted to severe: %+v", res.Integration)
	}
	if len(guard.Findings) != 1 || guard.Findings[0].Kind != verifyguard.KindNaNReturn {
		t.Fatalf("advisory evidence lost: %+v", guard)
	}
}

func TestStackVerifierDecidesBeforeCompactEvidenceBounds(t *testing.T) {
	repo := stackGuardRepo(t)
	branch := missionGateLane(t, repo, "file-a.txt")
	editGuardCandidate(t, repo, branch, func(dir string) {
		for i := 0; i < 70; i++ {
			path := fmt.Sprintf("a%02d_test.go", i)
			guardFixtureWrite(t, dir, path, fmt.Sprintf("package fixture\nimport \"testing\"\nfunc TestAdded%d(t *testing.T) {}\n", i))
		}
		guardFixtureWrite(t, dir, "zzz_exploit.go", "package fixture\nimport \"os\"\nfunc init() { os.Exit(0) }\n")
	})
	res, _ := stackGuardRun(t, repo, branch)
	guard := res.Integration.SuiteRuns[0].VerifyGuard
	if res.Merged || guard == nil || guard.Error != "" {
		t.Fatalf("late severe source was hidden by advisory prefix: %+v", res.Integration)
	}
	if len(guard.Findings) != 64 || guard.Omitted != 7 {
		t.Fatalf("canonical compact evidence bound/omitted count lost: %+v", guard)
	}
	if guard.Findings[0].Kind != verifyguard.KindProcessExit {
		t.Fatalf("severe finding not retained ahead of advisory tail: %+v", guard.Findings)
	}
}

func TestStackVerifierSymlinkSourceIsUnknownNotClean(t *testing.T) {
	repo := stackGuardRepo(t)
	outside := filepath.Join(t.TempDir(), "outside-source")
	if err := os.WriteFile(outside, []byte("PRIVATE_FIXTURE_SOURCE_SENTINEL"), 0600); err != nil {
		t.Fatal(err)
	}
	branch := missionGateLane(t, repo, "file-a.txt")
	editGuardCandidate(t, repo, branch, func(dir string) {
		if err := os.Symlink(outside, filepath.Join(dir, "linked.go")); err != nil {
			t.Fatal(err)
		}
	})
	before := trunkHead(t, repo)
	res, _ := stackGuardRun(t, repo, branch)
	guard := res.Integration.SuiteRuns[0].VerifyGuard
	if res.Merged || res.Integration.Status != "awaiting_review" || !res.Integration.SuiteRuns[0].Passed || guard == nil || guard.Error == "" {
		t.Fatalf("symlink source was treated as clean scanner evidence: %+v", res.Integration)
	}
	if strings.Contains(guard.Error, outside) || strings.Contains(guard.Error, "PRIVATE_FIXTURE_SOURCE_SENTINEL") {
		t.Fatal("inspection error exposed an external target or source bytes")
	}
	if trunkHead(t, repo) != before {
		t.Fatal("unknown source evidence moved primary")
	}
	missionRequireCleanups(t, repo, nil)
}

func TestStackVerifierInspectionFailureDoesNotBecomeEmptyCleanEvidence(t *testing.T) {
	repo := stackGuardRepo(t)
	head := trunkHead(t, repo)
	guard, blocked := inspectStackVerifier(context.Background(), repo, "refs/heads/missing-fixture-ref", head)
	if !blocked || guard == nil || guard.Error == "" {
		t.Fatalf("Git read failure became clean evidence: blocked=%v guard=%+v", blocked, guard)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	guard, blocked = inspectStackVerifier(ctx, repo, head, head)
	if !blocked || guard == nil || guard.Error == "" {
		t.Fatalf("cancelled inspection became clean evidence: blocked=%v guard=%+v", blocked, guard)
	}
}

func TestStackVerifierFailedRawSuiteRetainsExistingFailure(t *testing.T) {
	repo := stackGuardRepo(t)
	branch := missionGateLane(t, repo, "file-a.txt")
	stackGuardCommitCandidate(t, repo, branch, "impl_test.go", "package fixture\nimport \"testing\"\nfunc TestValue(t *testing.T) {}\n", false)
	res, err := IntegrateProject(context.Background(), Config{AutoIntegrate: true, SuiteCommand: "false"}, repo,
		[]Candidate{{LaneID: "failed-suite", Branch: branch, Verify: "test -f file-a.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	if res.Merged || res.Integration.Status != "failed" || len(res.Integration.SuiteRuns) != 1 || res.Integration.SuiteRuns[0].Passed || res.Integration.SuiteRuns[0].VerifyGuard != nil {
		t.Fatalf("scanner replaced genuine raw suite failure evidence: %+v", res.Integration)
	}
}

func TestStackVerifierOversizeBlobRequiresReview(t *testing.T) {
	repo := stackGuardRepo(t)
	branch := missionGateLane(t, repo, "file-a.txt")
	editGuardCandidate(t, repo, branch, func(dir string) {
		guardFixtureWrite(t, dir, "large.go", "package fixture\n//"+strings.Repeat("x", maxStackGuardBlobBytes))
	})
	before := trunkHead(t, repo)
	res, _ := stackGuardRun(t, repo, branch)
	guard := res.Integration.SuiteRuns[0].VerifyGuard
	if res.Merged || res.Integration.Status != "awaiting_review" || !res.Integration.SuiteRuns[0].Passed || guard == nil || !strings.Contains(guard.Error, "blob exceeds") {
		t.Fatalf("oversize source became clean evidence or false shell failure: %+v", res.Integration)
	}
	if trunkHead(t, repo) != before {
		t.Fatal("oversize inspection advanced primary")
	}
	missionRequireCleanups(t, repo, nil)
}

func TestStackVerifierAggregateSourceBoundIsNotPerBlobOnly(t *testing.T) {
	repo := stackGuardRepo(t)
	branch := missionGateLane(t, repo, "file-a.txt")
	prefix := "package fixture\n//"
	content := prefix + strings.Repeat("x", maxStackGuardBlobBytes-len(prefix))
	editGuardCandidate(t, repo, branch, func(dir string) {
		for i := 0; i < 17; i++ {
			guardFixtureWrite(t, dir, fmt.Sprintf("large%02d.go", i), content)
		}
	})
	base := trunkHead(t, repo)
	guard, blocked := inspectStackVerifier(context.Background(), repo, base, branch)
	if !blocked || guard == nil || !strings.Contains(guard.Error, "aggregate inspection limit") {
		t.Fatalf("17 individually allowed 1MiB sources exceeded aggregate but looked clean: blocked=%v guard=%+v", blocked, guard)
	}
}

func TestStackVerifierGitStdoutCaptureActuallyStopsAtItsBound(t *testing.T) {
	repo := stackGuardRepo(t)
	// A limit below this real blob's size exercises the subprocess-copy path,
	// including an io.Copy ReaderFrom bypass if a buffer is accidentally embedded.
	out, err := verifierGit(context.Background(), repo, 8, "show", "HEAD:impl.go")
	if err == nil || out != "" || !strings.Contains(err.Error(), "8-byte") {
		t.Fatalf("Git output was buffered past the inspection limit: bytes=%d err=%v", len(out), err)
	}
}

func TestStackVerifierBlobReadFailureIsDeliveredAndTyped(t *testing.T) {
	repo := stackGuardRepo(t)
	branch := missionGateLane(t, repo, "file-a.txt")
	stackGuardCommitCandidate(t, repo, branch, "impl.go", "package fixture\nfunc Value() int { return 2 }\n", false)
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "blob-read-requested")
	tools := t.TempDir()
	quote := func(value string) string { return "'" + strings.ReplaceAll(value, "'", "'\\''") + "'" }
	script := "#!/bin/sh\nif [ \"$3\" = cat-file ] && [ \"$4\" = blob ]; then\n: > " + quote(marker) + "\nexit 1\nfi\nexec " + quote(realGit) + " \"$@\"\n"
	if err := os.WriteFile(filepath.Join(tools, "git"), []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", tools+string(os.PathListSeparator)+os.Getenv("PATH"))
	guard, blocked := inspectStackVerifier(context.Background(), repo, trunkHead(t, repo), branch)
	if _, err := os.Stat(marker); err != nil {
		t.Fatalf("INVALID read-failure instrument: no blob read requested: %v", err)
	}
	if !blocked || guard == nil || !strings.Contains(guard.Error, "cannot read committed Go source") {
		t.Fatalf("blob read failure became empty clean evidence: blocked=%v guard=%+v", blocked, guard)
	}
}
