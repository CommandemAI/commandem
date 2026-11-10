// Opt-in lifecycle measurements on exclusively owned private fixtures.
// These tests measure explicit failures; a green test is not a green property.
package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/workbench"
)

func lifecycleProposalRoot(t *testing.T) (string, string) {
	t.Helper()
	if os.Getenv("COMMANDEM_RECEIPT_RESEARCH") != "1" {
		t.Skip("explicit private lifecycle sample")
	}
	out := os.Getenv("COMMANDEM_RECEIPT_RESEARCH_OUTPUT")
	if out == "" {
		t.Fatal("private output root required")
	}
	if fi, err := os.Stat(out); err != nil || !fi.IsDir() {
		t.Fatal("output root must already exist")
	}
	out = filepath.Join(out, "lifecycle-expanded-"+t.Name())
	if err := os.Mkdir(out, 0700); err != nil {
		t.Fatal("exclusive evidence directory required", err)
	}
	root := filepath.Join(out, "fixture")
	if err := os.Mkdir(root, 0700); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"home", "state"} {
		if err := os.Mkdir(filepath.Join(root, name), 0700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", filepath.Join(root, "home"))
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "state"))
	t.Setenv("POLARIS_HOME", filepath.Join(root, "state"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	return root, out
}

func lifecycleProposalRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
func lifecycleProposalWrite(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
}
func lifecycleProposalEvidence(t *testing.T, out, name string, value any) {
	t.Helper()
	b, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	lifecycleProposalWrite(t, filepath.Join(out, name), b)
}

func TestReceiptLifecycleProposalOldWriter(t *testing.T) {
	root, out := lifecycleProposalRoot(t)
	helper := os.Getenv("COMMANDEM_RECEIPT_OLD_WRITER")
	if !filepath.IsAbs(helper) {
		t.Fatal("absolute historical helper path required")
	}
	helperBytes, err := os.ReadFile(helper)
	if err != nil {
		t.Fatal(err)
	}
	helperSum := sha256.Sum256(helperBytes)
	helperSHA := hex.EncodeToString(helperSum[:])
	if helperSHA != os.Getenv("COMMANDEM_RECEIPT_OLD_WRITER_SHA256") {
		t.Fatal("executed historical helper digest not bound")
	}
	seedPath := filepath.Join(root, "agents.json")
	s, err := agents.LoadStoreAt(seedPath)
	if err != nil {
		t.Fatal(err)
	}
	const recovery = "restart_missing_archive"
	if err := s.PutRun(&agents.AgentRun{RunID: "recovery-seed", Project: "LifecycleFixture", Task: "Synthetic session recovery", Phase: agents.Queued, SessionRecovery: recovery, EnqueuedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	seed := lifecycleProposalRead(t, seedPath)
	// This is current-produced JSON of a defined AgentRun field, not an invented key.
	lifecycleProposalWrite(t, filepath.Join(out, "old-writer-current-produced-seed.json"), seed)
	var seedDoc map[string]json.RawMessage
	if err := json.Unmarshal(seed, &seedDoc); err != nil {
		t.Fatal(err)
	}
	if string(seedDoc["schema_version"]) != "2" {
		t.Fatal("schema changed; redesign sample")
	}
	type diskRun struct {
		RunID    string `json:"run_id"`
		Recovery string `json:"session_recovery"`
	}
	type diskDoc struct {
		Agents map[string]json.RawMessage `json:"agents"`
		Runs   []diskRun                  `json:"runs"`
	}
	inspect := func(b []byte, wantRecovery string, wantProbe bool) {
		t.Helper()
		var d diskDoc
		if err := json.Unmarshal(b, &d); err != nil {
			t.Fatal(err)
		}
		if len(d.Runs) != 1 || d.Runs[0].RunID != "recovery-seed" || d.Runs[0].Recovery != wantRecovery {
			t.Fatalf("unexpected run projection: %+v", d.Runs)
		}
		if _, ok := d.Agents["RewriteProbe"]; ok != wantProbe {
			t.Fatal("rewrite delivery State witness differs")
		}
	}
	inspect(seed, recovery, false)
	for _, arm := range []string{"current", "old", "current-future", "old-future"} {
		dir := filepath.Join(root, arm)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		input := append([]byte(nil), seed...)
		future := arm == "current-future" || arm == "old-future"
		if future {
			var d map[string]json.RawMessage
			if err := json.Unmarshal(input, &d); err != nil {
				t.Fatal(err)
			}
			d["schema_version"] = json.RawMessage("999")
			input, err = json.Marshal(d)
			if err != nil {
				t.Fatal(err)
			}
		}
		path := filepath.Join(dir, "agents.json")
		lifecycleProposalWrite(t, path, input)
		var callErr error
		var log []byte
		if arm == "current" || arm == "current-future" {
			var current *agents.Store
			current, callErr = agents.LoadStoreAt(path)
			if callErr != nil {
				t.Fatal("current load did not reach mutation control", callErr)
			}
			callErr = current.Set(&agents.State{Project: "RewriteProbe", Phase: agents.Planned})
		} else {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			cmd := exec.CommandContext(ctx, helper, path)
			cmd.Env = append(os.Environ(), "TMPDIR="+root, "COMMANDEM_RECEIPT_RESEARCH_ALLOWED_ROOT="+root)
			currentHelper, readErr := os.ReadFile(helper)
			if readErr != nil {
				t.Fatal(readErr)
			}
			currentSum := sha256.Sum256(currentHelper)
			if hex.EncodeToString(currentSum[:]) != helperSHA {
				t.Fatal("helper bytes changed before execution")
			}
			cmd.Dir = dir
			log, callErr = cmd.CombinedOutput()
			lifecycleProposalWrite(t, filepath.Join(out, "old-writer-"+arm+".log"), log)
			currentHelper, readErr = os.ReadFile(helper)
			if readErr != nil {
				t.Fatal(readErr)
			}
			currentSum = sha256.Sum256(currentHelper)
			if hex.EncodeToString(currentSum[:]) != helperSHA {
				t.Fatal("helper bytes changed after execution")
			}
			var code *exec.ExitError
			if future && (!errors.As(callErr, &code) || code.ExitCode() != 3) {
				t.Fatal("historical future refusal must be literal exit3")
			}
			deadlineErr := ctx.Err()
			cancel()
			if deadlineErr != nil {
				t.Fatal("historical helper exceeded bound")
			}
			var delivered struct {
				Loaded    bool   `json:"loaded"`
				Attempted bool   `json:"set_attempted"`
				Succeeded bool   `json:"set_succeeded"`
				Error     string `json:"error"`
			}
			if err := json.Unmarshal(log, &delivered); err != nil || !delivered.Loaded || !delivered.Attempted || delivered.Succeeded == future {
				t.Fatalf("historical call not delivered correctly: %s", log)
			}
			if future && !strings.Contains(delivered.Error, "newer commandem") {
				t.Fatal("historical refusal was not the schema ceiling")
			}
		}
		after := lifecycleProposalRead(t, path)
		lifecycleProposalWrite(t, filepath.Join(out, "old-writer-"+arm+"-before.json"), input)
		lifecycleProposalWrite(t, filepath.Join(out, "old-writer-"+arm+"-after.json"), after)
		if len(log) > 0 {
			lifecycleProposalWrite(t, filepath.Join(out, "old-writer-"+arm+".log"), log)
		}
		if future {
			if callErr == nil || !bytes.Equal(input, after) {
				t.Fatal("future schema must refuse byte-identically")
			}
			if arm == "current-future" && !strings.Contains(callErr.Error(), "newer commandem") {
				t.Fatal("current refusal was not the schema ceiling")
			}
		} else {
			if callErr != nil {
				t.Fatal(callErr)
			}
			expected := recovery
			if arm == "old" {
				expected = ""
			}
			inspect(after, expected, true)
		}
	}
	lifecycleProposalEvidence(t, out, "OLD_WRITER_VERDICT.json", map[string]any{"source_revision": "a293ec3d6a2dfeeafd749e0adc589be9d6ba8926", "defined_field": "AgentRun.SessionRecovery/session_recovery", "executed_helper_sha256": helperSHA, "current_load_and_set_delivered": true, "current_preserves": true, "old_strips": true, "no_field_loss_property_pass": false, "future_schema_both_refuse_unchanged": true, "scope": "one exact historical source harness; no claim of identity with prior dirty binary or all old writers"})
}

func TestReceiptLifecycleProposalRename(t *testing.T) {
	root, out := lifecycleProposalRoot(t)
	dir := filepath.Join(root, "project")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for name, cwd := range map[string]string{"BeforeRename": dir, "Occupied": filepath.Join(root, "occupied")} {
		if err := os.MkdirAll(cwd, 0700); err != nil {
			t.Fatal(err)
		}
		if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: cwd, Forge: "none"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := agents.AppendReceipt(agents.Receipt{RunID: "rename-seed", Project: "BeforeRename", Kind: "research_fixture", Reason: "error"}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, "state", "receipts.jsonl")
	before := lifecycleProposalRead(t, path)
	rows, err := agents.RecentReceiptsStrict(0)
	if err != nil || len(rows) != 1 {
		t.Fatal("healthy receipt missing")
	}
	owned := receiptRows(rows, time.Now())
	if owned[0].Owner.Project != "BeforeRename" {
		t.Fatalf("healthy attribution: %+v", owned)
	}
	configs, err := registry.Load()
	if err != nil {
		t.Fatal(err)
	}
	registryBefore := map[string][]byte{}
	for _, p := range configs {
		registryBefore[p.ConfigPath] = lifecycleProposalRead(t, p.ConfigPath)
	}
	if err := registry.RenameProject("BeforeRename", "Occupied"); err == nil {
		t.Fatal("collision control accepted")
	}
	for p, b := range registryBefore {
		if !bytes.Equal(b, lifecycleProposalRead(t, p)) {
			t.Fatal("refused rename changed registry")
		}
	}
	if err := registry.RenameProject("BeforeRename", "AfterRename"); err != nil {
		t.Fatal(err)
	}
	configs, err = registry.Load()
	if err != nil {
		t.Fatal(err)
	}
	oldFound, newFound := false, false
	for _, p := range configs {
		oldFound = oldFound || p.Name == "BeforeRename"
		newFound = newFound || (p.Name == "AfterRename" && p.WorkingDir == dir)
	}
	if oldFound || !newFound {
		t.Fatal("real rename not delivered")
	}
	after := lifecycleProposalRead(t, path)
	if !bytes.Equal(before, after) {
		t.Fatal("rename changed receipt bytes")
	}
	post := receiptRows(rows, time.Now())
	if post[0].Project != "BeforeRename" || post[0].Owner.Project != "" || post[0].Owner.Reason == "" {
		t.Fatal("rename must disclose unknown historical attribution")
	}
	lifecycleProposalWrite(t, filepath.Join(out, "rename-receipts-before.jsonl"), before)
	lifecycleProposalWrite(t, filepath.Join(out, "rename-receipts-after.jsonl"), after)
	lifecycleProposalEvidence(t, out, "RENAME_VERDICT.json", map[string]any{"collision_refused_unchanged": true, "registry_rename_delivered": true, "before": owned, "after": post, "receipt_bytes_preserved": true, "attribution_preserved_property_pass": false, "scope": "registry.RenameProject and actual receiptRows; not folder migration, cmdRename preferences, or owner App"})
}

func lifecycleProposalGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir, "-c", "core.hooksPath=" + os.DevNull}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_NAME=Fixture", "GIT_COMMITTER_NAME=Fixture", "GIT_AUTHOR_EMAIL=fixture@users.noreply.github.com", "GIT_COMMITTER_EMAIL=fixture@users.noreply.github.com")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("fixture git %v: %v: %s", args, err, b)
	}
}

func TestReceiptLifecycleProposalPrunePath(t *testing.T) {
	root, out := lifecycleProposalRoot(t)
	repo := filepath.Join(root, "repo")
	if err := os.Mkdir(repo, 0700); err != nil {
		t.Fatal(err)
	}
	lifecycleProposalGit(t, repo, "init", "-q", "-b", "main")
	lifecycleProposalGit(t, repo, "config", "core.hooksPath", os.DevNull)
	lifecycleProposalWrite(t, filepath.Join(repo, "base.txt"), []byte("base\n"))
	lifecycleProposalGit(t, repo, "add", "base.txt")
	lifecycleProposalGit(t, repo, "commit", "-q", "-m", "fixture base")
	base := registry.ProjectConfig{Name: "PruneFixture", WorkingDir: repo, Forge: "none"}
	if _, err := registry.Register(base); err != nil {
		t.Fatal(err)
	}
	for _, agent := range []string{"eligible", "dirty", "unlanded"} {
		dir := workbench.DirFor(repo, base.Name, agent)
		if err := os.MkdirAll(filepath.Dir(dir), 0700); err != nil {
			t.Fatal(err)
		}
		if err := workbench.Create(repo, dir, workbench.BranchFor(agent)); err != nil {
			t.Fatal(err)
		}
		name := workbench.ProjectFor(base.Name, agent)
		if _, err := registry.Register(registry.ProjectConfig{Name: name, WorkingDir: dir, Tags: []string{workbench.Tag}, Forge: "none"}); err != nil {
			t.Fatal(err)
		}
		if err := agents.AppendReceipt(agents.Receipt{RunID: "prune-" + agent, Project: name, Kind: "research_fixture", Reason: "error"}); err != nil {
			t.Fatal(err)
		}
		if agent != "eligible" {
			lifecycleProposalWrite(t, filepath.Join(dir, "work.txt"), []byte(agent+"\n"))
			if agent == "unlanded" {
				lifecycleProposalGit(t, dir, "add", "work.txt")
				lifecycleProposalGit(t, dir, "commit", "-q", "-m", "fixture unlanded")
			}
		}
	}
	path := filepath.Join(root, "state", "receipts.jsonl")
	before := lifecycleProposalRead(t, path)
	rows, err := agents.RecentReceiptsStrict(0)
	if err != nil || len(rows) != 3 {
		t.Fatal("healthy receipts missing")
	}
	ownersBefore := receiptRows(rows, time.Now())
	for _, r := range ownersBefore {
		if r.Owner.Project != base.Name {
			t.Fatal("healthy lane attribution missing")
		}
	}
	// Explicit empty busy inventory and zero minimum age isolate these APIs.
	// This does not qualify automatic lsof inventory or default 48-hour policy.
	candidates, err := workbench.Candidates(base.Name, repo, nil, 0, time.Now())
	if err != nil || len(candidates) != 3 {
		t.Fatal("candidate delivery failed")
	}
	removals := map[string]any{}
	for _, c := range candidates {
		st, err := workbench.Lookup(repo, c.Agent)
		if err != nil || st == nil {
			t.Fatal("fresh state missing")
		}
		removeErr := removeWorkbenchState(&base, c.Agent, st, false)
		detail := ""
		if removeErr != nil {
			detail = removeErr.Error()
		}
		removals[c.Agent] = map[string]any{"fresh_state": st, "returned_error": detail, "success": removeErr == nil}
		if c.Agent == "eligible" {
			if !c.Eligible || removeErr != nil {
				t.Fatal("eligible removal failed", removeErr)
			}
			if _, err := os.Stat(c.Dir); !os.IsNotExist(err) {
				t.Fatal("eligible directory remains")
			}
		} else {
			if c.Eligible || c.Reason == "" || removeErr == nil {
				t.Fatal("unsafe control not refused")
			}
			if got := lifecycleProposalRead(t, filepath.Join(c.Dir, "work.txt")); string(got) != c.Agent+"\n" {
				t.Fatal("refused removal disturbed work")
			}
		}
	}
	configs, err := registry.Load()
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	for _, p := range configs {
		names[p.Name] = true
	}
	if names[workbench.ProjectFor(base.Name, "eligible")] || !names[workbench.ProjectFor(base.Name, "dirty")] || !names[workbench.ProjectFor(base.Name, "unlanded")] {
		t.Fatal("registry removal/refusal witness differs")
	}
	if !bytes.Equal(before, lifecycleProposalRead(t, path)) {
		t.Fatal("safe removal path changed receipt bytes")
	}
	postRows, err := agents.RecentReceiptsStrict(0)
	if err != nil || len(postRows) != 3 {
		t.Fatal("prune lost receipt")
	}
	ownersAfter := receiptRows(postRows, time.Now())
	for _, r := range ownersAfter {
		if r.RunID == "prune-eligible" {
			if r.Owner.Project != "" || r.Owner.Reason == "" {
				t.Fatal("removed registration must disclose unknown owner")
			}
		} else if r.Owner.Project != base.Name {
			t.Fatal("retained lane attribution lost")
		}
	}
	lifecycleProposalWrite(t, filepath.Join(out, "prune-receipts-before.jsonl"), before)
	lifecycleProposalWrite(t, filepath.Join(out, "prune-receipts-after.jsonl"), lifecycleProposalRead(t, path))
	lifecycleProposalEvidence(t, out, "PRUNE_PATH_VERDICT.json", map[string]any{"candidates": candidates, "removal_calls": removals, "eligible_removed": true, "dirty_and_unlanded_refused": true, "receipt_bytes_preserved": true, "before": ownersBefore, "after": ownersAfter, "scope": "actual Candidates + shared removeWorkbenchState safe removal path in private Git fixtures; not full workbenchPrune CLI orchestration, process inventory, default idle policy, or GUI relaunch"})
}
