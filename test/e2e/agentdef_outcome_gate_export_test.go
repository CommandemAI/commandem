package e2e

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/gatecontract"
)

const outcomeDraftGoal = "private exact source goal: owner reviews the deliberate fixture"
const outcomeDraftPath = ".commandem/gates/private-exact-draft.json"

func outcomeDraftFixture(t *testing.T, template string) (*cli, string, string) {
	t.Helper()
	c, dir := propertyDisclosureProject(t)
	out, se, code := propertyDisclosureRun(c, nil, "agents", "property-project", "--create", "Draft Bot", "--template", template, "--encoding", "json", "--json")
	if code != 0 {
		t.Fatal("INVALID_OUTCOME_DRAFT_FIXTURE", code, out, se)
	}
	path := filepath.Join(dir, ".commandem", "agents", "draft-bot.json")
	if template == "deep-researcher" {
		raw, err := os.ReadFile(path)
		var def map[string]any
		if err != nil || json.Unmarshal(raw, &def) != nil {
			t.Fatal("INVALID_DRAFT_SOURCE", err)
		}
		def["properties"].(map[string]any)["outcome"] = map[string]any{"goal": outcomeDraftGoal, "gate": outcomeDraftPath}
		raw, _ = json.MarshalIndent(def, "", "  ")
		if err := os.WriteFile(path, raw, 0600); err != nil {
			t.Fatal(err)
		}
	}
	return c, dir, path
}

func actualOutcomeDraft(t *testing.T, out string) gatecontract.GateContract {
	t.Helper()
	var env struct {
		Outcome struct {
			Slug     string          `json:"slug"`
			Project  string          `json:"project"`
			Path     string          `json:"path"`
			Status   string          `json:"status"`
			Draft    json.RawMessage `json:"draft"`
			NextStep string          `json:"next_step"`
		} `json:"outcome_gate"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil || env.Outcome.Slug != "draft-bot" || env.Outcome.Project != "property-project" || env.Outcome.Path != outcomeDraftPath || env.Outcome.Status != "unreviewed_draft_not_written" || env.Outcome.NextStep == "" {
		t.Fatal("INVALID_OUTCOME_DRAFT_ENVELOPE", err, out)
	}
	contract, err := gatecontract.DecodeContract(env.Outcome.Draft)
	if err != nil || len(gatecontract.ValidateContract(contract)) != 0 {
		t.Fatal("actual rendered draft is not a structural gate contract", err, string(env.Outcome.Draft))
	}
	if contract.Provenance.Reviewed || contract.Provenance.Source != gatecontract.ProvenanceModelSuggested || contract.Preflight != nil || contract.Goal != outcomeDraftGoal || contract.ID != "draft-bot" || contract.Project != "property-project" {
		t.Fatalf("UNSAFE_OR_WRONG_SOURCE_DRAFT provenance=%+v goal=%q id=%q project=%q", contract.Provenance, contract.Goal, contract.ID, contract.Project)
	}
	if len(contract.Claims) != 1 || len(contract.Claims[0].Checks) != 1 || contract.Claims[0].Checks[0].Kind != gatecontract.CheckManualReview || len(contract.Limitations) == 0 {
		t.Fatal("draft was certified as curated scripts or lacks its limitation", contract)
	}
	t.Logf("actual public draft: id=%s project=%s exact_goal=%q manual_only=true reviewed=false path=%s", contract.ID, contract.Project, contract.Goal, env.Outcome.Path)
	return contract
}

func TestAgentOutcomeGateExportCLI(t *testing.T) {
	t.Parallel()
	t.Run("actual-current-definition-draft", func(t *testing.T) {
		c, dir, _ := outcomeDraftFixture(t, "deep-researcher")
		before := propertyDisclosureTree(t, dir)
		out, se, code := propertyDisclosureRun(c, nil, "agents", "property-project", "--export", "draft-bot", "--to", "outcome-gate", "--json")
		if code != 0 {
			t.Errorf("OUTCOME_DRAFT_UNAVAILABLE actual_public_exit=%d stdout=%s stderr=%s", code, out, se)
			return
		}
		actualOutcomeDraft(t, out)
		if !reflect.DeepEqual(before, propertyDisclosureTree(t, dir)) {
			t.Fatal("stdout export changed private project")
		}
	})
	t.Run("empty-export-mixed-writer-refusal", func(t *testing.T) {
		c, dir, _ := outcomeDraftFixture(t, "blank")
		before := propertyDisclosureTree(t, dir)
		out, se, code := propertyDisclosureRun(c, nil, "agents", "property-project", "--export=", "--to", "outcome-gate", "--compile", "draft-bot", "--engine", "codex", "--apply", "--json")
		after := propertyDisclosureTree(t, dir)
		if code == 0 || !reflect.DeepEqual(before, after) {
			_, artifactErr := os.Stat(filepath.Join(dir, ".codex", "agents", "draft-bot.toml"))
			t.Errorf("OUTCOME_DRAFT_MISROUTED_TO_WRITER actual_exit=%d artifact_exists=%t changed_tree=%t stdout=%s stderr=%s", code, artifactErr == nil, !reflect.DeepEqual(before, after), out, se)
		}
	})
	t.Run("legacy-rename-destination-healthy", func(t *testing.T) {
		c, dir, source := outcomeDraftFixture(t, "blank")
		before, err := os.ReadFile(source)
		if err != nil {
			t.Fatal(err)
		}
		out, se, code := propertyDisclosureRun(c, nil, "agents", "property-project", "--rename", "draft-bot", "--to", "outcome-gate")
		if code != 0 {
			t.Fatal("ordinary no-export rename was stolen by export target", code, out, se)
		}
		// Fix round 1 (Mission m-ad137ec2, finding 4): rename now moves a
		// definition-backed agent's definition together with its compiled
		// files instead of orphaning it, so the old source is gone and the
		// definition lives under the new slug.
		if _, err := os.Stat(source); err == nil {
			t.Fatal("rename left the definition at the old slug")
		}
		if _, err := os.Stat(strings.TrimSuffix(source, filepath.Base(source)) + "outcome-gate" + filepath.Ext(source)); err != nil {
			t.Fatal("rename did not move the definition to the new slug", err)
		}
		_ = before
		engine, err := os.ReadFile(filepath.Join(dir, ".claude", "agents", "outcome-gate.md"))
		if err != nil || !strings.Contains(string(engine), "name: outcome-gate") {
			t.Fatal("legacy rename destination not delivered", err)
		}
	})
	t.Run("blank-refuses-without-effect", func(t *testing.T) {
		c, dir, _ := outcomeDraftFixture(t, "blank")
		before := propertyDisclosureTree(t, dir)
		out, se, code := propertyDisclosureRun(c, nil, "agents", "property-project", "--export", "draft-bot", "--to", "outcome-gate", "--json")
		if code == 0 || out != "" || !reflect.DeepEqual(before, propertyDisclosureTree(t, dir)) {
			t.Fatal("Blank outcome export invented a gate/effect", code, out, se)
		}
	})
}

func rewriteOutcomeDraftSource(t *testing.T, path string, change func(map[string]any)) {
	t.Helper()
	raw, err := os.ReadFile(path)
	var d map[string]any
	if err != nil || json.Unmarshal(raw, &d) != nil {
		t.Fatal("INVALID_PRIVATE_SOURCE", err)
	}
	change(d)
	raw, _ = json.MarshalIndent(d, "", "  ")
	if err = os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
}

func TestAgentOutcomeGateExportAdmission(t *testing.T) {
	t.Parallel()
	for _, flags := range [][]string{{"--deploy=false"}, {"--execute=false"}, {"--apply=false"}, {"--force=false"}, {"--yaml=false"}, {"--output="}, {"--compile=draft-bot", "--apply"}, {"--create=New", "--template=blank"}, {"--import=private-do-not-read"}, {"--convert=draft-bot"}, {"--rename=draft-bot"}, {"--templates=false"}} {
		t.Run(strings.Join(flags, "_"), func(t *testing.T) {
			c, dir, _ := outcomeDraftFixture(t, "deep-researcher")
			before := propertyDisclosureTree(t, dir)
			args := append([]string{"agents", "property-project", "--export=draft-bot", "--to=outcome-gate", "--json"}, flags...)
			out, se, code := propertyDisclosureRun(c, nil, args...)
			if code != 2 || out != "" || !strings.Contains(se, "does not support --") || !reflect.DeepEqual(before, propertyDisclosureTree(t, dir)) {
				t.Fatal("mixed mode escaped read-only admission", code, out, se)
			}
		})
	}
	for _, args := range [][]string{{"agents", "--export=draft-bot", "--to=outcome-gate", "--json"}, {"agents", "property-project", "another", "--export=draft-bot", "--to=outcome-gate", "--json"}, {"agents", "property-project", "--export=", "--to=outcome-gate", "--json"}} {
		t.Run(fmt.Sprintf("arity-%d-%s", len(args), args[len(args)-2]), func(t *testing.T) {
			c, dir, _ := outcomeDraftFixture(t, "blank")
			before := propertyDisclosureTree(t, dir)
			out, se, code := propertyDisclosureRun(c, nil, args...)
			if code != 2 || out != "" || !strings.Contains(se, "exactly one project") || !reflect.DeepEqual(before, propertyDisclosureTree(t, dir)) {
				t.Fatal("invalid selection not refused", code, out, se)
			}
		})
	}
}

func TestAgentOutcomeGateExportFutureSourceAndCompile(t *testing.T) {
	t.Parallel()
	c, dir, path := outcomeDraftFixture(t, "deep-researcher")
	rewriteOutcomeDraftSource(t, path, func(d map[string]any) { d["version"] = 2; d["future_field"] = map[string]any{"keep": true} })
	before := propertyDisclosureTree(t, dir)
	out, se, code := propertyDisclosureRun(c, nil, "agents", "property-project", "--export=draft-bot", "--to=outcome-gate", "--json")
	if code == 0 || out != "" || !strings.Contains(se, "exceeds supported version") {
		t.Fatal("future policy transformed", code, out, se)
	}
	out, se, code = propertyDisclosureRun(c, nil, "agents", "property-project", "--compile=draft-bot", "--engine=claude", "--json")
	if code != 0 || !strings.Contains(out, "draft-bot") || !reflect.DeepEqual(before, propertyDisclosureTree(t, dir)) {
		t.Fatal("old tolerant compiler changed", code, out, se)
	}
}

func TestAgentOutcomeGateExportDeclaredResources(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"current", "future", "fifo", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			c, dir, _ := outcomeDraftFixture(t, "deep-researcher")
			path := filepath.Join(dir, outcomeDraftPath)
			if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
				t.Fatal(err)
			}
			switch kind {
			case "current":
				d := agentdef.New("Existing Owner Gate")
				d.Properties.Outcome = &agentdef.Outcome{Goal: "unrelated existing owner gate"}
				raw, _, err := agentdef.RenderOutcomeGate(d, "property-project")
				if err != nil {
					t.Fatal(err)
				}
				if err = os.WriteFile(path, raw, 0600); err != nil {
					t.Fatal(err)
				}
			case "future":
				writeF(t, path, `{"schema_version":999,"future":"never interpret"}`)
			case "fifo":
				if out, err := exec.Command("mkfifo", path).CombinedOutput(); err != nil {
					t.Fatal("INVALID_FIFO", err, string(out))
				}
			case "symlink":
				target := filepath.Join(c.home, "private-untouched-gate-target")
				writeF(t, target, "untouched target")
				if err := os.Symlink(target, path); err != nil {
					t.Fatal(err)
				}
			}
			before := propertyDisclosureTree(t, dir)
			out, se, code := propertyDisclosureRun(c, nil, "agents", "property-project", "--export=draft-bot", "--to=outcome-gate", "--json")
			if code != 0 {
				t.Fatal("read-only export probed declared gate", code, out, se)
			}
			actualOutcomeDraft(t, out)
			if !reflect.DeepEqual(before, propertyDisclosureTree(t, dir)) {
				t.Fatal("declared resource mutated")
			}
			if kind == "symlink" {
				raw, err := os.ReadFile(filepath.Join(c.home, "private-untouched-gate-target"))
				if err != nil || string(raw) != "untouched target" {
					t.Fatal("target changed", err)
				}
			}
		})
	}
}

func TestAgentOutcomeGateExportHumanPathAndStructuralValidation(t *testing.T) {
	t.Parallel()
	c, dir, path := outcomeDraftFixture(t, "deep-researcher")
	weird := ".commandem/gates/a\nreviewed=true\t\x1b.json"
	rewriteOutcomeDraftSource(t, path, func(d map[string]any) { d["properties"].(map[string]any)["outcome"].(map[string]any)["gate"] = weird })
	before := propertyDisclosureTree(t, dir)
	out, se, code := propertyDisclosureRun(c, nil, "agents", "property-project", "--export=draft-bot", "--to=outcome-gate")
	if code != 0 || strings.Contains(out, weird) || !strings.Contains(out, fmt.Sprintf("%q", weird)) || strings.Count(out, "\n") != 3 || !strings.Contains(out, "unreviewed draft, not written") {
		t.Fatal("human declaration forged status", code, out, se)
	}
	out, se, code = propertyDisclosureRun(c, nil, "agents", "property-project", "--export=draft-bot", "--to=outcome-gate", "--json")
	var env struct {
		Outcome struct {
			Path  string          `json:"path"`
			Draft json.RawMessage `json:"draft"`
		} `json:"outcome_gate"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &env) != nil || env.Outcome.Path != weird || !reflect.DeepEqual(before, propertyDisclosureTree(t, dir)) {
		t.Fatal("structured path/effects", code, out, se)
	}
	// Explicit TEST-ONLY copy: export itself wrote no file. This CLI checks
	// structure, not review approval, controls, preflight or readiness.
	copied := filepath.Join(dir, ".commandem/gates/test-only-copy.json")
	if err := os.MkdirAll(filepath.Dir(copied), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(copied, env.Outcome.Draft, 0600); err != nil {
		t.Fatal(err)
	}
	out, se, code = propertyDisclosureRun(c, nil, "gate", "validate", "property-project", "--file", ".commandem/gates/test-only-copy.json", "--json")
	var checked struct {
		Written   bool   `json:"written"`
		Readiness string `json:"readiness"`
	}
	if code != 0 || json.Unmarshal([]byte(out), &checked) != nil || checked.Written || checked.Readiness != "needs_review" {
		t.Fatal("test-only copied structure rejected", code, out, se)
	}
	t.Log("test-only manual copy passed actual gate validate; no readiness/approval inference")
}

func TestAgentOutcomeGateExportInvalidSelection(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"missing-source", "missing-project", "invalid-declared-path"} {
		t.Run(kind, func(t *testing.T) {
			c, dir, path := outcomeDraftFixture(t, "deep-researcher")
			name, project := "draft-bot", "property-project"
			switch kind {
			case "missing-source":
				name = "not-a-stored-agent"
			case "missing-project":
				project = "not-a-registered-project"
			case "invalid-declared-path":
				rewriteOutcomeDraftSource(t, path, func(d map[string]any) {
					d["properties"].(map[string]any)["outcome"].(map[string]any)["gate"] = "../escape.json"
				})
			}
			before := propertyDisclosureTree(t, dir)
			out, se, code := propertyDisclosureRun(c, nil, "agents", project, "--export", name, "--to=outcome-gate", "--json")
			if code == 0 || out != "" || se == "" || !reflect.DeepEqual(before, propertyDisclosureTree(t, dir)) {
				t.Fatal("invalid input emitted draft or changed artifacts", code, out, se)
			}
		})
	}
}
