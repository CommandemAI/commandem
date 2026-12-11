//go:build darwin || linux

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentreminders"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
)

// planInboxTimingFixture keeps the actual default inbox path, including both
// gh searches. Only the unrelated four Plan sources and the gh executable are fake.
func planInboxTimingFixture(t *testing.T, held bool) (planSnapshot, time.Duration, []string) {
	t.Helper()
	root := t.TempDir()
	home, support, bin, repo := filepath.Join(root, "home"), filepath.Join(root, "support"), filepath.Join(root, "bin"), filepath.Join(root, "repo")
	for _, p := range []string{home, support, bin, repo} {
		if err := os.Mkdir(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", support)
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin:/bin")
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	if out, err := exec.Command("/usr/bin/git", "init", "-q", "--initial-branch=main", repo).CombinedOutput(); err != nil {
		t.Fatalf("private git init: %v %s", err, out)
	}
	if err := os.MkdirAll(registry.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(registry.Dir(), "fixture.toml"), []byte(fmt.Sprintf("name = \"Fixture\"\nworking_dir = %q\n", repo)), 0o600); err != nil {
		t.Fatal(err)
	}
	base := time.Now().Add(-time.Hour)
	if _, err := agentreminders.Default().Add(agentreminders.Reminder{Project: "Fixture", ProjectRoot: repo, Owner: "reviewer", Text: "fixture reminder", DueAt: base.Add(time.Minute)}, base); err != nil {
		t.Fatal(err)
	}
	calls := filepath.Join(root, "calls")
	calledPath, gatePath := filepath.Join(root, "called"), filepath.Join(root, "gate")
	for _, p := range []string{calledPath, gatePath} {
		if err := syscall.Mkfifo(p, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	called, err := os.OpenFile(calledPath, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer called.Close()
	gate, err := os.OpenFile(gatePath, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Close()
	t.Setenv("PLAN_TIMING_CALLS", calls)
	t.Setenv("PLAN_TIMING_CALLED", calledPath)
	t.Setenv("PLAN_TIMING_GATE", gatePath)
	block := "0"
	if held {
		block = "1"
	}
	t.Setenv("PLAN_TIMING_BLOCK", block)
	fake := `#!/bin/sh
case "$4" in
  review-requested:@me)
    printf 'requested\n' >> "$PLAN_TIMING_CALLS"
    if [ "$PLAN_TIMING_BLOCK" = 1 ]; then
      printf 'called\n' > "$PLAN_TIMING_CALLED"
      IFS= read -r release < "$PLAN_TIMING_GATE" || exit 91
    fi ;;
  assignee:@me) printf 'assigned\n' >> "$PLAN_TIMING_CALLS" ;;
  *) exit 92 ;;
esac
printf '[]\n'
`
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(fake), 0o700); err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	collectors := defaultPlanCollectors(now)
	var releaseStarted atomic.Bool
	var afterRelease []string
	// These original diagnostic controls retain the authoritative full-PR path.
	collectors.inbox = func(ctx context.Context, cutoff time.Time) ([]inboxItem, error) {
		observe := ctx.Value(inboxTimingKey{}).(func(string, time.Duration))
		timed := context.WithValue(ctx, inboxTimingKey{}, func(name string, duration time.Duration) {
			if releaseStarted.Load() {
				afterRelease = append(afterRelease, name)
			}
			observe(name, duration)
		})
		return gatherInbox(timed, cutoff, "", false), nil
	}
	collectors.inboxCoverage = nil
	collectors.roadmaps = func() ([]roadmap.MissionCard, []roadmap.CampaignCard, error) { return nil, nil, nil }
	collectors.committed = func() ([]weekCommitment, error) { return nil, nil }
	collectors.usage = func(time.Time) (fleetUsageReport, error) { return fleetUsageReport{}, nil }
	collectors.resources = func(context.Context) ([]planResourceCapacity, error) { return nil, nil }
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan planSnapshot, 1)
	go func() { done <- gatherPlan(ctx, now, collectors) }()
	joined := false
	defer func() {
		if !joined {
			cancel()
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Error("fixture collector did not join after cancellation")
			}
		}
	}()
	var hold time.Duration
	if held {
		event := make(chan error, 1)
		go func() {
			line, err := bufio.NewReader(called).ReadString('\n')
			if err == nil && line != "called\n" {
				err = fmt.Errorf("unexpected fixture marker")
			}
			event <- err
		}()
		select {
		case err := <-event:
			if err != nil {
				t.Fatal(err)
			}
		case <-ctx.Done():
			t.Fatal("real fake-gh marker missing")
		}
		start := time.Now()
		timer := time.NewTimer(200 * time.Millisecond)
		select {
		case <-timer.C:
		case <-ctx.Done():
			timer.Stop()
			t.Fatal("fixture deadline before release")
		}
		hold = time.Since(start)
		releaseStarted.Store(true)
		if _, err := gate.WriteString("release\n"); err != nil {
			t.Fatal(err)
		}
	}
	var got planSnapshot
	select {
	case got = <-done:
		joined = true
	case <-ctx.Done():
		t.Fatal("fixture collection did not complete")
	}
	b, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	if calls := string(b); calls != "requested\nassigned\n" && calls != "assigned\nrequested\n" {
		t.Fatalf("actual gh searches = %q", b)
	}
	if got.SchemaVersion != 1 || len(got.NeedsYou) != 1 || got.NeedsYou[0].Kind != kindReminder || got.NeedsYou[0].Title != "fixture reminder" || len(got.SourceErrors) != 0 {
		t.Fatal("healthy original schema/reminder/error control changed")
	}
	for _, key := range []string{"roadmaps", "committed", "inbox", "usage", "resources"} {
		if n, ok := got.SourceMS[key]; !ok || n < 0 {
			t.Fatalf("original aggregate missing: %s", key)
		}
	}
	t.Logf("HEALTHY_ORIGINAL_OUTPUT search_calls=2 reminder_count=1 held_ms=%d source_ms=%v", hold.Milliseconds(), got.SourceMS)
	return got, hold, afterRelease
}

// planPRPolicyFixture runs the actual inbox collectors against one private repo.
// Its fake gh can enter a real search and wait for an explicit gate release.
func planPRPolicyFixture(t *testing.T, usePlan, noPRs bool) (planSnapshot, bool, string, time.Duration) {
	t.Helper()
	root := t.TempDir()
	home, support, bin, repo := filepath.Join(root, "home"), filepath.Join(root, "support"), filepath.Join(root, "bin"), filepath.Join(root, "repo")
	for _, p := range []string{home, support, bin, repo} {
		if err := os.Mkdir(p, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", support)
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+"/usr/bin:/bin")
	t.Setenv("GH_TOKEN", "")
	t.Setenv("GITHUB_TOKEN", "")
	if out, err := exec.Command("/usr/bin/git", "init", "-q", "--initial-branch=main", repo).CombinedOutput(); err != nil {
		t.Fatalf("private git init: %v %s", err, out)
	}
	if err := os.MkdirAll(registry.Dir(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(registry.Dir(), "fixture.toml"), []byte(fmt.Sprintf("name = \"Fixture\"\nworking_dir = %q\n", repo)), 0o600); err != nil {
		t.Fatal(err)
	}
	base := time.Now().Add(-time.Hour)
	if _, err := agentreminders.Default().Add(agentreminders.Reminder{Project: "Fixture", ProjectRoot: repo, Owner: "reviewer", Text: "fixture reminder", DueAt: base.Add(time.Minute)}, base); err != nil {
		t.Fatal(err)
	}
	calls := filepath.Join(root, "calls")
	if err := os.WriteFile(calls, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	calledPath, gatePath := filepath.Join(root, "called"), filepath.Join(root, "gate")
	for _, p := range []string{calledPath, gatePath} {
		if err := syscall.Mkfifo(p, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	called, err := os.OpenFile(calledPath, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer called.Close()
	gate, err := os.OpenFile(gatePath, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer gate.Close()
	t.Setenv("PLAN_TIMING_CALLS", calls)
	t.Setenv("PLAN_TIMING_CALLED", calledPath)
	t.Setenv("PLAN_TIMING_GATE", gatePath)
	fake := `#!/bin/sh
case "$4" in
  review-requested:@me)
    printf 'requested\n' >> "$PLAN_TIMING_CALLS"
    printf 'called\n' > "$PLAN_TIMING_CALLED"
    IFS= read -r release < "$PLAN_TIMING_GATE" || exit 91 ;;
  assignee:@me) printf 'assigned\n' >> "$PLAN_TIMING_CALLS" ;;
  *) exit 92 ;;
esac
printf '[{"number":7,"title":"fixture review","url":"https://example.invalid/pull/7","author":{"login":"fixture"},"createdAt":"2026-01-01T00:00:00Z","headRefName":"fixture","baseRefName":"main"}]\n'
`
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(fake), 0o700); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	done := make(chan planSnapshot, 1)
	event := make(chan error, 1)
	readerDone := make(chan struct{})
	go func() {
		defer close(readerDone)
		line, err := bufio.NewReader(called).ReadString('\n')
		if err == nil && line != "called\n" {
			err = fmt.Errorf("unexpected private PR marker")
		}
		event <- err
	}()
	joined := false
	defer func() {
		_, _ = gate.WriteString("release\n")
		cancel()
		if !joined {
			select {
			case <-done:
			case <-time.After(2 * time.Second):
				t.Error("private PR collector did not join after cancellation")
			}
		}
		select {
		case <-readerDone:
		default:
			// Cleanup only, after collection: never a gh-call witness.
			_, _ = called.WriteString("fixture-cleanup\n")
		}
		select {
		case <-readerDone:
		case <-time.After(2 * time.Second):
			t.Error("private PR marker reader did not join")
		}
		_ = called.Close()
	}()
	now := time.Now()
	go func() {
		if usePlan {
			collectors := defaultPlanCollectors(now)
			collectors.roadmaps = func() ([]roadmap.MissionCard, []roadmap.CampaignCard, error) { return nil, nil, nil }
			collectors.committed = func() ([]weekCommitment, error) { return nil, nil }
			collectors.usage = func(time.Time) (fleetUsageReport, error) { return fleetUsageReport{}, nil }
			collectors.resources = func(context.Context) ([]planResourceCapacity, error) { return nil, nil }
			done <- gatherPlan(ctx, now, collectors)
			return
		}
		ms := map[string]int64{}
		timed := context.WithValue(ctx, inboxTimingKey{}, func(name string, d time.Duration) { ms["inbox."+name] = d.Milliseconds() })
		items := gatherInbox(timed, now.Add(-48*time.Hour), "", noPRs)
		done <- planSnapshot{NeedsYou: items, SourceMS: ms}
	}()
	var got planSnapshot
	var hold time.Duration
	entered := false
	select {
	case err := <-event:
		if err != nil {
			t.Fatal(err)
		}
		entered = true
		started := time.Now()
		timer := time.NewTimer(200 * time.Millisecond)
		select {
		case <-timer.C:
		case <-done:
			joined = true
			timer.Stop()
			t.Fatal("private PR collection completed before gate release")
		case <-ctx.Done():
			timer.Stop()
			t.Fatal("private PR fixture deadline before gate release")
		}
		hold = time.Since(started)
		if _, err := gate.WriteString("release\n"); err != nil {
			t.Fatal(err)
		}
	case got = <-done:
		joined = true
	case <-ctx.Done():
		t.Fatal("private Plan/inbox fixture did not settle")
	}
	if !joined {
		select {
		case got = <-done:
			joined = true
		case <-ctx.Done():
			t.Fatal("private Plan/inbox did not join after release")
		}
	}
	if ctx.Err() != nil {
		t.Fatal("private Plan/inbox fixture cancelled")
	}
	b, err := os.ReadFile(calls)
	if err != nil {
		t.Fatal(err)
	}
	reminders := 0
	for _, item := range got.NeedsYou {
		if item.Kind == kindReminder && item.Title == "fixture reminder" {
			reminders++
		}
	}
	if reminders != 1 {
		t.Fatal("private healthy reminder control missing")
	}
	return got, entered, string(b), hold
}

func TestPlanPRPolicyAuthoritativeInboxControls(t *testing.T) {
	t.Run("full", func(t *testing.T) {
		got, entered, calls, hold := planPRPolicyFixture(t, false, false)
		if !entered || (calls != "requested\nassigned\n" && calls != "assigned\nrequested\n") || len(got.NeedsYou) != 2 || got.SourceMS["inbox.prs"] < hold.Milliseconds()*8/10 {
			t.Fatal("healthy full inbox did not deliver held PR and reminder")
		}
		t.Logf("POLICY_HEALTHY_FULL_INBOX search_calls=2 reminder_count=1 held_ms=%d", hold.Milliseconds())
	})
	t.Run("no_prs", func(t *testing.T) {
		got, entered, calls, _ := planPRPolicyFixture(t, false, true)
		_, prsTimed := got.SourceMS["inbox.prs"]
		if entered || calls != "" || len(got.NeedsYou) != 1 || prsTimed {
			t.Fatal("healthy no-prs option changed")
		}
		t.Log("POLICY_HEALTHY_NO_PRS search_calls=0 reminder_count=1")
	})
}

func TestPlanPRPolicyOmitsReviewsAndReportsPartialCoverage(t *testing.T) {
	got, entered, calls, hold := planPRPolicyFixture(t, true, false)
	if got.SchemaVersion != 1 || len(got.SourceMS) < 11 {
		t.Fatal("private Plan healthy schema/other-source controls changed")
	}
	for _, key := range []string{"roadmaps", "committed", "inbox", "usage", "resources", "inbox.approvals", "inbox.runs", "inbox.remote_runs", "inbox.roadmap_conflicts", "inbox.owned_reminders", "inbox.owner_steps", "inbox.finish"} {
		if n, ok := got.SourceMS[key]; !ok || n < 0 {
			t.Fatalf("private Plan healthy timing key missing: %s", key)
		}
	}
	t.Logf("POLICY_DEFAULT_OBSERVED entered=%t search_calls=%d reminder_count=1 held_ms=%d", entered, strings.Count(calls, "\n"), hold.Milliseconds())
	if entered || calls != "" || len(got.NeedsYou) != 1 {
		t.Error("PLAN_PR_POLICY_UNEXPECTED_FANOUT")
	}
	b, err := json.Marshal(got)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err := json.Unmarshal(b, &wire); err != nil {
		t.Fatal(err)
	}
	coverage, ok := wire["inbox_coverage"].(map[string]any)
	omitted, omittedOK := coverage["omitted"].([]any)
	if !ok || len(coverage) != 2 || coverage["partial"] != true || !omittedOK || len(omitted) != 1 || omitted[0] != "prs" || len(got.SourceErrors) != 1 || got.SourceErrors["inbox"] != "PR reviews omitted from Plan; use commandem inbox to request PR reviews." {
		t.Error("PLAN_PR_POLICY_MISSING_PARTIAL_LEDGER")
	}
	if _, ok := got.SourceMS["inbox.prs"]; ok {
		t.Error("PLAN_PR_POLICY_OMITTED_LEG_HAS_MEASUREMENT")
	}
}

func TestPlanInboxTimingHealthyOriginalOutput(t *testing.T) {
	planInboxTimingFixture(t, false)
}

func TestPlanInboxTimingAttributesPRDelay(t *testing.T) {
	for _, held := range []bool{false, true} {
		name := "fast"
		if held {
			name = "held_pr"
		}
		t.Run(name, func(t *testing.T) {
			got, hold, afterRelease := planInboxTimingFixture(t, held)
			keys := []string{"approvals", "runs", "privacy_recovery", "remote_runs", "roadmap_conflicts", "owned_reminders", "owner_steps", "prs", "finish"}
			var missing []string
			var total int64
			for _, key := range keys {
				n, ok := got.SourceMS["inbox."+key]
				if !ok {
					missing = append(missing, key)
				} else if n < 0 {
					t.Fatalf("negative leg duration: %s", key)
				} else {
					total += n
				}
			}
			if len(missing) > 0 {
				t.Fatalf("missing inbox leg timings after healthy control: %s", strings.Join(missing, ","))
			}
			if len(got.SourceMS) != 14 || total > got.SourceMS["inbox"] {
				t.Fatal("leg key set or additive elapsed accounting changed")
			}
			if held {
				minimum := hold.Milliseconds() * 8 / 10
				if got.SourceMS["inbox.prs"] < minimum {
					t.Fatalf("PR attribution missing known hold: prs_ms=%d hold_ms=%d", got.SourceMS["inbox.prs"], hold.Milliseconds())
				}
				// Unrelated work can be slow under load. The FIFO handshake tells
				// us which leg was still in flight when the fixture released it.
				if order := strings.Join(afterRelease, ","); order != "prs,finish" {
					t.Fatalf("wrong attribution after PR release: got %q, want prs,finish", order)
				}
			}
		})
	}
}
