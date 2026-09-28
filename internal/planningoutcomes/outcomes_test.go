package planningoutcomes

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestProjectReportsOnlyConvictedTransitionsAndUnknowns(t *testing.T) {
	start, end, err := WeekBounds("2026-W39")
	if err != nil {
		t.Fatal(err)
	}
	p1, p2, p3 := 2, 1, 3
	snapshots := []Snapshot{
		{Revision: "base", Observed: start.Add(-time.Minute), Missions: map[string]Mission{"m-a": {ID: "m-a", Status: "next", Priority: &p1}, "m-b": {ID: "m-b", Status: "now", Priority: &p2}}},
		{Revision: "start", Observed: start.Add(time.Hour), Missions: map[string]Mission{"m-a": {ID: "m-a", Status: "now", Priority: &p1}, "m-b": {ID: "m-b", Status: "now", Priority: &p3}}},
		{Revision: "done", Observed: start.Add(2 * time.Hour), Missions: map[string]Mission{"m-a": {ID: "m-a", Status: "done", Priority: &p1}, "m-b": {ID: "m-b", Status: "now", Priority: &p3}}},
	}
	report := Project("Demo", "2026-W39", start, end, snapshots, []Commitment{{Ref: "Demo@m-a"}, {Ref: "Demo@m-b", RolledFrom: "2026-W38"}, {Ref: "Demo#3"}})
	if report.Counts.CommittedCurrent != 2 || report.Counts.Carryover != 1 || report.Counts.Started != 1 || report.Counts.Done != 1 || report.Counts.Reprioritized != 1 {
		t.Fatalf("counts = %+v", report.Counts)
	}
	if report.Availability["blocked"].Status != "unavailable" || report.Availability["elapsed"].Status != "unavailable" || report.Availability["committed"].Status != "partial" {
		t.Fatalf("availability = %+v", report.Availability)
	}
	if len(report.Missions) != 2 || report.Missions[0].MissionID != "m-a" || report.Missions[1].MissionID != "m-b" {
		t.Fatalf("missions = %+v", report.Missions)
	}
}

func TestMissingHistoricalIDsMakeTransitionCoveragePartial(t *testing.T) {
	start, end, _ := WeekBounds("2026-W39")
	report := Project("Demo", "2026-W39", start, end, []Snapshot{
		{Observed: start.Add(-time.Minute), Missions: map[string]Mission{}, MissingIDs: 1},
		{Observed: start.Add(time.Hour), Missions: map[string]Mission{}, MissingIDs: 1},
	}, nil)
	if report.Availability["started"].Status != "partial" || !strings.Contains(report.Availability["started"].Reason, "without durable ids") {
		t.Fatalf("availability = %+v", report.Availability)
	}
}

func TestWeekBoundsRejectsNonexistentWeek(t *testing.T) {
	if _, _, err := WeekBounds("2025-W53"); err == nil {
		t.Fatal("accepted nonexistent ISO week")
	}
	if _, _, err := WeekBounds("week-39"); err == nil {
		t.Fatal("accepted malformed week")
	}
}

func TestWeekBoundsInUsesCalendarLocation(t *testing.T) {
	location := time.FixedZone("operator", -4*60*60)
	start, end, err := WeekBoundsIn("2026-W39", location)
	if err != nil {
		t.Fatal(err)
	}
	if start.Location() != location || start.Hour() != 0 || end.Sub(start) != 7*24*time.Hour {
		t.Fatalf("unexpected local week bounds: %s .. %s", start, end)
	}
	if got := start.UTC().Format(time.RFC3339); got != "2026-09-21T04:00:00Z" {
		t.Fatalf("UTC boundary = %s", got)
	}
	if _, _, err := WeekBoundsIn("2026-W39", nil); err == nil {
		t.Fatal("expected a nil location to fail closed")
	}
}

func TestLoadGitHistoryUsesCommittedSnapshotsAndBaseline(t *testing.T) {
	repo := t.TempDir()
	runGit(t, repo, "init", "-q")
	runGit(t, repo, "config", "user.name", "Commandem Test")
	runGit(t, repo, "config", "user.email", "commandem-test@users.noreply.github.com")
	writeCommit := func(at, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(repo, "commandem.toml"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		runGit(t, repo, "add", "commandem.toml")
		cmd := exec.Command("git", "-C", repo, "commit", "-q", "-m", "roadmap")
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+at, "GIT_COMMITTER_DATE="+at)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("commit: %v: %s", err, out)
		}
	}
	writeCommit("2026-09-20T12:00:00Z", "[[mission]]\nid='m-a'\ntitle='A'\nstatus='next'\n")
	writeCommit("2026-09-22T12:00:00Z", "[[mission]]\nid='m-a'\ntitle='A'\nstatus='now'\n")
	// The report interval is half-open; the next Monday belongs to W40.
	writeCommit("2026-09-28T00:00:00Z", "[[mission]]\nid='m-a'\ntitle='A'\nstatus='done'\n")
	// Uncommitted state must not appear.
	if err := os.WriteFile(filepath.Join(repo, "commandem.toml"), []byte("[[mission]]\nid='m-a'\ntitle='A'\nstatus='later'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	start, end, _ := WeekBounds("2026-W39")
	snapshots, err := LoadGitHistory(repo, start, end)
	if err != nil {
		t.Fatal(err)
	}
	if len(snapshots) != 2 || snapshots[0].Missions["m-a"].Status != "next" || snapshots[1].Missions["m-a"].Status != "now" {
		t.Fatalf("snapshots = %+v", snapshots)
	}
}

func TestParseSnapshotRejectsDuplicateIDsWithoutLeakingBody(t *testing.T) {
	_, err := ParseSnapshot("x", time.Now(), []byte("[[mission]]\nid='m-a'\ntitle='secret one'\nstatus='next'\n[[mission]]\nid='m-a'\ntitle='secret two'\nstatus='now'\n"))
	if err == nil || strings.Contains(err.Error(), "secret") {
		t.Fatalf("error = %v", err)
	}
}

func runGit(t *testing.T, repo string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", repo}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, out)
	}
}
