package rules

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/project"
)

func budgetProject(percent int) project.Project {
	return project.Project{Name: "alpha", TokenBudget: &project.TokenBudgetStatus{
		Limit: 1_000_000, Used: int64(percent) * 10_000, Percent: percent,
		Window: "7d", Scope: "tracked", Partial: true,
	}}
}

func TestProjectTokenBudgetAttentionThresholds(t *testing.T) {
	below := budgetProject(79)
	if got := Bucket(below); got != BucketQuiet {
		t.Fatalf("79%% bucket = %q, want quiet", got)
	}

	warn := budgetProject(80)
	if got := Bucket(warn); got != BucketAttention {
		t.Fatalf("80%% bucket = %q, want attention", got)
	}
	if got := Urgency(warn); got != 58 {
		t.Fatalf("80%% urgency = %d, want 58", got)
	}
	if got := AttentionReason(warn); got != ReasonBudget {
		t.Fatalf("80%% reason = %q, want %q", got, ReasonBudget)
	}
	if got := Suggest(warn); !strings.Contains(got, "80%") || !strings.Contains(got, "review usage") {
		t.Fatalf("80%% suggestion = %q", got)
	}

	exceeded := budgetProject(105)
	if got := Urgency(exceeded); got != 72 {
		t.Fatalf("105%% urgency = %d, want 72", got)
	}
	if got := Suggest(exceeded); !strings.Contains(got, "105%") || !strings.Contains(got, "pause") {
		t.Fatalf("105%% suggestion = %q", got)
	}
}

func TestProjectTokenBudgetChangesAttentionHashAndTag(t *testing.T) {
	p := budgetProject(80)
	first := Hash(p)
	p.TokenBudget.Used++
	second := Hash(p)
	if first == second {
		t.Fatal("budget observation did not change acknowledgement hash")
	}
	if got := TokenBudgetTag(p); !strings.Contains(got, "80%") || !strings.Contains(got, "tracked") {
		t.Fatalf("tag = %q", got)
	}
}
