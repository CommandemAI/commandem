package rules

import (
	"fmt"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/project"
)

// benchProjects builds n varied projects that exercise every rules branch
// (periodic pass/fail, long-running active/finished, with git/gh/claude/agent
// data) so the benchmark reflects a realistic mixed registry rather than one
// trivial path.
func benchProjects(n int) []project.Project {
	now := time.Now()
	out := make([]project.Project, n)
	for i := 0; i < n; i++ {
		p := project.Project{
			Name:       fmt.Sprintf("project-%d", i),
			WorkingDir: fmt.Sprintf("/Users/dev/project-%d", i),
			Git: &project.GitStatus{
				Branch: "main", Dirty: i%2 == 0, Ahead: i % 3, Behind: i % 4,
				DirtyFileCount: i % 5, LastCommitTime: now.Add(-time.Duration(i) * time.Hour),
			},
			Claude: &project.ClaudeStatus{
				SessionCount: i % 7, LastActivity: now.Add(-time.Duration(i) * time.Minute),
			},
		}
		switch i % 4 {
		case 0:
			p.IsPeriodic = true
			ok := i%8 != 0
			p.CheckOK = &ok
			p.CheckResults = []project.CheckResult{{Name: "build", OK: ok}, {Name: "test", OK: true}}
		case 1:
			pid := 1000 + i
			p.RunningPID = &pid
		case 2:
			p.LastCompletion = "run.log"
		case 3:
			p.GH = &project.GHStatus{OpenPRs: i % 5, MyOpenPRs: i % 3, AwaitingMyReview: i % 2}
			p.Agent = &project.AgentStatus{Task: "refactor the thing", Phase: "planned"}
		}
		out[i] = p
	}
	return out
}

// BenchmarkRenderPipeline measures the per-project Go-side status render cost --
// Bucket + Suggest + Tags for every project -- which runs on every `commandem
// status` and every `commandem stream` tick. The external source fan-out dominates
// wall-clock and is parallelized + cached; THIS is the part we fully control, so
// we lock its cost (and allocations, via -benchmem) here against regression.
func BenchmarkRenderPipeline(b *testing.B) {
	for _, n := range []int{10, 50, 200} {
		ps := benchProjects(n)
		b.Run(fmt.Sprintf("n=%d", n), func(b *testing.B) {
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				for j := range ps {
					_ = Bucket(ps[j])
					_ = Suggest(ps[j])
					_ = Tags(ps[j])
				}
			}
		})
	}
}

// BenchmarkTags isolates the tag concatenation (8 source-tag fns + string joins)
// since that's the densest allocation site in the render path.
func BenchmarkTags(b *testing.B) {
	ps := benchProjects(50)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		for j := range ps {
			_ = Tags(ps[j])
		}
	}
}

// TestTagsAllocBudget LOCKS the per-call allocation count for a representative
// active project (git dirty + ahead, recent claude sessions -- the common case
// on the always-on stream). Allocation count is machine-independent, so unlike a
// wall-clock assertion this is a non-flaky regression guard: it fails if a
// fmt.Sprintf (or other waste) sneaks back into the tag path. Headroom is
// deliberate -- it catches a structural regression, not a one-alloc drift.
func TestTagsAllocBudget(t *testing.T) {
	p := project.Project{
		Git:    &project.GitStatus{Branch: "main", Dirty: true, Ahead: 2},
		Claude: &project.ClaudeStatus{SessionCount: 3, LastActivity: time.Now().Add(-5 * time.Minute)},
	}
	const budget = 11 // measured 9; headroom for a 1-alloc drift, not a structural regression
	if got := testing.AllocsPerRun(200, func() { _ = Tags(p) }); got > budget {
		t.Errorf("Tags allocates %.0f/call (budget %d) -- did a fmt.Sprintf or []string+Join sneak back into the tag path?", got, budget)
	}
}
