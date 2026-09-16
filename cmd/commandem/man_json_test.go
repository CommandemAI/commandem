package main

import (
	"encoding/json"
	"strings"
	"testing"
)

// `man --json` is the app's ONLY source for the command menu's verb tree, so a
// drift here empties that menu silently. It is also the contract that stops the
// tree being restated Swift-side (the nine hardcoded actions it replaced).
func TestManJSONEmitsTheVerbTree(t *testing.T) {
	code, out := execVerb(t, "man", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, out)
	}
	var got struct {
		SchemaVersion int `json:"schema_version"`
		Verbs         []struct {
			Name         string `json:"name"`
			Short        string `json:"short"`
			Group        string `json:"group"`
			GroupTitle   string `json:"group_title"`
			TakesProject bool   `json:"takes_project"`
		} `json:"verbs"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, out)
	}
	// A top-level OBJECT under a named key, per the CLI conventions -- never a
	// bare array, so metadata stays additive.
	if got.SchemaVersion != 1 {
		t.Errorf("schema_version = %d, want 1", got.SchemaVersion)
	}
	if len(got.Verbs) < 100 {
		t.Errorf("only %d verbs -- the tree looks truncated", len(got.Verbs))
	}

	byName := map[string]int{}
	for i, v := range got.Verbs {
		byName[v.Name] = i
	}
	for _, want := range []string{"status", "autopilot", "roadmap", "health", "chat"} {
		if _, ok := byName[want]; !ok {
			t.Errorf("verb %q missing from the tree", want)
		}
	}
	// Plumbing must stay out: it is not user-facing surface, and `help` in a
	// command menu is noise.
	for _, no := range []string{"help", "completion"} {
		if _, ok := byName[no]; ok {
			t.Errorf("plumbing verb %q leaked into the user-facing tree", no)
		}
	}
	// The project-scoping flag drives whether the app appends the current
	// project, so a wrong value drafts an invalid command line either way.
	if i, ok := byName["log"]; ok && !got.Verbs[i].TakesProject {
		t.Error("`log <pattern>` should be marked takes_project")
	}
	if i, ok := byName["status"]; ok && !got.Verbs[i].TakesProject {
		t.Error("`status [pattern]` should be marked takes_project")
	}
	// Every verb needs a group for the menu to file it; ungrouped is allowed
	// but should be rare enough to notice if it grows.
	ungrouped := 0
	for _, v := range got.Verbs {
		if v.Group == "" {
			ungrouped++
		} else if v.GroupTitle == "" {
			t.Errorf("verb %q has group %q but no title", v.Name, v.Group)
		}
	}
	if ungrouped > 5 {
		t.Errorf("%d verbs are ungrouped -- verbGroupID has fallen behind the surface", ungrouped)
	}
	// --json must EMIT, not write a file and announce it. Match the
	// announcement, not the filename: "commandem.1" legitimately appears in the
	// man verb's own Short description, which made a naive check fail here.
	if strings.Contains(out, "commandem: wrote ") {
		t.Error("--json wrote a man page instead of emitting JSON")
	}
}
