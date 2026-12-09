package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A lane that is not the Admiral must be refused before anything is staged.
func TestLaneStopRefusedForNonAdmiralLane(t *testing.T) {
	f := chatLanesCLIIsolate(t)
	f.seed(t, `[]`)
	prev := laneControlAuthority
	laneControlAuthority = func() (admiralLaneControlOrigin, error) {
		return "", errors.New("lane control requires the current registered Admiral")
	}
	t.Cleanup(func() { laneControlAuthority = prev })
	r := chatLanesRun(t, true, "lane", "stop", "x", "tab")
	if r.code == 0 {
		t.Fatalf("exit 0, want refusal; out=%q", r.stdout)
	}
	if _, err := os.Stat(filepath.Join(f.support, "lane_requests")); err == nil {
		t.Fatal("refused call staged a request")
	}
	raw, _ := os.ReadFile(filepath.Join(f.support, "lane_receipts.jsonl"))
	if !strings.Contains(string(raw), `"refused"`) {
		t.Fatalf("no refusal receipt: %q", raw)
	}
}

func laneTestAdmit(t *testing.T) {
	t.Helper()
	prev := laneControlAuthority
	laneControlAuthority = func() (admiralLaneControlOrigin, error) { return admiralLaneAdmiral, nil }
	t.Cleanup(func() { laneControlAuthority = prev })
}

func laneTestProject(t *testing.T, f chatLanesFixture, name string) {
	t.Helper()
	wd := filepath.Join(f.home, "projects", name)
	if err := os.MkdirAll(wd, 0o700); err != nil {
		t.Fatal(err)
	}
	chatLanesWrite(t, filepath.Join(f.support, "projects", name+".toml"),
		[]byte("name = \""+name+"\"\nworking_dir = \""+wd+"\"\n"))
}

func TestLaneLsJSONTopLevelKeyAndResumeDuplicateRefused(t *testing.T) {
	f := chatLanesCLIIsolate(t)
	laneTestProject(t, f, "lanep")
	laneTestAdmit(t)
	f.seed(t, `[
 {"pid":4242,"lstart":"Mon Dec 8 10:00:00 2026","project":"lanep","agent":"claude","preferenceKey":"lanep/a","session_id":"sess-shared-1"},
 {"pid":0,"project":"lanep","agent":"claude","preferenceKey":"lanep/b","session_id":"sess-shared-1"}
]`)
	r := chatLanesRun(t, true, "lane", "ls", "lanep", "--json")
	if r.code != 0 || !strings.Contains(r.stdout, `"lane"`) {
		t.Fatalf("ls: code=%d out=%q", r.code, r.stdout)
	}
	r = chatLanesRun(t, true, "lane", "resume", "lanep", "b")
	if r.code == 0 {
		t.Fatalf("duplicate-session resume must be refused; out=%q", r.stdout)
	}
	if _, err := os.Stat(filepath.Join(f.support, "lane_requests")); err == nil {
		t.Fatal("refused resume staged a request")
	}
}

func TestLaneStopStagesRequestAndReceipt(t *testing.T) {
	f := chatLanesCLIIsolate(t)
	laneTestProject(t, f, "lanep")
	laneTestAdmit(t)
	f.seed(t, `[{"pid":0,"project":"lanep","agent":"claude","preferenceKey":"lanep/a","session_id":"sess-1abcdef"}]`)
	r := chatLanesRun(t, true, "lane", "stop", "lanep", "a", "--note", "wip saved", "--json")
	if r.code != 0 {
		t.Fatalf("stop: code=%d out=%q", r.code, r.stdout)
	}
	entries, _ := os.ReadDir(filepath.Join(f.support, "lane_requests"))
	raw, _ := os.ReadFile(filepath.Join(f.support, "lane_receipts.jsonl"))
	if len(entries) != 1 || !strings.Contains(string(raw), `"status":"requested"`) {
		t.Fatalf("requests=%d receipts=%q", len(entries), raw)
	}
}
