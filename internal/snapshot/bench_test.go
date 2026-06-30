package snapshot

import (
	"fmt"
	"testing"
	"time"

	"github.com/example-org/private-repo/internal/project"
)

// benchSnapshot builds a Snapshot of n projects with fully-populated
// working_dir-keyed source maps, so mergeSourceData does real lookups + pointer
// copies for every project (the common case after a full fan-out).
func benchSnapshot(n int) *Snapshot {
	now := time.Now()
	s := &Snapshot{
		Projects:   make([]project.Project, n),
		GitData:    make(map[string]project.GitStatus, n),
		GHData:     make(map[string]project.GHStatus, n),
		ClaudeData: make(map[string]project.ClaudeStatus, n),
		VSCodeData: make(map[string]bool, n),
	}
	for i := 0; i < n; i++ {
		wd := fmt.Sprintf("/Users/dev/project-%d", i)
		s.Projects[i] = project.Project{Name: fmt.Sprintf("project-%d", i), WorkingDir: wd}
		s.GitData[wd] = project.GitStatus{Branch: "main", Dirty: i%2 == 0, DirtyFileCount: i % 5}
		s.GHData[wd] = project.GHStatus{OpenPRs: i % 4, AwaitingMyReview: i % 2}
		s.ClaudeData[wd] = project.ClaudeStatus{SessionCount: i % 7, LastActivity: now}
		if i%3 == 0 {
			s.VSCodeData[wd] = true
		}
	}
	return s
}

// BenchmarkMergeSourceData locks the cost of folding the per-source maps onto the
// project list -- the Go-side half of the status pipeline that runs on every
// fetch (the other half is rules render, benchmarked in internal/rules). The
// external fan-out dominates wall-clock; this is the deterministic, controllable
// part, so we keep an eye on its allocations (each project takes a heap copy of
// its git/gh/claude state).
func BenchmarkMergeSourceData(b *testing.B) {
	for _, n := range []int{10, 50, 200} {
		b.Run(fmt.Sprintf("n=%d", n), func(b *testing.B) {
			base := benchSnapshot(n)
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				// Fresh copy each iter: merge mutates Projects (sets pointers).
				s := *base
				s.Projects = append([]project.Project(nil), base.Projects...)
				s.mergeSourceData()
			}
		})
	}
}
