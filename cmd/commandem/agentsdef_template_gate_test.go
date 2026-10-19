package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	agentdeftemplates "github.com/CommandemAI/commandem/internal/agentdef/templates"
	"github.com/spf13/pflag"
)

func templateGateCobra(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	root := newRootCmd()
	var out, diagnostic bytes.Buffer
	root.SetOut(&out)
	root.SetErr(&diagnostic)
	root.SetArgs(args)
	err := root.Execute()
	code := 0
	var exit *exitErr
	if errors.As(err, &exit) {
		code = exit.code
	} else if err != nil {
		code = 2
		fmt.Fprintln(&diagnostic, err)
	}
	return code, out.String(), diagnostic.String()
}

func templateGateRegistry(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	support := filepath.Join(home, "support")
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", support)
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("COMMANDEM_NO_STASH_GUARD", "1")
	projects := filepath.Join(support, "projects")
	if err := os.MkdirAll(projects, 0700); err != nil {
		t.Fatal(err)
	}
	// The registered working tree deliberately does not exist: the handler's
	// project input is registry metadata, not a source/template/report lookup.
	raw := fmt.Sprintf("name = %q\nworking_dir = %q\n", "Bundle Project", filepath.Join(home, "absent-working-tree"))
	if err := os.WriteFile(filepath.Join(projects, "bundle.toml"), []byte(raw), 0600); err != nil {
		t.Fatal(err)
	}
	return support
}

func templateGateArgs(path string) []string {
	return []string{"agents", "Bundle Project", "--template-gate", "deep-researcher", "--evidence-path", path, "--json"}
}

func TestAgentTemplateGateCobraRegistryOnlyAndText(t *testing.T) {
	support := templateGateRegistry(t)
	before := nativeCaptureInventory615(t, support)
	path := "research/report 'quote' $(printf bad > BUNDLE_PWNED);.md"
	code, out, diagnostic := templateGateCobra(t, templateGateArgs(path)...)
	if code != 0 || diagnostic != "" {
		t.Fatal("authored bundle unavailable", code, out, diagnostic)
	}
	var response struct {
		Bundle agentdeftemplates.TemplateGateBundle `json:"template_gate_bundle"`
	}
	if err := json.Unmarshal([]byte(out), &response); err != nil || response.Bundle.Project != "Bundle Project" || response.Bundle.EvidencePath != path || response.Bundle.Status != "authored_unreviewed_not_written" {
		t.Fatal("wrong registry-only bundle", err, out)
	}
	args := templateGateArgs(path)
	args = args[:len(args)-1]
	code, out, diagnostic = templateGateCobra(t, args...)
	if code != 0 || diagnostic != "" || !strings.HasPrefix(out, "Authored builtin gate bundle: unreviewed, not written;") || !strings.Contains(out, `"template_gate_bundle"`) {
		t.Fatal("text disclosure unavailable", code, out, diagnostic)
	}
	if !reflect.DeepEqual(before, nativeCaptureInventory615(t, support)) {
		t.Fatal("handler changed the private registry fixture")
	}
}

func TestAgentTemplateGateCobraChangedAdmission(t *testing.T) {
	root := newRootCmd()
	agents, _, err := root.Find([]string{"agents"})
	if err != nil {
		t.Fatal(err)
	}
	agents.Flags().VisitAll(func(flag *pflag.Flag) {
		switch flag.Name {
		case "template-gate", "evidence-path", "json", "help":
			return
		}
		t.Run(flag.Name, func(t *testing.T) {
			support := templateGateRegistry(t)
			before := nativeCaptureInventory615(t, support)
			value := flag.DefValue
			switch flag.Value.Type() {
			case "string":
				value = ""
			case "bool":
				value = "false"
			default:
				t.Fatalf("new flag type requires a parser-valid Changed control: %s", flag.Value.Type())
			}
			if flag.Name == "check-findings" {
				value = "-"
			}
			args := append(templateGateArgs("research/report.md"), "--"+flag.Name+"="+value)
			code, out, diagnostic := templateGateCobra(t, args...)
			want := "template gate does not support --"
			if flag.Name == "check-findings" {
				want = "findings check does not support --"
			}
			if code != 2 || out != "" || !strings.Contains(diagnostic, want) || strings.Contains(diagnostic, "unknown flag") || !reflect.DeepEqual(before, nativeCaptureInventory615(t, support)) {
				t.Fatal("mixed changed flag escaped admission", code, out, diagnostic)
			}
		})
	})
}

func TestAgentTemplateGateCobraPathArityAndValueOwnership(t *testing.T) {
	templateGateRegistry(t)
	for _, path := range []string{"", " ", "../sk-private", "/sk-private", "research//sk-private", "research/./sk-private", "research/.COMMANDem/sk-private", "research/{{date}}.md", "research/*sk-private.md", "research/sk-private\n.md", `research\sk-private`, "C:sk-private"} {
		t.Run(fmt.Sprintf("path_%x", path), func(t *testing.T) {
			code, out, diagnostic := templateGateCobra(t, templateGateArgs(path)...)
			if code != 2 || out != "" || !strings.Contains(diagnostic, "explicit bounded, literal project-relative") || strings.Contains(diagnostic, "sk-private") {
				t.Fatal("invalid path leaked or escaped", code, out, diagnostic)
			}
		})
	}
	for name, args := range map[string][]string{
		"missing_evidence": {"agents", "Bundle Project", "--template-gate=deep-researcher", "--json"},
		"missing_template": {"agents", "Bundle Project", "--evidence-path=report.md", "--json"},
		"extra_operand":    append(templateGateArgs("report.md"), "sk-private-operand"),
		"dash_operand":     append(templateGateArgs("report.md"), "--", "--check-findings"),
	} {
		t.Run(name, func(t *testing.T) {
			code, out, diagnostic := templateGateCobra(t, args...)
			if code != 2 || out != "" || !strings.Contains(diagnostic, "usage: commandem agents") || strings.Contains(diagnostic, "sk-private") {
				t.Fatal("arity escaped", code, out, diagnostic)
			}
		})
	}
	for _, slug := range []string{"", "blank", "Deep-Researcher", "sk-private-template"} {
		args := templateGateArgs("report.md")
		args[3] = slug
		code, out, diagnostic := templateGateCobra(t, args...)
		if code != 2 || out != "" || !strings.Contains(diagnostic, "exact builtin deep-researcher") || strings.Contains(diagnostic, "sk-private") {
			t.Fatal("unknown builtin escaped or leaked", code, out, diagnostic)
		}
	}
	// Real pflag arity owns a value even when it looks like another selector.
	args := templateGateArgs("--check-findings")
	code, out, diagnostic := templateGateCobra(t, args...)
	if code != 0 || diagnostic != "" || !strings.Contains(out, `"evidence_path":"--check-findings"`) {
		t.Fatal("literal value was stolen by findings selector", code, out, diagnostic)
	}
	args = append(templateGateArgs("first.md"), "--evidence-path=last.md", "--template-gate=deep-researcher")
	code, out, diagnostic = templateGateCobra(t, args...)
	if code != 0 || diagnostic != "" || !strings.Contains(out, `"evidence_path":"last.md"`) {
		t.Fatal("documented pflag last-value semantics changed", code, out, diagnostic)
	}
}

func TestAgentTemplateGateCobraRegistryErrorsDoNotEcho(t *testing.T) {
	for _, kind := range []string{"unmatched", "malformed-pattern", "ambiguous", "partial-invalid"} {
		t.Run(kind, func(t *testing.T) {
			support := templateGateRegistry(t)
			pattern := "sk-secret-project-token"
			if kind == "malformed-pattern" {
				pattern += "\nprivate"
			}
			if kind == "ambiguous" {
				for i := range 2 {
					raw := fmt.Sprintf("name=%q\nworking_dir=%q\n", pattern+fmt.Sprint(i), filepath.Join(t.TempDir(), "absent"))
					if err := os.WriteFile(filepath.Join(support, "projects", fmt.Sprintf("secret-%d.toml", i)), []byte(raw), 0600); err != nil {
						t.Fatal(err)
					}
				}
			}
			if kind == "partial-invalid" {
				pattern = "Bundle Project"
				if err := os.WriteFile(filepath.Join(support, "projects", "invalid.toml"), []byte("name = [sk-secret-project-token"), 0600); err != nil {
					t.Fatal(err)
				}
			}
			before := nativeCaptureInventory615(t, support)
			args := templateGateArgs("report.md")
			args[1] = pattern
			code, out, diagnostic := templateGateCobra(t, args...)
			if code != 1 || out != "" || strings.Contains(diagnostic, "sk-secret") || !strings.HasPrefix(diagnostic, "commandem: template gate cannot select") || !reflect.DeepEqual(before, nativeCaptureInventory615(t, support)) {
				t.Fatal("registry refusal leaked/changed state", code, out, diagnostic)
			}
		})
	}
}
