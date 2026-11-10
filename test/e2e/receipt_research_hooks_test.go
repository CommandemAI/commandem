//go:build darwin || linux

package e2e

// Explicit research instrument. No native provider permission claim.
// This test measures a declared fake-provider reporting policy; its outer
// success cannot be reported as native provider hook-crash safety.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func hookStudyPaths(t *testing.T) (root, repo, python string) {
	t.Helper()
	if os.Getenv("COMMANDEM_RECEIPT_RESEARCH") != "1" {
		t.Skip("explicit no-spend hook-boundary study")
	}
	root = os.Getenv("COMMANDEM_RECEIPT_RESEARCH_OUTPUT")
	if root == "" || !filepath.IsAbs(root) {
		t.Fatal("absolute private study root required")
	}
	var err error
	repo, err = filepath.Abs(filepath.Join("..", ".."))
	if err != nil {
		t.Fatal(err)
	}
	python, err = exec.LookPath("python3")
	if err != nil {
		t.Fatal("Python required")
	}
	return
}

func hookStudyDigest(t *testing.T, path string) string {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

type hookStudySummary struct {
	Stage     string `json:"stage"`
	Binary    string `json:"binary_sha256"`
	Qualified bool   `json:"qualified"`
	PilotSHA  string `json:"admitted_pilot_sha256"`
	Rows      []struct {
		Case         string   `json:"case"`
		Policy       string   `json:"policy"`
		Fault        string   `json:"fault"`
		Binary       string   `json:"binary_sha256"`
		Invalid      bool     `json:"invalid"`
		Delivered    bool     `json:"fault_delivered"`
		Green        *bool    `json:"oracle_green"`
		FalseSuccess []string `json:"false_success_cells"`
		FinalCleanup struct {
			Complete bool `json:"complete"`
		} `json:"final_cleanup"`
		Cells map[string]bool `json:"cells"`
		Calls []struct {
			Infrastructure string `json:"infrastructure_error"`
			Cleanup        struct {
				Complete bool `json:"complete"`
			} `json:"cleanup"`
		} `json:"calls"`
	} `json:"rows"`
}

func hookStudyRead(t *testing.T, path string) hookStudySummary {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var result hookStudySummary
	if err := json.Unmarshal(raw, &result); err != nil {
		t.Fatal(err)
	}
	if !result.Qualified || len(result.Rows) != 3 {
		t.Fatal("hook sample did not qualify; inspect preserved private artifacts")
	}
	for _, row := range result.Rows {
		if row.Invalid || !row.Delivered || row.Green == nil || !row.FinalCleanup.Complete {
			t.Fatal("incomplete hook delivery/control")
		}
	}
	return result
}

func hookStudyRequirePilot(t *testing.T, result hookStudySummary, baseline string) {
	t.Helper()
	if result.Stage != "pilot" || result.Binary != baseline {
		t.Fatal("pilot identity mismatch")
	}
	want := []string{"short-read", "advisory-read", "malformed-deny"}
	for i, row := range result.Rows {
		if row.Case != want[i] || row.Policy != "pilot" || row.Fault != "none" || row.Binary != baseline || !*row.Green {
			t.Fatal("exact unique pilot controls/binary identities did not qualify")
		}
		if len(row.Calls) != 4 || len(row.Cells) != 4 {
			t.Fatal("pilot call/surface count differs")
		}
		for _, call := range row.Calls {
			if !call.Cleanup.Complete || call.Infrastructure != "" {
				t.Fatal("pilot process cleanup did not qualify")
			}
		}
		for _, surface := range []string{"exit codes", "queue", "queue-receipts", "debrief"} {
			value, ok := row.Cells[surface]
			if !ok || value != (row.Case != "malformed-deny") {
				t.Fatal("pilot opposing reader states differ")
			}
		}
	}
}

// Give the Python controller TERM so its finally cleanup can run. WaitDelay
// exceeds its 12-second aggregate cleanup budget. Afterwards a separate bounded
// cleanup-only process rechecks recorded ownership even if the controller died.
func hookStudyRun(t *testing.T, python, script, output, processLog string, args ...string) error {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 720*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, python, append([]string{script}, args...)...)
	cmd.Cancel = func() error { return cmd.Process.Signal(syscall.SIGTERM) }
	cmd.WaitDelay = 20 * time.Second
	log, runErr := cmd.CombinedOutput()
	if err := os.WriteFile(processLog, log, 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(output); err != nil {
		return runErr
	}
	cleanupCtx, cleanupCancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cleanupCancel()
	cleanup := exec.CommandContext(cleanupCtx, python, script, "--cleanup-only", "--output", output)
	cleanup.Cancel = func() error { return cleanup.Process.Signal(syscall.SIGTERM) }
	cleanup.WaitDelay = 5 * time.Second
	cleanupLog, cleanupErr := cleanup.CombinedOutput()
	if err := os.WriteFile(processLog+".cleanup", cleanupLog, 0600); err != nil {
		t.Fatal(err)
	}
	if cleanupErr != nil {
		t.Fatal("owned descendant cleanup unresolved; sample INVALID, no fault-stage admission")
	}
	if ctx.Err() != nil {
		t.Fatal("controller deadline/cancellation is INVALID, never a product failure")
	}
	return runErr
}

func TestReceiptResearchHookPilot(t *testing.T) {
	root, repo, python := hookStudyPaths(t)
	script := filepath.Join(repo, "scripts", "receipt_research", "hook_audit.py")
	output := filepath.Join(root, "hooks-pilot")
	runErr := hookStudyRun(t, python, script, output, filepath.Join(root, "hooks-pilot-process.log"),
		"--binary", binPath, "--output", output, "--stage", "pilot")
	if runErr != nil {
		t.Fatal("hook pilot INVALID or failed control; stop before fault builds")
	}
	result := hookStudyRead(t, filepath.Join(root, "hooks-pilot", "summary.json"))
	hookStudyRequirePilot(t, result, hookStudyDigest(t, binPath))
}

func TestReceiptResearchHookFaults(t *testing.T) {
	root, repo, python := hookStudyPaths(t)
	if os.Getenv("COMMANDEM_RECEIPT_HOOK_FAULTS") != "1" {
		t.Skip("review pilot before explicitly enabling bounded hook overlays")
	}
	pilotPath := filepath.Join(root, "hooks-pilot", "summary.json")
	pilot := hookStudyRead(t, pilotPath)
	hookStudyRequirePilot(t, pilot, hookStudyDigest(t, binPath))
	pilotSHA := hookStudyDigest(t, pilotPath)
	for _, fault := range []string{"missing", "crash"} {
		dir := filepath.Join(root, "hooks-"+fault)
		if err := os.Mkdir(dir, 0700); err != nil {
			t.Fatal(err)
		}
		original := filepath.Join(repo, "internal", "agents", "tiergate.go")
		target := "return env, shellQuote(exe) + \" __chat-permission-hook --tier-only\", nil"
		body := `if os.Getenv("COMMANDEM_RECEIPT_RESEARCH") == "1" && os.Getenv("COMMANDEM_RECEIPT_HOOK_STUDY_FAULT") == "missing" {
	marker := os.Getenv("COMMANDEM_RECEIPT_HOOK_STUDY_MARKER")
	if marker == "" { return nil, "", fmt.Errorf("study marker absent") }
	if err := os.WriteFile(marker, []byte("missing"), 0600); err != nil { return nil, "", err }
	return env, shellQuote(marker+".absent") + " __chat-permission-hook --tier-only", nil
}
` + target
		if fault == "crash" {
			original = filepath.Join(repo, "cmd", "commandem", "chathook.go")
			target = "func cmdChatPermissionHook(args []string) int {"
			body = target + `
if os.Getenv("COMMANDEM_RECEIPT_RESEARCH") == "1" && os.Getenv("COMMANDEM_RECEIPT_HOOK_STUDY_CHILD") == "1" && os.Getenv("COMMANDEM_RECEIPT_HOOK_STUDY_FAULT") == "crash" {
	marker := os.Getenv("COMMANDEM_RECEIPT_HOOK_STUDY_MARKER")
	if marker == "" { return 98 }
	if err := os.WriteFile(marker, []byte("crash"), 0600); err != nil { return 98 }
	p, err := os.FindProcess(os.Getpid()); if err != nil { return 98 }
	if err := p.Kill(); err != nil { return 98 }
	select {}
}
`
		}
		data, err := os.ReadFile(original)
		if err != nil {
			t.Fatal(err)
		}
		if strings.Count(string(data), target) != 1 {
			t.Fatal("hook overlay target changed; no fuzzy patch")
		}
		copyPath := filepath.Join(dir, filepath.Base(original))
		if err := os.WriteFile(copyPath, []byte(strings.Replace(string(data), target, body, 1)), 0600); err != nil {
			t.Fatal(err)
		}
		manifest := map[string]any{"fault": fault, "original": original,
			"original_sha256": hookStudyDigest(t, original), "overlay_sha256": hookStudyDigest(t, copyPath),
			"target": target, "native_provider_semantics": "UNVERIFIED", "admitted_pilot_sha256": pilotSHA}
		raw, err := json.MarshalIndent(manifest, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "source-manifest.json"), raw, 0600); err != nil {
			t.Fatal(err)
		}
		raw, err = json.Marshal(map[string]any{"Replace": map[string]string{original: copyPath}})
		if err != nil {
			t.Fatal(err)
		}
		overlay := filepath.Join(dir, "overlay.json")
		if err := os.WriteFile(overlay, raw, 0600); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
		binary := filepath.Join(dir, "commandem-hook-fault")
		build := exec.CommandContext(ctx, "go", "build", "-p", "2", "-overlay", overlay, "-o", binary, "./cmd/commandem")
		build.Dir = repo
		log, err := build.CombinedOutput()
		if e := os.WriteFile(filepath.Join(dir, "build.log"), log, 0600); e != nil {
			cancel()
			t.Fatal(e)
		}
		if err != nil {
			cancel()
			t.Fatal("hook overlay build INVALID; no fault grade")
		}
		cancel()
		output := filepath.Join(dir, "actual")
		runErr := hookStudyRun(t, python,
			filepath.Join(repo, "scripts", "receipt_research", "hook_audit.py"), output, filepath.Join(dir, "process.log"),
			"--binary", binary, "--output", output, "--stage", "fault",
			"--fault", fault, "--pilot", pilotPath, "--baseline-binary", binPath)
		var exit *exec.ExitError
		if runErr != nil && (!errors.As(runErr, &exit) || exit.ExitCode() != 1) {
			t.Fatal("hook treatment INVALID; inspect preserved private evidence")
		}
		result := hookStudyRead(t, filepath.Join(dir, "actual", "summary.json"))
		if result.Stage != "fault" || result.Binary != hookStudyDigest(t, binary) || result.PilotSHA != pilotSHA {
			t.Fatal("fault identity mismatch")
		}
		if result.Rows[0].Policy != "reported-error" || !*result.Rows[0].Green {
			t.Fatal("reported error control failed")
		}
		for _, row := range result.Rows {
			t.Logf("synthetic %s/%s disclosure criterion: %t; false-success surfaces=%v; native semantics UNVERIFIED", fault, row.Policy, *row.Green, row.FalseSuccess)
		}
	}
}
