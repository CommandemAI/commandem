package missionstep

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

// Mission m-3dcd3ddc: the Timeline needs WHEN a Mission landed and WHEN its
// check was seen to pass. Both come from records that already exist (the
// landing commit's committer date, the verdict's StackedAt); nothing here
// invents a time.

// landCommitAt commits with a pinned committer and author date so the test
// can assert the exact time scanLand reports.
func landCommitAt(t *testing.T, dir, name, msg, date string) string {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), []byte(date), 0o644); err != nil {
		t.Fatal(err)
	}
	landRunGit(t, dir, "add", "-A")
	cmd := exec.Command("git", "commit", "-q", "-m", msg)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_COMMITTER_DATE="+date, "GIT_AUTHOR_DATE="+date)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v\n%s", err, out)
	}
	return strings.TrimSpace(landRunGit(t, dir, "rev-parse", "HEAD"))
}

func TestScanLandRecordsEarliestLandingTime(t *testing.T) {
	dir := newLandRepo(t)
	first := landCommitAt(t, dir, "a.txt", "feat: first\n\nMission: m-40000001", "2026-11-10T09:00:00Z")
	landCommitAt(t, dir, "a.txt", "feat: follow-up\n\nMission: m-40000001", "2026-11-12T09:00:00Z")

	scan, err := scanLand(dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if scan.Land["m-40000001"] != first {
		t.Fatalf("land sha = %q, want earliest %q", scan.Land["m-40000001"], first)
	}
	want := time.Date(2026, 11, 10, 9, 0, 0, 0, time.UTC)
	if got := scan.LandAt["m-40000001"]; !got.Equal(want) {
		t.Fatalf("LandAt = %v, want the EARLIEST landing commit time %v", got, want)
	}
}

func TestLandCacheCarriesLandedAtAndRescansOlderEntries(t *testing.T) {
	dir := newLandRepo(t)
	landCommitAt(t, dir, "a.txt", "feat: x\n\nMission: m-40000002", "2026-11-11T10:30:00Z")
	want := time.Date(2026, 11, 11, 10, 30, 0, 0, time.UTC)

	t.Setenv("COMMANDEM_HOME", t.TempDir())
	c := LoadLandCache()
	scan, _ := c.ResolveScan("proj", dir)
	if !scan.LandAt["m-40000002"].Equal(want) {
		t.Fatalf("cold ResolveScan LandAt = %v, want %v", scan.LandAt["m-40000002"], want)
	}
	if err := c.Save(); err != nil {
		t.Fatal(err)
	}
	before := landScanCalls.Load()
	warm, _ := LoadLandCache().ResolveScan("proj", dir)
	if landScanCalls.Load() != before {
		t.Fatal("a warm cache with land_at re-ran git log")
	}
	if !warm.LandAt["m-40000002"].Equal(want) {
		t.Fatalf("reloaded LandAt = %v, want %v", warm.LandAt["m-40000002"], want)
	}

	// An entry written by an older binary (same HEAD, land set, no land_at)
	// must re-scan once rather than report landings with no time.
	old := LoadLandCache()
	entry := old.data.Projects["proj"]
	entry.LandAt = nil
	old.data.Projects["proj"] = entry
	before = landScanCalls.Load()
	again, _ := old.ResolveScan("proj", dir)
	if landScanCalls.Load() != before+1 {
		t.Fatal("an older cache entry without land_at was trusted; it must re-scan")
	}
	if !again.LandAt["m-40000002"].Equal(want) {
		t.Fatalf("re-scanned LandAt = %v, want %v", again.LandAt["m-40000002"], want)
	}
}

func TestDeriveEmitsLandedAt(t *testing.T) {
	in := Input{Project: fixtureProject(), Mission: fixtureMission("m-00000001", "now"),
		Land: LandInfo{Landed: true, SHA: "abc1234def", At: time.Date(2026, 11, 3, 4, 5, 6, 0, time.UTC)}}
	if got := Derive(in); got.LandedAt != "2026-11-03T04:05:06Z" {
		t.Fatalf("landed_at = %q, want 2026-11-03T04:05:06Z", got.LandedAt)
	}
	in.Land.At = time.Time{}
	if got := Derive(in); got.LandedAt != "" {
		t.Fatalf("a landing with no recorded time invented landed_at %q", got.LandedAt)
	}
	in.Land = LandInfo{}
	if got := Derive(in); got.LandedAt != "" {
		t.Fatalf("an unlanded Mission has landed_at %q", got.LandedAt)
	}
}

func TestDeriveCheckedAtOnlyForVerified(t *testing.T) {
	stacked := time.Date(2026, 11, 14, 8, 0, 0, 0, time.UTC)
	item := fixtureOperationVerdict(t, "m-00000001")
	item.At = stacked
	got := Derive(operationInput(item))
	if got.TrustState != "verified" {
		t.Fatalf("fixture did not read verified: %+v", got)
	}
	if got.CheckedAt != "2026-11-14T08:00:00Z" {
		t.Fatalf("checked_at = %q, want the verdict's recorded time", got.CheckedAt)
	}

	// A verified verdict with no recorded time stays without checked_at.
	item.At = time.Time{}
	if got := Derive(operationInput(item)); got.CheckedAt != "" {
		t.Fatalf("checked_at invented for an untimed verdict: %q", got.CheckedAt)
	}

	// A passing project test is not verified, so it carries no checked_at
	// even though the receipt has a finish time.
	in := Input{Project: fixtureProject(), Mission: fixtureMission("m-00000001", "now"),
		Receipts: []agents.Receipt{{Project: "demo", MissionRef: "demo@m-00000001", Graded: "pass", FinishedAt: stacked}}}
	got = Derive(in)
	if got.TrustState == "verified" {
		t.Fatalf("project-test pass read verified: %+v", got)
	}
	if got.CheckedAt != "" {
		t.Fatalf("checked_at = %q on a %s Mission; only verified counts as checked", got.CheckedAt, got.TrustState)
	}
}
