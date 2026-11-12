package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/agentdef"
	agentcompile "github.com/CommandemAI/commandem/internal/agentdef/compile"
)

const checkTruthLiteral778 = `schema = "commandem.agent"
version = 1
name = "Check Fixture"
slug = "check-fixture"
description = "Synthetic inspection fixture."
system = "SYNTHETIC_CHECK_SYSTEM_778"
[routing]
engine = "local"
role = "worker"
[permissions]
mode = "plan"
policy = "fleet"
`

type checkTruthRun778 func(...string) (int, string, string)
type checkTruthFixture778 struct {
	root, support, project, tools string
	invoke                        checkTruthRun778
}
type checkTruthEntry778 struct {
	Mode     fs.FileMode
	Modified int64
	Data     string
}

func checkTruthWrite778(t *testing.T, path string, data []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal("INVALID_SETUP_CHECK_778", err)
	}
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal("INVALID_SETUP_CHECK_778", err)
	}
}
func checkTruthTree778(t *testing.T, root string) map[string]checkTruthEntry778 {
	t.Helper()
	result := map[string]checkTruthEntry778{}
	if _, err := os.Stat(root); errors.Is(err, os.ErrNotExist) {
		return result
	}
	err := filepath.WalkDir(root, func(path string, e fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		item := checkTruthEntry778{Mode: info.Mode(), Modified: info.ModTime().UnixNano()}
		if info.Mode().IsRegular() {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			item.Data = string(raw)
		} else if !info.IsDir() {
			return fmt.Errorf("unexpected nonregular fixture")
		}
		result[rel] = item
		return nil
	})
	if err != nil {
		t.Fatal("INVALID_WITNESS_CHECK_778", err)
	}
	return result
}
func checkTruthFixtureBuild778(t *testing.T) checkTruthFixture778 {
	t.Helper()
	root := t.TempDir()
	f := checkTruthFixture778{root: root, support: filepath.Join(root, "support"), project: filepath.Join(root, "project"), tools: filepath.Join(root, "tools")}
	for _, p := range []string{f.project, f.tools, filepath.Join(f.support, "projects")} {
		if err := os.MkdirAll(p, 0700); err != nil {
			t.Fatal("INVALID_SETUP_CHECK_778", err)
		}
	}
	// No user registry/definition, credential, actual Git or provider is involved.
	declaration := fmt.Sprintf("name = %q\nworking_dir = %q\n", "Check Truth 778", f.project)
	checkTruthWrite778(t, filepath.Join(f.support, "projects", "check-truth.toml"), []byte(declaration))
	for _, name := range []string{"claude", "codex", "gemini", "gh", "git", "curl", "wget", "ollama", "open", "osascript"} {
		p := filepath.Join(f.tools, name)
		checkTruthWrite778(t, p, []byte("#!/bin/sh\nprintf 'invoked\\n' >> \"$HOME/provider-called\"\nexit 97\n"))
		if err := os.Chmod(p, 0700); err != nil {
			t.Fatal("INVALID_SETUP_CHECK_778", err)
		}
	}
	return f
}
func checkTruthInvokeWitness778(t *testing.T, f checkTruthFixture778, args ...string) (int, string, string) {
	t.Helper()
	before := checkTruthTree778(t, f.project)
	registry := checkTruthTree778(t, filepath.Join(f.support, "projects"))
	code, out, diagnostic := f.invoke(args...)
	t.Logf("CHECK_COMMAND_778 %s", mustCheckTruthJSON778(t, map[string]any{"argv": args, "exit": code, "stdout": out, "stderr": diagnostic}))
	if !reflect.DeepEqual(before, checkTruthTree778(t, f.project)) || !reflect.DeepEqual(registry, checkTruthTree778(t, filepath.Join(f.support, "projects"))) {
		t.Fatal("INVALID_EFFECT_CHECK_778: command changed owned project/registry fixture")
	}
	if _, err := os.Stat(filepath.Join(f.root, "provider-called")); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("INVALID_EFFECT_CHECK_778: sentinel provider invoked or unresolved")
	}
	return code, out, diagnostic
}
func mustCheckTruthJSON778(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal("INVALID_LOG_CHECK_778", err)
	}
	return string(raw)
}
func checkTruthDecode778(t *testing.T, out string) (bool, []struct {
	Slug   string `json:"slug"`
	Target string `json:"target"`
	Path   string `json:"path"`
}) {
	t.Helper()
	var response struct {
		Check struct {
			OK    *bool `json:"ok"`
			Drift []struct {
				Slug   string `json:"slug"`
				Target string `json:"target"`
				Path   string `json:"path"`
			} `json:"drift"`
		} `json:"check"`
	}
	decoder := json.NewDecoder(strings.NewReader(out))
	if err := decoder.Decode(&response); err != nil {
		t.Fatal("INVALID_JSON_CHECK_778", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		t.Fatal("INVALID_JSON_CHECK_778: trailing JSON", err)
	}
	if response.Check.OK == nil || response.Check.Drift == nil {
		t.Fatal("INVALID_JSON_CHECK_778: missing Boolean or nonnull drift")
	}
	return *response.Check.OK, response.Check.Drift
}
func checkTruthSeedHealthy778(t *testing.T, f checkTruthFixture778, drift bool) {
	t.Helper()
	source := filepath.Join(f.project, ".commandem", "agents", "check-fixture.toml")
	checkTruthWrite778(t, source, []byte(checkTruthLiteral778))
	doc, err := agentdef.OpenProject(f.project).LoadProject("check-fixture")
	if err != nil || doc.Definition.Slug != "check-fixture" || doc.Definition.Model.ID != "" || doc.Definition.Routing.Engine != "local" {
		t.Fatal("INVALID_FIXTURE_CHECK_778: healthy definition rejected", err)
	}
	plans, err := agentcompile.CompileMany(doc.Definition, nil, f.project)
	if err != nil || len(plans) != 5 {
		t.Fatal("INVALID_FIXTURE_CHECK_778: healthy all-engine compile rejected", err)
	}
	expected := map[string]string{"claude": ".claude/agents/check-fixture.md", "codex": ".codex/agents/check-fixture.toml", "gemini": ".gemini/agents/check-fixture.md", "antigravity": ".agents/agents/check-fixture/agent.md"}
	seen := map[string]bool{}
	for _, plan := range plans {
		if string(plan.Target) == "local" {
			if len(plan.Files) != 0 {
				t.Fatal("INVALID_FIXTURE_CHECK_778: local plan has files")
			}
			continue
		}
		want, ok := expected[string(plan.Target)]
		if !ok || len(plan.Files) != 1 || filepath.ToSlash(plan.Files[0].Path) != want || seen[want] {
			t.Fatal("INVALID_FIXTURE_CHECK_778: unexpected target paths")
		}
		seen[want] = true
		file := plan.Files[0]
		slug, markerHash, found := agentcompile.ParseMarker(file.Data)
		body := agentcompile.StripMarkerLine(file.Data)
		independent := sha256.Sum256(body)
		if !found || slug != "check-fixture" || markerHash != hex.EncodeToString(independent[:])[:12] {
			t.Fatal("INVALID_FIXTURE_CHECK_778: generated marker hash mismatch")
		}
		checkTruthWrite778(t, filepath.Join(f.project, file.Path), file.Data)
	}
	if len(seen) != 4 {
		t.Fatal("INVALID_FIXTURE_CHECK_778: missing file target")
	}
	if drift {
		p := filepath.Join(f.project, expected["claude"])
		raw, err := os.ReadFile(p)
		if err != nil {
			t.Fatal(err)
		}
		checkTruthWrite778(t, p, append(raw, []byte("\nSYNTHETIC_HAND_EDIT_CHECK_778\n")...))
	}
}
func checkTruthC0Cases778(t *testing.T, create func(*testing.T) checkTruthFixture778) {
	for _, kind := range []string{"empty", "valid-clean", "missing-targets", "unmarked-target", "source-changed-self-current", "future-readable", "drift"} {
		t.Run(kind, func(t *testing.T) {
			f := create(t)
			if kind != "empty" {
				checkTruthSeedHealthy778(t, f, kind == "drift")
			}
			switch kind {
			case "missing-targets":
				for _, rel := range []string{".claude/agents/check-fixture.md", ".codex/agents/check-fixture.toml", ".gemini/agents/check-fixture.md", ".agents/agents/check-fixture/agent.md"} {
					if err := os.Remove(filepath.Join(f.project, rel)); err != nil {
						t.Fatal("INVALID_SETUP_CHECK_778", err)
					}
				}
			case "unmarked-target":
				checkTruthWrite778(t, filepath.Join(f.project, ".claude", "agents", "check-fixture.md"), []byte("Hand-authored synthetic file without a Commandem marker.\n"))
			case "source-changed-self-current":
				raw := strings.Replace(checkTruthLiteral778, "SYNTHETIC_CHECK_SYSTEM_778", "CHANGED_SYNTHETIC_SYSTEM_778", 1)
				checkTruthWrite778(t, filepath.Join(f.project, ".commandem", "agents", "check-fixture.toml"), []byte(raw))
			case "future-readable":
				raw := strings.Replace(checkTruthLiteral778, "version = 1", "version = 2", 1)
				checkTruthWrite778(t, filepath.Join(f.project, ".commandem", "agents", "check-fixture.toml"), []byte(raw))
			}
			code, out, diagnostic := checkTruthInvokeWitness778(t, f, "agents", "Check Truth 778", "--check", "--json")
			ok, drift := checkTruthDecode778(t, out)
			wantCode := 0
			if kind == "drift" {
				wantCode = 1
			}
			if code != wantCode || diagnostic != "" || ok != (kind != "drift") {
				t.Fatal("CHECK_HEALTHY_DISCRIMINATION_778", code, out, diagnostic)
			}
			if kind == "drift" {
				if len(drift) != 1 || drift[0].Slug != "check-fixture" || drift[0].Target != "claude" || filepath.ToSlash(drift[0].Path) != ".claude/agents/check-fixture.md" {
					t.Fatal("CHECK_REAL_DRIFT_778: exact marked hand edit not named", out)
				}
			} else if len(drift) != 0 {
				t.Fatal("CHECK_HEALTHY_778: fabricated drift", out)
			}
			humanCode, human, humanErr := checkTruthInvokeWitness778(t, f, "agents", "Check Truth 778", "--check")
			if humanCode != wantCode || humanErr != "" {
				t.Fatal("CHECK_HEALTHY_HUMAN_778", humanCode, human, humanErr)
			}
			if kind == "drift" {
				if !strings.Contains(human, "drifted: check-fixture (claude)") || strings.Contains(human, "agents: no drift.") {
					t.Fatal("CHECK_REAL_DRIFT_HUMAN_778", human)
				}
			} else if strings.TrimSpace(human) != "agents: no drift." {
				t.Fatal("CHECK_HEALTHY_HUMAN_778", human)
			}
		})
	}
}
func checkTruthSeedFailure778(t *testing.T, f checkTruthFixture778, kind string) []string {
	t.Helper()
	source := filepath.Join(f.project, ".commandem", "agents", "check-fixture.toml")
	raw := checkTruthLiteral778
	var expected []string
	switch kind {
	case "malformed":
		raw = "schema = [\n"
		expected = []string{"commandem: check-fixture:", "corrupt agent definition"}
	case "slug-mismatch":
		raw = strings.Replace(raw, "slug = \"check-fixture\"", "slug = \"different-fixture\"", 1)
		expected = []string{"commandem: check-fixture:", "stored slug"}
	case "ambiguous":
		// Prove BOTH regular-file payloads independently before the resolver
		// refuses ambiguity. A malformed alternative is not this control.
		sibling := []byte(`{"schema":"commandem.agent","version":1,"name":"Check Fixture","slug":"check-fixture"}`)
		for _, input := range []struct {
			raw    []byte
			format agentdef.Format
		}{{[]byte(raw), agentdef.FormatTOML}, {sibling, agentdef.FormatJSON}} {
			def, err := agentdef.Decode(input.raw, input.format)
			if err != nil {
				t.Fatal("INVALID_DELIVERY_CHECK_778: ambiguous sibling independently failed Decode", input.format, err)
			}
			if err := agentdef.Validate(def); err != nil {
				t.Fatal("INVALID_DELIVERY_CHECK_778: ambiguous sibling independently failed Validate", input.format, err)
			}
			if def.Schema != "commandem.agent" || def.Version != 1 || def.Slug != "check-fixture" || def.Name != "Check Fixture" {
				t.Fatal("INVALID_DELIVERY_CHECK_778: ambiguous sibling identity differs", input.format)
			}
			sum := sha256.Sum256(input.raw)
			t.Logf("CHECK_AMBIGUOUS_SIBLING_VALID_778 format=%s source_sha256=sha256:%x source_bytes=%d", input.format, sum, len(input.raw))
		}
		checkTruthWrite778(t, filepath.Join(f.project, ".commandem", "agents", "check-fixture.json"), sibling)
		expected = []string{"commandem: check-fixture:", "ambiguous agent slug"}
	case "compile-refusal":
		raw += "\n[model]\nid = \"claude-synthetic-check-fixture\"\n"
		expected = []string{"commandem: compile check-fixture:", "engine mismatch"}
	default:
		t.Fatal("INVALID_FIXTURE_CHECK_778: unknown failure case")
	}
	checkTruthWrite778(t, source, []byte(raw))
	doc, loadErr := agentdef.OpenProject(f.project).LoadProject("check-fixture")
	if kind == "compile-refusal" {
		if loadErr != nil {
			t.Fatal("INVALID_DELIVERY_CHECK_778: valid definition did not load", loadErr)
		}
		_, err := agentcompile.CompileMany(doc.Definition, nil, f.project)
		if err == nil || !strings.Contains(err.Error(), "engine mismatch") {
			t.Fatal("INVALID_DELIVERY_CHECK_778: default all-target attempt did not stop at expected Codex refusal", err)
		}
	} else if loadErr == nil || !strings.Contains(loadErr.Error(), expected[1]) {
		t.Fatal("INVALID_DELIVERY_CHECK_778: expected stored regular-data refusal not delivered", loadErr)
	}
	sum := sha256.Sum256([]byte(raw))
	t.Logf("CHECK_FAILURE_DELIVERED_778 kind=%s source_sha256=sha256:%x source_bytes=%d stage=%s", kind, sum, len(raw), map[bool]string{true: "compile", false: "load"}[kind == "compile-refusal"])
	return expected
}
func checkTruthC1Cases778(t *testing.T, create func(*testing.T) checkTruthFixture778) {
	// compile-refusal is no longer a check failure: an incompatible engine is a
	// reported skip (see checkTruthContractErrors778's compile-refusal case).
	for _, kind := range []string{"malformed", "slug-mismatch", "ambiguous"} {
		t.Run(kind, func(t *testing.T) {
			f := create(t)
			expected := checkTruthSeedFailure778(t, f, kind)
			code, out, diagnostic := checkTruthInvokeWitness778(t, f, "agents", "Check Truth 778", "--check", "--json")
			ok, drift := checkTruthDecode778(t, out)
			humanCode, human, humanErr := checkTruthInvokeWitness778(t, f, "agents", "Check Truth 778", "--check")
			if len(drift) != 0 {
				t.Fatal("INVALID_CHECK_778: definition refusal fabricated drift", out)
			}
			if code == 0 && ok && humanCode == 0 && strings.TrimSpace(human) == "agents: no drift." {
				for _, token := range expected {
					if !strings.Contains(diagnostic, token) || !strings.Contains(humanErr, token) {
						t.Fatal("INVALID_CHECK_778: expected inspection diagnostic not delivered", diagnostic, humanErr)
					}
				}
				t.Fatal("CHECK_INSPECTION_FALSE_SUCCESS_778: actual definition-inspection failure discarded; JSON ok=true and human no-drift with exit0")
			}
			if code != 1 || ok || humanCode != 1 || strings.Contains(human, "agents: no drift.") {
				t.Fatal("INVALID_CHECK_778: unexpected nonmatching outcome", code, out, diagnostic, humanCode, human, humanErr)
			}
		})
	}
}

func checkTruthNewCobra778(t *testing.T) checkTruthFixture778 {
	t.Helper()
	f := checkTruthFixtureBuild778(t)
	t.Setenv("HOME", f.root)
	t.Setenv("COMMANDEM_HOME", f.support)
	t.Setenv("POLARIS_HOME", "")
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	t.Setenv("COMMANDEM_NO_STASH_GUARD", "1")
	t.Setenv("PATH", f.tools)
	f.invoke = func(args ...string) (int, string, string) {
		oldOut, oldErr := os.Stdout, os.Stderr
		outR, outW, err := os.Pipe()
		if err != nil {
			t.Fatal("INVALID_CAPTURE_CHECK_778", err)
		}
		errR, errW, err := os.Pipe()
		if err != nil {
			outR.Close()
			outW.Close()
			t.Fatal("INVALID_CAPTURE_CHECK_778", err)
		}
		os.Stdout, os.Stderr = outW, errW
		defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
		type captured struct {
			raw []byte
			err error
		}
		read := func(r *os.File) <-chan captured {
			ch := make(chan captured, 1)
			go func() {
				raw, err := io.ReadAll(r)
				closeErr := r.Close()
				ch <- captured{raw, errors.Join(err, closeErr)}
			}()
			return ch
		}
		outDone, errDone := read(outR), read(errR)
		root := newRootCmd()
		root.SetOut(outW)
		root.SetErr(errW)
		root.SetIn(strings.NewReader(""))
		root.SetArgs(args)
		returned := root.Execute()
		closeErr := errors.Join(outW.Close(), errW.Close())
		out, diagnostic := <-outDone, <-errDone
		if err := errors.Join(closeErr, out.err, diagnostic.err); err != nil {
			t.Fatal("INVALID_CAPTURE_CHECK_778", err)
		}
		if returned == nil {
			return 0, string(out.raw), string(diagnostic.raw)
		}
		var exit *exitErr
		if !errors.As(returned, &exit) {
			t.Fatal("INVALID_PARSER_CHECK_778", returned)
		}
		return exit.code, string(out.raw), string(diagnostic.raw)
	}
	return f
}
func TestAgentCheckTruthCobraC0(t *testing.T) { checkTruthC0Cases778(t, checkTruthNewCobra778) }
func TestAgentCheckTruthCobraC1(t *testing.T) { checkTruthC1Cases778(t, checkTruthNewCobra778) }
