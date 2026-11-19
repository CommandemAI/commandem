//go:build darwin || linux

package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/credentialroute"
	"github.com/CommandemAI/commandem/internal/registry"
)

const credentialLifecycleValue = "SYNTHETIC_CREDENTIAL_LIFECYCLE_VALUE_7f2a"
const credentialLifecycleDiagnostic = "SYNTHETIC_CREDENTIAL_LIFECYCLE_PRIVATE_DIAGNOSTIC"
const credentialLifecycleReference = "op://fixture/item/password"

// Same re-exec/main entry pattern as TestApprovalsExplainMainStartupIsReadOnly.
// The test runner invokes only this method in each owned child. Its real main
// exits with the actual CLI status, without test-runner text in the JSON stream.
func TestCredentialRoutesFreshProcessChild(t *testing.T) {
	if os.Getenv("COMMANDEM_CREDENTIAL_LIFECYCLE_CHILD") != "1" {
		t.Skip("owned helper; parent method selects it in a fresh process")
	}
	temporaryHome := os.Getenv("HOME")
	if !strings.HasPrefix(filepath.Base(temporaryHome), "commandem-cmd-test-home-") {
		t.Fatal("INSTRUMENT_INVALID: TestMain private home missing")
	}
	if err := os.Remove(temporaryHome); err != nil {
		t.Fatal("INSTRUMENT_INVALID: child TestMain home not empty")
	}
	home := os.Getenv("COMMANDEM_CREDENTIAL_LIFECYCLE_HOME")
	if !filepath.IsAbs(home) {
		t.Fatal("INSTRUMENT_INVALID: fixture home not absolute")
	}
	for _, leaf := range []string{"", "state", "bin"} {
		info, err := os.Lstat(filepath.Join(home, leaf))
		if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 || info.Mode()&os.ModeSymlink != 0 {
			t.Fatal("INSTRUMENT_INVALID: fixture is not a private real directory")
		}
	}
	for key, value := range map[string]string{
		"HOME": home, "CFFIXED_USER_HOME": home, "USERPROFILE": home,
		"COMMANDEM_HOME": filepath.Join(home, "state"), "POLARIS_HOME": "",
		"COMMANDEM_SUPPORT_DIR": filepath.Join(home, "state"),
	} {
		if os.Setenv(key, value) != nil {
			t.Fatal("INSTRUMENT_INVALID: cannot select fixture state")
		}
	}
	var args []string
	if json.Unmarshal([]byte(os.Getenv("COMMANDEM_CREDENTIAL_LIFECYCLE_ARGS")), &args) != nil ||
		len(args) < 2 || args[0] != "provider" || !strings.HasPrefix(args[1], "credential-") {
		t.Fatal("INSTRUMENT_INVALID: invalid owned CLI request")
	}
	os.Args = append([]string{"commandem"}, args...)
	main()
	t.Fatal("INSTRUMENT_INVALID: production main unexpectedly returned")
}

func TestCredentialRoutesFreshProcessLifecycle(t *testing.T) {
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal("INSTRUMENT_INVALID: fixture canonicalization failed")
	}
	if os.Chmod(home, 0700) != nil {
		t.Fatal("INSTRUMENT_INVALID: fixture permissions failed")
	}
	for _, name := range []string{"state", "bin", "workspace-é"} {
		if os.Mkdir(filepath.Join(home, name), 0700) != nil {
			t.Fatal("INSTRUMENT_INVALID: fixture mkdir failed")
		}
	}
	t.Setenv("HOME", home)
	t.Setenv("COMMANDEM_HOME", filepath.Join(home, "state"))
	t.Setenv("POLARIS_HOME", "")
	t.Chdir(home)
	const project = "CredentialLifecycleFixture"
	work := filepath.Join(home, "workspace-é")
	if _, err := registry.Register(registry.ProjectConfig{Name: project, WorkingDir: work}); err != nil {
		t.Fatal("INSTRUMENT_INVALID: private project registration failed")
	}
	marker := filepath.Join(home, "reader-calls")
	// All commands below are shell builtins. PATH contains this private bin only.
	// Closed stdin and exact argv/noninteractive env are delivery prerequisites.
	script := `#!/bin/sh
set -eu
[ "$#" -eq 3 ] && [ "$1" = read ] && [ "$2" = --no-newline ] && [ "$3" = op://fixture/item/password ] || exit 91
[ "${OP_DEBUG-}" = false ] && [ "${OP_CACHE-}" = false ] && [ "${OP_BIOMETRIC_UNLOCK_ENABLED-}" = false ] && [ "${BW_NOINTERACTION-}" = true ] || exit 92
if IFS= read -r ignored; then exit 93; fi
printf '%s\n' 'op read --no-newline op://fixture/item/password env=noninteractive stdin=eof' >> "$COMMANDEM_CREDENTIAL_LIFECYCLE_MARKER"
printf '%s' 'SYNTHETIC_CREDENTIAL_LIFECYCLE_PRIVATE_DIAGNOSTIC' >&2
printf '%s' 'SYNTHETIC_CREDENTIAL_LIFECYCLE_VALUE_7f2a'
`
	if os.WriteFile(filepath.Join(home, "bin", "op"), []byte(script), 0700) != nil {
		t.Fatal("INSTRUMENT_INVALID: fake reader write failed")
	}
	executable, err := os.Executable()
	if err != nil {
		t.Fatal("INSTRUMENT_INVALID: test executable unavailable")
	}
	pids := map[int]bool{}
	checks := map[string]string{}
	backendCount := func() int {
		data, err := os.ReadFile(marker)
		if os.IsNotExist(err) {
			return 0
		}
		if err != nil {
			t.Fatal("INSTRUMENT_INVALID: reader delivery journal unreadable")
		}
		const line = "op read --no-newline op://fixture/item/password env=noninteractive stdin=eof\n"
		if strings.ReplaceAll(string(data), line, "") != "" {
			t.Fatal("INSTRUMENT_INVALID: reader delivery journal invalid")
		}
		return strings.Count(string(data), line)
	}
	run := func(step string, wantExit int, args ...string) []byte {
		t.Helper()
		encoded, err := json.Marshal(args)
		if err != nil {
			t.Fatal("INSTRUMENT_INVALID: argument encoding failed")
		}
		ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
		defer cancel()
		child := exec.CommandContext(ctx, executable, "-test.run=^TestCredentialRoutesFreshProcessChild$")
		child.Dir = home
		child.WaitDelay = time.Second
		// Whitelist only synthetic fixture environment. No inherited provider/vault
		// credentials, owner preferences, helper flags, proxy or network config.
		child.Env = []string{
			"HOME=" + home, "CFFIXED_USER_HOME=" + home, "USERPROFILE=" + home,
			"COMMANDEM_HOME=" + filepath.Join(home, "state"),
			"PATH=" + filepath.Join(home, "bin"),
			"COMMANDEM_CREDENTIAL_LIFECYCLE_CHILD=1",
			"COMMANDEM_CREDENTIAL_LIFECYCLE_HOME=" + home,
			"COMMANDEM_CREDENTIAL_LIFECYCLE_ARGS=" + string(encoded),
			"COMMANDEM_CREDENTIAL_LIFECYCLE_MARKER=" + marker,
		}
		var stdout, stderr bytes.Buffer
		child.Stdout, child.Stderr = &stdout, &stderr
		runErr := child.Run()
		if bytes.Contains(stdout.Bytes(), []byte(credentialLifecycleValue)) ||
			bytes.Contains(stderr.Bytes(), []byte(credentialLifecycleValue)) ||
			bytes.Contains(stdout.Bytes(), []byte(credentialLifecycleDiagnostic)) ||
			bytes.Contains(stderr.Bytes(), []byte(credentialLifecycleDiagnostic)) {
			t.Fatal("CREDENTIAL_LIFECYCLE_CONTENT: value or reader diagnostic escaped; raw bytes withheld")
		}
		if ctx.Err() != nil || child.Process == nil {
			t.Fatal("INSTRUMENT_INVALID: owned child did not close naturally")
		}
		code := 0
		if runErr != nil {
			var exit *exec.ExitError
			if !errors.As(runErr, &exit) {
				t.Fatal("INSTRUMENT_INVALID: child start/wait failed")
			}
			code = exit.ExitCode()
		}
		pid := child.Process.Pid
		if pids[pid] {
			t.Fatal("INSTRUMENT_INVALID: child PID reused; fresh identity ambiguous")
		}
		pids[pid] = true
		// Retain complete safe request/output per step in the Go log, only after
		// the canary guard above. A failed secrecy check never prints raw bytes.
		receipt, _ := json.Marshal(struct {
			Step   string   `json:"step"`
			PID    int      `json:"pid"`
			Args   []string `json:"args"`
			Exit   int      `json:"exit"`
			Stdout string   `json:"stdout"`
			Stderr string   `json:"stderr"`
		}{step, pid, args, code, stdout.String(), stderr.String()})
		t.Logf("CREDENTIAL_LIFECYCLE_STEP %s", receipt)
		if code != wantExit {
			t.Fatalf("CREDENTIAL_LIFECYCLE_EXIT: %s exit=%d want=%d", step, code, wantExit)
		}
		return append([]byte(nil), stdout.Bytes()...)
	}
	list := func(step string, want int) {
		t.Helper()
		data := run(step, 0, "provider", "credential-list", "--json")
		var routes []credentialroute.Route
		if json.Unmarshal(data, &routes) != nil || routes == nil || len(routes) != want {
			t.Fatal("CREDENTIAL_LIFECYCLE_LIST: expected confirmed inventory")
		}
		if want == 1 && (routes[0].Name != "fixture" || routes[0].Reference != credentialLifecycleReference || len(routes[0].Grants) != 0) {
			t.Fatal("CREDENTIAL_LIFECYCLE_LIST: reference changed or implicit grant appeared")
		}
	}
	check := func(step, status, reason string, exit, calls int) {
		t.Helper()
		data := run(step, exit, "provider", "credential-check", "fixture", "--for-project", project, "--json")
		var access credentialroute.Access
		if json.Unmarshal(data, &access) != nil || access.ID == "" || access.Name != "fixture" ||
			access.Project != project || access.Root != work || access.Reference != credentialLifecycleReference ||
			access.Status != status || access.Reason != reason {
			t.Fatal("CREDENTIAL_LIFECYCLE_CHECK: wrong scope, identity or status")
		}
		if _, duplicate := checks[access.ID]; duplicate {
			t.Fatal("CREDENTIAL_LIFECYCLE_CHECK: reused access identity")
		}
		checks[access.ID] = status
		if backendCount() != calls {
			t.Fatal("CREDENTIAL_LIFECYCLE_DELIVERY: unexpected backend call count")
		}
	}
	run("add", 0, "provider", "credential-add", "fixture", "--credential-ref", credentialLifecycleReference, "--json")
	list("persisted-list", 1)
	check("ungranted", "denied", "project_not_granted", 1, 0)
	run("grant", 0, "provider", "credential-grant", "fixture", "--for-project", project, "--json")
	check("healthy-granted", "resolved", "access_resolved", 0, 1)
	run("revoke", 0, "provider", "credential-revoke", "fixture", "--for-project", project, "--json")
	check("revoked", "denied", "project_not_granted", 1, 1)
	run("remove", 0, "provider", "credential-remove", "fixture", "--json")
	list("confirmed-empty", 0)
	if len(pids) != 9 || backendCount() != 1 {
		t.Fatal("CREDENTIAL_LIFECYCLE_COUNTS: need nine fresh commands and one reader")
	}
	routeRoot := filepath.Join(home, "state", "credential-routes")
	for _, path := range []string{routeRoot, filepath.Join(routeRoot, "access")} {
		info, err := os.Lstat(path)
		if err != nil || !info.IsDir() || info.Mode().Perm() != 0700 {
			t.Fatal("CREDENTIAL_LIFECYCLE_MODES: directory not private")
		}
	}
	auditFile := func(path string) []byte {
		t.Helper()
		info, err := os.Lstat(path)
		if err != nil || !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
			t.Fatal("CREDENTIAL_LIFECYCLE_MODES: metadata not private")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal("INSTRUMENT_INVALID: known metadata unreadable")
		}
		if bytes.Contains(data, []byte(credentialLifecycleValue)) || bytes.Contains(data, []byte(credentialLifecycleDiagnostic)) {
			t.Fatal("CREDENTIAL_LIFECYCLE_CONTENT: value/diagnostic persisted; bytes withheld")
		}
		return data
	}
	auditFile(filepath.Join(routeRoot, "routes.json"))
	entries, err := os.ReadDir(filepath.Join(routeRoot, "access"))
	if err != nil || len(entries) != 3 {
		t.Fatal("CREDENTIAL_LIFECYCLE_RECEIPTS: need three access records")
	}
	for _, entry := range entries {
		data := auditFile(filepath.Join(routeRoot, "access", entry.Name()))
		var access credentialroute.Access
		if json.Unmarshal(data, &access) != nil || checks[access.ID] != access.Status || access.Project != project ||
			access.Root != work || access.Reference != credentialLifecycleReference || entry.Name() != access.ID+".json" {
			t.Fatal("CREDENTIAL_LIFECYCLE_RECEIPTS: persisted evidence does not match delivered access")
		}
		delete(checks, access.ID)
	}
	if len(checks) != 0 {
		t.Fatal("CREDENTIAL_LIFECYCLE_RECEIPTS: missing exact access identity")
	}
	t.Log("CREDENTIAL_LIFECYCLE_VERDICT commands=9 reader_calls=1 access_receipts=3 denied=2 resolved=1")
}
