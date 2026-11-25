package e2e

import (
	"encoding/json"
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
	out, stderr, code := c.run("admiral", "pause", "--json")
	if code == 0 || out != "" || !strings.HasPrefix(stderr, "commandem: ") {
		t.Fatalf("code=%d stdout=%q stderr=%q", code, out, stderr)
	}
}
