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
		{name: "task id preview is read only", args: []string{"--migrate-task-ids"}, want: false},
		{name: "task id apply writes", args: []string{"--migrate-task-ids", "--apply"}, want: true},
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

func TestTaskMutationRequested(t *testing.T) {
	for _, tt := range []struct {
		args []string
		want bool
	}{
		{args: []string{"--set", "1", "--add-task", "new"}, want: true},
		{args: []string{"--set", "1", "--task-state", "1=done"}, want: true},
		{args: []string{"--set", "1", "--add-comment", "note"}, want: false},
		{args: []string{"--migrate-task-ids"}, want: false},
	} {
		root := newRootCmd()
		cmd, _, err := root.Find([]string{"roadmap"})
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.ParseFlags(tt.args); err != nil {
			t.Fatal(err)
		}
		if got := taskMutationRequested(cmd); got != tt.want {
			t.Fatalf("taskMutationRequested(%v) = %v, want %v", tt.args, got, tt.want)
		}
	}
}
