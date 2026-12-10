package swarmmerge

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/fsnotify/fsnotify"
)

func TestObserveBranchesRemovedCheckoutDiscriminator(t *testing.T) {
	for _, removed := range []bool{true, false} {
		t.Run(map[bool]string{true: "removed_ref_survives", false: "live_healthy"}[removed], func(t *testing.T) {
			r := newGuardRepo(t)
			r.write("base.txt", "base")
			base := r.commit()
			dir := filepath.Join(t.TempDir(), "worker")
			branch := "refs/heads/agent/completed"
			r.command("worktree", "add", "-b", "agent/completed", dir, base)
			worker := &guardRepo{t, dir, r.git}
			worker.write("worker.txt", "worker")
			head := worker.commit()
			if removed {
				r.command("worktree", "remove", dir)
				if _, err := os.Lstat(dir); !os.IsNotExist(err) {
					t.Fatal("instrument_invalid: checkout remained", err)
				}
			}
			if r.command("rev-parse", branch) != head {
				t.Fatal("instrument_invalid: branch did not survive")
			}
			request := BranchObservationRequest{Repository: RepositoryBinding{"P", r.dir, filepath.Join(r.dir, ".git"), "refs/heads/main", base}, Branches: []BranchRequest{{branch, head}}}
			out := ObserveBranches(context.Background(), request)
			if !out.Complete || out.Reason != "observed" || len(out.Branches) != 1 {
				t.Fatalf("incomplete new API observation: %+v", out)
			}
			row := out.Branches[0]
			if row.RefState != "observed" || row.ObservedOID != head || row.RecordedMatch != "match" {
				t.Fatalf("surviving commit ref misreported after checkout lifecycle: removed=%v row=%+v", removed, row)
			}
			want := "one_advertised"
			if removed {
				want = "none_advertised"
			}
			if row.CheckoutState != want {
				t.Fatalf("checkout evidence=%q want%q", row.CheckoutState, want)
			}
		})
	}
}

func TestObserveBranchesRawInventoryBoundaries(t *testing.T) {
	path := filepath.Join(t.TempDir(), "space tab\tline\nend")
	if err := os.Mkdir(path, 0o700); err != nil {
		t.Fatal(err)
	}
	head := strings.Repeat("a", 40)
	base := []byte("worktree " + path + "\x00HEAD " + head + "\x00branch refs/heads/main\x00")
	for _, tc := range []struct {
		name  string
		raw   []byte
		valid bool
	}{
		{"healthy", append(append([]byte{}, base...), 0), true},
		{"locked_reason", append(append([]byte{}, base...), []byte("locked keep\nthis\treason \x00\x00")...), true},
		{"prunable_reason", append(append([]byte{}, base...), []byte("prunable preserve\nreason\x00\x00")...), true},
		{"detached", []byte("worktree " + path + "\x00HEAD " + head + "\x00detached\x00\x00"), true},
		{"bare", []byte("worktree " + path + "\x00bare\x00\x00"), true},
		{"bare_plus_branch", []byte("worktree " + path + "\x00bare\x00HEAD " + head + "\x00branch refs/heads/main\x00\x00"), false},
		{"duplicate_head", append(append([]byte{}, base...), []byte("HEAD "+head+"\x00\x00")...), false},
		{"missing_record_delimiter", base, false},
		{"unknown_field", append(append([]byte{}, base...), []byte("future unknown\x00\x00")...), false},
		{"branch_and_detached", append(append([]byte{}, base...), []byte("detached\x00\x00")...), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			before := append([]byte{}, tc.raw...)
			out, why := parseBranchInventory(tc.raw, 4096)
			if !bytes.Equal(before, tc.raw) {
				t.Fatal("parser changed source bytes")
			}
			if tc.valid {
				if why != "" || len(out) != 1 || out[0].Path != path || out[0].PathState != "directory" {
					t.Fatalf("valid raw identity lost: %+v %s", out, why)
				}
				if tc.name == "locked_reason" && out[0].LockedReason != "keep\nthis\treason " {
					t.Fatal("lock reason trimmed", out[0])
				}
				if tc.name == "prunable_reason" && out[0].PrunableReason != "preserve\nreason" {
					t.Fatal("prunable reason split", out[0])
				}
			} else if why == "" {
				t.Fatalf("malformed record admitted: %s %+v", tc.name, out)
			}
		})
	}
	if _, why := parseBranchInventory(append(append([]byte{}, base...), 0), 0); why != "inventory_count_limit" {
		t.Fatal("count cap not enforced", why)
	}
}

func TestObserveBranchesMissingRecordedAndDetachedAreSeparate(t *testing.T) {
	r := newGuardRepo(t)
	r.write("base.txt", "base")
	base := r.commit()
	branch := "refs/heads/agent/branch"
	r.command("branch", "agent/branch", base)
	detached := filepath.Join(t.TempDir(), "detached")
	r.command("worktree", "add", "--detach", detached, base)
	request := BranchObservationRequest{Repository: RepositoryBinding{"P", r.dir, filepath.Join(r.dir, ".git"), "refs/heads/main", base}, Branches: []BranchRequest{{branch, ""}, {"refs/heads/missing", base}}}
	out := ObserveBranches(context.Background(), request)
	if !out.Complete || len(out.Branches) != 2 {
		t.Fatal(out)
	}
	if a := out.Branches[0]; a.RefState != "observed" || a.ObservedOID != base || a.RecordedMatch != "unknown" || a.CheckoutState != "none_advertised" {
		t.Fatal("detached equal head invented checkout/binding", a)
	}
	if a := out.Branches[1]; a.RefState != "missing" || a.ObservedOID != "" || a.RecordedMatch != "unknown" {
		t.Fatal("missing claim not distinct", a)
	}
	request.Branches = request.Branches[:1]
	request.Branches[0].RecordedOID = strings.Repeat("a", 40)
	out = ObserveBranches(context.Background(), request)
	if !out.Complete || out.Branches[0].RecordedMatch != "mismatch" || out.Branches[0].ObservedOID != base {
		t.Fatal("recorded replaced current observation", out)
	}
}

type branchRunnerFunc func(context.Context, int64, ...string) branchReadReply

func (f branchRunnerFunc) run(ctx context.Context, limit int64, args ...string) branchReadReply {
	return f(ctx, limit, args...)
}

func TestObserveBranchesInvalidInputsBeforeProcess(t *testing.T) {
	r := newGuardRepo(t)
	r.write("base.txt", "base")
	base := r.commit()
	valid := BranchObservationRequest{Repository: RepositoryBinding{"P", r.dir, filepath.Join(r.dir, ".git"), "refs/heads/main", base}, Branches: []BranchRequest{{"refs/heads/main", ""}}}
	for _, kind := range []string{"count", "size", "ref", "recorded", "duplicate", "repository", "nil_context"} {
		t.Run(kind, func(t *testing.T) {
			request := valid
			request.Branches = append([]BranchRequest{}, valid.Branches...)
			ctx := context.Background()
			switch kind {
			case "count":
				request.Branches = make([]BranchRequest, 257)
			case "size":
				request.Branches[0].Ref = strings.Repeat("x", (1<<20)+1)
			case "ref":
				request.Branches[0].Ref = "refs/heads/a\nb"
			case "recorded":
				request.Branches[0].RecordedOID = "HEAD"
			case "duplicate":
				request.Branches = append(request.Branches, request.Branches[0])
			case "repository":
				request.Repository.TrunkRef = "HEAD"
			case "nil_context":
				ctx = nil
			}
			starts := 0
			runner := branchRunnerFunc(func(context.Context, int64, ...string) branchReadReply {
				starts++
				return branchReadReply{reason: "unexpected_process"}
			})
			out := observeBranchesUsing(ctx, request, runner)
			if out.Complete || starts != 0 {
				t.Fatal("invalid request executed", kind, out, starts)
			}
		})
	}
	for _, ref := range []string{"refs/heads/", "refs/heads/.hidden", "refs/heads/a.lock", "refs/heads/a..b", "refs/heads/a@{x}", "refs/heads/a\\b", "refs/heads/a b", "refs/heads/a?", "refs/heads/a/", "refs/heads/a//b"} {
		if branchFullRef(ref) {
			t.Fatal("invalid ref accepted", ref)
		}
	}
	for _, ref := range []string{"refs/heads/main", "refs/heads/agent/deep", "refs/heads/тест"} {
		if !branchFullRef(ref) {
			t.Fatal("valid full ref rejected", ref)
		}
	}
}

func TestObserveBranchesReadOnlyIncludesDirtyAndHostileEnv(t *testing.T) {
	r := newGuardRepo(t)
	r.write("base.txt", "base")
	base := r.commit()
	r.command("branch", "agent/kept", base)
	r.write("base.txt", "dirty")
	r.write("untracked.txt", "preserve")
	foreign := newGuardRepo(t)
	foreign.write("other", "other")
	foreign.commit()
	marker := filepath.Join(t.TempDir(), "must-not-run")
	r.command("config", "core.fsmonitor", "touch "+marker)
	for key, value := range map[string]string{"GIT_DIR": filepath.Join(foreign.dir, ".git"), "GIT_WORK_TREE": foreign.dir, "GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": "core.fsmonitor", "GIT_CONFIG_VALUE_0": "touch " + marker, "GIT_EXEC_PATH": "/private/not-a-git-toolchain", "BASH_ENV": marker, "ANTHROPIC_API_KEY": "private-canary-not-forwarded"} {
		t.Setenv(key, value)
	}
	before, other := guardSnapshot(t, r.dir), guardSnapshot(t, foreign.dir)
	out := ObserveBranches(context.Background(), BranchObservationRequest{Repository: RepositoryBinding{"P", r.dir, filepath.Join(r.dir, ".git"), "refs/heads/main", base}, Branches: []BranchRequest{{"refs/heads/agent/kept", base}}})
	if !out.Complete || out.Branches[0].ObservedOID != base {
		t.Fatal(out)
	}
	if !reflect.DeepEqual(before, guardSnapshot(t, r.dir)) || !reflect.DeepEqual(other, guardSnapshot(t, foreign.dir)) {
		t.Fatal("observer changed trees/index/refs/config/admin")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("inherited helper executed")
	}
}

func TestObserveBranchesRefInventoryAndIdentityDrift(t *testing.T) {
	for _, kind := range []string{"ref_changed", "ref_deleted", "missing_created", "inventory_changed", "primary_replaced", "common_replaced"} {
		t.Run(kind, func(t *testing.T) {
			r := newGuardRepo(t)
			r.write("base.txt", "base")
			base := r.commit()
			r.write("later.txt", "later")
			later := r.commit()
			ref := "refs/heads/agent/target"
			if kind != "missing_created" {
				r.command("branch", "agent/target", base)
			}
			request := BranchObservationRequest{Repository: RepositoryBinding{"P", r.dir, filepath.Join(r.dir, ".git"), "refs/heads/main", later}, Branches: []BranchRequest{{ref, ""}}}
			real, why := newBranchGit(r.dir)
			if why != "" {
				t.Fatal(why)
			}
			changed := false
			var observedCommands []string
			runner := branchRunnerFunc(func(ctx context.Context, limit int64, args ...string) branchReadReply {
				result := real.run(ctx, limit, args...)
				observedCommands = append(observedCommands, fmt.Sprintf("%s(pid=%d started=%t waited=%t reason=%q)",
					args[0], result.pid, result.started, result.waited, result.reason))
				if changed {
					return result
				}
				trigger := kind == "missing_created" && args[0] == "for-each-ref" || strings.HasPrefix(kind, "ref_") && args[0] == "cat-file" || strings.HasSuffix(kind, "replaced") && args[0] == "worktree" || kind == "inventory_changed" && args[0] == "worktree"
				if !trigger {
					return result
				}
				changed = true
				switch kind {
				case "ref_changed":
					r.command("update-ref", ref, later)
				case "ref_deleted":
					r.command("update-ref", "-d", ref)
				case "missing_created":
					r.command("update-ref", ref, base)
				case "inventory_changed":
					r.command("worktree", "add", "--detach", filepath.Join(t.TempDir(), "new-checkout"), base)
				case "primary_replaced", "common_replaced":
					path := r.dir
					if kind == "common_replaced" {
						path = filepath.Join(r.dir, ".git")
					}
					old := path + "-replacement-original"
					if err := os.Rename(path, old); err != nil {
						t.Fatal(err)
					}
					copyCtx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
					defer cancel()
					if output, err := exec.CommandContext(copyCtx, "/bin/cp", "-R", old, path).CombinedOutput(); err != nil {
						t.Fatal("instrument_invalid: private copy", err, string(output))
					}
				}
				return result
			})
			out := observeBranchesUsing(context.Background(), request, runner)
			if !changed {
				t.Fatalf("instrument_invalid: %s drift not delivered: observer reason=%q, git commands=%v",
					kind, out.Reason, observedCommands)
			}
			if out.Complete || out.Branches[0].RefState != "unknown" || out.Branches[0].ObservedOID != "" {
				t.Fatal("drift converted into current branch evidence", kind, out)
			}
			if strings.HasPrefix(kind, "ref_") || kind == "missing_created" {
				if out.Reason != "ref_changed" {
					t.Fatal("wrong drift reason", out)
				}
			}
			if kind == "inventory_changed" && out.Reason != "inventory_changed" {
				t.Fatal(out)
			}
		})
	}
}

func branchFakeBinary(t *testing.T, body string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "private-branch-git")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}
func TestObserveBranchesOwnedProcessAndCaptureBounds(t *testing.T) {
	if !guardPlatformSupported() {
		t.Skip("observer runtime only Darwin/Linux; cross compile alone is not qualification")
	}
	for _, tc := range []struct {
		name, body, want string
		limit            int64
	}{
		{"exact", "printf 1234", "", 4},
		{"overflow", "printf 12345", "output_limit", 4},
		{"stderr_overflow", "/usr/bin/head -c 8193 /dev/zero >&2", "output_limit", 100},
		{"known_nonzero", "printf private-error >&2; exit 7", "", 100},
	} {
		t.Run(tc.name, func(t *testing.T) {
			g := branchGit{t.TempDir(), branchFakeBinary(t, tc.body), branchObserverLimits}
			r := g.run(context.Background(), tc.limit, "rev-parse", "--show-toplevel")
			if r.reason != tc.want || !r.started || !r.waited || int64(len(r.data)) > tc.limit || !awaitGuardGroupAbsent(r.pid, time.Second) {
				t.Fatal(r)
			}
			if tc.want != "" && len(r.data) != 0 {
				t.Fatal("partial metadata exposed")
			}
			if tc.name == "known_nonzero" && (!r.exitKnown || r.exit != 7) {
				t.Fatal("known nonzero lost", r)
			}
		})
	}
	t.Run("closed_grammar_and_start_failure", func(t *testing.T) {
		g := branchGit{t.TempDir(), filepath.Join(t.TempDir(), "not-present"), branchObserverLimits}
		if r := g.run(context.Background(), 100, "fetch"); r.reason != "command_invalid" || r.started {
			t.Fatal(r)
		}
		if r := g.run(context.Background(), 100, "rev-parse", "--show-toplevel"); r.reason != "command_start_failed" || r.started {
			t.Fatal(r)
		}
	})
	t.Run("shared_structured_ledger", func(t *testing.T) {
		g := branchGit{t.TempDir(), branchFakeBinary(t, "printf 123"), branchObserverLimits}
		o := branchObserver{runner: g, left: 5}
		first := o.readCommand(context.Background(), "rev-parse", "--show-toplevel")
		if first.reason != "" || string(first.data) != "123" || o.left != 2 {
			t.Fatal(first, o.left)
		}
		second := o.readCommand(context.Background(), "rev-parse", "--show-toplevel")
		if second.reason != "output_limit" || len(second.data) != 0 || o.read < 6 {
			t.Fatal("aggregate capture not stopped", second, o.read)
		}
	})
	for _, mode := range []string{"timeout_before_body", "parent_cancel", "pipe_holder"} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			pidFile := filepath.Join(root, "pid")
			readyFile := filepath.Join(root, "ready")
			watcher, err := fsnotify.NewWatcher()
			if err != nil {
				t.Fatal("instrument_invalid: private watcher", err)
			}
			defer func() {
				if err := watcher.Close(); err != nil {
					t.Errorf("private watcher close: %v", err)
				}
			}()
			if err := watcher.Add(root); err != nil {
				t.Fatal(err)
			}
			limits := branchObserverLimits
			body := fmt.Sprintf("printf '%%s\\n' \"$$\" > '%s'\nprintf R > '%s'\n", pidFile, readyFile)
			if mode == "timeout_before_body" {
				limits.command = 100 * time.Millisecond
				body = "/bin/sleep 1\n" + body + "exec /bin/sleep 30"
			} else if mode == "pipe_holder" {
				body += "/bin/sleep 30 &\nexit 0"
			} else {
				body += "exec /bin/sleep 30"
			}
			g := branchGit{root, branchFakeBinary(t, body), limits}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			done := make(chan branchReadReply, 1)
			go func() { done <- g.run(ctx, 100, "rev-parse", "--show-toplevel") }()
			ready := mode == "timeout_before_body"
			var readyErr error
			if !ready {
				deadline := time.NewTimer(20 * time.Second)
				defer deadline.Stop()
				for !ready && readyErr == nil {
					select {
					case event, ok := <-watcher.Events:
						if !ok {
							readyErr = fmt.Errorf("watcher closed")
							break
						}
						if event.Name == readyFile {
							data, err := os.ReadFile(readyFile)
							if err == nil && string(data) == "R" {
								ready = true
							}
						}
					case err := <-watcher.Errors:
						readyErr = err
						if err == nil {
							readyErr = fmt.Errorf("watcher error channel closed")
						}
					case <-deadline.C:
						readyErr = fmt.Errorf("actual helper readiness not observed")
					}
				}
				if mode == "parent_cancel" || readyErr != nil {
					cancel()
				}
			}
			r := <-done
			if readyErr != nil {
				t.Fatalf("instrument_invalid: %v, direct child waited=%v", readyErr, r.waited)
			}
			if !r.started || !r.waited || r.reason == "" || len(r.data) != 0 || !awaitGuardGroupAbsent(r.pid, time.Second) {
				t.Fatal("incomplete owned process admitted", r)
			}
			if mode != "timeout_before_body" {
				data, err := os.ReadFile(pidFile)
				if err != nil || strings.TrimSpace(string(data)) != fmt.Sprint(r.pid) {
					t.Fatal("instrument_invalid: body PID not bound", err)
				}
			}
			if mode == "pipe_holder" && r.reason != "pipe_drain_failed" {
				t.Fatal(r)
			}
			if mode != "pipe_holder" && r.reason != "command_canceled" {
				t.Fatal(r)
			}
			t.Logf("mode=%s reason=%s started=true waited=true owned_group_absent=true; before-body timeout delivery may remain UNKNOWN", mode, r.reason)
		})
	}
}

func TestObserveBranchesExactRefSpelling(t *testing.T) {
	r := newGuardRepo(t)
	r.write("base.txt", "base")
	base := r.commit()
	r.command("branch", "agent/CaseBound", base)
	out := ObserveBranches(context.Background(), BranchObservationRequest{Repository: RepositoryBinding{"P", r.dir, filepath.Join(r.dir, ".git"), "refs/heads/main", base}, Branches: []BranchRequest{{"refs/heads/agent/casebound", base}, {"refs/heads/agent/CaseBound", base}}})
	if !out.Complete || len(out.Branches) != 2 {
		t.Fatal(out)
	}
	if out.Branches[0].RefState != "missing" || out.Branches[0].ObservedOID != "" {
		t.Fatal("different exact spelling selected another stored ref", out.Branches[0])
	}
	if out.Branches[1].RefState != "observed" || out.Branches[1].ObservedOID != base {
		t.Fatal("exact ref healthy opposite failed", out.Branches[1])
	}
}

func TestObserveBranchesActualCheckoutEvidenceStates(t *testing.T) {
	for _, kind := range []string{"raw_path", "locked", "prunable", "multiple"} {
		t.Run(kind, func(t *testing.T) {
			r := newGuardRepo(t)
			r.write("base.txt", "base")
			base := r.commit()
			dir := filepath.Join(t.TempDir(), "raw space\ttab\nline")
			r.command("worktree", "add", "-b", "agent/observed", dir, base)
			switch kind {
			case "locked":
				r.command("worktree", "lock", "--reason", "keep\nthis\treason ", dir)
			case "prunable":
				if err := os.Rename(dir, dir+"-moved-private"); err != nil {
					t.Fatal(err)
				}
			case "multiple":
				r.command("worktree", "add", "--force", filepath.Join(t.TempDir(), "second"), "agent/observed")
			}
			var advertisedReason []byte
			if kind == "locked" {
				// Git may normalize the lock command's argument. The contract is
				// exact advertised wire bytes, not the original CLI input string.
				wire := []byte(r.command("worktree", "list", "--porcelain", "-z"))
				for _, field := range bytes.Split(wire, []byte{0}) {
					if bytes.HasPrefix(field, []byte("locked ")) {
						advertisedReason = append([]byte{}, field[len("locked "):]...)
					}
				}
				if advertisedReason == nil {
					t.Fatal("instrument_invalid: no advertised locked reason")
				}
			}
			out := ObserveBranches(context.Background(), BranchObservationRequest{Repository: RepositoryBinding{"P", r.dir, filepath.Join(r.dir, ".git"), "refs/heads/main", base}, Branches: []BranchRequest{{"refs/heads/agent/observed", base}}})
			if !out.Complete || len(out.Branches) != 1 || out.Branches[0].RefState != "observed" {
				t.Fatal(out)
			}
			row := out.Branches[0]
			want := map[string]string{"raw_path": "one_advertised", "locked": "one_advertised_locked", "prunable": "one_advertised_prunable", "multiple": "multiple_advertised"}[kind]
			if row.CheckoutState != want {
				t.Fatal("checkout state lost", kind, row)
			}
			if kind != "multiple" && row.Checkouts[0].Path != dir {
				t.Fatal("raw path changed", row)
			}
			if kind == "locked" && !bytes.Equal([]byte(row.Checkouts[0].LockedReason), advertisedReason) {
				t.Fatal("actual raw lock reason changed", row)
			}
		})
	}
}

func TestObserveBranchesRefFramingAndNoncommit(t *testing.T) {
	head := strings.Repeat("a", 40)
	ref := "refs/heads/agent/exact"
	record := []byte(ref + "\x00" + head + "\x00commit\x00\n")
	for _, tc := range []struct {
		name string
		raw  []byte
		want string
	}{
		{"empty", nil, ""},
		{"exact", record, ""},
		{"other_stored_case", []byte("refs/heads/agent/Exact\x00" + head + "\x00commit\x00\n"), ""},
		{"prefix_only_row", []byte(ref + "/child\x00" + head + "\x00commit\x00\n"), ""},
		{"malformed_oid", []byte(ref + "\x00" + strings.Repeat("g", 40) + "\x00commit\x00\n"), "ref_record_invalid"},
		{"duplicate", append(append([]byte{}, record...), record...), "ref_record_duplicate"},
		{"missing_terminal_lf", record[:len(record)-1], "ref_framing_invalid"},
		{"partial_fields", []byte(ref + "\x00" + head), "ref_framing_invalid"},
		{"wrong_object_type", []byte(ref + "\x00" + head + "\x00future\x00\n"), "ref_record_invalid"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			oid, kind, why := parseObservedBranchRef(tc.raw, ref, 4096)
			if why != tc.want {
				t.Fatal(oid, kind, why, tc.want)
			}
			if tc.name == "exact" && (oid != head || kind != "commit") {
				t.Fatal("exact identity lost")
			}
			if (tc.name == "other_stored_case" || tc.name == "prefix_only_row") && oid != "" {
				t.Fatal("other case became requested ref")
			}
		})
	}
	if _, _, why := parseObservedBranchRef(record, ref, 0); why != "ref_record_count_limit" {
		t.Fatal("ref record cap", why)
	}
	r := newGuardRepo(t)
	r.write("base.txt", "base")
	base := r.commit()
	blob := r.command("hash-object", "-w", "base.txt")
	if err := os.WriteFile(filepath.Join(r.dir, ".git", "refs", "heads", "notcommit"), []byte(blob+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	out := ObserveBranches(context.Background(), BranchObservationRequest{Repository: RepositoryBinding{"P", r.dir, filepath.Join(r.dir, ".git"), "refs/heads/main", base}, Branches: []BranchRequest{{"refs/heads/notcommit", ""}}})
	if out.Complete || out.Reason != "ref_not_commit" || out.Branches[0].RefState != "unknown" || out.Branches[0].ObservedOID != "" {
		t.Fatal("noncommit became usable current evidence", out)
	}
}
