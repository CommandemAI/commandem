package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/workbench"
)

func takeJSON(t *testing.T, provider, project string) (int, map[string]any) {
	t.Helper()
	code, out := execVerb(t, "workbench", "take", provider, project, "--json")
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
	seedReservation(t, "gone", workbench.Reservation{Slot: "claude-1", PID: 2147483000,
		At: time.Now().Add(-workbench.ReservationGrace - time.Minute).UTC()})
	_, b := takeJSON(t, "claude", "gone")
	if b["agent"] != "claude-1" || b["created"] == true {
		t.Fatalf("expired reservation must be reclaimable: %+v", b)
	}
	// Dead owner but still inside the grace: stays busy.
	seedReservation(t, "gone", workbench.Reservation{Slot: "claude-1", PID: 2147483000, At: time.Now().UTC()})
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
