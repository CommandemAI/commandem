package main

import (
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/incognito"
)

// Separate streams prove that a failed JSON view has no stdout payload.
func execRecoveryInbox(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	oldOut, oldErr := os.Stdout, os.Stderr
	outR, outW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	errR, errW, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer outR.Close()
	defer errR.Close()
	defer func() { os.Stdout, os.Stderr = oldOut, oldErr }()
	outDone, errDone := make(chan string, 1), make(chan string, 1)
	go func() { raw, _ := io.ReadAll(outR); outDone <- string(raw) }()
	go func() { raw, _ := io.ReadAll(errR); errDone <- string(raw) }()
	os.Stdout, os.Stderr = outW, errW
	code := execute(args)
	outW.Close()
	errW.Close()
	return code, <-outDone, <-errDone
}

func TestCollaborationRecoveryInboxJSONProjectsDurableStateWithoutWrites(t *testing.T) {
	f := newCollaborationBindingSetupFixture(t)
	request := collabsync.LocalMarkdownWriteRequest{
		SchemaVersion: 1, BindingID: "recovery-binding", Account: "folder", Profile: "fixture", Directory: f.directory,
		Source: collabsync.Source{Kind: collabsync.ArtifactComment, ID: "comment-exact", Revision: "local-exact", Body: "private recovery body",
			Target:     collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: "synthetic-project", ObjectID: "synthetic-project", DisplayPath: "private display path"},
			Visibility: collabsync.VisibilityProject, Provenance: collabsync.Provenance{Origin: collabsync.OriginLocal}},
		Operation: collabsync.OperationCreate, Acknowledged: true,
	}
	plan, err := collabsync.PrepareLocalMarkdownWrite(request)
	if err != nil {
		t.Fatal(err)
	}
	store := collabsync.DefaultOperationsStore()
	binding := collabsync.Binding{ID: request.BindingID, Connection: plan.Preview.Connection, LocalProjectID: request.Source.Target.ProjectID, RemoteContainer: request.Directory,
		Direction: collabsync.DirectionBoth, Authority: collabsync.AuthorityLocalPrimary, Mapping: collabsync.LocalMarkdownMapping()}
	if err := store.SaveBinding(binding, collabsync.CredentialReference{Profile: binding.Connection.Profile}, collabsync.LocalMarkdownEvidenceRevision); err != nil {
		t.Fatal(err)
	}
	op, _, err := store.EnqueueReviewed(plan.Preview, collabsync.LocalMarkdownEvidenceRevision, plan.Review, plan.Review.Digest)
	if err != nil {
		t.Fatal(err)
	}
	claimed, found, err := store.ClaimCapabilityOperation(collabsync.CollaborationCapability, op.ID, collabsync.RetryPolicy{})
	if err != nil || !found {
		t.Fatal("claim retry fixture", err)
	}
	if err := store.FailCapabilityPush(op.ID, claimed.LeaseID, &collabsync.DeliveryError{Kind: collabsync.FailureTransient, Code: "fixture_offline"}, collabsync.RetryPolicy{}); err != nil {
		t.Fatal(err)
	}
	source := request.Source
	source.Revision = "remote-exact"
	source.Provenance = collabsync.Provenance{Origin: collabsync.OriginProvider, Provider: binding.Connection.Provider, Account: binding.Connection.Account, RemoteID: "remote-exact-id"}
	events, err := store.ApplyPullPage(binding.ID, collabsync.PullPage{Changes: []collabsync.RemoteChange{{EventID: "event-exact", RemoteID: "remote-exact-id", RemoteRevision: "remote-exact", Source: source}}, Complete: true})
	if err != nil {
		t.Fatal(err)
	}
	conflict, _, err := store.RecordCapabilityConflict(collabsync.CapabilityConflict{Capability: collabsync.CollaborationCapability, BindingID: binding.ID, InboxEventID: events[0].ID, ObjectID: request.Source.ID, LocalRevision: "local-exact", RemoteRevision: "remote-exact"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(store.Path() + ".lck"); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	before := collaborationBindingSetupTree(t, f.root)
	code, stdout, stderr := execRecoveryInbox(t, "sync", "collaboration", "--inspect-recovery-inbox", "--json")
	if code != 0 || stderr != "" {
		t.Fatalf("exit=%d stderr=%s", code, stderr)
	}
	var response collaborationRecoveryInboxResponse
	if err := json.Unmarshal([]byte(stdout), &response); err != nil || response.SchemaVersion != 1 || len(response.RecoveryInbox.Retries) != 1 || len(response.RecoveryInbox.Conflicts) != 1 {
		t.Fatalf("response=%+v err=%v", response, err)
	}
	if response.RecoveryInbox.Retries[0].ID != op.ID || response.RecoveryInbox.Retries[0].LocalRevision != "local-exact" || response.RecoveryInbox.Conflicts[0].ID != conflict.ID || response.RecoveryInbox.Conflicts[0].RemoteRevision != "remote-exact" {
		t.Fatal("inbox omitted exact stored identity/revision")
	}
	for _, forbidden := range []string{request.Source.Body, request.Source.Target.DisplayPath, request.Directory, "display_path", "credential", "writes", "idempotency_key"} {
		if strings.Contains(stdout, forbidden) {
			t.Fatalf("JSON leaked content %q", forbidden)
		}
	}
	assertCollaborationBindingSetupTree(t, f.root, before)
	// Repeated inspection is byte-stable, without deadline/lease recovery.
	code, repeated, stderr := execRecoveryInbox(t, "sync", "collaboration", "--inspect-recovery-inbox", "--json", "--dry-run")
	if code != 0 || stderr != "" || repeated != stdout {
		t.Fatal("repeated read changed output or retried delivery")
	}
	assertCollaborationBindingSetupTree(t, f.root, before)
}

func TestCollaborationRecoveryInboxStrictFlagsRefuseBeforeState(t *testing.T) {
	for _, args := range [][]string{
		{"collaboration", "--inspect-recovery-inbox", "--json", "--apply-delivery-retry="},
		{"collaboration", "--inspect-recovery-inbox", "--json", "--preview-binding-removal="},
		{"collaboration", "--inspect-recovery-inbox", "--json", "--approve-digest="},
		{"collaboration", "--inspect-recovery-inbox=false", "--json"},
		{"collaboration", "--inspect-recovery-inbox"},
		{"collaboration", "--inspect-recovery-inbox", "--json=false"},
		{"collaboration", "extra", "--inspect-recovery-inbox", "--json"},
		{"planning", "--inspect-recovery-inbox", "--json"},
		{"notion", "--inspect-recovery-inbox", "--json"},
		{"--inspect-recovery-inbox", "--json"},
		{"collaboration", "--", "--inspect-recovery-inbox"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			f := newCollaborationBindingSetupFixture(t)
			// Invalid state distinguishes flag refusal (2) from state refusal (1).
			if err := os.MkdirAll(f.support, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(f.support, "collaboration-operations.json"), []byte("private invalid state"), 0o600); err != nil {
				t.Fatal(err)
			}
			before := collaborationBindingSetupTree(t, f.root)
			code, stdout, stderr := execRecoveryInbox(t, append([]string{"sync"}, args...)...)
			if code != 2 || stdout != "" || !strings.HasPrefix(stderr, "commandem:") || strings.Contains(stderr, "private") {
				t.Fatalf("flag refusal exit=%d stdout=%s stderr=%s", code, stdout, stderr)
			}
			assertCollaborationBindingSetupTree(t, f.root, before)
		})
	}
}

func TestCollaborationRecoveryInboxMainPreservesStartupState(t *testing.T) {
	if os.Getenv("COMMANDEM_RECOVERY_INBOX_TEST_CHILD") == "1" {
		os.Args = []string{"commandem", "sync", "collaboration", "--inspect-recovery-inbox", "--json"}
		main()
		return
	}
	for _, legacy := range []bool{false, true} {
		t.Run(map[bool]string{false: "override", true: "legacy"}[legacy], func(t *testing.T) {
			if legacy && runtime.GOOS != "darwin" {
				t.Skip("legacy support migration is macOS-only")
			}
			root := t.TempDir()
			t.Setenv("HOME", root)
			t.Setenv("POLARIS_HOME", "")
			supportDir := filepath.Join(root, "support")
			t.Setenv("COMMANDEM_HOME", supportDir)
			if legacy {
				t.Setenv("COMMANDEM_HOME", "")
				supportDir = filepath.Join(root, "Library", "Application Support", "polaris")
			}
			abandoned := filepath.Join(supportDir, "incognito", "abandoned-fixture")
			if err := os.MkdirAll(abandoned, 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(abandoned, "tombstone.json"), []byte(`{"schema_version":1,"id":"abandoned-fixture","pid":2147483647,"state":"active"}`), 0o600); err != nil {
				t.Fatal(err)
			}
			before := collaborationBindingSetupTree(t, root)
			child := exec.Command(os.Args[0], "-test.run=^TestCollaborationRecoveryInboxMainPreservesStartupState$")
			child.Env = append(os.Environ(), "COMMANDEM_RECOVERY_INBOX_TEST_CHILD=1")
			stdout, err := child.Output()
			if err != nil || !strings.Contains(string(stdout), `"retries":[]`) {
				t.Fatalf("main inspection failed: err=%v stdout=%s", err, stdout)
			}
			assertCollaborationBindingSetupTree(t, root, before)
			// Discriminating control: the ordinary cleanup really would purge
			// this fixture. The read path must have preserved it above.
			t.Setenv("COMMANDEM_HOME", supportDir)
			if purged, err := incognito.RecoverAbandoned(); err != nil || purged != 1 {
				t.Fatalf("cleanup control did not discriminate: purged=%d err=%v", purged, err)
			}
		})
	}
}

func TestCollaborationRecoveryInboxMissingAndInvalidJSONHaveNoSideEffects(t *testing.T) {
	for _, raw := range []string{"", "{private state", `{"schema_version":999}`, `{"schema_version":6,"capability_outbox":[{"id":"private operation"}]}`} {
		t.Run(raw, func(t *testing.T) {
			f := newCollaborationBindingSetupFixture(t)
			if raw != "" {
				if err := os.MkdirAll(f.support, 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(f.support, "collaboration-operations.json"), []byte(raw), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			before := collaborationBindingSetupTree(t, f.root)
			code, stdout, stderr := execRecoveryInbox(t, "sync", "collaboration", "--inspect-recovery-inbox", "--json")
			if raw == "" {
				if code != 0 || stderr != "" || !strings.Contains(stdout, `"retries":[]`) || !strings.Contains(stdout, `"conflicts":[]`) {
					t.Fatalf("empty inbox exit=%d stdout=%s stderr=%s", code, stdout, stderr)
				}
			} else if code != 1 || stdout != "" || !strings.HasPrefix(stderr, "commandem:") || strings.Contains(stderr, "private") {
				t.Fatalf("invalid-state control exit=%d stdout=%s stderr=%s", code, stdout, stderr)
			}
			assertCollaborationBindingSetupTree(t, f.root, before)
		})
	}
}

// The early no-write path must claim only the real inbox invocation, never
// another verb that merely carries the flag text as an argument.
func TestRecoveryInboxRequestedOnlyForSyncCollaboration(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want bool
	}{
		{[]string{"sync", "collaboration", "--inspect-recovery-inbox", "--json"}, true},
		{[]string{"sync", "collaboration", "--json", "--inspect-recovery-inbox=true"}, true},
		{[]string{"sync", "collaboration", "--json", "--inspect-recovery-inbox=false"}, false},
		// Cobra accepts flags before positionals for every verb; this exact
		// ordering ran the normal startup path (legacy support-dir migration
		// included) instead of the no-side-effect dispatch (2026-10-09 audit,
		// reproduced against a seeded ~/Library/.../polaris dir).
		{[]string{"sync", "--json", "collaboration", "--inspect-recovery-inbox"}, true},
		{[]string{"sync", "--inspect-recovery-inbox", "collaboration"}, true},
		{[]string{"tell", "nowhere", "--inspect-recovery-inbox"}, false},
		{[]string{"announce", "--yes", "--", "Commandem", "--inspect-recovery-inbox"}, false},
		{[]string{"sync", "notion", "--inspect-recovery-inbox"}, false},
		{[]string{"sync", "collaboration", "--json"}, false},
		{[]string{"sync", "--inspect-recovery-inbox"}, false},
	} {
		if got := recoveryInboxRequested(tc.args); got != tc.want {
			t.Errorf("recoveryInboxRequested(%q) = %v, want %v", tc.args, got, tc.want)
		}
	}
}
