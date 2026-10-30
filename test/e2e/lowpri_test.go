package e2e

import (
	"fmt"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/lowpri"
)

// The batch-verb self-demotion (internal/lowpri; the 2026-08-14 saturation
// wedge: a default-priority health sweep pegged 16 cores and starved the
// GUI). A multi-project batch verb must disclose the demotion on stderr;
// COMMANDEM_NO_DEMOTE=1 must silence it. Subprocess-isolated here because
// an unprivileged process cannot lower its nice back -- the demotion must
// never run inside the test binary itself.
func TestBatchVerbsSelfDemote(t *testing.T) {
	inheritedNice := lowpri.DemotedForTesting()
	c := newCLI(t)
	c.gitRepo("lowpri-a")
	c.gitRepo("lowpri-b")

	// brief (dry-run, multi-project) crosses the demotion threshold.
	_, errb, code := c.run("brief")
	if code != 0 {
		t.Fatalf("brief exited %d\nstderr: %s", code, errb)
	}
	if outcome, err := batchPriorityOutcome(errb, runtime.GOOS, inheritedNice); err != nil {
		t.Errorf("multi-project brief priority: %v\nstderr: %s", err, errb)
	} else {
		t.Logf("batch priority outcome: %s", outcome)
	}

	_, errb, code = c.runEnv([]string{"COMMANDEM_NO_DEMOTE=1"}, "brief")
	if code != 0 {
		t.Fatalf("brief (no-demote) exited %d\nstderr: %s", code, errb)
	}
	if strings.Contains(errb, "background priority") {
		t.Errorf("COMMANDEM_NO_DEMOTE=1 did not suppress the demotion:\n%s", errb)
	}
}

func batchPriorityOutcome(stderr, goos string, inheritedNice int) (string, error) {
	success := strings.Count(stderr, "runs at background priority")
	refused := strings.Count(stderr, "background priority request refused:")
	if success == 1 && refused == 0 {
		return "demoted", nil
	}
	if success != 0 || refused != 1 {
		return "", fmt.Errorf("not demoted: expected exactly one success or refused-environment disclosure")
	}
	// A refusal is not proof of background scheduling. Require a real errno
	// and an already-background inherited priority, matching the readback.
	field := "nice"
	if goos == "windows" {
		field = "priority_class"
	}
	match := regexp.MustCompile(`background priority request refused: errno=([0-9]+) .*; current_` + field + `=(-?[0-9]+) `).FindStringSubmatch(stderr)
	if match == nil {
		return "", fmt.Errorf("demotion refused by environment, but errno/current priority are unknown")
	}
	errno, errnoErr := strconv.Atoi(match[1])
	current, currentErr := strconv.Atoi(match[2])
	if errnoErr != nil || currentErr != nil {
		return "", fmt.Errorf("demotion refused by environment, but errno/current priority cannot be parsed")
	}
	background := current >= 19 && current == inheritedNice
	if goos == "windows" {
		background = current == 0x40 && inheritedNice == 19
	} // IDLE_PRIORITY_CLASS, not a Unix nice value.
	if errno == 0 || !background {
		return "", fmt.Errorf("demotion refused by environment: errno=%d current_%s=%d does not prove inherited background priority", errno, field, current)
	}
	return fmt.Sprintf("demotion refused by environment; inherited background priority retained (errno=%d current_%s=%d)", errno, field, current), nil
}

func TestBatchPriorityDisclosureClassification(t *testing.T) {
	for _, tc := range []struct {
		name, stderr, goos string
		inherited          int
		ok                 bool
	}{
		{"success", "commandem: brief runs at background priority\n", "darwin", 15, true},
		{"refused-background", "commandem: brief background priority request refused: errno=13 (\"permission denied\"); current_nice=20 (opts out)\n", "darwin", 20, true},
		{"refused-foreground", "commandem: brief background priority request refused: errno=13 (\"permission denied\"); current_nice=0 (opts out)\n", "darwin", 0, false},
		{"missing", "", "darwin", 20, false},
		{"unknown", "commandem: brief background priority request refused: errno=13 (\"permission denied\"); current_nice=unknown (query failed)\n", "darwin", 20, false},
		{"mismatched", "commandem: brief background priority request refused: errno=13 (\"permission denied\"); current_nice=20 (opts out)\n", "darwin", 15, false},
		{"zero-errno", "commandem: brief background priority request refused: errno=0 (\"no error\"); current_nice=20 (opts out)\n", "darwin", 20, false},
		{"overflow", "commandem: brief background priority request refused: errno=999999999999999999999999999 (\"error\"); current_nice=20 (opts out)\n", "darwin", 20, false},
		{"contradictory", "commandem: brief runs at background priority\ncommandem: brief background priority request refused: errno=13 (\"denied\"); current_nice=20 (opts out)\n", "darwin", 20, false},
		{"duplicate", "commandem: brief runs at background priority\ncommandem: brief runs at background priority\n", "darwin", 15, false},
		{"windows-class", "commandem: brief background priority request refused: errno=5 (\"access denied\"); current_priority_class=64 (opts out)\n", "windows", 19, true},
		{"windows-wrong-class", "commandem: brief background priority request refused: errno=5 (\"access denied\"); current_priority_class=32 (opts out)\n", "windows", 19, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, err := batchPriorityOutcome(tc.stderr, tc.goos, tc.inherited)
			if (err == nil) != tc.ok {
				t.Fatalf("classification err=%v want accepted=%t", err, tc.ok)
			}
		})
	}
}
