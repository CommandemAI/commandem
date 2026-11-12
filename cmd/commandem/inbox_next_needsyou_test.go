package main

import (
	"context"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/project"
	"github.com/CommandemAI/commandem/internal/snapshot"
)

// The Needs you list and the attention bucket used to be two definitions:
// the list keyed off raw failing checks (so an excluded fixture or a temp
// registration still appeared) and had no row at all for the other attention
// reasons (an error, a down monitor, ...). One definition now: a project is a
// row exactly when the bucket says it needs you.
func TestNeedsYouMatchesAttentionBucket(t *testing.T) {
	failing := []project.CheckResult{{Name: "tests", OK: false, Msg: "boom"}}
	no := false
	snap := &snapshot.Snapshot{Projects: []project.Project{
		{Name: "failing", WorkingDir: "/Users/me/Code/failing", IsPeriodic: true, CheckOK: &no, CheckResults: failing},
		{Name: "errored", WorkingDir: "/Users/me/Code/errored", Error: "traceback"},
		{Name: "scratch", WorkingDir: "/tmp/scratch", IsPeriodic: true, CheckOK: &no, CheckResults: failing,
			AttentionExcluded: true, AttentionExcludedTag: "temporary folder"},
		{Name: "fine", WorkingDir: "/Users/me/Code/fine"},
	}}
	res := gatherWaiting(context.Background(), fakeSources(nil, nil, snap, nil, nil), time.Now(), true)
	got := map[string]string{}
	for _, it := range res.Items {
		got[it.Project] = it.Kind
	}
	if got["failing"] != "check" {
		t.Errorf("failing-check project: want a check row, got %v", got)
	}
	if got["errored"] != "attention" {
		t.Errorf("errored project is in the attention bucket and needs a row: %v", got)
	}
	if _, ok := got["scratch"]; ok {
		t.Errorf("an attention-excluded temp project must not be a Needs you row: %v", got)
	}
	if _, ok := got["fine"]; ok {
		t.Errorf("a healthy project must not be a row: %v", got)
	}
	for _, it := range res.Items {
		if it.Project == "errored" && it.Reason != "the last run ended with an error" {
			t.Errorf("attention row must be a plain sentence, got %q", it.Reason)
		}
	}
}
