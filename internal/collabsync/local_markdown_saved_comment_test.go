package collabsync

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/privacy"
)

// These fixtures exercise preview only. Setup and local Comment creation are
// deliberately confined to t.TempDir; neither the old nor new writer is applied.
func savedCommentFixture615(t *testing.T) (CapabilityBinding, SavedLocalMarkdownCommentRequest) {
	t.Helper()
	contract := Binding{
		ID:             "saved-comment-destination",
		Connection:     ConnectionRef{Provider: LocalMarkdownProvider, Account: "stored-folder-account", Profile: "stored-profile"},
		LocalProjectID: "fixture-project", RemoteContainer: "/fixture/local-markdown-metadata-only",
		Direction: DirectionPush, Authority: AuthorityLocalPrimary, Mapping: LocalMarkdownMapping(),
	}
	raw, err := json.Marshal(contract)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC)
	binding := CapabilityBinding{
		ID: contract.ID, Capability: CollaborationCapability,
		Provider: contract.Connection.Provider, Account: contract.Connection.Account, Profile: contract.Connection.Profile,
		LocalProject: contract.LocalProjectID, RemoteContainer: contract.RemoteContainer,
		Direction: string(contract.Direction), Authority: string(contract.Authority), PushEnabled: true,
		MappingVersion: contract.Mapping.Version, CapabilityRevision: LocalMarkdownCapabilities().EvidenceRevision,
		Credential: CredentialReference{Profile: contract.Connection.Profile}, Contract: raw, ContractDigest: rawDigest(raw),
		CreatedAt: now, UpdatedAt: now,
	}
	request := SavedLocalMarkdownCommentRequest{
		SchemaVersion: SavedLocalMarkdownCommentSchemaVersion, BindingID: binding.ID, ContractDigest: binding.ContractDigest,
		Source: Source{Kind: ArtifactComment, ID: "fixture-comment", Revision: "fixture-revision",
			Target: TargetRef{Kind: TargetProject, ProjectID: contract.LocalProjectID, ObjectID: contract.LocalProjectID},
			Body:   "A local fixture Comment for an exact saved destination.", Visibility: VisibilityProject,
			Provenance: Provenance{Origin: OriginLocal}},
		PrivacyMode: privacy.ModeStandard, Acknowledged: true,
	}
	return binding, request
}

func savedCommentContract615(t *testing.T, binding CapabilityBinding) Binding {
	t.Helper()
	var contract Binding
	if err := json.Unmarshal(binding.Contract, &contract); err != nil {
		t.Fatal(err)
	}
	return contract
}

// Resynchronize every known outer field so a contract eligibility control is
// not accidentally satisfied by an unrelated envelope-mismatch refusal.
func savedCommentRewriteContract615(t *testing.T, binding *CapabilityBinding, request *SavedLocalMarkdownCommentRequest, change func(*Binding)) {
	t.Helper()
	contract := savedCommentContract615(t, *binding)
	change(&contract)
	raw, err := json.Marshal(contract)
	if err != nil {
		t.Fatal(err)
	}
	binding.Contract, binding.ContractDigest = raw, rawDigest(raw)
	binding.ID, binding.Provider, binding.Account, binding.Profile = contract.ID, contract.Connection.Provider, contract.Connection.Account, contract.Connection.Profile
	binding.LocalProject, binding.RemoteContainer = contract.LocalProjectID, contract.RemoteContainer
	binding.Direction, binding.Authority, binding.MappingVersion = string(contract.Direction), string(contract.Authority), contract.Mapping.Version
	binding.Credential.Profile = contract.Connection.Profile
	request.BindingID, request.ContractDigest = binding.ID, binding.ContractDigest
}

type savedCommentTreeEntry615 struct {
	Mode     fs.FileMode
	Size     int64
	Modified int64
	Bytes    string
	Link     string
}

func savedCommentTree615(t *testing.T, root string) map[string]savedCommentTreeEntry615 {
	t.Helper()
	result := map[string]savedCommentTreeEntry615{}
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := os.Lstat(path)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		value := savedCommentTreeEntry615{Mode: info.Mode(), Size: info.Size(), Modified: info.ModTime().UnixNano()}
		if info.Mode().IsRegular() {
			raw, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			value.Bytes = string(raw)
		} else if info.Mode()&os.ModeSymlink != 0 {
			value.Link, err = os.Readlink(path)
			if err != nil {
				return err
			}
		}
		result[rel] = value
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return result
}

func savedCommentAssertTree615(t *testing.T, root string, before map[string]savedCommentTreeEntry615) {
	t.Helper()
	if after := savedCommentTree615(t, root); !reflect.DeepEqual(before, after) {
		t.Fatalf("preview changed local fixture bytes, modes, mtimes, links or inventory:\nbefore=%#v\nafter=%#v", before, after)
	}
}

func savedCommentStoredFixture615(t *testing.T) (string, *OperationsStore, CapabilityBinding, SavedLocalMarkdownCommentRequest) {
	t.Helper()
	root := t.TempDir()
	destination := filepath.Join(root, "destination")
	if err := os.Mkdir(destination, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(destination, "unrelated.md"), []byte("Unrelated destination content must remain exact.\n"), 0600); err != nil {
		t.Fatal(err)
	}
	binding, request := savedCommentFixture615(t)
	store := NewOperationsStore(filepath.Join(root, "support", "operations.json"), ClockFunc(func() time.Time { return binding.CreatedAt }))
	for _, id := range []string{binding.ID, "unrelated-saved-destination"} {
		setup, err := PrepareLocalMarkdownBindingSetup(LocalMarkdownBindingSetupRequest{
			SchemaVersion: LocalMarkdownBindingSetupSchemaVersion, BindingID: id,
			Account: binding.Account, Profile: binding.Profile, ProjectID: binding.LocalProject,
			Directory: destination, PrivacyMode: privacy.ModeStandard, Acknowledged: true,
		})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := ApplyLocalMarkdownBindingSetup(store, setup, setup.Digest); err != nil {
			t.Fatal(err)
		}
	}
	state, _, err := store.Load()
	if err != nil {
		t.Fatal(err)
	}
	for _, stored := range state.CapabilityBindings {
		if stored.ID == binding.ID {
			binding = stored
		}
	}
	if len(state.CapabilityBindings) != 2 || binding.RemoteContainer == "/fixture/local-markdown-metadata-only" {
		t.Fatal("real saved setup fixture was not delivered")
	}
	native := NewNativeStore(filepath.Join(root, "support", "native-comments.json"))
	entry, err := native.AddComment(request.Source.Target, CommentMutation{
		Body: request.Source.Body, Visibility: VisibilityProject,
		Author: AuthorRef{Kind: AuthorHuman, ID: "fixture-owner"},
	})
	if err != nil {
		t.Fatal(err)
	}
	view, err := native.ReadThread(request.Source.Target)
	if err != nil {
		t.Fatal(err)
	}
	request.Source, err = SourceFromComment(view.Thread, entry)
	if err != nil {
		t.Fatal(err)
	}
	request.ContractDigest = binding.ContractDigest
	return root, store, binding, request
}

func TestSavedLocalMarkdownCommentRealSavedSetupAndLegacyDirectionControl(t *testing.T) {
	root, store, binding, request := savedCommentStoredFixture615(t)
	before := savedCommentTree615(t, root)
	legacy, err := PrepareLocalMarkdownWrite(LocalMarkdownWriteRequest{
		SchemaVersion: LocalMarkdownWriteSchemaVersion, BindingID: binding.ID,
		Account: binding.Account, Profile: binding.Profile, Directory: binding.RemoteContainer,
		Source: request.Source, Operation: OperationCreate, PrivacyMode: request.PrivacyMode, Acknowledged: true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if legacy.Preview.Direction != DirectionBoth || binding.Direction != string(DirectionPush) {
		t.Fatalf("legacy source gap control not delivered: legacy=%s saved=%s", legacy.Preview.Direction, binding.Direction)
	}
	plan, err := InspectSavedLocalMarkdownComment(store, request)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(plan.Binding, binding) || !reflect.DeepEqual(plan.Request.Source, request.Source) {
		t.Fatal("saved preview substituted the captured binding or native Comment")
	}
	if plan.Preview.Direction != DirectionPush || plan.Preview.Authority != AuthorityLocalPrimary || plan.Preview.Operation != OperationCreate {
		t.Fatalf("saved preview widened the operation: %#v", plan.Preview)
	}
	if plan.Preview.Connection.Account != binding.Account || plan.Preview.Connection.Profile != binding.Profile || plan.Preview.RemoteContainer != binding.RemoteContainer {
		t.Fatal("saved preview did not derive destination identity from configuration")
	}
	if !plan.Review.Allowed || plan.ApplyAvailable || !validProofDigest(plan.BindingSnapshotDigest) || !validProofDigest(plan.Digest) {
		t.Fatalf("healthy preview missing proof or misrepresented apply: %#v", plan)
	}
	if plan.Review.Audience.Account != binding.Account || plan.Review.Audience.Profile != binding.Profile || plan.Review.Retention.Provider != RetentionLocalFilesystem {
		t.Fatal("privacy review substituted saved identity or retention")
	}
	if len(plan.Disclosures) == 0 {
		t.Fatal("preview-only boundary must be disclosed")
	}
	raw, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	var envelope map[string]json.RawMessage
	if err := json.Unmarshal(raw, &envelope); err != nil {
		t.Fatal(err)
	}
	if string(envelope["apply_available"]) != "false" {
		t.Fatal("apply_available:false must be explicit on the wire")
	}
	savedCommentAssertTree615(t, root, before)
}

func TestSavedLocalMarkdownCommentPurePreviewDoesNotStatOrCreateContainer(t *testing.T) {
	root := t.TempDir()
	binding, request := savedCommentFixture615(t)
	savedCommentRewriteContract615(t, &binding, &request, func(contract *Binding) {
		contract.RemoteContainer = filepath.Join(root, "not-created", "destination")
	})
	before := savedCommentTree615(t, root)
	plan, err := PrepareSavedLocalMarkdownComment(binding, request)
	if err != nil {
		t.Fatalf("metadata-only preview must not require filesystem access: %v", err)
	}
	if plan.Preview.RemoteContainer != binding.RemoteContainer || plan.ApplyAvailable {
		t.Fatal("pure preview replaced a metadata-only destination or enabled apply")
	}
	savedCommentAssertTree615(t, root, before)
}

func TestSavedLocalMarkdownCommentDeterministicSemanticSnapshotProof(t *testing.T) {
	binding, request := savedCommentFixture615(t)
	first, err := PrepareSavedLocalMarkdownComment(binding, request)
	if err != nil {
		t.Fatal(err)
	}
	bindingRaw, err := json.Marshal(binding)
	if err != nil {
		t.Fatal(err)
	}
	if first.BindingSnapshotDigest != rawDigest(bindingRaw) {
		t.Fatal("snapshot proof must bind the entire validated CapabilityBinding, not just its contract")
	}
	unsigned := first
	unsigned.Digest = ""
	planRaw, err := json.Marshal(unsigned)
	if err != nil {
		t.Fatal(err)
	}
	if first.Digest != rawDigest(planRaw) {
		t.Fatal("whole plan proof must bind every field except the proof value itself")
	}
	second, err := PrepareSavedLocalMarkdownComment(binding, request)
	if err != nil || !reflect.DeepEqual(first, second) {
		t.Fatalf("identical preview is not deterministic: %v", err)
	}
	for _, field := range []string{"created_at", "updated_at"} {
		t.Run(field, func(t *testing.T) {
			changed := binding
			if field == "created_at" {
				changed.CreatedAt = changed.CreatedAt.Add(-time.Second)
			} else {
				changed.UpdatedAt = changed.UpdatedAt.Add(time.Second)
			}
			plan, err := PrepareSavedLocalMarkdownComment(changed, request)
			if err != nil {
				t.Fatal(err)
			}
			if changed.ContractDigest != binding.ContractDigest || plan.BindingSnapshotDigest == first.BindingSnapshotDigest || plan.Digest == first.Digest {
				t.Fatal("complete snapshot/plan proof omitted a stored timestamp outside contract_digest")
			}
			if plan.Preview.Digest != first.Preview.Digest || plan.Review.Digest != first.Review.Digest {
				t.Fatal("timestamp-only metadata change retargeted content projection or privacy review")
			}
		})
	}
	var semantic any
	if err := json.Unmarshal(binding.Contract, &semantic); err != nil {
		t.Fatal(err)
	}
	reformatted, err := json.MarshalIndent(semantic, "", "  ")
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Equal(binding.Contract, reformatted) || rawDigest(reformatted) != binding.ContractDigest {
		t.Fatal("semantic JSON transport control not delivered")
	}
	binding.Contract = reformatted
	transported, err := PrepareSavedLocalMarkdownComment(binding, request)
	if err != nil || transported.BindingSnapshotDigest != first.BindingSnapshotDigest || transported.Digest != first.Digest {
		t.Fatalf("semantic snapshot falsely depended on raw JSON spelling: %v", err)
	}
}

func TestSavedLocalMarkdownCommentWholePlanBindsRequestAndContent(t *testing.T) {
	binding, request := savedCommentFixture615(t)
	original, err := PrepareSavedLocalMarkdownComment(binding, request)
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name   string
		change func(*SavedLocalMarkdownCommentRequest)
	}{
		{"body", func(r *SavedLocalMarkdownCommentRequest) { r.Source.Body += " An explicit changed revision body." }},
		{"source ID", func(r *SavedLocalMarkdownCommentRequest) { r.Source.ID += "-new" }},
		{"source revision", func(r *SavedLocalMarkdownCommentRequest) { r.Source.Revision += "-new" }},
		{"target object", func(r *SavedLocalMarkdownCommentRequest) {
			r.Source.Target.Kind = TargetMission
			r.Source.Target.ObjectID = "m-12345678"
		}},
		{"display path", func(r *SavedLocalMarkdownCommentRequest) { r.Source.Target.DisplayPath = "Fixture display label" }},
		{"acknowledgement", func(r *SavedLocalMarkdownCommentRequest) { r.Acknowledged = false }},
		{"private permission", func(r *SavedLocalMarkdownCommentRequest) { r.PrivateSyncEnabled = true }},
		{"privacy mode", func(r *SavedLocalMarkdownCommentRequest) { r.PrivacyMode = privacy.ModeStrict }},
	} {
		t.Run(test.name, func(t *testing.T) {
			changed := request
			test.change(&changed)
			plan, err := PrepareSavedLocalMarkdownComment(binding, changed)
			if err != nil {
				t.Fatal(err)
			}
			if plan.Digest == original.Digest || plan.BindingSnapshotDigest != original.BindingSnapshotDigest {
				t.Fatal("whole review omitted changed request evidence or content change substituted the saved configuration")
			}
			if !reflect.DeepEqual(plan.Request, changed) {
				t.Fatal("captured request did not retain independent supplied evidence")
			}
		})
	}
}

func TestSavedLocalMarkdownCommentSelectedIDAndContractDigestRefuse(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*SavedLocalMarkdownCommentRequest)
	}{
		{"other binding", func(r *SavedLocalMarkdownCommentRequest) { r.BindingID = "another-saved-destination" }},
		{"case substituted binding", func(r *SavedLocalMarkdownCommentRequest) { r.BindingID = strings.ToUpper(r.BindingID) }},
		{"padded binding", func(r *SavedLocalMarkdownCommentRequest) { r.BindingID += " " }},
		{"other valid digest", func(r *SavedLocalMarkdownCommentRequest) { r.ContractDigest = "sha256:" + strings.Repeat("0", 64) }},
		{"empty digest", func(r *SavedLocalMarkdownCommentRequest) { r.ContractDigest = "" }},
		{"uppercase digest", func(r *SavedLocalMarkdownCommentRequest) { r.ContractDigest = strings.ToUpper(r.ContractDigest) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			binding, request := savedCommentFixture615(t)
			test.change(&request)
			if _, err := PrepareSavedLocalMarkdownComment(binding, request); err == nil {
				t.Fatal("selected saved identity or captured contract proof was not enforced")
			}
		})
	}
}

func TestSavedLocalMarkdownCommentRequestHasNoDestinationOverrides(t *testing.T) {
	allowed := map[string]bool{"SchemaVersion": true, "BindingID": true, "ContractDigest": true, "Source": true, "PrivacyMode": true, "Acknowledged": true, "PrivateSyncEnabled": true}
	typeOf := reflect.TypeOf(SavedLocalMarkdownCommentRequest{})
	if typeOf.NumField() != len(allowed) {
		t.Fatal("saved preview request shape acquired an unreviewed override")
	}
	for i := 0; i < typeOf.NumField(); i++ {
		if !allowed[typeOf.Field(i).Name] {
			t.Fatalf("request must not select operation, account, Profile, mapping, credential or direction: %s", typeOf.Field(i).Name)
		}
	}
}

func TestSavedLocalMarkdownCommentIneligibleMetadataRefuses(t *testing.T) {
	tests := []struct {
		name   string
		change func(*CapabilityBinding, *SavedLocalMarkdownCommentRequest)
	}{
		{"future request", func(_ *CapabilityBinding, r *SavedLocalMarkdownCommentRequest) { r.SchemaVersion++ }},
		{"wrong capability", func(b *CapabilityBinding, _ *SavedLocalMarkdownCommentRequest) { b.Capability = "planning" }},
		{"push disabled", func(b *CapabilityBinding, _ *SavedLocalMarkdownCommentRequest) { b.PushEnabled = false }},
		{"pull enabled", func(b *CapabilityBinding, _ *SavedLocalMarkdownCommentRequest) { b.PullEnabled = true }},
		{"credential reference", func(b *CapabilityBinding, _ *SavedLocalMarkdownCommentRequest) {
			b.Credential.Reference = "FIXTURE_ONLY_REFERENCE"
		}},
		{"credential Profile", func(b *CapabilityBinding, _ *SavedLocalMarkdownCommentRequest) {
			b.Credential.Profile = "different-profile"
		}},
		{"stale evidence", func(b *CapabilityBinding, _ *SavedLocalMarkdownCommentRequest) { b.CapabilityRevision += "-stale" }},
		{"zero created", func(b *CapabilityBinding, _ *SavedLocalMarkdownCommentRequest) { b.CreatedAt = time.Time{} }},
		{"zero updated", func(b *CapabilityBinding, _ *SavedLocalMarkdownCommentRequest) { b.UpdatedAt = time.Time{} }},
		{"updated before created", func(b *CapabilityBinding, _ *SavedLocalMarkdownCommentRequest) {
			b.UpdatedAt = b.CreatedAt.Add(-time.Second)
		}},
		{"unencodable timestamp", func(b *CapabilityBinding, _ *SavedLocalMarkdownCommentRequest) {
			b.UpdatedAt = time.Date(10000, 1, 1, 0, 0, 0, 0, time.UTC)
		}},
	}
	for _, field := range []string{"id", "provider", "account", "profile", "project", "container", "direction", "authority", "mapping", "contract_digest"} {
		field := field
		tests = append(tests, struct {
			name   string
			change func(*CapabilityBinding, *SavedLocalMarkdownCommentRequest)
		}{
			"outer mismatch " + field, func(b *CapabilityBinding, _ *SavedLocalMarkdownCommentRequest) {
				switch field {
				case "id":
					b.ID += "-other"
				case "provider":
					b.Provider = "other-provider"
				case "account":
					b.Account += "-other"
				case "profile":
					b.Profile += "-other"
				case "project":
					b.LocalProject += "-other"
				case "container":
					b.RemoteContainer += "/other"
				case "direction":
					b.Direction = string(DirectionBoth)
				case "authority":
					b.Authority = string(AuthorityBidirectional)
				case "mapping":
					b.MappingVersion += "-other"
				case "contract_digest":
					b.ContractDigest = "sha256:" + strings.Repeat("0", 64)
				}
			},
		})
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			binding, request := savedCommentFixture615(t)
			test.change(&binding, &request)
			if test.name == "credential reference" {
				// A valid non-secret reference isolates this workflow's deliberate
				// credential-free eligibility from the generic syntax validator.
				if err := validateCapabilityBinding(binding); err != nil {
					t.Fatalf("credential eligibility control was not generically valid: %v", err)
				}
			}
			if _, err := PrepareSavedLocalMarkdownComment(binding, request); err == nil {
				t.Fatal("ineligible metadata was accepted or omitted from validation")
			}
		})
	}
}

func TestSavedLocalMarkdownCommentContractEligibilityRefuses(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*Binding)
	}{
		{"other provider", func(b *Binding) { b.Connection.Provider = "other-provider" }},
		{"endpoint", func(b *Binding) { b.Connection.Endpoint = "https://fixture.invalid" }},
		{"both directions", func(b *Binding) { b.Direction = DirectionBoth }},
		{"pull only", func(b *Binding) { b.Direction = DirectionPull }},
		{"external authority", func(b *Binding) { b.Authority = AuthorityExternalPrimary }},
		{"bidirectional authority", func(b *Binding) { b.Authority = AuthorityBidirectional }},
		{"stale mapping version", func(b *Binding) { b.Mapping.Version += "-stale" }},
		{"changed mapping same version", func(b *Binding) {
			m := b.Mapping.Kinds[ArtifactComment]
			m.Fields[FieldBody] = "changed-body"
			b.Mapping.Kinds[ArtifactComment] = m
		}},
		{"missing Note mapping", func(b *Binding) { delete(b.Mapping.Kinds, ArtifactNote) }},
		{"relative container", func(b *Binding) { b.RemoteContainer = "relative/destination" }},
		{"unclean container", func(b *Binding) { b.RemoteContainer += "/../other" }},
		{"padded account", func(b *Binding) { b.Connection.Account += " " }},
		{"control Profile", func(b *Binding) { b.Connection.Profile += "\n" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			binding, request := savedCommentFixture615(t)
			savedCommentRewriteContract615(t, &binding, &request, test.change)
			if _, err := PrepareSavedLocalMarkdownComment(binding, request); err == nil {
				t.Fatal("a synchronized but ineligible contract was accepted")
			}
		})
	}
}

func TestSavedLocalMarkdownCommentSourceScopeRefuses(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func(*Source)
	}{
		{"Note", func(s *Source) { s.Kind = ArtifactNote }},
		{"Comment title", func(s *Source) { s.Title = "not a Comment field" }},
		{"reply", func(s *Source) { s.ParentID = "parent-comment" }},
		{"tombstone", func(s *Source) { s.Tombstone = true }},
		{"legacy origin", func(s *Source) { s.Provenance.Origin = OriginLegacy }},
		{"provider origin", func(s *Source) {
			s.Provenance = Provenance{Origin: OriginProvider, Provider: "fixture-provider", Account: "fixture-account", RemoteID: "fixture-remote"}
		}},
		{"wrong project", func(s *Source) { s.Target.ProjectID = "other-project" }},
		{"project case", func(s *Source) { s.Target.ProjectID = strings.ToUpper(s.Target.ProjectID) }},
		{"project padding", func(s *Source) { s.Target.ProjectID += " " }},
		{"invalid target", func(s *Source) { s.Target.Kind = "unknown" }},
		{"empty ID", func(s *Source) { s.ID = "" }},
		{"empty revision", func(s *Source) { s.Revision = "" }},
		{"invalid visibility", func(s *Source) { s.Visibility = "unknown" }},
	} {
		t.Run(test.name, func(t *testing.T) {
			binding, request := savedCommentFixture615(t)
			test.change(&request.Source)
			if _, err := PrepareSavedLocalMarkdownComment(binding, request); err == nil {
				t.Fatal("out-of-scope Source was accepted as a top-level local Comment create")
			}
		})
	}
	// Go identities are exact UTF-8, not canonical Unicode aliases.
	binding, request := savedCommentFixture615(t)
	savedCommentRewriteContract615(t, &binding, &request, func(b *Binding) { b.LocalProjectID = "caf\u00e9" })
	request.Source.Target.ProjectID = "cafe\u0301"
	if _, err := PrepareSavedLocalMarkdownComment(binding, request); err == nil {
		t.Fatal("canonically equivalent project text retargeted an exact saved identity")
	}
}

func TestSavedLocalMarkdownCommentExistingPrivacyPolicyAndIndependentFlags(t *testing.T) {
	binding, request := savedCommentFixture615(t)
	request.Acknowledged = false
	plan, err := PrepareSavedLocalMarkdownComment(binding, request)
	if err != nil {
		t.Fatal(err)
	}
	if plan.Request.Acknowledged || plan.Review.Acknowledged || !plan.Review.Allowed || plan.Review.PrivateSyncEnabled {
		t.Fatal("ordinary policy was replaced, or setup acknowledgement/private permission was inherited")
	}
	request.Source.Visibility = VisibilityPrivate
	private, err := PrepareSavedLocalMarkdownComment(binding, request)
	if err != nil {
		t.Fatal(err)
	}
	if private.Review.Allowed || len(private.Review.Denials) == 0 || private.ApplyAvailable {
		t.Fatal("private-default refusal became an empty-ready or apply-capable preview")
	}
	request.PrivateSyncEnabled = true
	privateEnabled, err := PrepareSavedLocalMarkdownComment(binding, request)
	if err != nil || !privateEnabled.Review.PrivateSyncEnabled || !privateEnabled.Request.PrivateSyncEnabled || !privateEnabled.Review.Allowed {
		t.Fatalf("explicit private flag was not passed to the existing policy: %v", err)
	}
	if privateEnabled.Digest == private.Digest {
		t.Fatal("whole plan proof omitted independent private permission")
	}
	request.Source.Visibility = VisibilityProject
	// All-zero SSN spelling is synthetic and identifies no person. The existing
	// scanner deliberately matches its shape, producing an acknowledgement gate
	// distinct from the unconditional credential block below.
	request.Source.Body = "Synthetic scan-shape control: 000-00-0000."
	request.Acknowledged = false
	ackRequired, err := PrepareSavedLocalMarkdownComment(binding, request)
	if err != nil {
		t.Fatal(err)
	}
	if ackRequired.Review.Allowed || ackRequired.Review.Decision.Decision != privacy.DecisionRequireAck || len(ackRequired.Review.Denials) == 0 {
		t.Fatal("existing acknowledgement-required review was not exposed as blocked")
	}
	request.Acknowledged = true
	acknowledged, err := PrepareSavedLocalMarkdownComment(binding, request)
	if err != nil || !acknowledged.Review.Allowed || acknowledged.Digest == ackRequired.Digest {
		t.Fatalf("explicit request acknowledgement did not independently satisfy the existing review: %v", err)
	}
	request.Source.Visibility = VisibilityProject
	request.Source.Body = "Synthetic credential control: ghp_" + strings.Repeat("x", 36)
	request.Acknowledged = true
	blocked, err := PrepareSavedLocalMarkdownComment(binding, request)
	if err != nil {
		t.Fatal(err)
	}
	if blocked.Review.Allowed || len(blocked.Review.Denials) == 0 || blocked.Review.Audit.FindingCount == 0 || blocked.ApplyAvailable {
		t.Fatal("credential scan control failed to produce a blocked, visible review")
	}
	audit, err := json.Marshal(blocked.Review.Audit)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(audit, []byte("ghp_")) || bytes.Contains(audit, []byte(request.Source.Body)) {
		t.Fatal("content entered the content-free audit")
	}
	for _, mode := range []privacy.Mode{privacy.ModeStandard, privacy.ModeStrict} {
		binding, request := savedCommentFixture615(t)
		request.PrivacyMode = mode
		plan, err := PrepareSavedLocalMarkdownComment(binding, request)
		if err != nil || plan.Review.PrivacyMode != mode || !plan.Review.Allowed {
			t.Fatalf("local ordinary %s policy was not retained: %v", mode, err)
		}
	}
}

func TestSavedLocalMarkdownCommentOwnsContractAndSourceBuffers(t *testing.T) {
	binding, request := savedCommentFixture615(t)
	request.Source.Mentions = []MentionRef{{ID: "mention-fixture", Label: "Fixture", Author: AuthorRef{Kind: AuthorHuman, ID: "fixture-owner", DisplayName: "Fixture"}}}
	request.Source.Attachments = []AttachmentRef{{ID: "attachment-fixture", Name: "fixture.txt", MediaType: "text/plain", Digest: "sha256:" + strings.Repeat("1", 64), SizeBytes: 4}}
	request.Source.Reactions = []ReactionRef{{Key: "+1", Actor: AuthorRef{Kind: AuthorHuman, ID: "fixture-owner"}}}
	plan, err := PrepareSavedLocalMarkdownComment(binding, request)
	if err != nil {
		t.Fatal(err)
	}
	before, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	binding.Contract[0] = 'X'
	request.Source.Mentions[0].Label = "changed"
	request.Source.Mentions[0].Author.DisplayName = "changed"
	request.Source.Attachments[0].Name = "changed"
	request.Source.Reactions[0].Actor.ID = "changed"
	after, err := json.Marshal(plan)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("captured plan aliases caller-owned contract or Source slices: %v", err)
	}
}

func TestSavedLocalMarkdownCommentInvalidUTF8RefusesBeforeJSONNormalization(t *testing.T) {
	bad := string([]byte{0xff})
	for _, test := range []struct {
		name   string
		change func(*CapabilityBinding, *SavedLocalMarkdownCommentRequest)
	}{
		{"request binding", func(_ *CapabilityBinding, r *SavedLocalMarkdownCommentRequest) { r.BindingID += bad }},
		{"request digest", func(_ *CapabilityBinding, r *SavedLocalMarkdownCommentRequest) { r.ContractDigest += bad }},
		{"privacy mode", func(_ *CapabilityBinding, r *SavedLocalMarkdownCommentRequest) { r.PrivacyMode = privacy.Mode(bad) }},
		{"body", func(_ *CapabilityBinding, r *SavedLocalMarkdownCommentRequest) { r.Source.Body += bad }},
		{"source ID", func(_ *CapabilityBinding, r *SavedLocalMarkdownCommentRequest) { r.Source.ID += bad }},
		{"revision", func(_ *CapabilityBinding, r *SavedLocalMarkdownCommentRequest) { r.Source.Revision += bad }},
		{"display path", func(_ *CapabilityBinding, r *SavedLocalMarkdownCommentRequest) { r.Source.Target.DisplayPath = bad }},
		{"target object", func(_ *CapabilityBinding, r *SavedLocalMarkdownCommentRequest) { r.Source.Target.ObjectID += bad }},
		{"local provenance", func(_ *CapabilityBinding, r *SavedLocalMarkdownCommentRequest) { r.Source.Provenance.Account = bad }},
		{"mention label", func(_ *CapabilityBinding, r *SavedLocalMarkdownCommentRequest) {
			r.Source.Mentions = []MentionRef{{ID: "mention", Label: bad, Author: AuthorRef{Kind: AuthorHuman, ID: "owner"}}}
		}},
		{"mention author", func(_ *CapabilityBinding, r *SavedLocalMarkdownCommentRequest) {
			r.Source.Mentions = []MentionRef{{ID: "mention", Author: AuthorRef{Kind: AuthorHuman, ID: "owner", DisplayName: bad}}}
		}},
		{"attachment name", func(_ *CapabilityBinding, r *SavedLocalMarkdownCommentRequest) {
			r.Source.Attachments = []AttachmentRef{{ID: "attachment", Name: bad, Digest: "sha256:" + strings.Repeat("1", 64)}}
		}},
		{"reaction actor", func(_ *CapabilityBinding, r *SavedLocalMarkdownCommentRequest) {
			r.Source.Reactions = []ReactionRef{{Key: "+1", Actor: AuthorRef{Kind: AuthorHuman, ID: "owner", DisplayName: bad}}}
		}},
		{"binding account", func(b *CapabilityBinding, _ *SavedLocalMarkdownCommentRequest) { b.Account += bad }},
		{"binding Profile", func(b *CapabilityBinding, _ *SavedLocalMarkdownCommentRequest) { b.Profile += bad }},
		{"credential Profile", func(b *CapabilityBinding, _ *SavedLocalMarkdownCommentRequest) { b.Credential.Profile += bad }},
		{"contract bytes", func(b *CapabilityBinding, _ *SavedLocalMarkdownCommentRequest) {
			b.Contract = append(b.Contract[:len(b.Contract)-1:len(b.Contract)-1], []byte(",\"invalid\":\"")...)
			b.Contract = append(b.Contract, 0xff, '"', '}')
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			binding, request := savedCommentFixture615(t)
			test.change(&binding, &request)
			if _, err := PrepareSavedLocalMarkdownComment(binding, request); err == nil {
				t.Fatal("invalid UTF-8 was accepted or normalized into successful proof")
			}
		})
	}
}

func TestSavedLocalMarkdownCommentStrictContractRefusesAmbiguousJSON(t *testing.T) {
	for _, test := range []struct {
		name   string
		change func([]byte) []byte
	}{
		{"unknown member", func(raw []byte) []byte {
			return append(append([]byte{}, raw[:len(raw)-1]...), []byte(",\"future_policy\":true}")...)
		}},
		{"duplicate ID", func(raw []byte) []byte {
			return append(append([]byte{}, raw[:len(raw)-1]...), []byte(",\"id\":\"saved-comment-destination\"}")...)
		}},
		{"case alias", func(raw []byte) []byte { return bytes.Replace(raw, []byte("\"id\":"), []byte("\"ID\":"), 1) }},
		{"unpaired high surrogate", func(raw []byte) []byte {
			return bytes.Replace(raw, []byte("stored-folder-account"), []byte(`stored-folder-account\ud800`), 1)
		}},
		{"unpaired low surrogate", func(raw []byte) []byte {
			return bytes.Replace(raw, []byte("stored-folder-account"), []byte(`stored-folder-account\udfff`), 1)
		}},
		{"invalid map key", func(raw []byte) []byte {
			return bytes.Replace(raw, []byte("\"body\":"), []byte{'"', 0xff, '"', ':'}, 1)
		}},
		{"trailing object", func(raw []byte) []byte { return append(append([]byte{}, raw...), []byte(" {}")...) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			binding, request := savedCommentFixture615(t)
			binding.Contract = test.change(binding.Contract)
			binding.ContractDigest = rawDigest(binding.Contract)
			request.ContractDigest = binding.ContractDigest
			if _, err := PrepareSavedLocalMarkdownComment(binding, request); err == nil {
				t.Fatal("ambiguous, unknown or malformed contract JSON was accepted")
			}
		})
	}
}

func TestSavedLocalMarkdownCommentInspectRefusesWithoutStateMutation(t *testing.T) {
	for _, name := range []string{"missing", "corrupt", "future", "old", "duplicate", "case alias", "unknown member", "malformed Unicode", "symlink", "temporary artifact", "nonregular lock", "missing selected binding", "wrong captured digest"} {
		t.Run(name, func(t *testing.T) {
			root, store, _, request := savedCommentStoredFixture615(t)
			raw, err := os.ReadFile(store.Path())
			if err != nil {
				t.Fatal(err)
			}
			write := func(value []byte) {
				t.Helper()
				if err := os.WriteFile(store.Path(), value, 0600); err != nil {
					t.Fatal(err)
				}
			}
			switch name {
			case "missing":
				if err := os.Remove(store.Path()); err != nil {
					t.Fatal(err)
				}
			case "corrupt":
				write([]byte("{incomplete"))
			case "future":
				write(bytes.Replace(raw, []byte(`"schema_version": 6`), []byte(`"schema_version": 7`), 1))
			case "old":
				write(bytes.Replace(raw, []byte(`"schema_version": 6`), []byte(`"schema_version": 5`), 1))
			case "duplicate":
				write(append(append([]byte{}, bytes.TrimSpace(raw)[:len(bytes.TrimSpace(raw))-1]...), []byte(`,"schema_version":6}`)...))
			case "case alias":
				write(bytes.Replace(raw, []byte(`"schema_version"`), []byte(`"SCHEMA_VERSION"`), 1))
			case "unknown member":
				write(append(append([]byte{}, bytes.TrimSpace(raw)[:len(bytes.TrimSpace(raw))-1]...), []byte(`,"future_policy":true}`)...))
			case "malformed Unicode":
				write(bytes.Replace(raw, []byte("stored-folder-account"), []byte(`stored-folder-account\ud800`), 1))
			case "symlink":
				other := filepath.Join(root, "preserved-state.json")
				if err := os.Rename(store.Path(), other); err != nil {
					t.Fatal(err)
				}
				if err := os.Symlink(other, store.Path()); err != nil {
					t.Fatal(err)
				}
			case "temporary artifact":
				if err := os.WriteFile(store.Path()+".tmp", []byte("unconfirmed local state"), 0600); err != nil {
					t.Fatal(err)
				}
			case "nonregular lock":
				if err := os.Remove(store.Path() + ".lck"); err != nil && !os.IsNotExist(err) {
					t.Fatal(err)
				}
				if err := os.Mkdir(store.Path()+".lck", 0700); err != nil {
					t.Fatal(err)
				}
			case "missing selected binding":
				request.BindingID = "missing-destination"
			case "wrong captured digest":
				request.ContractDigest = "sha256:" + strings.Repeat("0", 64)
			}
			// The mutation belongs to fixture setup; only the following call is
			// under the no-migration/quarantine/lock/content-write criterion.
			before := savedCommentTree615(t, root)
			if _, err := InspectSavedLocalMarkdownComment(store, request); err == nil {
				t.Fatal("missing, ambiguous, stale or unsafe state became a ready saved preview")
			}
			savedCommentAssertTree615(t, root, before)
		})
	}
}

func TestSavedLocalMarkdownCommentIncognitoRefusesBeforePersistentLookup(t *testing.T) {
	binding, request := savedCommentFixture615(t)
	request.PrivacyMode = privacy.ModeIncognito
	if _, err := PrepareSavedLocalMarkdownComment(binding, request); err == nil || !strings.Contains(strings.ToLower(err.Error()), "incognito") {
		t.Fatalf("pure preview must expose Incognito refusal: %v", err)
	}
	// A nil store would fail any lookup; the Incognito refusal must occur first.
	if _, err := InspectSavedLocalMarkdownComment(nil, request); err == nil || !strings.Contains(strings.ToLower(err.Error()), "incognito") {
		t.Fatalf("Incognito was not refused before store access: %v", err)
	}
	root := t.TempDir()
	store := NewOperationsStore(filepath.Join(root, "corrupt-state.json"), nil)
	if err := os.WriteFile(store.Path(), []byte("{invalid state which must not be read or quarantined"), 0600); err != nil {
		t.Fatal(err)
	}
	before := savedCommentTree615(t, root)
	if _, err := InspectSavedLocalMarkdownComment(store, request); err == nil || !strings.Contains(strings.ToLower(err.Error()), "incognito") {
		t.Fatalf("persistent parser took precedence over Incognito: %v", err)
	}
	savedCommentAssertTree615(t, root, before)
}
