package e2e

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentdef"
	"github.com/CommandemAI/commandem/internal/agentdef/templates"
	"go.yaml.in/yaml/v3"
)

// These exercise template discovery/instantiation, never the persona or doctor.
func TestOwnerEyeDoctorTemplateListed(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	out, stderr, code := c.run("agents", "--templates", "--json")
	if code != 0 {
		t.Fatalf("template list exit=%d: %s", code, stderr)
	}
	var response struct {
		Templates []struct{ Slug string } `json:"templates"`
	}
	if err := json.Unmarshal([]byte(out), &response); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for _, row := range response.Templates {
		counts[row.Slug]++
	}
	if counts["blank"] != 1 {
		t.Fatalf("healthy blank discovery invalid: counts=%v", counts)
	}
	if counts["owners-eye-doctor"] != 1 {
		t.Fatalf("real template list has owners-eye-doctor=%d, want exactly one; healthy blank=1", counts["owners-eye-doctor"])
	}
}

func TestOwnerEyeDoctorTemplateCreate(t *testing.T) {
	t.Parallel()
	c := newCLI(t)
	dir := c.gitRepo("owner-eye-template")
	if _, stderr, code := c.run("agents", "owner-eye-template", "--create", "Healthy Blank", "--template", "blank"); code != 0 {
		t.Fatalf("healthy blank create invalid: exit=%d: %s", code, stderr)
	}
	for _, rel := range []string{".commandem/agents/healthy-blank.toml", ".claude/agents/healthy-blank.md"} {
		if _, err := os.Stat(filepath.Join(dir, rel)); err != nil {
			t.Fatalf("healthy blank output missing: %s: %v", rel, err)
		}
	}
	out, stderr, code := c.run("agents", "owner-eye-template", "--create", "Private Doctor", "--template", "owners-eye-doctor", "--json")
	if code != 0 {
		for _, rel := range []string{".commandem/agents/private-doctor.toml", ".claude/agents/private-doctor.md"} {
			if _, err := os.Stat(filepath.Join(dir, rel)); !os.IsNotExist(err) {
				t.Fatalf("refused create left instance file %s: %v", rel, err)
			}
		}
		t.Fatalf("real template create exit=%d, want success; blank healthy and both refused-instance outputs absent; stderr=%s stdout=%s", code, stderr, out)
	}
	data, err := os.ReadFile(filepath.Join(dir, ".commandem/agents/private-doctor.toml"))
	if err != nil {
		t.Fatal(err)
	}
	got, err := agentdef.Decode(data, agentdef.FormatTOML)
	if err != nil {
		t.Fatal(err)
	}
	embedded, err := templates.Store().LoadTemplate("owners-eye-doctor")
	if err != nil {
		t.Fatal(err)
	}
	want := embedded.Definition
	want.Name, want.Slug = "Private Doctor", "private-doctor"
	want.Provenance.Template = &agentdef.TemplateRef{Name: "owners-eye-doctor", Version: 1}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("instantiation changed declaration beyond name/slug/template provenance: got=%+v want=%+v", got, want)
	}
	compiled, err := os.ReadFile(filepath.Join(dir, ".claude/agents/private-doctor.md"))
	if err != nil {
		t.Fatal(err)
	}
	start := bytes.Index(compiled, []byte("---\n"))
	if start < 0 {
		t.Fatal("compiled Claude target lacks frontmatter")
	}
	parts := bytes.SplitN(compiled[start+4:], []byte("---\n"), 2)
	if len(parts) != 2 {
		t.Fatal("compiled Claude target lacks closing frontmatter")
	}
	var fm struct {
		PermissionMode string   `yaml:"permissionMode"`
		Tools          []string `yaml:"tools"`
	}
	if err := yaml.Unmarshal(parts[0], &fm); err != nil {
		t.Fatal(err)
	}
	if fm.PermissionMode != "plan" || !reflect.DeepEqual(fm.Tools, []string{"Bash(commandem doctor --owner-eye --json:*)"}) {
		t.Fatalf("compiled policy broadened: %+v", fm)
	}
	if strings.TrimSpace(string(parts[1])) != strings.TrimSpace(want.System) {
		t.Fatal("compiled method differs from portable definition")
	}
	for _, rel := range []string{".codex/agents/private-doctor.toml", ".gemini/agents/private-doctor.md", ".agents/agents/private-doctor/agent.md"} {
		if _, err := os.Stat(filepath.Join(dir, rel)); !os.IsNotExist(err) {
			t.Fatalf("create unexpectedly wrote another engine target %s: %v", rel, err)
		}
	}
}

func TestOwnerEyeDoctorTemplateRefusalOpposites(t *testing.T) {
	t.Parallel()
	for _, extra := range [][]string{{"COMMANDEM_AGENT_RUN=1"}, {"COMMANDEM_PLUGIN=1"}} {
		t.Run(strings.SplitN(extra[0], "=", 2)[0], func(t *testing.T) {
			c := newCLI(t)
			dir := c.gitRepo("owner-eye-refusal")
			_, stderr, code := c.runEnv(extra, "agents", "owner-eye-refusal", "--create", "Refused Doctor", "--template", "owners-eye-doctor")
			if code != 1 || !strings.Contains(stderr, "refused") {
				t.Fatalf("unattended creation must remain refused: exit=%d stderr=%s", code, stderr)
			}
			for _, rel := range []string{".commandem/agents/refused-doctor.toml", ".claude/agents/refused-doctor.md"} {
				if _, err := os.Stat(filepath.Join(dir, rel)); !os.IsNotExist(err) {
					t.Fatalf("refusal wrote instance %s: %v", rel, err)
				}
			}
		})
	}
	t.Run("unknown-template", func(t *testing.T) {
		c := newCLI(t)
		dir := c.gitRepo("owner-eye-unknown")
		_, stderr, code := c.run("agents", "owner-eye-unknown", "--create", "Unknown Doctor", "--template", "synthetic-no-such-template")
		if code != 1 || !strings.Contains(stderr, "agent definition not found") {
			t.Fatalf("unknown template boundary changed: exit=%d stderr=%s", code, stderr)
		}
		for _, rel := range []string{".commandem/agents/unknown-doctor.toml", ".claude/agents/unknown-doctor.md"} {
			if _, err := os.Stat(filepath.Join(dir, rel)); !os.IsNotExist(err) {
				t.Fatalf("unknown template wrote %s: %v", rel, err)
			}
		}
	})
	t.Run("duplicate-instance", func(t *testing.T) {
		c := newCLI(t)
		dir := c.gitRepo("owner-eye-duplicate")
		if _, stderr, code := c.run("agents", "owner-eye-duplicate", "--create", "Existing Doctor", "--template", "owners-eye-doctor"); code != 0 {
			t.Fatalf("initial create: %d: %s", code, stderr)
		}
		before := map[string][]byte{}
		for _, rel := range []string{".commandem/agents/existing-doctor.toml", ".claude/agents/existing-doctor.md"} {
			data, err := os.ReadFile(filepath.Join(dir, rel))
			if err != nil {
				t.Fatal(err)
			}
			before[rel] = data
		}
		if _, stderr, code := c.run("agents", "owner-eye-duplicate", "--create", "Existing Doctor", "--template", "owners-eye-doctor"); code != 1 || !strings.Contains(stderr, "already exists") {
			t.Fatalf("duplicate create boundary changed: exit=%d stderr=%s", code, stderr)
		}
		for rel, data := range before {
			after, err := os.ReadFile(filepath.Join(dir, rel))
			if err != nil || !bytes.Equal(data, after) {
				t.Fatalf("duplicate changed %s: err=%v", rel, err)
			}
		}
	})
}
