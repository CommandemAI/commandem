package e2e

import (
	"encoding/json"
	"github.com/CommandemAI/commandem/internal/interactionevents"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestReliabilityCLIReportsIncompleteSamplesAndPrivacyWithoutWrites(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	root := filepath.Join(c.home, "Library", "Application Support", "commandem")
	if runtime.GOOS != "darwin" {
		root = filepath.Join(c.home, ".local", "share", "commandem")
	}
	if err := os.MkdirAll(root, 0700); err != nil {
		t.Fatal(err)
	}
	stamp := time.Now().UTC().Add(-time.Minute)
	row := func(id, stage, outcome string, ms int64) interactionevents.Event {
		return interactionevents.Event{SchemaVersion: 1, ID: id, Family: "mobile", Stage: stage, Outcome: outcome, ElapsedMS: ms, ObservedAt: stamp.Add(time.Duration(ms) * time.Millisecond), Producer: "ios_app", Redaction: "content-free"}
	}
	rows := []interactionevents.Event{row("one", "pair_requested", "", 0), row("one", "pair_finished", "success", 250), row("two", "pair_requested", "", 0)}
	data := []byte{}
	for _, r := range rows {
		b, _ := json.Marshal(r)
		data = append(data, append(b, '\n')...)
	}
	data = append(data, []byte("{broken\n")...)
	path := filepath.Join(root, "interaction_ios_import.jsonl")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	for _, mode := range []string{"standard", "strict"} {
		o, e, code := c.run("metrics", "--reliability", "--family", "mobile", "--report-privacy", mode, "--json")
		if code != 0 {
			t.Fatal(o, e)
		}
		var wire struct {
			Reliability interactionevents.ReliabilityReport `json:"reliability"`
		}
		if err := json.Unmarshal([]byte(o), &wire); err != nil {
			t.Fatal(err, o)
		}
		found := false
		for _, m := range wire.Reliability.Metrics {
			if m.Name == "pairing" {
				found = m.Starts == 2 && m.Completed == 1 && m.Incomplete == 1 && m.SuccessRate != nil && *m.SuccessRate == 0.5 && m.Latency.Samples == 1 && *m.Latency.P50 == 250
			}
		}
		if !found || wire.Reliability.Invalid != 1 || strings.Contains(o, "\"one\"") {
			t.Fatal(o)
		}
	}
	o, e, code := c.run("metrics", "--reliability", "--report-privacy", "incognito", "--json")
	if code != 0 || !strings.Contains(o, "suppressed_incognito") || strings.Contains(o, "interaction_ios_import") {
		t.Fatal(o, e)
	}
	o, e, code = c.run("metrics", "--reliability", "--family", "mobile")
	if code != 0 || !strings.Contains(o, "1/2 completed") || !strings.Contains(o, "50.0%") {
		t.Fatal(o, e)
	}
	for _, args := range [][]string{{"metrics", "--report-privacy", "strict"}, {"metrics", "--reliability", "--export", filepath.Join(root, "must-not-exist.json")}, {"metrics", "--reliability", "--family", "chat"}, {"metrics", "--reliability", "--report-privacy", "invalid"}} {
		if o, e, code := c.run(args...); code == 0 {
			t.Fatal(args, o, e)
		}
	}
	after, _ := os.ReadFile(path)
	if string(after) != string(data) {
		t.Fatal("report mutated source")
	}
	if _, err := os.Stat(filepath.Join(root, "must-not-exist.json")); !os.IsNotExist(err) {
		t.Fatal("invalid export wrote file")
	}
}
