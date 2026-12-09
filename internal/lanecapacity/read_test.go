package lanecapacity

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/buildslot"
	"github.com/CommandemAI/commandem/internal/squadron"
)

func TestReadDoesNotCreateStateOrRepairCorruption(t *testing.T) {
	root := filepath.Join(t.TempDir(), "missing")
	r := Read(context.Background(), root, t.TempDir(), 1, 0, nil, time.Now())
	if r.SchemaVersion != 1 || r.Verdict == "available" {
		t.Fatalf("unknown account data must stay unknown: %+v", r)
	}
	if _, err := os.Stat(root); !os.IsNotExist(err) {
		t.Fatalf("read created support state: %v", err)
	}
	dir := filepath.Join(root, "squadrons")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "sq-1234abcd.json")
	bad := []byte("{broken")
	if err := os.WriteFile(path, bad, 0600); err != nil {
		t.Fatal(err)
	}
	r = Read(context.Background(), root, t.TempDir(), 1, 0, nil, time.Now())
	raw, err := os.ReadFile(path)
	if err != nil || string(raw) != string(bad) {
		t.Fatalf("read repaired corrupt state: %s %v", raw, err)
	}
	if !strings.Contains(strings.Join(r.Unavailable, " "), "sq-1234abcd") {
		t.Fatal("corrupt evidence silently disappeared")
	}
}
func TestExistingBuildLockIsObserved(t *testing.T) {
	root := t.TempDir()
	t.Setenv("COMMANDEM_SUPPORT_DIR", root)
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	held, err := buildslot.Acquire(ctx, 1, "fixture-build", "fixture", nil)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Release()
	b, busy, err := readBuild(filepath.Join(root, "slots", "slot-0.lock"), 0, false)
	if err != nil || !busy || b.Label != "fixture-build" {
		t.Fatalf("held build not visible: %+v, %v, %v", b, busy, err)
	}
}

func TestOpenSquadronReadDoesNotBackfillHandles(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "squadrons")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, id := range []string{"sq-1234abcd", "sq-5678abcd"} {
		sq := squadron.Squadron{SchemaVersion: squadron.CurrentSchemaVersion, ID: id, Project: "fixture", Title: "Open board"}
		if id == "sq-5678abcd" {
			sq.ClosedAt = &now
		}
		raw, err := json.Marshal(sq)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, id+".json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	path := filepath.Join(dir, "sq-1234abcd.json")
	before, _ := os.ReadFile(path)
	report := Read(t.Context(), root, t.TempDir(), 1, 0, nil, now)
	after, _ := os.ReadFile(path)
	if len(report.OpenSquadrons) != 1 || report.OpenSquadrons[0].ID != "sq-1234abcd" || string(before) != string(after) {
		t.Fatalf("open squadron projection changed source state: %+v", report.OpenSquadrons)
	}
}
