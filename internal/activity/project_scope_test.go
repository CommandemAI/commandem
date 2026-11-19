package activity

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/registry"
)

func TestProjectBudgetFiniteSample(t *testing.T) {
	limits := projectLimits{32, 64, 100, 200, 64, 4096}
	visit := func([]byte) error { return nil }
	t.Run("file_exact_and_plus_one_physical_bytes", func(t *testing.T) {
		for _, n := range []int{32, 33} {
			b := &projectBudget{limits: limits}
			err := b.scan(strings.NewReader(strings.Repeat("\n", n)), visit)
			if (err != nil) != (n == 33) || b.bytes != int64(n) {
				t.Fatalf("n=%d actual_bytes=%d error=%v", n, b.bytes, err)
			}
		}
	})
	t.Run("shared_exact_and_plus_one_across_files", func(t *testing.T) {
		l := limits
		l.sharedBytes = 48
		b := &projectBudget{limits: l}
		for _, n := range []int{24, 24} {
			if err := b.scan(strings.NewReader(strings.Repeat("\n", n)), visit); err != nil {
				t.Fatal(err)
			}
		}
		if err := b.scan(strings.NewReader("\n"), visit); err == nil || b.bytes != 49 {
			t.Fatalf("Shared +1 was not refused/counting actual probe: bytes=%d error=%v", b.bytes, err)
		}
	})
	t.Run("blank_and_foreign_records_charge_both_limits", func(t *testing.T) {
		l := limits
		l.fileRecords, l.records = 2, 3
		b := &projectBudget{limits: l}
		if err := b.scan(strings.NewReader("\n{}\n"), visit); err != nil || b.rows != 2 {
			t.Fatalf("Exact physical rows: %d %v", b.rows, err)
		}
		if err := b.scan(strings.NewReader("{}\n"), visit); err != nil || b.rows != 3 {
			t.Fatalf("Exact shared rows: %d %v", b.rows, err)
		}
		if err := b.scan(strings.NewReader("\n"), visit); err == nil || b.rows != 4 {
			t.Fatalf("Shared +1 physical row admitted: %d %v", b.rows, err)
		}
		b = &projectBudget{limits: l}
		if err := b.scan(strings.NewReader("\n\n\n"), visit); err == nil || b.rows != 3 {
			t.Fatalf("Per-file +1 physical row admitted: %d %v", b.rows, err)
		}
	})
	t.Run("record_size_exact_and_plus_one", func(t *testing.T) {
		l := limits
		l.recordBytes = 4
		for _, input := range []string{"{}\r\n", " {} \n"} {
			b := &projectBudget{limits: l}
			err := b.scan(strings.NewReader(input), visit)
			if (err != nil) != (len(input) == 5) {
				t.Fatalf("Record bytes=%d error=%v", len(input), err)
			}
		}
	})
	t.Run("read_error_prefix_is_not_decoded", func(t *testing.T) {
		b := &projectBudget{limits: limits}
		calls := 0
		err := b.scan(&projectFailReader{}, func([]byte) error { calls++; return nil })
		if err == nil || calls != 0 || b.bytes != 1 {
			t.Fatalf("Partial read interpreted: calls=%d bytes=%d error=%v", calls, b.bytes, err)
		}
	})
}

type projectFailReader struct{}

func (*projectFailReader) Read(p []byte) (int, error) {
	p[0] = '{'
	return 1, errors.New("synthetic read failure")
}

func TestProjectResponseFiniteSample(t *testing.T) {
	comment := Comment{ID: "c", EventID: "same", Project: "target", Text: strings.Repeat("x", 1000)}
	makeEvents := func() []Event { return []Event{{ID: "same", Project: "target"}, {ID: "same", Project: "target"}} }
	events := makeEvents()
	if err := attachProjectComments(events, map[string][]Comment{"same": {comment}}, 10000); err == nil {
		t.Fatal("Duplicate-ID comment amplification was admitted")
	}
	if events[0].Comments != nil || events[1].Comments != nil {
		t.Fatal("Refused response was assembled before conservative admission")
	}
	events = makeEvents()
	if err := attachProjectComments(events, map[string][]Comment{"same": {comment}}, 20000); err != nil {
		t.Fatal(err)
	}
	for _, event := range events {
		if len(event.Comments) != 1 || event.Comments[0].Text != comment.Text {
			t.Fatal("Admitted normal comments were truncated or dropped")
		}
	}
}

func projectScript(t *testing.T, body string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("Synthetic shell fixtures are Unix-only; native Windows runtime remains unqualified")
	}
	path := filepath.Join(t.TempDir(), "git-fixture")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestProjectGitFiniteSample(t *testing.T) {
	t.Run("per_call_exact_and_plus_one", func(t *testing.T) {
		for _, n := range []int{8, 9} {
			g := newProjectGit()
			g.binary = projectScript(t, fmt.Sprintf("i=0; while [ \"$i\" -lt %d ]; do printf x; i=$((i+1)); done", n))
			g.stdout, g.shared = 8, 16
			out, _, err := g.capture(t.Context(), t.TempDir(), "remote", "get-url", "origin")
			if n == 8 && (err != nil || len(out) != 8) {
				t.Fatalf("Exact capture: %d %v", len(out), err)
			}
			if n == 9 && (err == nil || out != "") {
				t.Fatalf("Overflow prefix interpreted: %q %v", out, err)
			}
		}
	})
	t.Run("shared_exact_and_plus_one", func(t *testing.T) {
		g := newProjectGit()
		g.binary = projectScript(t, "printf xxxx")
		g.stdout, g.shared = 8, 8
		for i := 0; i < 2; i++ {
			if out, _, err := g.capture(t.Context(), t.TempDir(), "remote"); err != nil || out != "xxxx" {
				t.Fatalf("Shared exact call%d: %q %v", i, out, err)
			}
		}
		if out, _, err := g.capture(t.Context(), t.TempDir(), "remote"); err == nil || out != "" {
			t.Fatalf("Shared overflow admitted: %q %v", out, err)
		}
	})
	t.Run("stderr_limit", func(t *testing.T) {
		g := newProjectGit()
		g.binary = projectScript(t, "printf xxxxxxxxx >&2")
		g.stderr = 8
		if out, stderr, err := g.capture(t.Context(), t.TempDir(), "remote"); err == nil || out != "" || stderr != "" {
			t.Fatalf("Stderr overflow prefix exposed: %q %q %v", out, stderr, err)
		}
	})
	t.Run("owned_direct_child_deadline", func(t *testing.T) {
		marker := filepath.Join(t.TempDir(), "started")
		g := newProjectGit()
		g.binary = projectScript(t, "printf started > '"+marker+"'\ncase \"$*\" in *timeout) exec /bin/sleep 10;; *) exit 0;; esac")
		_, _, err := g.capture(t.Context(), t.TempDir(), "timeout")
		var refused *projectFeedError
		if !errors.As(err, &refused) || refused.code != "deadline" {
			t.Fatalf("Expected actual deadline, not another refusal: %v", err)
		}
		if delivered, err := os.ReadFile(marker); err != nil || string(delivered) != "started" {
			t.Fatalf("INVALID: deadline fixture was not delivered before cancellation: %q %v", delivered, err)
		}
		if _, _, err := g.capture(t.Context(), t.TempDir(), "healthy"); err != nil {
			t.Fatalf("Same finite child must complete with a sufficient bound: %v", err)
		}
	})
	t.Run("env_redirects_and_fixed_argv", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "args")
		g := newProjectGit()
		g.binary = projectScript(t, "printf '%s\\n' \"$@\" > '"+path+"'\nprintf '%s|%s|%s' \"${GIT_DIR-unset}\" \"$LC_ALL\" \"$GIT_PAGER\"")
		t.Setenv("GIT_DIR", "synthetic-foreign-repo")
		out, _, err := g.capture(t.Context(), t.TempDir(), "remote", "get-url", "origin")
		if err != nil || out != "unset|C|cat" {
			t.Fatalf("Unexpected child environment: %q %v", out, err)
		}
		args, err := os.ReadFile(path)
		if err != nil || !bytes.Contains(args, []byte("--no-pager\n--no-optional-locks\n")) || !bytes.HasSuffix(args, []byte("remote\nget-url\norigin\n")) {
			t.Fatalf("Fixed argv not delivered: %q %v", args, err)
		}
	})
	t.Run("real_git_nonrepo_no_origin_and_unborn", func(t *testing.T) {
		dir := t.TempDir()
		cfg := registry.ProjectConfig{Name: "target", WorkingDir: dir}
		if rows, err := newProjectGit().commits(t.Context(), cfg); err != nil || len(rows) != 0 {
			t.Fatalf("Nonrepo must remain usable: %v %v", rows, err)
		}
		for _, args := range [][]string{{"init", "-q"}, {"config", "user.email", "codex@users.noreply.github.com"}, {"config", "user.name", "Codex"}} {
			if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
				t.Fatalf("Local Git fixture: %s %v", out, err)
			}
		}
		if rows, err := newProjectGit().commits(t.Context(), cfg); err != nil || len(rows) != 0 {
			t.Fatalf("Unborn/no-origin repo must remain usable: %v %v", rows, err)
		}
		if out, err := exec.Command("git", "-C", dir, "commit", "--allow-empty", "-q", "-m", "synthetic").CombinedOutput(); err != nil {
			t.Fatalf("Local commit fixture: %s %v", out, err)
		}
		if rows, err := newProjectGit().commits(t.Context(), cfg); err != nil || len(rows) != 1 || rows[0].Project != "target" || rows[0].URL != "" {
			t.Fatalf("No-origin local commit: %v %v", rows, err)
		}
	})
}

func TestProjectSourceIdentityFiniteSample(t *testing.T) {
	state := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", state)
	now := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	write := func(name string, values ...any) {
		var data bytes.Buffer
		for _, value := range values {
			if err := json.NewEncoder(&data).Encode(value); err != nil {
				t.Fatal(err)
			}
		}
		if err := os.WriteFile(filepath.Join(state, name), data.Bytes(), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("receipts.jsonl", map[string]any{"project": "target", "kind": "fake", "reason": "done", "finished_at": now}, map[string]any{"project": "other", "finished_at": now.Add(time.Hour)})
	write("history.jsonl", map[string]any{"project": "target", "event": "check_recovered", "ts": now}, map[string]any{"project": "other", "event": "check_failed", "ts": now.Add(time.Hour)})
	write("deploys.jsonl", map[string]any{"project": "target", "ts": now.Format(time.RFC3339), "version": "v1", "ok": true}, map[string]any{"project": "other", "ts": now.Add(time.Hour).Format(time.RFC3339), "version": "foreign"})
	write("directive_sync.jsonl", map[string]any{"projects": []string{"target", "other"}, "ts": now.Format(time.RFC3339), "outcome": "auto_applied"})
	id := "run:target:" + now.Format(time.RFC3339Nano)
	write("comments.jsonl", Comment{ID: "ok", EventID: id, Project: "target", Text: "retained", TS: now}, Comment{ID: "foreign", EventID: id, Project: "other", Text: "foreign-canary", TS: now})
	rows, err := GatherProject(t.Context(), registry.ProjectConfig{Name: "target", WorkingDir: t.TempDir()}, 20)
	if err != nil || len(rows) != 3 {
		t.Fatalf("Exact three local sources: count=%d error=%v", len(rows), err)
	}
	for _, row := range rows {
		if row.Project != "target" || row.Kind == KindDirectiveSync {
			t.Fatalf("Unowned event: %+v", row)
		}
		if row.ID == id && (len(row.Comments) != 1 || row.Comments[0].ID != "ok") {
			t.Fatalf("Comment scope failed: %+v", row.Comments)
		}
	}
	if err := os.WriteFile(filepath.Join(state, "history.jsonl"), []byte("{\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	rows, err = GatherProject(context.Background(), registry.ProjectConfig{Name: "target", WorkingDir: t.TempDir()}, 20)
	if err == nil || rows != nil {
		t.Fatalf("Invalid source must refuse all partial rows: %v %v", rows, err)
	}
}

// TestGatherProjectVerifiedRunNotMislabeled is GatherProject's half of the
// committee-audit fix (Mission: m-6719091c): a "verified" receipt (reads as
// OK by agents.ReceiptCompleted) must come back OK=true/significance=feature
// through the exact-project path too, not just Gather's. Before the fix
// (gatherProject's `r.Reason == "done"` exact match) this failed with
// OK=false/significance=attention.
func TestGatherProjectVerifiedRunNotMislabeled(t *testing.T) {
	state := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", state)
	now := time.Date(2024, 1, 1, 0, 0, 0, 0, time.UTC)
	var data bytes.Buffer
	enc := json.NewEncoder(&data)
	for _, line := range []map[string]any{
		{"project": "target", "kind": "autopilot", "reason": "verified", "finished_at": now},
		{"project": "other", "kind": "autopilot", "reason": "verified", "finished_at": now},
	} {
		if err := enc.Encode(line); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(state, "receipts.jsonl"), data.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	rows, err := GatherProject(t.Context(), registry.ProjectConfig{Name: "target", WorkingDir: t.TempDir()}, 20)
	if err != nil || len(rows) != 1 {
		t.Fatalf("expected exactly 1 own-project run row: count=%d error=%v", len(rows), err)
	}
	row := rows[0]
	if row.OK == nil || !*row.OK {
		t.Fatalf("verified receipt: OK=%v, want true", row.OK)
	}
	if row.Significance != SignificanceFeature {
		t.Errorf("verified receipt: significance=%q, want %q", row.Significance, SignificanceFeature)
	}
}

// A small live receipts file with older runs in an archive segment (the shape
// left by the 2026-11-12 rollover) must still show the archived runs, and a
// corrupt archive must be skipped without being modified.
func TestGatherProjectIncludesArchivedReceipts(t *testing.T) {
	state := t.TempDir()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("COMMANDEM_HOME", state)
	line := func(ts string) string {
		return `{"project":"target","kind":"autopilot","reason":"done","finished_at":"` + ts + `"}` + "\n"
	}
	write := func(name, s string) {
		if err := os.WriteFile(filepath.Join(state, name), []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("receipts.jsonl", line("2026-11-12T10:00:00Z"))
	write("receipts.jsonl.archive-20261112T121901.974854000-1", line("2026-11-01T10:00:00Z")+line("2026-11-02T10:00:00Z"))
	write("receipts.jsonl.archive-20261101T000000.000000000-2", "garbage\n{nope\n")
	rows, err := GatherProject(t.Context(), registry.ProjectConfig{Name: "target", WorkingDir: t.TempDir()}, 20)
	if err != nil || len(rows) != 3 {
		t.Fatalf("want live plus 2 archived rows: count=%d error=%v", len(rows), err)
	}
	if b, _ := os.ReadFile(filepath.Join(state, "receipts.jsonl.archive-20261101T000000.000000000-2")); string(b) != "garbage\n{nope\n" {
		t.Fatal("corrupt archive modified")
	}
}
