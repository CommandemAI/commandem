package e2e

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

func seedRecoveryPreviewOperation(t *testing.T, store *collabsync.OperationsStore, directory, sourceID string, fail bool) collabsync.RecoveryRetrySelection {
	t.Helper()
	request := collabsync.LocalMarkdownWriteRequest{SchemaVersion: 1, BindingID: "selected-retry-binding", Account: "folder", Profile: "fixture", Directory: directory,
		Source: collabsync.Source{Kind: collabsync.ArtifactComment, ID: sourceID, Revision: "exact-local-revision", Body: "private-original-body-canary",
			Target:     collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: "synthetic-project", ObjectID: "synthetic-project", DisplayPath: "private-display-canary"},
			Visibility: collabsync.VisibilityProject, Provenance: collabsync.Provenance{Origin: collabsync.OriginLocal}},
		Operation: collabsync.OperationCreate, Acknowledged: true}
	plan, err := collabsync.PrepareLocalMarkdownWrite(request)
	if err != nil {
		t.Fatal(err)
	}
	binding := collabsync.Binding{ID: request.BindingID, Connection: plan.Preview.Connection, LocalProjectID: request.Source.Target.ProjectID,
		RemoteContainer: directory, Direction: collabsync.DirectionBoth, Authority: collabsync.AuthorityLocalPrimary, Mapping: collabsync.LocalMarkdownMapping()}
	if err := store.SaveBinding(binding, collabsync.CredentialReference{Profile: request.Profile}, collabsync.LocalMarkdownEvidenceRevision); err != nil {
		t.Fatal(err)
	}
	op, _, err := store.EnqueueReviewed(plan.Preview, collabsync.LocalMarkdownEvidenceRevision, plan.Review, plan.Review.Digest)
	if err != nil {
		t.Fatal(err)
	}
	if fail {
		claimed, found, err := store.ClaimCapabilityOperation(collabsync.CollaborationCapability, op.ID, collabsync.RetryPolicy{})
		if err != nil || !found {
			t.Fatal("shared runtime did not deliver initial attempt", err)
		}
		if err := store.FailCapabilityPush(op.ID, claimed.LeaseID, &collabsync.DeliveryError{Kind: collabsync.FailureTransient, Code: "fixture_offline"}, collabsync.RetryPolicy{}); err != nil {
			t.Fatal(err)
		}
	}
	state, _, err := collabsync.InspectOperationsState(store)
	if err != nil {
		t.Fatal(err)
	}
	for _, saved := range state.CapabilityOutbox {
		if saved.ID == op.ID {
			return collabsync.RecoveryRetrySelection{OperationID: op.ID, BindingID: binding.ID, LocalRevision: plan.Preview.SourceRevision,
				PreviewDigest: saved.PreviewDigest, ReviewDigest: saved.ReviewDigest, PayloadDigest: saved.PayloadDigest}
		}
	}
	t.Fatal("shared runtime evidence missing")
	return collabsync.RecoveryRetrySelection{}
}

func TestRecoveryRetryPreviewActualCLIBatchAndNoWriteControls(t *testing.T) {
	c := newCLI(t)
	help, _, code := c.run("sync", "--help")
	if code != 0 {
		t.Fatal("real flag inventory unavailable")
	}
	provider := t.TempDir()
	tripwire := filepath.Join(provider, "forbidden-provider-call")
	script := "#!/bin/sh\nprintf 'rejected' > " + pollFixtureShellQuote(tripwire) + "\nexit 99\n"
	gh := filepath.Join(provider, "gh")
	if err := os.WriteFile(gh, []byte(script), 0700); err != nil {
		t.Fatal(err)
	}
	if exec.Command(gh, "api", "user").Run() == nil {
		t.Fatal("forbidden-provider control never went red")
	}
	if raw, err := os.ReadFile(tripwire); err != nil || string(raw) != "rejected" {
		t.Fatal("provider control did not reach the actual tripwire")
	}
	if err := os.Remove(tripwire); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", provider+":"+os.Getenv("PATH"))
	supportDir := filepath.Join(c.home, "Library", "Application Support", "commandem")
	store := collabsync.NewOperationsStore(filepath.Join(supportDir, "collaboration-operations.json"), nil)
	destination := filepath.Join(c.home, "untouched-destination")
	first := seedRecoveryPreviewOperation(t, store, destination, "first-comment", true)
	second := seedRecoveryPreviewOperation(t, store, destination, "second-comment", true)
	queued := seedRecoveryPreviewOperation(t, store, destination, "queued-comment", false)
	if err := os.Remove(store.Path() + ".lck"); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	incognito := filepath.Join(supportDir, "incognito", "retry-preview-sentinel")
	if err := os.MkdirAll(incognito, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(incognito, "tombstone.json"), []byte(`{"schema_version":1,"pid":2147483647}`), 0600); err != nil {
		t.Fatal(err)
	}
	before := collaborationFileModesTree(t, c.home)
	request := collabsync.RecoveryRetryPreviewRequest{SchemaVersion: 1, Selections: []collabsync.RecoveryRetrySelection{first, second}, Limit: 1}
	input, _ := json.Marshal(request)
	args := []string{"sync", "collaboration", "--preview-recovery-retries=-", "--dry-run", "--json"}
	started := time.Now().UTC()
	out, stderr, code := c.runStdin(string(input), args...)
	finished := time.Now().UTC()
	var response struct {
		SchemaVersion int                             `json:"schema_version"`
		Preview       collabsync.RecoveryRetryPreview `json:"recovery_retry_preview"`
	}
	if code != 0 || stderr != "" || json.Unmarshal([]byte(out), &response) != nil || response.SchemaVersion != 1 || response.Preview.Inspected != 1 || response.Preview.Omitted != 1 || len(response.Preview.Entries) != 1 {
		t.Fatalf("real bounded preview: exit=%d stderr=%s stdout=%s", code, stderr, out)
	}
	entry := response.Preview.Entries[0]
	individual, err := collabsync.PrepareDeliveryRetry(store, collabsync.DeliveryRetryRequest{SchemaVersion: 1, OperationID: first.OperationID})
	if err != nil || entry.Selection != first || entry.Disposition != "review_available" || entry.Attempts == nil || *entry.Attempts != 1 || entry.NotBefore == nil || !entry.NotBefore.Equal(individual.NotBefore) || response.Preview.ObservedAt.Before(started) || response.Preview.ObservedAt.After(finished) {
		t.Fatal("actual CLI did not receive the exact shared-runtime evidence", entry, err)
	}
	for _, forbidden := range []string{"private-original-body-canary", "private-display-canary", destination, "credential", "contract\"", "text\"", "evidence_digest", "idempotency_key"} {
		if strings.Contains(out, forbidden) {
			t.Fatalf("actual CLI emitted private evidence %q", forbidden)
		}
	}
	request.Limit = 0
	input, _ = json.Marshal(request)
	out, stderr, code = c.runStdin(string(input), "sync", "--json", "--dry-run", "--preview-recovery-retries=-", "collaboration")
	if code != 0 || stderr != "" || json.Unmarshal([]byte(out), &response) != nil || response.Preview.Inspected != 2 || response.Preview.Omitted != 0 || response.Preview.Entries[1].Selection != second || response.Preview.Entries[1].Disposition != "review_available" {
		t.Fatal("second selected entry was not independently reviewed", code, stderr)
	}
	for _, control := range []struct {
		selection collabsync.RecoveryRetrySelection
		want      string
	}{{queued, "no_longer_pending"}, {func() collabsync.RecoveryRetrySelection {
		x := first
		x.PayloadDigest = strings.Repeat("0", 64)
		return x
	}(), "stale_evidence"}} {
		input, _ := json.Marshal(collabsync.RecoveryRetryPreviewRequest{SchemaVersion: 1, Selections: []collabsync.RecoveryRetrySelection{control.selection}})
		out, stderr, code = c.runStdin(string(input), args...)
		response.Preview = collabsync.RecoveryRetryPreview{}
		if code != 0 || stderr != "" || json.Unmarshal([]byte(out), &response) != nil || response.Preview.Entries[0].Disposition != control.want || response.Preview.Entries[0].NotBefore != nil {
			t.Fatal("negative selection was treated as a current review", control.want, code, stderr)
		}
	}
	// Every real unrelated flag, even an empty/false value, refuses before input.
	pattern := regexp.MustCompile(`(?m)^\s+(?:-[a-zA-Z],\s+)?--([a-z0-9-]+)\s+(\S+)`)
	for _, match := range pattern.FindAllStringSubmatch(help, -1) {
		name := match[1]
		if name == "preview-recovery-retries" || name == "dry-run" || name == "json" || name == "help" {
			continue
		}
		value := "false"
		if match[2] == "string" {
			value = ""
		}
		out, stderr, code := c.runStdin("private-input-canary", append(args, "--"+name+"="+value)...)
		if code != 2 || out != "" || !strings.Contains(stderr, "other sync flags") || strings.Contains(stderr, "unreadable") || strings.Contains(stderr, "canary") {
			t.Fatalf("irrelevant %s reached input/state: exit=%d stderr=%s", name, code, stderr)
		}
	}
	out, stderr, code = c.runStdin("private-input-canary", "--json", "sync", "collaboration", "--preview-recovery-retries=-", "--dry-run")
	if code != 2 || out != "" || strings.Contains(stderr, "purged") || strings.Contains(stderr, "canary") {
		t.Fatal("invalid prefix syntax crossed the no-startup boundary", code, stderr)
	}
	if !reflect.DeepEqual(before, collaborationFileModesTree(t, c.home)) {
		t.Fatal("preview changed home bytes, inventory, modes or mtimes")
	}
	if _, err := os.Stat(tripwire); !os.IsNotExist(err) {
		t.Fatal("preview contacted the provider tripwire")
	}
	// Opposite control proves the marker lives on normal startup's cleanup path.
	if _, _, code := c.run("sync", "--help"); code != 0 {
		t.Fatal("ordinary startup control failed")
	}
	if _, err := os.Stat(incognito); !os.IsNotExist(err) {
		t.Fatal("normal startup did not purge the retained sentinel")
	}
}

func TestRecoveryRetryPreviewActualCLILegacySupportNeverMigrates(t *testing.T) {
	t.Parallel()
	if runtime.GOOS != "darwin" {
		t.Skip("legacy support migration is macOS-only")
	}
	c := newCLI(t)
	legacy := filepath.Join(c.home, "Library", "Application Support", "polaris")
	if err := os.MkdirAll(legacy, 0700); err != nil {
		t.Fatal(err)
	}
	selection := collabsync.RecoveryRetrySelection{OperationID: "missing-operation", BindingID: "missing-binding", LocalRevision: "missing-revision",
		PreviewDigest: strings.Repeat("a", 64), ReviewDigest: strings.Repeat("b", 64), PayloadDigest: strings.Repeat("c", 64)}
	input, _ := json.Marshal(collabsync.RecoveryRetryPreviewRequest{SchemaVersion: 1, Selections: []collabsync.RecoveryRetrySelection{selection}})
	for _, raw := range []string{`{"schema_version":6}`, "private-corrupt-state", `{"schema_version":999}`} {
		path := filepath.Join(legacy, "collaboration-operations.json")
		if err := os.WriteFile(path, []byte(raw), 0600); err != nil {
			t.Fatal(err)
		}
		before := collaborationFileModesTree(t, c.home)
		for _, args := range [][]string{
			{"sync", "collaboration", "--preview-recovery-retries=-", "--dry-run", "--json"},
			{"sync", "--dry-run", "--json", "collaboration", "--preview-recovery-retries=-"},
			{"sync", "collaboration", "--preview-recovery-retries=", "--dry-run", "--json"},
		} {
			out, stderr, code := c.runStdin(string(input), args...)
			want := 1
			if raw == `{"schema_version":6}` {
				want = 0
			}
			if strings.Contains(strings.Join(args, " "), "--preview-recovery-retries= ") {
				want = 2
			}
			if code != want || code != 0 && out != "" || strings.Contains(stderr, "private") || strings.Contains(stderr, "purged") {
				t.Fatalf("legacy/no-write refusal: exit=%d want=%d stderr=%s", code, want, stderr)
			}
			if !reflect.DeepEqual(before, collaborationFileModesTree(t, c.home)) {
				t.Fatal("preview migrated, quarantined, locked or touched legacy state")
			}
		}
	}
}
