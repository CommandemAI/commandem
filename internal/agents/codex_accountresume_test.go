package agents

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentaccount"
	"github.com/CommandemAI/commandem/internal/support"
)

func TestCodexAccountCarryModes(t *testing.T) {
	for _, tc := range []struct {
		name, mode string
		limit      int
		copy, seed bool
	}{
		{"carry", support.CarryOverModeCarry, 8, true, false},
		{"carry above limit", support.CarryOverModeCarry, 1, false, true},
		{"full", support.CarryOverModeFull, 1, true, false},
		{"digest", support.CarryOverModeDigest, 8, false, true},
		{"never", support.CarryOverModeNever, 8, false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			t.Setenv("HOME", root)
			t.Setenv("CODEX_HOME", "")
			t.Setenv("COMMANDEM_HOME", filepath.Join(root, "support"))
			t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(root, "support"))
			work := t.TempDir()
			oldHome := filepath.Join(root, ".codex")
			target, err := agentaccount.Add("codex", "next")
			if err != nil {
				t.Fatal(err)
			}
			if err := support.SavePreferences(support.Preferences{CarryOverMode: tc.mode, CarryOverLimit: tc.limit}); err != nil {
				t.Fatal(err)
			}
			path := writeProviderOwnershipFixture(t, "codex", oldHome, work, acctSessID, false)
			meta, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			turns := `{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"carry canary"}]}}` + "\n" +
				`{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"completed control"}]}}` + "\n"
			original := string(meta) + turns
			if err := os.WriteFile(path, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
			opts := &ChatOpts{WorkingDir: work, AgentHome: target.Home, Account: target.Name, ResumeID: acctSessID}
			plan := planProviderAccountResume("codex", opts)
			got, err := os.ReadFile(filepath.Join(target.Home, "sessions", filepath.Base(path)))
			if tc.copy {
				if err != nil || string(got) != original || opts.ResumeID != acctSessID || !strings.Contains(plan.Notice, "Continued from your") {
					t.Errorf("full carry did not preserve the live thread: resume=%q plan=%+v read=%v", opts.ResumeID, plan, err)
				}
			} else if !os.IsNotExist(err) || opts.ResumeID != "" {
				t.Errorf("fresh modes must leave the target rollout absent: resume=%q read=%v", opts.ResumeID, err)
			}
			if !plan.Handled || (strings.Contains(plan.Seed, "carry canary") != tc.seed) {
				t.Errorf("unexpected carry plan: %+v", plan)
			}
			if source, err := os.ReadFile(path); err != nil || string(source) != original {
				t.Fatalf("source rollout changed: %v", err)
			}
		})
	}
}

func TestCodexAccountCarryRefusesDivergentDestination(t *testing.T) {
	work, oldHome, targetHome, profiles := acctFixture(t)
	source := writeProviderOwnershipFixture(t, "codex", oldHome, work, acctSessID, false)
	target := writeProviderOwnershipFixture(t, "codex", targetHome, work, acctSessID, false)
	in, err := os.ReadFile(source)
	if err != nil {
		t.Fatal(err)
	}
	different := append(in, []byte("{\"type\":\"different\"}\n")...)
	if err := os.WriteFile(target, different, 0600); err != nil {
		t.Fatal(err)
	}
	opts := &ChatOpts{WorkingDir: work, AgentHome: targetHome, Account: "new", ResumeID: acctSessID}
	plan := planCodexAccountResume(opts, profiles, defaultCarry, "old")
	if !plan.Handled || plan.Category != CarryChoiceCategory || opts.ResumeID != "" ||
		!strings.Contains(plan.Notice, "different copy") {
		t.Fatalf("divergent destination was not refused: resume=%q plan=%+v", opts.ResumeID, plan)
	}
	if got, err := os.ReadFile(target); err != nil || string(got) != string(different) {
		t.Fatalf("destination changed: %v", err)
	}
}
