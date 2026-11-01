//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/agentattribution"
)

type attributionCLIFixture struct {
	home, state               string
	binaryCalls, versionCalls int
}

func attributionCLITestFixture(t *testing.T) *attributionCLIFixture {
	t.Helper()
	home, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	state := filepath.Join(home, "state")
	if e = os.Mkdir(state, 0700); e != nil {
		t.Fatal(e)
	}
	for _, key := range []string{"COMMANDEM_PLUGIN", "COMMANDEM_AGENT_RUN", "POLARIS_HOME", "CLAUDE_CONFIG_DIR", "CODEX_HOME", "GEMINI_CLI_HOME", "GROK_HOME", "COPILOT_HOME"} {
		t.Setenv(key, "")
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", state)
	t.Setenv("COMMANDEM_NO_DOTENV", "1")
	oldBinary, oldVersion := doctorAttributionBinary, doctorAttributionVersion
	f := &attributionCLIFixture{home: home, state: state}
	doctorAttributionBinary = func(agentattribution.Agent) string { f.binaryCalls++; return "" }
	doctorAttributionVersion = func(context.Context, string, string) agentattribution.VersionEvidence {
		f.versionCalls++
		t.Error("unexpected version probe")
		return agentattribution.VersionEvidence{State: agentattribution.Unknown}
	}
	t.Cleanup(func() { doctorAttributionBinary, doctorAttributionVersion = oldBinary, oldVersion })
	return f
}
func attributionCLIWrite(t *testing.T, path string, raw []byte) {
	t.Helper()
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(path, raw, 0600); e != nil {
		t.Fatal(e)
	}
}
func attributionCLICapture(t *testing.T, call func() int) (int, string, string) {
	t.Helper()
	out, e := os.CreateTemp(t.TempDir(), "out")
	if e != nil {
		t.Fatal(e)
	}
	defer out.Close()
	errout, e := os.CreateTemp(t.TempDir(), "err")
	if e != nil {
		t.Fatal(e)
	}
	defer errout.Close()
	oldOut, oldErr := os.Stdout, os.Stderr
	os.Stdout, os.Stderr = out, errout
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
	code := call()
	read := func(f *os.File) string {
		if _, e = f.Seek(0, 0); e != nil {
			t.Fatal(e)
		}
		b, e := io.ReadAll(f)
		if e != nil {
			t.Fatal(e)
		}
		return string(b)
	}
	return code, read(out), read(errout)
}
func attributionCLIExec(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	return attributionCLICapture(t, func() int { return execute(args) })
}
func attributionCLIJSON(t *testing.T, raw string) doctorAttributionOutput {
	t.Helper()
	d := json.NewDecoder(strings.NewReader(raw))
	var result doctorAttributionOutput
	if e := d.Decode(&result); e != nil {
		t.Fatalf("one object required: %v", e)
	}
	var trailing any
	if e := d.Decode(&trailing); e != io.EOF {
		t.Fatalf("extra JSON/stdout: %v", e)
	}
	if !strings.HasPrefix(strings.TrimSpace(raw), "{") || result.Items == nil {
		t.Fatal("object/non-nil items contract")
	}
	return result
}

type attributionCLIFile struct {
	Mode os.FileMode
	Sum  [32]byte
	Link string
}

func attributionCLITree(t *testing.T, root string) map[string]attributionCLIFile {
	t.Helper()
	result := map[string]attributionCLIFile{}
	e := filepath.WalkDir(root, func(path string, d os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		info, e := d.Info()
		if e != nil {
			return e
		}
		rel, e := filepath.Rel(root, path)
		if e != nil {
			return e
		}
		v := attributionCLIFile{Mode: info.Mode()}
		if info.Mode().IsRegular() {
			raw, e := os.ReadFile(path)
			if e != nil {
				return e
			}
			v.Sum = sha256.Sum256(raw)
		} else if info.Mode()&os.ModeSymlink != 0 {
			v.Link, e = os.Readlink(path)
			if e != nil {
				return e
			}
		}
		result[rel] = v
		return nil
	})
	if e != nil {
		t.Fatal(e)
	}
	return result
}
func attributionCLIPrivateAbsent(t *testing.T, out, errout string, private ...string) {
	t.Helper()
	for _, value := range private {
		if value != "" && strings.Contains(out+errout, value) {
			t.Fatal("private fixture content leaked")
		}
	}
}
func attributionCLIKnownClaude(t *testing.T, f *attributionCLIFixture) {
	t.Helper()
	doctorAttributionBinary = func(a agentattribution.Agent) string {
		f.binaryCalls++
		if a == agentattribution.Claude {
			return "/synthetic/version-only"
		}
		return ""
	}
	doctorAttributionVersion = func(ctx context.Context, binary, selected string) agentattribution.VersionEvidence {
		f.versionCalls++
		if ctx.Err() != nil {
			t.Fatal("unexpected cancelled fake")
		}
		if binary != "/synthetic/version-only" || !filepath.IsAbs(selected) {
			t.Fatal("fake selected root not delivered")
		}
		return agentattribution.ParseVersion([]byte("Claude Code 2.1.281"))
	}
}
func TestDoctorAttributionCLIDefaultSixRowsReadOnly(t *testing.T) {
	f := attributionCLITestFixture(t)
	secret := "SYNTHETIC_PRIVATE_STATE_CANARY"
	attributionCLIWrite(t, filepath.Join(f.home, ".claude", "settings.json"), []byte(`{"secret":"`+secret+`"}`))
	attributionCLIWrite(t, filepath.Join(f.state, "prefs.json"), []byte(`{"private":"`+secret+`"}`))
	before := attributionCLITree(t, f.home)
	code, out, errout := attributionCLIExec(t, "doctor", "--attribution", "--json")
	if code != 0 || errout != "" {
		t.Fatalf("report exit%d stderr%q", code, errout)
	}
	r := attributionCLIJSON(t, out)
	want := []agentattribution.Agent{agentattribution.Claude, agentattribution.Codex, agentattribution.Gemini, agentattribution.Copilot, agentattribution.Aider, agentattribution.Grok}
	if len(r.Items) != len(want) {
		t.Fatal("missing report row")
	}
	for i, item := range r.Items {
		if item.Agent != want[i] || item.Commit.Effective != agentattribution.EffectiveUnknown || item.PR.Effective != agentattribution.EffectiveUnknown {
			t.Fatalf("row order/effective boundary: %d", i)
		}
	}
	if f.binaryCalls != 6 || f.versionCalls != 0 {
		t.Fatalf("resolver/probe calls%d/%d", f.binaryCalls, f.versionCalls)
	}
	if !reflect.DeepEqual(before, attributionCLITree(t, f.home)) {
		t.Fatal("read-only tree changed")
	}
	attributionCLIPrivateAbsent(t, out, errout, secret, f.home)
}
func TestDoctorAttributionCLIUnknownAdaptersDoNotProbeOrDecode(t *testing.T) {
	for _, agent := range []string{"codex", "gemini", "aider", "grok"} {
		t.Run(agent, func(t *testing.T) {
			f := attributionCLITestFixture(t)
			secret := "SYNTHETIC_AUTH_SENTINEL"
			for _, name := range []string{".codex/config.toml", ".gemini/settings.json", ".grok/config.json", ".aider.conf.yml", ".copilot/config.json"} {
				attributionCLIWrite(t, filepath.Join(f.home, name), []byte("malformed "+secret))
			}
			doctorAttributionBinary = func(a agentattribution.Agent) string {
				f.binaryCalls++
				if string(a) != agent {
					t.Fatal("wrong adapter")
				}
				return "/synthetic/never-executed"
			}
			before := attributionCLITree(t, f.home)
			code, out, errout := attributionCLIExec(t, "doctor", "--attribution", "--agent", agent, "--json")
			if code != 0 || errout != "" {
				t.Fatalf("unknown adapter report: %d %q", code, errout)
			}
			r := attributionCLIJSON(t, out)
			if len(r.Items) != 1 || string(r.Items[0].Agent) != agent || r.Items[0].Commit.Configured != agentattribution.ConfigUnknown || r.Items[0].ApplySupported {
				t.Fatal("unsupported adapter promoted to configured/applicable")
			}
			if f.binaryCalls != 1 || f.versionCalls != 0 {
				t.Fatalf("calls%d/%d", f.binaryCalls, f.versionCalls)
			}
			if !reflect.DeepEqual(before, attributionCLITree(t, f.home)) {
				t.Fatal("unsupported adapter changed state")
			}
			attributionCLIPrivateAbsent(t, out, errout, secret, f.home)
		})
	}
	// These counters prove no version call, and poisoned state plus dispatch's
	// explicit adapter branch bounds decoding. They are not a universal syscall
	// audit or proof that arbitrary third-party --version programs cannot write.
}
func TestDoctorAttributionCLIRejectsInvalidBeforeObservation(t *testing.T) {
	cases := [][]string{
		{"--attribution=false"}, {"--agent", "claude"}, {"--attribution", "--agent", "unknown"}, {"--attribution", "--agent", ""},
		{"--attribution", "--agent", "claude", "--agent", "claude"}, {"--attribution", "--scope", "user", "--scope=user"}, {"--attribution", "--profile", "default", "--profile=default"}, {"--attribution", "--json", "--json"},
		{"--attribution", "--deps"}, {"--attribution", "--missions"}, {"--attribution", "--owner-eye"}, {"--attribution", "--scope", "effective"}, {"--attribution", "--scope", "project_local"},
		{"--attribution", "--scope", "project"}, {"--attribution", "--scope", "user", "Exact"}, {"--attribution", "One", "Two"}, {"--attribution", ""}, {"--attribution", "--project", "Exact"},
		{"--attribution", "--profile", "named"}, {"--attribution", "--agent", "aider", "--profile", "named"}, {"--attribution", "--apply"}, {"--attribution", "--apply", "--agent", "claude"}, {"--attribution", "--apply", "--agent", "codex", "--scope", "user"},
		{"--attribution", "--unknown-private-flag=SYNTHETIC_BAD_FLAG_CANARY"}, {"--attribution", "--agent"},
	}
	for i, args := range cases {
		t.Run(fmt.Sprint(i), func(t *testing.T) {
			f := attributionCLITestFixture(t)
			before := attributionCLITree(t, f.home)
			code, out, errout := attributionCLIExec(t, append([]string{"doctor"}, args...)...)
			if code != 2 || out != "" || errout != "commandem: attribution invalid_invocation.\n" {
				t.Fatalf("isolated argv refusal got exit%d out%q err%q", code, out, errout)
			}
			if f.binaryCalls != 0 || f.versionCalls != 0 {
				t.Fatal("invalid argv observed provider")
			}
			if !reflect.DeepEqual(before, attributionCLITree(t, f.home)) {
				t.Fatal("invalid argv changed state")
			}
			attributionCLIPrivateAbsent(t, out, errout, "SYNTHETIC_BAD_FLAG_CANARY", f.home)
		})
	}
}
func TestDoctorAttributionCLIRealApplyGuardsPrecedeSelection(t *testing.T) {
	for _, marker := range []string{"COMMANDEM_AGENT_RUN", "COMMANDEM_PLUGIN"} {
		t.Run(marker, func(t *testing.T) {
			f := attributionCLITestFixture(t)
			t.Setenv(marker, "1")
			attributionCLIWrite(t, filepath.Join(f.state, "projects", "poison.toml"), []byte("name = [ SYNTHETIC_PRIVATE_GUARD"))
			attributionCLIWrite(t, filepath.Join(f.state, "agent-accounts", "claude", "accounts.json"), []byte("SYNTHETIC_PRIVATE_GUARD malformed"))
			before := attributionCLITree(t, f.home)
			code, out, errout := attributionCLIExec(t, "doctor", "--attribution", "--apply", "--agent", "claude", "--profile", "missing", "--scope", "project", "Exact")
			if code != 1 || out != "" || !strings.Contains(errout, "owner-only") {
				t.Fatalf("real effect guard not delivered: %d %q %q", code, out, errout)
			}
			if f.binaryCalls != 0 || f.versionCalls != 0 {
				t.Fatal("guard ran after provider resolver/probe")
			}
			if !reflect.DeepEqual(before, attributionCLITree(t, f.home)) {
				t.Fatal("guard changed poisoned selection state")
			}
			attributionCLIPrivateAbsent(t, out, errout, "SYNTHETIC_PRIVATE_GUARD", f.home)
			// The opposite permitted report must reach the distinguishable resolver.
			code, out, errout = attributionCLIExec(t, "doctor", "--attribution", "--agent", "codex", "--json")
			if code != 0 || errout != "" {
				t.Fatalf("guard blocked inspection: %d %q", code, errout)
			}
			_ = attributionCLIJSON(t, out)
			if f.binaryCalls != 1 || f.versionCalls != 0 {
				t.Fatal("permitted report not delivered")
			}
		})
	}
}
func TestDoctorAttributionCLIExactPositionalProject(t *testing.T) {
	f := attributionCLITestFixture(t)
	projects := filepath.Join(f.state, "projects")
	if e := os.Mkdir(projects, 0700); e != nil {
		t.Fatal(e)
	}
	root, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	attributionProjectWrite(t, projects, "exact.toml", "Exact Project", root)
	attributionCLIWrite(t, filepath.Join(root, ".claude", "settings.json"), []byte(`{"attribution":{"commit":"","pr":""}}`))
	attributionCLIWrite(t, filepath.Join(root, ".claude", "settings.local.json"), []byte(`{"attribution":false}`))
	attributionCLIKnownClaude(t, f)
	for _, scope := range []string{"project", "project-local"} {
		args := []string{"doctor", "--attribution", "--agent", "claude", "--json", "Exact Project"}
		if scope == "project-local" {
			args = append(args, "--scope", scope)
		}
		code, out, errout := attributionCLIExec(t, args...)
		if code != 0 || errout != "" {
			t.Fatalf("exact positional project: %d %q", code, errout)
		}
		r := attributionCLIJSON(t, out)
		want := agentattribution.Project
		if scope == "project-local" {
			want = agentattribution.ProjectLocal
		}
		if len(r.Items) != 1 || r.Items[0].Scope != want || r.Items[0].Project != "Exact Project" || r.Items[0].Commit.Configured != agentattribution.ConfigDisabled {
			t.Fatal("selected fixed project scope not delivered")
		}
	}
	calls := f.binaryCalls
	for _, bad := range []string{"Exact", "PROJECT", root} {
		code, out, errout := attributionCLIExec(t, "doctor", "--attribution", "--agent", "claude", bad, "--json")
		if code == 0 || out != "" || !strings.HasPrefix(errout, "commandem: attribution ") {
			t.Fatalf("nonexact selector admitted: %d %q", code, errout)
		}
	}
	if f.binaryCalls != calls {
		t.Fatal("invalid project resolved after provider access")
	}
}
func TestDoctorAttributionCLIClaudeApplyAndVerifiedNoop(t *testing.T) {
	f := attributionCLITestFixture(t)
	secret := "SYNTHETIC_OPAQUE_SETTING_CANARY"
	path := filepath.Join(f.home, ".claude", "settings.json")
	raw := []byte("{\n  \"large\": 900719925474099312345, \"secret\":\"" + secret + "\", \"attribution\":{\"commit\":\"private-custom\",\"pr\":\"\",\"sessionUrl\":false}\n}\n")
	attributionCLIWrite(t, path, raw)
	if e := os.Chmod(path, 0644); e != nil {
		t.Fatal(e)
	}
	attributionCLIKnownClaude(t, f)
	argv := []string{"doctor", "--attribution", "--apply", "--agent", "claude", "--scope", "user", "--json"}
	code, out, errout := attributionCLIExec(t, argv...)
	if code != 0 || errout != "" {
		t.Fatalf("synthetic apply: %d %q", code, errout)
	}
	r := attributionCLIJSON(t, out)
	if r.Apply == nil || r.Apply.State != agentattribution.Applied || r.Summary.ChangedFiles != 1 || r.Items[0].Commit.Configured != agentattribution.ConfigDisabled {
		t.Fatal("applied report must show verified resulting configured state")
	}
	expected := bytes.Replace(raw, []byte(`"commit":"private-custom"`), []byte(`"commit":""`), 1)
	actual, _ := os.ReadFile(path)
	info, _ := os.Stat(path)
	if !bytes.Equal(actual, expected) || info.Mode().Perm() != 0644 {
		t.Fatal("unknown data/mode changed")
	}
	attributionCLIPrivateAbsent(t, out, errout, secret, "private-custom", f.home)
	before := attributionCLITree(t, f.home)
	code, out, errout = attributionCLIExec(t, argv...)
	if code != 0 || errout != "" {
		t.Fatalf("second apply: %d %q", code, errout)
	}
	r = attributionCLIJSON(t, out)
	if r.Apply == nil || r.Apply.State != agentattribution.Unchanged || r.Summary.ChangedFiles != 0 {
		t.Fatal("second apply not unchanged")
	}
	if !reflect.DeepEqual(before, attributionCLITree(t, f.home)) {
		t.Fatal("second apply changed state")
	}
}
func TestDoctorAttributionCLINamedProfileInspectionDoesNotMigrate(t *testing.T) {
	f := attributionCLITestFixture(t)
	named := filepath.Join(f.home, "named-root")
	attributionCLIWrite(t, filepath.Join(named, "settings.json"), []byte(`{"attribution":false}`))
	registry := map[string]any{"profiles": []map[string]any{{"name": "Fixture", "home": named, "managed": false}}}
	raw, e := json.Marshal(registry)
	if e != nil {
		t.Fatal(e)
	}
	attributionCLIWrite(t, filepath.Join(f.state, "agent-accounts", "claude", "accounts.json"), raw)
	attributionCLIKnownClaude(t, f)
	doctorAttributionVersion = func(_ context.Context, _ string, selected string) agentattribution.VersionEvidence {
		f.versionCalls++
		if selected != named {
			t.Fatal("named profile home not delivered")
		}
		return agentattribution.ParseVersion([]byte("2.1.281"))
	}
	before := attributionCLITree(t, f.home)
	code, out, errout := attributionCLIExec(t, "doctor", "--attribution", "--agent", "claude", "--profile", "Fixture", "--json")
	if code != 0 || errout != "" {
		t.Fatalf("named profile report: %d %q", code, errout)
	}
	r := attributionCLIJSON(t, out)
	if r.Items[0].Profile != "Fixture" || r.Items[0].Commit.Configured != agentattribution.ConfigDisabled || f.versionCalls != 1 {
		t.Fatal("named profile observation not delivered")
	}
	if !reflect.DeepEqual(before, attributionCLITree(t, f.home)) {
		t.Fatal("inspection migrated/wrote profile state")
	}
}
func TestDoctorAttributionCLIEarlyRecognizerBoundaries(t *testing.T) {
	yes := [][]string{{"doctor", "--attribution"}, {"doctor", "--attribution=false"}, {"doctor", "--agent", "claude"}, {"doctor", "--scope=bad"}}
	no := [][]string{{"status", "--attribution"}, {"doctor", "--", "--attribution"}, {"doctor", "--json"}, {"setup", "--agent", "claude"}}
	for _, args := range yes {
		if !doctorAttributionRequested(args) {
			t.Fatalf("intended request unrecognized: %q", args)
		}
	}
	for _, args := range no {
		if doctorAttributionRequested(args) {
			t.Fatalf("near miss hijacked: %q", args)
		}
	}
}
func TestDoctorAttributionVersionProbeBoundedFakeOnly(t *testing.T) {
	f := attributionCLITestFixture(t)
	dir := filepath.Join(f.home, "fakebin")
	if e := os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	receipt := filepath.Join(f.home, "fake.receipt")
	binary := filepath.Join(dir, "claude-fixture")
	secret := "SYNTHETIC_VERSION_ERROR_CANARY"
	t.Setenv("ATTRIBUTION_FAKE_SECRET", secret)
	// This deliberately leaky fixture validates the scanner, then the real probe
	// must not put either stream's raw private payload into VersionEvidence.
	leak := func(s string) bool { return strings.Contains(s, secret) }
	if !leak("prefix"+secret) || leak("safe") {
		t.Fatal("INVALID: privacy scanner cannot discriminate")
	}
	script := fmt.Sprintf("#!/bin/sh\nprintf '%%s\\n' \"$#:$1:${ATTRIBUTION_FAKE_SECRET-unset}:$CLAUDE_CONFIG_DIR\" > %q\nprintf 'Claude Code 2.1.281\\n'\nprintf '%%s' %q >&2\n", receipt, secret)
	if e := os.WriteFile(binary, []byte(script), 0700); e != nil {
		t.Fatal(e)
	}
	version := attributionProbeVersion(context.Background(), binary, f.home)
	if version.State != agentattribution.Known || version.Version != (agentattribution.Version{Major: 2, Minor: 1, Patch: 281}) {
		t.Fatal("bounded fake version not decoded")
	}
	delivered, e := os.ReadFile(receipt)
	if e != nil || strings.TrimSpace(string(delivered)) != "1:--version:unset:"+f.home {
		t.Fatal("INVALID: exact --version/filter/root delivery not observed")
	}
	public, e := json.Marshal(version)
	if e != nil || leak(string(public)) {
		t.Fatal("version evidence leaked raw stream")
	}
	// A busy shell has no descendants. Parent cancellation must bound this fake
	// child; no sleeps, downloads, login or provider subprocesses are involved.
	if e := os.WriteFile(binary, []byte("#!/bin/sh\nwhile :; do :; done\n"), 0700); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Millisecond)
	defer cancel()
	start := time.Now()
	version = attributionProbeVersion(ctx, binary, "")
	if version.State != agentattribution.Unknown || time.Since(start) > 3*time.Second {
		t.Fatal("cancelled fake version not bounded/unknown")
	}
	if e := os.WriteFile(binary, []byte("#!/bin/sh\ni=0; while [ \"$i\" -lt 300 ]; do printf x; i=$((i+1)); done\n"), 0700); e != nil {
		t.Fatal(e)
	}
	version = attributionProbeVersion(context.Background(), binary, "")
	if version.State != agentattribution.Unknown {
		t.Fatal("oversized native output treated as a version")
	}
}
func TestDoctorAttributionCLIRealCobraReport(t *testing.T) {
	f := attributionCLITestFixture(t)
	code, out, errout := attributionCLICapture(t, func() int {
		c := newRootCmd()
		c.SetArgs([]string{"doctor", "--attribution", "--agent", "codex", "--json"})
		e := c.Execute()
		var exit *exitErr
		if errors.As(e, &exit) {
			return exit.code
		}
		if e != nil {
			return 1
		}
		return 0
	})
	if code != 0 || errout != "" {
		t.Fatalf("real Cobra wiring: %d %q", code, errout)
	}
	r := attributionCLIJSON(t, out)
	if len(r.Items) != 1 || r.Items[0].Agent != agentattribution.Codex || f.binaryCalls != 1 {
		t.Fatal("Cobra facet did not deliver report")
	}
}

func TestDoctorAttributionCLIUnknownVersionDoesNotDecodeSettings(t *testing.T) {
	f := attributionCLITestFixture(t)
	path := filepath.Join(f.home, ".claude", "settings.json")
	attributionCLIWrite(t, path, []byte("SYNTHETIC_MALFORMED_SECRET not-json"))
	doctorAttributionBinary = func(a agentattribution.Agent) string {
		f.binaryCalls++
		if a != agentattribution.Claude {
			t.Fatal("wrong agent")
		}
		return "/synthetic/unknown-version"
	}
	doctorAttributionVersion = func(context.Context, string, string) agentattribution.VersionEvidence {
		f.versionCalls++
		return agentattribution.VersionEvidence{State: agentattribution.Unknown, Reason: agentattribution.VersionNotObserved}
	}
	before := attributionCLITree(t, f.home)
	code, out, errout := attributionCLIExec(t, "doctor", "--attribution", "--agent", "claude", "--json")
	if code != 0 || errout != "" {
		t.Fatalf("unknown version report: %d %q", code, errout)
	}
	r := attributionCLIJSON(t, out)
	if r.Items[0].Commit.Configured != agentattribution.ConfigUnknown || r.Items[0].ApplySupported {
		t.Fatal("unknown version became disabled/writable")
	}
	code, out, errout = attributionCLIExec(t, "doctor", "--attribution", "--agent", "claude", "--scope", "user", "--apply", "--json")
	if code != 1 || out != "" || !strings.Contains(errout, "supported_installed_version_required") {
		t.Fatalf("unknown version apply not refused: %d %q %q", code, out, errout)
	}
	if f.versionCalls != 2 || f.binaryCalls != 2 || !reflect.DeepEqual(before, attributionCLITree(t, f.home)) {
		t.Fatal("unknown version observations/state differ")
	}
	attributionCLIPrivateAbsent(t, out, errout, "SYNTHETIC_MALFORMED_SECRET", f.home)
}
func TestDoctorAttributionCLICopilotReadsSettingsOnly(t *testing.T) {
	f := attributionCLITestFixture(t)
	dir := filepath.Join(f.home, ".copilot")
	attributionCLIWrite(t, filepath.Join(dir, "settings.json"), []byte(`{"includeCoAuthoredBy":false}`))
	attributionCLIWrite(t, filepath.Join(dir, "config.json"), []byte("SYNTHETIC_AUTH_POISON invalid"))
	doctorAttributionBinary = func(a agentattribution.Agent) string {
		f.binaryCalls++
		if a != agentattribution.Copilot {
			t.Fatal("wrong adapter")
		}
		return "/synthetic/copilot"
	}
	doctorAttributionVersion = func(context.Context, string, string) agentattribution.VersionEvidence {
		f.versionCalls++
		return agentattribution.ParseVersion([]byte("1.0.10"))
	}
	before := attributionCLITree(t, f.home)
	code, out, errout := attributionCLIExec(t, "doctor", "--attribution", "--agent", "copilot", "--json")
	if code != 0 || errout != "" {
		t.Fatalf("copilot settings report: %d %q", code, errout)
	}
	r := attributionCLIJSON(t, out)
	if r.Items[0].Commit.Configured != agentattribution.ConfigDisabled || r.Items[0].PR.Configured != agentattribution.ConfigUnknown || r.Items[0].ApplySupported {
		t.Fatal("copilot configured/PR/writer boundary")
	}
	if f.binaryCalls != 1 || f.versionCalls != 1 || !reflect.DeepEqual(before, attributionCLITree(t, f.home)) {
		t.Fatal("copilot observation/state mismatch")
	}
	attributionCLIPrivateAbsent(t, out, errout, "SYNTHETIC_AUTH_POISON", f.home)
}
func TestDoctorAttributionCLICancelledContextBeforeObservation(t *testing.T) {
	f := attributionCLITestFixture(t)
	c := newDoctorCobra()
	if e := c.ParseFlags([]string{"--attribution", "--agent", "claude", "--json"}); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	c.SetContext(ctx)
	before := attributionCLITree(t, f.home)
	code, out, errout := attributionCLICapture(t, func() int { return runDoctorAttribution(c, nil) })
	if code != 1 || out != "" || errout != "commandem: attribution cancelled.\n" {
		t.Fatalf("cancelled context: %d %q %q", code, out, errout)
	}
	if f.binaryCalls != 0 || f.versionCalls != 0 || !reflect.DeepEqual(before, attributionCLITree(t, f.home)) {
		t.Fatal("post-cancel observation/state change")
	}
}

func TestDoctorAttributionCLIHelpNoObservation(t *testing.T) {
	cases := []struct {
		name    string
		args    []string
		handled bool
		code    int
		help    bool
	}{
		{"attribution", []string{"doctor", "--attribution", "--help"}, true, 0, true},
		{"agent-intent", []string{"doctor", "--agent", "claude", "--help"}, true, 0, true},
		{"profile-intent", []string{"doctor", "--profile", "default", "--help"}, true, 0, true},
		{"scope-intent", []string{"doctor", "--scope", "user", "--help"}, true, 0, true},
		{"short-help", []string{"doctor", "--attribution", "-h"}, true, 0, true},
		// Opposed controls forbid an unconditional help-shaped success or intent
		// hijack: malformed flags stay isolated errors, unrelated help is unhandled.
		{"unknown-flag-control", []string{"doctor", "--attribution", "--unknown-private-flag=SYNTHETIC_HELP_SECRET", "--help"}, true, 2, false},
		{"duplicate-flag-control", []string{"doctor", "--attribution", "--attribution", "--help"}, true, 2, false},
		{"unrelated-help-control", []string{"status", "--help"}, false, 0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := attributionCLITestFixture(t)
			attributionCLIWrite(t, filepath.Join(f.state, "agent-accounts", "claude", "accounts.json"), []byte("SYNTHETIC_HELP_SECRET malformed"))
			before := attributionCLITree(t, f.home)
			handled := false
			code, out, errout := attributionCLICapture(t, func() int { var result int; handled, result = tryDoctorAttribution(tc.args); return result })
			if handled != tc.handled || code != tc.code {
				t.Errorf("help dispatch handled=%v exit=%d; want handled=%v exit=%d", handled, code, tc.handled, tc.code)
			}
			if tc.help {
				if errout != "" || !strings.Contains(out, "Usage:") || !strings.Contains(out, "--attribution") || !strings.Contains(out, "--scope") {
					t.Errorf("help must be genuine doctor usage, stdout bytes=%d stderr=%q", len(out), errout)
				}
			} else if out != "" {
				t.Error("non-help control produced stdout")
			}
			if tc.code == 2 && errout != "commandem: attribution invalid_invocation.\n" {
				t.Errorf("malformed help must retain safe refusal: %q", errout)
			}
			if !tc.handled && errout != "" {
				t.Error("unrelated help emitted attribution stderr")
			}
			if f.binaryCalls != 0 || f.versionCalls != 0 {
				t.Error("help touched provider resolver/probe")
			}
			if !reflect.DeepEqual(before, attributionCLITree(t, f.home)) {
				t.Error("help changed synthetic settings/profile state")
			}
			attributionCLIPrivateAbsent(t, out, errout, "SYNTHETIC_HELP_SECRET", f.home)
		})
	}
}

func TestDoctorAttributionCLIConditionalProjectMetadata(t *testing.T) {
	f := attributionCLITestFixture(t)
	before := attributionCLITree(t, f.home)
	code, out, errout := attributionCLICapture(t, func() int { return emitVerbTreeJSON(newRootCmd()) })
	if code != 0 || errout != "" {
		t.Fatalf("real man JSON emitter failed: %d %q", code, errout)
	}
	var surface struct {
		Verbs []struct {
			Name         string `json:"name"`
			TakesProject bool   `json:"takes_project"`
		} `json:"verbs"`
	}
	decoder := json.NewDecoder(strings.NewReader(out))
	if e := decoder.Decode(&surface); e != nil {
		t.Fatalf("real verb surface JSON: %v", e)
	}
	var trailing any
	if e := decoder.Decode(&trailing); e != io.EOF {
		t.Fatal("verb emitter produced extra output")
	}
	doctorCount, projectControl := 0, false
	for _, verb := range surface.Verbs {
		if verb.Name == "doctor" {
			doctorCount++
			if verb.TakesProject {
				t.Error("legacy fleet-wide doctor must not advertise unconditional takes_project; attribution-only positional selection is conditional")
			}
		}
		if verb.Name == "log" && verb.TakesProject {
			projectControl = true
		}
	}
	if doctorCount != 1 || !projectControl {
		t.Fatal("INVALID: real catalog must contain one doctor row and a project-taking log control")
	}
	// Exercise the actual Cobra arity contract behind the catalog consumer:
	// plain doctor cannot accept the project that an unconditional GUI draft
	// would prefill. Attribution's supported project case has its own positive
	// TestDoctorAttributionCLIExactPositionalProject; do not weaken legacy arity.
	code, _, _ = attributionCLICapture(t, func() int {
		c := newRootCmd()
		c.SetArgs([]string{"doctor", "Fixture Project"})
		if c.Execute() != nil {
			return 1
		}
		return 0
	})
	if code == 0 {
		t.Error("legacy doctor accepted an unconditional positional project")
	}
	if f.binaryCalls != 0 || f.versionCalls != 0 {
		t.Error("metadata/legacy arity invoked attribution observer")
	}
	if !reflect.DeepEqual(before, attributionCLITree(t, f.home)) {
		t.Error("metadata/legacy arity changed synthetic state")
	}
}
