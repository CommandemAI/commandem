package instructions_test

import (
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/brief"
	"github.com/CommandemAI/commandem/internal/instructions"
)

// The diff collapses the managed block by its markers; they must match brief's.
func TestManagedMarkersMatchBrief(t *testing.T) {
	d := instructions.ComputeDiff("a\n"+brief.StartMarker+"\nx\n"+brief.EndMarker+"\n",
		"a\nb\n"+brief.StartMarker+"\nx\n"+brief.EndMarker+"\n")
	if !d.ManagedSame || !strings.Contains(d.Text, "managed block unchanged") {
		t.Fatalf("brief markers not recognized: %+v", d)
	}
}
