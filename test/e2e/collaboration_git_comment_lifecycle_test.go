package e2e

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/CommandemAI/commandem/internal/collabsync"
	"github.com/CommandemAI/commandem/internal/privacy"
)

const (
	gitCommentReplyBody610   = "PRIVATE_GIT_REPLY_BODY_610 **reply** λ.\r\n[[reference]].\n\n"
	gitCommentEditBody610    = "PRIVATE_GIT_EDIT_BODY_610 **edited** β.\r\nsecond line.\n\n"
	gitCommentReactBody610   = "PRIVATE_GIT_REACT_INPUT_610 must not replace the edited body\n"
	gitCommentResolveBody610 = "PRIVATE_GIT_RESOLVE_INPUT_610 must not replace the edited body\n"
	gitCommentIndexPath610   = "Commandem/.commandem-collaboration-index.json"
)

// These wire types observe real Git bytes independently of the adapter's
// private decoder. They describe only the existing managed file/index format.
type gitCommentMetadata610 struct {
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

type gitCommentEntry610 struct {
	RemoteID      string                `json:"remote_id"`
	BindingID     string                `json:"binding_id"`
	RelativePath  string                `json:"relative_path,omitempty"`
	Sequence      uint64                `json:"sequence"`
	Metadata      gitCommentMetadata610 `json:"metadata"`
	ContentDigest string                `json:"content_digest,omitempty"`
	CommitSHA     string                `json:"commit_sha"`
	CommitAuthor  string                `json:"commit_author"`
	CommitEmail   string                `json:"commit_email"`
	CommitAt      time.Time             `json:"commit_at"`
	CommitMessage string                `json:"commit_message"`
}

type gitCommentIndex610 struct {
	SchemaVersion int                           `json:"schema_version"`
	Sequence      uint64                        `json:"sequence"`
	Entries       map[string]gitCommentEntry610 `json:"entries"`
	Pushes        map[string]json.RawMessage    `json:"pushes"`
}

type gitCommentBare610 struct {
	tip      string
	index    gitCommentIndex610
	entry    gitCommentEntry610
	files    map[string]bool
	metadata gitCommentMetadata610
	body     []byte
}

type gitCommentHistory610 struct {
	operations map[string][]byte
	reviews    map[string][]byte
	receipts   map[string][]byte
}

func gitCommentPrivateReceipt610(out string) bool {
	for _, canary := range []string{localGitBodyCanary610, "reference.txt", "PRIVATE_GIT_REPLY_BODY_610", "PRIVATE_GIT_EDIT_BODY_610", "PRIVATE_GIT_REACT_INPUT_610", "PRIVATE_GIT_RESOLVE_INPUT_610", "PRIVATE_GIT_MENTION_610", "PRIVATE_GIT_ATTACHMENT_610", "PRIVATE_GIT_DISPLAY_610", "PRIVATE_GIT_REACTION_610"} {
		if strings.Contains(out, canary) {
			return true
		}
	}
	return false
}

func gitCommentState610(t *testing.T, f localGitDelivery610) collabsync.OperationsState {
	t.Helper()
	state, report, err := collabsync.InspectOperationsState(collabsync.NewOperationsStore(filepath.Join(f.support, "collaboration-operations.json"), nil))
	if err != nil || report.Missing {
		t.Fatal("G1: saved lifecycle state did not pass its existing typed validator")
	}
	return state
}

func gitCommentBareSnapshot610(t *testing.T, f localGitDelivery610, remoteID string) gitCommentBare610 {
	t.Helper()
	snapshot := gitCommentBare610{tip: strings.TrimSpace(string(f.gitBytes(t, f.bare, "rev-parse", "refs/heads/main"))), files: map[string]bool{}}
	raw := f.gitBytes(t, f.bare, "show", snapshot.tip+":"+gitCommentIndexPath610)
	if json.Unmarshal(raw, &snapshot.index) != nil || snapshot.index.SchemaVersion != 1 {
		t.Fatal("calibration: actual bare Git index was not the expected typed format")
	}
	var found bool
	snapshot.entry, found = snapshot.index.Entries[remoteID]
	if !found || snapshot.entry.RelativePath != "comments/"+remoteID+".md" {
		t.Fatal("calibration: actual bare Git index omitted the selected managed identity")
	}
	for _, path := range strings.Split(strings.TrimSpace(string(f.gitBytes(t, f.bare, "ls-tree", "-r", "--name-only", snapshot.tip, "--", "Commandem/comments"))), "\n") {
		if path != "" {
			snapshot.files[path] = true
		}
	}
	if snapshot.files["Commandem/"+snapshot.entry.RelativePath] {
		raw = f.gitBytes(t, f.bare, "show", snapshot.tip+":Commandem/"+snapshot.entry.RelativePath)
		metadata, body, framed := bytes.Cut(raw, []byte("\n---\n"))
		if !framed || !bytes.HasPrefix(metadata, []byte("---\n")) || json.Unmarshal(metadata[4:], &snapshot.metadata) != nil {
			t.Fatal("calibration: actual bare Git document lost its exact metadata/body framing")
		}
		snapshot.body = body
	}
	return snapshot
}

func gitCommentScrubbed610(source collabsync.Source) bool {
	return source.Tombstone && source.Body == "" && source.Title == "" && source.ParentID == "" && source.Target.DisplayPath == "" && len(source.Mentions) == 0 && len(source.Attachments) == 0 && len(source.Reactions) == 0 && !source.Resolved
}

func gitCommentTombstone610(snapshot gitCommentBare610, source collabsync.Source, result collabsync.GitDeliveryResult) bool {
	entry, metadata := snapshot.entry, snapshot.entry.Metadata
	if snapshot.files["Commandem/"+entry.RelativePath] || entry.RemoteID != result.RemoteID || entry.BindingID != result.BindingID || entry.CommitSHA != result.RemoteRevision || entry.ContentDigest != "tombstone" || entry.Sequence == 0 {
		return false
	}
	if metadata.SchemaVersion != 1 || metadata.BindingID != result.BindingID || metadata.Provider != collabsync.GenericGitProvider || metadata.Account != "origin" || metadata.RemoteID != result.RemoteID || metadata.Kind != collabsync.ArtifactComment || metadata.SourceID != source.ID || metadata.SourceRevision != source.Revision || metadata.Visibility != source.Visibility || metadata.Target.Kind != source.Target.Kind || metadata.Target.ProjectID != source.Target.ProjectID || metadata.Target.ObjectID != source.Target.ObjectID {
		return false
	}
	return gitCommentScrubbed610(collabsync.Source{Tombstone: metadata.Tombstone, Title: metadata.Title, ParentID: metadata.ParentID, Target: metadata.Target, Mentions: metadata.Mentions, Attachments: metadata.Attachments, Reactions: metadata.Reactions, Resolved: metadata.Resolved})
}

func gitCommentObservedSource610(metadata gitCommentMetadata610, body []byte, revision string) collabsync.Source {
	return collabsync.Source{Kind: metadata.Kind, ID: metadata.SourceID, Revision: revision, Target: metadata.Target, Title: metadata.Title, Body: string(body), Visibility: metadata.Visibility, ParentID: metadata.ParentID, Mentions: metadata.Mentions, Attachments: metadata.Attachments, Reactions: metadata.Reactions, Resolved: metadata.Resolved, Tombstone: metadata.Tombstone, Provenance: collabsync.Provenance{Origin: collabsync.OriginProvider, Provider: metadata.Provider, Account: metadata.Account, RemoteID: metadata.RemoteID}}
}

func gitCommentPull610(t *testing.T, f localGitDelivery610, result collabsync.GitDeliveryResult, expected collabsync.Source, total int) {
	t.Helper()
	for _, count := range []int{1, 0} {
		out, stderr, code := f.run(t, nil, "sync", "collaboration", "--pull-git-binding", f.request.BindingID, "--json")
		var pull struct {
			BindingID  string `json:"binding_id"`
			EventCount int    `json:"event_count"`
		}
		if code != 0 || stderr != "" || json.Unmarshal(localAdapterEnvelope610(t, out, "apply", "git_pull"), &pull) != nil || pull.BindingID != f.request.BindingID || pull.EventCount != count || gitCommentPrivateReceipt610(out) {
			t.Fatal("G3: actual saved CLI Pull lost count, identity, deduplication, or content boundary")
		}
	}
	state := gitCommentState610(t, f)
	if len(state.CapabilityInbox) != total {
		t.Fatal("G3: typed pending inbox count differs from the delivered lifecycle stages")
	}
	matched := 0
	for _, event := range state.CapabilityInbox {
		if event.State != collabsync.InboxPending || event.Capability != collabsync.CollaborationCapability || event.BindingID != f.request.BindingID {
			t.Fatal("G3: lifecycle observation was applied or escaped its saved binding")
		}
		if event.RemoteID != result.RemoteID || event.RemoteRevision != result.RemoteRevision {
			continue
		}
		var change collabsync.RemoteChange
		if json.Unmarshal(event.Payload, &change) != nil || change.EventID != event.EventID || change.RemoteID != event.RemoteID || change.RemoteRevision != event.RemoteRevision || !reflect.DeepEqual(change.Source, expected) {
			t.Fatal("G3: typed Pull did not join the independent bare-tree fields and acknowledged revision")
		}
		if expected.Tombstone {
			if event.Deletion == nil || *event.Deletion != (collabsync.CapabilityDeletion{ObjectKind: "comment", ObjectID: expected.ID, Revision: expected.Revision}) || !gitCommentScrubbed610(change.Source) {
				t.Fatal("G4: typed tombstone lost its exact deletion identity or content scrubbing")
			}
		} else if event.Deletion != nil {
			t.Fatal("G3: live Comment unexpectedly carried a deletion identity")
		}
		matched++
	}
	if matched != 1 {
		t.Fatal("G3: current acknowledged remote revision did not have exactly one typed observation")
	}
}

func gitCommentDeliveryWitness610(t *testing.T, f localGitDelivery610, plan collabsync.GitDeliveryPlan, result collabsync.GitDeliveryResult, retained gitCommentHistory610) {
	t.Helper()
	state := gitCommentState610(t, f)
	for _, review := range state.CapabilityReviews {
		if old, exists := retained.reviews[review.ID]; exists && !bytes.Equal(old, localAdapterJSON610(t, review)) {
			t.Fatal("G6: a later lifecycle stage changed a consumed historical review")
		}
	}
	for _, receipt := range state.CapabilityReceipts {
		if old, exists := retained.receipts[receipt.ID]; exists && !bytes.Equal(old, localAdapterJSON610(t, receipt)) {
			t.Fatal("G6: a later lifecycle stage changed an acknowledged historical receipt")
		}
	}
	matched := 0
	for _, operation := range state.CapabilityOutbox {
		if old, exists := retained.operations[operation.ID]; exists && !bytes.Equal(old, localAdapterJSON610(t, operation)) {
			t.Fatal("G6: a later lifecycle stage changed an acknowledged historical outbox operation")
		}
		if operation.ID != result.OperationID {
			continue
		}
		var payload struct {
			collabsync.Preview
			ExpectedRevision string `json:"git_expected_revision"`
			SelectionDigest  string `json:"git_selection_digest"`
		}
		// The retained selection proof hashes canonical JSON object ordering,
		// not the declaration order of the exported Go struct's fields.
		var selection any
		if json.Unmarshal(localAdapterJSON610(t, plan.Request.Selection), &selection) != nil {
			t.Fatal("calibration: delivered selection could not be canonicalized")
		}
		sum := sha256.Sum256(localAdapterJSON610(t, selection))
		if operation.State != collabsync.DeliveryDone || operation.Attempts != 1 || operation.BindingID != result.BindingID || operation.Capability != collabsync.CollaborationCapability || operation.Result == nil || operation.Result.RemoteID != result.RemoteID || operation.Result.RemoteRevision != result.RemoteRevision || operation.PreviewDigest != plan.Preview.Digest || operation.ReviewDigest != plan.Digest || result.ReviewDigest != operation.ReviewDigest || json.Unmarshal(operation.Payload, &payload) != nil || !reflect.DeepEqual(payload.Preview, plan.Preview) || payload.ExpectedRevision != plan.ExpectedRevision || payload.SelectionDigest != "sha256:"+hex.EncodeToString(sum[:]) {
			t.Fatal("G1: acknowledged outbox lost its exact reviewed payload, proof, or result join")
		}
		reviews, receipts := 0, 0
		for _, review := range state.CapabilityReviews {
			if review.ID == operation.ReviewID && review.State == collabsync.CapabilityReviewConsumed && review.ConsumedBy == operation.ID && review.ApprovalDigest == plan.Digest && review.PayloadDigest == operation.PayloadDigest && bytes.Equal(review.Payload, operation.Payload) {
				retained.reviews[review.ID] = localAdapterJSON610(t, review)
				reviews++
			}
		}
		for _, receipt := range state.CapabilityReceipts {
			if receipt.OperationID == operation.ID && receipt.BindingID == result.BindingID && receipt.Status == string(collabsync.DeliveryDone) && receipt.PreviewDigest == plan.Preview.Digest && receipt.ReviewDigest == plan.Digest && receipt.RemoteID == result.RemoteID && receipt.RemoteRevision == result.RemoteRevision {
				retained.receipts[receipt.ID] = localAdapterJSON610(t, receipt)
				receipts++
			}
		}
		if reviews != 1 || receipts != 1 {
			t.Fatal("G1: acknowledged lifecycle operation did not retain exactly one joined review and receipt")
		}
		retained.operations[operation.ID] = localAdapterJSON610(t, operation)
		matched++
	}
	if matched != 1 || len(state.CapabilityOutbox) != len(retained.operations) || len(state.CapabilityReceipts) != len(retained.receipts) || len(state.CapabilityReviews) != len(retained.reviews) {
		t.Fatal("G1: lifecycle stage duplicated or omitted an outbound operation or receipt")
	}
}

func gitCommentShellQuote610(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func gitCommentReplayTransportControl610(t *testing.T, f localGitDelivery610, plan collabsync.GitDeliveryPlan, first collabsync.GitDeliveryResult) {
	t.Helper()
	dir := t.TempDir()
	marker := filepath.Join(dir, "transport-observed")
	script := "#!/bin/sh\nfor arg in \"$@\"; do\n case \"$arg\" in clone|fetch|push|ls-remote) printf '%s\\n' \"$arg\" >> " + gitCommentShellQuote610(marker) + "; exit 80;; esac\ndone\nexec " + gitCommentShellQuote610(f.git) + " \"$@\"\n"
	localAdapterWrite610(t, filepath.Join(dir, "git"), []byte(script))
	if os.Chmod(filepath.Join(dir, "git"), 0700) != nil {
		t.Fatal("calibration: callable local transport tripwire could not be installed")
	}
	run := func(raw []byte, args ...string) (string, string, int) {
		return localAdapterRun610(t, f.c, []string{"COMMANDEM_HOME=" + f.support, "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=" + os.DevNull, "GIT_TERMINAL_PROMPT=0", "TMPDIR=" + f.temporary, "PATH=" + dir + string(os.PathListSeparator) + os.Getenv("PATH")}, raw, args...)
	}
	// Actual preview must call the same shim that guards the completed replay.
	// The different source has no persistent operation and selects only this bare fixture.
	request := f.request
	request.Source.ID, request.Source.Revision = "cli-tripwire-calibration", "tripwire-r1"
	request.Source.Tombstone, request.Operation = false, collabsync.OperationCreate
	request.Source.ParentID = ""
	statePath := filepath.Join(f.support, "collaboration-operations.json")
	before, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal("calibration: replay state snapshot was unavailable")
	}
	out, stderr, code := run(localAdapterJSON610(t, request), "sync", "collaboration", "--preview-git-delivery", "-", "--json")
	observed, err := os.ReadFile(marker)
	t.Logf("G5 tripwire witness: exit=%d stdoutEmpty=%t fixedStderrMatch=%t markerReadOK=%t markerIsLsRemote=%t markerLineCount=%d createParentEmpty=%t", code, out == "", stderr == "commandem: Git delivery preview failed destination, source or privacy validation; no delivery attempted\n", err == nil, string(observed) == "ls-remote\n", bytes.Count(observed, []byte("\n")), request.Source.ParentID == "")
	if code != 1 || out != "" || stderr != "commandem: Git delivery preview failed destination, source or privacy validation; no delivery attempted\n" || err != nil || string(observed) != "ls-remote\n" {
		t.Fatal("calibration: actual preview did not deliver the intended ls-remote tripwire refusal")
	}
	after, err := os.ReadFile(statePath)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatal("calibration: refused tripwire preview changed the saved lifecycle state")
	}
	if os.Remove(marker) != nil {
		t.Fatal("calibration: delivered tripwire marker could not be reset")
	}
	tip := string(f.gitBytes(t, f.bare, "rev-parse", "refs/heads/main"))
	ordinary := ordinaryGitTree610(t, f.checkout)
	head := string(f.gitBytes(t, f.checkout, "rev-parse", "HEAD"))
	out, stderr, code = run(localAdapterJSON610(t, plan), "sync", "collaboration", "--apply-git-delivery", "-", "--approve-digest", plan.Digest, "--json")
	var replay collabsync.GitDeliveryResult
	if code != 0 || stderr != "" || json.Unmarshal(localAdapterEnvelope610(t, out, "apply", "git_delivery"), &replay) != nil || replay.Created || gitCommentPrivateReceipt610(out) {
		t.Fatal("G5: completed Delete replay did not return a content-free acknowledged result")
	}
	expected := first
	expected.Created = false
	if replay != expected {
		t.Fatal("G5: completed Delete replay changed exact acknowledged identity or state")
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatal("G5: completed Delete replay repeated prohibited Git transport")
	}
	after, err = os.ReadFile(statePath)
	if err != nil || !bytes.Equal(before, after) || tip != string(f.gitBytes(t, f.bare, "rev-parse", "refs/heads/main")) || head != string(f.gitBytes(t, f.checkout, "rev-parse", "HEAD")) || !reflect.DeepEqual(ordinary, ordinaryGitTree610(t, f.checkout)) {
		t.Fatal("G5: completed Delete replay changed saved bytes, bare tip, or ordinary checkout")
	}
	t.Log("G5: actual preview ls-remote tripwire delivered; completed Delete replay preserved identity/state/tip with transportCalls=0")
}

func TestLocalGitCommentLifecycleCLI(t *testing.T) {
	t.Parallel()
	f := newLocalGitDelivery610(t)
	ordinary := ordinaryGitTree610(t, f.checkout)
	head := string(f.gitBytes(t, f.checkout, "rev-parse", "HEAD"))
	actor := collabsync.AuthorRef{Kind: collabsync.AuthorAgent, ID: "fixture-agent"}
	parent := f.request.Source
	reply := parent
	reply.ID, reply.Revision, reply.ParentID, reply.Body = "cli-lifecycle-reply", "reply-r1", parent.ID, gitCommentReplyBody610
	reply.Target.DisplayPath = "PRIVATE_GIT_DISPLAY_610"
	reply.Mentions = []collabsync.MentionRef{{ID: "mention-fixture", Label: "PRIVATE_GIT_MENTION_610", Author: actor}}
	reply.Attachments = []collabsync.AttachmentRef{{ID: "attachment-fixture", Name: "PRIVATE_GIT_ATTACHMENT_610.txt", Digest: "sha256:fixture-attachment", MediaType: "text/plain", SizeBytes: 7}}
	edited := reply
	edited.Revision, edited.Body = "reply-r2", gitCommentEditBody610
	reacted := edited
	reacted.Revision, reacted.Body = "reply-r3", gitCommentReactBody610
	reacted.Reactions = []collabsync.ReactionRef{{Key: "PRIVATE_GIT_REACTION_610", Actor: actor}}
	resolved := reacted
	resolved.Revision, resolved.Body, resolved.Resolved = "reply-r4", gitCommentResolveBody610, true
	deleted := resolved
	deleted.Revision, deleted.Tombstone = "reply-r5", true
	stages := []struct {
		name      string
		operation collabsync.Operation
		source    collabsync.Source
		body      string
	}{
		{"parent", collabsync.OperationCreate, parent, parent.Body},
		{"reply", collabsync.OperationReply, reply, reply.Body},
		{"edit", collabsync.OperationEdit, edited, edited.Body},
		{"react", collabsync.OperationReact, reacted, edited.Body},
		{"resolve", collabsync.OperationResolve, resolved, edited.Body},
		{"delete", collabsync.OperationDelete, deleted, ""},
	}
	retained := gitCommentHistory610{operations: map[string][]byte{}, reviews: map[string][]byte{}, receipts: map[string][]byte{}}
	var prior, parentResult, editResult, deleteResult collabsync.GitDeliveryResult
	var deletePlan collabsync.GitDeliveryPlan
	var deletedSnapshot gitCommentBare610
	var parentDocument []byte
	for i, stage := range stages {
		f.request.Source, f.request.Operation = stage.source, stage.operation
		before := collaborationFileModesTree(t, f.c.home)
		plan := f.preview(t)
		// Expectations come from the explicit local fixture, not the plan:
		// omitted privacy mode resolves to Standard and origin's configured
		// URL is exactly this canonical test-owned bare directory.
		expectedRequest := f.request
		expectedRequest.PrivacyMode = privacy.ModeStandard
		expectedRequest.Selection = collabsync.GitSelection{Repository: f.checkout, Remote: "origin", RemoteURL: f.bare, Branch: "main", Namespace: "Commandem"}
		if f.request.PrivacyMode != "" || f.request.Selection.RemoteURL != "" || !reflect.DeepEqual(before, collaborationFileModesTree(t, f.c.home)) || !reflect.DeepEqual(plan.Request, expectedRequest) || !reflect.DeepEqual(plan.Request.Source, stage.source) || plan.Preview.Operation != stage.operation || plan.Preview.SourceID != stage.source.ID || plan.Preview.SourceRevision != stage.source.Revision {
			t.Fatalf("G1: %s preview wrote persistent files or changed the delivered request", stage.name)
		}
		expectedRevision := "missing"
		if i >= 2 {
			expectedRevision = prior.RemoteRevision
		}
		if plan.ExpectedRevision != expectedRevision {
			t.Fatalf("G1: %s review did not bind the immediately observed remote revision", stage.name)
		}
		if stage.operation == collabsync.OperationReact || stage.operation == collabsync.OperationResolve {
			field := collabsync.FieldReactions
			value := string(localAdapterJSON610(t, stage.source.Reactions))
			if stage.operation == collabsync.OperationResolve {
				field = collabsync.FieldResolved
				value = "true"
			}
			if len(plan.Preview.Writes) != 1 || plan.Preview.Writes[0].LocalField != field || plan.Preview.Writes[0].RemoteField != string(field) || plan.Preview.Writes[0].Value != value {
				t.Fatalf("G2: %s approved writes were not the exact portable metadata-only field", stage.name)
			}
		}
		out, stderr, code := f.run(t, localAdapterJSON610(t, plan), "sync", "collaboration", "--apply-git-delivery", "-", "--approve-digest", plan.Digest, "--json")
		var result collabsync.GitDeliveryResult
		if code != 0 || stderr != "" || json.Unmarshal(localAdapterEnvelope610(t, out, "apply", "git_delivery"), &result) != nil || result.SchemaVersion != 1 || !result.Created || result.State != collabsync.DeliveryDone || result.OperationID == "" || result.RemoteID == "" || result.RemoteRevision == "" || result.BindingID != f.request.BindingID || gitCommentPrivateReceipt610(out) {
			t.Fatalf("G1: %s actual approved CLI delivery did not acknowledge a content-free new operation", stage.name)
		}
		if i >= 2 && (result.RemoteID != prior.RemoteID || result.RemoteRevision == prior.RemoteRevision) {
			t.Fatalf("G2: %s lost stable remote identity or a new acknowledged content revision", stage.name)
		}
		snapshot := gitCommentBareSnapshot610(t, f, result.RemoteID)
		f.gitBytes(t, f.bare, "merge-base", "--is-ancestor", result.RemoteRevision, snapshot.tip)
		entry := snapshot.entry
		expectedFiles := 2
		if i == 0 || stage.operation == collabsync.OperationDelete {
			expectedFiles = 1
		}
		expectedEntries := 2
		if i == 0 {
			expectedEntries = 1
		}
		if len(snapshot.files) != expectedFiles || len(snapshot.index.Entries) != expectedEntries || snapshot.index.Sequence != uint64(i+1) || entry.Sequence != uint64(i+1) {
			t.Fatalf("G2: %s actual bare inventory or sequence differs from exactly the delivered stages", stage.name)
		}
		commit := strings.Split(strings.TrimSpace(string(f.gitBytes(t, f.bare, "show", "-s", "--format=%H%x1f%an%x1f%ae%x1f%aI", result.RemoteRevision))), "\x1f")
		if len(commit) != 4 {
			t.Fatal("calibration: actual content commit omitted fixed provenance fields")
		}
		committedAt, err := time.Parse(time.RFC3339, commit[3])
		if err != nil || commit[0] != result.RemoteRevision || entry.CommitSHA != result.RemoteRevision || entry.CommitAuthor != commit[1] || entry.CommitEmail != commit[2] || !entry.CommitAt.Equal(committedAt) || entry.Metadata.SourceRevision != stage.source.Revision || entry.Metadata.RemoteID != result.RemoteID || entry.BindingID != result.BindingID {
			t.Fatalf("G2: %s actual sidecar provenance did not join the independent content commit", stage.name)
		}
		var expected collabsync.Source
		if stage.operation == collabsync.OperationDelete {
			if !gitCommentTombstone610(snapshot, stage.source, result) || !snapshot.files["Commandem/comments/"+parentResult.RemoteID+".md"] || len(snapshot.files) != 1 {
				t.Fatal("G4: extant reply deletion did not remove only that file and retain a scrubbed tombstone")
			}
			expected = gitCommentObservedSource610(entry.Metadata, nil, result.RemoteRevision)
			deletePlan, deleteResult, deletedSnapshot = plan, result, snapshot
		} else {
			metadata := snapshot.metadata
			expectedMetadata := stage.source
			expectedMetadata.Body = stage.body
			if stage.operation == collabsync.OperationResolve {
				expectedMetadata.Body = edited.Body
			}
			observed := gitCommentObservedSource610(metadata, snapshot.body, result.RemoteRevision)
			expected = expectedMetadata
			expected.Revision, expected.Provenance = result.RemoteRevision, collabsync.Provenance{Origin: collabsync.OriginProvider, Provider: collabsync.GenericGitProvider, Account: "origin", RemoteID: result.RemoteID}
			if metadata.SchemaVersion != 1 || metadata.BindingID != result.BindingID || metadata.RemoteID != result.RemoteID || metadata.SourceRevision != stage.source.Revision || !reflect.DeepEqual(observed, expected) || !bytes.Equal(snapshot.body, []byte(stage.body)) || snapshot.entry.ContentDigest == "tombstone" || snapshot.entry.Metadata.Tombstone {
				t.Fatalf("G2: %s independent bare document lost exact portable fields or preserved body", stage.name)
			}
			if stage.operation == collabsync.OperationCreate {
				parentResult = result
				parentDocument = f.gitBytes(t, f.bare, "show", snapshot.tip+":Commandem/"+entry.RelativePath)
			}
			if stage.operation == collabsync.OperationEdit {
				editResult = result
			}
		}
		if !bytes.Equal(parentDocument, f.gitBytes(t, f.bare, "show", snapshot.tip+":Commandem/comments/"+parentResult.RemoteID+".md")) {
			t.Fatalf("G4: %s changed the independently observed parent document", stage.name)
		}
		gitCommentDeliveryWitness610(t, f, plan, result, retained)
		gitCommentPull610(t, f, result, expected, i+1)
		if head != string(f.gitBytes(t, f.checkout, "rev-parse", "HEAD")) || !reflect.DeepEqual(ordinary, ordinaryGitTree610(t, f.checkout)) {
			t.Fatalf("G6: %s delivery or Pull changed the ordinary checkout", stage.name)
		}
		prior = result
		t.Logf("G1–G4: %s actual CLI delivery, independent bare witness, and typed pending Pull joined", stage.name)
	}
	state := gitCommentState610(t, f)
	acknowledged := 0
	for _, tombstone := range state.CapabilityTombstones {
		if tombstone.OperationID == deleteResult.OperationID && tombstone.State == collabsync.TombstoneAcknowledged && tombstone.RemoteID == deleteResult.RemoteID && tombstone.Deletion == (collabsync.CapabilityDeletion{ObjectKind: "comment", ObjectID: deleted.ID, Revision: deleted.Revision}) && !tombstone.AcknowledgedAt.IsZero() {
			acknowledged++
		}
	}
	if acknowledged != 1 {
		t.Fatal("G4: existing reply deletion lost its acknowledged outbox tombstone identity")
	}
	for _, operation := range state.CapabilityOutbox {
		if old, exists := retained.operations[operation.ID]; !exists || !bytes.Equal(old, localAdapterJSON610(t, operation)) {
			t.Fatal("G6: final lifecycle history changed an earlier acknowledged operation")
		}
		if operation.ID == editResult.OperationID && !strings.Contains(string(operation.Payload), "PRIVATE_GIT_EDIT_BODY_610") {
			t.Fatal("G6: historical Edit outbox payload no longer retains its approved body")
		}
	}
	for _, review := range state.CapabilityReviews {
		if old, exists := retained.reviews[review.ID]; !exists || !bytes.Equal(old, localAdapterJSON610(t, review)) {
			t.Fatal("G6: final typed Pull changed an earlier consumed review")
		}
	}
	for _, receipt := range state.CapabilityReceipts {
		if old, exists := retained.receipts[receipt.ID]; !exists || !bytes.Equal(old, localAdapterJSON610(t, receipt)) {
			t.Fatal("G6: final typed Pull changed an earlier acknowledged receipt")
		}
	}
	historical := f.gitBytes(t, f.bare, "show", editResult.RemoteRevision+":Commandem/"+deletedSnapshot.entry.RelativePath)
	_, historicalBody, framed := bytes.Cut(historical, []byte("\n---\n"))
	if !framed || !bytes.Equal(historicalBody, []byte(edited.Body)) {
		t.Fatal("G6: Delete changed the exact body in an already acknowledged historical Git commit")
	}
	gitCommentReplayTransportControl610(t, f, deletePlan, deleteResult)
	gitCommentTombstoneObserverControls610(t, f, deleted, deleteResult, deletedSnapshot)
}

func gitCommentTombstoneObserverControls610(t *testing.T, f localGitDelivery610, deleted collabsync.Source, result collabsync.GitDeliveryResult, healthy gitCommentBare610) {
	t.Helper()
	if !gitCommentTombstone610(healthy, deleted, result) {
		t.Fatal("calibration: healthy extant-file tombstone was not admitted by the observer")
	}
	clone := filepath.Join(t.TempDir(), "observer-clone")
	f.gitBytes(t, f.bare, "clone", "--quiet", "--", f.bare, clone)
	managed := filepath.Join(clone, "Commandem", filepath.FromSlash(healthy.entry.RelativePath))
	// Restore the actual valid managed document from the Delete commit's
	// parent, so the control changes existence rather than breaking framing.
	priorDocument := f.gitBytes(t, f.bare, "show", result.RemoteRevision+"^:Commandem/"+healthy.entry.RelativePath)
	localAdapterWrite610(t, managed, priorDocument)
	f.gitBytes(t, clone, "add", "--", "Commandem/"+healthy.entry.RelativePath)
	f.gitBytes(t, clone, "commit", "--quiet", "-m", "Restore deleted fixture file for observer control")
	f.gitBytes(t, clone, "push", "--quiet", "origin", "main")
	if restored := gitCommentBareSnapshot610(t, f, result.RemoteID); !restored.files["Commandem/"+healthy.entry.RelativePath] || gitCommentTombstone610(restored, deleted, result) {
		t.Fatal("calibration: actual restored-file control was not delivered or the tombstone observer missed it")
	}
	f.gitBytes(t, clone, "rm", "--quiet", "--", "Commandem/"+healthy.entry.RelativePath)
	index := healthy.index
	entry := index.Entries[result.RemoteID]
	entry.Metadata.ParentID = deleted.ParentID
	index.Entries[result.RemoteID] = entry
	localAdapterWrite610(t, filepath.Join(clone, filepath.FromSlash(gitCommentIndexPath610)), localAdapterJSON610(t, index))
	f.gitBytes(t, clone, "add", "--", gitCommentIndexPath610)
	f.gitBytes(t, clone, "commit", "--quiet", "-m", "Expose synthetic parent for tombstone observer control")
	f.gitBytes(t, clone, "push", "--quiet", "origin", "main")
	unscrubbed := gitCommentBareSnapshot610(t, f, result.RemoteID)
	if unscrubbed.files["Commandem/"+healthy.entry.RelativePath] || unscrubbed.entry.Metadata.ParentID != deleted.ParentID || gitCommentTombstone610(unscrubbed, deleted, result) {
		t.Fatal("calibration: actual unsrubbed-parent control was not delivered or the tombstone observer missed it")
	}
	t.Log("G4 controls: actual bare restored-file and unsrubbed-parent controls rejected; healthy tombstone admitted")
}
