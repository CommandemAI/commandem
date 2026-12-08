package squadron

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"
)

var actNow = time.Date(2026, 12, 7, 12, 0, 0, 0, time.UTC)

func ago(d time.Duration) time.Time { return actNow.Add(-d) }

func known(events ...ActivityEvent) ActivityInput {
	in := ActivityInput{Now: actNow, Known: true, ProcessAlive: true, Events: events}
	if len(events) > 0 {
		in.LastRecordAt = events[len(events)-1].At
	}
	return in
}

func TestDeriveActivityStates(t *testing.T) {
	done := func(at time.Duration, tool, path string) ActivityEvent {
		return ActivityEvent{At: ago(at), Tool: tool, Path: path}
	}
	pending := func(at time.Duration, tool string, test bool) ActivityEvent {
		return ActivityEvent{At: ago(at), Tool: tool, Pending: true, IsTest: test}
	}
	cases := []struct {
		name  string
		in    ActivityInput
		state string
		idle  int64
	}{
		{"recent call is active", known(done(30*time.Second, "Edit", "/w/a.go")), ActivityActive, 30},
		{"unanswered tool is tool_running", known(done(4*time.Minute, "Read", "/w/a.go"), pending(3*time.Minute, "Bash", false)), ActivityToolRunning, 180},
		{"unanswered test is test_running", known(pending(12*time.Minute, "Bash", true)), ActivityTestRunning, 720},
		{"quiet but under the line is idle", known(done(8*time.Minute, "Edit", "/w/a.go")), ActivityIdle, 480},
		{"live process silent past the line is stuck", known(done(45*time.Minute, "Edit", "/w/a.go")), ActivityStuck, 2700},
		{"unanswered tool past six lines is stuck", known(pending(150*time.Minute, "Bash", false)), ActivityStuck, 9000},
	}
	for _, c := range cases {
		got := DeriveActivity(c.in)
		if got.State != c.state || got.IdleSeconds != c.idle || got.Source != "transcript" {
			t.Errorf("%s: state=%q idle=%d source=%q, want %q %d transcript", c.name, got.State, got.IdleSeconds, got.Source, c.state, c.idle)
		}
	}
}

// A dead process is not "stuck": there is nothing to unstick.
func TestDeriveActivityDeadProcessIsIdleNotStuck(t *testing.T) {
	in := known(ActivityEvent{At: ago(90 * time.Minute), Tool: "Edit", Path: "/w/a.go"})
	in.ProcessAlive = false
	if got := DeriveActivity(in); got.State != ActivityIdle {
		t.Fatalf("dead process state = %q, want idle", got.State)
	}
}

// Unknown is explicit and says why; no field reads as healthy.
func TestDeriveActivityUnknownSaysWhy(t *testing.T) {
	for name, in := range map[string]ActivityInput{
		"no transcript":  {Now: actNow, Known: false, Reason: "transcript not found"},
		"private lane":   {Now: actNow, Known: true, Private: true, Events: []ActivityEvent{{At: ago(time.Second), Tool: "Edit", Path: "/w/a.go"}}},
		"known no calls": {Now: actNow, Known: true},
	} {
		got := DeriveActivity(in)
		if got.State != ActivityUnknown || got.Reason == "" || got.Source != "none" || len(got.Files) != 0 || got.LastTool != "" {
			t.Errorf("%s: %+v, want unknown with a reason, source none and no tool or files", name, got)
		}
	}
}

// Idle time is since the newest signal of any kind, so a fresh commit keeps a
// lane with an old transcript from reading stuck.
func TestDeriveActivityIdleUsesTheNewestSignal(t *testing.T) {
	in := known(ActivityEvent{At: ago(40 * time.Minute), Tool: "Edit", Path: "/w/a.go"})
	in.LastCommitAt = ago(time.Minute)
	got := DeriveActivity(in)
	if got.IdleSeconds != 60 || got.State == ActivityStuck {
		t.Fatalf("idle=%d state=%q, want 60s and not stuck", got.IdleSeconds, got.State)
	}
	in.LastCommitAt = time.Time{}
	if got := DeriveActivity(in); got.State != ActivityStuck {
		t.Fatalf("without the commit the same lane must read stuck, got %q", got.State)
	}
}

func TestDeriveActivityFilesAreDeduplicatedAndCapped(t *testing.T) {
	var evs []ActivityEvent
	for i := 0; i < 30; i++ {
		evs = append(evs, ActivityEvent{At: ago(time.Duration(40-i) * time.Second), Tool: "Edit", Path: fmt.Sprintf("/w/f%02d.go", i)})
	}
	evs = append(evs, ActivityEvent{At: ago(5 * time.Second), Tool: "Write", Path: "/w/f03.go"}) // repeat
	evs = append(evs, ActivityEvent{At: ago(4 * time.Second), Tool: "Read", Path: "/w/read-only.go"})
	got := DeriveActivity(known(evs...))
	if got.FilesCount != 30 || len(got.Files) != 20 {
		t.Fatalf("files_count=%d len=%d, want 30 distinct and a cap of 20", got.FilesCount, len(got.Files))
	}
	if got.Files[0] != "/w/f03.go" {
		t.Fatalf("most recently touched file first, got %q", got.Files[0])
	}
	for _, f := range got.Files {
		if strings.Contains(f, "read-only") {
			t.Fatalf("a Read is not a file touched: %q", f)
		}
	}
	if len(got.Recent) != 12 || got.Recent[len(got.Recent)-1].Tool != "Read" {
		t.Fatalf("recent = %d events ending in %v, want 12 newest last", len(got.Recent), got.Recent)
	}
	if got.LastTool != "Read" {
		t.Fatalf("last tool = %q, want Read", got.LastTool)
	}
}

// Tool names and file paths only: nothing the lane typed or ran may appear.
func TestDeriveActivityNeverCarriesCommandText(t *testing.T) {
	in := known(ActivityEvent{At: ago(time.Second), Tool: "Bash", Pending: true, IsTest: true})
	b, err := json.Marshal(DeriveActivity(in))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "SECRET") || !strings.Contains(string(b), `"tool_running"`) && !strings.Contains(string(b), `"test_running"`) {
		t.Fatalf("activity json = %s", b)
	}
}

func TestLooksLikeTestCommand(t *testing.T) {
	yes := []string{"go test ./internal/x", "make test", "swift test --filter A", "npm test", "pytest -q", "cargo test", "commandem slot run --label x -- go test ./...", "cd x && go test -count=1 ./..."}
	no := []string{"go build ./...", "git status", "echo test", "ls testdata", "cat go_test_notes.md", "make install"}
	for _, c := range yes {
		if !LooksLikeTestCommand(c) {
			t.Errorf("%q should look like a test command", c)
		}
	}
	for _, c := range no {
		if LooksLikeTestCommand(c) {
			t.Errorf("%q should not look like a test command", c)
		}
	}
}
