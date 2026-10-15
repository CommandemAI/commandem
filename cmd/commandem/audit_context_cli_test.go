package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/audit"
	"github.com/CommandemAI/commandem/internal/registry"
	"github.com/CommandemAI/commandem/internal/support"
)

const auditContextCLISize = 1314482
const auditContextCLILate = "replacement-InboxItem-Marshaler-witness"

// Only a pinned copy of the current Go test executable reaches this branch.
// It observes delivered stdin and flags, never a live Claude/API/provider.
func TestAuditContextCLIHelper(t *testing.T) {
	path := os.Getenv("COMMANDEM_AUDIT_CONTEXT_CLI_RECEIPT")
	if path == "" {
		return
	}
	input, err := io.ReadAll(os.Stdin)
	if err != nil {
		os.Exit(81)
	}
	args := os.Args
	for i, a := range args {
		if a == "--" {
			args = args[i+1:]
			break
		}
	}
	model := ""
	argvBytes := 0
	for i, a := range args {
		argvBytes += len(a)
		if a == "--model" && i+1 < len(args) {
			model = args[i+1]
		}
	}
	record := map[string]any{
		"stdin_bytes": len(input), "stdin_sha256": fmt.Sprintf("%x", sha256.Sum256(input)),
		"late_hunk": bytes.Contains(input, []byte(auditContextCLILate)), "model": model,
		"argv_bytes": argvBytes, "last_option_boundary": len(args) > 0 && args[len(args)-1] == "--",
	}
	line, err := json.Marshal(record)
	if err != nil {
		os.Exit(82)
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		os.Exit(83)
	}
	_, err = f.Write(append(line, '\n'))
	if err != nil {
		os.Exit(84)
	}
	if err := f.Close(); err != nil {
		os.Exit(85)
	}
	fmt.Print("NO SIGNIFICANT FINDINGS\n")
	os.Exit(0)
}

type auditContextCLIFixture struct{ project, directory, material, receipt string }

func auditContextCLISetup(t *testing.T) auditContextCLIFixture {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "support"))
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_SUPPORT_DIR", filepath.Join(home, "support"))
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, "claude"))
	t.Setenv("PATH", "/usr/bin:/bin")
	t.Setenv("GIT_CONFIG_GLOBAL", os.DevNull)
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	for _, key := range []string{"ANTHROPIC_BASE_URL", "CLAUDE_CODE_USE_BEDROCK", "CLAUDE_CODE_USE_VERTEX",
		"CLAUDE_CODE_USE_FOUNDRY", "CLAUDE_CODE_PROVIDER_MANAGED_BY_HOST", "CLAUDE_CODE_DISABLE_1M_CONTEXT",
		"ANTHROPIC_MODEL", "ANTHROPIC_DEFAULT_MODEL", "ANTHROPIC_DEFAULT_OPUS_MODEL", "ANTHROPIC_DEFAULT_SONNET_MODEL",
		"ANTHROPIC_DEFAULT_HAIKU_MODEL", "ANTHROPIC_DEFAULT_FABLE_MODEL"} {
		t.Setenv(key, "")
	}
	directory := t.TempDir()
	t.Chdir(directory)
	git := func(args ...string) string {
		t.Helper()
		c := exec.Command("/usr/bin/git", append([]string{"-C", directory}, args...)...)
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=fixture", "GIT_AUTHOR_EMAIL=fixture@users.noreply.github.com",
			"GIT_COMMITTER_NAME=fixture", "GIT_COMMITTER_EMAIL=fixture@users.noreply.github.com")
		b, err := c.CombinedOutput()
		if err != nil {
			t.Fatalf("private Git fixture failed: %v", err)
		}
		return string(b)
	}
	git("init", "-b", "main")
	git("config", "core.hooksPath", os.DevNull)
	path := filepath.Join(directory, "fixture.txt")
	if err := os.WriteFile(path, []byte("base fixture\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	git("add", "fixture.txt")
	git("commit", "-m", "feat: synthetic context fixture")
	// >20 real changed lines prevents the small-review complexity demotion.
	// The late hunk is independently placed beyond a 200K-token budget.
	prefix := strings.Repeat(strings.Repeat("x", 32768)+"\n", 39) + auditContextCLILate + "\n"
	padding := 1314000 - len(prefix) - 1
	write := func() {
		t.Helper()
		if err := os.WriteFile(path, []byte(prefix+strings.Repeat("y", padding)+"\n"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write()
	material := git("diff", "HEAD")
	padding += auditContextCLISize - len(material)
	if padding < 1 {
		t.Fatal("invalid independent fixture dimensions")
	}
	write()
	material = git("diff", "HEAD")
	if len(material) != auditContextCLISize || strings.Index(material, auditContextCLILate) <= 717077 {
		t.Fatal("real Git diff size/late-hunk calibration failed")
	}
	project := "AuditContextCLIFixture"
	if _, err := registry.Register(registry.ProjectConfig{Name: project, WorkingDir: directory}); err != nil {
		t.Fatal(err)
	}
	receipt := filepath.Join(home, "fake-claude-receipts.jsonl")
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }
	fake := filepath.Join(home, "fake-claude")
	script := "#!/bin/sh\nexec " + quote(exe) + " -test.run='^TestAuditContextCLIHelper$' -- \"$@\"\n"
	if err := os.WriteFile(fake, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("COMMANDEM_CLAUDE_BIN", fake)
	t.Setenv("COMMANDEM_AUDIT_CONTEXT_CLI_RECEIPT", receipt)
	return auditContextCLIFixture{project: project, directory: directory, material: material, receipt: receipt}
}

func auditContextCLINoReceipt(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("dry-run launched fake provider: %v", err)
	}
}

func TestAuditContextCLIDefaultDryRunPinsOwnFamilyAndDisclosesBudget(t *testing.T) {
	f := auditContextCLISetup(t)
	code, out := execVerb(t, "audit", f.project)
	if code != 0 {
		t.Fatalf("default dry-run exit%d", code)
	}
	for _, want := range []string{"model=claude-opus-5-5", "context_tokens=1000000", "documented native context window",
		"original_chars=1314482", "prepared_chars=1314482", "truncated=false"} {
		if !strings.Contains(out, want) {
			t.Errorf("default dry-run lacks %q", want)
		}
	}
	auditContextCLINoReceipt(t, f.receipt)
}

func TestAuditContextCLIExplicitAliasOriginsStayConservative(t *testing.T) {
	for _, origin := range []string{"flag", "project", "global"} {
		t.Run(origin, func(t *testing.T) {
			f := auditContextCLISetup(t)
			args := []string{"audit", f.project}
			switch origin {
			case "flag":
				args = append(args, "--model", "sonnet")
			case "project":
				if err := os.WriteFile(filepath.Join(f.directory, "commandem.toml"), []byte("name = \"AuditContextCLIFixture\"\n[roles]\nsuper = \"claude/sonnet\"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			case "global":
				if err := os.MkdirAll(support.Dir(), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(support.Path("settings.toml"), []byte("[roles]\nsuper = \"claude/sonnet\"\n"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			code, out := execVerb(t, args...)
			if code != 0 {
				t.Fatalf("alias dry-run exit%d", code)
			}
			for _, want := range []string{"model=sonnet", "context_tokens=200000", "conservative: alias not resolvable", "original_chars=1314482", "truncated=true"} {
				if !strings.Contains(out, want) {
					t.Errorf("%s alias lacks %q", origin, want)
				}
			}
			if strings.Contains(out, "model=claude-sonnet-") {
				t.Error("explicit alias was silently pinned")
			}
			auditContextCLINoReceipt(t, f.receipt)
		})
	}
}

func auditContextCLIObject(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatal("audit did not produce one JSON object")
	}
	return out
}

func TestAuditContextCLIActualMaterialDeliveryAndDurableDisclosure(t *testing.T) {
	for _, selection := range []struct {
		name, model, sentModel string
		tokens                 int
		reason                 string
		truncated              bool
	}{
		{"default", "", "claude-opus-5-5", 1000000, "documented native context window", false},
		{"known-sonnet", "claude-sonnet-5-5", "claude-sonnet-5-5", 1000000, "documented native context window", false},
		{"explicit-alias", "sonnet", "sonnet", 200000, "conservative: alias not resolvable", true},
	} {
		t.Run(selection.name, func(t *testing.T) {
			f := auditContextCLISetup(t)
			args := []string{"audit", f.project, "--execute", "--json", "--min-confidence", "0"}
			if selection.model != "" {
				args = append(args, "--agents", "claude", "--model", selection.model)
			}
			code, out := execVerbStdout(t, args...)
			if code != 0 {
				t.Errorf("fake audit command exit%d", code)
			}
			object := auditContextCLIObject(t, []byte(out))
			if object["status"] != "completed" {
				t.Errorf("fake primary not completed: %v", object["status"])
			}
			raw, err := os.ReadFile(f.receipt)
			if err != nil {
				t.Fatal("actual fake executable was not reached")
			}
			lines := strings.Split(strings.TrimSpace(string(raw)), "\n")
			if len(lines) != 1 {
				t.Fatalf("expected one fake query, got%d", len(lines))
			}
			r := auditContextCLIObject(t, []byte(lines[0]))
			sent := f.material
			if selection.truncated {
				sent = sent[:495360] + "\n... (material truncated to fit the smallest judge's context window)"
			}
			prompt := audit.Prompt("uncommitted diff of project "+f.project, "", sent)
			digestBound := r["stdin_bytes"] == float64(len(prompt)) && r["stdin_sha256"] == fmt.Sprintf("%x", sha256.Sum256([]byte(prompt)))
			if !digestBound {
				t.Error("actual stdin digest/byte count lost command material")
			}
			if r["late_hunk"] != !selection.truncated {
				t.Error("late hunk actual-delivery opposite failed")
			}
			if r["model"] != selection.sentModel || r["last_option_boundary"] != true || r["argv_bytes"].(float64) > 1024 {
				t.Error("fake argv did not preserve selected model/flags-only boundary")
			}
			durable, err := os.ReadFile(support.Path("audits.jsonl"))
			if err != nil {
				t.Fatal(err)
			}
			durableLines := strings.Split(strings.TrimSpace(string(durable)), "\n")
			if len(durableLines) != 1 {
				t.Fatalf("expected one durable result, got%d", len(durableLines))
			}
			for _, record := range []map[string]any{object, auditContextCLIObject(t, []byte(durableLines[0]))} {
				if record["material_original_chars"] != float64(len(f.material)) || record["material_prepared_chars"] != float64(len(sent)) || record["material_truncated"] != selection.truncated {
					t.Error("JSON/durable material metadata differs from delivered material")
				}
				configs, ok := record["judge_config"].(map[string]any)
				if !ok {
					t.Error("judge_config missing")
					continue
				}
				cfg, ok := configs["claude"].(map[string]any)
				if !ok {
					t.Error("Claude config missing")
					continue
				}
				if cfg["model"] != selection.sentModel || cfg["context_tokens"] != float64(selection.tokens) || cfg["context_reason"] != selection.reason {
					t.Error("JSON/durable context model/tokens/reason not truthful")
				}
			}
			t.Logf("AUDIT_CONTEXT_CLI selection=%s stdin_bytes=%v digest_bound=%t late_hunk=%v", selection.name, r["stdin_bytes"], digestBound, r["late_hunk"])
		})
	}
}

func TestAuditContextCLIExplicitFamilyEnvironmentPinStaysConservative(t *testing.T) {
	f := auditContextCLISetup(t)
	t.Setenv("ANTHROPIC_DEFAULT_OPUS_MODEL", "claude-opus-4-5")
	code, out := execVerb(t, "audit", f.project)
	if code != 0 {
		t.Fatal("default dry run failed")
	}
	for _, want := range []string{"model=opus", "context_tokens=200000", "conservative: alias not resolvable"} {
		if !strings.Contains(out, want) {
			t.Errorf("explicit provider family pin lost %q", want)
		}
	}
	if strings.Contains(out, "model=claude-opus-5-5") {
		t.Error("default audit pin overrode explicit provider family selection")
	}
	if _, err := os.Stat(f.receipt); !os.IsNotExist(err) {
		t.Error("dryrun launched fake provider")
	}
}
