package e2e

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAdmiralStatus(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, stderr, code := c.run("admiral", "status", "--json")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &top); err != nil {
		t.Fatalf("stdout not JSON: %v\n%s", err, out)
	}
	raw, ok := top["admiral"]
	if !ok || len(top) != 1 {
		t.Fatalf("want exactly the top-level key admiral, got %v", top)
	}
	var a struct {
		State       string            `json:"state"`
		GeneratedAt string            `json:"generated_at"`
		LastTick    *string           `json:"last_tick"`
		NextWake    *string           `json:"next_wake"`
		LandedToday int               `json:"landed_today"`
		Escalations []json.RawMessage `json:"escalations"`
		Sources     []struct {
			Name  string `json:"name"`
			OK    bool   `json:"ok"`
			Error string `json:"error"`
		} `json:"sources"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		t.Fatal(err)
	}
	if a.State != "offline" || a.GeneratedAt == "" || a.LastTick != nil || a.NextWake != nil || a.LandedToday != 0 {
		t.Fatalf("fresh machine must read offline: %s", raw)
	}
	if a.Escalations == nil || len(a.Escalations) != 0 {
		t.Fatalf("escalations must be an empty list on a fresh machine: %s", raw)
	}
	notBuilt := 0
	for _, s := range a.Sources {
		if !s.OK && s.Error == "" {
			t.Fatalf("failed source %s names no error", s.Name)
		}
		if s.Name == "landing_policy" && !s.OK {
			notBuilt++
		}
	}
	if len(a.Sources) < 5 || notBuilt != 1 {
		t.Fatalf("sources not listed honestly: %+v", a.Sources)
	}
}

func TestAdmiralStatusText(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, stderr, code := c.run("admiral")
	if code != 0 {
		t.Fatalf("exit %d: %s", code, stderr)
	}
	if !strings.HasPrefix(out, "Admiral: offline\n") || !strings.Contains(out, "no escalations firing") {
		t.Fatalf("text summary: %q", out)
	}
}

func TestAdmiralUnknownActionErrorsToStderr(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, stderr, code := c.run("admiral", "bogus", "--json")
	if code == 0 || out != "" || !strings.HasPrefix(stderr, "commandem: ") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, stderr)
	}
}

func admiralStatusState(t *testing.T, c *cli) (state string, muted []string) {
	t.Helper()
	out, stderr, code := c.run("admiral", "status", "--json")
	if code != 0 {
		t.Fatalf("status exit %d: %s", code, stderr)
	}
	var top struct {
		Admiral struct {
			State string `json:"state"`
			Muted []struct {
				Trigger string `json:"trigger"`
			} `json:"muted"`
		} `json:"admiral"`
	}
	if err := json.Unmarshal([]byte(out), &top); err != nil {
		t.Fatal(err)
	}
	for _, m := range top.Admiral.Muted {
		muted = append(muted, m.Trigger)
	}
	return top.Admiral.State, muted
}

func TestAdmiralPauseResume(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, stderr, code := c.run("admiral", "pause", "--json")
	if code != 0 || !strings.Contains(out, `"admiral_control"`) || !strings.Contains(out, `"paused"`) {
		t.Fatalf("pause: code=%d out=%q err=%q", code, out, stderr)
	}
	if st, _ := admiralStatusState(t, c); st != "paused" {
		t.Fatalf("status after pause: %s", st)
	}
	out, _, code = c.run("admiral", "resume")
	if code != 0 || out != "Admiral: watching\n" {
		t.Fatalf("resume: code=%d out=%q", code, out)
	}
	if st, _ := admiralStatusState(t, c); st != "watching" {
		t.Fatalf("status after resume: %s", st)
	}
}

func TestAdmiralControlRefusedInsideAgentRunOrPlugin(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	for _, env := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1"} {
		for _, args := range [][]string{{"admiral", "pause"}, {"admiral", "resume"}, {"admiral", "mute", "T3", "--for", "1h"}} {
			out, stderr, code := c.runEnv([]string{env}, args...)
			if code == 0 || out != "" || !strings.HasPrefix(stderr, "commandem: ") || !strings.Contains(stderr, "refused") {
				t.Fatalf("%s %v: code=%d out=%q err=%q", env, args, code, out, stderr)
			}
		}
	}
	if st, _ := admiralStatusState(t, c); st != "offline" {
		t.Fatalf("a refused verb must write nothing, state=%s", st)
	}
}

func TestAdmiralMuteNamedTrigger(t *testing.T) {
	t.Parallel()
	for _, input := range []string{"idle_lane_ready_work", "IDLE_LANE_READY_WORK"} {
		t.Run(input, func(t *testing.T) {
			c := newCLI(t)
			out, stderr, code := c.run("admiral", "mute", input, "--for", "2h", "--json")
			if code != 0 || !strings.Contains(out, `"idle_lane_ready_work"`) {
				t.Fatalf("mute %s: code=%d out=%q err=%q", input, code, out, stderr)
			}
			if _, muted := admiralStatusState(t, c); len(muted) != 1 || muted[0] != "idle_lane_ready_work" {
				t.Fatalf("stored muted triggers: %v", muted)
			}
		})
	}
}

func TestAdmiralMute(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, stderr, code := c.run("admiral", "mute", "t3", "--for", "2h", "--json")
	if code != 0 || !strings.Contains(out, `"mute"`) || !strings.Contains(out, `"T3"`) {
		t.Fatalf("mute: code=%d out=%q err=%q", code, out, stderr)
	}
	if _, muted := admiralStatusState(t, c); len(muted) != 1 || muted[0] != "T3" {
		t.Fatalf("muted list: %v", muted)
	}
	for _, args := range [][]string{{"admiral", "mute", "T99", "--for", "1h"}, {"admiral", "mute", "T3"}, {"admiral", "mute", "--for", "1h"}, {"admiral", "mute", "T3", "--for", "0s"}} {
		out, stderr, code := c.run(append(args, "--json")...)
		if code == 0 || out != "" || !strings.HasPrefix(stderr, "commandem: ") {
			t.Fatalf("%v must fail on stderr: code=%d out=%q err=%q", args, code, out, stderr)
		}
	}
}

func TestAdmiralWakesSince(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, _, code := c.run("admiral", "wakes", "--json")
	if code != 0 || !strings.Contains(out, `"wakes": []`) {
		t.Fatalf("empty wakes must be an empty list: code=%d %q", code, out)
	}
	dir := supportPath(c.home, "admiral")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	lines := `{"v":1,"seq":1,"at":"2026-11-25T12:00:00Z","escalations":[],"coalesced":0}
{"v":1,"seq":2,"at":"2026-11-25T12:10:00Z","escalations":[{"id":"T1:squadron:a","trigger":"T1","level":1,"project":"","subject":"a","evidence":"e","since":"2026-11-25T12:00:00Z","source_ref":"squadron:a"}],"coalesced":1}
`
	if err := os.WriteFile(filepath.Join(dir, "wakes.jsonl"), []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _, code = c.run("admiral", "wakes", "--since", "1", "--json")
	var top struct {
		Wakes []struct {
			Seq int `json:"seq"`
		} `json:"wakes"`
	}
	if err := json.Unmarshal([]byte(out), &top); err != nil || code != 0 || len(top.Wakes) != 1 || top.Wakes[0].Seq != 2 {
		t.Fatalf("since 1 must return only seq 2: code=%d err=%v %q", code, err, out)
	}
	text, _, _ := c.run("admiral", "wakes")
	if !strings.Contains(text, "wake 1 ") || !strings.Contains(text, "wake 2 ") || !strings.Contains(text, "T1 L1") {
		t.Fatalf("text: %q", text)
	}
}

func TestAdmiralTickOnce(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, stderr, code := c.run("admiral", "tick", "--json")
	if code == 0 || out != "" || !strings.Contains(stderr, "--once") {
		t.Fatalf("tick without --once: code=%d out=%q err=%q", code, out, stderr)
	}
	out, stderr, code = c.run("admiral", "tick", "--once", "--json")
	if code != 0 {
		t.Fatalf("tick exit %d: %s", code, stderr)
	}
	var top struct {
		Tick struct {
			State   string `json:"state"`
			Skipped bool   `json:"skipped"`
			Wake    any    `json:"wake"`
		} `json:"tick"`
	}
	if err := json.Unmarshal([]byte(out), &top); err != nil || top.Tick.State != "watching" || top.Tick.Wake != nil {
		t.Fatalf("tick json: %v %q", err, out)
	}
	// The tick wrote state: status now reads watching, with a last_tick.
	sout, _, _ := c.run("admiral", "status", "--json")
	if !strings.Contains(sout, `"state": "watching"`) || strings.Contains(sout, `"last_tick": null`) {
		t.Fatalf("status after tick: %s", sout)
	}
	text, _, code := c.run("admiral", "tick", "--once")
	if code != 0 || !strings.HasPrefix(text, "Admiral: tick at ") {
		t.Fatalf("text tick: %q", text)
	}
}

func TestAdmiralNewerSchemaStateRefusedByWriters(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := supportPath(c.home, "admiral")
	_ = os.MkdirAll(dir, 0o755)
	body := `{"schema": 99, "state": "paused"}`
	_ = os.WriteFile(filepath.Join(dir, "state.json"), []byte(body), 0o600)
	for _, args := range [][]string{{"admiral", "pause"}, {"admiral", "tick", "--once"}} {
		out, stderr, code := c.run(args...)
		if code == 0 || out != "" || !strings.Contains(stderr, "newer") {
			t.Fatalf("%v: code=%d out=%q err=%q", args, code, out, stderr)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "state.json")); string(b) != body {
		t.Fatalf("newer-schema state was rewritten: %s", b)
	}
}

func TestAdmiralAckAndDeliver(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := supportPath(c.home, "admiral")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(`{"schema":1,"state":"watching","seq":3,"delivered_seq":0}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := c.run("admiral", "ack", "2", "--json")
	if code != 0 || !strings.Contains(out, `"admiral_ack"`) || !strings.Contains(out, `"delivered_seq": 2`) {
		t.Fatalf("ack 2: code=%d out=%q err=%q", code, out, stderr)
	}
	for _, args := range [][]string{{"admiral", "ack", "1"}, {"admiral", "ack", "9"}, {"admiral", "ack"}, {"admiral", "ack", "x"}} {
		out, stderr, code := c.run(append(args, "--json")...)
		if code == 0 || out != "" || !strings.HasPrefix(stderr, "commandem: ") {
			t.Fatalf("%v must fail on stderr: code=%d out=%q err=%q", args, code, out, stderr)
		}
	}
	out, _, code = c.run("admiral", "deliver", "--json")
	if code != 0 || !strings.Contains(out, `"admiral_deliver"`) || !strings.Contains(out, `"on": true`) || !strings.Contains(out, `"delivered_seq": 2`) {
		t.Fatalf("deliver read: code=%d out=%q", code, out)
	}
	if out, _, code = c.run("admiral", "deliver", "off"); code != 0 || out != "Admiral: wake delivery off\n" {
		t.Fatalf("deliver off: code=%d out=%q", code, out)
	}
	if out, _, _ = c.run("admiral", "deliver", "--json"); !strings.Contains(out, `"on": false`) {
		t.Fatalf("off must persist: %q", out)
	}
	for _, env := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1"} {
		out, stderr, code := c.runEnv([]string{env}, "admiral", "deliver", "on")
		if code == 0 || out != "" || !strings.Contains(stderr, "refused") {
			t.Fatalf("%s deliver on: code=%d out=%q err=%q", env, code, out, stderr)
		}
		if out, _, code := c.runEnv([]string{env}, "admiral", "deliver"); code != 0 || !strings.Contains(out, "off") {
			t.Fatalf("%s: reading the switch is allowed: code=%d out=%q", env, code, out)
		}
	}
	if out, _, _ = c.run("admiral", "deliver", "--json"); !strings.Contains(out, `"on": false`) {
		t.Fatalf("a refused verb must write nothing: %q", out)
	}
}

func TestAdmiralStaffStartRejectsUnknownRole(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, stderr, code := c.run("admiral", "staff", "start", "definitely-not-a-role")
	if code != 2 || out != "" || !strings.Contains(stderr, "unknown staff role") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, stderr)
	}
}

// The app cannot start a seat chat yet, so a valid role is refused up front:
// no board, no intent, no app open, clean stdout.
func TestAdmiralStaffStartIsNotAvailableYet(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, stderr, code := c.run("admiral", "staff", "start", "auditor")
	if code == 0 || out != "" || !strings.Contains(stderr, "commandem: staff chat launch is not available in this build") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, stderr)
	}
	if _, err := os.Stat(filepath.Join(supportPath(c.home), "orchestration", "staff")); !os.IsNotExist(err) {
		t.Fatalf("a refused launch must write no staff state: %v", err)
	}
}

// Roadmap 1305.12: `admiral resolve <seq> acted|dismissed` records how a wake
// was handled and reports the measured false-positive rate.
func TestAdmiralResolveRecordsOutcomeAndRate(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := supportPath(c.home, "admiral")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "state.json"), []byte(`{"schema":1,"state":"watching","seq":3,"delivered_seq":0}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, stderr, code := c.run("admiral", "resolve", "1", "acted", "--json")
	if code != 0 || !strings.Contains(out, `"admiral_resolve"`) || !strings.Contains(out, `"outcome": "acted"`) {
		t.Fatalf("resolve 1 acted: code=%d out=%q err=%q", code, out, stderr)
	}
	out, _, code = c.run("admiral", "resolve", "2", "dismissed")
	if code != 0 || out != "Admiral: wake 2 marked dismissed; 1 of 2 resolved wakes dismissed\n" {
		t.Fatalf("resolve 2 dismissed: code=%d out=%q", code, out)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "wake_outcomes.jsonl")); err != nil || strings.Count(string(b), "\n") != 2 {
		t.Fatalf("outcomes file: %q %v", b, err)
	}
	for _, args := range [][]string{{"admiral", "resolve", "9", "acted"}, {"admiral", "resolve", "1", "maybe"}, {"admiral", "resolve", "1"}, {"admiral", "resolve", "x", "acted"}} {
		out, stderr, code := c.run(append(args, "--json")...)
		if code == 0 || out != "" || !strings.HasPrefix(stderr, "commandem: ") {
			t.Fatalf("%v must fail on stderr: code=%d out=%q err=%q", args, code, out, stderr)
		}
	}
}
