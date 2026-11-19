package main

import (
	"bytes"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agents"
)

func storedPlanDiscardFixture(t *testing.T) string {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	_, _, log := approveFixture(t)
	s, err := agents.LoadStore()
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Set(&agents.State{Project: "role-fixture", Agent: "claude", Task: "Compare existing options without changing files", Plan: "# Read-only answer\n\nNo implementation is requested.", Phase: agents.Planned, Model: "sonnet", Effort: "low", CreatedAt: time.Now().UTC()}); err != nil {
		t.Fatal(err)
	}
	return log
}

func discardPreviewRevision(t *testing.T) string {
	t.Helper()
	before, err := os.ReadFile(agents.StorePath())
	if err != nil {
		t.Fatal(err)
	}
	code, out, diagnostic := roleVerb(t, "approve", "--discard", "--json", "role-fixture")
	after, err := os.ReadFile(agents.StorePath())
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(before, after) {
		t.Fatal("read-only preview changed agent state")
	}
	if code != 0 {
		t.Fatalf("discard preview unavailable: exit=%d stdout=%q stderr=%q", code, out, diagnostic)
	}
	var reply struct {
		Plan struct {
			Revision string `json:"revision"`
			Plan     string `json:"plan"`
			Project  string `json:"project"`
		} `json:"plan"`
	}
	if err := json.Unmarshal([]byte(out), &reply); err != nil {
		t.Fatalf("invalid named plan preview: %v (%q)", err, out)
	}
	if len(reply.Plan.Revision) != 71 || !strings.HasPrefix(reply.Plan.Revision, "sha256:") || reply.Plan.Plan == "" || reply.Plan.Project != "role-fixture" {
		t.Fatalf("preview lost reviewed plan or revision: %#v", reply)
	}
	return reply.Plan.Revision
}

func TestStoredPlanDiscardPreviewAndExpectedRevision(t *testing.T) {
	log := storedPlanDiscardFixture(t)
	revision := discardPreviewRevision(t)
	code, out, diagnostic := roleVerb(t, "approve", "--discard", "--yes", "--expect-plan", revision, "role-fixture")
	if code != 0 || !strings.Contains(out, "Discarded") {
		t.Fatalf("discard failed: exit=%d stdout=%q stderr=%q", code, out, diagnostic)
	}
	s, err := agents.LoadStoreReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	st := s.Get("role-fixture")
	if st == nil || st.Phase != agents.Phase("dismissed") || !strings.Contains(st.Plan, "Read-only answer") {
		t.Fatalf("discard must retain the plan as dismissed: %#v", st)
	}
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Fatalf("discard reached the provider: %v", err)
	}
	code, _, _ = roleVerb(t, "approve", "--discard", "--yes", "--expect-plan", revision, "role-fixture")
	if code == 0 {
		t.Fatal("stale second discard silently succeeded")
	}
}

func TestStoredPlanDiscardRefusalsKeepStateAndProviderUntouched(t *testing.T) {
	for _, name := range []string{"stale", "no-confirmation", "no-revision", "agent", "plugin", "conflicting-run"} {
		t.Run(name, func(t *testing.T) {
			log := storedPlanDiscardFixture(t)
			before, err := os.ReadFile(agents.StorePath())
			if err != nil {
				t.Fatal(err)
			}
			args := []string{"approve", "--discard", "--yes", "--expect-plan", strings.Repeat("0", 64), "role-fixture"}
			expected := "plan revision changed"
			switch name {
			case "no-confirmation":
				args = []string{"approve", "--discard", "role-fixture"}
				expected = "requires confirmation"
			case "no-revision":
				args = []string{"approve", "--discard", "--yes", "role-fixture"}
				expected = "--expect-plan"
			case "agent":
				t.Setenv("COMMANDEM_AGENT_RUN", "1")
				expected = "unattended"
			case "plugin":
				t.Setenv("COMMANDEM_PLUGIN", "1")
				expected = "plugin"
			case "conflicting-run":
				args = []string{"approve", "--discard", "--run", "absent", "role-fixture"}
				expected = "cannot combine"
			}
			code, out, diagnostic := roleVerb(t, args...)
			after, err := os.ReadFile(agents.StorePath())
			if err != nil {
				t.Fatal(err)
			}
			if code == 0 || out != "" || !strings.Contains(diagnostic, expected) || !bytes.Equal(before, after) {
				t.Fatalf("%s refusal missing or mutated state: exit=%d stdout=%q stderr=%q same=%v", name, code, out, diagnostic, bytes.Equal(before, after))
			}
			if _, err := os.Stat(log); !os.IsNotExist(err) {
				t.Fatalf("refusal reached provider: %v", err)
			}
		})
	}
}

func TestStoredPlanApprovalRefusesARevisionDifferentFromTheViewedBody(t *testing.T) {
	log := storedPlanDiscardFixture(t)
	revision := discardPreviewRevision(t)
	s, err := agents.LoadStoreReadOnly()
	if err != nil {
		t.Fatal(err)
	}
	newer := s.Get("role-fixture")
	newer.Plan = "A replacement that the owner has not reviewed"
	if err := s.Set(newer); err != nil {
		t.Fatal(err)
	}
	before, err := os.ReadFile(agents.StorePath())
	if err != nil {
		t.Fatal(err)
	}
	code, out, diagnostic := roleVerb(t, "approve", "--in-place", "--expect-plan", revision, "role-fixture")
	after, err := os.ReadFile(agents.StorePath())
	if err != nil {
		t.Fatal(err)
	}
	if code == 0 || !strings.Contains(diagnostic, "revision") || strings.Contains(diagnostic, "requires --discard") || !bytes.Equal(before, after) {
		t.Fatalf("viewed-body refusal missing: exit=%d stdout=%q stderr=%q same=%v", code, out, diagnostic, bytes.Equal(before, after))
	}
	if _, err := os.Stat(log); !os.IsNotExist(err) {
		t.Fatalf("unreviewed replacement reached provider: %v", err)
	}
}
