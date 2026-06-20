package links

import (
	"context"
	"strings"
	"testing"
	"time"
)

func TestRun_Clean(t *testing.T) {
	r := Run(context.Background(), ProjectLinks{Name: "p", WorkingDir: t.TempDir(), Command: "echo all good; exit 0"})
	if !r.OK {
		t.Errorf("exit 0 should be OK: %+v", r)
	}
	if r.BrokenCount != 0 || r.Error != "" {
		t.Errorf("clean run = %+v", r)
	}
}

func TestRun_Broken(t *testing.T) {
	r := Run(context.Background(), ProjectLinks{Name: "p", WorkingDir: t.TempDir(),
		Command: "printf 'https://x/a 404\\nhttps://x/b 500\\n'; exit 1"})
	if r.OK {
		t.Error("non-zero exit should be !OK")
	}
	if r.Error != "" {
		t.Errorf("non-zero exit is a finding, not an Error: %q", r.Error)
	}
	if r.BrokenCount != 2 {
		t.Errorf("broken count = %d, want 2", r.BrokenCount)
	}
	if !strings.Contains(r.Output, "https://x/a 404") {
		t.Errorf("output missing the broken list: %q", r.Output)
	}
}

func TestRun_Error(t *testing.T) {
	// A working_dir that doesn't exist makes exec fail to START: that's an
	// Error (the hook never ran), NOT a false "broken links" verdict.
	r := Run(context.Background(), ProjectLinks{Name: "p", WorkingDir: "/no/such/dir/xyz", Command: "true"})
	if r.Error == "" {
		t.Error("spawn failure should set Error")
	}
	if r.OK {
		t.Error("errored run is not OK")
	}
	if r.BrokenCount != 0 {
		t.Errorf("errored run must not count broken links, got %d", r.BrokenCount)
	}
}

func TestUpdateState_NewBreakage(t *testing.T) {
	s := emptyState()
	now := time.Now().UTC()

	// First sighting broken -> newly broken.
	nb := UpdateState(&s, []Result{{Project: "a", OK: false, BrokenCount: 3, CheckedAt: now}})
	if len(nb) != 1 || nb[0] != "a" {
		t.Fatalf("first-broken not flagged new: %v", nb)
	}
	// Still broken -> NOT newly broken (don't re-notify every run).
	if nb := UpdateState(&s, []Result{{Project: "a", OK: false, BrokenCount: 3, CheckedAt: now}}); len(nb) != 0 {
		t.Errorf("still-broken flagged as new: %v", nb)
	}
	// Recover, then break again -> newly broken again.
	UpdateState(&s, []Result{{Project: "a", OK: true, CheckedAt: now}})
	if nb := UpdateState(&s, []Result{{Project: "a", OK: false, BrokenCount: 1, CheckedAt: now}}); len(nb) != 1 {
		t.Errorf("re-break not flagged new: %v", nb)
	}
}

func TestUpdateState_ErrorPreservesVerdict(t *testing.T) {
	s := emptyState()
	now := time.Now().UTC()
	UpdateState(&s, []Result{{Project: "a", OK: true, CheckedAt: now}})

	// A run that couldn't execute must NOT flip OK->broken or notify.
	nb := UpdateState(&s, []Result{{Project: "a", OK: false, Error: "boom", CheckedAt: now}})
	if len(nb) != 0 {
		t.Errorf("errored run flagged as new breakage: %v", nb)
	}
	ps := s.Projects["a"]
	if !ps.OK {
		t.Error("errored run flipped the OK verdict to broken")
	}
	if !ps.Errored {
		t.Error("errored flag not recorded")
	}
}

func TestUpdateState_HistoryTrim(t *testing.T) {
	s := emptyState()
	now := time.Now().UTC()
	for i := 0; i < maxHistory+5; i++ {
		UpdateState(&s, []Result{{Project: "a", OK: true, CheckedAt: now}})
	}
	if got := len(s.Projects["a"].History); got != maxHistory {
		t.Errorf("history = %d, want trimmed to %d", got, maxHistory)
	}
}
