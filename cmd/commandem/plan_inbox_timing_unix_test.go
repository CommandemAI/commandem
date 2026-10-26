//go:build darwin || linux

package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentreminders"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/roadmap"
)

// planInboxTimingFixture keeps the actual default inbox path, including both
// gh searches. Only the unrelated four Plan sources and the gh executable are fake.
func planInboxTimingFixture(t *testing.T, held bool) (planSnapshot, time.Duration) {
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
		if _, err := gate.WriteString("release\n"); err != nil {
			t.Fatal(err)
		}
		hold = time.Since(start)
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
	if string(b) != "requested\nassigned\n" {
		t.Fatalf("actual gh search count/order = %q", b)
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
	return got, hold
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
			got, hold := planInboxTimingFixture(t, held)
			keys := []string{"approvals", "runs", "remote_runs", "roadmap_conflicts", "owned_reminders", "prs", "finish"}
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
			if len(got.SourceMS) != 12 || total > got.SourceMS["inbox"] {
				t.Fatal("leg key set or additive elapsed accounting changed")
			}
			if held {
				minimum := hold.Milliseconds() * 8 / 10
				if got.SourceMS["inbox.prs"] < minimum {
					t.Fatalf("PR attribution missing known hold: prs_ms=%d hold_ms=%d", got.SourceMS["inbox.prs"], hold.Milliseconds())
				}
				for _, key := range keys {
					if key != "prs" && got.SourceMS["inbox."+key] >= hold.Milliseconds()/2 {
						t.Fatalf("unqualified interference or wrong attribution: %s_ms=%d", key, got.SourceMS["inbox."+key])
					}
				}
			}
		})
	}
}
