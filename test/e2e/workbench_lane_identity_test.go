package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

type wbLsItem struct {
	Agent      string          `json:"agent"`
	Branch     string          `json:"branch"`
	Slot       string          `json:"slot"`
	Dirty      bool            `json:"dirty"`
	InUse      bool            `json:"in_use"`
	OwnerKnown *bool           `json:"owner_known"`
	Lease      json.RawMessage `json:"lease"`
}

func wbLs(t *testing.T, c *cli, project string) map[string]wbLsItem {
	t.Helper()
	out, e, code := c.run("workbench", "ls", project, "--json")
	if code != 0 {
		t.Fatalf("ls: %d %s", code, e)
	}
	var r struct {
		Workbenches []wbLsItem `json:"workbenches"`
	}
	if err := json.Unmarshal([]byte(out), &r); err != nil {
		t.Fatalf("ls json: %v\n%s", err, out)
	}
	m := map[string]wbLsItem{}
	for _, w := range r.Workbenches {
		m[w.Agent] = w
	}
	return m
}

func wbGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func hasLease(it wbLsItem) bool { return len(it.Lease) > 0 && string(it.Lease) != "null" }

// A builder who renames the branch inside its slot folder must not make the
// slot vanish: ls names it by folder and take reuses it instead of failing
// "already exists" (Mission m-8d15bb06).
func TestWorkbenchSlotIdentityFollowsFolderNotBranch(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("ren")
	out, e, code := c.run("workbench", "take", "claude", "ren")
	if code != 0 {
		t.Fatalf("take: %d %s", code, e)
	}
	dir := strings.TrimSpace(out)
	wbGit(t, dir, "switch", "-q", "-c", "agent/claude-1-foo")
	if _, e, code := c.run("workbench", "take", "--release", "claude-1", "ren"); code != 0 {
		t.Fatalf("release: %d %s", code, e)
	}
	ls := wbLs(t, c, "ren")
	if it, ok := ls["claude-1"]; !ok || it.Branch != "agent/claude-1-foo" || it.Slot != "claude-1" {
		t.Fatalf("ls must name the slot by folder and keep the real branch: %+v", ls)
	}
	js, e, code := c.run("workbench", "take", "claude", "ren", "--json")
	var r struct {
		Take struct {
			Agent   string `json:"agent"`
			Dir     string `json:"dir"`
			Created bool   `json:"created"`
		} `json:"take"`
	}
	if code != 0 || json.Unmarshal([]byte(js), &r) != nil || r.Take.Agent != "claude-1" || r.Take.Created || !sameDir(r.Take.Dir, dir) {
		t.Fatalf("take must reuse the clean renamed slot: %d %s / %s", code, js, e)
	}
	if !hasLease(wbLs(t, c, "ren")["claude-1"]) {
		t.Fatalf("reuse must write a lease")
	}
}

func TestWorkbenchTakeSkipsDirtyRenamedSlot(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("dirt")
	if _, e, code := c.run("prefs", "--set", "workbench_pool_size", "1"); code != 0 {
		t.Fatalf("prefs: %s", e)
	}
	out, _, _ := c.run("workbench", "take", "claude", "dirt")
	dir := strings.TrimSpace(out)
	wbGit(t, dir, "switch", "-q", "-c", "batch/V")
	if err := os.WriteFile(filepath.Join(dir, "wip.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	c.run("workbench", "take", "--release", "claude-1", "dirt")
	_, e, code := c.run("workbench", "take", "claude", "dirt")
	if code == 0 || !strings.Contains(e, "uncommitted changes") {
		t.Fatalf("a dirty slot on a renamed branch must be refused: %d %s", code, e)
	}
}

func TestWorkbenchLsMarksLeaselessWorkInUseOwnerUnknown(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("unk")
	out, _, _ := c.run("workbench", "take", "claude", "unk")
	dir := strings.TrimSpace(out)
	c.run("workbench", "take", "--release", "claude-1", "unk")
	if err := os.WriteFile(filepath.Join(dir, "wip.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	it := wbLs(t, c, "unk")["claude-1"]
	if !it.InUse || it.OwnerKnown == nil || *it.OwnerKnown {
		t.Fatalf("lease-less dirty slot must be in_use with owner_known=false: %+v", it)
	}
	txt, _, _ := c.run("workbench", "ls", "unk")
	if !strings.Contains(txt, "in use, owner unknown") {
		t.Fatalf("text ls must say so: %s", txt)
	}
}

func TestWorkbenchNewWritesLease(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("fresh")
	if _, e, code := c.run("workbench", "new", "codex-7", "fresh"); code != 0 {
		t.Fatalf("new: %d %s", code, e)
	}
	if !hasLease(wbLs(t, c, "fresh")["codex-7"]) {
		t.Fatalf("workbench new must write a lease")
	}
}

func TestWorkbenchClaim(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("clm")
	if _, e, code := c.run("workbench", "new", "claude-1", "clm"); code != 0 {
		t.Fatalf("new: %d %s", code, e)
	}
	c.run("workbench", "take", "--release", "claude-1", "clm")
	if hasLease(wbLs(t, c, "clm")["claude-1"]) {
		t.Fatalf("release must clear the lease")
	}
	mine := []string{"COMMANDEM_SESSION_ID=sess-a"}
	js, e, code := c.runEnv(mine, "workbench", "claim", "claude-1", "clm", "--json")
	var r struct {
		Claim struct {
			Slot    string `json:"slot"`
			Session string `json:"session"`
			Agent   string `json:"agent"`
		} `json:"claim"`
	}
	if code != 0 || json.Unmarshal([]byte(js), &r) != nil || r.Claim.Slot != "claude-1" || r.Claim.Session != "sess-a" || r.Claim.Agent != "claude" {
		t.Fatalf("claim: %d %s / %s", code, js, e)
	}
	if !hasLease(wbLs(t, c, "clm")["claude-1"]) {
		t.Fatalf("claim must write a lease")
	}
	if _, e, code := c.runEnv(mine, "workbench", "claim", "claude-1", "clm"); code != 0 {
		t.Fatalf("same session refresh must succeed: %s", e)
	}
	// A different session holding unlanded work is refused and the holder named.
	dir := wbLs(t, c, "clm")["claude-1"]
	_ = dir
	wip := filepath.Join(c.home, "Code", "worktrees", "clm-claude-1", "wip.txt")
	if err := os.WriteFile(wip, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, e, code = c.runEnv([]string{"COMMANDEM_SESSION_ID=sess-b"}, "workbench", "claim", "claude-1", "clm")
	if code == 0 || !strings.Contains(e, "sess-a") {
		t.Fatalf("a different live holder must be refused and named: %d %s", code, e)
	}
}

func sameDir(a, b string) bool {
	ra, ea := filepath.EvalSymlinks(a)
	rb, eb := filepath.EvalSymlinks(b)
	return ea == nil && eb == nil && ra == rb
}

// `workbench owns` is the guard's question: may this caller work in this tree?
// Same tab (preference key) passes, a different tab is refused naming the
// holder, and callers it cannot tell apart pass (Mission m-8d15bb06).
func TestWorkbenchOwns(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("own")
	tab := func(key, session string) []string {
		return []string{"COMMANDEM_CHAT_PREFERENCE_KEY=" + key, "COMMANDEM_SESSION_ID=" + session}
	}
	out, e, code := c.runEnv(tab("tab-a", "sess-a"), "workbench", "take", "codex", "own")
	if code != 0 {
		t.Fatalf("take: %d %s", code, e)
	}
	dir := strings.TrimSpace(out)
	if _, e, code := c.runEnv(tab("tab-a", "sess-a2"), "workbench", "owns", "--dir", dir); code != 0 {
		t.Fatalf("the same tab with a new session must pass: %d %s", code, e)
	}
	_, e, code = c.runEnv(tab("tab-b", "sess-b"), "workbench", "owns", "--dir", filepath.Join(dir, "sub"))
	if code != 1 || !strings.Contains(e, "sess-a") {
		t.Fatalf("a different tab must be refused naming the holder: %d %s", code, e)
	}
	if _, e, code := c.runEnv([]string{"COMMANDEM_TAKE_OWNER_PID=1"}, "workbench", "owns", "--dir", dir); code != 0 {
		t.Fatalf("an unresolvable legacy caller must pass: %d %s", code, e)
	}
	if _, e, code := c.run("workbench", "owns", "--dir", c.home); code != 0 {
		t.Fatalf("a tree outside the pool must pass: %d %s", code, e)
	}
}
