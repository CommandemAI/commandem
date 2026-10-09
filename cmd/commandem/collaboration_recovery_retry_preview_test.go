package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/spf13/pflag"
)

func retryPreviewFixtureRequest() collabsync.RecoveryRetryPreviewRequest {
	return collabsync.RecoveryRetryPreviewRequest{SchemaVersion: 1, Selections: []collabsync.RecoveryRetrySelection{{
		OperationID: "fixture-operation", BindingID: "fixture-binding", LocalRevision: "fixture-revision",
		PreviewDigest: strings.Repeat("a", 64), ReviewDigest: strings.Repeat("b", 64), PayloadDigest: strings.Repeat("c", 64),
	}}}
}

func executeRetryPreviewInput(t *testing.T, input string, args ...string) (int, string, string) {
	t.Helper()
	file, err := os.CreateTemp(t.TempDir(), "request")
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if _, err := file.WriteString(input); err != nil {
		t.Fatal(err)
	}
	if _, err := file.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	old := os.Stdin
	os.Stdin = file
	defer func() { os.Stdin = old }()
	return execRecoveryInbox(t, args...)
}

func TestRecoveryRetryCLIEmptyStoreHasContentFreeMissingSelection(t *testing.T) {
	f := newCollaborationBindingSetupFixture(t)
	before := collaborationBindingSetupTree(t, f.root)
	request := retryPreviewFixtureRequest()
	input, _ := json.Marshal(request)
	for _, args := range [][]string{
		{"sync", "collaboration", "--preview-recovery-retries", "-", "--dry-run", "--json"},
		{"sync", "--json", "--dry-run", "--preview-recovery-retries=-", "collaboration"},
	} {
		code, stdout, stderr := executeRetryPreviewInput(t, string(input), args...)
		var response collaborationRecoveryRetryPreviewResponse
		if code != 0 || stderr != "" || json.Unmarshal([]byte(stdout), &response) != nil || response.SchemaVersion != 1 || len(response.Preview.Entries) != 1 || response.Preview.Entries[0].Disposition != "not_found" || response.Preview.Entries[0].Selection != request.Selections[0] {
			t.Fatalf("missing selection preview exit=%d stderr=%s stdout=%s", code, stderr, stdout)
		}
		assertCollaborationBindingSetupTree(t, f.root, before)
	}
}

func TestRecoveryRetryCLIRejectsEveryIrrelevantChangedFlagBeforeInput(t *testing.T) {
	root := newRootCmd()
	syncCmd, _, err := root.Find([]string{"sync"})
	if err != nil {
		t.Fatal(err)
	}
	syncCmd.Flags().VisitAll(func(flag *pflag.Flag) {
		if flag.Name == recoveryRetryPreviewFlag || flag.Name == "dry-run" || flag.Name == "json" || flag.Name == "help" {
			return
		}
		t.Run(flag.Name, func(t *testing.T) {
			f := newCollaborationBindingSetupFixture(t)
			if err := os.MkdirAll(f.support, 0700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(f.support, "collaboration-operations.json"), []byte("private-state-canary"), 0600); err != nil {
				t.Fatal(err)
			}
			before := collaborationBindingSetupTree(t, f.root)
			value := ""
			if flag.Value.Type() == "bool" {
				value = "false"
			}
			code, stdout, stderr := executeRetryPreviewInput(t, "private-input-canary", "sync", "collaboration", "--preview-recovery-retries=-", "--dry-run", "--json", "--"+flag.Name+"="+value)
			if code != 2 || stdout != "" || !strings.Contains(stderr, "other sync flags") || strings.Contains(stderr, "canary") || strings.Contains(stderr, "unreadable") {
				t.Fatalf("%s refusal did not precede input/state: exit=%d stdout=%s stderr=%s", flag.Name, code, stdout, stderr)
			}
			assertCollaborationBindingSetupTree(t, f.root, before)
		})
	})
}

func TestRecoveryRetryCLIStrictRequestAndRequiredModeControls(t *testing.T) {
	valid, _ := json.Marshal(retryPreviewFixtureRequest())
	for _, input := range []string{
		"private-input-canary", "null", "[]", string(valid) + " {}",
		strings.Replace(string(valid), `"schema_version":1`, `"schema_version":true`, 1),
		strings.Replace(string(valid), `"schema_version":1`, `"schema_version":1,"Schema_version":1`, 1),
		strings.Replace(string(valid), `"schema_version":1`, `"schema_version":1,"schema_version":1`, 1),
		strings.Replace(string(valid), `"schema_version":1`, `"schema_version":1,"private-unknown":true`, 1),
		strings.Replace(string(valid), `"fixture-operation"`, `"\ud800"`, 1),
		string(valid) + strings.Repeat(" ", planningSyncInputLimit),
	} {
		t.Run("request", func(t *testing.T) {
			f := newCollaborationBindingSetupFixture(t)
			before := collaborationBindingSetupTree(t, f.root)
			code, stdout, stderr := executeRetryPreviewInput(t, input, "sync", "collaboration", "--preview-recovery-retries=-", "--dry-run", "--json")
			if code != 2 || stdout != "" || !strings.Contains(stderr, "request is unreadable or invalid") || strings.Contains(stderr, "canary") {
				t.Fatalf("invalid request was accepted or echoed: exit=%d stdout=%s stderr=%s", code, stdout, stderr)
			}
			assertCollaborationBindingSetupTree(t, f.root, before)
		})
	}
	for _, args := range [][]string{
		{"sync", "collaboration", "--preview-recovery-retries=-", "--json"},
		{"sync", "collaboration", "--preview-recovery-retries=-", "--dry-run=false", "--json"},
		{"sync", "collaboration", "--preview-recovery-retries=-", "--dry-run", "--json=false"},
		{"sync", "collaboration", "--preview-recovery-retries=", "--dry-run", "--json"},
		{"sync", "planning", "--preview-recovery-retries=-", "--dry-run", "--json"},
		{"sync", "collaboration", "extra", "--preview-recovery-retries=-", "--dry-run", "--json"},
		{"--json", "sync", "collaboration", "--preview-recovery-retries=-", "--dry-run"},
	} {
		t.Run("mode", func(t *testing.T) {
			f := newCollaborationBindingSetupFixture(t)
			before := collaborationBindingSetupTree(t, f.root)
			code, stdout, stderr := executeRetryPreviewInput(t, "private-input-canary", args...)
			if code != 2 || stdout != "" || strings.Contains(stderr, "unreadable") || strings.Contains(stderr, "canary") {
				t.Fatalf("invalid mode reached input: exit=%d stdout=%s stderr=%s", code, stdout, stderr)
			}
			assertCollaborationBindingSetupTree(t, f.root, before)
		})
	}
}

func TestRecoveryRetryCLIIncognitoRefusesBeforeInvalidStateRead(t *testing.T) {
	f := newCollaborationBindingSetupFixture(t)
	if err := os.MkdirAll(f.support, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(f.support, "collaboration-operations.json"), []byte("private-state-canary"), 0600); err != nil {
		t.Fatal(err)
	}
	before := collaborationBindingSetupTree(t, f.root)
	request := retryPreviewFixtureRequest()
	request.PrivacyMode = "incognito"
	input, _ := json.Marshal(request)
	code, stdout, stderr := executeRetryPreviewInput(t, string(input), "sync", "collaboration", "--preview-recovery-retries=-", "--dry-run", "--json")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "Incognito") || strings.Contains(stderr, "unreadable") || strings.Contains(stderr, "canary") {
		t.Fatalf("Incognito touched state: exit=%d stdout=%s stderr=%s", code, stdout, stderr)
	}
	assertCollaborationBindingSetupTree(t, f.root, before)
}

func TestRecoveryRetryModeOnlyInterceptsSyncInvocations(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want bool
	}{
		{[]string{"sync", "collaboration", "--preview-recovery-retries=-"}, true},
		{[]string{"sync", "--json", "--preview-recovery-retries=", "collaboration"}, true},
		{[]string{"--json", "sync", "collaboration", "--preview-recovery-retries=-"}, true},
		{[]string{"tell", "Commandem", "--preview-recovery-retries"}, false},
		{[]string{"tell", "sync", "--preview-recovery-retries"}, false},
		{[]string{"sync", "collaboration"}, false},
		{[]string{"--preview-recovery-retries", "sync", "tell"}, false},
	} {
		if got := recoveryRetryPreviewRequested(tc.args); got != tc.want {
			t.Errorf("mode guard %q=%v, want %v", tc.args, got, tc.want)
		}
	}
}
