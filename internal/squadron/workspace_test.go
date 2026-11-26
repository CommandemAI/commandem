package squadron

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestWorkspaceFromFixtureRepo(t *testing.T) {
	root := t.TempDir()
	primary := filepath.Join(root, "primary")
	if err := os.Mkdir(primary, 0o755); err != nil {
		t.Fatal(err)
	}
	fixtureGit(t, primary, "init", "-b", "main")
	fixtureWrite(t, primary, "base.txt")
	wt := filepath.Join(root, "lane")
	fixtureGit(t, primary, "worktree", "add", "-b", "agent/lane", wt)
	fixtureWrite(t, wt, "one.txt")
	fixtureWrite(t, primary, "main2.txt") // trunk moves: lane is behind 1
	for _, n := range []string{"dirty1.txt", "dirty2.txt"} {
		if err := os.WriteFile(filepath.Join(wt, n), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	s := New("t", "P", t0)
	_, _ = s.Join(JoinInput{ID: "a", Dir: wt}, t0)
	_, _ = s.Join(JoinInput{ID: "gone", Dir: filepath.Join(root, "missing")}, t0)
	_, _ = s.Join(JoinInput{ID: "nodir"}, t0)
	d := Deps{Workspace: true, Git: ObserveGit,
		Build: func(m Member) (string, bool) { return "lane-build", m.ID == "a" }}
	v := Derive(s, t0, d)
	w := v.Members[0].Workspace
	if w == nil || w.Branch != "agent/lane" || w.Reason != "" {
		t.Fatalf("workspace %+v", w)
	}
	if w.Ahead < 1 || w.LastCommit == nil || w.LastCommit.Subject == "" || w.Build == nil || !w.Build.Running {
		t.Fatalf("facts %+v", w)
	}
	if w.DirtyCount != 2 || w.Behind != 1 || w.Ahead != 1 {
		t.Fatalf("counts %+v", w)
	}
	if r := v.Members[1].Workspace; r == nil || r.Reason == "" || r.Branch != "" {
		t.Fatalf("missing dir must carry a reason: %+v", r)
	}
	if r := v.Members[2].Workspace; r == nil || r.Reason == "" {
		t.Fatalf("no dir must carry a reason: %+v", r)
	}
}

func TestWorkspaceIsAdditiveAndOptIn(t *testing.T) {
	s := New("t", "P", t0)
	_, _ = s.Join(JoinInput{ID: "a", Dir: "/w/a"}, t0)
	raw, _ := json.Marshal(Derive(s, t0, Deps{}).Members[0])
	var off map[string]any
	_ = json.Unmarshal(raw, &off)
	if _, ok := off["workspace"]; ok {
		t.Fatal("workspace must be absent unless requested")
	}
	for _, k := range []string{"id", "status", "reported_status", "silent_seconds", "workbench_dir"} {
		if _, ok := off[k]; !ok {
			t.Fatalf("old key %s missing", k)
		}
	}
	raw, _ = json.Marshal(Derive(s, t0, Deps{Workspace: true}).Members[0])
	var on map[string]any
	_ = json.Unmarshal(raw, &on)
	for k := range off {
		if _, ok := on[k]; !ok {
			t.Fatalf("old key %s dropped", k)
		}
	}
	if _, ok := on["workspace"]; !ok {
		t.Fatal("workspace missing when requested")
	}
}
