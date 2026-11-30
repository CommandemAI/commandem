package health

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/registry"
)

func notesManifest(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, registry.ManifestName), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestCheckRoadmapNotes(t *testing.T) {
	if r := checkRoadmapNotes(t.TempDir()); r.Status != StatusSkip {
		t.Fatalf("no roadmap must skip: %+v", r)
	}

	cases := []struct {
		name, body, want string // want "" means the check must pass
	}{
		{"open claim on done task",
			"name = \"p\"\n\n[[mission]]\ntitle = \"M\"\nstatus = \"now\"\nnote = \"The verifier wiring is still open. Other work continues.\"\n\n[[mission.task]]\ntitle = \"Verifier wiring\"\ndone = true\n\n[[mission.task]]\ntitle = \"Second thing\"\n",
			"note calls task 1 open"},
		{"open claim by task number",
			"name = \"p\"\n\n[[mission]]\ntitle = \"M\"\nstatus = \"now\"\nnote = \"Task 2 is pending.\"\n\n[[mission.task]]\ntitle = \"a\"\n\n[[mission.task]]\ntitle = \"b\"\ndone = true\n",
			"note calls task 2 open"},
		{"all tasks done, mission not",
			"name = \"p\"\n\n[[mission]]\ntitle = \"M\"\nstatus = \"now\"\n\n[[mission.task]]\ntitle = \"a\"\ndone = true\n\n[[mission.task]]\ntitle = \"b\"\nstate = \"skip\"\n",
			"every task is done but the Mission is now"},
		{"stale date",
			"name = \"p\"\n\n[[mission]]\ntitle = \"M\"\nstatus = \"now\"\nnote = \"Status as of 2026-10-01.\"\n\n[[mission.task]]\ntitle = \"a\"\nasked = \"2026-11-20T10:00:00Z\"\n",
			"note cites 2026-10-01"},
		// Must NOT fire.
		{"consistent mission",
			"name = \"p\"\n\n[[mission]]\ntitle = \"M\"\nstatus = \"now\"\nnote = \"Verifier wiring was open until 2026-11-20, now done. Second thing is pending. Updated 2026-11-22.\"\n\n[[mission.task]]\ntitle = \"Verifier wiring\"\ndone = true\nasked = \"2026-11-21T10:00:00Z\"\n\n[[mission.task]]\ntitle = \"Second thing\"\n",
			""},
		{"done mission with all tasks done",
			"name = \"p\"\n\n[[mission]]\ntitle = \"M\"\nstatus = \"done\"\nnote = \"Shipped 2026-09-01.\"\n\n[[mission.task]]\ntitle = \"a\"\ndone = true\nasked = \"2026-11-20T10:00:00Z\"\n",
			""},
		{"later mission with no tasks and open words",
			"name = \"p\"\n\n[[mission]]\ntitle = \"M\"\nstatus = \"later\"\nnote = \"Everything is open here.\"\n",
			""},
	}
	for _, c := range cases {
		r := checkRoadmapNotes(notesManifest(t, c.body))
		if c.want == "" {
			if r.Status != StatusPass {
				t.Errorf("%s: want pass, got %+v", c.name, r)
			}
			continue
		}
		if r.Status != StatusFail || !strings.Contains(r.Message, c.want) {
			t.Errorf("%s: want fail containing %q, got %+v", c.name, c.want, r)
		}
	}
}
