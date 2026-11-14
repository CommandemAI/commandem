// Mission m-fed79cd3 Slice 3: `commandem roadmap <project> --json` gains an
// additive, per-Mission `step` object -- a derived indicator of how far a
// Mission's real work has gotten, computed from runs/receipts/git Land
// evidence rather than the human-set `status`. This blackbox case proves
// the end-to-end wire shape against the real shipped binary + a real git
// repo: a Mission with a commit carrying its `Mission: <id>` trailer reads
// back as step "land" with the exact landed commit SHA, while a sibling
// Mission with no evidence at all stays at the honest "shape"/"unknown"
// floor rather than being silently promoted.
package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func missionStepRunGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v (dir=%s): %v\n%s", args, dir, err, out)
	}
	return strings.TrimSpace(string(out))
}

type missionStepJSON struct {
	Step      string `json:"step"`
	StepIndex int    `json:"step_index"`
	Trust     string `json:"trust"`
	Source    string `json:"source"`
	Why       string `json:"why"`
	LandedSHA string `json:"landed_sha,omitempty"`
	// Additive (2026-11-13): the named state behind trust and how it is known.
	TrustState string `json:"trust_state,omitempty"`
	TrustLabel string `json:"trust_label,omitempty"`
	KnownBy    string `json:"known_by,omitempty"`
}

type missionWithStepJSON struct {
	ID     string           `json:"id"`
	Title  string           `json:"title"`
	Status string           `json:"status"`
	Step   *missionStepJSON `json:"step,omitempty"`
}

func TestRoadmapJSONStepFieldsReflectLandedCommit(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("alpha")

	if _, stderr, code := c.run("roadmap", "alpha", "--add", "Ship the landed thing", "--status", "now"); code != 0 {
		t.Fatalf("roadmap --add exit %d: %s", code, stderr)
	}
	landedID := missionIDFromRoadmap(t, c, "alpha")

	if _, stderr, code := c.run("roadmap", "alpha", "--add", "Not landed yet", "--status", "next"); code != 0 {
		t.Fatalf("roadmap --add (second) exit %d: %s", code, stderr)
	}

	// Land the FIRST Mission: a real commit on the repo's own checked-out
	// branch carrying its trailer -- the lane-rules/CLAUDE.md commit
	// convention missionstep.LandEvidenceSet reads. gitRepo() already
	// configured user.email/user.name.
	writeF(t, filepath.Join(dir, "landed.txt"), "done\n")
	missionStepRunGit(t, dir, "add", "-A")
	missionStepRunGit(t, dir, "commit", "-q", "-m", "feat: ship the landed thing\n\nMission: "+landedID)
	wantSHA := missionStepRunGit(t, dir, "rev-parse", "HEAD")

	out, stderr, code := c.run("roadmap", "alpha", "--json")
	if code != 0 {
		t.Fatalf("roadmap --json exit %d: %s", code, stderr)
	}
	var decoded struct {
		Missions []missionWithStepJSON `json:"missions"`
	}
	if err := json.Unmarshal([]byte(out), &decoded); err != nil {
		t.Fatalf("decode roadmap --json: %v\n%s", err, out)
	}
	if len(decoded.Missions) != 2 {
		t.Fatalf("got %d missions, want 2: %s", len(decoded.Missions), out)
	}

	var landed, unlanded *missionWithStepJSON
	for i := range decoded.Missions {
		m := &decoded.Missions[i]
		if m.ID == landedID {
			landed = m
		} else {
			unlanded = m
		}
	}
	if landed == nil {
		t.Fatalf("the landed Mission (%s) is missing from roadmap --json: %s", landedID, out)
	}
	if landed.Step == nil {
		t.Fatalf("landed Mission has no `step` object at all: %+v", landed)
	}
	if landed.Step.Step != "land" {
		t.Errorf("landed Mission step = %q, want %q (reasons: why=%q)", landed.Step.Step, "land", landed.Step.Why)
	}
	if landed.Step.LandedSHA != wantSHA {
		t.Errorf("landed Mission landed_sha = %q, want %q", landed.Step.LandedSHA, wantSHA)
	}
	if landed.Step.Why == "" {
		t.Errorf("landed Mission step.why is empty -- Result.Why must always be self-describing")
	}

	if unlanded == nil {
		t.Fatalf("the second Mission is missing from roadmap --json: %s", out)
	}
	if unlanded.Step == nil {
		t.Fatalf("unlanded Mission has no `step` object at all: %+v", unlanded)
	}
	// No run, no receipt, no commit trailer: the honest floor. Must NOT be
	// silently promoted just because a sibling Mission landed.
	if unlanded.Step.Step != "shape" || unlanded.Step.Trust != "unknown" {
		t.Errorf("unlanded Mission step=%q trust=%q, want shape/unknown", unlanded.Step.Step, unlanded.Step.Trust)
	}
	// Every state says how it is known.
	if landed.Step.TrustState != "claimed" || !strings.Contains(landed.Step.KnownBy, "commit "+wantSHA[:7]) {
		t.Errorf("landed Mission trust_state=%q known_by=%q, want claimed naming commit %s", landed.Step.TrustState, landed.Step.KnownBy, wantSHA[:7])
	}
	if unlanded.Step.TrustState != "unknown" || unlanded.Step.KnownBy == "" || unlanded.Step.TrustLabel == "" {
		t.Errorf("unlanded Mission trust_state=%q label=%q known_by=%q, want unknown with text", unlanded.Step.TrustState, unlanded.Step.TrustLabel, unlanded.Step.KnownBy)
	}
}

// A receipt whose project tests passed ran on the work only: no base arm, no
// verifier outcome. `roadmap --json` must not call that Mission verified. It
// names the weaker state and says which check and run it rests on. Before
// 2026-11-13 this read trust "verified" ("verified by project tests").
func TestRoadmapJSONPassedProjectTestIsNotVerified(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("alpha")
	if _, stderr, code := c.run("roadmap", "alpha", "--add", "Tests pass, nothing more", "--status", "now"); code != 0 {
		t.Fatalf("roadmap --add exit %d: %s", code, stderr)
	}
	id := missionIDFromRoadmap(t, c, "alpha")
	dir := supportPath(c.home)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	row := `{"receipt_id":"rc-e2e","run_id":"run-e2e","project":"alpha","kind":"autopilot","reason":"done","graded":"pass","mission_ref":"alpha@` + id + `","finished_at":"2026-11-13T10:00:00Z"}`
	if err := os.WriteFile(filepath.Join(dir, "receipts.jsonl"), []byte(row+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := c.run("roadmap", "alpha", "--json")
	if code != 0 {
		t.Fatalf("roadmap --json exit %d: %s", code, stderr)
	}
	var decoded struct {
		Missions []missionWithStepJSON `json:"missions"`
	}
	if err := json.Unmarshal([]byte(out), &decoded); err != nil || len(decoded.Missions) != 1 || decoded.Missions[0].Step == nil {
		t.Fatalf("decode roadmap --json: %v\n%s", err, out)
	}
	step := decoded.Missions[0].Step
	// Treatment delivered: the receipt was read and linked (step verify,
	// source project_tests). Without this the assertions below pass vacuously.
	if step.Step != "verify" || step.Source != "project_tests" {
		t.Fatalf("the seeded receipt was not linked to the Mission: %+v", step)
	}
	if step.Trust == "verified" || strings.Contains(strings.ToLower(step.Why+step.TrustLabel), "verified") {
		t.Fatalf("a passed project test with no base arm reads verified: %+v", step)
	}
	if step.Trust != "unverified" || step.TrustState != "check_passed_unproven" {
		t.Errorf("trust=%q trust_state=%q, want unverified/check_passed_unproven", step.Trust, step.TrustState)
	}
	for _, want := range []string{"project tests", "run run-e2e", "no base arm ran"} {
		if !strings.Contains(step.KnownBy, want) {
			t.Errorf("known_by %q does not name %q", step.KnownBy, want)
		}
	}
}
