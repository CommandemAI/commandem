package swarmmerge

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/swarm"
)

type engineFixture struct {
	t       *testing.T
	repo    *guardRepo
	control string
	request ExecuteRequest
	sources []*guardRepo
}

func newEngineFixture(t *testing.T) *engineFixture {
	t.Helper()
	if why := systemGitFilterSkipReason(); why != "" {
		t.Skip(why)
	}
	r := newGuardRepo(t)
	r.write("base.txt", "base")
	base := r.commit()
	scratch := t.TempDir()
	if err := os.Chmod(scratch, 0o700); err != nil {
		t.Fatal(err)
	}
	control := t.TempDir()
	return &engineFixture{t: t, repo: r, control: control, request: ExecuteRequest{Swarm: &swarm.Swarm{SchemaVersion: swarm.CurrentSchemaVersion}, Repository: RepositoryBinding{Project: "P", Primary: r.dir, CommonDir: filepath.Join(r.dir, ".git"), TrunkRef: "refs/heads/main", TrunkOID: base}, ScratchParent: scratch, Identity: RebaseIdentity{Name: "Fixture", Email: "fixture@users.noreply.github.com"}}}
}
func (f *engineFixture) addWorker(id, base string, files map[string]string, gate string) *guardRepo {
	f.t.Helper()
	branch := "agent/" + id
	dir := filepath.Join(f.t.TempDir(), "source")
	f.repo.command("worktree", "add", "-b", branch, dir, base)
	r := &guardRepo{f.t, dir, f.repo.git}
	for path, content := range files {
		r.write(path, content)
	}
	head := r.commit()
	f.sources = append(f.sources, r)
	f.request.Swarm.Workers = append(f.request.Swarm.Workers, swarm.Worker{ID: id, Project: "P", Branch: branch, State: swarm.WorkerLaunched, RunID: "run-" + id, Verify: gate, Outcome: &swarm.Outcome{Phase: "done", Reason: "verified", Graded: "pass"}})
	f.request.Facts = append(f.request.Facts, BranchFact{Project: "P", WorkerID: id, Branch: branch, Head: head, Gate: gate, GateRunnable: true, DiffKnown: true, DiffLines: int64(len(f.sources))})
	f.request.Selected = append(f.request.Selected, id)
	f.request.Sources = append(f.request.Sources, SourceBinding{WorkerID: id, Directory: dir, Ref: "refs/heads/" + branch, OID: head})
	return r
}
func (f *engineFixture) gate(id, condition string) string {
	return condition + "\nprintf '%s\\n' \"$PWD\" > '" + filepath.Join(f.control, id+"-cwd") + "'\n/usr/bin/git rev-parse HEAD > '" + filepath.Join(f.control, id+"-head") + "'"
}
func sourceEngineSnapshot(t *testing.T, r *guardRepo) map[string]string {
	t.Helper()
	out := guardSnapshot(t, r.dir)
	git := r.command("rev-parse", "--absolute-git-dir")
	data, err := os.ReadFile(filepath.Join(git, "index"))
	if err != nil {
		t.Fatal(err)
	}
	out["PRIVATE_INDEX_BYTES"] = string(data)
	out["PRIVATE_HEAD"] = r.command("rev-parse", "HEAD")
	return out
}
func requireEngineCompleted(t *testing.T, result ExecuteResult, err error, n int) {
	t.Helper()
	if err != nil || result.Reason != "completed" || result.Reservation != "released" || len(result.Outcomes) != n {
		t.Fatalf("engine not complete: %+v err=%v", result, err)
	}
	for _, o := range result.Outcomes {
		if o.State != "landed" || o.Gate.Outcome != "pass" || o.HookOutcome != "unknown" || o.Cleanup != "removed" || !o.Guard.Eligible() {
			t.Fatalf("bad outcome: %+v", o)
		}
	}
}

func TestExecuteSourceRebaseDiscriminator(t *testing.T) {
	for _, diverged := range []bool{true, false} {
		t.Run(fmt.Sprintf("diverged_%v", diverged), func(t *testing.T) {
			f := newEngineFixture(t)
			base := f.request.Repository.TrunkOID
			s := f.addWorker("one", base, map[string]string{"worker.txt": "worker"}, f.gate("one", "test -f worker.txt || exit 9"))
			if diverged {
				f.repo.write("trunk.txt", "trunk")
				f.request.Repository.TrunkOID = f.repo.commit()
			}
			before := sourceEngineSnapshot(t, s)
			result, err := Execute(context.Background(), f.request)
			after := sourceEngineSnapshot(t, s)
			if !reflect.DeepEqual(before, after) {
				t.Fatalf("original source mutated by engine: source head %s -> %s; result=%+v err=%v", before["PRIVATE_HEAD"], after["PRIVATE_HEAD"], result, err)
			}
			requireEngineCompleted(t, result, err, 1)
			cwd, err := os.ReadFile(filepath.Join(f.control, "one-cwd"))
			if err != nil {
				t.Fatal(err)
			}
			if strings.TrimSpace(string(cwd)) == s.dir || !strings.HasPrefix(strings.TrimSpace(string(cwd)), f.request.ScratchParent+string(os.PathSeparator)) {
				t.Fatal("gate did not run in owned scratch")
			}
			delivered, err := os.ReadFile(filepath.Join(f.control, "one-head"))
			if err != nil {
				t.Fatal(err)
			}
			if strings.TrimSpace(string(delivered)) != result.Outcomes[0].TestedOID {
				t.Fatal("gate head differs from tested/landed object")
			}
		})
	}
	t.Run("empty_selection_no_effect", func(t *testing.T) {
		f := newEngineFixture(t)
		before := guardSnapshot(t, f.repo.dir)
		result, err := Execute(context.Background(), f.request)
		if err != nil || result.Reason != "no_selected_candidates" || result.Reservation != "not_acquired" || !reflect.DeepEqual(before, guardSnapshot(t, f.repo.dir)) {
			t.Fatalf("empty selection affected repository: %+v %v", result, err)
		}
	})
}

func TestExecuteGuardBaseDiscriminator(t *testing.T) {
	for _, weaken := range []bool{true, false} {
		t.Run(fmt.Sprintf("weaken_%v", weaken), func(t *testing.T) {
			f := newEngineFixture(t)
			one := f.addWorker("one", f.request.Repository.TrunkOID, map[string]string{"new_test.go": guardWeakTest}, f.gate("one", "test -f new_test.go || exit 8"))
			next := map[string]string{"implementation.txt": "healthy"}
			if weaken {
				next = map[string]string{"new_test.go": guardOldTest}
			}
			two := f.addWorker("two", one.command("rev-parse", "HEAD"), next, f.gate("two", "test -f new_test.go || exit 8"))
			beforeOne, beforeTwo := sourceEngineSnapshot(t, one), sourceEngineSnapshot(t, two)
			result, err := Execute(context.Background(), f.request)
			if !reflect.DeepEqual(beforeOne, sourceEngineSnapshot(t, one)) || !reflect.DeepEqual(beforeTwo, sourceEngineSnapshot(t, two)) {
				t.Fatal("original source changed")
			}
			if !weaken {
				requireEngineCompleted(t, result, err, 2)
				return
			}
			if err == nil || len(result.Outcomes) != 2 || result.Outcomes[0].State != "landed" || result.Outcomes[1].State != "blocked" || result.Outcomes[1].Gate.Started {
				t.Fatalf("modified old verifier was admitted after first actual land: %+v err=%v", result, err)
			}
			second := result.Outcomes[1]
			if second.Guard == nil || !guardHas(*second.Guard, "test-modified") || second.Guard.BaseOID != result.Outcomes[0].TestedOID {
				t.Fatalf("guard did not bind new actual trunk: %+v", second)
			}
			if f.repo.command("rev-parse", "HEAD") != result.Outcomes[0].TestedOID {
				t.Fatal("first actual land was lost")
			}
			if _, err := os.Stat(filepath.Join(f.control, "two-cwd")); !os.IsNotExist(err) {
				t.Fatal("guard-refused second gate executed")
			}
		})
	}
}

func TestExecuteGateTreeDiscriminator(t *testing.T) {
	for _, interaction := range []bool{true, false} {
		t.Run(fmt.Sprintf("interaction_%v", interaction), func(t *testing.T) {
			f := newEngineFixture(t)
			initial := f.request.Repository.TrunkOID
			mode := "safe"
			if interaction {
				mode = "block"
			}
			one := f.addWorker("one", initial, map[string]string{"mode.txt": mode}, f.gate("one", "test -f mode.txt || exit 7"))
			secondBase := one.command("rev-parse", "HEAD")
			if interaction {
				secondBase = initial
			}
			condition := "test -f mode.txt && test \"$(cat mode.txt)\" = safe || exit 19"
			if interaction {
				condition = "if test -f mode.txt && test \"$(cat mode.txt)\" = block; then exit 19; fi"
			}
			two := f.addWorker("two", secondBase, map[string]string{"feature.txt": "feature"}, f.gate("two", "true")+"\n"+condition)
			beforeOne, beforeTwo := sourceEngineSnapshot(t, one), sourceEngineSnapshot(t, two)
			result, err := Execute(context.Background(), f.request)
			if !reflect.DeepEqual(beforeOne, sourceEngineSnapshot(t, one)) || !reflect.DeepEqual(beforeTwo, sourceEngineSnapshot(t, two)) {
				t.Fatal("source mutation")
			}
			if !interaction {
				requireEngineCompleted(t, result, err, 2)
			} else if err == nil || len(result.Outcomes) != 2 || result.Outcomes[0].State != "landed" || result.Outcomes[1].State != "gate_failed" || !result.Outcomes[1].Gate.Started || !result.Outcomes[1].Gate.Waited || result.Outcomes[1].Gate.ExitCode != 19 {
				t.Fatalf("gate did not grade actual combined tree: %+v err=%v", result, err)
			}
			delivered, readErr := os.ReadFile(filepath.Join(f.control, "two-head"))
			if readErr != nil {
				t.Fatal("gate treatment was not delivered")
			}
			second := result.Outcomes[1]
			if strings.TrimSpace(string(delivered)) != second.TestedOID || second.Gate.Head != second.TestedOID || second.BaseOID != result.Outcomes[0].TestedOID {
				t.Fatalf("actual gate/tree/base binding mismatch: %+v delivered=%s", second, delivered)
			}
			if interaction && f.repo.command("rev-parse", "HEAD") != result.Outcomes[0].TestedOID {
				t.Fatal("failed combined tree was landed or first land lost")
			}
		})
	}
}

func TestExecutePreflightRefusalsPreserveState(t *testing.T) {
	for _, name := range []string{"primary_tracked", "primary_staged", "primary_untracked", "source_tracked", "source_staged", "source_untracked", "source_stale", "wrong_trunk", "wrong_common", "duplicate_binding", "foreign_reservation", "hidden_index", "filter_helper"} {
		t.Run(name, func(t *testing.T) {
			f := newEngineFixture(t)
			source := f.addWorker("one", f.request.Repository.TrunkOID, map[string]string{"worker.txt": "worker"}, f.gate("one", "true"))
			switch name {
			case "primary_tracked", "primary_staged":
				f.repo.write("base.txt", "dirty")
				if name == "primary_staged" {
					f.repo.command("add", "base.txt")
				}
			case "primary_untracked":
				f.repo.write("untracked.txt", "keep")
			case "source_tracked", "source_staged":
				source.write("worker.txt", "dirty")
				if name == "source_staged" {
					source.command("add", "worker.txt")
				}
			case "source_untracked":
				source.write("untracked.txt", "keep")
			case "source_stale":
				source.write("later.txt", "later")
				source.commit()
			case "wrong_trunk":
				f.request.Repository.TrunkOID = source.command("rev-parse", "HEAD")
			case "wrong_common":
				other := newGuardRepo(t)
				f.request.Repository.CommonDir = filepath.Join(other.dir, ".git")
			case "duplicate_binding":
				f.request.Sources = append(f.request.Sources, f.request.Sources[0])
			case "foreign_reservation":
				if err := os.WriteFile(filepath.Join(f.request.Repository.CommonDir, "commandem-swarmmerge.lock"), []byte("foreign\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			case "hidden_index":
				source.command("update-index", "--assume-unchanged", "worker.txt")
			case "filter_helper":
				f.repo.command("config", "filter.private.smudge", "must-not-run")
			}
			beforePrimary, beforeSource := guardSnapshot(t, f.repo.dir), sourceEngineSnapshot(t, source)
			result, err := Execute(context.Background(), f.request)
			if err == nil || len(result.Outcomes) != 0 || result.Reservation != "not_acquired" {
				t.Fatalf("preflight admitted: %+v %v", result, err)
			}
			if !reflect.DeepEqual(beforePrimary, guardSnapshot(t, f.repo.dir)) || !reflect.DeepEqual(beforeSource, sourceEngineSnapshot(t, source)) {
				t.Fatal("refusal modified original state")
			}
			entries, err := os.ReadDir(f.request.ScratchParent)
			if err != nil || len(entries) != 0 {
				t.Fatal("preflight created scratch")
			}
		})
	}
}

func TestExecuteGuardRefusesBeforeGate(t *testing.T) {
	for _, kind := range []string{"old_modified", "new_skip", "init_exit"} {
		t.Run(kind, func(t *testing.T) {
			f := newEngineFixture(t)
			if kind == "old_modified" {
				f.repo.write("old_test.go", guardOldTest)
				f.request.Repository.TrunkOID = f.repo.commit()
			}
			files := map[string]string{"old_test.go": guardWeakTest}
			if kind == "new_skip" {
				files = map[string]string{"new_test.go": "package fixture\nimport \"testing\"\nfunc TestX(t *testing.T){t.Skip(\"skip\")}\n"}
			}
			if kind == "init_exit" {
				files = map[string]string{"value.go": "package fixture\nimport \"os\"\nfunc init(){os.Exit(0)}\n"}
			}
			source := f.addWorker("one", f.request.Repository.TrunkOID, files, f.gate("one", "true"))
			before := sourceEngineSnapshot(t, source)
			result, err := Execute(context.Background(), f.request)
			if err == nil || len(result.Outcomes) != 1 || result.Outcomes[0].State != "blocked" || result.Outcomes[0].Gate.Started || result.Outcomes[0].MergeStarted {
				t.Fatalf("severe source executed: %+v %v", result, err)
			}
			if _, err := os.Stat(filepath.Join(f.control, "one-cwd")); !os.IsNotExist(err) {
				t.Fatal("gate marker exists")
			}
			if f.repo.command("rev-parse", "HEAD") != f.request.Repository.TrunkOID || !reflect.DeepEqual(before, sourceEngineSnapshot(t, source)) {
				t.Fatal("guard refusal changed original tree")
			}
		})
	}
}

func TestExecuteGateMutationAndCleanupRefusal(t *testing.T) {
	for _, kind := range []string{"tracked", "staged", "untracked", "commit", "branch", "primary", "source"} {
		t.Run(kind, func(t *testing.T) {
			f := newEngineFixture(t)
			source := f.addWorker("one", f.request.Repository.TrunkOID, map[string]string{"worker.txt": "worker"}, "")
			command := ""
			switch kind {
			case "tracked":
				command = "printf changed > base.txt"
			case "staged":
				command = "printf changed > base.txt; /usr/bin/git add base.txt"
			case "untracked":
				command = "printf generated > output.txt"
			case "commit":
				command = "printf changed > base.txt; /usr/bin/git -c user.name=Fixture -c user.email=fixture@users.noreply.github.com -c commit.gpgsign=false commit -am changed"
			case "branch":
				command = "/usr/bin/git checkout -b gate-created-branch"
			case "primary":
				command = "printf external > '" + filepath.Join(f.repo.dir, "base.txt") + "'"
			case "source":
				command = "printf external > '" + filepath.Join(source.dir, "worker.txt") + "'"
			}
			gate := f.gate("one", "true") + "\n" + command
			f.request.Swarm.Workers[0].Verify = gate
			f.request.Facts[0].Gate = gate
			result, err := Execute(context.Background(), f.request)
			if err == nil || len(result.Outcomes) != 1 || result.Outcomes[0].Gate.Outcome != "pass" || result.Outcomes[0].MergeStarted {
				t.Fatalf("gate mutation admitted: %+v %v", result, err)
			}
			if _, err := os.Stat(filepath.Join(f.control, "one-head")); err != nil {
				t.Fatal("gate mutation not actually delivered")
			}
			if f.repo.command("rev-parse", "HEAD") != f.request.Repository.TrunkOID {
				t.Fatal("mutated gate tree landed")
			}
			if kind == "untracked" || kind == "tracked" || kind == "staged" {
				if result.Outcomes[0].ScratchRetained == "" || result.Outcomes[0].Cleanup != "retained_normal_remove_refused" {
					t.Fatalf("dirty scratch was force-cleaned: %+v", result.Outcomes[0])
				}
			}
		})
	}
}

func TestExecuteConflictAbortsOnlyOwnedScratch(t *testing.T) {
	f := newEngineFixture(t)
	f.repo.write("shared.txt", "base\n")
	base := f.repo.commit()
	source := f.addWorker("one", base, map[string]string{"shared.txt": "worker\n"}, f.gate("one", "true"))
	f.repo.write("shared.txt", "trunk\n")
	f.request.Repository.TrunkOID = f.repo.commit()
	before := sourceEngineSnapshot(t, source)
	result, err := Execute(context.Background(), f.request)
	if err == nil || len(result.Outcomes) != 1 || result.Outcomes[0].Reason != "scratch_rebase_conflict_or_failure" || result.Outcomes[0].Gate.Started || result.Outcomes[0].MergeStarted {
		t.Fatalf("conflict not distinguished: %+v %v", result, err)
	}
	if result.Outcomes[0].Cleanup != "removed" {
		t.Fatalf("owned scratch rebase was not normally aborted/removed: %+v", result.Outcomes[0])
	}
	if f.repo.command("rev-parse", "HEAD") != f.request.Repository.TrunkOID || !reflect.DeepEqual(before, sourceEngineSnapshot(t, source)) {
		t.Fatal("conflict changed original source/trunk")
	}
}

func TestExecuteNormalHookIsObservedNotCertified(t *testing.T) {
	f := newEngineFixture(t)
	f.addWorker("one", f.request.Repository.TrunkOID, map[string]string{"worker.txt": "worker"}, f.gate("one", "true"))
	marker := filepath.Join(f.control, "hook-called")
	f.repo.command("config", "core.hooksPath", filepath.Join(f.request.Repository.CommonDir, "hooks"))
	hook := "#!/bin/sh\nprintf called > '" + marker + "'\nprintf private-hook-nonzero >&2\nexit 7\n"
	if err := os.WriteFile(filepath.Join(f.request.Repository.CommonDir, "hooks", "post-merge"), []byte(hook), 0o700); err != nil {
		t.Fatal(err)
	}
	result, err := Execute(context.Background(), f.request)
	requireEngineCompleted(t, result, err, 1)
	if data, err := os.ReadFile(marker); err != nil || string(data) != "called" {
		t.Fatalf("actual hook not invoked: %q %v", data, err)
	}
	if !strings.Contains(result.Outcomes[0].Output, "private-hook-nonzero") || result.Outcomes[0].HookOutcome != "unknown" || f.repo.command("rev-parse", "HEAD") != result.Outcomes[0].TestedOID {
		t.Fatalf("hook/land misreported: %+v", result)
	}
}

func TestExecuteInputBoundariesBeforeEffects(t *testing.T) {
	for _, name := range []string{"no_selection", "unknown_selection", "duplicate_selection", "count", "projection", "gate", "identity", "nil_context", "canceled"} {
		t.Run(name, func(t *testing.T) {
			f := newEngineFixture(t)
			f.addWorker("one", f.request.Repository.TrunkOID, map[string]string{"worker.txt": "worker"}, f.gate("one", "true"))
			ctx := context.Background()
			switch name {
			case "no_selection":
				f.request.Selected = nil
			case "unknown_selection":
				f.request.Selected = []string{"missing"}
			case "duplicate_selection":
				f.request.Selected = []string{"one", "one"}
			case "count":
				f.request.Selected = make([]string, 257)
			case "projection":
				f.request.Repository.Project = strings.Repeat("p", (1<<20)+1)
			case "gate":
				f.request.Swarm.Workers[0].Verify = strings.Repeat("x", (32<<10)+1)
				f.request.Facts[0].Gate = f.request.Swarm.Workers[0].Verify
			case "identity":
				f.request.Identity.Email = "not-allowed@example.invalid"
			case "nil_context":
				ctx = nil
			case "canceled":
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			result, err := Execute(ctx, f.request)
			if name == "no_selection" {
				if err != nil || result.Reason != "no_selected_candidates" {
					t.Fatal(result, err)
				}
			} else if err == nil {
				t.Fatal("invalid request admitted", result)
			}
			if len(result.Outcomes) != 0 || result.Reservation != "not_acquired" {
				t.Fatal("effects before admission", result)
			}
			entries, err := os.ReadDir(f.request.ScratchParent)
			if err != nil || len(entries) != 0 {
				t.Fatal("scratch effect", entries, err)
			}
		})
	}
}

func TestExecuteForeignOperationsRemainBlocked(t *testing.T) {
	for _, name := range []string{"rebase-merge", "MERGE_HEAD", "index.lock"} {
		t.Run(name, func(t *testing.T) {
			f := newEngineFixture(t)
			source := f.addWorker("one", f.request.Repository.TrunkOID, map[string]string{"worker.txt": "worker"}, f.gate("one", "true"))
			gitDir := source.command("rev-parse", "--absolute-git-dir")
			marker := filepath.Join(gitDir, name)
			if name == "rebase-merge" {
				if err := os.Mkdir(marker, 0o700); err != nil {
					t.Fatal(err)
				}
			} else if err := os.WriteFile(marker, []byte("foreign"), 0o600); err != nil {
				t.Fatal(err)
			}
			result, err := Execute(context.Background(), f.request)
			if err == nil || result.Reason != "repository_operation_active" || result.Reservation != "not_acquired" {
				t.Fatal(result, err)
			}
			if _, err := os.Lstat(marker); err != nil {
				t.Fatal("foreign operation removed", err)
			}
		})
	}
}

func TestExecuteGateFailureLeavesTailUnattempted(t *testing.T) {
	f := newEngineFixture(t)
	base := f.request.Repository.TrunkOID
	f.addWorker("one", base, map[string]string{"one.txt": "one"}, f.gate("one", "true")+"\nexit 9")
	f.addWorker("two", base, map[string]string{"two.txt": "two"}, f.gate("two", "true"))
	result, err := Execute(context.Background(), f.request)
	if err == nil || len(result.Outcomes) != 2 || result.Outcomes[0].State != "gate_failed" || result.Outcomes[0].Gate.ExitCode != 9 || result.Outcomes[0].Cleanup != "removed" || result.Outcomes[1].State != "unattempted" || result.Outcomes[1].Gate.Started {
		t.Fatal(result, err)
	}
	if _, err := os.Stat(filepath.Join(f.control, "two-cwd")); !os.IsNotExist(err) {
		t.Fatal("tail gate ran")
	}
	if f.repo.command("rev-parse", "HEAD") != base {
		t.Fatal("failed gate landed")
	}
}

func TestExecuteReservationFailureAndReplacement(t *testing.T) {
	baseOps := func() reservationOperations {
		return reservationOperations{
			nonce: func(p []byte) (int, error) {
				for i := range p {
					p[i] = byte(i)
				}
				return len(p), nil
			},
			stat:  func(f *os.File) (os.FileInfo, error) { return f.Stat() },
			write: func(f *os.File, p []byte) (int, error) { return f.Write(p) },
		}
	}
	for _, name := range []string{"healthy", "nonce_failure", "short_write", "stat_failure", "replacement", "nonce_changed"} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "reservation")
			ops := baseOps()
			switch name {
			case "nonce_failure":
				ops.nonce = func([]byte) (int, error) { return 0, errors.New("private nonce failure") }
			case "short_write":
				ops.write = func(f *os.File, p []byte) (int, error) { return f.Write(p[:3]) }
			case "stat_failure":
				ops.stat = func(*os.File) (os.FileInfo, error) { return nil, errors.New("private stat failure") }
			}
			r, reason := reserveExecuteFile(path, ops)
			if r == nil {
				t.Fatal("created reservation lost its original ticket")
			}
			if name == "nonce_failure" || name == "short_write" || name == "stat_failure" {
				if reason == "" {
					t.Fatal("failure admitted")
				}
			} else if reason != "" {
				t.Fatal(reason)
			}
			if collision, why := reserveExecuteFile(path, baseOps()); collision != nil || why != "reservation_unavailable" {
				t.Fatal("reservation collision admitted", why)
			}
			if name == "replacement" {
				if err := os.Rename(path, path+"-owned-original"); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte("foreign"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if name == "nonce_changed" {
				if err := os.WriteFile(path, []byte("changed"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			release := r.release()
			if name == "replacement" || name == "nonce_changed" || name == "stat_failure" {
				if release == "" {
					t.Fatal("uncertain reservation falsely released")
				}
				if _, err := os.Lstat(path); err != nil {
					t.Fatal("uncertain reservation removed", err)
				}
			} else {
				if release != "" {
					t.Fatal(release)
				}
				if _, err := os.Lstat(path); !os.IsNotExist(err) {
					t.Fatal("owned reservation retained")
				}
			}
		})
	}
}

func TestExecuteGuardMetadataSharesTheLedger(t *testing.T) {
	f := newEngineFixture(t)
	s := f.addWorker("one", f.request.Repository.TrunkOID, map[string]string{"worker.txt": "worker"}, "true")
	a, why := newExecuteAdapter(f.request, nil)
	if why != "" {
		t.Fatal(why)
	}
	head := s.command("rev-parse", "HEAD")
	a.metadataLeft = committedGuardLimits.metadata - 1
	e := a.inspectGuard(context.Background(), s.dir, f.request.Repository.TrunkOID, head)
	if e.Eligible() || e.Reason != "guard_metadata_allowance_unavailable" || e.MetadataBytes != 0 || a.metadataLeft != committedGuardLimits.metadata-1 {
		t.Fatal("guard admitted without full fixed allowance", e)
	}
	a.metadataLeft = committedGuardLimits.metadata
	before := a.metadataLeft
	e = a.inspectGuard(context.Background(), s.dir, f.request.Repository.TrunkOID, head)
	if !e.Eligible() || e.MetadataBytes <= 0 || before-a.metadataLeft != e.MetadataBytes {
		t.Fatal("actual guard metadata not debited", e, a.metadataLeft)
	}
}

func TestExecuteEnvironmentIsExplicit(t *testing.T) {
	for _, key := range []string{"ANTHROPIC_API_KEY", "GIT_DIR", "GIT_CONFIG_COUNT", "GIT_CONFIG_PARAMETERS", "BASH_ENV", "PYTHONPATH", "COMMANDEM_HOOK_DRYRUN"} {
		t.Setenv(key, "PRIVATE_CANARY")
	}
	t.Setenv("COMMANDEM_HOME", "/private/fixture/commandem")
	for _, field := range executeEnvironment() {
		if strings.Contains(field, "PRIVATE_CANARY") {
			t.Fatal("unapproved environment forwarded")
		}
	}
	if !strings.Contains(strings.Join(executeEnvironment(), "\n"), "COMMANDEM_HOME=/private/fixture/commandem") {
		t.Fatal("required explicit support environment omitted")
	}
}

// Trusted gates may mutate external paths; this is not containment. The engine
// must nevertheless refuse an OBSERVED inode replacement even with identical
// canonical paths, refs, OIDs and bytes. No claim about transient swaps or CAS.
func TestExecuteRepositoryIdentityReplacement(t *testing.T) {
	for _, kind := range []string{"source", "primary", "common"} {
		t.Run(kind, func(t *testing.T) {
			f := newEngineFixture(t)
			source := f.addWorker("one", f.request.Repository.TrunkOID, map[string]string{"worker.txt": "worker"}, "")
			path := source.dir
			if kind == "primary" {
				path = f.repo.dir
			}
			if kind == "common" {
				path = f.request.Repository.CommonDir
			}
			original := path + "-identity-original"
			command := "/bin/mv '" + path + "' '" + original + "'\n/bin/cp -R '" + original + "' '" + path + "'\n"
			if kind == "primary" {
				// Preserve the ORIGINAL common directory and reservation identity so
				// only the primary working-directory replacement is under test.
				command += "/bin/mv '" + filepath.Join(path, ".git") + "' '" + filepath.Join(f.control, "copied-git") + "'\n/bin/mv '" + filepath.Join(original, ".git") + "' '" + filepath.Join(path, ".git") + "'\n"
			}
			if kind == "common" {
				// Preserve the original reservation file to discriminate directory
				// identity from the already-qualified reservation identity guard.
				command += "/bin/mv '" + filepath.Join(path, "commandem-swarmmerge.lock") + "' '" + filepath.Join(f.control, "copied-lock") + "'\n/bin/mv '" + filepath.Join(original, "commandem-swarmmerge.lock") + "' '" + filepath.Join(path, "commandem-swarmmerge.lock") + "'\n"
			}
			command += "printf delivered > '" + filepath.Join(f.control, "identity-delivery") + "'"
			gate := command
			f.request.Swarm.Workers[0].Verify = gate
			f.request.Facts[0].Gate = gate
			before, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			result, runErr := Execute(context.Background(), f.request)
			after, err := os.Stat(path)
			if err != nil {
				t.Fatal(err)
			}
			if os.SameFile(before, after) {
				t.Fatal("instrument_invalid: path identity did not actually change")
			}
			if _, err := os.Stat(filepath.Join(f.control, "identity-delivery")); err != nil {
				t.Fatal("instrument_invalid: mutation did not finish", err)
			}
			if runErr == nil || len(result.Outcomes) != 1 || result.Outcomes[0].MergeStarted {
				t.Fatalf("observed %s identity replacement admitted: %+v %v", kind, result, runErr)
			}
			if f.repo.command("rev-parse", "HEAD") != f.request.Repository.TrunkOID {
				t.Fatal("replaced repository integrated")
			}
		})
	}
}

func TestExecuteSourceGitPointerRebind(t *testing.T) {
	f := newEngineFixture(t)
	source := f.addWorker("one", f.request.Repository.TrunkOID, map[string]string{"worker.txt": "worker"}, "")
	gitDir := source.command("rev-parse", "--absolute-git-dir")
	alternate := gitDir + "-rebound"
	pointer := filepath.Join(source.dir, ".git")
	before, err := os.Stat(pointer)
	if err != nil {
		t.Fatal(err)
	}
	gate := "/bin/cp -R '" + gitDir + "' '" + alternate + "'\nprintf '%s\\n' '" + pointer + "' > '" + filepath.Join(alternate, "gitdir") + "'\nprintf '%s\\n' 'gitdir: " + alternate + "' > '" + pointer + "'\nprintf delivered > '" + filepath.Join(f.control, "pointer-delivery") + "'"
	f.request.Swarm.Workers[0].Verify = gate
	f.request.Facts[0].Gate = gate
	result, runErr := Execute(context.Background(), f.request)
	after, err := os.Stat(pointer)
	if err != nil || !os.SameFile(before, after) {
		t.Fatal("instrument_invalid: pointer inode did not remain fixed", err)
	}
	if _, err := os.Stat(filepath.Join(f.control, "pointer-delivery")); err != nil {
		t.Fatal("instrument_invalid: pointer rebind not delivered", err)
	}
	if source.command("rev-parse", "--absolute-git-dir") != alternate || source.command("rev-parse", "HEAD") != f.request.Sources[0].OID || source.command("symbolic-ref", "HEAD") != f.request.Sources[0].Ref {
		t.Fatal("instrument_invalid: alternate topology did not preserve HEAD/ref")
	}
	if runErr == nil || len(result.Outcomes) != 1 || result.Outcomes[0].MergeStarted {
		t.Fatalf("observed source admin rebind admitted: %+v %v", result, runErr)
	}
}

func TestExecuteNoOpIsNotANewLand(t *testing.T) {
	f := newEngineFixture(t)
	source := f.addWorker("one", f.request.Repository.TrunkOID, map[string]string{"worker.txt": "worker"}, f.gate("one", "true"))
	head := source.command("rev-parse", "HEAD")
	f.repo.command("merge", "--ff-only", head)
	f.request.Repository.TrunkOID = head
	before := sourceEngineSnapshot(t, source)
	result, err := Execute(context.Background(), f.request)
	if err != nil || result.Reason != "completed" || len(result.Outcomes) != 1 || result.Outcomes[0].State != "noop" || result.Outcomes[0].MergeStarted || result.Outcomes[0].Gate.Outcome != "pass" || result.Outcomes[0].Cleanup != "removed" || result.Reservation != "released" {
		t.Fatal(result, err)
	}
	if !reflect.DeepEqual(before, sourceEngineSnapshot(t, source)) || f.repo.command("rev-parse", "HEAD") != head {
		t.Fatal("noop changed source/trunk")
	}
}

func TestExecuteActualPartialLandIsNotRolledBack(t *testing.T) {
	for _, target := range []string{"primary", "source"} {
		t.Run(target, func(t *testing.T) {
			f := newEngineFixture(t)
			base := f.request.Repository.TrunkOID
			source := f.addWorker("one", base, map[string]string{"one.txt": "one"}, f.gate("one", "true"))
			f.addWorker("two", base, map[string]string{"two.txt": "two"}, f.gate("two", "true"))
			mutate := filepath.Join(f.repo.dir, "base.txt")
			if target == "source" {
				mutate = filepath.Join(source.dir, "one.txt")
			}
			hook := "#!/bin/sh\nprintf external > '" + mutate + "'\nprintf observed-private-hook >&2\nexit 7\n"
			hooks := filepath.Join(f.request.Repository.CommonDir, "hooks")
			if err := os.WriteFile(filepath.Join(hooks, "post-merge"), []byte(hook), 0o700); err != nil {
				t.Fatal(err)
			}
			f.repo.command("config", "core.hooksPath", hooks)
			result, err := Execute(context.Background(), f.request)
			if err == nil || len(result.Outcomes) != 2 || result.Outcomes[0].State != "landed_with_error" || result.Outcomes[0].ObservedTrunkOID != result.Outcomes[0].TestedOID || result.Outcomes[0].HookOutcome != "unknown" || result.Outcomes[1].State != "unattempted" || result.Outcomes[1].Gate.Started {
				t.Fatal(result, err)
			}
			if f.repo.command("rev-parse", "HEAD") != result.Outcomes[0].TestedOID {
				t.Fatal("actual first land was rolled back or misobserved")
			}
			if data, err := os.ReadFile(mutate); err != nil || string(data) != "external" {
				t.Fatal("instrument_invalid: hook mutation not delivered", err)
			}
		})
	}
}
