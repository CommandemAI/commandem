package e2e

import (
	"encoding/json"
	"runtime"
	"strings"
	"testing"
)

// The accessibility-client enumeration folded into `commandem pressure` (the
// diagnostic born from the 2026-07/08 freeze campaign: an attached AX client
// was the measured dominant amplifier, and nobody could act on that without
// knowing WHO holds the grant).
//
// What these pin is the CONTRACT, not the machine's grant list -- the harness
// runs on whatever machine CI or a laptop provides, so the assertions are about
// shape and honesty, never about which apps happen to be installed.

func TestPressureReportsAccessibilityClients(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, errb, code := c.run("pressure")
	if code != 0 {
		t.Fatalf("pressure exited %d\nstdout: %s\nstderr: %s", code, out, errb)
	}
	if runtime.GOOS != "darwin" {
		// Clean no-op off macOS: the section must simply not appear.
		if strings.Contains(out, "Accessibility clients") {
			t.Errorf("non-darwin should not print an accessibility section:\n%s", out)
		}
		return
	}
	if !strings.Contains(out, "Accessibility clients") {
		t.Errorf("macOS pressure output missing the accessibility section:\n%s", out)
	}
}

// The honesty requirement, enforced as a test: the human-facing surface must
// never state that a listed app IS reading us. If someone later rewords this
// into an accusation, this fails.
func TestAccessibilitySectionNeverAccuses(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("accessibility grants are macOS-only")
	}
	c := newCLI(t)
	out, _, code := c.run("pressure")
	if code != 0 {
		t.Fatalf("pressure exited %d", code)
	}
	i := strings.Index(out, "Accessibility clients")
	if i < 0 {
		t.Skip("no accessibility section on this machine")
	}
	section := out[i:]
	// A skip is fine and self-explaining; a populated list must carry the caveat.
	if strings.Contains(section, "skipped (") {
		return
	}
	if strings.Contains(section, "none running") {
		return
	}
	if !strings.Contains(section, "not that it is doing so") {
		t.Errorf("populated list is missing the capability-not-activity caveat:\n%s", section)
	}
	for _, banned := range []string{"is taxing", "is reading this app", "is causing"} {
		if strings.Contains(section, banned) {
			t.Errorf("accusatory wording %q leaked into the surface:\n%s", banned, section)
		}
	}
}

func TestPressureJSONCarriesAccessibilityContract(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, errb, code := c.run("pressure", "--json")
	if code != 0 {
		t.Fatalf("pressure --json exited %d\nstderr: %s", code, errb)
	}
	var payload struct {
		Pressure map[string]any `json:"pressure"`
		AX       struct {
			Supported  bool   `json:"supported"`
			SkipReason string `json:"skip_reason"`
			Note       string `json:"note"`
			Granted    []struct {
				ID      string `json:"id"`
				Name    string `json:"name"`
				Running bool   `json:"running"`
			} `json:"granted"`
		} `json:"accessibility_clients"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil {
		t.Fatalf("pressure --json is not valid JSON: %v\n%s", err, out)
	}
	if payload.Pressure == nil {
		t.Error("the existing pressure key must stay -- the fold-in is additive")
	}
	if runtime.GOOS != "darwin" {
		if payload.AX.Supported || payload.AX.SkipReason == "" {
			t.Errorf("off macOS must be unsupported WITH a reason: %+v", payload.AX)
		}
		return
	}
	// Disclosed skip: empty is only acceptable alongside a reason.
	if len(payload.AX.Granted) == 0 && payload.AX.SkipReason == "" {
		t.Error("empty grant list with no skip_reason -- a silent empty is the bug this feature exists to fix")
	}
	// The caveat travels IN the payload so a JSON consumer cannot render the
	// list without it.
	if len(payload.AX.Granted) > 0 && payload.AX.Note == "" {
		t.Error("populated payload must carry the honesty note")
	}
	for _, g := range payload.AX.Granted {
		if g.ID == "" || g.Name == "" {
			t.Errorf("grant entry missing id/name: %+v", g)
		}
	}
}
