package snapshot

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/instructions"
	"github.com/CommandemAI/commandem/internal/project"
)

// Only unaccepted alert events raise the project's count; quiet events and
// other projects do not.
func TestMergeInstructionAlertsCountsOnlyUnacceptedAlerts(t *testing.T) {
	root := t.TempDir()
	t.Setenv("HOME", root)
	t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support"))
	p := instructions.DefaultPaths()
	if err := os.MkdirAll(filepath.Dir(p.Changes), 0o700); err != nil {
		t.Fatal(err)
	}
	var lines []byte
	for _, e := range []instructions.Event{
		{ID: "1", Project: "a", Alert: true, TS: time.Now()},
		{ID: "2", Project: "a", Alert: true, TS: time.Now()},
		{ID: "3", Project: "a", Alert: false, TS: time.Now()},
		{ID: "4", Project: "b", Alert: true, TS: time.Now()},
	} {
		b, _ := json.Marshal(e)
		lines = append(lines, append(b, '\n')...)
	}
	if err := os.WriteFile(p.Changes, lines, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := instructions.Accept(p, "2", true); err != nil {
		t.Fatal(err)
	}
	ps := []project.Project{{Name: "a"}, {Name: "b"}, {Name: "c"}}
	mergeInstructionAlerts(ps)
	if ps[0].InstructionAlerts != 1 || ps[1].InstructionAlerts != 1 || ps[2].InstructionAlerts != 0 {
		t.Fatalf("counts a=%d b=%d c=%d", ps[0].InstructionAlerts, ps[1].InstructionAlerts, ps[2].InstructionAlerts)
	}
}
