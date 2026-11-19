package e2e

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentdef"
)

func propertyDisclosureProject(t *testing.T) (*cli, string) {
	t.Helper()
	c := newCLI(t)
	dir := filepath.Join(c.home, "property-project")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal("INVALID_PROPERTY_DIRECTORY", err)
	}
	trap := filepath.Join(c.home, "never-provider")
	marker := filepath.Join(c.home, "unexpected-provider-call")
	quote := func(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\"'\"'") + "'" }
	writeF(t, trap, "#!/bin/sh\n: > "+quote(marker)+"\nexit 97\n")
	if err := os.Chmod(trap, 0700); err != nil {
		t.Fatal("INVALID_PRIVATE_PROVIDER_TRAP", err)
	}
	writeF(t, filepath.Join(dir, "commandem.toml"), "name='property-project'\n")
	if out, se, code := propertyDisclosureRun(c, nil, "add", dir); code != 0 {
		t.Fatal("INVALID_PROPERTY_PROJECT", code, out, se)
	}
	return c, dir
}

func propertyDisclosureRun(c *cli, extra []string, args ...string) (string, string, int) {
	c.t.Helper()
	trap := filepath.Join(c.home, "never-provider")
	env := []string{"COMMANDEM_NO_DOTENV=1", "POLARIS_NO_DOTENV=1", "COMMANDEM_NO_ROADMAP_AUTOSYNC=1", "COMMANDEM_NO_STASH_GUARD=1", "COMMANDEM_CLAUDE_BIN=" + trap, "COMMANDEM_CODEX_BIN=" + trap, "COMMANDEM_GEMINI_BIN=" + trap}
	out, se, code := c.runEnv(append(env, extra...), args...)
	if _, err := os.Stat(filepath.Join(c.home, "unexpected-provider-call")); !os.IsNotExist(err) {
		c.t.Fatal("declaration inspection attempted a provider", err)
	}
	return out, se, code
}

// The fixture observes only its private tree. WalkDir never follows a symlink,
// and nonregular entries (including FIFOs) are never opened for content.
func propertyDisclosureTree(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	if err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, path)
		value := info.Mode().String()
		if info.Mode().IsRegular() {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			value += ":" + string(raw)
		} else if info.Mode()&os.ModeSymlink != 0 {
			target, err := os.Readlink(path)
			if err != nil {
				return err
			}
			value += ":" + target
		}
		out[rel] = value
		return nil
	}); err != nil {
		t.Fatal("INVALID_PRIVATE_TREE", err)
	}
	return out
}

func TestAgentdefPropertyDisclosurePreservesDeclaredResources(t *testing.T) {
	t.Parallel()
	for _, kind := range []string{"current-gate", "future-gate", "fifo-gate", "symlink-gate"} {
		t.Run(kind, func(t *testing.T) {
			if runtime.GOOS == "windows" && (kind == "fifo-gate" || kind == "symlink-gate") {
				t.Skip("POSIX special-file fixture, not a Windows runtime claim")
			}
			c, dir := propertyDisclosureProject(t)
			gate := filepath.Join(dir, ".commandem", "gates", "deep-researcher.json")
			if err := os.MkdirAll(filepath.Dir(gate), 0700); err != nil {
				t.Fatal(err)
			}
			// Test-only authored fixture, never a production provisioning call.
			raw, _, err := agentdef.RenderOutcomeGate(agentdef.Definition{Name: "Existing fixture", Slug: "existing-fixture", Properties: agentdef.Properties{Outcome: &agentdef.Outcome{Goal: "Owner reviews private fixture"}}}, "property-project")
			if err != nil {
				t.Fatal("INVALID_GATE_FIXTURE", err)
			}
			switch kind {
			case "future-gate":
				var value map[string]any
				if err := json.Unmarshal(raw, &value); err != nil {
					t.Fatal(err)
				}
				value["schema_version"] = 999
				value["future_field"] = map[string]any{"keep": "unknown bytes"}
				raw, _ = json.MarshalIndent(value, "", "  ")
				fallthrough
			case "current-gate":
				if err := os.WriteFile(gate, raw, 0600); err != nil {
					t.Fatal(err)
				}
			case "fifo-gate":
				if out, err := exec.Command("mkfifo", gate).CombinedOutput(); err != nil {
					t.Fatal("INVALID_FIFO_FIXTURE", err, string(out))
				}
			case "symlink-gate":
				target := filepath.Join(c.home, "private-link-target")
				if err := os.WriteFile(target, []byte("private target must not change"), 0600); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(target, gate); err != nil {
					t.Fatal("INVALID_LINK_FIXTURE", err)
				}
			}
			gateBefore := propertyDisclosureTree(t, filepath.Dir(gate))
			out, se, code := propertyDisclosureRun(c, nil, "agents", "property-project", "--create", "Resource Bot", "--template", "deep-researcher", "--json")
			if code != 0 {
				t.Fatal("resource-preserving create failed", code, out, se)
			}
			requirePropertyDisclosure(t, propertyDisclosureRows(t, out, "create"), "outcome", ".commandem/gates/deep-researcher.json", "not_provisioned_by_this_command")
			before := propertyDisclosureTree(t, dir)
			out, se, code = propertyDisclosureRun(c, nil, "agents", "property-project", "--compile", "resource-bot", "--engine", "claude", "--json")
			if code != 0 || !reflect.DeepEqual(before, propertyDisclosureTree(t, dir)) {
				t.Fatal("compile preview mutated private tree", code, out, se)
			}
			out, se, code = propertyDisclosureRun(c, nil, "agents", "property-project", "--compile", "resource-bot", "--engine", "claude", "--apply", "--force", "--json")
			if code != 0 {
				t.Fatal("resource-preserving apply failed", code, out, se)
			}
			requirePropertyDisclosure(t, propertyDisclosureRows(t, out, "compile"), "outcome", ".commandem/gates/deep-researcher.json", "not_provisioned_by_this_command")
			if !reflect.DeepEqual(gateBefore, propertyDisclosureTree(t, filepath.Dir(gate))) {
				t.Fatal("gate bytes/type/link changed despite declaration-only status")
			}
			if kind == "symlink-gate" {
				raw, err := os.ReadFile(filepath.Join(c.home, "private-link-target"))
				if err != nil || string(raw) != "private target must not change" {
					t.Fatal("symlink target changed", err)
				}
			}
		})
	}
}

func TestAgentdefPropertyDisclosureTextScheduleAndAuthorization(t *testing.T) {
	t.Parallel()
	c, dir := propertyDisclosureProject(t)
	support := filepath.Join(c.home, "Library", "Application Support", "commandem")
	if err := os.MkdirAll(support, 0700); err != nil {
		t.Fatal(err)
	}
	triggers := filepath.Join(support, "triggers.toml")
	const originalTrigger = "# existing owner schedule: do not rewrite\n[[rule]]\nname='existing'\nproject='property-project'\nschedule='@weekly'\ndo='enqueue'\ntask='owner authored'\n"
	writeF(t, triggers, originalTrigger)
	out, se, code := propertyDisclosureRun(c, nil, "agents", "property-project", "--create", "Recurring Bot", "--template", "stack-monitor")
	if code != 0 || !strings.Contains(out, "not_installed_or_armed_by_this_command") || !strings.Contains(out, "existing schedule state was not checked") {
		t.Fatal("human recurring disclosure missing or overclaimed", code, out, se)
	}
	raw, err := os.ReadFile(triggers)
	if err != nil || string(raw) != originalTrigger {
		t.Fatal("preexisting trigger changed", err)
	}
	path := filepath.Join(dir, ".commandem", "agents", "recurring-bot.toml")
	raw, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	declared := ".commandem/gates/declared\nreadiness=PASS\t.json"
	old := `gate = ".commandem/gates/stack-monitor.json"`
	if !bytes.Contains(raw, []byte(old)) {
		t.Fatal("INVALID_DECLARED_PATH_FIXTURE", string(raw))
	}
	raw = bytes.Replace(raw, []byte(old), []byte("gate = "+fmt.Sprintf("%q", declared)), 1)
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	before := propertyDisclosureTree(t, dir)
	out, se, code = propertyDisclosureRun(c, nil, "agents", "property-project", "--compile", "recurring-bot", "--engine", "claude")
	if code != 0 || !strings.Contains(out, fmt.Sprintf("%q", declared)) || strings.Contains(out, declared) || !reflect.DeepEqual(before, propertyDisclosureTree(t, dir)) {
		t.Fatal("declared path forged human output or preview wrote", code, out, se)
	}
	for _, marker := range []string{"COMMANDEM_AGENT_RUN=1", "COMMANDEM_PLUGIN=1"} {
		for _, args := range [][]string{{"agents", "property-project", "--create", "Forbidden Bot", "--template", "deep-researcher", "--json"}, {"agents", "property-project", "--compile", "recurring-bot", "--engine", "claude", "--apply", "--json"}} {
			out, se, code := propertyDisclosureRun(c, []string{marker}, args...)
			if code == 0 || !reflect.DeepEqual(before, propertyDisclosureTree(t, dir)) {
				t.Fatal("authorization refusal changed", marker, code, out, se)
			}
		}
	}
}

func TestAgentdefPropertyDisclosureFutureSourceAndApplySemantics(t *testing.T) {
	t.Parallel()
	c, dir := propertyDisclosureProject(t)
	if out, se, code := propertyDisclosureRun(c, nil, "agents", "property-project", "--create", "Future Bot", "--template", "deep-researcher", "--encoding", "json", "--json"); code != 0 {
		t.Fatal("INVALID_FUTURE_SOURCE_FIXTURE", code, out, se)
	}
	path := filepath.Join(dir, ".commandem", "agents", "future-bot.json")
	raw, err := os.ReadFile(path)
	var value map[string]any
	if err != nil || json.Unmarshal(raw, &value) != nil {
		t.Fatal("INVALID_FUTURE_SOURCE_BYTES", err)
	}
	value["version"] = 2
	value["future_field"] = map[string]any{"preserve": true}
	raw, _ = json.MarshalIndent(value, "", "  ")
	if err := os.WriteFile(path, raw, 0600); err != nil {
		t.Fatal(err)
	}
	before := propertyDisclosureTree(t, dir)
	out, se, code := propertyDisclosureRun(c, nil, "agents", "property-project", "--compile", "future-bot", "--engine", "claude", "--json")
	if code != 0 || !reflect.DeepEqual(before, propertyDisclosureTree(t, dir)) {
		t.Fatal("existing future-source read tolerance changed", code, out, se)
	}
	requirePropertyDisclosure(t, propertyDisclosureRows(t, out, "compile"), "outcome", ".commandem/gates/deep-researcher.json", "not_provisioned_by_this_command")
	out, se, code = propertyDisclosureRun(c, nil, "agents", "property-project", "--convert", "future-bot", "--to", "yaml", "--json")
	if code == 0 || !reflect.DeepEqual(before, propertyDisclosureTree(t, dir)) {
		t.Fatal("existing portable-source write ceiling changed", code, out, se)
	}
	engine := filepath.Join(dir, ".claude", "agents", "future-bot.md")
	writeF(t, engine, "hand-authored engine file must be preserved without force\n")
	before = propertyDisclosureTree(t, dir)
	out, se, code = propertyDisclosureRun(c, nil, "agents", "property-project", "--compile", "future-bot", "--engine", "claude", "--apply", "--json")
	if code != 1 || !reflect.DeepEqual(before, propertyDisclosureTree(t, dir)) {
		t.Fatal("existing apply refusal/exit semantics changed", code, out, se)
	}
	requirePropertyDisclosure(t, propertyDisclosureRows(t, out, "compile"), "outcome", ".commandem/gates/deep-researcher.json", "not_provisioned_by_this_command")
}

func propertyDisclosureRows(t *testing.T, out, key string) []map[string]any {
	t.Helper()
	var env map[string]map[string]json.RawMessage
	if err := json.Unmarshal([]byte(out), &env); err != nil || env[key] == nil {
		t.Fatal("INVALID_PROPERTY_OUTPUT", err, out)
	}
	var rows []map[string]any
	if raw := env[key]["property_disclosures"]; raw != nil {
		if err := json.Unmarshal(raw, &rows); err != nil {
			t.Fatal("INVALID_PROPERTY_ROWS", err, out)
		}
	}
	return rows
}

func requirePropertyDisclosure(t *testing.T, rows []map[string]any, kind, path, status string) {
	t.Helper()
	for _, row := range rows {
		if row["kind"] != kind {
			continue
		}
		if row["status"] != status || row["readiness"] != "NOT_CHECKED" || row["next_step"] == "" || (path != "" && row["path"] != path) {
			t.Errorf("incorrect property disclosure: %#v", row)
		}
		if kind == "outcome" && row["existence"] != "NOT_CHECKED" {
			t.Errorf("unobserved gate existence was certified: %#v", row)
		}
		if kind == "schedule" && (row["installed"] != "NOT_CHECKED" || row["armed"] != "NOT_CHECKED") {
			t.Errorf("unobserved schedule state was certified: %#v", row)
		}
		return
	}
	t.Errorf("PROPERTY_DISCLOSURE_MISSING actual_kind=%s actual_rows=%#v", kind, rows)
}

func TestAgentdefPropertyDisclosureCLI(t *testing.T) {
	t.Parallel()
	t.Run("outcome-create", func(t *testing.T) {
		c, dir := propertyDisclosureProject(t)
		out, se, code := propertyDisclosureRun(c, nil, "agents", "property-project", "--create", "Outcome Bot", "--template", "deep-researcher", "--json")
		if code != 0 {
			t.Fatal("INVALID_OUTCOME_CREATE", code, out, se)
		}
		if _, err := os.Stat(filepath.Join(dir, ".commandem", "agents", "outcome-bot.toml")); err != nil {
			t.Fatal("INVALID_CREATED_DEFINITION", err)
		}
		if _, err := os.Stat(filepath.Join(dir, ".commandem", "gates", "deep-researcher.json")); !os.IsNotExist(err) {
			t.Fatal("create unexpectedly provisioned a gate", err)
		}
		requirePropertyDisclosure(t, propertyDisclosureRows(t, out, "create"), "outcome", ".commandem/gates/deep-researcher.json", "not_provisioned_by_this_command")
	})
	t.Run("outcome-compile", func(t *testing.T) {
		c, _ := propertyDisclosureProject(t)
		if out, se, code := propertyDisclosureRun(c, nil, "agents", "property-project", "--create", "Outcome Bot", "--template", "deep-researcher", "--json"); code != 0 {
			t.Fatal("INVALID_OUTCOME_FIXTURE", code, out, se)
		}
		for _, apply := range []bool{false, true} {
			args := []string{"agents", "property-project", "--compile", "outcome-bot", "--engine", "claude", "--json"}
			if apply {
				args = append(args, "--apply")
			}
			out, se, code := propertyDisclosureRun(c, nil, args...)
			if code != 0 {
				t.Fatal("INVALID_OUTCOME_COMPILE", apply, code, out, se)
			}
			requirePropertyDisclosure(t, propertyDisclosureRows(t, out, "compile"), "outcome", ".commandem/gates/deep-researcher.json", "not_provisioned_by_this_command")
		}
	})
	t.Run("schedule-create", func(t *testing.T) {
		c, _ := propertyDisclosureProject(t)
		out, se, code := propertyDisclosureRun(c, nil, "agents", "property-project", "--create", "Recurring Bot", "--template", "stack-monitor", "--json")
		if code != 0 {
			t.Fatal("INVALID_SCHEDULE_CREATE", code, out, se)
		}
		requirePropertyDisclosure(t, propertyDisclosureRows(t, out, "create"), "schedule", "", "not_installed_or_armed_by_this_command")
	})
	t.Run("blank-healthy", func(t *testing.T) {
		c, _ := propertyDisclosureProject(t)
		out, se, code := propertyDisclosureRun(c, nil, "agents", "property-project", "--create", "Blank Bot", "--template", "blank", "--json")
		if code != 0 || len(propertyDisclosureRows(t, out, "create")) != 0 {
			t.Fatal("Blank acquired false property warnings", code, out, se)
		}
		out, se, code = propertyDisclosureRun(c, nil, "agents", "property-project", "--compile", "blank-bot", "--engine", "claude", "--json")
		if code != 0 || len(propertyDisclosureRows(t, out, "compile")) != 0 {
			t.Fatal("Blank compile acquired false property warnings", code, out, se)
		}
	})
}
