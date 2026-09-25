package main

import "testing"

func TestRoadmapMutationRequested(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want bool
	}{
		{name: "comment edit", args: []string{"--set", "1", "--add-comment", "note"}, want: true},
		{name: "task edit", args: []string{"--set", "1", "--task-state", "2=done"}, want: true},
		{name: "sync writeback", args: []string{"--sync"}, want: true},
		{name: "json read", args: []string{"--json"}, want: false},
		{name: "sorted read", args: []string{"--json", "--sort", "status"}, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := newRootCmd()
			cmd, _, err := root.Find([]string{"roadmap"})
			if err != nil {
				t.Fatal(err)
			}
			if err := cmd.ParseFlags(tt.args); err != nil {
				t.Fatal(err)
			}
			if got := roadmapMutationRequested(cmd); got != tt.want {
				t.Fatalf("roadmapMutationRequested(%v) = %v, want %v", tt.args, got, tt.want)
			}
		})
	}
}
