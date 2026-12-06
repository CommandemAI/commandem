package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/wblease"
	"github.com/CommandemAI/commandem/internal/workbench"
)

func takeJSON(t *testing.T, provider, project string) (int, map[string]any) {
	t.Helper()
	// Stdout only: --json must carry just the object; notes belong on stderr.
	code, out := execVerbStdout(t, "workbench", "take", provider, project, "--json")
	var res struct {
		Take map[string]any `json:"take"`
	}
	if code == 0 {
		if err := json.Unmarshal([]byte(out), &res); err != nil {
			t.Fatalf("take json: %v\n%s", err, out)
		}
	}
	return code, res.Take
}

func TestWorkbenchTakeCreatesUpToPoolThenReuses(t *testing.T) {
	wbpruneHome(t)
	repo := wbpruneRepo(t, "pool")
	if code, out := execVerb(t, "prefs", "--set", "workbench_pool_size", "2"); code != 0 {
		t.Fatalf("prefs: %d %s", code, out)
	}

	code, a := takeJSON(t, "claude", "pool")
	if code != 0 || a["agent"] != "claude-1" || a["created"] != true {
		t.Fatalf("first take = %d %+v", code, a)
	}
	// Slot 1 is reserved for its taker until released; once released (clean,
	// landed, nobody inside) it is reused, no new slot.
	if code, out := execVerb(t, "workbench", "take", "--release", "claude-1", "pool"); code != 0 {
		t.Fatalf("release: %d %s", code, out)
	}
	code, b := takeJSON(t, "claude", "pool")
	if code != 0 || b["agent"] != "claude-1" || b["created"] == true {
		t.Fatalf("second take must reuse claude-1: %d %+v", code, b)
	}
	want, _ := filepath.EvalSymlinks(wbpruneWorktree(repo, "pool", "claude-1"))
	got, _ := filepath.EvalSymlinks(b["dir"].(string))
	if got != want {
		t.Fatalf("dir = %v want %s", b["dir"], want)
	}

	// Dirty slot 1 -> take creates slot 2.
	if err := os.WriteFile(filepath.Join(b["dir"].(string), "wip.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, c := takeJSON(t, "claude", "pool")
	if code != 0 || c["agent"] != "claude-2" || c["created"] != true {
		t.Fatalf("third take = %d %+v", code, c)
	}
	// Dirty slot 2 as well -> pool exhausted, refused, nothing created.
	if err := os.WriteFile(filepath.Join(c["dir"].(string), "wip.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, out := execVerb(t, "workbench", "take", "claude", "pool")
	if code == 0 || !strings.Contains(out, "uncommitted") {
		t.Fatalf("exhausted pool must refuse with reasons: %d %s", code, out)
	}
	if _, err := os.Stat(wbpruneWorktree(repo, "pool", "claude-3")); err == nil {
		t.Fatal("pool cap exceeded")
	}
	// Another provider has its own pool.
	if code, d := takeJSON(t, "codex", "pool"); code != 0 || d["agent"] != "codex-1" {
		t.Fatalf("codex take = %d %+v", code, d)
	}
}

func TestWorkbenchTakeBringsFreeSlotToTrunkAndSkipsUnlanded(t *testing.T) {
	wbpruneHome(t)
	repo := wbpruneRepo(t, "trunky")
	_, a := takeJSON(t, "claude", "trunky")
	dir := a["dir"].(string)
	if code, out := execVerb(t, "workbench", "take", "--release", "claude-1", "trunky"); code != 0 {
		t.Fatalf("release: %d %s", code, out)
	}

	// Trunk advances while the slot sits idle.
	if err := os.WriteFile(filepath.Join(repo, "next.txt"), []byte("n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wbpruneGit(t, repo, nil, "add", "-A")
	wbpruneGit(t, repo, nil, "commit", "-q", "-m", "next")
	code, b := takeJSON(t, "claude", "trunky")
	if code != 0 || b["agent"] != "claude-1" {
		t.Fatalf("take = %d %+v", code, b)
	}
	if _, err := os.Stat(filepath.Join(dir, "next.txt")); err != nil {
		t.Fatalf("free slot was not brought to trunk: %v", err)
	}

	// An unlanded commit makes the slot not free; take goes to claude-2.
	if err := os.WriteFile(filepath.Join(dir, "mine.txt"), []byte("m"), 0o644); err != nil {
		t.Fatal(err)
	}
	wbpruneGit(t, dir, nil, "add", "-A")
	wbpruneGit(t, dir, nil, "commit", "-q", "-m", "mine")
	code, c := takeJSON(t, "claude", "trunky")
	if code != 0 || c["agent"] != "claude-2" {
		t.Fatalf("take with unlanded slot 1 = %d %+v", code, c)
	}
}

func seedReservation(t *testing.T, project string, r workbench.Reservation) {
	t.Helper()
	if err := reservationStore(project).Save([]workbench.Reservation{r}); err != nil {
		t.Fatal(err)
	}
}

func TestWorkbenchTakeReservedSlotIsBusyForOthersAndShownInLs(t *testing.T) {
	wbpruneHome(t)
	wbpruneRepo(t, "resv")
	_, a := takeJSON(t, "claude", "resv")
	if a["reserved_until"] == nil || a["reserved_until"] == "" {
		t.Fatalf("take json lacks reserved_until: %+v", a)
	}
	// Same slot is not handed out again; a new one is created instead.
	_, b := takeJSON(t, "claude", "resv")
	if b["agent"] != "claude-2" {
		t.Fatalf("reserved claude-1 was handed out again: %+v", b)
	}
	code, out := execVerb(t, "workbench", "ls", "resv")
	if code != 0 || !strings.Contains(out, "reserved by pid") {
		t.Fatalf("ls must say why claude-1 is busy: %d %s", code, out)
	}
}

func TestWorkbenchTakeReservationExpiresWhenOwnerGoneAndSlotUntouched(t *testing.T) {
	wbpruneHome(t)
	wbpruneRepo(t, "gone")
	takeJSON(t, "claude", "gone")
	// Dead owner, reserved longer ago than the grace, slot untouched.
	seedReservation(t, "gone", workbench.Reservation{Slot: "claude-1", PID: 2147483000, OwnerKnown: true,
		At: time.Now().Add(-workbench.ReservationGrace - time.Minute).UTC()})
	_, b := takeJSON(t, "claude", "gone")
	if b["agent"] != "claude-1" || b["created"] == true {
		t.Fatalf("expired reservation must be reclaimable: %+v", b)
	}
	// Dead owner but still inside the grace: stays busy.
	seedReservation(t, "gone", workbench.Reservation{Slot: "claude-1", PID: 2147483000, OwnerKnown: true, At: time.Now().UTC()})
	_, c := takeJSON(t, "claude", "gone")
	if c["agent"] != "claude-2" {
		t.Fatalf("reservation inside the grace must hold: %+v", c)
	}
}

func TestWorkbenchTakeDropsReservationOnceWorkAppears(t *testing.T) {
	wbpruneHome(t)
	wbpruneRepo(t, "work")
	_, a := takeJSON(t, "claude", "work")
	if err := os.WriteFile(filepath.Join(a["dir"].(string), "wip.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, _ := takeJSON(t, "claude", "work") // creates claude-2; settles claude-1
	if code != 0 {
		t.Fatalf("take: %d", code)
	}
	held, _, err := reservationStore("work").Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range held {
		if r.Slot == "claude-1" {
			t.Fatalf("reservation for a slot with work was kept: %+v", held)
		}
	}
}

func TestWorkbenchTakeUnknownOwnerHeldPastGraceUntilTTL(t *testing.T) {
	wbpruneHome(t)
	wbpruneRepo(t, "unk")
	takeJSON(t, "claude", "unk")
	// Fallback owner (the exiting take process): no grace, a lane may read for minutes.
	seedReservation(t, "unk", workbench.Reservation{Slot: "claude-1", PID: 2147483000,
		At: time.Now().Add(-10 * time.Minute).UTC()})
	if _, b := takeJSON(t, "claude", "unk"); b["agent"] != "claude-2" {
		t.Fatalf("unknown-owner reservation must hold past the grace: %+v", b)
	}
	seedReservation(t, "unk", workbench.Reservation{Slot: "claude-1", PID: 2147483000,
		At: time.Now().Add(-workbench.ReservationTTL - time.Minute).UTC()})
	if _, b := takeJSON(t, "claude", "unk"); b["agent"] != "claude-1" {
		t.Fatalf("unknown-owner reservation must lapse at the TTL: %+v", b)
	}
}

func TestWorkbenchTakeOwnerOverrideEnv(t *testing.T) {
	wbpruneHome(t)
	wbpruneRepo(t, "envo")
	t.Setenv("COMMANDEM_TAKE_OWNER_PID", strconv.Itoa(os.Getpid()))
	takeJSON(t, "claude", "envo")
	held, _, err := reservationStore("envo").Load()
	if err != nil || len(held) != 1 || held[0].PID != os.Getpid() || !held[0].OwnerKnown {
		t.Fatalf("override not recorded: %+v %v", held, err)
	}
}

func TestWorkbenchRmClearsReservationWhenFolderAlreadyGone(t *testing.T) {
	wbpruneHome(t)
	repo := wbpruneRepo(t, "gonef")
	takeJSON(t, "claude", "gonef")
	if err := os.RemoveAll(wbpruneWorktree(repo, "gonef", "claude-1")); err != nil {
		t.Fatal(err)
	}
	// git no longer knows the worktree either: rm takes the dead-entry path.
	wbpruneGit(t, repo, nil, "worktree", "prune")
	execVerb(t, "workbench", "rm", "claude-1", "gonef")
	held, _, _ := reservationStore("gonef").Load()
	if len(held) != 0 {
		t.Fatalf("rm left a reservation for a removed slot: %+v", held)
	}
}

func TestTakeSessionIDFallsBackToEngineEnv(t *testing.T) {
	t.Setenv("COMMANDEM_SESSION_ID", "")
	t.Setenv("CLAUDE_CODE_SESSION_ID", "engine-session")
	if got := takeSessionID(); got != "engine-session" {
		t.Fatalf("engine env fallback = %q", got)
	}
	t.Setenv("COMMANDEM_SESSION_ID", " explicit ")
	if got := takeSessionID(); got != "explicit" {
		t.Fatalf("explicit variable must win: %q", got)
	}
}

// landPlain merges the slot's branch into trunk with a plain no-ff merge (as a
// coordinator land script does), never through `workbench land`.
func landPlain(t *testing.T, repo, slotDir, file string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(slotDir, file), []byte("w"), 0o644); err != nil {
		t.Fatal(err)
	}
	wbpruneGit(t, slotDir, nil, "add", "-A")
	wbpruneGit(t, slotDir, nil, "commit", "-q", "-m", "slot work "+file)
	branch := wbpruneGit(t, slotDir, nil, "rev-parse", "--abbrev-ref", "HEAD")
	wbpruneGit(t, repo, nil, "merge", "--no-ff", "-q", "-m", "land "+file, branch)
}

func TestWorkbenchTakePlainMergedSlotIsFreeAndAtTrunk(t *testing.T) {
	wbpruneHome(t)
	repo := wbpruneRepo(t, "plainm")
	_, a := takeJSON(t, "claude", "plainm")
	dir := a["dir"].(string)
	execVerb(t, "workbench", "take", "--release", "claude-1", "plainm")
	landPlain(t, repo, dir, "w.txt")
	code, b := takeJSON(t, "claude", "plainm")
	if code != 0 || b["agent"] != "claude-1" || b["created"] == true {
		t.Fatalf("plain-merged slot must be free: %d %+v", code, b)
	}
	if head, trunk := wbpruneGit(t, dir, nil, "rev-parse", "HEAD"), wbpruneGit(t, repo, nil, "rev-parse", "main"); head != trunk {
		t.Fatalf("slot at %s, trunk at %s", head, trunk)
	}
}

func TestWorkbenchTakeKeepsLeftoverFilesOnKeepBranch(t *testing.T) {
	wbpruneHome(t)
	repo := wbpruneRepo(t, "leftk")
	_, a := takeJSON(t, "claude", "leftk")
	dir := a["dir"].(string)
	execVerb(t, "workbench", "take", "--release", "claude-1", "leftk")
	landPlain(t, repo, dir, "w.txt")
	if err := os.WriteFile(filepath.Join(dir, "leftover.txt"), []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	code, b := takeJSON(t, "claude", "leftk")
	if code != 0 || b["agent"] != "claude-1" || b["created"] == true {
		t.Fatalf("landed slot with leftovers must be free: %d %+v", code, b)
	}
	if st := wbpruneGit(t, dir, nil, "status", "--porcelain", "--untracked-files=all"); st != "" {
		t.Fatalf("slot not clean: %q", st)
	}
	keeps := wbpruneGit(t, repo, nil, "branch", "--list", "keep/claude-1-*")
	if keeps == "" {
		t.Fatalf("no keep/claude-1-* branch")
	}
	name := strings.TrimSpace(strings.TrimPrefix(strings.Fields(keeps)[len(strings.Fields(keeps))-1], "*"))
	if got := wbpruneGit(t, repo, nil, "show", name+":leftover.txt"); got != "keep me" {
		t.Fatalf("keep branch lacks the leftover: %q", got)
	}
	if head, trunk := wbpruneGit(t, dir, nil, "rev-parse", "HEAD"), wbpruneGit(t, repo, nil, "rev-parse", "main"); head != trunk {
		t.Fatalf("slot at %s, trunk at %s", head, trunk)
	}
}

func TestWorkbenchTakeDeadOwnerLandedSlotFreesInsideGrace(t *testing.T) {
	wbpruneHome(t)
	repo := wbpruneRepo(t, "deadl")
	_, a := takeJSON(t, "claude", "deadl")
	dir := a["dir"].(string)
	landPlain(t, repo, dir, "w.txt")
	// Owner gone, reservation fresh (inside the grace the old rule honors).
	seedReservation(t, "deadl", workbench.Reservation{Slot: "claude-1", PID: 2147483000, OwnerKnown: true, At: time.Now().UTC()})
	code, b := takeJSON(t, "claude", "deadl")
	if code != 0 || b["agent"] != "claude-1" || b["created"] == true {
		t.Fatalf("dead-owner landed slot must free at once: %d %+v", code, b)
	}
}

func TestWorkbenchTakeLeavesUncommittedSlotBehindTrunkAlone(t *testing.T) {
	wbpruneHome(t)
	repo := wbpruneRepo(t, "liveedit")
	_, a := takeJSON(t, "claude", "liveedit")
	dir := a["dir"].(string)
	// Zero commits, live edits, trunk moves on, owner process is alive.
	if err := os.WriteFile(filepath.Join(dir, "live.txt"), []byte("mine"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "next.txt"), []byte("n"), 0o644); err != nil {
		t.Fatal(err)
	}
	wbpruneGit(t, repo, nil, "add", "-A")
	wbpruneGit(t, repo, nil, "commit", "-q", "-m", "next")
	seedReservation(t, "liveedit", workbench.Reservation{Slot: "claude-1", PID: os.Getpid(), PIDStart: workbench.ProcessStart(os.Getpid()), OwnerKnown: true, At: time.Now().UTC()})
	code, b := takeJSON(t, "claude", "liveedit")
	if code != 0 || b["agent"] != "claude-2" {
		t.Fatalf("slot with live edits must stay busy: %d %+v", code, b)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "live.txt")); err != nil || string(got) != "mine" {
		t.Fatalf("live edits moved: %q %v", got, err)
	}
	if k := wbpruneGit(t, repo, nil, "branch", "--list", "keep/*"); k != "" {
		t.Fatalf("keep branch created: %s", k)
	}
}

// Audit 2026-12-06 finding 1: a REUSED slot (take fast-forwarded it to trunk)
// with uncommitted, never-committed work and an unknown owner must stay busy
// when trunk moves on. The old reflog rule read take's own fast-forward as
// "landed" and moved the live edits to keep/ under the worker.
func TestWorkbenchTakeLeavesReusedSlotWithUncommittedWorkAlone(t *testing.T) {
	wbpruneHome(t)
	repo := wbpruneRepo(t, "reuse")
	_, a := takeJSON(t, "claude", "reuse")
	dir := a["dir"].(string)
	execVerb(t, "workbench", "take", "--release", "claude-1", "reuse")
	landPlain(t, repo, dir, "first.txt")
	if code, b := takeJSON(t, "claude", "reuse"); code != 0 || b["agent"] != "claude-1" {
		t.Fatalf("setup: the landed slot must be reused: %d %+v", code, b)
	}
	// The new worker edits without committing; its reservation names no live
	// owner (unknown owner), and trunk moves on through another lane.
	if err := os.WriteFile(filepath.Join(dir, "live-edit.txt"), []byte("in progress"), 0o644); err != nil {
		t.Fatal(err)
	}
	seedReservation(t, "reuse", workbench.Reservation{Slot: "claude-1", PID: 2147483000, OwnerKnown: false, At: time.Now().UTC().Add(-2 * workbench.ReservationTTL)})
	// In production the in-process take exits, so no live lease owner remains;
	// drop the lease this in-process take left behind to match.
	if err := wblease.Default().Delete(workbench.Slugify("reuse"), "reuse", "claude-1"); err != nil {
		t.Fatal(err)
	}
	wbpruneGit(t, repo, nil, "commit", "--allow-empty", "-q", "-m", "other lane lands")
	_, b := takeJSON(t, "claude", "reuse")
	if b["agent"] == "claude-1" {
		t.Fatalf("a reused slot with uncommitted work must not be handed out: %+v", b)
	}
	if got, err := os.ReadFile(filepath.Join(dir, "live-edit.txt")); err != nil || string(got) != "in progress" {
		t.Fatalf("the live edit was moved or lost: %q %v", got, err)
	}
	if keeps := wbpruneGit(t, repo, nil, "branch", "--list", "keep/claude-1-*"); keeps != "" {
		t.Fatalf("live work was swept to a keep branch: %s", keeps)
	}
}
