package collabsync

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
)

func BindingSetupRequestFixture(t *testing.T) LocalMarkdownBindingSetupRequest {
	t.Helper()
	directory := filepath.Join(t.TempDir(), "markdown")
	if err := os.Mkdir(directory, 0o700); err != nil {
		t.Fatal(err)
	}
	return LocalMarkdownBindingSetupRequest{
		SchemaVersion: LocalMarkdownBindingSetupSchemaVersion,
		BindingID:     "setup-binding", Account: "folder-account", Profile: "focused",
		ProjectID: "project-commandem", Directory: directory, Acknowledged: true,
	}
}

func BindingSetupStoreFixture(t *testing.T) *OperationsStore {
	t.Helper()
	return NewOperationsStore(filepath.Join(t.TempDir(), "support", "operations.json"), ClockFunc(func() time.Time {
		return time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC)
	}))
}

func BindingSetupClonePlan(t *testing.T, plan LocalMarkdownBindingSetupPlan) LocalMarkdownBindingSetupPlan {
	t.Helper()
	raw, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	var clone LocalMarkdownBindingSetupPlan
	if err := json.Unmarshal(raw, &clone); err != nil {
		t.Fatal(err)
	}
	return clone
}

func BindingSetupAssertNoStoreEntries(t *testing.T, store *OperationsStore) {
	t.Helper()
	if _, err := os.Stat(filepath.Dir(store.Path())); !os.IsNotExist(err) {
		t.Fatalf("pre-lock refusal created support parent: %v", err)
	}
}

func BindingSetupAssertEmptyDirectory(t *testing.T, directory string) {
	t.Helper()
	entries, err := os.ReadDir(directory)
	if err != nil || len(entries) != 0 {
		t.Fatalf("setup touched selected destination: entries=%v err=%v", entries, err)
	}
}

func BindingSetupReadStoreBytes(t *testing.T, store *OperationsStore) []byte {
	t.Helper()
	raw, err := os.ReadFile(store.Path())
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestBindingSetupPrepareIsDeterministicConfigurationOnly(t *testing.T) {
	t.Parallel()
	request := BindingSetupRequestFixture(t)
	store := BindingSetupStoreFixture(t)
	first, err := PrepareLocalMarkdownBindingSetup(request)
	if err != nil {
		t.Fatal(err)
	}
	second, err := PrepareLocalMarkdownBindingSetup(request)
	if err != nil {
		t.Fatal(err)
	}
	firstBytes, _ := json.Marshal(first)
	secondBytes, _ := json.Marshal(second)
	if !bytes.Equal(firstBytes, secondBytes) || !validProofDigest(first.Digest) {
		t.Fatalf("preview is not deterministic or digest-bound: first=%+v second=%+v", first, second)
	}
	canonical, err := filepath.EvalSymlinks(request.Directory)
	if err != nil {
		t.Fatal(err)
	}
	if first.SchemaVersion != LocalMarkdownBindingSetupSchemaVersion || !first.Allowed || len(first.Denials) != 0 || first.Request.Directory != canonical || first.Binding.RemoteContainer != canonical {
		t.Fatalf("unexpected normalized plan: %+v", first)
	}
	if first.Request.PrivacyMode != privacy.ModeStandard || first.FileMode != "directory" || first.Retention != RetentionLocalFilesystem || first.CapabilityEvidence != LocalMarkdownEvidenceRevision || len(first.Disclosures) == 0 {
		t.Fatalf("configuration evidence is missing or uses a different mode vocabulary: %+v", first)
	}
	wantBinding := Binding{ID: request.BindingID,
		Connection:     ConnectionRef{Provider: LocalMarkdownProvider, Account: request.Account, Profile: request.Profile},
		LocalProjectID: request.ProjectID, RemoteContainer: canonical, Direction: DirectionPush,
		Authority: AuthorityLocalPrimary, Mapping: LocalMarkdownMapping()}
	if !reflect.DeepEqual(first.Binding, wantBinding) || first.Credential.Profile != request.Profile || first.Credential.Reference != "" {
		t.Fatalf("setup weakened the fixed binding policy: %+v", first)
	}
	var planWire map[string]json.RawMessage
	var requestWire map[string]json.RawMessage
	if err := json.Unmarshal(firstBytes, &planWire); err != nil {
		t.Fatal(err)
	}
	requestBytes, _ := json.Marshal(first.Request)
	if err := json.Unmarshal(requestBytes, &requestWire); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"source", "body", "operation", "preview", "review", "writes", "payload"} {
		if _, ok := planWire[key]; ok {
			t.Errorf("configuration plan contains content operation key %q", key)
		}
		if _, ok := requestWire[key]; ok {
			t.Errorf("configuration request contains content operation key %q", key)
		}
	}
	BindingSetupAssertNoStoreEntries(t, store)
	BindingSetupAssertEmptyDirectory(t, request.Directory)
}

func TestBindingSetupBlockedPlansAreDeterministicAndCannotPersist(t *testing.T) {
	for _, test := range []struct {
		name string
		edit func(*LocalMarkdownBindingSetupRequest)
	}{
		{"acknowledgement", func(r *LocalMarkdownBindingSetupRequest) { r.Acknowledged = false }},
		{"incognito", func(r *LocalMarkdownBindingSetupRequest) { r.PrivacyMode = privacy.ModeIncognito }},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			request := BindingSetupRequestFixture(t)
			test.edit(&request)
			plan, err := PrepareLocalMarkdownBindingSetup(request)
			if err != nil || plan.Allowed || len(plan.Denials) == 0 || !validProofDigest(plan.Digest) {
				t.Fatalf("blocked configuration plan=%+v err=%v", plan, err)
			}
			repeated, err := PrepareLocalMarkdownBindingSetup(request)
			if err != nil || !reflect.DeepEqual(plan, repeated) {
				t.Fatalf("blocked preview changed: repeated=%+v err=%v", repeated, err)
			}
			store := BindingSetupStoreFixture(t)
			if _, err := ApplyLocalMarkdownBindingSetup(store, plan, plan.Digest); err == nil {
				t.Fatal("blocked plan persisted a destination")
			}
			BindingSetupAssertNoStoreEntries(t, store)
			BindingSetupAssertEmptyDirectory(t, request.Directory)
		})
	}
}

func TestBindingSetupInvalidRequestsDoNotChangeDirectories(t *testing.T) {
	for _, test := range []struct {
		name string
		edit func(*LocalMarkdownBindingSetupRequest)
	}{
		{"schema_zero", func(r *LocalMarkdownBindingSetupRequest) { r.SchemaVersion = 0 }},
		{"schema_future", func(r *LocalMarkdownBindingSetupRequest) { r.SchemaVersion++ }},
		{"unknown_privacy", func(r *LocalMarkdownBindingSetupRequest) { r.PrivacyMode = "future_mode" }},
		{"empty_binding", func(r *LocalMarkdownBindingSetupRequest) { r.BindingID = "" }},
		{"padded_binding", func(r *LocalMarkdownBindingSetupRequest) { r.BindingID = " setup-binding " }},
		{"empty_account", func(r *LocalMarkdownBindingSetupRequest) { r.Account = "" }},
		{"padded_account", func(r *LocalMarkdownBindingSetupRequest) { r.Account += " " }},
		{"empty_profile", func(r *LocalMarkdownBindingSetupRequest) { r.Profile = "" }},
		{"padded_profile", func(r *LocalMarkdownBindingSetupRequest) { r.Profile = " " + r.Profile }},
		{"empty_project", func(r *LocalMarkdownBindingSetupRequest) { r.ProjectID = "" }},
		{"padded_project", func(r *LocalMarkdownBindingSetupRequest) { r.ProjectID += " " }},
		{"binding_control", func(r *LocalMarkdownBindingSetupRequest) { r.BindingID += "\n" }},
		{"account_control", func(r *LocalMarkdownBindingSetupRequest) { r.Account += "\x00" }},
		{"profile_control", func(r *LocalMarkdownBindingSetupRequest) { r.Profile += "\t" }},
		{"project_unicode_control", func(r *LocalMarkdownBindingSetupRequest) { r.ProjectID += "\u0085" }},
		{"binding_invalid_utf8", func(r *LocalMarkdownBindingSetupRequest) { r.BindingID = string([]byte{0xff}) }},
		{"directory_invalid_utf8", func(r *LocalMarkdownBindingSetupRequest) { r.Directory = string([]byte{0xff}) }},
		{"empty_directory", func(r *LocalMarkdownBindingSetupRequest) { r.Directory = "" }},
		{"missing_directory", func(r *LocalMarkdownBindingSetupRequest) { r.Directory = filepath.Join(r.Directory, "missing") }},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			request := BindingSetupRequestFixture(t)
			originalDirectory := request.Directory
			test.edit(&request)
			if _, err := PrepareLocalMarkdownBindingSetup(request); err == nil {
				t.Fatalf("malformed request accepted: %+v", request)
			}
			BindingSetupAssertEmptyDirectory(t, originalDirectory)
		})
	}
}

func TestBindingSetupSelectedFileAndSymlinkAreRefused(t *testing.T) {
	for _, kind := range []string{"file", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			request := BindingSetupRequestFixture(t)
			selected := filepath.Join(t.TempDir(), "selected")
			if kind == "file" {
				if err := os.WriteFile(selected, []byte("untouched"), 0o600); err != nil {
					t.Fatal(err)
				}
			} else if err := os.Symlink(request.Directory, selected); err != nil {
				t.Fatal(err)
			}
			request.Directory = selected
			if _, err := PrepareLocalMarkdownBindingSetup(request); err == nil {
				t.Fatalf("selected %s accepted as a real directory", kind)
			}
			if kind == "file" {
				raw, err := os.ReadFile(selected)
				if err != nil || string(raw) != "untouched" {
					t.Fatalf("selected file changed: %q err=%v", raw, err)
				}
			}
		})
	}
}

func TestBindingSetupEveryPlanFieldIsBoundBeforeStoreAccess(t *testing.T) {
	mutations := []struct {
		name string
		edit func(*LocalMarkdownBindingSetupPlan)
	}{
		{"schema", func(p *LocalMarkdownBindingSetupPlan) { p.SchemaVersion++ }},
		{"request_schema", func(p *LocalMarkdownBindingSetupPlan) { p.Request.SchemaVersion++ }},
		{"request_binding", func(p *LocalMarkdownBindingSetupPlan) { p.Request.BindingID += "-other" }},
		{"request_account", func(p *LocalMarkdownBindingSetupPlan) { p.Request.Account += "-other" }},
		{"request_profile", func(p *LocalMarkdownBindingSetupPlan) { p.Request.Profile += "-other" }},
		{"request_project", func(p *LocalMarkdownBindingSetupPlan) { p.Request.ProjectID += "-other" }},
		{"request_directory", func(p *LocalMarkdownBindingSetupPlan) { p.Request.Directory = filepath.Dir(p.Request.Directory) }},
		{"request_privacy", func(p *LocalMarkdownBindingSetupPlan) { p.Request.PrivacyMode = privacy.ModeStrict }},
		{"request_ack", func(p *LocalMarkdownBindingSetupPlan) { p.Request.Acknowledged = false }},
		{"binding_id", func(p *LocalMarkdownBindingSetupPlan) { p.Binding.ID += "-other" }},
		{"provider", func(p *LocalMarkdownBindingSetupPlan) { p.Binding.Connection.Provider = "fake" }},
		{"account", func(p *LocalMarkdownBindingSetupPlan) { p.Binding.Connection.Account += "-other" }},
		{"account_invalid_utf8", func(p *LocalMarkdownBindingSetupPlan) { p.Binding.Connection.Account = string([]byte{0xff}) }},
		{"profile", func(p *LocalMarkdownBindingSetupPlan) { p.Binding.Connection.Profile += "-other" }},
		{"endpoint", func(p *LocalMarkdownBindingSetupPlan) { p.Binding.Connection.Endpoint = "https://example.invalid" }},
		{"project", func(p *LocalMarkdownBindingSetupPlan) { p.Binding.LocalProjectID += "-other" }},
		{"container", func(p *LocalMarkdownBindingSetupPlan) {
			p.Binding.RemoteContainer = filepath.Dir(p.Binding.RemoteContainer)
		}},
		{"direction", func(p *LocalMarkdownBindingSetupPlan) { p.Binding.Direction = DirectionBoth }},
		{"authority", func(p *LocalMarkdownBindingSetupPlan) { p.Binding.Authority = AuthorityExternalPrimary }},
		{"mapping_version", func(p *LocalMarkdownBindingSetupPlan) { p.Binding.Mapping.Version += "-other" }},
		{"mapping_kind", func(p *LocalMarkdownBindingSetupPlan) {
			mapping := p.Binding.Mapping.Kinds[ArtifactComment]
			mapping.RemoteKind = "other_comment"
			p.Binding.Mapping.Kinds[ArtifactComment] = mapping
		}},
		{"mapping_field", func(p *LocalMarkdownBindingSetupPlan) {
			p.Binding.Mapping.Kinds[ArtifactComment].Fields[FieldBody] = "other_body"
		}},
		{"mapping_removed", func(p *LocalMarkdownBindingSetupPlan) { delete(p.Binding.Mapping.Kinds, ArtifactNote) }},
		{"credential_profile", func(p *LocalMarkdownBindingSetupPlan) { p.Credential.Profile += "-other" }},
		{"credential_reference", func(p *LocalMarkdownBindingSetupPlan) { p.Credential.Reference = "SETUP_UNUSED_REFERENCE" }},
		{"capability_evidence", func(p *LocalMarkdownBindingSetupPlan) { p.CapabilityEvidence += "-other" }},
		{"file_mode", func(p *LocalMarkdownBindingSetupPlan) { p.FileMode = "obsidian_vault" }},
		{"retention", func(p *LocalMarkdownBindingSetupPlan) { p.Retention = RetentionProviderManaged }},
		{"disclosure_added", func(p *LocalMarkdownBindingSetupPlan) { p.Disclosures = append(p.Disclosures, "unreviewed disclosure") }},
		{"disclosure_changed", func(p *LocalMarkdownBindingSetupPlan) { p.Disclosures[0] = "unreviewed disclosure" }},
		{"disclosures_removed", func(p *LocalMarkdownBindingSetupPlan) { p.Disclosures = nil }},
		{"allowed", func(p *LocalMarkdownBindingSetupPlan) { p.Allowed = false }},
		{"denial", func(p *LocalMarkdownBindingSetupPlan) { p.Denials = append(p.Denials, "unreviewed denial") }},
		{"digest", func(p *LocalMarkdownBindingSetupPlan) { p.Digest = "sha256:" + strings.Repeat("0", 64) }},
	}
	for _, mutation := range mutations {
		t.Run(mutation.name, func(t *testing.T) {
			t.Parallel()
			request := BindingSetupRequestFixture(t)
			plan, err := PrepareLocalMarkdownBindingSetup(request)
			if err != nil {
				t.Fatal(err)
			}
			changed := BindingSetupClonePlan(t, plan)
			mutation.edit(&changed)
			store := BindingSetupStoreFixture(t)
			if _, err := ApplyLocalMarkdownBindingSetup(store, changed, plan.Digest); err == nil {
				t.Fatal("changed plan persisted with the original approval")
			}
			BindingSetupAssertNoStoreEntries(t, store)
			BindingSetupAssertEmptyDirectory(t, request.Directory)
		})
	}
}

func TestBindingSetupWrongApprovalAndNilStoreAreRefused(t *testing.T) {
	t.Parallel()
	request := BindingSetupRequestFixture(t)
	plan, err := PrepareLocalMarkdownBindingSetup(request)
	if err != nil {
		t.Fatal(err)
	}
	store := BindingSetupStoreFixture(t)
	for _, digest := range []string{"", "sha256:wrong", "sha256:" + strings.Repeat("f", 64)} {
		if _, err := ApplyLocalMarkdownBindingSetup(store, plan, digest); err == nil {
			t.Errorf("invalid approval %q persisted configuration", digest)
		}
	}
	if _, err := ApplyLocalMarkdownBindingSetup(nil, plan, plan.Digest); err == nil {
		t.Fatal("nil operations store accepted")
	}
	BindingSetupAssertNoStoreEntries(t, store)
	BindingSetupAssertEmptyDirectory(t, request.Directory)
}

func TestBindingSetupPersistsOnlyConsistentPushBindingAndEmptyCheckpoint(t *testing.T) {
	t.Parallel()
	request := BindingSetupRequestFixture(t)
	plan, err := PrepareLocalMarkdownBindingSetup(request)
	if err != nil {
		t.Fatal(err)
	}
	store := BindingSetupStoreFixture(t)
	result, err := ApplyLocalMarkdownBindingSetup(store, plan, plan.Digest)
	if err != nil || !result.Created || result.SchemaVersion != LocalMarkdownBindingSetupSchemaVersion || result.BindingID != request.BindingID || result.ReviewDigest != plan.Digest {
		t.Fatalf("setup result=%+v err=%v", result, err)
	}
	state, _, err := InspectOperationsState(store)
	if err != nil || state.SchemaVersion != OperationsStoreSchemaVersion || len(state.CapabilityBindings) != 1 || len(state.Checkpoints) != 1 {
		t.Fatalf("setup state=%+v err=%v", state, err)
	}
	binding := state.CapabilityBindings[0]
	if binding.Capability != CollaborationCapability || binding.Provider != LocalMarkdownProvider || binding.ID != request.BindingID || binding.Account != request.Account || binding.Profile != request.Profile || binding.LocalProject != request.ProjectID || binding.RemoteContainer != plan.Request.Directory || binding.Direction != string(DirectionPush) || binding.Authority != string(AuthorityLocalPrimary) || !binding.PushEnabled || binding.PullEnabled || binding.MappingVersion != LocalMarkdownEvidenceRevision || binding.CapabilityRevision != LocalMarkdownEvidenceRevision || binding.Credential != plan.Credential {
		t.Fatalf("runtime binding disagrees with reviewed fixed policy: %+v", binding)
	}
	runtime, err := runtimeBindingFromCapability(binding)
	if err != nil || !reflect.DeepEqual(runtime.Binding, plan.Binding) || runtime.Credential != plan.Credential || runtime.CapabilityRevision != plan.CapabilityEvidence || binding.ContractDigest != rawDigest(binding.Contract) {
		t.Fatalf("typed contract/runtime mismatch: runtime=%+v binding=%+v err=%v", runtime, binding, err)
	}
	checkpoint := state.Checkpoints[0]
	if checkpoint.BindingID != capabilityCheckpointID(CollaborationCapability, request.BindingID) || checkpoint.PullCursor != "" || checkpoint.PushCursor != "" || !checkpoint.RateLimitedUntil.IsZero() {
		t.Fatalf("setup created nonempty checkpoint: %+v", checkpoint)
	}
	if len(state.Bindings)+len(state.Outbox)+len(state.Inbox)+len(state.Tombstones)+len(state.Drafts)+len(state.Merges)+len(state.Conflicts)+len(state.CapabilityReviews)+len(state.CapabilityOutbox)+len(state.CapabilityInbox)+len(state.CapabilityReceipts)+len(state.CapabilityConflicts)+len(state.CapabilityTombstones) != 0 {
		t.Fatalf("setup produced content, review or delivery state: %+v", state)
	}
	info, err := os.Stat(store.Path())
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("operations state mode=%v err=%v", info, err)
	}
	BindingSetupAssertEmptyDirectory(t, request.Directory)
	if _, err := os.Stat(filepath.Join(request.Directory, localMarkdownIndexName)); !os.IsNotExist(err) {
		t.Fatalf("setup created adapter sidecar: %v", err)
	}

	health := NewLocalMarkdownWatchHealthStore(filepath.Join(t.TempDir(), "health.json"))
	manager := NewLocalMarkdownWatchManager(store, health)
	started := 0
	manager.start = func(context.Context, *OperationsStore, string, *LocalMarkdownAdapter, func(LocalMarkdownWatchEvidence)) (localMarkdownWatchCloser, error) {
		started++
		return nil, errors.New("setup binding must never be selected for watching")
	}
	if err := manager.reconcile(context.Background()); err != nil || started != 0 || len(manager.active) != 0 {
		t.Fatalf("setup enabled watching: starts=%d active=%v err=%v", started, manager.active, err)
	}
	if _, err := os.Stat(health.path); !os.IsNotExist(err) {
		t.Fatalf("setup binding created watcher health state: %v", err)
	}
}

func TestBindingSetupReplayPreservesExistingBytesOperationsAndCheckpoint(t *testing.T) {
	t.Parallel()
	store, clock, _, pendingReview := newCapabilityFixture(t, true, true)
	saved, _, err := store.SaveCapabilityReview(pendingReview)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := store.ConsumeCapabilityReview("planning", saved.ID, saved.ApprovalDigest); err != nil {
		t.Fatal(err)
	}
	beforeState, _, err := InspectOperationsState(store)
	if err != nil {
		t.Fatal(err)
	}
	request := BindingSetupRequestFixture(t)
	plan, err := PrepareLocalMarkdownBindingSetup(request)
	if err != nil {
		t.Fatal(err)
	}
	if result, err := ApplyLocalMarkdownBindingSetup(store, plan, plan.Digest); err != nil || !result.Created {
		t.Fatalf("first setup result=%+v err=%v", result, err)
	}
	afterState, _, err := InspectOperationsState(store)
	if err != nil {
		t.Fatal(err)
	}
	for _, original := range beforeState.CapabilityBindings {
		current, found := capabilityBinding(afterState, original.Capability, original.ID)
		if !found || !reflect.DeepEqual(current, original) {
			t.Fatalf("setup changed an unrelated binding: original=%+v current=%+v", original, current)
		}
	}
	if !reflect.DeepEqual(afterState.CapabilityReviews, beforeState.CapabilityReviews) || !reflect.DeepEqual(afterState.CapabilityOutbox, beforeState.CapabilityOutbox) || !reflect.DeepEqual(afterState.CapabilityReceipts, beforeState.CapabilityReceipts) {
		t.Fatal("configuration setup changed existing reviewed work")
	}
	if err := store.update(func(state *OperationsState, now time.Time) error {
		for i := range state.Checkpoints {
			if state.Checkpoints[i].BindingID == capabilityCheckpointID(CollaborationCapability, request.BindingID) {
				state.Checkpoints[i].PushCursor = "existing-push-cursor"
				state.Checkpoints[i].UpdatedAt = now
			}
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	before := BindingSetupReadStoreBytes(t, store)
	clock.Advance(time.Hour)
	result, err := ApplyLocalMarkdownBindingSetup(store, plan, plan.Digest)
	if err != nil || result.Created || result.BindingID != request.BindingID || result.ReviewDigest != plan.Digest {
		t.Fatalf("exact replay result=%+v err=%v", result, err)
	}
	if after := BindingSetupReadStoreBytes(t, store); !bytes.Equal(before, after) {
		t.Fatal("exact replay rewrote timestamps, checkpoint or store bytes")
	}
	BindingSetupAssertEmptyDirectory(t, request.Directory)
}

func TestBindingSetupOccupiedIdentityCannotRetarget(t *testing.T) {
	for _, field := range []string{"account", "profile", "project", "directory"} {
		t.Run(field, func(t *testing.T) {
			t.Parallel()
			request := BindingSetupRequestFixture(t)
			plan, err := PrepareLocalMarkdownBindingSetup(request)
			if err != nil {
				t.Fatal(err)
			}
			store := BindingSetupStoreFixture(t)
			if _, err := ApplyLocalMarkdownBindingSetup(store, plan, plan.Digest); err != nil {
				t.Fatal(err)
			}
			before := BindingSetupReadStoreBytes(t, store)
			switch field {
			case "account":
				request.Account += "-other"
			case "profile":
				request.Profile += "-other"
			case "project":
				request.ProjectID += "-other"
			case "directory":
				request.Directory = t.TempDir()
			}
			changed, err := PrepareLocalMarkdownBindingSetup(request)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := ApplyLocalMarkdownBindingSetup(store, changed, changed.Digest); err == nil {
				t.Fatal("occupied binding was retargeted by create-only setup")
			}
			if after := BindingSetupReadStoreBytes(t, store); !bytes.Equal(before, after) {
				t.Fatal("refused retarget changed durable state")
			}
			BindingSetupAssertEmptyDirectory(t, plan.Request.Directory)
			BindingSetupAssertEmptyDirectory(t, changed.Request.Directory)
		})
	}
}

func TestBindingSetupCorruptLegacyAndFutureStoresAreNotRewritten(t *testing.T) {
	for _, test := range []struct {
		name string
		raw  []byte
	}{
		{"corrupt", []byte("{not-json")},
		{"legacy_four", []byte(`{"schema_version":4}`)},
		{"legacy_five", []byte(`{"schema_version":5}`)},
		{"future", []byte(`{"schema_version":999,"future_field":"preserve-me"}`)},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			request := BindingSetupRequestFixture(t)
			plan, err := PrepareLocalMarkdownBindingSetup(request)
			if err != nil {
				t.Fatal(err)
			}
			store := BindingSetupStoreFixture(t)
			if err := os.MkdirAll(filepath.Dir(store.Path()), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(store.Path(), test.raw, 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := ApplyLocalMarkdownBindingSetup(store, plan, plan.Digest); err == nil {
				t.Fatal("invalid or unsupported store accepted for setup")
			}
			if after := BindingSetupReadStoreBytes(t, store); !bytes.Equal(test.raw, after) {
				t.Fatal("setup rewrote invalid or unsupported schema bytes")
			}
			if matches, err := filepath.Glob(store.Path() + ".corrupt*"); err != nil || len(matches) != 0 {
				t.Fatalf("setup quarantined state: matches=%v err=%v", matches, err)
			}
			if _, err := os.Stat(store.Path() + ".lck"); !os.IsNotExist(err) {
				t.Fatalf("invalid store preflight created a lock: %v", err)
			}
			if _, err := os.Stat(store.Path() + ".tmp"); !os.IsNotExist(err) {
				t.Fatalf("invalid store preflight created temporary state: %v", err)
			}
			BindingSetupAssertEmptyDirectory(t, request.Directory)
		})
	}
}

func TestBindingSetupDestinationStoreOverlapIsRefusedBeforeLock(t *testing.T) {
	for _, kind := range []string{"same_path", "child", "missing_child_parent", "canonical_alias", "lock_path"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			request := BindingSetupRequestFixture(t)
			plan, err := PrepareLocalMarkdownBindingSetup(request)
			if err != nil {
				t.Fatal(err)
			}
			storePath := request.Directory
			switch kind {
			case "child":
				storePath = filepath.Join(request.Directory, "operations.json")
			case "missing_child_parent":
				storePath = filepath.Join(request.Directory, "nested", "operations.json")
			case "canonical_alias":
				alias := filepath.Join(t.TempDir(), "alias")
				if err := os.Symlink(request.Directory, alias); err != nil {
					t.Fatal(err)
				}
				storePath = filepath.Join(alias, "operations.json")
			case "lock_path":
				storePath = filepath.Join(filepath.Dir(request.Directory), "separate-store")
				if err := os.Symlink(request.Directory, storePath+".lck"); err != nil {
					t.Fatal(err)
				}
			}
			store := NewOperationsStore(storePath, nil)
			if _, err := ApplyLocalMarkdownBindingSetup(store, plan, plan.Digest); err == nil {
				t.Fatal("store/lock overlap with destination was accepted")
			}
			BindingSetupAssertEmptyDirectory(t, request.Directory)
			if kind != "same_path" {
				if _, err := os.Stat(storePath); !os.IsNotExist(err) {
					t.Fatalf("overlap refusal created operations file: %v", err)
				}
			}
			if kind != "lock_path" {
				if _, err := os.Stat(storePath + ".lck"); !os.IsNotExist(err) {
					t.Fatalf("overlap refusal created lock: %v", err)
				}
			}
		})
	}
}

func TestBindingSetupChangedDirectoryRefusesBeforeStoreAccess(t *testing.T) {
	for _, kind := range []string{"removed", "file", "symlink"} {
		t.Run(kind, func(t *testing.T) {
			t.Parallel()
			request := BindingSetupRequestFixture(t)
			plan, err := PrepareLocalMarkdownBindingSetup(request)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.Remove(request.Directory); err != nil {
				t.Fatal(err)
			}
			var replacement string
			if kind == "file" {
				if err := os.WriteFile(request.Directory, []byte("replacement stays unchanged"), 0o600); err != nil {
					t.Fatal(err)
				}
			} else if kind == "symlink" {
				replacement = t.TempDir()
				if err := os.Symlink(replacement, request.Directory); err != nil {
					t.Fatal(err)
				}
			}
			store := BindingSetupStoreFixture(t)
			if _, err := ApplyLocalMarkdownBindingSetup(store, plan, plan.Digest); err == nil {
				t.Fatal("changed directory identity was accepted")
			}
			BindingSetupAssertNoStoreEntries(t, store)
			if kind == "file" {
				raw, err := os.ReadFile(request.Directory)
				if err != nil || string(raw) != "replacement stays unchanged" {
					t.Fatalf("replacement file changed: %q err=%v", raw, err)
				}
			} else if kind == "symlink" {
				BindingSetupAssertEmptyDirectory(t, replacement)
			}
		})
	}
}

func TestBindingSetupUnicodeIdentitiesPreserveExactBytes(t *testing.T) {
	t.Parallel()
	request := BindingSetupRequestFixture(t)
	store := BindingSetupStoreFixture(t)
	for _, spelling := range []string{"caf\u00e9", "cafe\u0301"} {
		request.BindingID = "binding-" + spelling
		request.Account = "account-" + spelling
		request.Profile = "profile-" + spelling
		request.ProjectID = "project-" + spelling
		plan, err := PrepareLocalMarkdownBindingSetup(request)
		if err != nil {
			t.Fatal(err)
		}
		if result, err := ApplyLocalMarkdownBindingSetup(store, plan, plan.Digest); err != nil || !result.Created {
			t.Fatalf("Unicode setup result=%+v err=%v", result, err)
		}
		state, _, err := InspectOperationsState(store)
		if err != nil {
			t.Fatal(err)
		}
		binding, found := capabilityBinding(state, CollaborationCapability, request.BindingID)
		if !found || binding.Account != request.Account || binding.Profile != request.Profile || binding.LocalProject != request.ProjectID {
			t.Fatalf("Unicode identity bytes changed: %+v", binding)
		}
	}
	state, _, err := InspectOperationsState(store)
	if err != nil || len(state.CapabilityBindings) != 2 {
		t.Fatalf("canonically equivalent identity bytes were merged: state=%+v err=%v", state, err)
	}
}

func TestBindingSetupConcurrentIdenticalCreatesExactlyOneBinding(t *testing.T) {
	t.Parallel()
	request := BindingSetupRequestFixture(t)
	plan, err := PrepareLocalMarkdownBindingSetup(request)
	if err != nil {
		t.Fatal(err)
	}
	store := BindingSetupStoreFixture(t)
	const attempts = 8
	results := make(chan LocalMarkdownBindingSetupResult, attempts)
	failures := make(chan error, attempts)
	var workers sync.WaitGroup
	for range attempts {
		workers.Add(1)
		go func() {
			defer workers.Done()
			other := NewOperationsStore(store.Path(), store.clock)
			result, err := ApplyLocalMarkdownBindingSetup(other, plan, plan.Digest)
			if err != nil {
				failures <- err
				return
			}
			results <- result
		}()
	}
	workers.Wait()
	close(results)
	close(failures)
	for err := range failures {
		t.Errorf("identical concurrent setup failed: %v", err)
	}
	created, completed := 0, 0
	for result := range results {
		completed++
		if result.Created {
			created++
		}
	}
	state, _, err := InspectOperationsState(store)
	if err != nil || completed != attempts || created != 1 || len(state.CapabilityBindings) != 1 || len(state.Checkpoints) != 1 {
		t.Fatalf("concurrent setup completed=%d created=%d state=%+v err=%v", completed, created, state, err)
	}
	BindingSetupAssertEmptyDirectory(t, request.Directory)
}

func TestBindingSetupConcurrentConflictingCreatesNeverRetarget(t *testing.T) {
	t.Parallel()
	request := BindingSetupRequestFixture(t)
	first, err := PrepareLocalMarkdownBindingSetup(request)
	if err != nil {
		t.Fatal(err)
	}
	request.Account = "different-account"
	second, err := PrepareLocalMarkdownBindingSetup(request)
	if err != nil {
		t.Fatal(err)
	}
	store := BindingSetupStoreFixture(t)
	type BindingSetupAttempt struct {
		account string
		result  LocalMarkdownBindingSetupResult
		err     error
	}
	attempts := make(chan BindingSetupAttempt, 2)
	var workers sync.WaitGroup
	for _, plan := range []LocalMarkdownBindingSetupPlan{first, second} {
		workers.Add(1)
		go func(plan LocalMarkdownBindingSetupPlan) {
			defer workers.Done()
			result, err := ApplyLocalMarkdownBindingSetup(NewOperationsStore(store.Path(), store.clock), plan, plan.Digest)
			attempts <- BindingSetupAttempt{account: plan.Request.Account, result: result, err: err}
		}(plan)
	}
	workers.Wait()
	close(attempts)
	created, rejected := 0, 0
	var winningAccount string
	for attempt := range attempts {
		if attempt.err != nil {
			rejected++
		} else if attempt.result.Created {
			created++
			winningAccount = attempt.account
		} else {
			t.Error("conflicting account was accepted as an exact replay")
		}
	}
	state, _, err := InspectOperationsState(store)
	if err != nil || created != 1 || rejected != 1 || len(state.CapabilityBindings) != 1 || state.CapabilityBindings[0].Account != winningAccount {
		t.Fatalf("conflicting setup created=%d rejected=%d winner=%q state=%+v err=%v", created, rejected, winningAccount, state, err)
	}
	BindingSetupAssertEmptyDirectory(t, request.Directory)
}

func TestBindingSetupPhysicalDirectoryAliasesCannotHideStoreOverlap(t *testing.T) {
	for _, alias := range []struct{ name, selected, alternate string }{
		{"case", "markdown", "MARKDOWN"},
		{"unicode", "caf\u00e9", "cafe\u0301"},
	} {
		t.Run(alias.name, func(t *testing.T) {
			t.Parallel()
			parent := t.TempDir()
			selected := filepath.Join(parent, alias.selected)
			alternate := filepath.Join(parent, alias.alternate)
			if err := os.Mkdir(selected, 0o700); err != nil {
				t.Fatal(err)
			}
			selectedInfo, err := os.Stat(selected)
			if err != nil {
				t.Fatal(err)
			}
			alternateInfo, err := os.Stat(alternate)
			if os.IsNotExist(err) || err == nil && !os.SameFile(selectedInfo, alternateInfo) {
				t.Skip("this filesystem does not resolve these spellings to one directory")
			}
			if err != nil {
				t.Fatal(err)
			}
			request := BindingSetupRequestFixture(t)
			request.Directory = selected
			plan, err := PrepareLocalMarkdownBindingSetup(request)
			if err != nil {
				t.Fatal(err)
			}
			storePath := filepath.Join(alternate, "operations.json")
			if _, err := ApplyLocalMarkdownBindingSetup(NewOperationsStore(storePath, nil), plan, plan.Digest); err == nil {
				t.Error("physically overlapping store was accepted through a different path spelling")
			}
			BindingSetupAssertEmptyDirectory(t, selected)
		})
	}
}

func TestBindingSetupStatePathRefusesNamedPipeWithoutReadingIt(t *testing.T) {
	t.Parallel()
	request := BindingSetupRequestFixture(t)
	fifo := filepath.Join(t.TempDir(), "operations.pipe")
	if err := syscall.Mkfifo(fifo, 0o600); err != nil {
		t.Fatal(err)
	}
	// This is a direct path-inspection control, not Apply or a store read:
	// attempting os.ReadFile on an unwritten FIFO would block the test.
	if path, err := localMarkdownSetupStatePath(fifo, request.Directory); err == nil {
		t.Fatalf("named pipe accepted as a regular operations-state file: %q", path)
	}
	if _, err := os.Stat(fifo + ".lck"); !os.IsNotExist(err) {
		t.Fatalf("path inspection created lock state: %v", err)
	}
}

func TestBindingSetupAuxiliaryStateSymlinksCannotTouchDestination(t *testing.T) {
	for _, auxiliary := range []string{".lck", ".tmp"} {
		t.Run(auxiliary, func(t *testing.T) {
			t.Parallel()
			request := BindingSetupRequestFixture(t)
			plan, err := PrepareLocalMarkdownBindingSetup(request)
			if err != nil {
				t.Fatal(err)
			}
			store := BindingSetupStoreFixture(t)
			if err := os.MkdirAll(filepath.Dir(store.Path()), 0o700); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(request.Directory, "fixture-lock-target")
			const syntheticNote = "synthetic note must stay byte-identical"
			if auxiliary == ".tmp" {
				target = filepath.Join(request.Directory, "synthetic-note.md")
				if err := os.WriteFile(target, []byte(syntheticNote), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Symlink(target, store.Path()+auxiliary); err != nil {
				t.Fatal(err)
			}
			if _, err := ApplyLocalMarkdownBindingSetup(store, plan, plan.Digest); err == nil {
				t.Error("metadata-only setup accepted an auxiliary state symlink into its destination")
			}
			if auxiliary == ".tmp" {
				raw, err := os.ReadFile(target)
				if err != nil || string(raw) != syntheticNote {
					t.Errorf("metadata-only setup changed synthetic note bytes: len=%d err=%v", len(raw), err)
				}
			} else if _, err := os.Stat(target); !os.IsNotExist(err) {
				t.Errorf("metadata-only setup created a lock target in its destination: %v", err)
			}
			if _, err := os.Lstat(store.Path()); !os.IsNotExist(err) {
				t.Errorf("auxiliary-path refusal created operations state: %v", err)
			}
		})
	}
}
