package e2e

import (
	"encoding/json"
	"testing"
)

func TestNotesComposerArgumentsPreserveFlagShapedDrafts(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	c.gitRepo("LiteralNotes")
	for _, text := range []string{"Previously saved", "--clear", "--json", "--help"} {
		_, stderr, code := c.run("notes", "LiteralNotes", "--", text)
		if code != 0 {
			t.Fatalf("literal append failed: %s", stderr)
		}
	}
	out, stderr, code := c.run("notes", "LiteralNotes", "--json")
	if code != 0 {
		t.Fatalf("read notes failed: %s", stderr)
	}
	var result struct {
		SchemaVersion int    `json:"schema_version"`
		Project       string `json:"project"`
		Notes         []struct {
			Text string `json:"text"`
		} `json:"notes"`
	}
	if err := json.Unmarshal([]byte(out), &result); err != nil {
		t.Fatal(err)
	}
	want := []string{"Previously saved", "--clear", "--json", "--help"}
	if result.SchemaVersion != 1 || result.Project != "LiteralNotes" || len(result.Notes) != len(want) {
		t.Fatal("flag-shaped note was treated as a command or response contract changed")
	}
	for i, text := range want {
		if result.Notes[i].Text != text {
			t.Fatalf("note %d not preserved literally", i)
		}
	}
}
