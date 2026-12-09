package agents

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/timedgrant"
)

// Fable B2 (2026-12-08): the stdin line's grant was trusted as sent. A line
// asking for until_i_leave was silently made a grant that never expires (the
// flag was cleared, no deadline added), expires_at had no cap, and any scope
// (fleet, or an unknown word) was recorded while only this tab is affected.
// Each is now refused and said. Controls: the app's two deadlines and its
// "When I turn it off" choice (no expires_at) still arm.
func TestYOLOLineExpiryAndScopeAreChecked(t *testing.T) {
	line := func(g map[string]any) []byte {
		b, err := json.Marshal(map[string]any{"type": "yolo", "op": "on", "grant": g})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}
	at := func(d time.Duration) string { return time.Now().Add(d).UTC().Format(time.RFC3339) }
	arm := func(t *testing.T, l []byte) (bool, []string) {
		t.Helper()
		f := newFullAccessFixture(t, AutonomyFull, true, "")
		f.g.yolo = newYOLOState(timedgrant.NewStore(filepath.Join(f.state, "yolo_grants.json"), nil), nil)
		var notices []string
		handleYOLOLine(l, customAutoOpts(), f.g, func(e ChatEvent) { notices = append(notices, e.Text) })
		d := f.ask(t, "Bash", map[string]string{"command": "ssh -V"})
		return d.Decision == "allow", notices
	}
	for name, l := range map[string][]byte{
		"until_i_leave without a heartbeat": line(map[string]any{"id": "y1", "scope": "tab", "until_i_leave": true}),
		"until_i_leave with a deadline":     line(map[string]any{"id": "y2", "scope": "tab", "until_i_leave": true, "expires_at": at(time.Hour)}),
		"a deadline past the 4 hour cap":    line(map[string]any{"id": "y3", "scope": "tab", "expires_at": at(30 * 24 * time.Hour)}),
		"a deadline in the past":            line(map[string]any{"id": "y4", "scope": "tab", "expires_at": at(-time.Minute)}),
		"fleet scope":                       line(map[string]any{"id": "y5", "scope": "fleet", "expires_at": at(time.Hour)}),
		"an unknown scope":                  line(map[string]any{"id": "y6", "scope": "everything", "expires_at": at(time.Hour)}),
	} {
		t.Run(name, func(t *testing.T) {
			on, notices := arm(t, l)
			if on {
				t.Fatalf("armed: %v", notices)
			}
			if len(notices) != 1 || !strings.HasPrefix(notices[0], "YOLO refused") {
				t.Fatalf("the refusal must be said: %v", notices)
			}
		})
	}
	for name, l := range map[string][]byte{
		"1 hour":                line(map[string]any{"id": "c1", "scope": "tab", "expires_at": at(time.Hour)}),
		"4 hours":               line(map[string]any{"id": "c2", "scope": "tab", "expires_at": at(4 * time.Hour)}),
		"when I turn it off":    line(map[string]any{"id": "c3", "scope": "tab"}),
		"an empty scope is tab": line(map[string]any{"id": "c4", "expires_at": at(time.Hour)}),
	} {
		t.Run("control "+name, func(t *testing.T) {
			if on, notices := arm(t, l); !on {
				t.Fatalf("the app's own choice did not arm: %v", notices)
			}
		})
	}
}
