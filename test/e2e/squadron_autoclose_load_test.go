package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/admiral"
)

const squadronFixtureLoad = "COMMANDEM_C1_FIXTURE_LOAD"

// Build an alternate fixture CLI that pins only the Lookout load observation.
// The shipped binary and all other E2E commands use the real load source.
var squadronLoadFixture = sync.OnceValues(func() (string, error) {
	dir := filepath.Join(filepath.Dir(binPath), "squadron-load-fixture")
	if err := os.Mkdir(dir, 0o700); err != nil {
		return "", err
	}
	source, err := filepath.Abs(filepath.Join("..", "..", "cmd", "commandem", "admiral.go"))
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(source)
	if err != nil {
		return "", err
	}
	const observe = "snap := sysmon.Read(0)"
	if strings.Count(string(data), observe) != 1 {
		return "", fmt.Errorf("expected one Lookout load observation in admiral.go")
	}
	const pin = `
			switch os.Getenv("` + squadronFixtureLoad + `") {
			case "quiet":
				snap.LoadPerCore = 0
			case "heavy":
				snap.LoadPerCore = 3.5375
			case "whole":
				snap.LoadPerCore = admiral.LoadSkipLine + 0.5
			}`
	fixture := filepath.Join(dir, "admiral.go")
	if err := os.WriteFile(fixture, []byte(strings.Replace(string(data), observe, observe+pin, 1)), 0o600); err != nil {
		return "", err
	}
	overlay, err := json.Marshal(map[string]any{"Replace": map[string]string{source: fixture}})
	if err != nil {
		return "", err
	}
	overlayPath := filepath.Join(dir, "overlay.json")
	if err := os.WriteFile(overlayPath, overlay, 0o600); err != nil {
		return "", err
	}
	binary := filepath.Join(dir, filepath.Base(binPath))
	cmd := exec.Command("go", "build", "-p", "2", "-overlay", overlayPath, "-o", binary, "github.com/CommandemAI/commandem/cmd/commandem")
	if output, err := cmd.CombinedOutput(); err != nil {
		return "", fmt.Errorf("build Lookout load fixture: %w\n%s", err, output)
	}
	return binary, nil
})

func tickSquadronWithLoad(t *testing.T, f takeLeaseFixture, load string) {
	t.Helper()
	binary, err := squadronLoadFixture()
	if err != nil {
		t.Fatal(err)
	}
	out, stderr, code := f.runBinary(t, binary, "", []string{squadronFixtureLoad + "=" + load}, "admiral", "tick", "--once", "--json")
	if code != 0 {
		t.Fatalf("admiral tick (%s) = %d: %s%s", load, code, out, stderr)
	}
	var result struct {
		Tick struct {
			Whole bool   `json:"skipped"`
			Heavy bool   `json:"heavy_skipped"`
			Why   string `json:"skip_reason"`
		} `json:"tick"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil ||
		result.Tick.Heavy != (load == "heavy") || result.Tick.Whole != (load == "whole") ||
		(load != "quiet" && !strings.Contains(result.Tick.Why, "load")) {
		t.Fatalf("unexpected tick for %s load: %v, %s", load, err, out)
	}
}

func TestSquadronAutoCloseReportsLatestLoadDeferral(t *testing.T) {
	f := newSquadronWorkbenchFixture(t)
	addSquadronCloseCommit(t, f)
	runSquadronAutoClose(t, f.takeLeaseFixture, "squadron", "leave", "--squadron", f.id, "--as", "builder", "--done")
	gitIn(t, f.repo, "merge", "--ff-only", "agent/codex-1")
	statePath := filepath.Join(f.state, "admiral", "state.json")
	boardPath := filepath.Join(f.state, "squadrons", f.id+".json")
	read := func(path string) []byte {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	show := func(load float64, whole bool) {
		t.Helper()
		beforeBoard := read(boardPath)
		out := runSquadronAutoClose(t, f.takeLeaseFixture, "squadron", "show", f.id, "--json")
		var result struct {
			Squadron struct {
				Open     bool `json:"open"`
				Ready    bool `json:"auto_close_ready"`
				Deferred *struct {
					At         time.Time `json:"at"`
					Whole      bool      `json:"whole_tick"`
					Load       float64   `json:"load_per_core"`
					Reconcile  float64   `json:"reconciliation_limit_per_core"`
					WholeLimit float64   `json:"tick_limit_per_core"`
				} `json:"auto_close_deferred"`
			} `json:"squadron"`
		}
		if err := json.Unmarshal([]byte(out), &result); err != nil || !result.Squadron.Open || !result.Squadron.Ready {
			t.Fatalf("expected open and independently ready: %v, %s", err, out)
		}
		text := runSquadronAutoClose(t, f.takeLeaseFixture, "squadron", "show", f.id)
		deferInfo := result.Squadron.Deferred
		if load == 0 {
			if deferInfo != nil || strings.Contains(text, "auto-close deferred") {
				t.Errorf("unproved load deferral reported: %+v, %s", deferInfo, text)
			}
		} else {
			state, _, err := admiral.LoadState(filepath.Dir(statePath), false)
			if err != nil || state.LastTick == nil {
				t.Fatalf("tick state unavailable: %v", err)
			}
			if deferInfo == nil || deferInfo.Load != load || deferInfo.Whole != whole ||
				deferInfo.Reconcile != admiral.LoadHeavyLine || !deferInfo.At.Equal(*state.LastTick) ||
				(whole && deferInfo.WholeLimit != admiral.LoadSkipLine) ||
				(!whole && deferInfo.WholeLimit != 0) {
				t.Errorf("latest load deferral missing or wrong: %+v", deferInfo)
			}
			if !strings.Contains(text, "auto-close deferred") ||
				!strings.Contains(text, fmt.Sprintf("%.1f per core", load)) ||
				!strings.Contains(text, "reconciliation limit 2.5") ||
				strings.Contains(text, "whole tick") != whole {
				t.Errorf("load deferral text missing or wrong: %s", text)
			}
		}
		if !bytes.Equal(beforeBoard, read(boardPath)) {
			t.Fatal("show wrote the board")
		}
	}

	show(0, false) // No state yet. The board is already eligible.
	if _, err := os.Stat(statePath); !os.IsNotExist(err) {
		t.Fatalf("unobserved Lookout state should stay absent: %v", err)
	}
	tickSquadronWithLoad(t, f.takeLeaseFixture, "heavy")
	heavyState := read(statePath)
	show(3.5375, false)
	if !bytes.Equal(heavyState, read(statePath)) {
		t.Fatal("heavy deferral read modified Lookout state")
	}
	tickSquadronWithLoad(t, f.takeLeaseFixture, "whole")
	wholeState := read(statePath)
	show(6.5, true)
	if !bytes.Equal(wholeState, read(statePath)) {
		t.Fatal("whole deferral read modified Lookout state")
	}

	var loaded admiral.StateFile
	if err := json.Unmarshal(heavyState, &loaded); err != nil {
		t.Fatal(err)
	}
	writeState := func(s admiral.StateFile) {
		t.Helper()
		b, err := json.Marshal(s)
		if err != nil {
			t.Fatal(err)
		}
		writeF(t, statePath, string(b))
	}
	paused := loaded
	paused.State = admiral.StatePaused
	writeState(paused)
	show(0, false)
	stale := loaded
	later := stale.LastTick.Add(time.Second)
	stale.LastTick = &later
	writeState(stale)
	show(0, false)
	writeF(t, statePath, "{")
	show(0, false)
	if string(read(statePath)) != "{" {
		t.Fatal("show rewrote unreadable Lookout state")
	}
	writeF(t, statePath, string(wholeState))
	tickSquadronWithLoad(t, f.takeLeaseFixture, "quiet")
	assertSquadronAutoClose(t, f, false, "")
}
