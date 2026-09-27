package main

import "testing"

func TestParseHookBuildFailure(t *testing.T) {
	data := "sha=c823d83d65ab\nat=2026-09-27T07:31:00Z\nreason=build.sh failed (exit 1)\nlog=/x/menubar-build.log\n---\nerror: input file was modified\nsha=NOT-THIS\n"
	f := parseHookBuildFailure(data)
	if f.SHA != "c823d83d65ab" || f.At != "2026-09-27T07:31:00Z" || f.Reason != "build.sh failed (exit 1)" || f.Log != "/x/menubar-build.log" {
		t.Fatalf("parsed %+v", f)
	}
}

func TestParseHookBuildFailureTolerant(t *testing.T) {
	f := parseHookBuildFailure("garbage\n\n=\nreason=x")
	if f.Reason != "x" || f.SHA != "" {
		t.Fatalf("parsed %+v", f)
	}
}
