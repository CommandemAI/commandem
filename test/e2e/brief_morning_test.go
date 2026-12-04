package e2e

// Mission m-179a8ce1: `commandem brief --morning --json` is the morning brief
// for the Bridge card and the mobile and web clients. A fixed fixture night in
// a private support dir must produce a known brief. `brief` without the flag is
// the CLAUDE.md block generator and stays as it was.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type morningBriefWire struct {
	MorningBrief struct {
		SchemaVersion int    `json:"schema_version"`
		Day           string `json:"day"`
		Headline      string `json:"headline"`
		Quiet         bool   `json:"quiet"`
		LandedCount   int    `json:"landed_count"`
		FailedCount   int    `json:"failed_count"`
		Landed        []struct {
			Project string `json:"project"`
			Text    string `json:"text"`
		} `json:"landed"`
		Failed []struct {
			Text string `json:"text"`
		} `json:"failed"`
		Nightly struct {
			State string `json:"state"`
		} `json:"nightly"`
		Dismissed bool     `json:"dismissed"`
		Notes     []string `json:"notes"`
	} `json:"morning_brief"`
}

func morningBrief(t *testing.T, c *cli, env []string) morningBriefWire {
	t.Helper()
	out, stderr, code := c.runEnv(env, "brief", "--morning", "--json")
	if code != 0 {
		t.Fatalf("brief --morning --json exit %d:\n%s\n%s", code, out, stderr)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &top); err != nil || len(top) != 1 || top["morning_brief"] == nil {
		t.Fatalf("stdout must be one object with the named key morning_brief: %v\n%s", err, out)
	}
	var w morningBriefWire
	if err := json.Unmarshal([]byte(out), &w); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestBriefMorningFixtureNightIsKnown(t *testing.T) {
	c := newCLI(t)
	now := time.Now().UTC()
	at := func(d time.Duration) string { return now.Add(d).Format(time.RFC3339) }
	runs := fmt.Sprintf(`{"schema_version":2,"agents":{},"runs":[
 {"run_id":"r1","project":"Commandem","task":"fix the slot race","phase":"done","ended_at":%q},
 {"run_id":"r2","project":"Pathem","task":"tidy the readme","phase":"done","ended_at":%q},
 {"run_id":"r3","project":"Pathem","task":"too old","phase":"done","ended_at":%q},
 {"run_id":"r4","project":"Commandem","task":"migrate the store","phase":"failed","reason":"budget","ended_at":%q}]}`,
		at(-3*time.Hour), at(-5*time.Hour), at(-40*time.Hour), at(-2*time.Hour))
	if err := os.MkdirAll(filepath.Dir(supportPath(c.home, "agents.json")), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(supportPath(c.home, "agents.json"), []byte(runs), 0o600); err != nil {
		t.Fatal(err)
	}
	nightly := filepath.Join(c.home, "nightly")
	if err := os.MkdirAll(nightly, 0o755); err != nil {
		t.Fatal(err)
	}
	line := "nightly-suite: result=fail project=Commandem at=" + at(-8*time.Hour) + "\n"
	if err := os.WriteFile(filepath.Join(nightly, "night.log"), []byte(line), 0o600); err != nil {
		t.Fatal(err)
	}
	env := []string{"COMMANDEM_NIGHTLY_LOG_DIR=" + nightly}

	b := morningBrief(t, c, env).MorningBrief
	if b.SchemaVersion != 1 || b.LandedCount != 2 || b.FailedCount != 1 {
		t.Fatalf("counts (the 40h-old run is outside the window): %+v", b)
	}
	if len(b.Landed) != 2 || b.Landed[0].Text != "fix the slot race" || b.Failed[0].Text != "migrate the store (budget)" {
		t.Fatalf("items: %+v %+v", b.Landed, b.Failed)
	}
	if b.Nightly.State != "failing" || !strings.Contains(b.Headline, "nightly failing") || b.Quiet || b.Dismissed {
		t.Fatalf("nightly/headline/quiet/dismissed: %+v", b)
	}

	// Dismiss is per day and persisted; the brief still reads, marked dismissed.
	if out, stderr, code := c.runEnv(env, "brief", "--morning", "--dismiss"); code != 0 || !strings.Contains(out, "dismissed") {
		t.Fatalf("dismiss: %d\n%s\n%s", code, out, stderr)
	}
	if !morningBrief(t, c, env).MorningBrief.Dismissed {
		t.Fatal("a dismissed brief must read dismissed on the same day")
	}
}

func TestBriefMorningOnAnEmptyHomeIsQuietAndFlagsAreGuarded(t *testing.T) {
	c := newCLI(t)
	b := morningBrief(t, c, []string{"COMMANDEM_NIGHTLY_LOG_DIR=" + filepath.Join(c.home, "no-nightly")}).MorningBrief
	if !b.Quiet || b.Nightly.State != "unknown" || b.LandedCount != 0 {
		t.Fatalf("an empty home is a quiet night with no nightly result: %+v", b)
	}
	if _, stderr, code := c.run("brief", "--dismiss"); code != 2 || !strings.Contains(stderr, "--morning") {
		t.Fatalf("--dismiss without --morning must be refused (exit %d): %s", code, stderr)
	}
}

// A source that cannot be read must be said, never read as a quiet night.
func TestBriefMorningNamesAnUnreadableLedgerInsteadOfGoingQuiet(t *testing.T) {
	c := newCLI(t)
	if err := os.MkdirAll(filepath.Dir(supportPath(c.home, "agents.json")), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(supportPath(c.home, "agents.json"), []byte("not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	b := morningBrief(t, c, []string{"COMMANDEM_NIGHTLY_LOG_DIR=" + filepath.Join(c.home, "none")}).MorningBrief
	if b.Quiet || len(b.Notes) == 0 || !strings.Contains(b.Notes[0], "run ledger") {
		t.Fatalf("an unreadable ledger must be named and must not read as quiet: %+v", b)
	}
}
