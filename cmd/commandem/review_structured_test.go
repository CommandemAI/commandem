package main

import (
	"strings"
	"testing"
)

// The structured-review parser must tolerate the ways models actually wrap
// JSON (fences, prose) and refuse to fabricate on garbage -- the raw text is
// kept and flagged instead (the honesty contract of the review card).
func TestParseStructuredReviewTolerance(t *testing.T) {
	clean := `{"groups":[{"intent":"fix race","files":["a.go"],"summary":"locks the map"}],"contracts":["Store API"],"migrations":[],"risks":["touchy concurrency"]}`
	for name, in := range map[string]string{
		"clean":  clean,
		"fenced": "```json\n" + clean + "\n```",
		"prose":  "Here is the analysis you asked for:\n" + clean + "\nHope this helps!",
	} {
		sr, ok := parseStructuredReview(in)
		if !ok {
			t.Fatalf("%s: parse failed", name)
		}
		if len(sr.Groups) != 1 || sr.Groups[0].Intent != "fix race" {
			t.Errorf("%s: groups = %+v", name, sr.Groups)
		}
		if len(sr.Risks) != 1 || sr.Contracts[0] != "Store API" {
			t.Errorf("%s: sections = %+v", name, sr)
		}
	}
	if _, ok := parseStructuredReview("the model rambled with no JSON at all"); ok {
		t.Error("garbage parsed as structured output; must refuse, never fabricate")
	}
}

// The cache key is the spend-once identity: stable for an identical change
// set, different when EITHER the head moves or the uncommitted diff changes
// (a diff mutates under an unmoved HEAD, so sha alone would under-key).
func TestStructuredCacheKey(t *testing.T) {
	a := structuredCacheKey("sha1", "diff-a")
	if a != structuredCacheKey("sha1", "diff-a") {
		t.Error("identical change set must key identically")
	}
	if a == structuredCacheKey("sha2", "diff-a") {
		t.Error("a moved HEAD must re-key")
	}
	if a == structuredCacheKey("sha1", "diff-b") {
		t.Error("a changed diff under the same HEAD must re-key")
	}
	if len(a) != 16 || strings.ContainsAny(a, "/\\.") {
		t.Errorf("key %q must be a short, path-safe hex token", a)
	}
}
