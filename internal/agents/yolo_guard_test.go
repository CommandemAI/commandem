package agents

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/timedgrant"
)

// t-bc811d62, Mission m-9f0d252a: YOLO only when explicitly chosen, disclosed
// when it starts, and never leaking into Custom auto or any other mode.

func yoloOnLine(t *testing.T, id string, expires time.Time) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]any{"type": "yolo", "op": "on", "grant": timedgrant.Grant{
		ID: id, Scope: timedgrant.ScopeTab, CreatedAt: time.Now(), ExpiresAt: &expires}})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func customAutoOpts() ChatOpts {
	return ChatOpts{InteractiveApproval: true, Mode: "bypassPermissions", Autonomy: AutonomyFull}
}

// A Custom auto gate never runs YOLO until the owner's line turns it on.
func TestYOLOGuardOffUntilChosen(t *testing.T) {
	f := newFullAccessFixture(t, AutonomyFull, true, "")
	f.g.yolo = newYOLOState(timedgrant.NewStore(filepath.Join(f.state, "yolo_grants.json"), nil), nil)
	if d := f.ask(t, "Bash", map[string]string{"command": "ssh -V"}); d.Decision == "allow" {
		t.Fatalf("YOLO_LEAKED_INTO_CUSTOM_AUTO: %+v", d)
	}
	var notices []string
	emit := func(e ChatEvent) { notices = append(notices, e.Text) }
	if !handleYOLOLine(yoloOnLine(t, "y-on", time.Now().Add(time.Hour)), customAutoOpts(), f.g, emit) {
		t.Fatal("a yolo line must be handled")
	}
	if len(notices) != 1 || !strings.Contains(notices[0], "YOLO is on") {
		t.Fatalf("YOLO_START_NOT_DISCLOSED: %v", notices)
	}
	if d := f.ask(t, "Bash", map[string]string{"command": "ssh -V"}); d.Decision != "allow" {
		t.Fatalf("YOLO_CHOSEN_NOT_APPLIED: %+v", d)
	}
	handleYOLOLine([]byte(`{"type":"yolo","op":"off"}`), customAutoOpts(), f.g, emit)
	if d := f.ask(t, "Bash", map[string]string{"command": "ssh -V"}); d.Decision == "allow" {
		t.Fatalf("YOLO_SURVIVED_OFF: %+v", d)
	}
}

// An agent run, a plugin, or a non-Custom-auto mode can never turn it on.
func TestYOLOGuardRefusesOutsideAnOwnersCustomAutoTab(t *testing.T) {
	for _, tc := range []struct {
		name string
		opts ChatOpts
		env  string
	}{
		{"agent run", customAutoOpts(), "COMMANDEM_AGENT_RUN"},
		{"plugin", customAutoOpts(), "COMMANDEM_PLUGIN"},
		{"guarded", ChatOpts{InteractiveApproval: true, Mode: "bypassPermissions", Autonomy: AutonomyGuarded}, ""},
		{"unattended", ChatOpts{InteractiveApproval: true, Mode: "bypassPermissions", Autonomy: AutonomyFull, Unattended: true}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFullAccessFixture(t, AutonomyFull, true, "")
			f.g.yolo = newYOLOState(timedgrant.NewStore(filepath.Join(f.state, "yolo_grants.json"), nil), nil)
			if tc.env != "" {
				t.Setenv(tc.env, "1")
			}
			handleYOLOLine(yoloOnLine(t, "y-"+tc.name, time.Now().Add(time.Hour)), tc.opts, f.g, func(ChatEvent) {})
			if tc.env != "" {
				t.Setenv(tc.env, "")
			}
			if d := f.ask(t, "Bash", map[string]string{"command": "ssh -V"}); d.Decision == "allow" {
				t.Fatalf("YOLO_ARMED_FOR_%s: %+v", strings.ToUpper(tc.name), d)
			}
		})
	}
}

// Only a Custom auto tab gets a YOLO state at all.
func TestYOLOGuardStateOnlyForCustomAuto(t *testing.T) {
	if newChatYOLOState(ChatOpts{InteractiveApproval: true, Mode: "acceptEdits", Autonomy: AutonomyGuarded}, t.TempDir()) != nil {
		t.Fatal("YOLO_STATE_OUTSIDE_CUSTOM_AUTO")
	}
	if newChatYOLOState(customAutoOpts(), t.TempDir()) == nil {
		t.Fatal("a Custom auto tab needs a YOLO state")
	}
}

// The exact line shape the app sends (ChatYOLO.line, sorted keys, ISO 8601).
func TestYOLOGuardParsesTheAppLine(t *testing.T) {
	f := newFullAccessFixture(t, AutonomyFull, true, "")
	f.g.yolo = newYOLOState(timedgrant.NewStore(filepath.Join(f.state, "yolo_grants.json"), nil), nil)
	exp := time.Now().Add(time.Hour).UTC().Format("2006-01-02T15:04:05Z")
	line := `{"grant":{"created_at":"2026-12-08T12:00:00Z","expires_at":"` + exp + `","id":"yolo-app","scope":"tab"},"op":"on","type":"yolo"}`
	var notices []string
	handleYOLOLine([]byte(line), customAutoOpts(), f.g, func(e ChatEvent) { notices = append(notices, e.Text) })
	if d := f.ask(t, "Bash", map[string]string{"command": "ssh -V"}); d.Decision != "allow" {
		t.Fatalf("YOLO_APP_LINE_NOT_ARMED: %+v %v", d, notices)
	}
}

// The stdin line cannot smuggle in the publishing opt-in (Fable follow-up).
func TestYOLOGuardLineCannotTurnOnPublishing(t *testing.T) {
	f := newFullAccessFixture(t, AutonomyFull, true, "")
	f.g.yolo = newYOLOState(timedgrant.NewStore(filepath.Join(f.state, "yolo_grants.json"), nil), nil)
	exp := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	line := `{"type":"yolo","op":"on","grant":{"id":"y-pub","scope":"tab","expires_at":"` + exp + `","publishing":{"on":true,"expires_at":"` + exp + `"}}}`
	handleYOLOLine([]byte(line), customAutoOpts(), f.g, func(ChatEvent) {})
	if d := f.ask(t, "Bash", map[string]string{"command": "npm publish"}); d.Decision == "allow" {
		t.Fatalf("YOLO_LINE_TURNED_ON_PUBLISHING: %+v", d)
	}
}
