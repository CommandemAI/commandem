package e2e

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/collabsync"
)

const (
	localDAVParentBody610 = "DAV_LIFECYCLE_PARENT_BODY_610 **parent** λ.\r\n[[parent reference]].\n"
	localDAVReplyBody610  = "DAV_LIFECYCLE_REPLY_BODY_610 **reply** λ.\r\n[[reply reference]].\n\n"
	localDAVEditedBody610 = "DAV_LIFECYCLE_EDITED_BODY_610 **edited** 雪.\nsecond line\r\n\n"
	localDAVDisplay610    = "DAV_LIFECYCLE_DISPLAY_610"
	localDAVMention610    = "DAV_LIFECYCLE_MENTION_610"
	localDAVAttachment610 = "DAV_LIFECYCLE_ATTACHMENT_610.txt"
	localDAVReaction610   = "DAV_LIFECYCLE_REACTION_ACTOR_610"
)

// This test-owned DTO observes the wire format independently of the adapter's
// unexported codec. Body bytes are compared after framing, not searched in JSON.
type localDAVCommentMetadata610 struct {
	SchemaVersion  int                        `json:"schema_version"`
	BindingID      string                     `json:"binding_id"`
	Provider       string                     `json:"provider"`
	Account        string                     `json:"account"`
	RemoteID       string                     `json:"remote_id"`
	Kind           collabsync.ArtifactKind    `json:"artifact_kind"`
	SourceID       string                     `json:"source_id"`
	SourceRevision string                     `json:"source_revision"`
	Target         collabsync.TargetRef       `json:"target"`
	Visibility     collabsync.Visibility      `json:"visibility"`
	Title          string                     `json:"title,omitempty"`
	ParentID       string                     `json:"parent_id,omitempty"`
	Mentions       []collabsync.MentionRef    `json:"mentions,omitempty"`
	Attachments    []collabsync.AttachmentRef `json:"attachments,omitempty"`
	Reactions      []collabsync.ReactionRef   `json:"reactions,omitempty"`
	Resolved       bool                       `json:"resolved,omitempty"`
	Tombstone      bool                       `json:"tombstone,omitempty"`
}

type localDAVCommentAcceptance610 struct {
	RequestDigest string                          `json:"request_digest"`
	Result        collabsync.CapabilityPushResult `json:"result"`
}

type localDAVCommentEnvelope610 struct {
	SchemaVersion int                                     `json:"schema_version"`
	Metadata      localDAVCommentMetadata610              `json:"metadata"`
	Deliveries    map[string]localDAVCommentAcceptance610 `json:"deliveries"`
}

type localDAVCommentExpectation610 struct {
	Metadata  localDAVCommentMetadata610
	Body      string
	Revisions []string
}

func localDAVCommentObserve610(raw []byte, want localDAVCommentExpectation610) error {
	if !bytes.HasPrefix(raw, []byte("---\n")) {
		return errors.New("remote Comment opening framing differs")
	}
	frontmatter, body, framed := bytes.Cut(raw[len("---\n"):], []byte("\n---\n"))
	if !framed {
		return errors.New("remote Comment closing framing differs")
	}
	var envelope localDAVCommentEnvelope610
	decoder := json.NewDecoder(bytes.NewReader(frontmatter))
	decoder.DisallowUnknownFields()
	if decoder.Decode(&envelope) != nil || decoder.Decode(new(any)) != io.EOF || envelope.SchemaVersion != 1 {
		return errors.New("remote Comment metadata envelope differs")
	}
	if !reflect.DeepEqual(envelope.Metadata, want.Metadata) {
		return errors.New("remote Comment metadata differs from the independent expectation")
	}
	if !bytes.Equal(body, []byte(want.Body)) {
		return errors.New("remote Comment body bytes differ from the independent expectation")
	}
	if len(envelope.Deliveries) != len(want.Revisions) {
		return errors.New("remote Comment acceptance count differs")
	}
	revisions := make(map[string]int, len(envelope.Deliveries))
	for key, accepted := range envelope.Deliveries {
		keyBytes, keyErr := hex.DecodeString(key)
		digestBytes, digestErr := hex.DecodeString(strings.TrimPrefix(accepted.RequestDigest, "sha256:"))
		if keyErr != nil || len(keyBytes) != sha256.Size || digestErr != nil || len(digestBytes) != sha256.Size || !strings.HasPrefix(accepted.RequestDigest, "sha256:") || accepted.Result.RemoteID != want.Metadata.RemoteID || accepted.Result.NextCursor != "" {
			return errors.New("remote Comment acceptance identity differs")
		}
		revisions[accepted.Result.RemoteRevision]++
	}
	for _, revision := range want.Revisions {
		if revisions[revision] != 1 {
			return errors.New("remote Comment lost an exact accepted revision")
		}
	}
	return nil
}

func localDAVCommentWire610(t *testing.T, envelope localDAVCommentEnvelope610, body string) []byte {
	t.Helper()
	raw := append([]byte("---\n"), localAdapterJSON610(t, envelope)...)
	raw = append(raw, []byte("\n---\n")...)
	return append(raw, []byte(body)...)
}

func localDAVCommentInboxIdentities610(events []collabsync.CapabilityInboxEvent, parentID, childID string) error {
	if parentID == "" || childID == "" || parentID == childID || len(events) != 2 {
		return errors.New("current Comment inbox lacks two distinct expected identities")
	}
	parentCount, childCount := 0, 0
	for _, event := range events {
		switch event.RemoteID {
		case parentID:
			parentCount++
		case childID:
			childCount++
		default:
			return errors.New("current Comment inbox contains a foreign identity")
		}
	}
	if parentCount != 1 || childCount != 1 {
		return errors.New("current Comment inbox duplicates or omits an expected identity")
	}
	return nil
}

func TestLocalWebDAVCommentCLIObserverOpposites(t *testing.T) {
	t.Parallel()
	metadata := localDAVCommentMetadata610{
		SchemaVersion: 1, BindingID: "observer-binding", Provider: collabsync.WebDAVManagedFilesProvider, Account: "observer-account", RemoteID: "observer-child",
		Kind: collabsync.ArtifactComment, SourceID: "observer-source", SourceRevision: "observer-r1",
		Target:     collabsync.TargetRef{Kind: collabsync.TargetProject, ProjectID: "observer-project", ObjectID: "observer-project", DisplayPath: localDAVDisplay610},
		Visibility: collabsync.VisibilityProject, ParentID: "observer-parent",
		Mentions:    []collabsync.MentionRef{{ID: "mention-ref", Label: localDAVMention610, Author: collabsync.AuthorRef{Kind: collabsync.AuthorHuman, ID: "fixture-member"}}},
		Attachments: []collabsync.AttachmentRef{{ID: "attachment-ref", Name: localDAVAttachment610, Digest: "sha256:reference"}},
		Reactions:   []collabsync.ReactionRef{{Key: "+1", Actor: collabsync.AuthorRef{Kind: collabsync.AuthorHuman, ID: localDAVReaction610}}}, Resolved: true,
	}
	revision := "wdrev-" + strings.Repeat("1", 64)
	envelope := localDAVCommentEnvelope610{SchemaVersion: 1, Metadata: metadata, Deliveries: map[string]localDAVCommentAcceptance610{
		strings.Repeat("2", 64): {RequestDigest: "sha256:" + strings.Repeat("3", 64), Result: collabsync.CapabilityPushResult{RemoteID: metadata.RemoteID, RemoteRevision: revision}},
	}}
	live := localDAVCommentExpectation610{Metadata: metadata, Body: localDAVEditedBody610, Revisions: []string{revision}}
	tombstone := metadata
	tombstone.Tombstone = true
	tombstone.Title, tombstone.ParentID, tombstone.Target.DisplayPath = "", "", ""
	tombstone.Mentions, tombstone.Attachments, tombstone.Reactions = nil, nil, nil
	tombstone.Resolved = false
	deleted := localDAVCommentExpectation610{Metadata: tombstone, Revisions: []string{revision}}

	for _, fixture := range []struct {
		name string
		want localDAVCommentExpectation610
	}{{"healthy_current_comment", live}, {"healthy_scrubbed_tombstone", deleted}} {
		t.Run(fixture.name, func(t *testing.T) {
			candidate := envelope
			candidate.Metadata = fixture.want.Metadata
			if err := localDAVCommentObserve610(localDAVCommentWire610(t, candidate, fixture.want.Body), fixture.want); err != nil {
				t.Fatal("healthy independent wire observer control failed", err)
			}
		})
	}
	for _, control := range []struct {
		name    string
		deleted bool
		change  func(*localDAVCommentEnvelope610, *string)
	}{
		{"body_only", false, func(_ *localDAVCommentEnvelope610, body *string) { *body += "unreviewed body-only bytes\r\n" }},
		{"parent_identity", false, func(e *localDAVCommentEnvelope610, _ *string) { e.Metadata.ParentID = "different-parent" }},
		{"reaction", false, func(e *localDAVCommentEnvelope610, _ *string) { e.Metadata.Reactions = nil }},
		{"resolution", false, func(e *localDAVCommentEnvelope610, _ *string) { e.Metadata.Resolved = false }},
		{"source_revision", false, func(e *localDAVCommentEnvelope610, _ *string) { e.Metadata.SourceRevision = "different-revision" }},
		{"tombstone_body", true, func(_ *localDAVCommentEnvelope610, body *string) { *body = localDAVEditedBody610 }},
		{"tombstone_title", true, func(e *localDAVCommentEnvelope610, _ *string) { e.Metadata.Title = "retained-title" }},
		{"tombstone_display_path", true, func(e *localDAVCommentEnvelope610, _ *string) { e.Metadata.Target.DisplayPath = localDAVDisplay610 }},
		{"tombstone_parent", true, func(e *localDAVCommentEnvelope610, _ *string) { e.Metadata.ParentID = metadata.ParentID }},
		{"tombstone_mentions", true, func(e *localDAVCommentEnvelope610, _ *string) { e.Metadata.Mentions = metadata.Mentions }},
		{"tombstone_attachments", true, func(e *localDAVCommentEnvelope610, _ *string) { e.Metadata.Attachments = metadata.Attachments }},
		{"tombstone_reactions", true, func(e *localDAVCommentEnvelope610, _ *string) { e.Metadata.Reactions = metadata.Reactions }},
		{"tombstone_resolution", true, func(e *localDAVCommentEnvelope610, _ *string) { e.Metadata.Resolved = true }},
	} {
		t.Run(control.name, func(t *testing.T) {
			want := live
			if control.deleted {
				want = deleted
			}
			candidate := envelope
			candidate.Metadata = want.Metadata
			body := want.Body
			healthy := localDAVCommentWire610(t, candidate, body)
			control.change(&candidate, &body)
			changed := localDAVCommentWire610(t, candidate, body)
			delivered := !bytes.Equal(healthy, changed)
			t.Logf("observer_control_delivered=%t healthy_sha256=%x changed_sha256=%x", delivered, sha256.Sum256(healthy), sha256.Sum256(changed))
			if !delivered {
				t.Fatal("negative observer control did not deliver changed wire bytes")
			}
			if localDAVCommentObserve610(changed, want) == nil {
				t.Fatal("independent wire observer accepted its named negative control")
			}
		})
	}
	for _, control := range []struct {
		name       string
		identities []string
		allowed    bool
	}{
		{"inbox_identity_healthy", []string{"identity-parent", "identity-child"}, true},
		{"inbox_identity_duplicate_parent", []string{"identity-parent", "identity-parent"}, false},
		{"inbox_identity_duplicate_child", []string{"identity-child", "identity-child"}, false},
		{"inbox_identity_foreign", []string{"identity-parent", "identity-foreign"}, false},
	} {
		t.Run(control.name, func(t *testing.T) {
			events := make([]collabsync.CapabilityInboxEvent, len(control.identities))
			for i, identity := range control.identities {
				events[i].RemoteID = identity
			}
			deliveredIdentities := make([]string, len(events))
			parentCount, childCount, foreignCount := 0, 0, 0
			for i, event := range events {
				deliveredIdentities[i] = event.RemoteID
				switch event.RemoteID {
				case "identity-parent":
					parentCount++
				case "identity-child":
					childCount++
				default:
					foreignCount++
				}
			}
			delivered := reflect.DeepEqual(deliveredIdentities, control.identities)
			t.Logf("inbox_identity_control_delivered=%t parent_count=%d child_count=%d foreign_count=%d total=%d identities_sha256=%x", delivered, parentCount, childCount, foreignCount, len(events), sha256.Sum256(localAdapterJSON610(t, deliveredIdentities)))
			if !delivered {
				t.Fatal("identity-set control did not deliver its declared identities")
			}
			if allowed := localDAVCommentInboxIdentities610(events, "identity-parent", "identity-child") == nil; allowed != control.allowed {
				t.Fatal("current inbox identity-set observer misgraded its differing control")
			}
		})
	}
}

func localDAVCommentExpected610(f *localDAVDelivery610, source collabsync.Source, remoteID string, deleted bool, revisions []string) localDAVCommentExpectation610 {
	metadata := localDAVCommentMetadata610{
		SchemaVersion: 1, BindingID: f.request.BindingID, Provider: collabsync.WebDAVManagedFilesProvider, Account: f.request.Account, RemoteID: remoteID,
		Kind: source.Kind, SourceID: source.ID, SourceRevision: source.Revision, Target: source.Target, Visibility: source.Visibility,
		ParentID: source.ParentID, Mentions: source.Mentions, Attachments: source.Attachments, Reactions: source.Reactions, Resolved: source.Resolved,
	}
	body := source.Body
	if deleted {
		metadata.Tombstone = true
		metadata.Title, metadata.ParentID, metadata.Target.DisplayPath = "", "", ""
		metadata.Mentions, metadata.Attachments, metadata.Reactions = nil, nil, nil
		metadata.Resolved, body = false, ""
	}
	return localDAVCommentExpectation610{Metadata: metadata, Body: body, Revisions: revisions}
}

func localDAVCommentRemote610(t *testing.T, f *localDAVDelivery610, remoteID string) localDAVFile610 {
	t.Helper()
	f.mu.Lock()
	defer f.mu.Unlock()
	file, found := f.files[remoteID+".md"]
	if !found || file.etag == "" || len(file.raw) == 0 {
		t.Fatal("actual HTTPS fixture has no exact requested remote Comment")
	}
	file.raw = bytes.Clone(file.raw)
	return file
}

func localDAVCommentContentFree610(t *testing.T, raw string) {
	t.Helper()
	for _, canary := range []string{"DAV_LIFECYCLE_PARENT_BODY_610", "DAV_LIFECYCLE_REPLY_BODY_610", "DAV_LIFECYCLE_EDITED_BODY_610", localDAVDisplay610, localDAVMention610, localDAVAttachment610, localDAVReaction610, webDAVCredentialCanary610, "fixture-user"} {
		if strings.Contains(raw, canary) {
			t.Fatal("normal lifecycle result or receipt exposed a source or resolved credential canary")
		}
	}
}

func localDAVCommentState610(t *testing.T, f *localDAVDelivery610) collabsync.OperationsState {
	t.Helper()
	state, _, err := collabsync.InspectOperationsState(collabsync.NewOperationsStore(filepath.Join(f.support, "collaboration-operations.json"), nil))
	if err != nil {
		t.Fatal("could not inspect the actual retained lifecycle state", err)
	}
	return state
}

func localDAVCommentKnownStateLock610(relative string) bool {
	if filepath.ToSlash(relative) == "collaboration-operations.json.lck" {
		return true
	}
	parts := strings.Split(filepath.ToSlash(relative), "/")
	if len(parts) != 3 || parts[0] != "webdav-delivery" || parts[2] != "webdav-revisions.json.lck" {
		return false
	}
	scope, err := hex.DecodeString(parts[1])
	return err == nil && len(scope) == sha256.Size && hex.EncodeToString(scope) == parts[1]
}

func localDAVCommentPrivateState610(entries map[string]collaborationFileModesEntry) error {
	for relative, entry := range entries {
		if localDAVCommentKnownStateLock610(relative) {
			if !entry.Mode.IsRegular() || entry.Content != "" || entry.Mode.Perm() != 0600 && entry.Mode.Perm() != 0644 {
				return errors.New("named advisory lock is not an empty regular mode-0600 or mode-0644 file")
			}
			paired, present := entries[strings.TrimSuffix(relative, ".lck")]
			if !present || !paired.Mode.IsRegular() || paired.Mode.Perm() != 0600 {
				return errors.New("named advisory lock lacks its corresponding private regular content-state file")
			}
			continue
		}
		if entry.Mode.IsRegular() && entry.Mode.Perm() != 0600 {
			return errors.New("regular state outside the exact advisory-lock classes is not mode 0600")
		}
	}
	return nil
}

func TestLocalWebDAVCommentCLIStateModesOpposites(t *testing.T) {
	t.Parallel()
	scoped := filepath.Join("webdav-delivery", strings.Repeat("a", 64), "webdav-revisions.json")
	healthy := map[string]collaborationFileModesEntry{
		"collaboration-operations.json":                   {Mode: 0600, Content: "synthetic private operations"},
		"collaboration-operations.json.lck":               {Mode: 0644},
		filepath.Join(filepath.Dir(scoped), "scope.json"): {Mode: 0600, Content: "synthetic private scope"},
		scoped:          {Mode: 0600, Content: "synthetic private revisions"},
		scoped + ".lck": {Mode: 0644},
	}
	for _, control := range []struct {
		name    string
		allowed bool
		change  func(map[string]collaborationFileModesEntry)
	}{
		{"healthy_private_content_and_named_empty_locks", true, func(map[string]collaborationFileModesEntry) {}},
		{"unknown_0644_scoped_lock", false, func(entries map[string]collaborationFileModesEntry) {
			unknown := filepath.Join("webdav-delivery", "not-a-64hex-scope", "webdav-revisions.json")
			entries[unknown] = collaborationFileModesEntry{Mode: 0600, Content: "synthetic private foreign pair"}
			entries[unknown+".lck"] = collaborationFileModesEntry{Mode: 0644}
		}},
		{"nonempty_operations_lock", false, func(entries map[string]collaborationFileModesEntry) {
			entries["collaboration-operations.json.lck"] = collaborationFileModesEntry{Mode: 0644, Content: "unexpected lock content"}
		}},
		{"nonempty_scoped_lock", false, func(entries map[string]collaborationFileModesEntry) {
			entries[scoped+".lck"] = collaborationFileModesEntry{Mode: 0644, Content: "unexpected lock content"}
		}},
		{"missing_private_pair", false, func(entries map[string]collaborationFileModesEntry) {
			delete(entries, "collaboration-operations.json")
		}},
	} {
		t.Run(control.name, func(t *testing.T) {
			candidate := make(map[string]collaborationFileModesEntry, len(healthy))
			for relative, entry := range healthy {
				candidate[relative] = entry
			}
			control.change(candidate)
			delivered := reflect.DeepEqual(healthy, candidate) == control.allowed
			t.Logf("state_mode_control_delivered=%t healthy_sha256=%x candidate_sha256=%x expected_allowed=%t", delivered, sha256.Sum256(localAdapterJSON610(t, healthy)), sha256.Sum256(localAdapterJSON610(t, candidate)), control.allowed)
			if !delivered {
				t.Fatal("state-mode control did not deliver its declared healthy or changed snapshot")
			}
			if allowed := localDAVCommentPrivateState610(candidate) == nil; allowed != control.allowed {
				t.Fatal("private-state guard misgraded its delivered control")
			}
		})
	}
}

func TestLocalWebDAVCommentCLILifecycle(t *testing.T) {
	t.Parallel()
	f := newLocalDAVDelivery610(t)
	parent := f.request.Source
	parent.ID, parent.Revision, parent.Body = "dav-lifecycle-parent", "parent-r1", localDAVParentBody610
	parent.Attachments = nil
	child := parent
	child.ID, child.Revision, child.Body, child.ParentID = "dav-lifecycle-child", "child-r1", localDAVReplyBody610, parent.ID
	child.Target.DisplayPath = localDAVDisplay610
	child.Mentions = []collabsync.MentionRef{{ID: "mention-ref", Label: localDAVMention610, Author: collabsync.AuthorRef{Kind: collabsync.AuthorHuman, ID: "fixture-member"}}}
	child.Attachments = []collabsync.AttachmentRef{{ID: "attachment-ref", Name: localDAVAttachment610, Digest: "sha256:reference"}}
	f.request.Source, f.request.Operation = child, collabsync.OperationReply

	if !t.Run("reply_without_parent_before_transport", func(t *testing.T) {
		invalid := f.request
		invalid.Source.ParentID = ""
		before := collaborationFileModesTree(t, f.c.home)
		out, stderr, code := f.run(t, localDAVCredential610(), localAdapterJSON610(t, invalid), "sync", "collaboration", "--preview-webdav-delivery", "-", "--json")
		requests, mutations := f.counts()
		t.Logf("reply_without_parent_exit=%d http_requests=%d puts=%d tree_unchanged=%t", code, requests, mutations, reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)))
		localDAVCommentContentFree610(t, stderr)
		if code != 1 || out != "" || stderr != "commandem: WebDAV delivery preview failed destination, source or privacy validation; no delivery attempted\n" {
			t.Fatal("actual CLI did not refuse the missing required reply parent before transport")
		}
		if requests != 0 || mutations != 0 || !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) {
			t.Fatal("missing-parent preview contacted HTTP or changed persistent fixture state")
		}
	}) {
		t.FailNow()
	}

	var plans []collabsync.WebDAVDeliveryPlan
	var results []collabsync.WebDAVDeliveryResult
	var childRevisions []string
	var parentFile localDAVFile610
	var childFile localDAVFile610
	for _, operation := range []collabsync.Operation{collabsync.OperationCreate, collabsync.OperationReply, collabsync.OperationEdit, collabsync.OperationReact, collabsync.OperationResolve, collabsync.OperationDelete} {
		if !t.Run(string(operation), func(t *testing.T) {
			f.request.Source, f.request.Operation = child, operation
			switch operation {
			case collabsync.OperationCreate:
				f.request.Source = parent
			case collabsync.OperationEdit:
				child.Revision, child.Body = "child-r2", localDAVEditedBody610
			case collabsync.OperationReact:
				child.Revision = "child-r3"
				child.Reactions = []collabsync.ReactionRef{{Key: "+1", Actor: collabsync.AuthorRef{Kind: collabsync.AuthorHuman, ID: localDAVReaction610}}}
			case collabsync.OperationResolve:
				child.Revision, child.Resolved = "child-r4", true
			case collabsync.OperationDelete:
				child.Revision = "child-r5"
			}
			if operation != collabsync.OperationCreate {
				f.request.Source = child
			}
			beforePreview := collaborationFileModesTree(t, f.c.home)
			requestsBefore, mutationsBefore := f.counts()
			plan := f.preview(t)
			if requests, mutations := f.counts(); requests != requestsBefore || mutations != mutationsBefore || !reflect.DeepEqual(beforePreview, collaborationFileModesTree(t, f.c.home)) {
				t.Fatal("lifecycle preview contacted HTTP or changed persistent fixture state")
			}
			if plan.Request.Operation != operation || plan.Preview.Operation != operation || plan.Preview.SourceID != f.request.Source.ID || plan.Preview.SourceRevision != f.request.Source.Revision || !reflect.DeepEqual(plan.Request.Source, f.request.Source) {
				t.Fatal("actual CLI preview lost the selected exact lifecycle operation or source")
			}
			for _, earlier := range plans {
				if plan.Digest == earlier.Digest || plan.Preview.Digest == earlier.Preview.Digest {
					t.Fatal("distinct lifecycle revisions reused a review or preview digest")
				}
			}
			raw := localAdapterJSON610(t, plan)
			out, stderr, code := f.run(t, localDAVCredential610(), raw, "sync", "collaboration", "--apply-webdav-delivery", "-", "--approve-digest", plan.Digest, "--json")
			requestsAfter, mutationsAfter := f.counts()
			t.Logf("lifecycle_apply_exit=%d http_request_delta=%d put_delta=%d", code, requestsAfter-requestsBefore, mutationsAfter-mutationsBefore)
			localDAVCommentContentFree610(t, out)
			localDAVCommentContentFree610(t, stderr)
			var result collabsync.WebDAVDeliveryResult
			if code != 0 || stderr != "" || json.Unmarshal(localAdapterEnvelope610(t, out, "apply", "webdav_delivery"), &result) != nil || result.SchemaVersion != 1 || !result.Created || result.State != collabsync.DeliveryDone || result.BindingID != f.request.BindingID || result.ReviewDigest != plan.Digest || result.OperationID == "" || result.RemoteID == "" || result.RemoteRevision == "" {
				t.Fatal("actual CLI did not complete this exact approved lifecycle operation")
			}
			for _, earlier := range results {
				if result.OperationID == earlier.OperationID || result.RemoteRevision == earlier.RemoteRevision {
					t.Fatal("distinct lifecycle operations reused a delivery identity or revision")
				}
			}
			if requestsAfter != requestsBefore+2 || mutationsAfter != mutationsBefore+1 {
				t.Fatal("approved lifecycle operation did not deliver exactly one actual HTTPS PUT")
			}
			file := localDAVCommentRemote610(t, f, result.RemoteID)
			f.mu.Lock()
			ifNone, ifMatch, files := f.lastIfNone, f.lastIfMatch, len(f.files)
			f.mu.Unlock()
			if operation == collabsync.OperationCreate || operation == collabsync.OperationReply {
				if ifNone != "*" || ifMatch != "" || files != mutationsAfter {
					t.Fatal("Comment creation omitted its actual conditional create or distinct file")
				}
			} else if ifNone != "" || ifMatch != childFile.etag || files != 2 || file.etag == childFile.etag {
				t.Fatal("Comment update did not deliver its immediately preceding strong ETag")
			}
			if operation == collabsync.OperationCreate {
				parentFile = file
				if err := localDAVCommentObserve610(file.raw, localDAVCommentExpected610(f, parent, result.RemoteID, false, []string{result.RemoteRevision})); err != nil {
					t.Fatal("independent parent setup observation failed", err)
				}
			} else {
				if result.RemoteID == results[0].RemoteID || len(results) > 1 && result.RemoteID != results[1].RemoteID {
					t.Fatal("child lifecycle lost its distinct stable remote identity")
				}
				childRevisions = append(childRevisions, result.RemoteRevision)
				if err := localDAVCommentObserve610(file.raw, localDAVCommentExpected610(f, child, result.RemoteID, operation == collabsync.OperationDelete, childRevisions)); err != nil {
					t.Fatal("independent current child lifecycle observation failed", err)
				}
				if !reflect.DeepEqual(parentFile, localDAVCommentRemote610(t, f, results[0].RemoteID)) {
					t.Fatal("child lifecycle changed the parent's exact remote bytes or ETag")
				}
				childFile = file
			}
			plans, results = append(plans, plan), append(results, result)
			beforeReplay := collaborationFileModesTree(t, f.c.home)
			out, stderr, code = f.run(t, "unusable-credential-json", raw, "sync", "collaboration", "--apply-webdav-delivery", "-", "--approve-digest", plan.Digest, "--json")
			requestsReplay, mutationsReplay := f.counts()
			unchanged := reflect.DeepEqual(beforeReplay, collaborationFileModesTree(t, f.c.home))
			t.Logf("lifecycle_replay_exit=%d http_request_delta=%d put_delta=%d tree_unchanged=%t", code, requestsReplay-requestsAfter, mutationsReplay-mutationsAfter, unchanged)
			localDAVCommentContentFree610(t, out)
			localDAVCommentContentFree610(t, stderr)
			var replay collabsync.WebDAVDeliveryResult
			if code != 0 || stderr != "" || json.Unmarshal(localAdapterEnvelope610(t, out, "apply", "webdav_delivery"), &replay) != nil {
				t.Fatal("completed lifecycle replay required usable credentials or failed")
			}
			result.Created = false
			if replay != result || requestsReplay != requestsAfter || mutationsReplay != mutationsAfter || !unchanged {
				t.Fatal("completed lifecycle replay changed exact delivery identity, HTTPS or saved bytes")
			}
		}) {
			t.FailNow()
		}
	}

	state := localDAVCommentState610(t, f)
	if len(state.CapabilityBindings) != 1 || len(state.CapabilityReviews) != 6 || len(state.CapabilityOutbox) != 6 || len(state.CapabilityReceipts) != 6 || len(state.CapabilityInbox) != 0 {
		t.Fatal("lifecycle did not retain exactly six logical deliveries before observation")
	}
	for i, result := range results {
		matches, receipts := 0, 0
		for _, op := range state.CapabilityOutbox {
			if op.ID != result.OperationID {
				continue
			}
			matches++
			var payload struct {
				collabsync.Preview
				WebDAVBindingDigest string `json:"webdav_binding_digest"`
			}
			if op.Capability != collabsync.CollaborationCapability || op.BindingID != result.BindingID || op.State != collabsync.DeliveryDone || op.Attempts != 1 || op.ReviewDigest != plans[i].Digest || op.PreviewDigest != plans[i].Preview.Digest || op.Result == nil || op.Result.RemoteID != result.RemoteID || op.Result.RemoteRevision != result.RemoteRevision || json.Unmarshal(op.Payload, &payload) != nil || !reflect.DeepEqual(payload.Preview, plans[i].Preview) || payload.WebDAVBindingDigest == "" {
				t.Fatal("durable lifecycle outbox lost its exact reviewed portable payload or completion")
			}
		}
		for _, receipt := range state.CapabilityReceipts {
			if receipt.OperationID == result.OperationID {
				receipts++
				if receipt.Status != string(collabsync.DeliveryDone) || receipt.ReviewDigest != plans[i].Digest || receipt.PreviewDigest != plans[i].Preview.Digest || receipt.RemoteID != result.RemoteID || receipt.RemoteRevision != result.RemoteRevision || receipt.FailureCode != "" {
					t.Fatal("lifecycle receipt disagrees with its exact delivered operation")
				}
			}
			localDAVCommentContentFree610(t, string(localAdapterJSON610(t, receipt)))
		}
		if matches != 1 || receipts != 1 {
			t.Fatal("lifecycle operation lacks one exact outbox and successful receipt")
		}
	}
	// Approved historical payloads retain their precise body writes. Delete
	// scrubs current remote/inbox content, not the purpose-bound old outbox.
	for _, index := range []int{1, 2} {
		found := false
		for _, op := range state.CapabilityOutbox {
			if op.ID == results[index].OperationID {
				var payload collabsync.Preview
				if json.Unmarshal(op.Payload, &payload) != nil {
					t.Fatal("retained lifecycle payload cannot be inspected")
				}
				for _, write := range payload.Writes {
					found = found || write.LocalField == collabsync.FieldBody && write.Value == plans[index].Request.Source.Body
				}
			}
		}
		if !found {
			t.Fatal("Delete silently scrubbed the originally approved historical outbox body")
		}
	}
	for _, canary := range []string{"DAV_LIFECYCLE_REPLY_BODY_610", "DAV_LIFECYCLE_EDITED_BODY_610", localDAVDisplay610, localDAVMention610, localDAVAttachment610, localDAVReaction610, parent.ID} {
		if bytes.Contains(childFile.raw, []byte(canary)) {
			t.Fatal("current remote tombstone retained content or parent identity")
		}
	}

	for _, count := range []int{2, 0} {
		out, stderr, code := f.run(t, localDAVCredential610(), nil, "sync", "collaboration", "--pull-webdav-binding", f.request.BindingID, "--json")
		localDAVCommentContentFree610(t, out)
		localDAVCommentContentFree610(t, stderr)
		var pull struct {
			BindingID  string `json:"binding_id"`
			EventCount int    `json:"event_count"`
		}
		if code != 0 || stderr != "" || json.Unmarshal(localAdapterEnvelope610(t, out, "apply", "webdav_pull"), &pull) != nil || pull.BindingID != f.request.BindingID || pull.EventCount != count {
			t.Fatal("saved current-file Pull lost lifecycle tombstone observation or deduplication")
		}
	}
	state = localDAVCommentState610(t, f)
	if len(state.CapabilityInbox) != 2 || len(state.CapabilityOutbox) != 6 || len(state.CapabilityReceipts) != 6 {
		t.Fatal("saved Pull imported native content or changed exact lifecycle delivery count")
	}
	if err := localDAVCommentInboxIdentities610(state.CapabilityInbox, results[0].RemoteID, results[5].RemoteID); err != nil {
		t.Fatal("saved current-file inbox lost the exact parent/child identity set", err)
	}
	for _, event := range state.CapabilityInbox {
		var change collabsync.RemoteChange
		if event.State != collabsync.InboxPending || event.BindingID != f.request.BindingID || json.Unmarshal(event.Payload, &change) != nil || change.EventID != event.EventID || change.RemoteID != event.RemoteID || change.RemoteRevision != event.RemoteRevision {
			t.Fatal("saved current-file observation lost its exact pending event envelope")
		}
		want, result := parent, results[0]
		if event.RemoteID == results[5].RemoteID {
			want, result = child, results[5]
			want.Tombstone = true
			want.Title, want.Body, want.ParentID, want.Target.DisplayPath = "", "", "", ""
			want.Mentions, want.Attachments, want.Reactions = nil, nil, nil
			want.Resolved = false
			if event.Deletion == nil || event.Deletion.ObjectKind != collabsync.ArtifactComment.String() || event.Deletion.ObjectID != child.ID || event.Deletion.Revision != result.RemoteRevision {
				t.Fatal("child current-file observation lacks exact scrubbed deletion evidence")
			}
		} else if event.RemoteID != result.RemoteID || event.Deletion != nil {
			t.Fatal("saved Pull returned an unrelated or falsely deleted parent")
		}
		want.Revision = result.RemoteRevision
		want.Provenance = collabsync.Provenance{Origin: collabsync.OriginProvider, Provider: collabsync.WebDAVManagedFilesProvider, Account: f.request.Account, RemoteID: result.RemoteID}
		if event.RemoteRevision != result.RemoteRevision || !reflect.DeepEqual(change.Source, want) {
			t.Fatal("saved current-file source differs from the exact remote parent or scrubbed child")
		}
	}

	if !t.Run("react_to_tombstone_after_transport", func(t *testing.T) {
		f.request.Source, f.request.Operation = child, collabsync.OperationReact
		f.request.Source.Revision = "child-r6-after-delete"
		beforePreview := collaborationFileModesTree(t, f.c.home)
		requestsBefore, mutationsBefore := f.counts()
		plan := f.preview(t)
		if requests, mutations := f.counts(); requests != requestsBefore || mutations != mutationsBefore || !reflect.DeepEqual(beforePreview, collaborationFileModesTree(t, f.c.home)) {
			t.Fatal("post-delete React preview contacted HTTP or changed state")
		}
		out, stderr, code := f.run(t, localDAVCredential610(), localAdapterJSON610(t, plan), "sync", "collaboration", "--apply-webdav-delivery", "-", "--approve-digest", plan.Digest, "--json")
		requestsAfter, mutationsAfter := f.counts()
		t.Logf("react_to_tombstone_exit=%d http_request_delta=%d put_delta=%d", code, requestsAfter-requestsBefore, mutationsAfter-mutationsBefore)
		localDAVCommentContentFree610(t, stderr)
		if code != 1 || out != "" || stderr != "commandem: WebDAV delivery refused or could not complete; inspect the saved delivery state before retrying\n" || requestsAfter != requestsBefore+1 || mutationsAfter != mutationsBefore || !reflect.DeepEqual(childFile, localDAVCommentRemote610(t, f, results[5].RemoteID)) || !reflect.DeepEqual(parentFile, localDAVCommentRemote610(t, f, results[0].RemoteID)) {
			t.Fatal("actual tombstone React did not reach and preserve the refused remote state")
		}
		failedState := localDAVCommentState610(t, f)
		if len(failedState.CapabilityOutbox) != 7 || len(failedState.CapabilityReviews) != 7 || len(failedState.CapabilityReceipts) != 7 || len(failedState.CapabilityInbox) != 2 {
			t.Fatal("post-delete refusal lost the exact attempted operation or prior observations")
		}
		failedID, failures := "", 0
		for _, op := range failedState.CapabilityOutbox {
			if op.ReviewDigest == plan.Digest && op.PreviewDigest == plan.Preview.Digest {
				failures++
				failedID = op.ID
				if op.State != collabsync.DeliveryFailed || op.Attempts != 1 || op.LastFailureCode != "webdav_missing_remote" || op.Result != nil {
					t.Fatal("post-delete attempted delivery falsely completed or lost its named refusal")
				}
			}
		}
		if failures != 1 {
			t.Fatal("post-delete React lacks one retained exact failed outbox operation")
		}
		receipts := 0
		for _, receipt := range failedState.CapabilityReceipts {
			localDAVCommentContentFree610(t, string(localAdapterJSON610(t, receipt)))
			if receipt.OperationID == failedID {
				receipts++
				if receipt.Status != string(collabsync.DeliveryFailed) || receipt.ReviewDigest != plan.Digest || receipt.FailureCode != "webdav_missing_remote" || receipt.RemoteID != "" || receipt.RemoteRevision != "" {
					t.Fatal("post-delete refusal emitted a false successful delivery receipt")
				}
			}
		}
		if receipts != 1 {
			t.Fatal("post-delete refusal lacks one exact failed receipt")
		}
	}) {
		t.FailNow()
	}
	savedTree := collaborationFileModesTree(t, f.support)
	regularPaths := make([]string, 0, len(savedTree))
	for relative, entry := range savedTree {
		if entry.Mode.IsRegular() {
			regularPaths = append(regularPaths, relative)
		}
	}
	sort.Strings(regularPaths)
	for _, relative := range regularPaths {
		entry := savedTree[relative]
		t.Logf("lifecycle_permission_witness relative_path=%q mode=%04o content_bytes=%d", filepath.ToSlash(relative), entry.Mode.Perm(), len(entry.Content))
	}
	for _, entry := range savedTree {
		if strings.Contains(entry.Content, webDAVCredentialCanary610) || strings.Contains(entry.Content, "fixture-user") {
			t.Fatal("lifecycle state retained a resolved credential value")
		}
	}
	if err := localDAVCommentPrivateState610(savedTree); err != nil {
		t.Fatal("lifecycle state differs from its exact private-content and empty-lock contract", err)
	}
	// Keep the actual saved state on disk as the witness; observer reads above
	// must not have silently replaced it with an in-memory fixture.
	if info, err := os.Stat(filepath.Join(f.support, "collaboration-operations.json")); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("actual lifecycle operations store is missing or not private")
	}
}
