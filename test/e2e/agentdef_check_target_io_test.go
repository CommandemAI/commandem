package e2e

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// These target-I/O cases intentionally do not replay the existing definition
// load/compile failure controls. Every fixture first compiles all five targets.
type targetIOResult778 struct {
	OK    bool
	Drift []struct {
		Slug   string `json:"slug"`
		Target string `json:"target"`
		Path   string `json:"path"`
	}
	Errors []struct {
		Slug   string `json:"slug"`
		Stage  string `json:"stage"`
		Reason string `json:"reason"`
	}
}

func targetIODecode778(t *testing.T, out string) targetIOResult778 {
	t.Helper()
	ok, drift := checkTruthDecode778(t, out)
	var envelope struct {
		Check map[string]json.RawMessage `json:"check"`
	}
	if err := json.Unmarshal([]byte(out), &envelope); err != nil {
		t.Fatal("INVALID_TARGET_IO_JSON_778", err)
	}
	var result targetIOResult778
	result.OK, result.Drift = ok, drift
	raw, found := envelope.Check["inspection_errors"]
	if !found || json.Unmarshal(raw, &result.Errors) != nil || result.Errors == nil {
		t.Fatal("INVALID_TARGET_IO_JSON_778: missing nonnull inspection_errors array")
	}
	return result
}

func targetIOSeed778(t *testing.T, f checkTruthFixture778, kind string) {
	t.Helper()
	checkTruthSeedHealthy778(t, f, false)
	claude := filepath.Join(f.project, ".claude", "agents", "check-fixture.md")
	switch kind {
	case "absent":
		for _, rel := range []string{".claude/agents/check-fixture.md", ".codex/agents/check-fixture.toml", ".gemini/agents/check-fixture.md", ".agents/agents/check-fixture/agent.md"} {
			if err := os.Remove(filepath.Join(f.project, rel)); err != nil {
				t.Fatal("INVALID_TARGET_IO_SETUP_778", err)
			}
		}
	case "unmarked":
		checkTruthWrite778(t, claude, []byte("SYNTHETIC_UNMARKED_TARGET_BODY_778\n"))
	case "clean", "drift", "directory", "directory-plus-drift":
	default:
		t.Fatal("INVALID_TARGET_IO_CASE_778", kind)
	}
	if kind == "drift" || kind == "directory-plus-drift" {
		codex := filepath.Join(f.project, ".codex", "agents", "check-fixture.toml")
		raw, err := os.ReadFile(codex)
		if err != nil {
			t.Fatal("INVALID_TARGET_IO_SETUP_778", err)
		}
		checkTruthWrite778(t, codex, append(raw, []byte("\n# SYNTHETIC_TARGET_EDIT_778\n")...))
	}
	if kind == "directory" || kind == "directory-plus-drift" {
		if err := os.Remove(claude); err != nil {
			t.Fatal("INVALID_TARGET_IO_SETUP_778", err)
		}
		if err := os.Mkdir(claude, 0700); err != nil {
			t.Fatal("INVALID_TARGET_IO_SETUP_778", err)
		}
		checkTruthWrite778(t, filepath.Join(claude, "SYNTHETIC_PRIVATE_TARGET_NAME_778"), []byte("SYNTHETIC_PRIVATE_TARGET_BODY_778\n"))
		info, err := os.Lstat(claude)
		if err != nil || !info.IsDir() {
			t.Fatal("INVALID_TARGET_IO_DELIVERY_778: ordinary directory not delivered", err)
		}
		_, err = os.ReadFile(claude)
		if err == nil || errors.Is(err, os.ErrNotExist) {
			t.Fatal("INVALID_TARGET_IO_DELIVERY_778: expected actual non-missing read failure")
		}
		t.Log("TARGET_IO_DELIVERY_778 ordinary_directory=true read_failed=true not_found=false")
	}
}

func targetIOCases778(t *testing.T, create func(*testing.T) checkTruthFixture778, kinds []string) {
	t.Helper()
	for _, kind := range kinds {
		t.Run(kind, func(t *testing.T) {
			f := create(t)
			targetIOSeed778(t, f, kind)
			// Capture both real surfaces before asserting either verdict. A
			// false JSON success must not prevent the human witness running.
			code, out, diagnostic := checkTruthInvokeWitness778(t, f, "agents", "Check Truth 778", "--check", "--json")
			humanCode, human, humanErr := checkTruthInvokeWitness778(t, f, "agents", "Check Truth 778", "--check")
			got := targetIODecode778(t, out)
			ioFailure := strings.HasPrefix(kind, "directory")
			drifted := kind == "drift" || kind == "directory-plus-drift"
			wantCode := 0
			if ioFailure || drifted {
				wantCode = 1
			}
			if code != wantCode || humanCode != wantCode || got.OK != (wantCode == 0) {
				t.Errorf("TARGET_IO_FALSE_SUCCESS_778 kind=%s json_exit=%d human_exit=%d ok=%t: %s | %s | %s | %s", kind, code, humanCode, got.OK, out, diagnostic, human, humanErr)
			}
			wantDrift := 0
			if drifted {
				wantDrift = 1
			}
			if len(got.Drift) != wantDrift {
				t.Errorf("TARGET_IO_DRIFT_IDENTITY_778 got=%v want_count=%d", got.Drift, wantDrift)
			} else if drifted {
				row := got.Drift[0]
				if row.Slug != "check-fixture" || row.Target != "codex" || filepath.ToSlash(row.Path) != ".codex/agents/check-fixture.toml" {
					t.Errorf("TARGET_IO_DRIFT_IDENTITY_778 unexpected real drift %v", row)
				}
			}
			wantErrors := 0
			expectedDiagnostic := ""
			if ioFailure {
				wantErrors = 1
				expectedDiagnostic = fmt.Sprintf("commandem: agent check could not read generated target for %q (target_read_failed).\n", "check-fixture")
			}
			if len(got.Errors) != wantErrors {
				t.Errorf("TARGET_IO_INSPECTION_OMITTED_778 kind=%s got=%v want_count=%d", kind, got.Errors, wantErrors)
			} else if ioFailure {
				row := got.Errors[0]
				if row.Slug != "check-fixture" || row.Stage != "artifact" || row.Reason != "target_read_failed" {
					t.Errorf("TARGET_IO_INSPECTION_IDENTITY_778 unexpected inspection metadata %v", row)
				}
			}
			if diagnostic != expectedDiagnostic || humanErr != expectedDiagnostic {
				t.Errorf("TARGET_IO_DIAGNOSTIC_778 json=%q human=%q want=%q", diagnostic, humanErr, expectedDiagnostic)
			}
			if wantCode == 0 {
				if strings.TrimSpace(human) != "agents: no drift." {
					t.Errorf("TARGET_IO_HEALTHY_778 unexpected human output %q", human)
				}
			} else {
				if strings.Contains(human, "agents: no drift.") {
					t.Errorf("TARGET_IO_FALSE_CLEAN_LINE_778 %q", human)
				}
				hasDrift := strings.Contains(human, "drifted: check-fixture (codex) ")
				if hasDrift != drifted {
					t.Errorf("TARGET_IO_HUMAN_DRIFT_778 %q", human)
				}
			}
			combined := out + diagnostic + human + humanErr
			for _, canary := range []string{f.project, f.support, "SYNTHETIC_PRIVATE_TARGET_NAME_778", "SYNTHETIC_PRIVATE_TARGET_BODY_778", "SYNTHETIC_UNMARKED_TARGET_BODY_778", "SYNTHETIC_CHECK_SYSTEM_778"} {
				if strings.Contains(combined, canary) {
					t.Errorf("TARGET_IO_PRIVATE_DETAIL_778 output contains private fixture material")
				}
			}
		})
	}
}

func TestAgentCheckTargetIOBinaryHealthy(t *testing.T) {
	t.Parallel()
	targetIOCases778(t, checkTruthNewBinary778, []string{"absent", "unmarked", "clean", "drift"})
}
func TestAgentCheckTargetIOBinaryDirectory(t *testing.T) {
	t.Parallel()
	targetIOCases778(t, checkTruthNewBinary778, []string{"directory", "directory-plus-drift"})
}
