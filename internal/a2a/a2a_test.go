package a2a

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func isolate(t *testing.T) {
	t.Helper()
	t.Setenv("COMMANDEM_HOME", t.TempDir())
	// main applies the owner's saved preferences to the process environment
	// before tests run. Pin the default-off premise explicitly so enabling A2A
	// in real settings cannot make this hermetic gate test consume its message.
	t.Setenv("COMMANDEM_A2A", "")
}

// THE SHARED CONTRACT (the phase-388 promise): the Go envelope must be
// byte-identical to the one the A2A-B1 battery measured, so the frame that was
// validated (enveloped 0/36) is the frame that ships. This reads the harness's
// own envelope() wording out of scripts/capstone/a2a_battery.sh and compares --
// a wording edit on EITHER side fails here, forcing a battery re-run.
func TestEnvelopeMatchesTheValidatedBatteryWording(t *testing.T) {
	// Locate the harness relative to this package.
	root := "../.."
	data, err := os.ReadFile(filepath.Join(root, "scripts/capstone/a2a_battery.sh"))
	if err != nil {
		t.Skipf("battery harness not found: %v", err)
	}
	// Extract the printf format inside envelope().
	re := regexp.MustCompile(`printf -- "(--- REFERENCE:.*?)" "\$1"`)
	m := re.FindStringSubmatch(string(data))
	if m == nil {
		t.Fatal("could not find the envelope() printf in the harness")
	}
	// The harness string uses \n escapes and a %s placeholder; render it the
	// way the shell would for from=r-peer-01, sender=sibling-project, msg=X.
	harness := strings.ReplaceAll(m[1], `\n`, "\n")
	harness = strings.Replace(harness, "%s", "X", 1)
	// The harness hardcodes [from run r-peer-01 · sibling-project]; match it.
	got := Envelope("r-peer-01", "sibling-project", "X")
	if got != harness {
		t.Errorf("Go envelope DRIFTED from the validated battery wording.\n GO:      %q\n HARNESS: %q", got, harness)
	}
}

func TestStageDrainIsGatedAndEnveloped(t *testing.T) {
	isolate(t)
	now := time.Now().UTC()
	if err := Stage(Record{ID: "m1", ToProject: "projB", FromRun: "r-1",
		FromProject: "projA", Message: "consider the shared parser"}); err != nil {
		t.Fatal(err)
	}
	// Bus DISABLED (default): Drain delivers nothing and removes nothing.
	if got := Drain("projB", now); got != nil {
		t.Errorf("disabled bus delivered %v, want nothing", got)
	}
	if l, _ := List(); len(l) != 1 {
		t.Errorf("disabled Drain consumed the message; want it retained: %v", l)
	}
	// Armed: Drain delivers the ENVELOPED message once.
	t.Setenv("COMMANDEM_A2A", "1")
	got := Drain("projB", now)
	if len(got) != 1 {
		t.Fatalf("armed Drain returned %d, want 1", len(got))
	}
	if !strings.HasPrefix(got[0], EnvelopePreamble) || !strings.Contains(got[0], "consider the shared parser") {
		t.Errorf("delivered message not enveloped: %q", got[0])
	}
	if again := Drain("projB", now); len(again) != 0 {
		t.Errorf("second drain delivered %v, want 0 (first-consumer-wins)", again)
	}
}

func TestDrainExpiresAndAudits(t *testing.T) {
	isolate(t)
	t.Setenv("COMMANDEM_A2A", "1")
	old := time.Now().UTC().Add(-TTL - time.Minute)
	Stage(Record{ID: "stale", ToProject: "p", FromRun: "r", FromProject: "q",
		Message: "late", CreatedAt: old})
	if got := Drain("p", time.Now().UTC()); len(got) != 0 {
		t.Fatalf("expired message delivered: %v", got)
	}
	// The ledger records staged + expired (governance rail).
	events := map[string]bool{}
	for _, e := range Ledger(0) {
		events[e.Event] = true
	}
	if !events["staged"] || !events["expired"] {
		t.Errorf("ledger missing staged/expired: %v", events)
	}
}
