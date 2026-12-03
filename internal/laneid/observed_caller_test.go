package laneid

import "testing"

func TestCompleteProcessAncestryRequiresKnownRoot(t *testing.T) {
	for _, tc := range []struct {
		name     string
		rows     map[int]processRow
		complete bool
	}{
		{name: "ordinary terminal", rows: map[int]processRow{3: {ppid: 2, birth: "caller"}, 2: {ppid: 1, birth: "parent"}}, complete: true},
		{name: "missing caller", rows: map[int]processRow{2: {ppid: 1, birth: "parent"}}},
		{name: "missing parent", rows: map[int]processRow{3: {ppid: 2, birth: "caller"}}},
		{name: "pid cycle", rows: map[int]processRow{3: {ppid: 2, birth: "caller"}, 2: {ppid: 3, birth: "parent"}}},
		{name: "unproven parent birth", rows: map[int]processRow{3: {ppid: 2, birth: "caller"}, 2: {ppid: 1}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, complete := completeProcessAncestry(tc.rows, 3); complete != tc.complete {
				t.Fatalf("complete ancestry = %v, want %v", complete, tc.complete)
			}
		})
	}
}
