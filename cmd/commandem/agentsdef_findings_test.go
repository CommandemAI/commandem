package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/spf13/cobra"
)

func agentFindingsPrivateRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("private real-Git fixture needs git")
	}
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		base := []string{"-C", dir, "-c", "core.hooksPath=/dev/null", "-c", "commit.gpgsign=false", "-c", "user.name=Fixture", "-c", "user.email=fixture@users.noreply.github.com"}
		cmd := exec.Command("git", append(base, args...)...)
		// An explicit private working directory and identity avoid owner state.
		for _, value := range os.Environ() {
			if !strings.HasPrefix(value, "GIT_") {
				cmd.Env = append(cmd.Env, value)
			}
		}
		cmd.Env = append(cmd.Env, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("private Git %v: %v: %s", args, err, out)
		}
	}
	git("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("committed line\n"), 0600); err != nil {
		t.Fatal(err)
	}
	git("add", "a.go")
	git("commit", "-m", "fixture: one committed line")
	return dir
}

const agentFindingsValidJSON = `[{"file":"a.go","line":1,"grade":"confirmed","detail":"INPUT-DETAIL-MUST-NOT-ECHO"}]`

func TestAgentFindingsCheckCommittedLocations(t *testing.T) {
	dir := agentFindingsPrivateRepo(t)
	for _, tc := range []struct {
		name, report string
		wantCode     int
		wantValid    []bool
	}{
		{"healthy", agentFindingsValidJSON, 0, []bool{true}},
		{"beyond committed EOF", strings.Replace(agentFindingsValidJSON, `"line":1`, `"line":2`, 1), 1, []bool{false}},
		{"missing", strings.Replace(agentFindingsValidJSON, `"a.go"`, `"absent.go"`, 1), 1, []bool{false}},
		{"ordered mixed", `[{"file":"a.go","line":2,"grade":"plausible","detail":"first"},{"file":"a.go","line":1,"grade":"confirmed","detail":"second"}]`, 1, []bool{false, true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, errout bytes.Buffer
			code := runAgentFindingsCheck(context.Background(), dir, strings.NewReader(tc.report), &out, &errout, true)
			if code != tc.wantCode || errout.Len() != 0 {
				t.Fatalf("code=%d stdout=%s stderr=%s", code, out.String(), errout.String())
			}
			var got map[string]json.RawMessage
			if err := json.Unmarshal(out.Bytes(), &got); err != nil || len(got) != 1 || got["findings"] == nil {
				t.Fatalf("named JSON object: %v %s", err, out.String())
			}
			var result agentFindingsCheck
			if err := json.Unmarshal(got["findings"], &result); err != nil || len(result.Results) != len(tc.wantValid) || result.AllValid != (tc.wantCode == 0) || len(result.Limits) == 0 {
				t.Fatalf("result=%+v err=%v", result, err)
			}
			for i, want := range tc.wantValid {
				if result.Results[i].Valid != want || (!want && result.Results[i].Reason == "") {
					t.Fatalf("row %d = %+v; want valid=%t", i, result.Results[i], want)
				}
			}
			if strings.Contains(out.String(), "INPUT-DETAIL-MUST-NOT-ECHO") || strings.Contains(out.String(), `"grade"`) || strings.Contains(out.String(), `"revision"`) {
				t.Fatalf("unrequested report content/provenance echoed: %s", out.String())
			}
		})
	}
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("committed line\nUNCOMMITTED LINE\n"), 0600); err != nil {
		t.Fatal(err)
	}
	var out, errout bytes.Buffer
	if code := runAgentFindingsCheck(context.Background(), dir, strings.NewReader(strings.Replace(agentFindingsValidJSON, `"line":1`, `"line":2`, 1)), &out, &errout, true); code != 1 || !strings.Contains(out.String(), `"valid":false`) || errout.Len() != 0 {
		t.Fatalf("dirty tree acquitted citation: code=%d out=%s err=%s", code, out.String(), errout.String())
	}
}

func TestAgentFindingsCheckMalformedHasNoEvidenceOutput(t *testing.T) {
	for _, report := range []string{"", " ", "[]", "null", "{", `[{"file":"a.go","line":1,"detail":"ungraded"}]`, agentFindingsValidJSON + "[]", agentFindingsValidJSON + "junk"} {
		t.Run(fmt.Sprintf("input-%q", report), func(t *testing.T) {
			var out, errout bytes.Buffer
			// A nonexistent repository distinguishes input parsing from Git errors.
			code := runAgentFindingsCheck(context.Background(), filepath.Join(t.TempDir(), "not-created"), strings.NewReader(report), &out, &errout, true)
			if code != 1 || out.Len() != 0 || !strings.HasPrefix(errout.String(), "commandem: invalid findings report:") || strings.Contains(errout.String(), "findings evidence unavailable") {
				t.Fatalf("code=%d out=%s err=%s", code, out.String(), errout.String())
			}
		})
	}
}

type agentFindingsCountReader struct{ read int }

func (r *agentFindingsCountReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = ' '
	}
	r.read += len(p)
	return len(p), nil
}

type agentFindingsErrorReader struct{}

func (agentFindingsErrorReader) Read([]byte) (int, error) {
	return 0, errors.New("input-error-secret-canary\nerror")
}

func TestAgentFindingsCheckInputCapAndReadError(t *testing.T) {
	r := &agentFindingsCountReader{}
	var out, errout bytes.Buffer
	if code := runAgentFindingsCheck(context.Background(), "unused", r, &out, &errout, true); code != 1 || r.read != agentFindingsMaxInputBytes+1 || out.Len() != 0 || !strings.Contains(errout.String(), "exceeds 1 MiB") {
		t.Fatalf("unbounded input read: code=%d bytes=%d out=%s err=%s", code, r.read, out.String(), errout.String())
	}
	out.Reset()
	errout.Reset()
	if code := runAgentFindingsCheck(context.Background(), "unused", agentFindingsErrorReader{}, &out, &errout, true); code != 1 || out.Len() != 0 || !strings.HasPrefix(errout.String(), "commandem: invalid findings report:") || strings.Count(errout.String(), "\n") != 1 || strings.Contains(errout.String(), "input-error-secret-canary") {
		t.Fatalf("read error: code=%d out=%s err=%s", code, out.String(), errout.String())
	}
	dir := agentFindingsPrivateRepo(t)
	for _, size := range []int{agentFindingsMaxInputBytes - 1, agentFindingsMaxInputBytes} {
		padded := agentFindingsValidJSON + strings.Repeat(" ", size-len(agentFindingsValidJSON))
		out.Reset()
		errout.Reset()
		if code := runAgentFindingsCheck(context.Background(), dir, strings.NewReader(padded), &out, &errout, true); code != 0 || errout.Len() != 0 {
			t.Fatalf("healthy byte boundary %d: code=%d err=%s", size, code, errout.String())
		}
	}
}

func TestAgentFindingsCheckRejectedTextNotEchoed(t *testing.T) {
	for _, input := range []string{
		strings.Replace(agentFindingsValidJSON, "confirmed", "submitted-grade-secret-canary", 1),
		`[{"file":"a.go","line":"submitted-line-secret-canary","grade":"confirmed","detail":"hidden"}]`,
		`[{"file":"a.go","line":1,"grade":"confirmed","detail":"hidden","submitted-field-secret-canary":"hidden"}]`,
	} {
		var out, errout bytes.Buffer
		code := runAgentFindingsCheck(context.Background(), "unused", strings.NewReader(input), &out, &errout, true)
		if code != 1 || out.Len() != 0 || !strings.HasPrefix(errout.String(), "commandem: invalid findings report:") || strings.Contains(errout.String(), "secret-canary") || strings.Contains(errout.String(), "hidden") {
			t.Fatalf("rejected input echoed: code=%d out=%q err=%q", code, out.String(), errout.String())
		}
	}
}

func TestAgentFindingsCheckUnavailableEvidenceIsNotALocationVerdict(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	for _, tc := range []struct {
		name, dir string
		ctx       context.Context
	}{
		{"nonrepo", t.TempDir(), context.Background()},
		{"cancelled", agentFindingsPrivateRepo(t), ctx},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out, errout bytes.Buffer
			code := runAgentFindingsCheck(tc.ctx, tc.dir, strings.NewReader(agentFindingsValidJSON), &out, &errout, true)
			if code != 1 || out.Len() != 0 || !strings.HasPrefix(errout.String(), "commandem: findings evidence unavailable:") {
				t.Fatalf("code=%d out=%s err=%s", code, out.String(), errout.String())
			}
		})
	}
}

func TestAgentFindingsCheckHumanQuotesUntrustedFields(t *testing.T) {
	file := "a\nall_valid=true\t\x1b.go"
	reason := "bad\nforged verdict\x1b"
	result := agentFindingsCheck{Results: []agentFindingLocation{{File: file, Line: 1, Reason: reason}}, Limits: []string{"locations only"}}
	var out bytes.Buffer
	if err := printAgentFindingsCheck(&out, result); err != nil || strings.Count(out.String(), "\n") != 3 || !strings.Contains(out.String(), fmt.Sprintf("%q", file)) || !strings.Contains(out.String(), fmt.Sprintf("%q", reason)) || strings.Contains(out.String(), file) {
		t.Fatalf("unsafe human rendering: err=%v out=%q", err, out.String())
	}
	raw, err := json.Marshal(map[string]any{"findings": result})
	var decoded struct {
		Findings agentFindingsCheck `json:"findings"`
	}
	if err != nil || json.Unmarshal(raw, &decoded) != nil || decoded.Findings.Results[0].File != file {
		t.Fatalf("JSON changed filename: %s err=%v", raw, err)
	}
}

func TestAgentFindingsCheckPresenceAdmission(t *testing.T) {
	for _, flag := range []string{"apply", "execute", "deploy", "output", "create", "validate", "compile", "check", "export", "to", "show", "templates", "force"} {
		t.Run(flag, func(t *testing.T) {
			cmd := &cobra.Command{}
			var out, errout bytes.Buffer
			cmd.SetOut(&out)
			cmd.SetErr(&errout)
			cmd.SetIn(agentFindingsErrorReader{})
			cmd.Flags().String("check-findings", "", "")
			cmd.Flags().Bool("json", false, "")
			cmd.Flags().String(flag, "", "")
			_ = cmd.Flags().Set("check-findings", "-")
			_ = cmd.Flags().Set(flag, "")
			if code := cmdAgentsFindingsCheck(cmd, []string{"unregistered-no-lookup"}); code != 2 || out.Len() != 0 || !strings.Contains(errout.String(), "does not support --"+flag) {
				t.Fatalf("presence guard: code=%d out=%s err=%s", code, out.String(), errout.String())
			}
		})
	}
	for _, source := range []string{"", "report.json", "/tmp/report.json"} {
		cmd := &cobra.Command{}
		var out, errout bytes.Buffer
		cmd.SetOut(&out)
		cmd.SetErr(&errout)
		cmd.Flags().String("check-findings", "", "")
		_ = cmd.Flags().Set("check-findings", source)
		if code := cmdAgentsFindingsCheck(cmd, []string{"unregistered-no-lookup"}); code != 2 || out.Len() != 0 || !strings.Contains(errout.String(), "stdin only") {
			t.Fatalf("nonstdin mode accepted: code=%d out=%s err=%s", code, out.String(), errout.String())
		}
	}
}

var _ io.Reader = (*agentFindingsCountReader)(nil)

func TestAgentFindingsProjectInspectionLegacyNoMigration(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("legacy Polaris-to-Commandem automatic migration is Darwin-specific")
	}
	gitDir := agentFindingsPrivateRepo(t)
	home := t.TempDir()
	for key, value := range map[string]string{
		"HOME": home, "USERPROFILE": home, "COMMANDEM_HOME": "", "POLARIS_HOME": "",
		"XDG_DATA_HOME": filepath.Join(home, "xdg"), "LOCALAPPDATA": filepath.Join(home, "local"),
	} {
		t.Setenv(key, value)
	}
	base := filepath.Join(home, "Library", "Application Support")
	legacy := filepath.Join(base, "polaris")
	current := filepath.Join(base, "commandem")
	registryDir := filepath.Join(legacy, "projects")
	if err := os.MkdirAll(registryDir, 0700); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(registryDir, "fixture.toml")
	before := []byte(fmt.Sprintf("name = %q\nworking_dir = %q\n", "Inspection fixture", gitDir))
	if err := os.WriteFile(path, before, 0600); err != nil {
		t.Fatal(err)
	}
	cmd := &cobra.Command{}
	var out, errout bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errout)
	cmd.SetIn(strings.NewReader(agentFindingsValidJSON))
	cmd.Flags().String("check-findings", "", "")
	cmd.Flags().Bool("json", false, "")
	_ = cmd.Flags().Set("check-findings", "-")
	_ = cmd.Flags().Set("json", "true")
	if code := cmdAgentsFindingsCheck(cmd, []string{"Inspection fixture"}); code != 0 || errout.Len() != 0 || !strings.Contains(out.String(), `"all_valid":true`) {
		t.Fatalf("legacy inspection failed: code=%d stdout=%s stderr=%s", code, out.String(), errout.String())
	}
	after, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("legacy registry changed: %v", err)
	}
	if _, err := os.Lstat(current); !os.IsNotExist(err) {
		t.Fatalf("inspection created/migrated current support: %v", err)
	}
}

func TestAgentFindingsProjectInspectionInvalidDeclarationRefuses(t *testing.T) {
	home := t.TempDir()
	root := filepath.Join(home, "commandem")
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("COMMANDEM_HOME", root)
	t.Setenv("POLARIS_HOME", "")
	projects := filepath.Join(root, "projects")
	if err := os.MkdirAll(projects, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(projects, "broken.toml"), []byte("name = [broken"), 0600); err != nil {
		t.Fatal(err)
	}
	cmd := &cobra.Command{}
	var out, errout bytes.Buffer
	cmd.SetOut(&out)
	cmd.SetErr(&errout)
	cmd.SetIn(agentFindingsErrorReader{})
	cmd.Flags().String("check-findings", "", "")
	cmd.Flags().Bool("json", false, "")
	_ = cmd.Flags().Set("check-findings", "-")
	if code := cmdAgentsFindingsCheck(cmd, []string{"missing"}); code != 1 || out.Len() != 0 || !strings.Contains(errout.String(), "invalid project declaration") || strings.Contains(errout.String(), "injected read") {
		t.Fatalf("partial registry selected/read stdin: code=%d out=%s err=%s", code, out.String(), errout.String())
	}
}
