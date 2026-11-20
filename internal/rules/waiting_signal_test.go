package rules

import (
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/project"
)

// Real-shaped fixtures for the "Waiting" signal. Evidence for the rule
// (2026-11-19, `commandem status --all-workspaces`): 5 of the 7 attention
// projects came from idle_after_reply and those agents had simply finished.
// So a complete final reply is a quiet "your turn" (Active); only a reply that
// asks the owner something is attention.

func claudeIdle(now time.Time, tail string) project.Project {
	return project.Project{Name: "demo", Claude: &project.ClaudeStatus{
		LastRole:          "assistant",
		LastTurnAt:        now.Add(-3 * time.Hour),
		LastActivity:      now.Add(-3 * time.Hour),
		LastModel:         "claude-sonnet-5",
		OwnedSession:      "sess-1",
		StandingGoal:      "wire the status chip to the new bucket",
		LastAssistantTail: tail,
	}}
}

func TestWaitingSignalReplyShapes(t *testing.T) {
	now := time.Now()
	cases := []struct {
		name       string
		tail       string
		early      bool
		wantBucket string
	}{
		{
			name:       "complete final reply is a quiet your-turn",
			tail:       "I wired the chip to the new bucket and the Go and Swift suites pass. The change is committed on the workbench branch.",
			wantBucket: BucketActive,
		},
		{
			name:       "reply ending in a question needs the owner",
			tail:       "Both paths work. Which one should the sidebar use for the empty state?",
			wantBucket: BucketAttention,
		},
		{
			name:       "options block needs the owner",
			tail:       "Two ways to go:\n\n```options\nKeep the old label\nUse Waiting\n```",
			wantBucket: BucketAttention,
		},
		{
			name:       "options-multi block needs the owner",
			tail:       "Pick any that apply:\n\n```options-multi\nRun the tests\nUpdate the docs\n```",
			wantBucket: BucketAttention,
		},
		{
			name:       "turn that ended early (limit or error) needs the owner",
			tail:       "I started on the migration and had moved the first",
			early:      true,
			wantBucket: BucketAttention,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := claudeIdle(now, tc.tail)
			p.Claude.EndedEarly = tc.early
			if got := Bucket(p); got != tc.wantBucket {
				t.Fatalf("Bucket = %q, want %q", got, tc.wantBucket)
			}
			if tc.wantBucket == BucketAttention {
				if !AsksOwner(p) {
					t.Fatal("AsksOwner must be true")
				}
				if Urgency(p) == 10 || !strings.Contains(Suggest(p), "asked you") {
					t.Fatalf("attention reason must be specific, got urgency %d suggest %q", Urgency(p), Suggest(p))
				}
			} else if AsksOwner(p) {
				t.Fatal("AsksOwner must be false for a complete reply")
			}
		})
	}
}

func TestWaitingSignalFinishedRunAgesOut(t *testing.T) {
	now := time.Now()
	run := func(age time.Duration, stamp bool) project.Project {
		p := project.Project{Name: "pipeline", LastCompletion: "run-42.log"}
		if stamp {
			p.LastCompletionAt = now.Add(-age).UTC().Format(time.RFC3339)
		}
		return p
	}
	if got := Bucket(run(3*24*time.Hour, true)); got == BucketAttention {
		t.Fatalf("a 3-day-old finished run must not be attention, got %q", got)
	}
	if got := Bucket(run(2*time.Hour, true)); got != BucketAttention {
		t.Fatalf("a fresh finished run stays attention, got %q", got)
	}
	if got := Bucket(run(0, false)); got != BucketAttention {
		t.Fatalf("an unknown finish time must stay visible, got %q", got)
	}
	pid := 4242
	running := run(3*24*time.Hour, true)
	running.RunningPID = &pid
	if got := Bucket(running); got != BucketActive {
		t.Fatalf("a running run is active, got %q", got)
	}
	if FinishedRunAttentionMaxAge != KilledAttentionMaxAge {
		t.Fatal("finished and killed runs age out on the same window")
	}
}

func TestWaitingSignalInstructionChangesStayAttention(t *testing.T) {
	p := claudeIdle(time.Now(), "All done.")
	p.InstructionAlerts = 1
	if Bucket(p) != BucketAttention {
		t.Fatalf("instruction-file changes stay attention, got %q", Bucket(p))
	}
}
